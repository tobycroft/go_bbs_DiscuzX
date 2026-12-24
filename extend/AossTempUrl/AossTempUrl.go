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
	"time"

	"github.com/tobycroft/AossGoSdk"
	"main.go/config/app_conf"
	"main.go/extend/Cache"
)

/**
 * AOSS 临时地址签发 + 进程内缓存。
 *
 * 历史采集数据里的图片是永久 attachment 地址（含 bucket 与 md5），
 * 展示时必须按 md5 + bucket 调 /v3/file/token/temp_url 改签为 file 临时地址。
 * 临时地址有有效期，不落库；缓存到过期前 10 分钟。
 */

var (
	httpClient = &http.Client{Timeout: 8 * time.Second}
)

const (
	defaultBucket = "stb_forum"
	aossEndpoint  = "https://upload.tuuz.cc:433"
	tempURLPath   = "/v3/file/token/temp_url"
	cacheURLKey   = "aoss:url:"
)

func ttl() int {
	return TempURLTTL()
}

// Get 用项目默认 bucket 签发临时地址；签发失败返回空串。
func Get(hash string) string {
	return GetWithBucket(hash, "")
}

// 头像落库地址形如 https://image.tuuz.cc:433/attachment/stb_avatar/<md5>.jpg，
// 从中取出真实 bucket：采集端把头像放在独立 bucket，按默认图片 bucket 签会 404。
var attachmentBucketRe = regexp.MustCompile(`/attachment/([A-Za-z0-9_-]+)/[0-9a-fA-F]{32}`)

func bucketFromAttachmentURL(raw string) string {
	if m := attachmentBucketRe.FindStringSubmatch(raw); len(m) > 1 {
		return m[1]
	}
	return ""
}

// GetAvatar 签发用户头像临时地址。
// bucket 优先取头像落库地址里的 /attachment/<bucket>/ 段（采集头像是 stb_avatar），
// 取不到时用 AOSS_BUCKET_AVATAR（默认 stb_avatar）；签名失败会再回退到项目默认 bucket，
// 兼容论坛自己上传到图片 bucket 的头像。
func GetAvatar(hash, avatarURL string) string {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash == "" || hash == "0" {
		return ""
	}
	bucket := bucketFromAttachmentURL(avatarURL)
	if bucket == "" {
		bucket = app_conf.AossBucketAvatar
	}
	return GetWithBucket(hash, bucket)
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

// avatarCacheScope 头像签名缓存的独立命名空间。
// 头像签名 TTL 跟随用户缓存配置（短），正文图片用全局默认 TTL（长），两者必须隔离：
// 共用 key 时，正文图片签发会命中头像写入的短 TTL URL，进而在缓存到期前提前失效。
const avatarCacheScope = "avatar|"

func cacheKey(bucket, hash string) string {
	return strings.ToLower(strings.TrimSpace(bucket)) + "|" + strings.ToLower(strings.TrimSpace(hash))
}

// cachedRawURL 读取缓存里的 AOSS 原始签名地址（未做域名覆盖）。
func cachedRawURL(key string) string {
	u, ok := Cache.GetString(cacheURLKey + key)
	if !ok {
		return ""
	}
	return u
}

// cachedURL 读取签好的临时地址；有效期由写入方的缓存 TTL 保证（始终短于签名有效期）。
// 走 Redis + 进程内缓存，重启后不用重新向 AOSS 换取地址。
// 缓存存 AOSS 原始地址，输出时按后台配置覆盖域名，切换开关后旧缓存立即生效。
func cachedURL(key string) string {
	u := cachedRawURL(key)
	if u == "" {
		return ""
	}
	return rewriteDomain(u)
}

// storeURLWithKeep 按指定时长缓存签名 URL；调用方保证 keep 短于签名有效期。
func storeURLWithKeep(key, u string, keep int) {
	if keep < 30 {
		keep = 30
	}
	Cache.SetString(cacheURLKey+key, u, time.Duration(keep)*time.Second)
}

// storeURLWithExpiry 按签名到期时间缓存 AOSS 原始地址：保留提前续签余量，最近 30 秒兜底。
func storeURLWithExpiry(key, rawURL string, expiresAt int64) {
	keep := int(expiresAt - time.Now().Unix() - reuseMargin())
	if keep < cacheMinKeep {
		keep = cacheMinKeep
	}
	storeURLWithKeep(key, rawURL, keep)
}

// requestTempURL 向 AOSS 换取临时地址，不含缓存逻辑；signTTL 为签名有效秒数。
// 返回 AOSS 原始地址与服务端给出的到期时间戳（拿不到时按 now+signTTL 估算）。
func requestTempURL(hash, bucket string, signTTL int) (string, int64) {
	if app_conf.AossSecret == "" {
		return "", 0
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := map[string]string{"hash": hash, "ttl": strconv.Itoa(signTTL)}
	if strings.TrimSpace(bucket) != "" {
		fields["bucket"] = bucket
	}
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			return "", 0
		}
	}
	if err := writer.Close(); err != nil {
		return "", 0
	}
	req, err := http.NewRequest(http.MethodPost, aossEndpoint+tempURLPath, &body)
	if err != nil {
		return "", 0
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	for k, v := range AossGoSdk.V3AuthHeaders(app_conf.AossSecret) {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", 0
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", 0
	}
	var ret struct {
		Code int `json:"code"`
		Data struct {
			Url       string          `json:"url"`
			FileURL   string          `json:"file_url"`
			ExpiredAt json.RawMessage `json:"expired_at"`
			ExpiresIn int64           `json:"expires_in"`
		} `json:"data"`
		Echo string `json:"echo"`
	}
	if json.Unmarshal(respBody, &ret) != nil || ret.Code != 0 {
		return "", 0
	}
	u := ret.Data.FileURL
	if u == "" {
		u = ret.Data.Url
	}
	if u == "" {
		return "", 0
	}
	expiresAt := parseRawInt64(ret.Data.ExpiredAt)
	if expiresAt <= 0 {
		if ret.Data.ExpiresIn > 0 {
			expiresAt = time.Now().Unix() + ret.Data.ExpiresIn
		} else {
			expiresAt = time.Now().Unix() + int64(signTTL)
		}
	}
	return u, expiresAt
}

// parseRawInt64 解析 JSON 数字或字符串形式的整数，失败返回 0。
func parseRawInt64(raw json.RawMessage) int64 {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "" || s == "null" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// sign 按当前有效期签发（正文图片等）：同一 bucket+md5 在有效期内复用同一个已签发地址，
// Redis 未命中时从 bbs_aoss_url 恢复，避免每次访问重新生成导致 CDN 缓存失效。
func sign(hash, bucket string) string {
	key := cacheKey(bucket, hash)
	if u := cachedURL(key); u != "" {
		return u
	}
	ref := normalizeRef(bucket, hash)
	if persisted := loadPersistedURLs([]Ref{ref}, time.Now().Unix()); len(persisted) > 0 {
		if entry, ok := persisted[ref]; ok {
			storeURLWithExpiry(key, entry.URL, entry.ExpiresAt)
			return rewriteDomain(entry.URL)
		}
	}
	u, expiresAt := requestTempURL(hash, bucket, ttl())
	if u == "" {
		return ""
	}
	persistURLs([]persistedURL{{Bucket: bucket, Hash: hash, URL: u, ExpiresAt: expiresAt}})
	storeURLWithExpiry(key, u, expiresAt)
	return rewriteDomain(u)
}

// GetAvatarWithTTL 按指定签名有效期签发头像临时地址，供用户卡片使用。
// 缓存时长 = signTTL - 60s：缓存期内 URL 始终有效，正好晚 60s 失效，
// 与「用户信息缓存失效一分钟后头像也失效」的语义一致；独立命名空间避免与正文长 TTL 签名串味。
func GetAvatarWithTTL(hash, avatarURL string, signTTL int) string {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash == "" || hash == "0" {
		return ""
	}
	if signTTL < 90 {
		signTTL = 90 // 保证缓存 30s 内签名仍有效
	}
	bucket := bucketFromAttachmentURL(avatarURL)
	if bucket == "" {
		bucket = app_conf.AossBucketAvatar
	}
	key := avatarCacheScope + cacheKey(bucket, hash)
	if u := cachedURL(key); u != "" {
		return u
	}
	if u, _ := requestTempURL(hash, bucket, signTTL); u != "" {
		storeURLWithKeep(key, u, signTTL-60)
		return rewriteDomain(u)
	}
	// 历史头像地址里的 bucket 段未必等于 AOSS 存储 bucket，回退默认 bucket。
	if strings.TrimSpace(bucket) != "" {
		fallbackKey := avatarCacheScope + cacheKey("", hash)
		if u := cachedURL(fallbackKey); u != "" {
			return u
		}
		if u, _ := requestTempURL(hash, "", signTTL); u != "" {
			storeURLWithKeep(fallbackKey, u, signTTL-60)
			return rewriteDomain(u)
		}
	}
	return ""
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

// Signer 按 bucket+md5 返回已签好的临时地址，供批量改写正文使用。
type Signer func(bucket, hash string) string

// RewriteHtml 把正文里的规范引用（以及尚未清洗的历史永久地址）改签为 file 临时地址。
// 论坛设定：只输出临时地址，不做任何回退——签发失败时输出空（src 置空），
// 既不回退永久地址，也不把 aoss:// 引用吐给前端。
func RewriteHtml(html string) string {
	return RewriteHtmlWith(html, GetWithBucket)
}

// RewriteHtmlWith 用调用方提供的签发函数改写正文；批量场景传入 SignerFor(SignMany(...))。
func RewriteHtmlWith(html string, signer Signer) string {
	if html == "" {
		return html
	}
	replace := func(match string, re *regexp.Regexp) string {
		sub := re.FindStringSubmatch(match)
		if len(sub) < 3 {
			return ""
		}
		return signer(sub[1], sub[2])
	}
	out := aossRefRe.ReplaceAllStringFunc(html, func(match string) string { return replace(match, aossRefRe) })
	return aossURLRe.ReplaceAllStringFunc(out, func(match string) string { return replace(match, aossURLRe) })
}

// Ref 一张图片的唯一引用：bucket + 32 位 md5。
type Ref struct {
	Bucket string
	Hash   string
}

func normalizeRef(bucket, hash string) Ref {
	return Ref{Bucket: strings.ToLower(strings.TrimSpace(bucket)), Hash: strings.ToLower(strings.TrimSpace(hash))}
}

func (r Ref) key() string { return cacheKey(r.Bucket, r.Hash) }

func (r Ref) valid() bool { return len(r.Hash) == 32 }

// RefsInHTML 提取正文里所有 AOSS 图片引用（含历史永久地址），供整帖一次性批量签发。
func RefsInHTML(html string) []Ref {
	if html == "" {
		return nil
	}
	seen := map[string]bool{}
	refs := []Ref{}
	add := func(match string, re *regexp.Regexp) {
		sub := re.FindStringSubmatch(match)
		if len(sub) < 3 {
			return
		}
		r := normalizeRef(sub[1], sub[2])
		if !r.valid() || seen[r.key()] {
			return
		}
		seen[r.key()] = true
		refs = append(refs, r)
	}
	for _, m := range aossRefRe.FindAllString(html, -1) {
		add(m, aossRefRe)
	}
	for _, m := range aossURLRe.FindAllString(html, -1) {
		add(m, aossURLRe)
	}
	return refs
}

// SignerFor 把批量签发结果包装成 RewriteHtmlWith 可用的查询函数。
func SignerFor(urls map[Ref]string) Signer {
	return func(bucket, hash string) string {
		return urls[normalizeRef(bucket, hash)]
	}
}

const batchSize = 100

// SignMany 一次批量签发多张图片，可跨 bucket；自动去重并跳过缓存命中的项。
// 批量接口失败或个别项未命中时回退到单张签发，保持原有可用性。
func SignMany(refs []Ref) map[Ref]string {
	out := make(map[Ref]string, len(refs))
	if len(refs) == 0 || app_conf.AossSecret == "" {
		return out
	}
	pending := make([]Ref, 0, len(refs))
	seen := map[string]bool{}
	for _, ref := range refs {
		ref = normalizeRef(ref.Bucket, ref.Hash)
		if !ref.valid() || seen[ref.key()] {
			continue
		}
		seen[ref.key()] = true
		if u := cachedRawURL(ref.key()); u != "" {
			out[ref] = u
			continue
		}
		pending = append(pending, ref)
	}
	if len(pending) == 0 {
		origin := attachDomainOrigin()
		for ref, u := range out {
			out[ref] = rewriteWithOrigin(u, origin)
		}
		return out
	}
	now := time.Now().Unix()
	// 已签发过的地址优先从数据库恢复并复用，保证同一 md5 在有效期内 URL 完全一致（便于 CDN 缓存）。
	if persisted := loadPersistedURLs(pending, now); len(persisted) > 0 {
		remaining := make([]Ref, 0, len(pending))
		for _, ref := range pending {
			if entry, ok := persisted[ref]; ok {
				storeURLWithExpiry(ref.key(), entry.URL, entry.ExpiresAt)
				out[ref] = entry.URL
				continue
			}
			remaining = append(remaining, ref)
		}
		pending = remaining
	}
	signTTL := ttl()
	if len(pending) > 0 {
		file := AossGoSdk.NewV3File(app_conf.AossSecret, "")
		for start := 0; start < len(pending); start += batchSize {
			end := start + batchSize
			if end > len(pending) {
				end = len(pending)
			}
			chunk := pending[start:end]
			queries := make([]AossGoSdk.V3HashQuery, 0, len(chunk))
			for _, ref := range chunk {
				queries = append(queries, AossGoSdk.V3HashQuery{Md5: ref.Hash, Bucket: ref.Bucket, TTL: signTTL})
			}
			results, err := file.BatchGetUploadedFileUrlByHash(queries)
			if err != nil {
				for _, ref := range chunk {
					if u := GetWithBucket(ref.Hash, ref.Bucket); u != "" {
						out[ref] = u
					}
				}
				continue
			}
			byKey := make(map[string]AossGoSdk.V3HashQueryResult, len(results))
			for _, res := range results {
				byKey[cacheKey(res.Bucket, res.Md5)] = res
			}
			toPersist := make([]persistedURL, 0, len(chunk))
			for _, ref := range chunk {
				res, ok := byKey[ref.key()]
				u := res.File.FileUrl
				if u == "" {
					u = res.File.Url
				}
				if !ok || !res.Exists || u == "" {
					if u = GetWithBucket(ref.Hash, ref.Bucket); u != "" {
						out[ref] = u
					}
					continue
				}
				expiresAt := res.File.FileExpiredAt
				if expiresAt <= 0 {
					expiresAt = time.Now().Unix() + int64(signTTL)
				}
				storeURLWithExpiry(ref.key(), u, expiresAt)
				toPersist = append(toPersist, persistedURL{Bucket: ref.Bucket, Hash: ref.Hash, URL: u, ExpiresAt: expiresAt})
				out[ref] = u
			}
			persistURLs(toPersist)
		}
		for _, ref := range pending {
			if _, ok := out[ref]; !ok {
				if u := GetWithBucket(ref.Hash, ref.Bucket); u != "" {
					out[ref] = u
				}
			}
		}
	}
	// 统一在输出时覆盖域名，缓存里保留 AOSS 原始地址。
	origin := attachDomainOrigin()
	for ref, u := range out {
		out[ref] = rewriteWithOrigin(u, origin)
	}
	return out
}

// FirstRef 提取正文里第一个 aoss://bucket/md5 引用，供看板提取封面图。
func FirstRef(html string) (bucket, hash string) {
	sub := aossRefRe.FindStringSubmatch(html)
	if len(sub) < 3 {
		return "", ""
	}
	return sub[1], sub[2]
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
