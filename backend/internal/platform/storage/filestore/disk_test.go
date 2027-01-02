package filestore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

var ctx = context.Background()

func content(n int) func(io.Writer) error {
	return func(w io.Writer) error {
		for ; n > 0; n -= 10 {
			if _, err := w.Write(bytes.Repeat([]byte("x"), min(n, 10))); err != nil {
				return err
			}
		}

		return nil
	}
}

func testLimits() Limits {
	return Limits{Total: 250, PerUser: 100, FilesPerUser: 3, Builds: 5, BuildWait: 50 * time.Millisecond, SendTime: time.Minute}
}

func save(t *testing.T, d *Disk, user int64, n int) File {
	t.Helper()
	f, err := d.Save(ctx, user, content(n))
	require.NoError(t, err)
	return f
}

func requireEmpty(t *testing.T, d *Disk) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	require.Zero(t, d.total)
	require.Empty(t, d.users)
	require.Empty(t, d.builds)
}

// Человек накрутил операции и качает всё подряд. Больше своей доли он не займёт, остальным это не мешает.
func TestDisk_OneUserCannotTakeAll(t *testing.T) {
	d := NewDisk(testLimits())
	_, err := d.Save(ctx, 1, content(101))
	require.ErrorIs(t, err, apperr.ErrExportTooLarge) // повторять бесполезно, нужен период короче
	requireEmpty(t, d)                                // и от половины файла ничего не осталось

	first, second := save(t, d, 1, 60), save(t, d, 1, 40)
	_, err = d.Save(ctx, 1, content(1))
	require.ErrorIs(t, err, apperr.ErrExportInProgress)
	other := save(t, d, 2, 100)

	require.NoError(t, first.Close())
	third := save(t, d, 1, 60) // скачал один, место вернулось
	for _, f := range []File{second, third, other} {
		require.NoError(t, f.Close())
	}

	requireEmpty(t, d)
}

func TestDisk_FilesPerUser(t *testing.T) {
	d := NewDisk(testLimits())
	files := []File{save(t, d, 1, 1), save(t, d, 1, 1), save(t, d, 1, 1)}
	_, err := d.Save(ctx, 1, content(1))
	require.ErrorIs(t, err, apperr.ErrExportInProgress)
	for _, f := range files {
		require.NoError(t, f.Close())
	}

	requireEmpty(t, d)
}

// Общее место кончилось только по мегабайтам: маленьких файлов помещается сколько угодно.
func TestDisk_Total(t *testing.T) {
	d := NewDisk(testLimits())
	var files []File
	for user := range int64(125) {
		files = append(files, save(t, d, user, 2))
	}

	_, err := d.Save(ctx, 1000, content(1))
	require.ErrorIs(t, err, apperr.ErrExportBusy)
	for _, f := range files {
		require.NoError(t, f.Close())
	}

	requireEmpty(t, d)
}

// Собирается не больше Builds файлов сразу и по одному на человека. Остальные ждут, а не получают отказ.
func TestDisk_BuildQueue(t *testing.T) {
	l := testLimits()
	l.BuildWait = 10 * time.Second
	d := NewDisk(l)
	var all, most atomic.Int32
	var perUser [10]atomic.Int32
	errs := make(chan error, 30)
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Go(func() {
			user := i % 10
			f, err := d.Save(ctx, int64(user), func(io.Writer) error {
				if perUser[user].Add(1) > 1 {
					return errors.New("у одного человека собираются два файла")
				}

				if n := all.Add(1); n > most.Load() {
					most.Store(n)
				}

				time.Sleep(10 * time.Millisecond)
				all.Add(-1)
				perUser[user].Add(-1)
				return nil
			})
			if err != nil {
				errs <- err
				return
			}

			_ = f.Close()
		})
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	require.LessOrEqual(t, most.Load(), int32(l.Builds))
	require.Greater(t, most.Load(), int32(1))
	requireEmpty(t, d)
}

func TestDisk_QueueIsTooLong(t *testing.T) {
	l := testLimits()
	l.Builds = 1
	d := NewDisk(l)
	started, finish := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		f, err := d.Save(ctx, 1, func(io.Writer) error {
			close(started)
			<-finish
			return nil
		})
		if err == nil {
			err = f.Close()
		}

		done <- err
	}()
	<-started
	_, err := d.Save(ctx, 2, content(1))
	require.ErrorIs(t, err, apperr.ErrExportBusy)

	gone, cancel := context.WithCancel(ctx)
	cancel()
	_, err = d.Save(gone, 2, content(1))
	require.ErrorIs(t, err, context.Canceled)
	close(finish)
	require.NoError(t, <-done)
	requireEmpty(t, d)
}

// server отдаёт файл в 50 МБ: столько не помещается в буферы сети.
func server(t *testing.T, sendTime time.Duration) (*httptest.Server, *Disk) {
	t.Helper()
	l := DefaultLimits()
	l.SendTime = sendTime
	d := NewDisk(l)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		f, err := d.Save(r.Context(), 1, func(dst io.Writer) error {
			_, err := dst.Write(make([]byte, 50<<20))
			return err
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer f.Close()
		_ = f.Send(w, r, "a.csv", "text/csv")
	}))
	t.Cleanup(srv.Close)
	return srv, d
}

func (d *Disk) used() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.total
}

// Клиент замер и не закрывает соединение: через срок сервер обрывает его сам и освобождает место.
func TestDisk_StalledDownloadIsCut(t *testing.T) {
	srv, d := server(t, time.Second)
	r, err := http.Get(srv.URL)
	require.NoError(t, err)
	defer r.Body.Close()
	require.EqualValues(t, 50<<20, d.used())
	require.Eventually(t, func() bool { return d.used() == 0 }, 5*time.Second, 20*time.Millisecond)

	n, err := io.Copy(io.Discard, r.Body)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF) // браузер покажет ошибку, а не целый файл
	require.Less(t, n, int64(50<<20))
}

// Срок относится к одному скачиванию. Следующие запросы по тому же соединению он не трогает.
func TestDisk_DeadlineIsForOneRequest(t *testing.T) {
	srv, _ := server(t, time.Second)
	r, err := http.Get(srv.URL)
	require.NoError(t, err)
	n, err := io.Copy(io.Discard, r.Body)
	require.NoError(t, err)
	require.NoError(t, r.Body.Close())
	require.EqualValues(t, 50<<20, n)

	time.Sleep(1100 * time.Millisecond)
	r, err = http.Post(srv.URL, "text/plain", nil) // POST клиент сам не повторяет
	require.NoError(t, err)
	require.NoError(t, r.Body.Close())
	require.Equal(t, http.StatusNoContent, r.StatusCode)
}
