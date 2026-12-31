package BaseController

import (
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"net/http"
)

func CommonController() gin.HandlerFunc {
	return func(c *gin.Context) {
		header_handler(c)
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func CorsController() gin.HandlerFunc {
	conf := cors.DefaultConfig()
	conf.AllowAllOrigins = true
	conf.AllowHeaders = []string{"Origin", "Content-Type", "Accept", "uid", "token", "Authorization", "X-Requested-With"}
	// 鉴权走 uid/token 请求头而非 Cookie：必须关闭凭据放行，避免 "Allow-Origin: * + Allow-Credentials: true" 组合。
	conf.AllowCredentials = false
	conf.AllowMethods = []string{"POST", "GET", "OPTIONS", "PUT", "PATCH", "DELETE"}
	conf.ExposeHeaders = []string{"X-Process-Time", "X-SQL-Time"}
	return cors.New(conf)
}
