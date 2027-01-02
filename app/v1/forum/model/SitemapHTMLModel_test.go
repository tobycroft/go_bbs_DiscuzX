package model

import (
	"strings"
	"testing"
)

func TestRenderSitemapHTMLEscapesAndLinks(t *testing.T) {
	forums := []SitemapHTMLItem{
		{Path: "/forum/8", Title: "板块 <script>alert(1)</script>"},
	}
	threads := []SitemapHTMLItem{
		{Path: "/thread/21", Title: "标题 & 内容"},
		{Path: "/thread/22", Title: ""},
	}
	body := renderSitemapHTML("https://stboy.tuuz.fun", 1, 3, "/", "搜同社区", "站点描述", forums, threads)
	checks := []string{
		"<!DOCTYPE html>",
		"<title>搜同社区</title>",
		`<link rel="canonical" href="https://stboy.tuuz.fun/">`,
		`<a href="https://stboy.tuuz.fun/forum/8">板块 &lt;script&gt;alert(1)&lt;/script&gt;</a>`,
		`<a href="https://stboy.tuuz.fun/thread/21">标题 &amp; 内容</a>`,
		`<a href="https://stboy.tuuz.fun/thread/22">/thread/22</a>`,
		`<a href="https://stboy.tuuz.fun/sitemap.xml">XML 站点地图</a>`,
		`<strong>1</strong>`,
		`<a href="https://stboy.tuuz.fun/sitemap.html?page=3">3</a>`,
	}
	for _, want := range checks {
		if !strings.Contains(body, want) {
			t.Errorf("renderSitemapHTML 缺少 %q", want)
		}
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Error("标题未转义，存在 XSS 风险")
	}
}

func TestRenderSitemapHTMLPage2HidesForums(t *testing.T) {
	forums := []SitemapHTMLItem{{Path: "/forum/8", Title: "板块"}}
	threads := []SitemapHTMLItem{{Path: "/thread/21", Title: "主题"}}
	body := renderSitemapHTML("https://stboy.tuuz.fun/", 2, 3, "/sitemap.html?page=2", "站点地图 - 第 2 页", "", forums, threads)
	if strings.Contains(body, "/forum/8") {
		t.Error("第 2 页不应重复输出版块目录")
	}
	if !strings.Contains(body, `<link rel="canonical" href="https://stboy.tuuz.fun/sitemap.html?page=2">`) {
		t.Error("第 2 页 canonical 不正确")
	}
	if !strings.Contains(body, `<a href="https://stboy.tuuz.fun/sitemap.html">上一页</a>`) {
		t.Error("第 2 页缺少上一页链接")
	}
}

func TestSitemapHTMLPageRejectsInvalidPage(t *testing.T) {
	for _, page := range []int{0, -1} {
		if _, status := SitemapHTMLPage("https://stboy.tuuz.fun", page, "/", "", ""); status != 404 {
			t.Errorf("page=%d 期望 404，实际 %d", page, status)
		}
	}
}
