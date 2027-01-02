package model

import (
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/extend/Cache"
	"main.go/tuuz/Log"
)

// Sitemap / robots 后台配置键。
const (
	SitemapKeyCacheTTL = "sitemap_cache_ttl"
	SitemapKeyBaseURL  = "sitemap_base_url"
	SitemapKeyPageSize = "sitemap_page_size"

	SitemapTTLDefault = 3600
	SitemapTTLMin     = 60
	SitemapTTLMax     = 604800

	// SitemapThreadPageSizeDefault 每个子 sitemap 的默认 URL 数量，后台可配置。
	SitemapThreadPageSizeDefault = 20000
	// SitemapPageSizeMin / Max 单个子 sitemap 链接数范围，上限与 Sitemap 协议 50,000 条保持一致。
	SitemapPageSizeMin = 500
	SitemapPageSizeMax = 50000
)

const (
	sitemapMetaKey       = "sitemap:meta"
	sitemapForumsKey     = "sitemap:forums"
	sitemapThreadsPrefix = "sitemap:threads:"
)

// SitemapURL 存 Redis 的相对地址与 lastmod，XML 输出时再拼当前站点域名。
type SitemapURL struct {
	Path    string `json:"p"`
	LastMod string `json:"m,omitempty"`
}

// SitemapMeta sitemap 缓存元信息，随数据一起写入 Redis 并带缓存 TTL。
type SitemapMeta struct {
	UpdatedAt   int64 `json:"updated_at"`
	ExpiresAt   int64 `json:"expires_at"`
	CacheTTL    int   `json:"cache_ttl"`
	ForumCount  int   `json:"forum_count"`
	ThreadCount int64 `json:"thread_count"`
	ThreadPages int   `json:"thread_pages"`
	PageSize    int   `json:"page_size"`
}

var (
	sitemapMu            sync.Mutex
	sitemapLastRefreshAt int64
	sitemapLastRefreshOK bool
)

func sitemapThreadsKey(page int) string {
	return sitemapThreadsPrefix + strconv.Itoa(page)
}

// SitemapCacheTTL 读取后台配置的 sitemap 缓存时长（秒），非法或越界回退默认值。
func SitemapCacheTTL() int {
	n := SitemapTTLDefault
	if raw := SystemParamModel.Api_find_val(SitemapKeyCacheTTL); raw != nil {
		if v, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
			n = v
		}
	}
	if n < SitemapTTLMin || n > SitemapTTLMax {
		return SitemapTTLDefault
	}
	return n
}

// SitemapBaseURL 后台配置的站点访问地址；为空时由请求 Host 自动推导。
func SitemapBaseURL() string {
	if raw := SystemParamModel.Api_find_val(SitemapKeyBaseURL); raw != nil {
		return strings.TrimRight(strings.TrimSpace(fmt.Sprint(raw)), "/")
	}
	return ""
}

// NormalizeSitemapBaseURL 校验并归一站点地址；空值允许（自动按请求域名生成）。
func NormalizeSitemapBaseURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), true
}

// ValidSitemapTTL 校验缓存时长是否在允许范围内。
func ValidSitemapTTL(ttl int) bool {
	return ttl >= SitemapTTLMin && ttl <= SitemapTTLMax
}

// ValidSitemapPageSize 校验单个子 sitemap 可容纳的链接数量。
func ValidSitemapPageSize(n int) bool {
	return n >= SitemapPageSizeMin && n <= SitemapPageSizeMax
}

// NormalizeSitemapPageSize 归一化后台配置的每页链接数，非法或越界回退默认值。
func NormalizeSitemapPageSize(raw interface{}) int {
	if raw == nil {
		return SitemapThreadPageSizeDefault
	}
	text := ""
	switch v := raw.(type) {
	case []byte:
		text = string(v)
	default:
		text = fmt.Sprint(raw)
	}
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || !ValidSitemapPageSize(n) {
		return SitemapThreadPageSizeDefault
	}
	return n
}

// SitemapPageSize 读取后台配置的单个子 sitemap 链接数上限。
func SitemapPageSize() int {
	if raw := SystemParamModel.Api_find_val(SitemapKeyPageSize); raw != nil {
		return NormalizeSitemapPageSize(raw)
	}
	return SitemapThreadPageSizeDefault
}

// SitemapSettings 后台回显配置。
func SitemapSettings() map[string]interface{} {
	return map[string]interface{}{
		"cache_ttl":         SitemapCacheTTL(),
		"base_url":          SitemapBaseURL(),
		"page_size":         SitemapPageSize(),
		"min_ttl":           SitemapTTLMin,
		"max_ttl":           SitemapTTLMax,
		"min_page_size":     SitemapPageSizeMin,
		"max_page_size":     SitemapPageSizeMax,
		"default_page_size": SitemapThreadPageSizeDefault,
	}
}

// UpdateSitemapSettings 保存缓存时长、站点地址与单个子 sitemap 链接数上限。
func UpdateSitemapSettings(ttl int, baseURL string, pageSize int) bool {
	if !ValidSitemapTTL(ttl) || !ValidSitemapPageSize(pageSize) {
		return false
	}
	normalized, ok := NormalizeSitemapBaseURL(baseURL)
	if !ok {
		return false
	}
	if err := SystemParamModel.Api_set_val(SitemapKeyCacheTTL, strconv.Itoa(ttl)); err != nil {
		return false
	}
	if err := SystemParamModel.Api_set_val(SitemapKeyBaseURL, normalized); err != nil {
		return false
	}
	return SystemParamModel.Api_set_val(SitemapKeyPageSize, strconv.Itoa(pageSize)) == nil
}

func loadSitemapMeta() (SitemapMeta, bool) {
	var meta SitemapMeta
	if Cache.GetJSON(sitemapMetaKey, &meta) && meta.UpdatedAt > 0 {
		return meta, true
	}
	return SitemapMeta{}, false
}

func loadSitemapEntries(key string) ([]SitemapURL, bool) {
	var entries []SitemapURL
	if Cache.GetJSON(key, &entries) {
		return entries, true
	}
	return nil, false
}

// RefreshSitemap 从 MySQL 重建 sitemap 索引数据并写入 Redis（带缓存 TTL）。
// 面向搜索引擎全量收录版块与公开主题，不受客户端 view_scope / view_level 限制；
// 刷新失败时保留旧缓存不覆盖。
func RefreshSitemap() bool {
	sitemapMu.Lock()
	defer sitemapMu.Unlock()
	return refreshSitemapLocked()
}

func refreshSitemapLocked() (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
			sitemapLastRefreshOK = false
		}
	}()
	ttl := SitemapCacheTTL()
	ttlDuration := time.Duration(ttl) * time.Second
	pageSize := SitemapPageSize()

	oldPages := 0
	if old, exists := loadSitemapMeta(); exists {
		oldPages = old.ThreadPages
	}

	forumRows, err := CommonModel.RawQuery("SELECT fid, name, created_at, updated_at FROM " + forumTable + " ORDER BY fid ASC")
	if err != nil {
		Log.Dbrr(err, "sitemap forums")
		sitemapLastRefreshOK = false
		return false
	}
	forums := make([]SitemapURL, 0, len(forumRows)+1)
	forums = append(forums, SitemapURL{Path: "/"})
	publicFids := make([]interface{}, 0, len(forumRows))
	for _, row := range forumRows {
		fid, valid := ToInt64Export(row["fid"])
		if !valid || fid <= 0 {
			continue
		}
		publicFids = append(publicFids, fid)
		forums = append(forums, SitemapURL{
			Path:    "/forum/" + strconv.FormatInt(fid, 10),
			LastMod: sitemapDate(row["updated_at"]),
		})
	}

	var threadCount int64
	threadPages := 0
	if len(publicFids) > 0 {
		where, args := sitemapThreadWhere(publicFids)
		rawCount, countErr := CommonModel.RawQueryValue("SELECT COUNT(*) FROM "+threadTable+" WHERE "+where, args...)
		if countErr != nil {
			Log.Dbrr(countErr, "sitemap thread count")
			sitemapLastRefreshOK = false
			return false
		}
		threadCount, _ = ToInt64Export(rawCount)
		if threadCount > 0 {
			threadPages = int((threadCount + int64(pageSize) - 1) / int64(pageSize))
			var cursor int64
			actualPages := 0
			for page := 1; page <= threadPages; page++ {
				pageArgs := append(append([]interface{}{}, args...), cursor, pageSize)
				rows, queryErr := CommonModel.RawQuery(
					"SELECT tid, COALESCE(lastpost, dateline) AS lastmod FROM "+threadTable+
						" WHERE "+where+" AND tid > ? ORDER BY tid ASC LIMIT ?", pageArgs...)
				if queryErr != nil {
					Log.Dbrr(queryErr, "sitemap thread page")
					sitemapLastRefreshOK = false
					return false
				}
				if len(rows) == 0 {
					break
				}
				entries := make([]SitemapURL, 0, len(rows))
				for _, row := range rows {
					tid, valid := ToInt64Export(row["tid"])
					if !valid || tid <= 0 {
						continue
					}
					entries = append(entries, SitemapURL{
						Path:    "/thread/" + strconv.FormatInt(tid, 10),
						LastMod: sitemapDate(row["lastmod"]),
					})
					cursor = tid
				}
				if len(entries) == 0 {
					break
				}
				Cache.SetJSON(sitemapThreadsKey(page), entries, ttlDuration)
				actualPages = page
				if len(rows) < pageSize {
					break
				}
			}
			if actualPages < threadPages {
				threadPages = actualPages
			}
		}
	}

	// 清理页数变少后遗留的旧分页键。
	for page := threadPages + 1; page <= oldPages; page++ {
		Cache.Del(sitemapThreadsKey(page))
	}

	Cache.SetJSON(sitemapForumsKey, forums, ttlDuration)
	now := time.Now().Unix()
	meta := SitemapMeta{
		UpdatedAt:   now,
		ExpiresAt:   now + int64(ttl),
		CacheTTL:    ttl,
		ForumCount:  len(forums) - 1,
		ThreadCount: threadCount,
		ThreadPages: threadPages,
		PageSize:    pageSize,
	}
	Cache.SetJSON(sitemapMetaKey, meta, ttlDuration)
	sitemapLastRefreshAt = now
	sitemapLastRefreshOK = true
	return true
}

func sitemapThreadWhere(fids []interface{}) (string, []interface{}) {
	placeholders := make([]string, len(fids))
	for i := range fids {
		placeholders[i] = "?"
	}
	where := "fid IN (" + strings.Join(placeholders, ",") + ") AND displayorder >= 0 AND audit_status = 1 AND read_level <= 0"
	args := make([]interface{}, len(fids))
	copy(args, fids)
	return where, args
}

// ensureSitemap 读取缓存元信息；未命中或已过期则立即重建一次。
func ensureSitemap() (SitemapMeta, bool) {
	now := time.Now().Unix()
	if meta, ok := loadSitemapMeta(); ok && meta.ExpiresAt > now {
		return meta, true
	}
	if !RefreshSitemap() {
		if meta, ok := loadSitemapMeta(); ok {
			return meta, true
		}
		return SitemapMeta{}, false
	}
	return loadSitemapMeta()
}

func sitemapDate(v interface{}) string {
	if v == nil {
		return ""
	}
	if t, ok := v.(time.Time); ok {
		if t.IsZero() {
			return ""
		}
		return t.Format("2006-01-02")
	}
	s := strings.TrimSpace(statText(v))
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

// SitemapIndexXML 输出 sitemap index XML。
func SitemapIndexXML(base string) (string, bool) {
	meta, ok := ensureSitemap()
	if !ok {
		return "", false
	}
	return renderSitemapIndex(base, meta), true
}

func renderSitemapIndex(base string, meta SitemapMeta) string {
	base = strings.TrimRight(base, "/")
	lastmod := ""
	if meta.UpdatedAt > 0 {
		lastmod = time.Unix(meta.UpdatedAt, 0).Format("2006-01-02")
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	writeSitemap := func(loc string) {
		b.WriteString("  <sitemap>\n    <loc>" + html.EscapeString(loc) + "</loc>\n")
		if lastmod != "" {
			b.WriteString("    <lastmod>" + lastmod + "</lastmod>\n")
		}
		b.WriteString("  </sitemap>\n")
	}
	writeSitemap(base + "/sitemap-forums.xml")
	for page := 1; page <= meta.ThreadPages; page++ {
		writeSitemap(fmt.Sprintf("%s/sitemap-threads/%d.xml", base, page))
	}
	b.WriteString("</sitemapindex>\n")
	return b.String()
}

// SitemapThreadPages 返回当前缓存中的主题分页数，用于区分 404 与缓存不可用。
func SitemapThreadPages() (int, bool) {
	meta, ok := ensureSitemap()
	if !ok {
		return 0, false
	}
	return meta.ThreadPages, true
}

// SitemapForumsXML 输出首页与公开版块列表。
func SitemapForumsXML(base string) (string, bool) {
	if _, ok := ensureSitemap(); !ok {
		return "", false
	}
	entries, ok := loadSitemapEntries(sitemapForumsKey)
	if !ok {
		if !RefreshSitemap() {
			return "", false
		}
		entries, ok = loadSitemapEntries(sitemapForumsKey)
		if !ok {
			return "", false
		}
	}
	return renderSitemapURLSet(base, entries), true
}

// SitemapThreadsXML 输出指定分页的公开主题列表。
func SitemapThreadsXML(base string, page int) (string, bool) {
	if page <= 0 {
		return "", false
	}
	meta, ok := ensureSitemap()
	if !ok || page > meta.ThreadPages {
		return "", false
	}
	entries, ok := loadSitemapEntries(sitemapThreadsKey(page))
	if !ok {
		if !RefreshSitemap() {
			return "", false
		}
		if meta, ok = loadSitemapMeta(); !ok || page > meta.ThreadPages {
			return "", false
		}
		entries, ok = loadSitemapEntries(sitemapThreadsKey(page))
		if !ok {
			return "", false
		}
	}
	return renderSitemapURLSet(base, entries), true
}

func renderSitemapURLSet(base string, entries []SitemapURL) string {
	base = strings.TrimRight(base, "/")
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, entry := range entries {
		b.WriteString("  <url>\n    <loc>" + html.EscapeString(base+entry.Path) + "</loc>\n")
		if entry.LastMod != "" {
			b.WriteString("    <lastmod>" + entry.LastMod + "</lastmod>\n")
		}
		b.WriteString("  </url>\n")
	}
	b.WriteString("</urlset>\n")
	return b.String()
}

// RobotsTxt 动态生成 robots.txt，指向当前 sitemap 索引。
func RobotsTxt(base string) string {
	base = strings.TrimRight(base, "/")
	var b strings.Builder
	b.WriteString("User-agent: *\n" +
		"Allow: /sitemap\n" +
		"Allow: /robots.txt\n" +
		"Disallow: /admin\n" +
		"Disallow: /moderation\n" +
		"Disallow: /user/\n" +
		"Disallow: /notifications\n" +
		"Disallow: /post\n" +
		"Disallow: /search\n")
	// 后台自定义 robots 规则追加在内置规则之后、Sitemap 声明之前；
	// 归一化已拒绝 sitemap: 行，避免覆盖官方 Sitemap 地址。
	extra := strings.TrimSpace(SystemParamModel.SEOSettings()[SystemParamModel.SeoKeyRobotsExtra])
	if extra != "" {
		b.WriteString("\n# custom rules\n")
		b.WriteString(extra)
		b.WriteString("\n")
	}
	b.WriteString("\nSitemap: " + base + "/sitemap.xml\n")
	return b.String()
}

// SitemapStatus 后台展示当前缓存与刷新状态。
func SitemapStatus() map[string]interface{} {
	now := time.Now().Unix()
	out := map[string]interface{}{
		"cache_ttl":       SitemapCacheTTL(),
		"base_url":        SitemapBaseURL(),
		"page_size":       SitemapPageSize(),
		"page_size_used":  0,
		"redis_enabled":   Cache.Enabled(),
		"last_refresh_at": int64(0),
		"last_refresh_ok": false,
		"expires_in":      int64(0),
		"thread_count":    int64(0),
		"thread_pages":    0,
		"forum_count":     0,
		"server_now":      now,
	}
	if meta, ok := loadSitemapMeta(); ok {
		expiresIn := meta.ExpiresAt - now
		if expiresIn < 0 {
			expiresIn = 0
		}
		out["last_refresh_at"] = meta.UpdatedAt
		out["last_refresh_ok"] = true
		out["expires_in"] = expiresIn
		out["thread_count"] = meta.ThreadCount
		out["thread_pages"] = meta.ThreadPages
		out["forum_count"] = meta.ForumCount
		out["cache_ttl_used"] = meta.CacheTTL
		out["page_size_used"] = meta.PageSize
	} else if sitemapLastRefreshAt > 0 {
		out["last_refresh_at"] = sitemapLastRefreshAt
		out["last_refresh_ok"] = sitemapLastRefreshOK
	}
	return out
}
