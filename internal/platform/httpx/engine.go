package httpx

import "github.com/gin-gonic/gin"

func NewEngine(mw ...gin.HandlerFunc) *gin.Engine {
	r := gin.New()
	r.Use(
		gin.Recovery(),
		gin.Logger(),
	)
	r.Use(mw...)
	r.Use(ErrorHandler())

	return r
}
