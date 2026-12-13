package route

import (
	"github.com/gin-gonic/gin"
	Net "github.com/tobycroft/TuuzNet"
	"main.go/common/BaseController"
	v1 "main.go/route/v1"
)

func OnRoute(router *gin.Engine) {
	ManRoute(router)
	router.Any("/ws", func(c *gin.Context) {
		ws := Net.WsServer{}
		ws.NewServer(c.Writer, c.Request, c.Writer.Header())
	})
	version1 := router.Group("/v1")
	{
		version1.Use(BaseController.JSONBodyToForm(), gin.Recovery())
		version1.Any("/", func(context *gin.Context) {
			context.String(0, version1.BasePath())
		})
		v1.V1Router(version1)
	}
}
