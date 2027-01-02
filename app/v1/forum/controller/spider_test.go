package controller

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	systemparam "main.go/common/BaseModel/SystemParamModel"
)

var metaDescriptionRe = regexp.MustCompile(`<meta name="description" content="([^"]*)">`)

func assertMetaDescriptionRange(t *testing.T, page string, contains ...string) {
	t.Helper()
	m := metaDescriptionRe.FindStringSubmatch(page)
	if len(m) < 2 {
		t.Fatalf("页面缺少 meta description: %s", page[:min(len(page), 400)])
	}
	desc := m[1]
	if n := len([]rune(desc)); n < seoDescriptionMin || n > seoDescriptionMax {
		t.Errorf("meta description 长度=%d，应在 [%d,%d]: %q", n, seoDescriptionMin, seoDescriptionMax, desc)
	}
	for _, want := range contains {
		if !strings.Contains(desc, want) {
			t.Errorf("meta description 缺少 %q: %q", want, desc)
		}
	}
}

func TestIsSpiderUA(t *testing.T) {
	cases := []struct {
		ua   string
		want bool
	}{
		{"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", true},
		{"Mozilla/5.0 (compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm)", true},
		{"Mozilla/5.0 (compatible; Baiduspider/2.0; +http://www.baidu.com/search/spider.html)", true},
		{"Mozilla/5.0 (compatible; Google-InspectionTool/1.0;)", true},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36", false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsSpiderUA(c.ua); got != c.want {
			t.Errorf("IsSpiderUA(%q) = %v, want %v", c.ua, got, c.want)
		}
	}
}

func TestSpiderSanitizeHTML(t *testing.T) {
	raw := `<p>正文<script>alert(1)</script><img src="aoss://stb_forum/` + strings.Repeat("a", 32) + `" onerror="x"></p><iframe src="evil"></iframe>`
	got := spiderSanitizeHTML(raw)
	if strings.Contains(got, "alert") || strings.Contains(got, "onerror") || strings.Contains(got, "iframe") {
		t.Fatalf("危险内容未清理: %s", got)
	}
	if !strings.Contains(got, "正文") || !strings.Contains(got, "aoss://stb_forum/") {
		t.Fatalf("正文或 AOSS 引用被误删: %s", got)
	}
}

func TestSpiderHTMLPage(t *testing.T) {
	site := spiderSiteInfo{
		name:        "搜同社区",
		description: "搜同社区站点描述",
		verifyMeta:  `<meta name="google-site-verification" content="abc" />`,
	}
	page := spiderHTMLPageWithSite(site, "https://b.tuuz.cc", "标题 <A> - 搜同社区", "搜同社区站点描述", "https://b.tuuz.cc/thread/1", "<h1>内容</h1>")
	for _, want := range []string{
		"<!DOCTYPE html>", `<html lang="zh-CN">`,
		`<meta name="language" content="zh-CN">`,
		`<meta http-equiv="content-language" content="zh-CN">`,
		"标题 &lt;A&gt; - 搜同社区",
		`rel="canonical" href="https://b.tuuz.cc/thread/1"`,
		`<meta name="google-site-verification" content="abc" />`,
		"<h1>内容</h1>",
		`<footer class="site-footer"><a href="https://b.tuuz.cc/">搜同社区</a> · 搜同社区站点描述`,
		`<a href="https://b.tuuz.cc/sitemap.html">站点地图</a></footer>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("页面缺少 %q", want)
		}
	}
	assertMetaDescriptionRange(t, page, "搜同社区站点描述", "搜同社区")
}

func TestSpiderHTMLPageFooterAndVerifyMeta(t *testing.T) {
	site := spiderSiteInfo{
		name:        "搜同社区",
		description: "搜同社区站点描述",
		footer:      "站长留言 <script>alert(1)</script>\n镜像归档 · 仅供浏览",
		verifyMeta:  `<meta name="google-site-verification" content="abc" />`,
	}
	page := spiderHTMLPageWithSite(site, "https://b.tuuz.cc", "标题", "", "", "<h1>内容</h1>")
	for _, want := range []string{
		`<meta name="google-site-verification" content="abc" />`,
		`<div class="site-footer-custom">站长留言 &lt;script&gt;alert(1)&lt;/script&gt;` + "\n" + `镜像归档 · 仅供浏览</div>`,
		`.site-footer-custom{white-space:pre-line`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("页面缺少 %q", want)
		}
	}
	if strings.Contains(page, "<script>alert(1)</script>") {
		t.Error("自定义 footer 必须按纯文本转义，不能输出可执行标签")
	}
}

func TestSpiderMetaDescription(t *testing.T) {
	site := spiderSiteInfo{name: "搜同社区", description: "搜同社区站点描述"}
	cases := []struct {
		name    string
		site    spiderSiteInfo
		summary string
		want    []string
	}{
		{"短站点描述补足", site, "", []string{"搜同社区站点描述", "搜同社区"}},
		{"帖子摘要拼接", site, "打篮球的高中生：那时候我十七岁，在读高一", []string{"搜同社区站点描述", "搜同社区", "打篮球的高中生"}},
		{"空站点信息回退", spiderSiteInfo{}, "标题", []string{"DiscuzX 社区"}},
		{"超长描述截断", spiderSiteInfo{name: "搜同社区", description: strings.Repeat("论坛描述", 100)}, "标题", []string{"搜同社区"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page := spiderHTMLPageWithSite(tc.site, "https://b.tuuz.cc", "标题", tc.summary, "", "<h1>正文</h1>")
			assertMetaDescriptionRange(t, page, tc.want...)
		})
	}
}

func TestSpiderHTMLPageFallbackSiteInfo(t *testing.T) {
	// title/description 为空或站点信息缺失时也必须输出非空四项 SEO 标签。
	page := spiderHTMLPageWithSite(spiderSiteInfo{}, "https://b.tuuz.cc", "", "", "", "<h1>正文</h1>")
	for _, want := range []string{"<title>DiscuzX 社区</title>", `<meta name="description" content="`, "<h1>正文</h1>", `<html lang="zh-CN">`} {
		if !strings.Contains(page, want) {
			t.Errorf("回退页面缺少 %q", want)
		}
	}
}

func TestSpiderNotFoundWithSite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/spider/thread/999999", nil)
	c.Request.Host = "stboy.tuuz.fun"
	spiderNotFoundWithSite(c, spiderSiteInfo{name: "搜同社区", description: "搜同社区站点描述"})
	if w.Code != http.StatusNotFound {
		t.Fatalf("status=%d, want 404", w.Code)
	}
	if got := w.Header().Get("X-Robots-Tag"); got != "noindex, follow" {
		t.Errorf("404 X-Robots-Tag=%q, want noindex, follow", got)
	}
	body := w.Body.String()
	for _, want := range []string{"<title>页面未找到 - 搜同社区</title>", "<h1>页面未找到</h1>", `<meta name="language" content="zh-CN">`} {
		if !strings.Contains(body, want) {
			t.Errorf("404 页面缺少 %q", want)
		}
	}
	assertMetaDescriptionRange(t, body, "搜同社区站点描述", "搜同社区")
}

func TestSpiderGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		ua   string
		want bool
	}{
		{"Mozilla/5.0 (compatible; Googlebot/2.1;)", true},
		{"Mozilla/5.0 Chrome/120.0", false},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/thread/1", nil)
		c.Request.Header.Set("User-Agent", tc.ua)
		if got := spiderGuard(c); got != tc.want {
			t.Errorf("UA=%q spiderGuard=%v, want %v", tc.ua, got, tc.want)
		}
		if !tc.want {
			spiderNotFoundWithSite(c, defaultSpiderSiteInfo())
			if w.Code != http.StatusNotFound {
				t.Errorf("非 Spider UA 状态码=%d, want 404", w.Code)
			}
			if !strings.Contains(w.Body.String(), "<h1>页面未找到</h1>") {
				t.Errorf("非 Spider UA 应返回完整 SEO 404 HTML")
			}
		}
	}
}

func TestSpiderRoutesRegister(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	SpiderController(r.Group("/v1"))
	routes := r.Routes()
	if len(routes) < 5 {
		t.Fatalf("Spider 路由注册不完整: %+v", routes)
	}
}

func TestParseLegacyTarget(t *testing.T) {
	cases := []struct {
		mod, tid, fid string
		kind          string
		id            int64
	}{
		{"viewthread", "21", "", "thread", 21},
		{"forumdisplay", "", "3", "forum", 3},
		{"viewthread", "abc", "", "", 0},
		{"space", "1", "", "", 0},
	}
	for _, tc := range cases {
		kind, id := parseLegacyTarget(tc.mod, tc.tid, tc.fid)
		if kind != tc.kind || id != tc.id {
			t.Errorf("parseLegacyTarget(%q,%q,%q) = (%q,%d), want (%q,%d)", tc.mod, tc.tid, tc.fid, kind, id, tc.kind, tc.id)
		}
	}
}

func TestSpiderNoRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"/v1/spider", true},
		{"/v1/spider/", true},
		{"/v1/spider/unknown", true},
		{"/v1/spider/thread/abc", true},
		{"/v1/forum/list", false},
	} {
		if got := isSpiderPath(tc.path); got != tc.want {
			t.Errorf("isSpiderPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestSpiderRespondUncacheableByCDN(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	spiderRespond(c, http.StatusOK, "<p>hi</p>")
	if got := w.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Errorf("Cache-Control=%q, 应禁止 CDN 缓存以避免污染普通用户 SPA", got)
	}
	if got := w.Header().Get("Vary"); got != "User-Agent" {
		t.Errorf("Vary=%q, want User-Agent", got)
	}
}

func TestSpiderSEOConfigRendering(t *testing.T) {
	site := spiderSiteInfo{
		name:        "搜同社区",
		description: "搜同社区是一个开放的讨论社区，欢迎浏览版块、发表主题并参与交流分享。",
		seo: map[string]string{
			systemparam.SeoKeySiteURL:        "https://stboy.tuuz.fun",
			systemparam.SeoKeyLanguage:       "en-US",
			systemparam.SeoKeyKeywords:       "discuz, bbs, 论坛",
			systemparam.SeoKeyTitleSeparator: "|",
			systemparam.SeoKeyICP:            "京ICP备12345678号",
		},
	}
	page := spiderHTMLPageWithSite(site, "https://demo.test", site.titleSuffix("帖子标题"), "摘要",
		site.canonicalOrigin("https://demo.test")+"/thread/1", "<h1>帖子标题</h1>")
	for _, want := range []string{
		`<html lang="en-US">`,
		`<meta name="language" content="en-US">`,
		`<meta http-equiv="content-language" content="en-US">`,
		`<title>帖子标题 | 搜同社区</title>`,
		`<meta name="keywords" content="discuz, bbs, 论坛">`,
		`rel="canonical" href="https://stboy.tuuz.fun/thread/1"`,
		`<a href="https://stboy.tuuz.fun/">搜同社区</a>`,
		`京ICP备12345678号`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("SEO 配置未生效，页面缺少 %q", want)
		}
	}
	if got := site.titleSuffix("版块名"); got != "版块名 | 搜同社区" {
		t.Errorf("titleSuffix=%q", got)
	}
	site.seo[systemparam.SeoKeyTitleSeparator] = "_"
	if got := site.titleSuffix("版块名"); got != "版块名_搜同社区" {
		t.Errorf("下划线分隔符 titleSuffix=%q", got)
	}
	if site.canonicalOrigin("https://demo.test") != "https://stboy.tuuz.fun" {
		t.Error("canonicalOrigin 应优先使用后台规范地址")
	}
	fallback := spiderSiteInfo{name: "站点", description: "描述"}
	if fallback.canonicalOrigin("https://demo.test") != "https://demo.test" || fallback.language() != "zh-CN" {
		t.Error("未配置 SEO 时应回退请求域名与 zh-CN")
	}
}
