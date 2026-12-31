package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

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
	page := spiderHTMLPage("https://b.tuuz.cc", "标题 <A>", "描述", "https://b.tuuz.cc/thread/1", "<h1>内容</h1>")
	for _, want := range []string{"<!DOCTYPE html>", "标题 &lt;A&gt;", `rel="canonical" href="https://b.tuuz.cc/thread/1"`, "<h1>内容</h1>"} {
		if !strings.Contains(page, want) {
			t.Errorf("页面缺少 %q", want)
		}
	}
}

func TestSpiderGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		ua     string
		status int
	}{
		{"Mozilla/5.0 (compatible; Googlebot/2.1;)", http.StatusOK},
		{"Mozilla/5.0 Chrome/120.0", http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/thread/1", nil)
		c.Request.Header.Set("User-Agent", tc.ua)
		spiderGuard(c)
		if w.Code != tc.status {
			t.Errorf("UA=%q 状态码=%d, want %d", tc.ua, w.Code, tc.status)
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
