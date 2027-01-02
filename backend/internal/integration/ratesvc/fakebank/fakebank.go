// Package fakebank изображает сайт Нацбанка для тестов и проверки поломок.
package fakebank

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

const layout = "02.01.2006"

// Rate это курс в том виде, как его даёт банк: Value тенге за Quant единиц.
type Rate struct{ Code, Value, Quant string }

type Bank struct {
	// Rates возвращает курсы на день. Пусто: курсов нет.
	Rates func(day time.Time) []Rate

	mu     sync.Mutex
	delay  time.Duration
	status int
	asked  []string // какие даты спрашивали
}

func New(rates func(day time.Time) []Rate) *Bank {
	return &Bank{Rates: rates, status: http.StatusOK}
}

// Default это выдуманные, но правдоподобные курсы, немного разные каждый день. На будущее их нет.
func Default(day time.Time) []Rate {
	if day.After(time.Now().UTC()) {
		return nil
	}

	d := day.Day()
	return []Rate{
		{"USD", fmt.Sprintf("45%d.%02d", d%10, d), "1"},
		{"EUR", fmt.Sprintf("48%d.%02d", d%10, d), "1"},
		{"RUB", fmt.Sprintf("5.%02d", d), "1"},
		{"UZS", fmt.Sprintf("3.%02d", d), "100"},
	}
}

// Fail переключает поведение: задержка и код ответа.
func (b *Bank) Fail(delay time.Duration, status int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.delay, b.status = delay, status
}

// Asked возвращает даты всех запросов по порядку.
func (b *Bank) Asked() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.asked...)
}

func (b *Bank) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	asked := r.URL.Query().Get("fdate")
	b.mu.Lock()
	b.asked = append(b.asked, asked)
	delay, status := b.delay, b.status
	b.mu.Unlock()

	select {
	case <-time.After(delay):
	case <-r.Context().Done():
		return
	}

	if status != http.StatusOK {
		w.WriteHeader(status)
		return
	}

	// Дальше странности настоящего банка: код 200 приходит и при ошибке.
	day, err := time.Parse(layout, asked)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"code":500,"message":"Invalid format date. Correct format is: 31.12.2026 or 31\/12\/2026"}`)
		return
	}

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	fmt.Fprint(w, XML(day, b.Rates(day)))
}

// XML собирает ответ банка.
func XML(day time.Time, rates []Rate) string {
	var s strings.Builder
	fmt.Fprintf(&s, "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<rates>\n<title>Official exchange rates</title>\n<date>%s</date>\n", day.Format(layout))
	for _, r := range rates {
		fmt.Fprintf(&s, "<item>\n<fullname>ВАЛЮТА</fullname>\n<title>%s</title>\n<description>%s</description>\n<quant>%s</quant>\n<index></index>\n<change>0.00</change>\n</item>\n", r.Code, r.Value, r.Quant)
	}

	if len(rates) == 0 {
		s.WriteString("<info>на выбранную дату информации нет.</info>\n")
	}

	s.WriteString("</rates>\n")
	return s.String()
}

// Serve запускает банк на случайном порту. Остановить: Close у результата.
func (b *Bank) Serve() *httptest.Server {
	return httptest.NewServer(b)
}
