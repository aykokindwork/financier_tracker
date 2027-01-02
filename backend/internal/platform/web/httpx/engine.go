package httpx

import "github.com/gin-gonic/gin"

func NewEngine(mw ...gin.HandlerFunc) *gin.Engine {
	r := gin.New()
	// По умолчанию Gin верит заголовку X-Forwarded-For от кого угодно, и IP можно подделать.
	// Появится nginx или другой прокси: указать здесь его адрес, иначе IP у всех будет один.
	_ = r.SetTrustedProxies(nil) // nil ошибки не даёт
	r.Use(
		gin.Recovery(),
	)
	r.Use(mw...)
	r.Use(ErrorHandler())

	return r
}
