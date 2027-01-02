package delivery

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// refreshCookie: с приставкой __Host- браузер примет cookie только по HTTPS (или с localhost),
// и соседний поддомен не сможет её подменить.
const refreshCookie = "__Host-refresh_token"

func setRefreshCookie(c *gin.Context, token string, ttl time.Duration) {
	writeRefreshCookie(c, token, int(ttl.Seconds()))
}

func clearRefreshCookie(c *gin.Context) { writeRefreshCookie(c, "", -1) }

func writeRefreshCookie(c *gin.Context, token string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true, // код на странице её не прочитает
		Secure:   true,
		SameSite: http.SameSiteStrictMode, // запросы с чужих сайтов уходят без неё
	})
}
