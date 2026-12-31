package controller

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	forummodel "main.go/app/v1/forum/model"
)

// SitemapController 注册站点根路径的 robots.txt 与 sitemap（由 Nginx 反代到后端）。
func SitemapController(router *gin.Engine) {
	forummodel.EnsureForumSchema()
	router.GET("/robots.txt", robotsTxt)
	router.GET("/sitemap.xml", sitemapIndex)
	router.GET("/sitemap-forums.xml", sitemapForums)
	router.GET("/sitemap-threads/:page", sitemapThreads)
}

// sitemapBaseURL 优先用后台配置的站点地址，未配置时按当前请求域名推导。
func sitemapBaseURL(c *gin.Context) string {
	if base := forummodel.SitemapBaseURL(); base != "" {
		return base
	}
	scheme := "http"
	if proto := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Proto"), ",")[0]); proto == "https" || proto == "http" {
		scheme = proto
	} else if c.Request.TLS != nil {
		scheme = "https"
	}
	host := strings.TrimSpace(c.Request.Host)
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

// robots.txt 保持每次回源，确保规则修改后立即生效。
func setSitemapNoCache(c *gin.Context) {
	c.Header("Cache-Control", "no-cache, max-age=0, must-revalidate")
}

// sitemap 允许 CDN 短暂缓存：后端 Redis 已缓存 1 小时，边缘缓存 10 分钟不会造成数据陈旧。
// 之前使用 no-cache 导致 Gcore 每次抓取都回源，Google 并发拉取 67 个约 2MB 的
// 子 sitemap 时链路拥塞、出现近 19 秒慢请求，从而被 Search Console 判为「无法抓取」。
// sitemap 路径与 User-Agent 无关，缓存不会污染 Spider / SPA 分流。
func setSitemapCache(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=600, must-revalidate")
}

func robotsTxt(c *gin.Context) {
	setSitemapNoCache(c)
	c.Data(200, "text/plain; charset=utf-8", []byte(forummodel.RobotsTxt(sitemapBaseURL(c))))
}

func sitemapIndex(c *gin.Context) {
	setSitemapCache(c)
	body, ok := forummodel.SitemapIndexXML(sitemapBaseURL(c))
	if !ok {
		c.String(503, "sitemap temporarily unavailable")
		return
	}
	c.Data(200, "application/xml; charset=utf-8", []byte(body))
}

func sitemapForums(c *gin.Context) {
	setSitemapCache(c)
	body, ok := forummodel.SitemapForumsXML(sitemapBaseURL(c))
	if !ok {
		c.String(503, "sitemap temporarily unavailable")
		return
	}
	c.Data(200, "application/xml; charset=utf-8", []byte(body))
}

func sitemapThreads(c *gin.Context) {
	setSitemapCache(c)
	raw := strings.TrimSuffix(strings.TrimSpace(c.Param("page")), ".xml")
	page, err := strconv.Atoi(raw)
	if err != nil || page <= 0 {
		c.String(404, "sitemap not found")
		return
	}
	pages, ok := forummodel.SitemapThreadPages()
	if !ok {
		c.String(503, "sitemap temporarily unavailable")
		return
	}
	if page > pages {
		c.String(404, "sitemap not found")
		return
	}
	body, ok := forummodel.SitemapThreadsXML(sitemapBaseURL(c), page)
	if !ok {
		c.String(503, "sitemap temporarily unavailable")
		return
	}
	c.Data(200, "application/xml; charset=utf-8", []byte(body))
}
