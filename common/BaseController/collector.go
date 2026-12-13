package BaseController

import (
	"crypto/subtle"
	"net/http"

	"github.com/gin-gonic/gin"
	"main.go/config/app_conf"
	"main.go/tuuz/RET"
)

// CollectorAuth 校验采集器共享令牌。令牌由后端配置提供，未配置时一律拒绝，
// 避免空令牌与空请求头相等导致鉴权绕过。
func CollectorAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		header_handler(c)
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		expected := app_conf.CollectorToken
		provided := c.GetHeader("X-Collector-Token")
		if expected == "" || provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			RET.Fail(c, 401, nil, "采集器鉴权失败")
			c.Abort()
			return
		}
		c.Next()
	}
}
