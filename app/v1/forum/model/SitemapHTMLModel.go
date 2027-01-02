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

// HTML 版完整站点地图的分页粒度。
// 数据取自与 XML sitemap 同源的公开缓存（sitemap:meta / sitemap:forums / sitemap:threads:*），
// 不依赖登录态、客户端 view_scope 或 Spider 权限过滤，是一套独立体系。
const (
	SitemapHTMLPageSize = 5000
	sitemapHTMLBatchSQL = 1000
)

const (
	sitemapHTMLForumsKey  = "sitemap:html:forums"
	sitemapHTMLFullPrefix = "sitemap:html:full:"
)

// SitemapHTMLItem 是 HTML 站点地图缓存的一条相对路径与锚文本。
type SitemapHTMLItem struct {
	Path  string `json:"p"`
	Title string `json:"t"`
}

func sitemapHTMLFullKey(page int) string {
	return sitemapHTMLFullPrefix + strconv.Itoa(page)
}

// SitemapHTMLPageCount 返回当前公开主题总数对应的 HTML 分页页数。
func SitemapHTMLPageCount() (int, bool) {
	meta, ok := ensureSitemap()
	if !ok {
		return 0, false
	}
	pages := int((meta.ThreadCount + SitemapHTMLPageSize - 1) / SitemapHTMLPageSize)
	if pages < 1 {
		pages = 1
	}
	return pages, true
}

// SitemapHTMLPage 返回指定分页的完整 HTML 站点地图。
// canonicalPath 指定规范网址路径（首页传 "/"，其余传 "/sitemap.html?page=N"）。
// 第二个返回值是 HTTP 状态码：200 成功、404 页码越界、503 缓存与重建均不可用。
func SitemapHTMLPage(base string, page int, canonicalPath, title, description string) (string, int) {
	if page < 1 {
		return "", 404
	}
	meta, ok := ensureSitemap()
	if !ok {
		return "", 503
	}
	totalPages := int((meta.ThreadCount + SitemapHTMLPageSize - 1) / SitemapHTMLPageSize)
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		return "", 404
	}
	forums, ok := loadSitemapHTMLForums()
	if !ok {
		return "", 503
	}
	threads, ok := loadSitemapHTMLThreadsPage(meta, page)
	if !ok {
		return "", 503
	}
	return renderSitemapHTML(base, page, totalPages, canonicalPath, title, description, forums, threads), 200
}

func loadSitemapHTMLForums() ([]SitemapHTMLItem, bool) {
	var items []SitemapHTMLItem
	if Cache.GetJSON(sitemapHTMLForumsKey, &items) {
		return items, true
	}
	entries, ok := loadSitemapEntries(sitemapForumsKey)
	if !ok {
		return nil, false
	}
	titles := loadForumNames()
	items = make([]SitemapHTMLItem, 0, len(entries))
	for _, entry := range entries {
		if entry.Path == "/" {
			continue
		}
		items = append(items, SitemapHTMLItem{Path: entry.Path, Title: titles[strings.TrimPrefix(entry.Path, "/forum/")]})
	}
	Cache.SetJSON(sitemapHTMLForumsKey, items, time.Duration(SitemapCacheTTL())*time.Second)
	return items, true
}

func loadForumNames() map[string]string {
	names := make(map[string]string)
	rows, err := CommonModel.RawQuery("SELECT fid, name FROM " + forumTable + " ORDER BY fid ASC")
	if err != nil {
		Log.Dbrr(err, "sitemap html forum names")
		return names
	}
	for _, row := range rows {
		fid, valid := ToInt64Export(row["fid"])
		if valid && fid > 0 {
			names[strconv.FormatInt(fid, 10)] = statText(row["name"])
		}
	}
	return names
}

// loadSitemapHTMLThreadsPage 从 XML sitemap 的 Redis 缓存按全局下标切片，补齐主题标题后缓存。
func loadSitemapHTMLThreadsPage(meta SitemapMeta, page int) ([]SitemapHTMLItem, bool) {
	var items []SitemapHTMLItem
	if Cache.GetJSON(sitemapHTMLFullKey(page), &items) {
		return items, true
	}
	xmlSize := meta.PageSize
	if xmlSize <= 0 {
		xmlSize = SitemapThreadPageSizeDefault
	}
	start := int64(page-1) * SitemapHTMLPageSize
	end := start + SitemapHTMLPageSize
	if end > meta.ThreadCount {
		end = meta.ThreadCount
	}
	xmlFirst := int(start/int64(xmlSize)) + 1
	xmlLast := int((end-1)/int64(xmlSize)) + 1
	paths := make([]string, 0, SitemapHTMLPageSize)
	for xmlPage := xmlFirst; xmlPage <= xmlLast; xmlPage++ {
		entries, ok := loadSitemapEntries(sitemapThreadsKey(xmlPage))
		if !ok {
			return nil, false
		}
		from := int64(0)
		to := int64(len(entries))
		if xmlPage == xmlFirst {
			from = start - int64(xmlPage-1)*int64(xmlSize)
		}
		if xmlPage == xmlLast {
			want := end - int64(xmlPage-1)*int64(xmlSize)
			if want < to {
				to = want
			}
		}
		if from < 0 {
			from = 0
		}
		if to > int64(len(entries)) {
			to = int64(len(entries))
		}
		for i := from; i < to; i++ {
			paths = append(paths, entries[i].Path)
		}
	}
	titles := loadThreadTitles(paths)
	items = make([]SitemapHTMLItem, 0, len(paths))
	for _, path := range paths {
		items = append(items, SitemapHTMLItem{Path: path, Title: titles[strings.TrimPrefix(path, "/thread/")]})
	}
	Cache.SetJSON(sitemapHTMLFullKey(page), items, time.Duration(SitemapCacheTTL())*time.Second)
	return items, true
}

// loadThreadTitles 分批按 tid 反查主题标题；查询失败时降级为空标题，不影响链接输出。
func loadThreadTitles(paths []string) map[string]string {
	titles := make(map[string]string)
	ids := make([]string, 0, len(paths))
	for _, path := range paths {
		if tid := strings.TrimPrefix(path, "/thread/"); tid != "" {
			ids = append(ids, tid)
		}
	}
	for start := 0; start < len(ids); start += sitemapHTMLBatchSQL {
		end := start + sitemapHTMLBatchSQL
		if end > len(ids) {
			end = len(ids)
		}
		batch := ids[start:end]
		placeholders := make([]string, len(batch))
		args := make([]interface{}, len(batch))
		for i, tid := range batch {
			placeholders[i] = "?"
			n, err := strconv.ParseInt(tid, 10, 64)
			if err == nil {
				args[i] = n
			} else {
				args[i] = tid
			}
		}
		rows, err := CommonModel.RawQuery(
			"SELECT tid, title FROM "+threadTable+" WHERE tid IN ("+strings.Join(placeholders, ",")+")", args...)
		if err != nil {
			Log.Dbrr(err, "sitemap html thread titles")
			return titles
		}
		for _, row := range rows {
			tid, valid := ToInt64Export(row["tid"])
			if valid && tid > 0 {
				titles[strconv.FormatInt(tid, 10)] = statText(row["title"])
			}
		}
	}
	return titles
}

func renderSitemapHTML(base string, page, totalPages int, canonicalPath, title, description string, forums, threads []SitemapHTMLItem) string {
	base = strings.TrimRight(base, "/")
	if title == "" {
		title = "站点地图 - 第 " + strconv.Itoa(page) + " 页"
	}
	if description == "" {
		description = "站点版块与主题完整目录，便于快速浏览全站内容。"
	}
	canonical := base + canonicalPath
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"zh-CN\">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n")
	b.WriteString("<title>" + html.EscapeString(title) + "</title>\n")
	b.WriteString("<meta name=\"description\" content=\"" + html.EscapeString(description) + "\">\n")
	b.WriteString("<meta name=\"robots\" content=\"index, follow\">\n")
	b.WriteString("<link rel=\"canonical\" href=\"" + html.EscapeString(canonical) + "\">\n")
	b.WriteString("<style>body{font-family:system-ui,-apple-system,\"Segoe UI\",sans-serif;line-height:1.7;max-width:920px;margin:0 auto;padding:24px;color:#222}h1{font-size:24px}a{color:#165dff}ul{columns:2;padding-left:20px}li{margin:4px 0;break-inside:avoid}.nav,.site-footer{margin-top:24px;padding-top:16px;border-top:1px solid #e5e7eb;color:#666;font-size:13px}.nav a{margin-right:10px}.site-footer a{margin-right:10px}</style>\n")
	b.WriteString("</head>\n<body>\n")
	b.WriteString("<h1>" + html.EscapeString(title) + "</h1>\n")
	b.WriteString("<p>按版块与主题组织的全站目录，共 " + strconv.Itoa(totalPages) + " 页。</p>\n")
	if page == 1 && len(forums) > 0 {
		b.WriteString("<h2>版块</h2>\n<ul>\n")
		writeSitemapHTMLList(&b, base, forums)
		b.WriteString("</ul>\n")
	}
	b.WriteString("<h2>主题（第 " + strconv.Itoa(page) + " 页）</h2>\n<ul>\n")
	writeSitemapHTMLList(&b, base, threads)
	b.WriteString("</ul>\n")
	b.WriteString("<nav class=\"nav\">" + sitemapHTMLPager(base, page, totalPages) + "</nav>\n")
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

func sitemapHTMLPager(base string, page, totalPages int) string {
	pageURL := func(n int) string {
		if n == 1 {
			return base + "/sitemap.html"
		}
		return fmt.Sprintf("%s/sitemap.html?page=%d", base, n)
	}
	var b strings.Builder
	if page > 1 {
		b.WriteString("<a href=\"" + html.EscapeString(pageURL(page-1)) + "\">上一页</a> ")
	}
	for n := 1; n <= totalPages; n++ {
		if n == page {
			b.WriteString("<strong>" + strconv.Itoa(n) + "</strong> ")
			continue
		}
		b.WriteString("<a href=\"" + html.EscapeString(pageURL(n)) + "\">" + strconv.Itoa(n) + "</a> ")
	}
	if page < totalPages {
		b.WriteString("<a href=\"" + html.EscapeString(pageURL(page+1)) + "\">下一页</a>")
	}
	return b.String()
}
