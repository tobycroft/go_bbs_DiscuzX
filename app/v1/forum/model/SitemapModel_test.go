package model

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizeSitemapBaseURL(t *testing.T) {
	valid := map[string]string{
		"":                           "",
		"https://stb.tuuz.cc":        "https://stb.tuuz.cc",
		"https://stb.tuuz.cc/":       "https://stb.tuuz.cc",
		" http://stb.tuuz.cc:8080/ ": "http://stb.tuuz.cc:8080",
		"https://example.com/bbs/":   "https://example.com/bbs",
	}
	for raw, want := range valid {
		got, ok := NormalizeSitemapBaseURL(raw)
		if !ok || got != want {
			t.Fatalf("NormalizeSitemapBaseURL(%q) = %q, %v; want %q", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"ftp://stb.tuuz.cc", "stb.tuuz.cc", "https://stb.tuuz.cc?x=1", "https://stb.tuuz.cc/#a"} {
		if _, ok := NormalizeSitemapBaseURL(raw); ok {
			t.Fatalf("NormalizeSitemapBaseURL(%q) 应被拒绝", raw)
		}
	}
}

func TestRenderSitemapURLSet(t *testing.T) {
	entries := []SitemapURL{
		{Path: "/", LastMod: "2026-12-26"},
		{Path: "/thread/19111321", LastMod: "2026-12-25"},
		{Path: "/forum/2"},
	}
	xml := renderSitemapURLSet("https://stb.tuuz.cc/", entries)
	for _, want := range []string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`,
		`<loc>https://stb.tuuz.cc/</loc>`,
		`<loc>https://stb.tuuz.cc/thread/19111321</loc>`,
		`<lastmod>2026-12-25</lastmod>`,
		`<loc>https://stb.tuuz.cc/forum/2</loc>`,
		`</urlset>`,
	} {
		if !strings.Contains(xml, want) {
			t.Fatalf("sitemap XML 缺少 %q:\n%s", want, xml)
		}
	}
	// 没有 lastmod 的条目不输出空的 lastmod 标签。
	if strings.Contains(xml, "<loc>https://stb.tuuz.cc/forum/2</loc>\n    <lastmod>") {
		t.Fatalf("forum/2 不应带 lastmod:\n%s", xml)
	}
}

func TestRenderSitemapIndex(t *testing.T) {
	xml := renderSitemapIndex("https://stb.tuuz.cc/", SitemapMeta{
		UpdatedAt:   1766700000,
		ThreadPages: 2,
	})
	for _, want := range []string{
		`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`,
		`<loc>https://stb.tuuz.cc/sitemap-forums.xml</loc>`,
		`<loc>https://stb.tuuz.cc/sitemap-threads/1.xml</loc>`,
		`<loc>https://stb.tuuz.cc/sitemap-threads/2.xml</loc>`,
		`</sitemapindex>`,
	} {
		if !strings.Contains(xml, want) {
			t.Fatalf("sitemap index 缺少 %q:\n%s", want, xml)
		}
	}
	if strings.Contains(xml, "/sitemap-threads/3.xml") {
		t.Fatalf("不应生成多余分页:\n%s", xml)
	}
}

func TestSitemapDate(t *testing.T) {
	if got := sitemapDate(nil); got != "" {
		t.Fatalf("nil = %q", got)
	}
	if got := sitemapDate([]byte("2026-12-26 02:08:19")); got != "2026-12-26" {
		t.Fatalf("[]byte datetime = %q", got)
	}
	if got := sitemapDate("2026-12-25"); got != "2026-12-25" {
		t.Fatalf("string date = %q", got)
	}
	if got := sitemapDate(time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)); got != "2026-12-24" {
		t.Fatalf("time.Time = %q", got)
	}
}

func TestRobotsTxt(t *testing.T) {
	got := RobotsTxt("https://stb.tuuz.cc/")
	if !strings.Contains(got, "User-agent: *\n") || !strings.Contains(got, "Disallow: /admin\n") {
		t.Fatalf("robots.txt 内容异常:\n%s", got)
	}
	if !strings.Contains(got, "Allow: /sitemap\n") || !strings.Contains(got, "Allow: /robots.txt\n") {
		t.Fatalf("robots.txt 应显式允许 sitemap 与 robots.txt:\n%s", got)
	}
	if !strings.Contains(got, "Sitemap: https://stb.tuuz.cc/sitemap.xml\n") {
		t.Fatalf("robots.txt 未包含 sitemap 地址:\n%s", got)
	}
}

func TestSitemapThreadWhere(t *testing.T) {
	where, args := sitemapThreadWhere([]interface{}{1, 2})
	want := "fid IN (?,?) AND displayorder >= 0 AND audit_status = 1 AND read_level <= 0"
	if where != want || len(args) != 2 || args[0] != 1 || args[1] != 2 {
		t.Fatalf("where=%q args=%v", where, args)
	}
}

func TestValidSitemapPageSize(t *testing.T) {
	for _, n := range []int{SitemapPageSizeMin, 1000, SitemapThreadPageSizeDefault, SitemapPageSizeMax} {
		if !ValidSitemapPageSize(n) {
			t.Fatalf("ValidSitemapPageSize(%d) = false, want true", n)
		}
	}
	for _, n := range []int{-1, 0, SitemapPageSizeMin - 1, SitemapPageSizeMax + 1, 100000} {
		if ValidSitemapPageSize(n) {
			t.Fatalf("ValidSitemapPageSize(%d) = true, want false", n)
		}
	}
}

func TestNormalizeSitemapPageSize(t *testing.T) {
	cases := []struct {
		raw  interface{}
		want int
	}{
		{nil, SitemapThreadPageSizeDefault},
		{"", SitemapThreadPageSizeDefault},
		{"abc", SitemapThreadPageSizeDefault},
		{"499", SitemapThreadPageSizeDefault},
		{"50001", SitemapThreadPageSizeDefault},
		{500, 500},
		{"1000", 1000},
		{" 50000 ", 50000},
		{[]byte("8000"), 8000},
	}
	for _, tc := range cases {
		if got := NormalizeSitemapPageSize(tc.raw); got != tc.want {
			t.Fatalf("NormalizeSitemapPageSize(%#v) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}
