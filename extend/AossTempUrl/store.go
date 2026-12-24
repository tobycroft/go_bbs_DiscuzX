package AossTempUrl

import (
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"main.go/common/BaseModel/CommonModel"
)

/**
 * 已签发附件链接的持久化（bbs_aoss_url）。
 *
 * 同一 bucket + md5 在有效期内复用同一个已签发地址（相同的 path、签名参数与过期时间），
 * 这样帖子 HTML 与 CDN 都能长期缓存同一 URL。Redis/进程缓存只作热缓存，
 * 丢失或重启后从 MySQL 恢复，不必重新向 AOSS 换取。
 * 只持久化正文/附件图片；头像走独立短 TTL 缓存，不落这张表。
 */

const (
	urlTableName    = "bbs_aoss_url"
	urlScopeContent = "content"
	// urlReuseMargin 到期前预留的续签余量（秒），避免帖子详情缓存(5min)里出现即将失效的地址。
	urlReuseMargin = 600
	cacheMinKeep   = 30
	cleanupEvery   = int64(3600)
)

var (
	urlTableReady atomic.Bool
	urlTableMu    sync.Mutex
	lastCleanup   atomic.Int64
)

type persistedURL struct {
	Bucket    string
	Hash      string
	URL       string
	ExpiresAt int64 // unix 秒
}

// ensureURLTable 幂等建表；失败不置位，下次调用重试。
func ensureURLTable() {
	if urlTableReady.Load() {
		return
	}
	urlTableMu.Lock()
	defer urlTableMu.Unlock()
	if urlTableReady.Load() {
		return
	}
	_, err := CommonModel.RawExec("CREATE TABLE IF NOT EXISTS " + urlTableName + " (" +
		"scope VARCHAR(16) NOT NULL DEFAULT ''," +
		"bucket VARCHAR(64) NOT NULL DEFAULT ''," +
		"md5 CHAR(32) NOT NULL," +
		"url VARCHAR(1024) NOT NULL DEFAULT ''," +
		"expires_at BIGINT NOT NULL DEFAULT 0," +
		"updated_at DATETIME NOT NULL," +
		"PRIMARY KEY (scope, bucket, md5)," +
		"KEY idx_expires (expires_at)" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4")
	if err == nil {
		urlTableReady.Store(true)
	}
}

// reuseMargin 当前允许复用的最小剩余有效期：默认 10 分钟；有效期配置很小时按一半兜底。
func reuseMargin() int64 {
	m := int64(urlReuseMargin)
	if t := int64(ttl()); t < m*2 {
		m = t / 2
	}
	if m < cacheMinKeep {
		m = cacheMinKeep
	}
	return m
}

// loadPersistedURLs 批量读取仍在有效期内的持久化地址，key 为 bucket|md5（已归一化）。
func loadPersistedURLs(refs []Ref, now int64) map[Ref]persistedURL {
	out := make(map[Ref]persistedURL, len(refs))
	if len(refs) == 0 {
		return out
	}
	ensureURLTable()
	margin := reuseMargin()
	hashes := make([]string, 0, len(refs))
	byKey := make(map[string]Ref, len(refs))
	seenHash := make(map[string]bool, len(refs))
	for _, ref := range refs {
		r := normalizeRef(ref.Bucket, ref.Hash)
		if !r.valid() {
			continue
		}
		byKey[r.key()] = r
		if !seenHash[r.Hash] {
			seenHash[r.Hash] = true
			hashes = append(hashes, r.Hash)
		}
	}
	if len(hashes) == 0 {
		return out
	}
	for start := 0; start < len(hashes); start += batchSize {
		end := start + batchSize
		if end > len(hashes) {
			end = len(hashes)
		}
		chunk := hashes[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]interface{}, 0, len(chunk)+1)
		args = append(args, urlScopeContent)
		for _, h := range chunk {
			args = append(args, h)
		}
		rows, err := CommonModel.RawQuery(
			"SELECT bucket, md5, url, expires_at FROM "+urlTableName+" WHERE scope = ? AND md5 IN ("+placeholders+")",
			args...)
		if err != nil {
			continue
		}
		for _, row := range rows {
			bucket, _ := row["bucket"].(string)
			hash, _ := row["md5"].(string)
			u, _ := row["url"].(string)
			exp := asInt64(row["expires_at"])
			ref, ok := byKey[cacheKey(bucket, hash)]
			if !ok || u == "" || exp-now <= margin {
				continue
			}
			out[ref] = persistedURL{Bucket: bucket, Hash: hash, URL: u, ExpiresAt: exp}
		}
	}
	return out
}

// persistURLs 批量写入/更新已签发地址，并按小时清理过期行。
func persistURLs(items []persistedURL) {
	if len(items) == 0 {
		return
	}
	ensureURLTable()
	now := time.Now().Unix()
	maybeCleanupExpired(now)
	for start := 0; start < len(items); start += batchSize {
		end := start + batchSize
		if end > len(items) {
			end = len(items)
		}
		chunk := items[start:end]
		values := make([]string, 0, len(chunk))
		args := make([]interface{}, 0, len(chunk)*5)
		for _, it := range chunk {
			if strings.TrimSpace(it.URL) == "" {
				continue
			}
			values = append(values, "(?,?,?,?,?,NOW())")
			args = append(args,
				urlScopeContent,
				strings.ToLower(strings.TrimSpace(it.Bucket)),
				strings.ToLower(strings.TrimSpace(it.Hash)),
				it.URL,
				it.ExpiresAt,
			)
		}
		if len(values) == 0 {
			continue
		}
		_, _ = CommonModel.RawExec(
			"INSERT INTO "+urlTableName+" (scope, bucket, md5, url, expires_at, updated_at) VALUES "+
				strings.Join(values, ",")+
				" ON DUPLICATE KEY UPDATE url = VALUES(url), expires_at = VALUES(expires_at), updated_at = NOW()",
			args...)
	}
}

// maybeCleanupExpired 每小时最多清理一次已过期一天以上的旧行，避免表无限增长。
func maybeCleanupExpired(now int64) {
	last := lastCleanup.Load()
	if last != 0 && now-last < cleanupEvery {
		return
	}
	if !lastCleanup.CompareAndSwap(last, now) {
		return
	}
	go func(cutoff int64) {
		_, _ = CommonModel.RawExec("DELETE FROM "+urlTableName+" WHERE expires_at < ?", cutoff)
	}(now - 86400)
}

func asInt64(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case uint64:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(strings.TrimSpace(string(x)), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	case float64:
		return int64(x)
	}
	return 0
}
