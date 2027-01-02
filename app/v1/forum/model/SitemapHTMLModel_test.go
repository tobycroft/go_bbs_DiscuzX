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
	body := renderSitemapHTML("https://stboy.tuuz.fun", 1, forums, threads)
	checks := []string{
		"<!DOCTYPE html>",
		`<link rel="canonical" href="https://stboy.tuuz.fun/sitemap.html">`,
		`<a href="https://stboy.tuuz.fun/forum/8">板块 &lt;script&gt;alert(1)&lt;/script&gt;</a>`,
		`<a href="https://stboy.tuuz.fun/thread/21">标题 &amp; 内容</a>`,
		`<a href="https://stboy.tuuz.fun/thread/22">/thread/22</a>`,
		`<a href="https://stboy.tuuz.fun/sitemap.xml">XML 站点地图</a>`,
		`<a href="https://stboy.tuuz.fun/sitemap.html?page=2">2</a>`,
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
	body := renderSitemapHTML("https://stboy.tuuz.fun/", 2, forums, threads)
	if strings.Contains(body, "/forum/8") {
		t.Error("第 2 页不应重复输出版块目录")
	}
	if !strings.Contains(body, `<link rel="canonical" href="https://stboy.tuuz.fun/sitemap.html?page=2">`) {
		t.Error("第 2 页 canonical 不正确")
	}
	if !strings.Contains(body, `<a href="https://stboy.tuuz.fun/sitemap.html">1</a>`) {
		t.Error("第 2 页缺少返回第 1 页的分页链接")
	}
}

func TestSitemapHTMLPageRejectsOutOfRange(t *testing.T) {
	for _, page := range []int{0, -1, SitemapHTMLMaxPages + 1} {
		if _, status := SitemapHTMLPage("https://stboy.tuuz.fun", page); status != 404 {
			t.Errorf("page=%d 期望 404，实际 %d", page, status)
		}
	}
}
