package controller

import (
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	forummodel "main.go/app/v1/forum/model"
	systemparam "main.go/common/BaseModel/SystemParamModel"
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
	// 旧 Discuz 链接（/forum.php?mod=viewthread&tid=... 等）由 Nginx 按 UA 重写到此，
	// 解析 mod/tid/fid 后复用同一套 simple HTML 输出。
	spider.GET("/legacy", spiderLegacy)
}

// parseLegacyTarget 解析旧 Discuz 查询参数为目标类型与数字 ID。
func parseLegacyTarget(mod, tid, fid string) (string, int64) {
	switch strings.ToLower(strings.TrimSpace(mod)) {
	case "viewthread":
		if id, err := strconv.ParseInt(strings.TrimSpace(tid), 10, 64); err == nil && id > 0 {
			return "thread", id
		}
	case "forumdisplay":
		if id, err := strconv.ParseInt(strings.TrimSpace(fid), 10, 64); err == nil && id > 0 {
			return "forum", id
		}
	}
	return "", 0
}

func spiderLegacy(c *gin.Context) {
	if !spiderGuard(c) {
		spiderNotFound(c)
		return
	}
	kind, id := parseLegacyTarget(c.Query("mod"), c.Query("tid"), c.Query("fid"))
	switch kind {
	case "thread":
		c.Params = gin.Params{{Key: "tid", Value: strconv.FormatInt(id, 10)}}
		spiderThread(c)
	case "forum":
		c.Params = gin.Params{{Key: "fid", Value: strconv.FormatInt(id, 10)}}
		spiderForum(c)
	default:
		spiderHome(c)
	}
}

// SpiderNoRoute 注册在 Engine.NoRoute：Gin 的 catch-all 不能与同组静态路由共存，
// 因此由 NoRoute 兜底所有未命中的 /v1/spider/* 请求，统一返回带完整 SEO 标签的 404 HTML，
// 避免默认纯文本 404 触发 Bing 的 Title/Description/Language/H1 全缺失。
func isSpiderPath(path string) bool {
	return path == "/v1/spider" || strings.HasPrefix(path, "/v1/spider/")
}

func SpiderNoRoute(c *gin.Context) {
	if isSpiderPath(c.Request.URL.Path) {
		spiderNotFound(c)
		return
	}
	c.Status(http.StatusNotFound)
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

// spiderGuard 只判断 UA；拒绝时由调用方统一输出带完整 SEO 标签的 404 HTML。
func spiderGuard(c *gin.Context) bool {
	return IsSpiderUA(c.GetHeader("User-Agent"))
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
	if status >= 400 {
		c.Header("X-Robots-Tag", "noindex, follow")
	} else {
		c.Header("X-Robots-Tag", "index, follow")
	}
	c.String(status, body)
}

// spiderSiteInfo 保存后台配置的站点名称、SEO 描述、页脚内容、搜索引擎验证标签与 SEO 专项设置，
// 所有 simple HTML 页面统一带上，避免首页/帖子页缺少站点标识与 description。
type spiderSiteInfo struct {
	name        string
	description string
	footer      string
	verifyMeta  string
	seo         map[string]string
}

func defaultSpiderSiteInfo() spiderSiteInfo {
	return spiderSiteInfo{
		name:        systemparam.DefaultSiteName,
		description: systemparam.DefaultSiteDescription,
		seo:         systemparam.SEOSettings(),
	}
}

func loadSpiderSiteInfo() spiderSiteInfo {
	settings := systemparam.SiteSettings()
	return spiderSiteInfo{
		name:        settings["site_name"],
		description: settings["site_description"],
		footer:      settings["site_footer"],
		verifyMeta:  settings["site_verify_meta"],
		seo:         systemparam.SEOSettings(),
	}
}

func (s spiderSiteInfo) seoValue(key, fallback string) string {
	if v := strings.TrimSpace(s.seo[key]); v != "" {
		return v
	}
	return fallback
}

// canonicalOrigin 返回用于 canonical、站内链接与页脚链接的站点地址；
// 后台未配置规范地址时按请求域名推导，兼容 demo 与正式站共用同一套代码。
func (s spiderSiteInfo) canonicalOrigin(requestOrigin string) string {
	if v := strings.TrimSpace(s.seo[systemparam.SeoKeySiteURL]); v != "" {
		return v
	}
	return requestOrigin
}

func (s spiderSiteInfo) language() string {
	return s.seoValue(systemparam.SeoKeyLanguage, systemparam.DefaultSiteLanguage)
}

func (s spiderSiteInfo) separator() string {
	return s.seoValue(systemparam.SeoKeyTitleSeparator, systemparam.DefaultTitleSeparator)
}

func (s spiderSiteInfo) supplement() string {
	return s.seoValue(systemparam.SeoKeyDescSupplement, seoDescriptionSupplement)
}

func (s spiderSiteInfo) titleSuffix(title string) string {
	if title == "" {
		return s.name
	}
	sep := s.separator()
	if sep == "_" || sep == "·" {
		return title + sep + s.name
	}
	return title + " " + sep + " " + s.name
}

func (s spiderSiteInfo) intLimit(key string, min, max, def int) int {
	n, ok := systemparam.NormalizeSpiderLimit(s.seo[key], min, max, def)
	if !ok {
		return def
	}
	return n
}

// spiderHTMLPage 输出完整的 SEO simple HTML：
// html lang + language/content-language meta（覆盖 Bing 的 Meta Language 检查）、
// title、description、canonical、后台验证标签、正文与带站点名称/描述/自定义页脚内容的 footer。
// title/description 为空时回退站点名称/描述，保证四项核心 SEO 标签永不缺失。
func spiderHTMLPage(origin, title, description, canonical, body string) string {
	return spiderHTMLPageWithSite(loadSpiderSiteInfo(), origin, title, description, canonical, body)
}

const (
	// Bing 的 Meta Description 舒适区约为 50-160 字符；中文按字符计留出安全余量，统一归一到 70-120 字符。
	seoDescriptionMin        = 70
	seoDescriptionMax        = 120
	seoDescriptionSupplement = "搜同-亚洲大型同志论坛（www.stboy.net）原版内容镜像归档，按原站版块与主题结构保存公开帖子，供不便访问原站的用户浏览查阅；本站仅作镜像备份，不发布原创内容、不提供注册与发帖服务。"
)

// spiderMetaDescription 组合站点描述、站点名称与页面摘要，归一到 Bing 推荐长度区间。
// 站点信息在前保证所有页面都带站点名称与 description，页面摘要在后保证各页面描述有区分度；
// 过短时补站点通用介绍，过长时按字符截断（并为站点名称预留空间），
// 避免触发「Meta Description too long or too short」。
func spiderMetaDescription(site spiderSiteInfo, pageSummary string) string {
	clean := func(s string) string {
		return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	}
	name := clean(site.name)
	descSite := clean(site.description)
	summary := clean(pageSummary)
	if summary == name || summary == descSite {
		summary = ""
	}
	lead := make([]string, 0, 2)
	if descSite != "" {
		maxDesc := seoDescriptionMax
		if name != "" {
			maxDesc = seoDescriptionMax - len([]rune(name)) - 3
		}
		if runes := []rune(descSite); len(runes) > maxDesc {
			descSite = string(runes[:maxDesc])
		}
		lead = append(lead, descSite)
	}
	if name != "" {
		lead = append(lead, name)
	}
	desc := strings.Join(lead, " - ")
	if summary != "" {
		if desc != "" {
			desc += " - " + summary
		} else {
			desc = summary
		}
	}
	if runes := []rune(desc); len(runes) > seoDescriptionMax {
		desc = strings.TrimRight(string(runes[:seoDescriptionMax]), " -，,、。;；：:")
	}
	for n := len([]rune(desc)); n < seoDescriptionMin; {
		remain := seoDescriptionMin - n
		sup := []rune(site.supplement())
		if remain > len(sup) {
			remain = len(sup)
		}
		if desc != "" {
			desc += " " + string(sup[:remain])
		} else {
			desc = string(sup[:remain])
		}
		n = len([]rune(desc))
	}
	return strings.TrimSpace(desc)
}

func spiderHTMLPageWithSite(site spiderSiteInfo, origin, title, description, canonical, body string) string {
	if site.name == "" {
		site.name = systemparam.DefaultSiteName
	}
	if site.description == "" {
		site.description = systemparam.DefaultSiteDescription
	}
	if title == "" {
		title = site.name
	}
	description = spiderMetaDescription(site, description)
	lang := html.EscapeString(site.language())
	origin = site.canonicalOrigin(origin)
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"" + lang + "\">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<meta name=\"language\" content=\"" + lang + "\">\n")
	b.WriteString("<meta http-equiv=\"content-language\" content=\"" + lang + "\">\n")
	b.WriteString("<title>" + html.EscapeString(title) + "</title>\n")
	b.WriteString("<meta name=\"description\" content=\"" + html.EscapeString(description) + "\">\n")
	if keywords := strings.TrimSpace(site.seo[systemparam.SeoKeyKeywords]); keywords != "" {
		b.WriteString("<meta name=\"keywords\" content=\"" + html.EscapeString(keywords) + "\">\n")
	}
	if canonical != "" {
		// 调用方已用 canonicalOrigin 生成 canonical（含路径），此处直接输出，避免丢失路径。
		b.WriteString("<link rel=\"canonical\" href=\"" + html.EscapeString(canonical) + "\">\n")
	}
	if site.verifyMeta != "" {
		b.WriteString(site.verifyMeta + "\n")
	}
	b.WriteString(`<style>body{font-family:system-ui,-apple-system,"Segoe UI",sans-serif;line-height:1.7;max-width:920px;margin:0 auto;padding:24px;color:#222}h1{font-size:24px}a{color:#165dff}img{max-width:100%;height:auto}.meta,.site-desc,.site-footer{color:#666;font-size:13px}.post{border-top:1px solid #e5e7eb;padding:18px 0}.floor{color:#888;font-size:12px;margin-right:8px}.site-desc{margin:4px 0 20px}.site-footer{margin-top:32px;padding-top:16px;border-top:1px solid #e5e7eb}.site-footer-custom{white-space:pre-line;margin-top:6px;line-height:1.8}</style>`)
	b.WriteString("\n</head>\n<body>\n")
	b.WriteString(body)
	b.WriteString("\n<footer class=\"site-footer\"><a href=\"" + html.EscapeString(origin+"/") + "\">" +
		html.EscapeString(site.name) + "</a> · " + html.EscapeString(site.description) +
		" · <a href=\"" + html.EscapeString(origin+"/sitemap.html") + "\">站点地图</a>")
	if icp := strings.TrimSpace(site.seo[systemparam.SeoKeyICP]); icp != "" {
		b.WriteString(" · " + html.EscapeString(icp))
	}
	// 后台「Footer 内容」按纯文本转义输出，支持换行；与 SPA 的 {{ siteFooter }} 展示口径一致。
	if custom := strings.TrimSpace(site.footer); custom != "" {
		b.WriteString("\n<div class=\"site-footer-custom\">" + html.EscapeString(custom) + "</div>")
	}
	b.WriteString("</footer>\n")
	b.WriteString("</body>\n</html>\n")
	return b.String()
}

// spiderNotFound 统一 404/非法参数响应：仍是完整 simple HTML（含 title/description/language/h1），
// 而不是纯文本或空 body，避免搜索引擎诊断报四类标签同时缺失。
func spiderNotFound(c *gin.Context) {
	spiderNotFoundWithSite(c, loadSpiderSiteInfo())
}

func spiderNotFoundWithSite(c *gin.Context, site spiderSiteInfo) {
	body := "<h1>页面未找到</h1>\n<p>该页面不存在或已被删除。</p>\n"
	page := spiderHTMLPageWithSite(site, spiderOrigin(c), site.titleSuffix("页面未找到"), "", "", body)
	spiderRespond(c, http.StatusNotFound, page)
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
		spiderNotFound(c)
		return
	}
	site := loadSpiderSiteInfo()
	origin := site.canonicalOrigin(spiderOrigin(c))
	// 搜索引擎访问首页时直接展示完整 HTML 站点地图（独立公开缓存体系，不受登录态影响）。
	// 缓存不可用时降级为原有版块列表，避免首页返回 503。
	if body, status := forummodel.SitemapHTMLPage(origin, 1, "/", site.name, site.description); status == 200 {
		c.Header("Cache-Control", "private, no-store, must-revalidate")
		c.Header("Vary", "User-Agent")
		c.Header("X-Robots-Tag", "index, follow")
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
		return
	}
	forums := forummodel.LoadSpiderHome()
	var b strings.Builder
	b.WriteString("<h1>" + html.EscapeString(site.name) + "</h1>\n")
	b.WriteString("<p class=\"site-desc\">" + html.EscapeString(site.description) + "</p>\n")
	b.WriteString("<ul>\n")
	for _, f := range forums {
		b.WriteString("<li><a href=\"" + html.EscapeString(origin+"/forum/"+strconv.FormatInt(f.Fid, 10)) + "\">" +
			html.EscapeString(f.Name) + "</a>")
		if f.Description != "" {
			b.WriteString(" - " + html.EscapeString(f.Description))
		}
		b.WriteString("</li>\n")
	}
	b.WriteString("</ul>\n")
	spiderRespond(c, http.StatusOK, spiderHTMLPageWithSite(site, origin, site.name, "", origin+"/", b.String()))
}

func spiderForum(c *gin.Context) {
	if !spiderGuard(c) {
		spiderNotFound(c)
		return
	}
	fid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil || fid <= 0 {
		spiderNotFound(c)
		return
	}
	site := loadSpiderSiteInfo()
	origin := site.canonicalOrigin(spiderOrigin(c))
	name, items := forummodel.LoadSpiderForum(fid)
	if name == "" {
		spiderNotFound(c)
		return
	}
	if max := site.intLimit(systemparam.SeoKeyForumTopicsLimit,
		systemparam.SpiderForumTopicsMin, systemparam.SpiderForumTopicsMax, systemparam.DefaultSpiderForumTopics); len(items) > max {
		items = items[:max]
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
	spiderRespond(c, http.StatusOK, spiderHTMLPageWithSite(site, origin, site.titleSuffix(name), name+" 主题列表", origin+"/forum/"+strconv.FormatInt(fid, 10), b.String()))
}

func spiderThread(c *gin.Context) {
	if !spiderGuard(c) {
		spiderNotFound(c)
		return
	}
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil || tid <= 0 {
		spiderNotFound(c)
		return
	}
	site := loadSpiderSiteInfo()
	origin := site.canonicalOrigin(spiderOrigin(c))
	data := forummodel.LoadSpiderThread(tid)
	if data == nil {
		spiderNotFound(c)
		return
	}
	posts := data.Posts
	if max := site.intLimit(systemparam.SeoKeyThreadPostsLimit,
		systemparam.SpiderThreadPostsMin, systemparam.SpiderThreadPostsMax, systemparam.DefaultSpiderThreadPosts) + 1; len(posts) > max {
		posts = posts[:max]
	}

	// 一次性批量签发正文与附件里所有 aoss://bucket/md5 引用；MD5 已在 Redis 原始数据中，
	// 这里不做任何 MD5 计算，命中缓存时零外部请求。
	refs := []AossTempUrl.Ref{}
	refs = append(refs, AossTempUrl.RefsInHTML(data.ContentHTML)...)
	for _, p := range posts {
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

	for i, p := range posts {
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

	// 帖子页同时带 thread title（title + h1）、正文摘要与后台配置的站点名称和 description
	// （title 后缀、meta description、footer），并归一 description 长度避免 Bing 报过长/过短。
	summary := data.Title
	if text := strings.TrimSpace(html.UnescapeString(stripTags(data.ContentHTML))); text != "" {
		runes := []rune(text)
		if len(runes) > 60 {
			runes = runes[:60]
		}
		summary = data.Title + "：" + string(runes)
	}
	spiderRespond(c, http.StatusOK, spiderHTMLPageWithSite(site, origin, site.titleSuffix(data.Title), summary, canonical, b.String()))
}
