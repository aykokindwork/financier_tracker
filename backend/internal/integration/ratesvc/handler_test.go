package ratesvc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

type fakeReader map[string]DayRates

func (f fakeReader) Days(_ context.Context, from, to time.Time) (map[string]DayRates, error) {
	out := map[string]DayRates{}
	eachDay(from, to, func(d time.Time) {
		if r := f[d.Format(dayLayout)]; r != nil {
			out[d.Format(dayLayout)] = r
		}
	})
	return out, nil
}

func (f fakeReader) Latest(context.Context) (time.Time, bool, error) {
	last := ""
	for d := range f {
		last = max(last, d)
	}

	if last == "" {
		return time.Time{}, false, nil
	}

	return date(last), true, nil
}

type fakeRequester struct{ days []time.Time }

func (f *fakeRequester) Request(days []time.Time) { f.days = append(f.days, days...) }

func get(t *testing.T, store rateReader, path string) (int, map[string]any, []time.Time) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	asked := &fakeRequester{}
	engine := httpx.NewEngine()
	(&Handler{store: store, loader: asked}).Register(engine)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), w.Body.String())
	return w.Code, body, asked.days
}

func TestPeriod(t *testing.T) {
	store := fakeReader{"2020-02-28": {"USD": "376.5"}}
	code, body, asked := get(t, store, "/rates?from=2020-02-27&to=2020-02-29")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "KZT", body["base"])
	require.Equal(t, map[string]any{"2020-02-28": map[string]any{"USD": "376.5"}}, body["days"])
	require.Equal(t, []any{"2020-02-27", "2020-02-29"}, body["missing"])
	require.Equal(t, []time.Time{date("2020-02-27"), date("2020-02-29")}, asked)

	// Завтрашнего курса ещё не существует: он не «пропущен» и банк о нём не спрашиваем.
	now := today()
	code, body, asked = get(t, store, "/rates?from="+now.Format(dayLayout)+"&to="+now.AddDate(0, 0, 5).Format(dayLayout))
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, []any{now.Format(dayLayout)}, body["missing"])
	require.Equal(t, []time.Time{now}, asked)

	for _, q := range []string{"", "?from=2020-01-01", "?from=2020-01-02&to=2020-01-01", "?from=2020-01-01&to=2020-02-10",
		"?from=1999-12-31&to=2000-01-01", "?from=31.12.2020&to=31.12.2020"} {
		code, _, asked = get(t, store, "/rates"+q)
		require.Equal(t, http.StatusBadRequest, code, q)
		require.Empty(t, asked)
	}
}

func TestPair(t *testing.T) {
	now := today().Format(dayLayout)
	store := fakeReader{now: {"USD": "450", "EUR": "495", "UZS": "0.0375"}}
	for path, want := range map[string]string{
		"/rate?from=USD&to=KZT": "450",
		"/rate?from=EUR&to=USD": "1.1",
		"/rate?from=USD&to=UZS": "12000",
		"/rate?from=KZT&to=USD": "0.002222222222",
		"/rate?from=KZT&to=KZT": "1",
	} {
		code, body, _ := get(t, store, path)
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, want, body["rate"], path)
	}

	code, body, _ := get(t, store, "/rate?from=ZZZ&to=KZT")
	require.Equal(t, http.StatusNotFound, code)
	require.Equal(t, "rate_unknown_currency", body["error"].(map[string]any)["code"])

	code, _, _ = get(t, store, "/rate?from=us&to=KZT")
	require.Equal(t, http.StatusBadRequest, code)

	for _, empty := range []fakeReader{{}, {"2020-01-01": {"USD": "380"}}} { // пусто или слишком старый курс
		code, _, _ = get(t, empty, "/rate?from=USD&to=KZT")
		require.Equal(t, http.StatusServiceUnavailable, code)
	}
}
