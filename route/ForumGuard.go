package route

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	adminmodel "main.go/app/v1/admin/model"
	"main.go/common/BaseModel/ForumStatus"
	"main.go/common/BaseModel/TokenModel"
	"main.go/tuuz/RET"
)

// ForumGuard 论坛关闭时只放行登录所需接口与站点状态接口，
// 其余请求必须是已登录的管理员，避免普通用户继续读写论坛数据。
func ForumGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodOptions || !ForumStatus.Closed() {
			c.Next()
			return
		}
		path := c.FullPath()
		if path == "" {
			path = c.Request.URL.Path
		}
		switch path {
		case "/v1/", "/v1/auth/captcha", "/v1/auth/login", "/v1/auth/logout",
			"/v1/auth/passkey/login/options", "/v1/auth/passkey/login/verify", "/v1/forum/site",
			"/v1/collector/ingest", "/v1/collector/tid-exists", "/v1/collector/all-tids":
			// collector 接口是采集器机机调用，论坛关闭时也必须放行，
			// 否则采集端全量对账/补推会被 503 拦下，漏帖无法自动修复。
			c.Next()
			return
		}
		uid, err := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
		token := c.GetHeader("token")
		if err == nil && uid > 0 && token != "" && len(TokenModel.Api_find(uid, token)) > 0 && adminmodel.IsAdmin(uid) {
			c.Next()
			return
		}
		RET.Fail(c, 503, "ForumClosed", "论坛已关闭，仅管理员可访问")
		c.Abort()
	}
}
