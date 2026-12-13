package AossTempUrl

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tobycroft/AossGoSdk"
	"main.go/config/app_conf"
)

/**
 * AOSS 临时地址签发 + 进程内缓存。
 *
 * 历史采集数据里的图片是永久 attachment 地址（含 bucket 与 md5），
 * 展示时必须按 md5 + bucket 调 /v3/file/token/temp_url 改签为 file 临时地址。
 * 临时地址有有效期，不落库；缓存到过期前 10 分钟。
 */

type cacheEntry struct {
	url    string
	expire time.Time
}

var (
	cache      sync.Map // bucket|hash -> cacheEntry
	httpClient = &http.Client{Timeout: 8 * time.Second}
)

const (
	defaultBucket  = "stb_forum"
	aossEndpoint   = "https://upload.tuuz.cc:433"
	attachmentBase = "https://image.tuuz.cc:433/attachment/"
	tempURLPath    = "/v3/file/token/temp_url"
	defaultTTL     = 86400 // 24h
)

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

// Get 用项目默认 bucket 签发临时地址；签发失败返回空串。
func Get(hash string) string {
	return GetWithBucket(hash, "")
}

// GetWithBucket 按 md5 + bucket 签发 AOSS /file/ 临时地址。
// bucket 不匹配时服务端会返回“未找到文件，或文件不属于当前 Bucket”。
func GetWithBucket(hash, bucket string) string {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash == "" || hash == "0" {
		return ""
	}
	if u := sign(hash, bucket); u != "" {
		return u
	}
	// 历史地址里的 bucket 段未必等于 AOSS 项目的存储 bucket，回退到项目默认 bucket。
	if strings.TrimSpace(bucket) != "" {
		return sign(hash, "")
	}
	return ""
}

func sign(hash, bucket string) string {
	key := bucket + "|" + hash
	if v, ok := cache.Load(key); ok {
		e := v.(cacheEntry)
		if time.Now().Before(e.expire) {
			return e.url
		}
		cache.Delete(key)
	}
	if app_conf.AossSecret == "" {
		return ""
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := map[string]string{"hash": hash, "ttl": strconv.Itoa(ttl())}
	if strings.TrimSpace(bucket) != "" {
		fields["bucket"] = bucket
	}
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			return ""
		}
	}
	if err := writer.Close(); err != nil {
		return ""
	}
	req, err := http.NewRequest(http.MethodPost, aossEndpoint+tempURLPath, &body)
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	for k, v := range AossGoSdk.V3AuthHeaders(app_conf.AossSecret) {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}
	var ret struct {
		Code int `json:"code"`
		Data struct {
			Url     string `json:"url"`
			FileURL string `json:"file_url"`
		} `json:"data"`
		Echo string `json:"echo"`
	}
	if json.Unmarshal(respBody, &ret) != nil || ret.Code != 0 {
		return ""
	}
	u := ret.Data.Url
	if u == "" {
		u = ret.Data.FileURL
	}
	if u == "" {
		return ""
	}
	keep := ttl() - 600
	if keep < 60 {
		keep = 60
	}
	cache.Store(key, cacheEntry{url: u, expire: time.Now().Add(time.Duration(keep) * time.Second)})
	return u
}

// 富文本正文里只保存 aoss://<bucket>/<md5> 引用，不保存写死的永久地址或带签名的临时地址。
// 展示时再按 bucket+md5 现签 file 临时地址。
var (
	aossURLRe = regexp.MustCompile(`https?://image\.tuuz\.cc(?::\d+)?/attachment/([A-Za-z0-9_-]+)/([0-9a-fA-F]{32})\.[A-Za-z0-9]+`)
	aossRefRe = regexp.MustCompile(`aoss://([A-Za-z0-9_-]+)/([0-9a-fA-F]{32})`)
)

// CanonicalRef 生成落库用的规范引用。
func CanonicalRef(bucket, hash string) string {
	return "aoss://" + strings.ToLower(strings.TrimSpace(bucket)) + "/" + strings.ToLower(strings.TrimSpace(hash))
}

// Canonicalize 把富文本里的永久 attachment 地址改写成规范引用；已是引用的保持不变，可重复执行。
// 编辑器回传的带签名临时地址不含 md5，由前端改传永久地址后再落库；此处只处理可识别的永久地址。
func Canonicalize(html string) string {
	if html == "" {
		return html
	}
	return aossURLRe.ReplaceAllStringFunc(html, func(match string) string {
		sub := aossURLRe.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		return CanonicalRef(sub[1], sub[2])
	})
}

// permanentURL 用 bucket+md5 构造可直接访问的永久地址，仅在响应时生成、不落库。
// /attachment/<bucket>/<md5>（不带扩展名）可正常取回文件，作为签发失败时的兜底。
func permanentURL(bucket, hash string) string {
	bucket = strings.TrimSpace(bucket)
	hash = strings.ToLower(strings.TrimSpace(hash))
	if bucket == "" || hash == "" || hash == "0" {
		return ""
	}
	return attachmentBase + bucket + "/" + hash
}

// RewriteHtml 把正文里的规范引用（以及尚未清洗的历史永久地址）改签为 file 临时地址。
// 签发失败时回退到永久地址：绝不把 aoss:// 引用吐给前端，浏览器不认识该协议会直接裂图。
func RewriteHtml(html string) string {
	if html == "" {
		return html
	}
	sign := func(match string, re *regexp.Regexp) string {
		sub := re.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		if u := GetWithBucket(sub[2], sub[1]); u != "" {
			return u
		}
		if u := permanentURL(sub[1], sub[2]); u != "" {
			return u
		}
		return match
	}
	out := aossRefRe.ReplaceAllStringFunc(html, func(match string) string { return sign(match, aossRefRe) })
	return aossURLRe.ReplaceAllStringFunc(out, func(match string) string { return sign(match, aossURLRe) })
}

// GetMany 批量获取（自动去重 + 命中缓存免远程调用），返回 hash -> url。
func GetMany(hashes []string) map[string]string {
	out := make(map[string]string, len(hashes))
	seen := map[string]bool{}
	for _, h := range hashes {
		h = strings.ToLower(strings.TrimSpace(h))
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
