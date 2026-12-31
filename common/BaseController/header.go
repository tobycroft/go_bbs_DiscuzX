package BaseController

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"main.go/common/BaseModel/TokenModel"
	"main.go/config/app_conf"
	"main.go/tuuz/RET"
)

func header_handler(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", c.Request.Header.Get("Origin"))
	c.Header("Access-Control-Allow-Headers", "*")
	c.Header("Access-Control-Allow-Credentials", "true")
	c.Header("Access-Control-Max-Age", "3600")
	c.Header("Access-Control-Allow-Methods:", "GET, POST, PATCH, PUT, DELETE")
	c.Header("X-XSS-Protection", "1; mode=block")
	c.Header("S-P-I", c.ClientIP())
	// 标准头便于经 CDN/Nginx 后核验 Gin 识别到的真实客户端 IP（S-P-* 可能被中间层隐藏）。
	c.Header("X-Client-IP", c.ClientIP())
	c.Header("S-P-H", c.Request.Host)
	c.Header("S-P-P", app_conf.Project)
	c.Header("S-P-M", app_conf.AppMode)
	c.Header("S-V-L", app_conf.Version_lowest)
	c.Header("S-V-C", app_conf.Version_current)
	c.Header("S-V-ED", app_conf.Version_end_date)
}

// authUIDContextKey 请求级登录态缓存键：同一次请求内鉴权只做一次 token 校验。
const authUIDContextKey = "auth_uid"

func markAuthUID(c *gin.Context, uid int64) {
	c.Set(authUIDContextKey, uid)
}

// AuthUID 仅在请求头 uid/token 通过校验时返回 UID，公开接口据此识别登录用户。
func AuthUID(c *gin.Context) int64 {
	if v, ok := c.Get(authUIDContextKey); ok {
		uid, _ := v.(int64)
		return uid
	}
	uid, err := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
	if err != nil || uid <= 0 {
		markAuthUID(c, 0)
		return 0
	}
	token := c.GetHeader("token")
	if token == "" || len(TokenModel.Api_find(uid, token)) == 0 {
		markAuthUID(c, 0)
		return 0
	}
	markAuthUID(c, uid)
	return uid
}

// CurrentUID 供已通过 LoginedController 的接口读取 UID，兼容 header/post 两种鉴权模式。
func CurrentUID(c *gin.Context) int64 {
	if uid := AuthUID(c); uid > 0 {
		return uid
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(c.PostForm("uid")), 10, 64)
	if err != nil || uid <= 0 {
		return 0
	}
	return uid
}

func header_auth(c *gin.Context) (ok bool, uid string, token string, debug string) {
	uid = c.GetHeader("uid")
	if uid == "" {
		c.JSON(RET.Ret_fail(-1, nil, "Header-[uid]"))
		return
	}
	token = c.GetHeader("token")
	if token == "" {
		c.JSON(RET.Ret_fail(-1, nil, "Header-[token]"))
		return
	}
	debug = c.GetHeader("debug")
	ok = true
	return
}
