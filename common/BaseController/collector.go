package BaseController

import (
	"crypto/subtle"
	"net/http"

	"github.com/gin-gonic/gin"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/config/app_conf"
	"main.go/tuuz/RET"
)

// CollectorAuth 校验采集器共享令牌。后台配置的令牌优先，未配置时回退部署级
// conf.ini/环境变量；两者都为空时一律拒绝，避免空令牌与空请求头相等导致绕过。
// 后台关闭采集器写入后，ingest 直接拒绝，令牌仍保留便于随时恢复。
func CollectorAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		header_handler(c)
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		if !SystemParamModel.CollectorEnabled() {
			RET.Fail(c, 403, nil, "采集器写入已关闭")
			c.Abort()
			return
		}

		expected := SystemParamModel.CollectorToken()
		if expected == "" {
			expected = app_conf.CollectorToken
		}
		provided := c.GetHeader("X-Collector-Token")
		if expected == "" || provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			RET.Fail(c, 401, nil, "采集器鉴权失败")
			c.Abort()
			return
		}
		c.Next()
	}
}
