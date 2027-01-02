package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// SameOrigin отклоняет запросы, которые браузер отправил со страницы чужого сайта.
// Иначе такая страница могла бы незаметно ввести человека в чужой аккаунт.
// Запросы не из браузера (curl, приложения) проходят.
func SameOrigin() gin.HandlerFunc {
	check := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		if check.Check(c.Request) != nil {
			_ = c.Error(apperr.ErrCrossOrigin)
			c.Abort()
		}
	}
}
