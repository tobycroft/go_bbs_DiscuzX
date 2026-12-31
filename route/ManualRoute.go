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
	// 搜索引擎 Spider 专用 HTML 接口：/spider/*，由 Nginx 按 UA 重写页面路径到此反代。
	forumcontroller.SpiderController(r)
}
