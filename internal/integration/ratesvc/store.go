package ratesvc

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
)

// Store хранит курсы в своей базе. База finance сервису не видна.
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store {
	return &Store{db: db}
}

// Save записывает день целиком. Повторная запись ничего не меняет.
func (s *Store) Save(ctx context.Context, day time.Time, rates DayRates) error {
	codes, values := make([]string, 0, len(rates)), make([]string, 0, len(rates))
	for code, value := range rates {
		codes, values = append(codes, code), append(values, value)
	}

	// Одна команда: день либо записан весь, либо не записан.
	return s.db.WithContext(ctx).Exec(`INSERT INTO rates (rate_date, code, value)
		SELECT ?::date, code, value::numeric FROM unnest(?::text[], ?::text[]) AS t(code, value)
		ON CONFLICT DO NOTHING`, day.Format(dayLayout), pgArray(codes), pgArray(values)).Error
}

// Days возвращает сохранённые курсы за период, ключ это дата.
func (s *Store) Days(ctx context.Context, from, to time.Time) (map[string]DayRates, error) {
	var rows []struct{ Day, Code, Value string }
	err := s.db.WithContext(ctx).Raw(`SELECT to_char(rate_date, 'YYYY-MM-DD') AS day, code, value::text AS value
		FROM rates WHERE rate_date BETWEEN ? AND ?`, from.Format(dayLayout), to.Format(dayLayout)).Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	out := map[string]DayRates{}
	for _, r := range rows {
		if out[r.Day] == nil {
			out[r.Day] = DayRates{}
		}

		out[r.Day][r.Code] = r.Value
	}

	return out, nil
}

// Missing возвращает дни периода, за которые курсов ещё нет, от новых к старым.
func (s *Store) Missing(ctx context.Context, from, to time.Time) ([]time.Time, error) {
	var out []time.Time
	err := s.db.WithContext(ctx).Raw(`SELECT d::date FROM generate_series(?::date, ?::date, interval '1 day') AS d
		WHERE NOT EXISTS (SELECT 1 FROM rates WHERE rate_date = d::date)
		ORDER BY d DESC`, from.Format(dayLayout), to.Format(dayLayout)).Scan(&out).Error
	return out, err
}

// Latest возвращает последний сохранённый день. ok=false: база пуста.
func (s *Store) Latest(ctx context.Context) (day time.Time, ok bool, err error) {
	var d sql.NullTime // MAX по пустой таблице это NULL
	err = s.db.WithContext(ctx).Raw("SELECT MAX(rate_date) FROM rates").Scan(&d).Error
	return d.Time, d.Valid, err
}

// pgArray собирает массив Postgres. Значения уже проверены: только буквы, цифры и точка.
func pgArray(items []string) string {
	s := "{"
	for i, it := range items {
		if i > 0 {
			s += ","
		}

		s += it
	}

	return s + "}"
}
