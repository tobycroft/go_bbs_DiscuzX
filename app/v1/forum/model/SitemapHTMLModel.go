package model

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"main.go/common/BaseModel/CommonModel"
	"main.go/extend/Cache"
	"main.go/tuuz/Log"
)

// HTML 版站点地图的规模上限：136 个版块 + 最新 2000 条主题，分 20 页输出。
// 目的是给搜索引擎提供一条稳定的站内发现通道，不把全量 50 万条 URL 塞进 HTML 页面。
const (
	SitemapHTMLPageSize = 100
	SitemapHTMLMaxPages = 20
)

const (
	sitemapHTMLForumsKey     = "sitemap:html:forums"
	sitemapHTMLThreadsPrefix = "sitemap:html:threads:"
)

// SitemapHTMLItem 是 HTML 站点地图缓存的一条相对路径与锚文本。
type SitemapHTMLItem struct {
	Path  string `json:"p"`
	Title string `json:"t"`
}

func sitemapHTMLThreadsKey(page int) string {
	return sitemapHTMLThreadsPrefix + strconv.Itoa(page)
}

// SitemapHTMLPage 返回指定分页的 HTML 站点地图。
// 第二个返回值是 HTTP 状态码：200 成功、404 页码越界、503 缓存与重建均不可用。
func SitemapHTMLPage(base string, page int) (string, int) {
	if page < 1 || page > SitemapHTMLMaxPages {
		return "", 404
	}
	if _, ok := ensureSitemap(); !ok {
		return "", 503
	}
	forums, ok := loadSitemapHTMLForums()
	if !ok {
		return "", 503
	}
	threads, ok := loadSitemapHTMLThreads(forums, page)
	if !ok {
		return "", 503
	}
	return renderSitemapHTML(base, page, forums, threads), 200
}

func loadSitemapHTMLForums() ([]SitemapHTMLItem, bool) {
	var items []SitemapHTMLItem
	if Cache.GetJSON(sitemapHTMLForumsKey, &items) {
		return items, true
	}
	rows, err := CommonModel.RawQuery("SELECT fid, name FROM " + forumTable + " ORDER BY fid ASC")
	if err != nil {
		Log.Dbrr(err, "sitemap html forums")
		return nil, false
	}
	items = make([]SitemapHTMLItem, 0, len(rows))
	publicFIDs := make([]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, valid := ToInt64Export(row["fid"])
		if !valid || fid <= 0 {
			continue
		}
		path := "/forum/" + strconv.FormatInt(fid, 10)
		items = append(items, SitemapHTMLItem{Path: path, Title: statText(row["name"])})
		publicFIDs = append(publicFIDs, fid)
	}
	Cache.SetJSON(sitemapHTMLForumsKey, items, time.Duration(SitemapCacheTTL())*time.Second)
	return items, true
}

func loadSitemapHTMLThreads(forums []SitemapHTMLItem, page int) ([]SitemapHTMLItem, bool) {
	var items []SitemapHTMLItem
	if Cache.GetJSON(sitemapHTMLThreadsKey(page), &items) {
		return items, true
	}
	publicFIDs := make([]interface{}, 0, len(forums))
	for _, item := range forums {
		if !strings.HasPrefix(item.Path, "/forum/") {
			continue
		}
		fid, err := strconv.ParseInt(strings.TrimPrefix(item.Path, "/forum/"), 10, 64)
		if err == nil && fid > 0 {
			publicFIDs = append(publicFIDs, fid)
		}
	}
	if len(publicFIDs) == 0 {
		Cache.SetJSON(sitemapHTMLThreadsKey(page), []SitemapHTMLItem{}, time.Duration(SitemapCacheTTL())*time.Second)
		return []SitemapHTMLItem{}, true
	}
	where, args := sitemapThreadWhere(publicFIDs)
	query := "SELECT tid, title FROM " + threadTable + " WHERE " + where +
		" ORDER BY tid DESC LIMIT " + strconv.Itoa(SitemapHTMLPageSize) + " OFFSET " + strconv.Itoa((page-1)*SitemapHTMLPageSize)
	rows, err := CommonModel.RawQuery(query, args...)
	if err != nil {
		Log.Dbrr(err, "sitemap html threads")
		return nil, false
	}
	items = make([]SitemapHTMLItem, 0, len(rows))
	for _, row := range rows {
		tid, valid := ToInt64Export(row["tid"])
		if !valid || tid <= 0 {
			continue
		}
		path := "/thread/" + strconv.FormatInt(tid, 10)
		items = append(items, SitemapHTMLItem{Path: path, Title: statText(row["title"])})
	}
	Cache.SetJSON(sitemapHTMLThreadsKey(page), items, time.Duration(SitemapCacheTTL())*time.Second)
	return items, true
}

func renderSitemapHTML(base string, page int, forums, threads []SitemapHTMLItem) string {
	base = strings.TrimRight(base, "/")
	canonical := fmt.Sprintf("%s/sitemap.html", base)
	if page > 1 {
		canonical = fmt.Sprintf("%s/sitemap.html?page=%d", base, page)
	}
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"zh-CN\">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n")
	b.WriteString("<title>站点地图 - 第 " + strconv.Itoa(page) + " 页</title>\n")
	b.WriteString("<meta name=\"description\" content=\"站点版块与最新主题目录，便于快速浏览全站内容。\">\n")
	b.WriteString("<meta name=\"robots\" content=\"index, follow\">\n")
	b.WriteString("<link rel=\"canonical\" href=\"" + html.EscapeString(canonical) + "\">\n")
	b.WriteString("<style>body{font-family:system-ui,-apple-system,\"Segoe UI\",sans-serif;line-height:1.7;max-width:920px;margin:0 auto;padding:24px;color:#222}h1{font-size:24px}a{color:#165dff}ul{columns:2;padding-left:20px}li{margin:4px 0;break-inside:avoid}.nav,.site-footer{margin-top:24px;padding-top:16px;border-top:1px solid #e5e7eb;color:#666;font-size:13px}.nav a{margin-right:10px}.site-footer a{margin-right:10px}</style>\n")
	b.WriteString("</head>\n<body>\n")
	b.WriteString("<h1>站点地图</h1>\n")
	b.WriteString("<p>按版块与主题组织的全站目录，共 " + strconv.Itoa(SitemapHTMLMaxPages) + " 页。</p>\n")
	if page == 1 && len(forums) > 0 {
		b.WriteString("<h2>版块</h2>\n<ul>\n")
		writeSitemapHTMLList(&b, base, forums)
		b.WriteString("</ul>\n")
	}
	b.WriteString("<h2>最新主题（第 " + strconv.Itoa(page) + " 页）</h2>\n<ul>\n")
	writeSitemapHTMLList(&b, base, threads)
	b.WriteString("</ul>\n")
	b.WriteString("<nav class=\"nav\">" + sitemapHTMLPager(base, page) + "</nav>\n")
	b.WriteString("<footer class=\"site-footer\"><a href=\"" + html.EscapeString(base+"/") + "\">首页</a>")
	b.WriteString("<a href=\"" + html.EscapeString(base+"/sitemap.xml") + "\">XML 站点地图</a></footer>\n")
	b.WriteString("</body>\n</html>\n")
	return b.String()
}

func writeSitemapHTMLList(b *strings.Builder, base string, items []SitemapHTMLItem) {
	for _, item := range items {
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = item.Path
		}
		b.WriteString("<li><a href=\"" + html.EscapeString(base+item.Path) + "\">" + html.EscapeString(title) + "</a></li>\n")
	}
}

func sitemapHTMLPager(base string, page int) string {
	pageURL := func(n int) string {
		if n == 1 {
			return base + "/sitemap.html"
		}
		return fmt.Sprintf("%s/sitemap.html?page=%d", base, n)
	}
	var b strings.Builder
	if page > 1 {
		b.WriteString("<a href=\"" + html.EscapeString(pageURL(page-1)) + "\">上一页</a>")
	}
	start := page - 2
	if start < 1 {
		start = 1
	}
	end := page + 2
	if end > SitemapHTMLMaxPages {
		end = SitemapHTMLMaxPages
	}
	for n := start; n <= end; n++ {
		if n == page {
			b.WriteString("<strong>" + strconv.Itoa(n) + "</strong> ")
			continue
		}
		b.WriteString("<a href=\"" + html.EscapeString(pageURL(n)) + "\">" + strconv.Itoa(n) + "</a> ")
	}
	if page < SitemapHTMLMaxPages {
		b.WriteString("<a href=\"" + html.EscapeString(pageURL(page+1)) + "\">下一页</a>")
	}
	return b.String()
}
