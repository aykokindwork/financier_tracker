package httpx

import "github.com/gin-gonic/gin"

func NewEngine() *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery(), gin.Logger(), ErrorHandler())
	return r
}
