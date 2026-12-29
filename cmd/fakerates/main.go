package main

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

func main() {
	var delay, status atomic.Int64
	status.Store(http.StatusOK)

	// POST /mode?delay=5s&status=500 переключает поведение
	http.HandleFunc("POST /mode", func(w http.ResponseWriter, r *http.Request) {
		d, _ := time.ParseDuration(r.URL.Query().Get("delay"))
		delay.Store(int64(d))
		code, err := strconv.Atoi(r.URL.Query().Get("status"))
		if err != nil {
			code = http.StatusOK
		}

		status.Store(int64(code))
	})
	http.HandleFunc("GET /rate", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(time.Duration(delay.Load())):
		case <-r.Context().Done():
			return
		}

		if code := int(status.Load()); code != http.StatusOK {
			w.WriteHeader(code)
			return
		}

		fmt.Fprint(w, `{"rate":"512.30"}`)
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8090", nil))
}
