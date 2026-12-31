package route

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	Net "github.com/tobycroft/TuuzNet"
	"main.go/common/BaseController"
	"main.go/config/app_conf"
	v1 "main.go/route/v1"
)

func OnRoute(router *gin.Engine) {
	configureWSOrigin()
	// 前端直连后端域名，跨域请求（含 OPTIONS 预检）全局放行；需在路由前注册。
	router.Use(BaseController.CorsController())
	ManRoute(router)
	router.Any("/ws", func(c *gin.Context) {
		ws := Net.WsServer{}
		ws.NewServer(c.Writer, c.Request, c.Writer.Header())
	})
	version1 := router.Group("/v1")
	{
		version1.Use(PerfMiddleware(), RateLimitMiddleware(), BaseController.JSONBodyToForm(), gin.Recovery(), ForumGuard())
		version1.Any("/", func(context *gin.Context) {
			context.String(0, version1.BasePath())
		})
		v1.V1Router(version1)
	}
}

// configureWSOrigin 允许同源与 SECURE_ALLOW_ORIGINS 配置的来源建立 WebSocket。
func configureWSOrigin() {
	Net.CheckOrigin = func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host) {
			return true
		}
		for _, allowed := range app_conf.AllowOrigins {
			if strings.EqualFold(origin, allowed) {
				return true
			}
		}
		return false
	}
}
