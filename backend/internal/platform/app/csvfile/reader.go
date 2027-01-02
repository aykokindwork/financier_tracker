package csvfile

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// Reader читает CSV потоком: по одной записи, без загрузки файла в память.
type Reader struct {
	r *csv.Reader
}

// NewReader читает и проверяет заголовок. Ошибки заголовка это *apperr.Error (400 для клиента).
func NewReader(src io.Reader) (*Reader, error) {
	r := csv.NewReader(src)
	r.FieldsPerRecord = -1 // число колонок проверяет ParseRow, чтобы ошибка была у строки, а не у файла

	header, err := r.Read()
	if err != nil {
		var pe *csv.ParseError
		if errors.Is(err, io.EOF) || errors.As(err, &pe) {
			return nil, fmt.Errorf("read header: %v: %w", err, apperr.ErrCSVInvalidHeader)
		}

		return nil, err
	}

	if err := ValidateHeader(header); err != nil {
		return nil, err
	}

	return &Reader{r: r}, nil
}

// Next возвращает следующую строку файла и её номер.
//   - io.EOF: файл закончился
//   - *apperr.Error: ошибка именно этой строки, её надо пропустить, читать можно дальше
//   - любая другая ошибка: сбой чтения, обработку нужно остановить
func (rd *Reader) Next() (Row, int, error) {
	rec, err := rd.r.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return Row{}, 0, io.EOF
		}

		var pe *csv.ParseError
		if errors.As(err, &pe) {
			return Row{}, pe.StartLine, apperr.ErrRowMalformed
		}

		return Row{}, 0, err
	}

	line, _ := rd.r.FieldPos(0) // точный номер строки, даже если запись занимает несколько строк
	row, err := ParseRow(line, rec)
	return row, line, err
}
