package route

import (
	"github.com/gin-gonic/gin"
	forumcontroller "main.go/app/v1/forum/controller"
)

/*
if you think current route is not good to modify
you can register every each route on here
*/
func ManRoute(r *gin.Engine) {
	// robots.txt / sitemap 由 Nginx 反代到后端动态生成，不走 /v1 前缀。
	forumcontroller.SitemapController(r)
	// WebAuthn 原生通行密钥关联域文件（iOS AASA / Android assetlinks.json）。
	registerWellKnown(r)
	// /v1/spider/* 未命中路由时返回带完整 SEO 标签的 404 HTML，而非 Gin 默认纯文本。
	r.NoRoute(forumcontroller.SpiderNoRoute)
}
