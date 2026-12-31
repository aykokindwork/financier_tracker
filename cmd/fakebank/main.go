// Поддельный Нацбанк: нужен, чтобы посмотреть, что будет при поломке.
package main

import (
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/integration/ratesvc/fakebank"
)

func main() {
	bank := fakebank.New(fakebank.Default)

	// POST /mode?delay=5s&status=500 переключает поведение
	http.HandleFunc("POST /mode", func(_ http.ResponseWriter, r *http.Request) {
		delay, _ := time.ParseDuration(r.URL.Query().Get("delay"))
		status, err := strconv.Atoi(r.URL.Query().Get("status"))
		if err != nil {
			status = http.StatusOK
		}

		bank.Fail(delay, status)
	})
	http.Handle("GET /rss/get_rates.cfm", bank)
	log.Fatal(http.ListenAndServe("127.0.0.1:8091", nil))
}
