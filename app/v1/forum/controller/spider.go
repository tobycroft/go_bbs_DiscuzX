package controller

import (
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	forummodel "main.go/app/v1/forum/model"
	"main.go/extend/AossTempUrl"
)

/**
 * 搜索引擎 Spider 专用 HTML 接口（Nginx 按 UA 分流后反代到本路由）。
 *
 * 挂在 /v1 路由组下共用 /v1 前缀（/v1/spider/、/v1/spider/forum/:fid、/v1/spider/thread/:tid）：
 *  - 普通用户走 Nginx → Vue 静态站 → /v1/* JSON 接口；
 *  - Google / Bing 等 Spider 走 Nginx Rewrite：/thread/:tid → /v1/spider/thread/:tid
 *    等，再反代到本接口 → 从 Redis 读原始帖子数据（aoss://bucket/md5 引用）
 *    → 按 md5 批量签发图片地址 → simple HTML 拼接返回。
 *  - 页面 canonical 仍指向原样 URL（/thread/:tid），保证搜索引擎收录地址不变。
 *
 * 页面 HTML 不落 Redis：Redis 只存原始数据库内容，避免临时签名 URL 过期形成死链。
 */

// 与 deploy/nginx-spider-seo.conf.example 中的 map $http_user_agent 保持一致。
var spiderUAKeywords = []string{
	"googlebot", "google-inspectiontool", "bingbot", "bingpreview", "msnbot",
	"baiduspider", "yandexbot", "duckduckbot", "sogou", "360spider",
	"bytespider", "applebot", "slurp", "exabot", "facebot", "ia_archiver",
	"semrushbot", "ahrefsbot", "mj12bot", "dotbot", "petalbot",
}

var (
	// Go regexp 不支持反向引用，按标签名逐个编译成对移除。
	spiderBlockPairs = []*regexp.Regexp{
		regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`),
		regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style>`),
		regexp.MustCompile(`(?is)<iframe\b[^>]*>.*?</iframe>`),
		regexp.MustCompile(`(?is)<object\b[^>]*>.*?</object>`),
		regexp.MustCompile(`(?is)<embed\b[^>]*>.*?</embed>`),
	}
	spiderTagRe      = regexp.MustCompile(`(?is)<(script|style|iframe|object|embed|meta|link|base)\b[^>]*>`)
	spiderOnAttrRe   = regexp.MustCompile(`(?i)\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	spiderJSStringRe = regexp.MustCompile(`(?i)(href|src)\s*=\s*["']\s*javascript:[^"'>]*["']`)
)

// SpiderController 注册 /v1/spider 下的 Spider HTML 路由。
// 与其余 /v1 业务路由共用同一路由组，由 Nginx 按 UA 重写页面路径到此反代。
func SpiderController(router *gin.RouterGroup) {
	spider := router.Group("spider")
	spider.GET("", spiderHome)
	spider.GET("/", spiderHome)
	spider.GET("/forum/:fid", spiderForum)
	spider.GET("/thread/:tid", spiderThread)
}

// IsSpiderUA 判断 User-Agent 是否属于已知搜索引擎爬虫。
func IsSpiderUA(ua string) bool {
	lower := strings.ToLower(ua)
	if lower == "" {
		return false
	}
	for _, kw := range spiderUAKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func spiderGuard(c *gin.Context) bool {
	if !IsSpiderUA(c.GetHeader("User-Agent")) {
		c.String(http.StatusNotFound, "not found")
		return false
	}
	return true
}

func spiderOrigin(c *gin.Context) string {
	scheme := "https"
	if proto := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Proto"), ",")[0]); proto == "http" || proto == "https" {
		scheme = proto
	} else if c.Request.TLS == nil && !strings.Contains(c.Request.Host, ":433") {
		scheme = "http"
	}
	host := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(c.Request.Host)
	}
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

func spiderRespond(c *gin.Context, status int, body string) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	// CDN 缓存键通常不含 User-Agent：若 Spider HTML 允许公共缓存，普通用户会命中同一份
	// 缓存而看到后端拼接页而非 Vue SPA。因此禁止 CDN/浏览器缓存 Spider 响应；
	// 原始数据仍在 Redis 缓存中，回源成本很低（~30ms）。
	c.Header("Cache-Control", "private, no-store, must-revalidate")
	c.Header("Vary", "User-Agent")
	c.Header("X-Robots-Tag", "index, follow")
	c.String(status, body)
}

func spiderHTMLPage(origin, title, description, canonical, body string) string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"zh-CN\">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<title>" + html.EscapeString(title) + "</title>\n")
	if description != "" {
		b.WriteString("<meta name=\"description\" content=\"" + html.EscapeString(description) + "\">\n")
	}
	if canonical != "" {
		b.WriteString("<link rel=\"canonical\" href=\"" + html.EscapeString(canonical) + "\">\n")
	}
	b.WriteString(`<style>body{font-family:system-ui,-apple-system,"Segoe UI",sans-serif;line-height:1.7;max-width:920px;margin:0 auto;padding:24px;color:#222}h1{font-size:24px}a{color:#165dff}img{max-width:100%;height:auto}.meta{color:#666;font-size:13px}.post{border-top:1px solid #e5e7eb;padding:18px 0}.floor{color:#888;font-size:12px;margin-right:8px}</style>`)
	b.WriteString("\n</head>\n<body>\n")
	b.WriteString(body)
	b.WriteString("\n</body>\n</html>\n")
	return b.String()
}

// spiderSanitizeHTML 只保留静态可读内容，去掉脚本与事件属性，避免把可执行内容交给搜索引擎。
func spiderSanitizeHTML(raw string) string {
	s := raw
	for _, re := range spiderBlockPairs {
		s = re.ReplaceAllString(s, "")
	}
	s = spiderTagRe.ReplaceAllString(s, "")
	s = spiderOnAttrRe.ReplaceAllString(s, "")
	s = spiderJSStringRe.ReplaceAllString(s, "")
	return s
}

func spiderDateFormat(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func spiderHome(c *gin.Context) {
	if !spiderGuard(c) {
		return
	}
	origin := spiderOrigin(c)
	forums := forummodel.LoadSpiderHome()
	var b strings.Builder
	b.WriteString("<h1>论坛首页</h1>\n<ul>\n")
	for _, f := range forums {
		b.WriteString("<li><a href=\"" + html.EscapeString(origin+"/forum/"+strconv.FormatInt(f.Fid, 10)) + "\">" +
			html.EscapeString(f.Name) + "</a>")
		if f.Description != "" {
			b.WriteString(" - " + html.EscapeString(f.Description))
		}
		b.WriteString("</li>\n")
	}
	b.WriteString("</ul>\n")
	spiderRespond(c, http.StatusOK, spiderHTMLPage(origin, "论坛首页", "论坛版块列表", origin+"/", b.String()))
}

func spiderForum(c *gin.Context) {
	if !spiderGuard(c) {
		return
	}
	fid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil || fid <= 0 {
		spiderRespond(c, http.StatusNotFound, "")
		return
	}
	origin := spiderOrigin(c)
	name, items := forummodel.LoadSpiderForum(fid)
	if name == "" {
		spiderRespond(c, http.StatusNotFound, "")
		return
	}
	var b strings.Builder
	b.WriteString("<h1>" + html.EscapeString(name) + "</h1>\n<ul>\n")
	for _, item := range items {
		b.WriteString("<li><a href=\"" + html.EscapeString(origin+"/thread/"+strconv.FormatInt(item.Tid, 10)) + "\">" +
			html.EscapeString(item.Title) + "</a> <span class=\"meta\">" +
			html.EscapeString(item.AuthorName) + " · " + html.EscapeString(spiderDateFormat(item.Dateline)) +
			" · 回复 " + strconv.FormatInt(item.Replies, 10) + "</span></li>\n")
	}
	b.WriteString("</ul>\n")
	spiderRespond(c, http.StatusOK, spiderHTMLPage(origin, name+" - 论坛版块", name+" 主题列表", origin+"/forum/"+strconv.FormatInt(fid, 10), b.String()))
}

func spiderThread(c *gin.Context) {
	if !spiderGuard(c) {
		return
	}
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil || tid <= 0 {
		spiderRespond(c, http.StatusNotFound, "")
		return
	}
	origin := spiderOrigin(c)
	data := forummodel.LoadSpiderThread(tid)
	if data == nil {
		spiderRespond(c, http.StatusNotFound, "")
		return
	}

	// 一次性批量签发正文与附件里所有 aoss://bucket/md5 引用；MD5 已在 Redis 原始数据中，
	// 这里不做任何 MD5 计算，命中缓存时零外部请求。
	refs := []AossTempUrl.Ref{}
	refs = append(refs, AossTempUrl.RefsInHTML(data.ContentHTML)...)
	for _, p := range data.Posts {
		refs = append(refs, AossTempUrl.RefsInHTML(p.ContentHTML)...)
	}
	for _, a := range data.Attachments {
		refs = append(refs, AossTempUrl.Ref{Bucket: a.AossBucket, Hash: a.AossMD5})
	}
	signer := AossTempUrl.SignerFor(AossTempUrl.SignMany(refs))
	rewrite := func(raw string) string {
		if raw == "" {
			return ""
		}
		return AossTempUrl.RewriteHtmlWith(spiderSanitizeHTML(raw), signer)
	}

	canonical := origin + "/thread/" + strconv.FormatInt(tid, 10)
	var b strings.Builder
	b.WriteString("<h1>" + html.EscapeString(data.Title) + "</h1>\n")
	b.WriteString("<p class=\"meta\">作者：" + html.EscapeString(data.AuthorName) +
		" · 发表：" + html.EscapeString(spiderDateFormat(data.Dateline)) +
		" · 回复：" + strconv.FormatInt(data.Replies, 10) +
		" · 浏览：" + strconv.FormatInt(data.Views, 10) + "</p>\n")
	b.WriteString("<article class=\"post\">" + rewrite(data.ContentHTML) + "</article>\n")

	for i, p := range data.Posts {
		// 首帖正文已输出，避免搜索引擎看到重复内容；楼层仅输出回复。
		if p.Position <= 1 {
			continue
		}
		b.WriteString("<section class=\"post\" id=\"post-" + strconv.FormatInt(p.Pid, 10) + "\">\n")
		b.WriteString("<div class=\"meta\"><span class=\"floor\">#" + strconv.Itoa(i+1) + "</span>" +
			html.EscapeString(p.AuthorName) + " · " + html.EscapeString(spiderDateFormat(p.Dateline)) + "</div>\n")
		if p.Subject != "" {
			b.WriteString("<h2>" + html.EscapeString(p.Subject) + "</h2>\n")
		}
		b.WriteString("<div>" + rewrite(p.ContentHTML) + "</div>\n")
		b.WriteString("</section>\n")
	}

	if len(data.Attachments) > 0 {
		b.WriteString("<h2>附件</h2>\n<ul>\n")
		for _, a := range data.Attachments {
			u := signer(a.AossBucket, a.AossMD5)
			if u == "" {
				continue
			}
			b.WriteString("<li><a href=\"" + html.EscapeString(u) + "\">" + html.EscapeString(a.Name) + "</a></li>\n")
		}
		b.WriteString("</ul>\n")
	}

	description := data.Title
	if text := strings.TrimSpace(stripTags(data.ContentHTML)); text != "" {
		if len(text) > 200 {
			text = text[:200]
		}
		description = text
	}
	spiderRespond(c, http.StatusOK, spiderHTMLPage(origin, data.Title, description, canonical, b.String()))
}
