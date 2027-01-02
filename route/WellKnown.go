package route

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"main.go/extend/Passkey"
)

// registerWellKnown 提供原生 App 与 Web 域名关联文件（禁止重定向，Content-Type 固定 application/json）。
// 未配置 App ID / 包名与签名指纹时返回 404。
func registerWellKnown(r *gin.Engine) {
	r.GET("/.well-known/apple-app-site-association", func(c *gin.Context) {
		body := Passkey.AppleAppSiteAssociation()
		if body == "" {
			c.Status(http.StatusNotFound)
			return
		}
		c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(body))
	})
	r.GET("/.well-known/assetlinks.json", func(c *gin.Context) {
		body := Passkey.AndroidAssetLinks()
		if body == "" {
			c.Status(http.StatusNotFound)
			return
		}
		c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(body))
	})
}
