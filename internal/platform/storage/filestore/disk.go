// Package filestore хранит готовые файлы, пока их не скачают.
package filestore

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// File это готовый файл. После отправки его нужно закрыть: тогда место освободится.
type File interface {
	// Send отвечает на запрос: отдаёт содержимое или, если файл лежит в другом месте, ссылку на него.
	Send(w http.ResponseWriter, r *http.Request, name, contentType string) error
	Close() error
}

// Limits защищают диск и базу. Размеры считаем по факту, поэтому маленькие файлы почти ничего не тратят.
type Limits struct {
	Total        int64         // байт на всё приложение
	PerUser      int64         // байт на одного человека: накрутивший операции не займёт чужое место
	FilesPerUser int           // файлов одного человека сразу
	Builds       int           // файлов собирается сразу. У одного человека всегда один, остальные ждут
	BuildWait    time.Duration // сколько ждать очереди на сборку
	SendTime     time.Duration // сколько можно скачивать, дальше обрываем
}

func DefaultLimits() Limits {
	return Limits{
		Total:        2 << 30,
		PerUser:      200 << 20, // около 2,5 миллиона операций
		FilesPerUser: 3,
		Builds:       5,
		BuildWait:    30 * time.Second,
		SendTime:     10 * time.Minute,
	}
}

// Disk хранит файлы на диске сервера.
type Disk struct {
	limits Limits
	builds chan struct{}

	mu    sync.Mutex
	total int64
	users map[int64]*usage
}

type usage struct {
	files int
	bytes int64
	build chan struct{}
}

func NewDisk(l Limits) *Disk {
	return &Disk{limits: l, builds: make(chan struct{}, l.Builds), users: map[int64]*usage{}}
}

// Save сохраняет то, что запишет write. Если вернулась ошибка, от файла ничего не осталось.
func (d *Disk) Save(ctx context.Context, userID int64, write func(io.Writer) error) (File, error) {
	u, err := d.addFile(userID)
	if err != nil {
		return nil, err
	}

	f := &diskFile{disk: d, userID: userID}
	if err := d.build(ctx, u, f, write); err != nil {
		_ = f.Close()
		return nil, err
	}

	return f, nil
}

func (d *Disk) build(ctx context.Context, u *usage, f *diskFile, write func(io.Writer) error) error {
	wait, cancel := context.WithTimeout(ctx, d.limits.BuildWait)
	defer cancel()
	for _, queue := range []chan struct{}{u.build, d.builds} { // сначала своя очередь, потом общая
		select {
		case queue <- struct{}{}:
			defer func() { <-queue }()
		case <-wait.Done():
			if ctx.Err() != nil {
				return ctx.Err() // человек ушёл сам
			}

			return retryLater(apperr.ErrExportBusy)
		}
	}

	var err error
	if f.file, err = tempFile(); err != nil {
		return err
	}

	return write(f)
}

func (d *Disk) addFile(userID int64) (*usage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	u := d.users[userID]
	if u == nil {
		u = &usage{build: make(chan struct{}, 1)}
		d.users[userID] = u
	}

	if u.files >= d.limits.FilesPerUser {
		return nil, retryLater(apperr.ErrExportInProgress)
	}

	u.files++
	return u, nil
}

// reserve занимает место до записи. size это размер файла вместе с новым куском.
func (d *Disk) reserve(userID, size, n int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	u := d.users[userID]
	switch {
	case size > d.limits.PerUser:
		return apperr.ErrExportTooLarge
	case u.bytes+n > d.limits.PerUser:
		return retryLater(apperr.ErrExportInProgress)
	case d.total+n > d.limits.Total:
		return retryLater(apperr.ErrExportBusy)
	}

	u.bytes += n
	d.total += n
	return nil
}

func (d *Disk) removeFile(userID, size int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	u := d.users[userID]
	u.files--
	u.bytes -= size
	d.total -= size
	if u.files == 0 {
		delete(d.users, userID)
	}
}

func retryLater(cause *apperr.Error) error {
	return &apperr.RetryLater{Cause: cause, After: 10 * time.Second}
}

type diskFile struct {
	disk   *Disk
	userID int64
	file   *os.File
	size   int64
}

func (f *diskFile) Write(p []byte) (int, error) {
	n := int64(len(p))
	if err := f.disk.reserve(f.userID, f.size+n, n); err != nil {
		return 0, err
	}

	f.size += n
	return f.file.Write(p)
}

func (f *diskFile) Send(w http.ResponseWriter, _ *http.Request, name, contentType string) error {
	if _, err := f.file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("temp file: %w", err)
	}

	// Зависшее скачивание держало бы файл вечно. Следующих запросов срок не касается: Go снимает его сам.
	deadline := time.Now().Add(f.disk.limits.SendTime)
	if err := http.NewResponseController(w).SetWriteDeadline(deadline); err != nil {
		return fmt.Errorf("download deadline: %w", err)
	}

	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	h.Set("Content-Length", strconv.FormatInt(f.size, 10)) // недокачанный файл браузер отличит от целого
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, err := io.Copy(w, f.file)
	return err
}

func (f *diskFile) Close() error {
	defer f.disk.removeFile(f.userID, f.size)
	if f.file == nil {
		return nil
	}

	return f.file.Close()
}

// tempFile создаёт файл и сразу убирает его имя из папки. Открытым он работает как обычно,
// а место освободится само, даже если приложение упадёт.
func tempFile() (*os.File, error) {
	f, err := os.CreateTemp("", "export-*")
	if err != nil {
		return nil, fmt.Errorf("temp file: %w", err)
	}

	if err := os.Remove(f.Name()); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("temp file: %w", err)
	}

	return f, nil
}
