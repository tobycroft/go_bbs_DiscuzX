package AossTempUrl

import (
	"regexp"
	"sync"
	"time"

	"github.com/tobycroft/AossGoSdk"
	"main.go/config/app_conf"
)

/**
 * AOSS 临时地址签发 + 进程内缓存。
 *
 * GetTempUrl 是每 hash 一次的远程调用（POST /v3/file/token/temp_url），
 * 页面动辄几十张图，必须缓存。签发 TTL 默认 24h，缓存到过期前 10 分钟。
 * 数据库只存 hash（bbs_attachment.aoss_md5 / bbs_member_profile.avatar_hash），
 * 不存会过期的临时地址；后期可把缓存迁 Redis。
 */

type cacheEntry struct {
	url    string
	expire time.Time
}

var (
	cache   sync.Map // hash -> cacheEntry
	client  *AossGoSdk.V3File
	once    sync.Once
	clientM sync.Mutex
)

const defaultTTL = 86400 // 24h

func ttl() int {
	if app_conf.AossTempUrlTTL != "" {
		if n := atoi(app_conf.AossTempUrlTTL); n > 0 && n <= 604800 {
			return n
		}
	}
	return defaultTTL
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func getClient() *AossGoSdk.V3File {
	once.Do(func() {
		if app_conf.AossSecret != "" {
			client = AossGoSdk.NewV3File(app_conf.AossSecret, "")
		}
	})
	return client
}

// Get 单个 hash 的临时地址；未配置凭证或签发失败返回空串。
func Get(hash string) string {
	if hash == "" || hash == "0" {
		return ""
	}
	if v, ok := cache.Load(hash); ok {
		e := v.(cacheEntry)
		if time.Now().Before(e.expire) {
			return e.url
		}
		cache.Delete(hash)
	}
	ft := getClient()
	if ft == nil {
		return ""
	}
	clientM.Lock()
	data, err := ft.GetTempUrl(hash, ttl())
	clientM.Unlock()
	if err != nil || data.Url == "" {
		return ""
	}
	cache.Store(hash, cacheEntry{
		url:    data.Url,
		expire: time.Now().Add(time.Duration(ttl()-600) * time.Second),
	})
	return data.Url
}

// RewriteHtml 把正文 HTML 里的 AOSS 直链（image.tuuz.cc）替换为临时地址。
// 未命中 hash 或签发失败时保留原直链。
var aossUrlRe = regexp.MustCompile(`https?://image\.tuuz\.cc(?::\d+)?/attachment/(?:[a-z0-9_]+)/([0-9a-f]{32})\.[a-zA-Z0-9]+`)

func RewriteHtml(html string) string {
	if html == "" {
		return html
	}
	return aossUrlRe.ReplaceAllStringFunc(html, func(match string) string {
		sub := aossUrlRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		if u := Get(sub[1]); u != "" {
			return u
		}
		return match
	})
}

// GetMany 批量获取（自动去重 + 命中缓存免远程调用），返回 hash -> url。
func GetMany(hashes []string) map[string]string {
	out := make(map[string]string, len(hashes))
	seen := map[string]bool{}
	for _, h := range hashes {
		if h == "" || h == "0" || seen[h] {
			continue
		}
		seen[h] = true
		if u := Get(h); u != "" {
			out[h] = u
		}
	}
	return out
}
