package httpx

import (
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// ParsePeriod разбирает даты YYYY-MM-DD, обе входят в период, дни по UTC. Пустая дата даёт nil.
// end это начало следующего дня: в запросе сравниваем строго меньше.
func ParsePeriod(from, to string) (start, end *time.Time, err error) {
	if start, err = parseDay(from); err != nil {
		return nil, nil, err
	}

	last, err := parseDay(to)
	if err != nil {
		return nil, nil, err
	}

	if last == nil {
		return start, nil, nil
	}

	if start != nil && start.After(*last) {
		return nil, nil, apperr.ErrInvalidPeriod
	}

	next := last.AddDate(0, 0, 1)
	return start, &next, nil
}

// ParseMoments разбирает границы, где можно прислать и день YYYY-MM-DD (по UTC), и точное время RFC3339.
// Обе входят в период: день в to значит «до конца этого дня». Пустая граница даёт nil.
func ParseMoments(from, to string) (start, end *time.Time, err error) {
	if start, _, err = parseMoment(from); err != nil {
		return nil, nil, err
	}

	end, isDay, err := parseMoment(to)
	if err != nil {
		return nil, nil, err
	}

	if isDay {
		last := end.AddDate(0, 0, 1).Add(-time.Microsecond) // точнее микросекунды база не хранит
		end = &last
	}

	if start != nil && end != nil && start.After(*end) {
		return nil, nil, apperr.ErrInvalidPeriod
	}

	return start, end, nil
}

func parseMoment(s string) (t *time.Time, isDay bool, err error) {
	if day, err := parseDay(s); err == nil {
		return day, day != nil, nil
	}

	moment, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, false, apperr.ErrInvalidMoment
	}

	return &moment, false, nil
}

// CheckYear: периоду с курсами нужен предел. За сто лет понадобилось бы больше тысячи месяцев курсов.
func CheckYear(start, end time.Time) error {
	if end.After(start.AddDate(1, 0, 0)) {
		return apperr.ErrPeriodTooLong
	}

	return nil
}

func parseDay(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil // дату не прислали, это не ошибка
	}

	day, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, apperr.ErrInvalidDay
	}

	return &day, nil
}
