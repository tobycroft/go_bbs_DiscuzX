package Cache

import (
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"main.go/config/app_conf"
	"main.go/tuuz/Redis"
)

/**
 * 统一缓存入口：Redis 优先，Redis 未配置或临时不可用时自动退化为进程内缓存（带 TTL）。
 *
 * 约定：
 *  - 键名不带项目前缀，tuuz/Redis 内部已拼 app_conf.Project。
 *  - 所有读写失败都静默降级为“未命中”，缓存不可用绝不能影响接口可用性。
 *  - Redis 报错后进入 30 秒降级期，避免网络黑洞时每条命令都等满超时。
 */

type entry struct {
	data   []byte
	expire time.Time
}

var (
	local        sync.Map // key -> entry
	counts       sync.Map // key -> int64
	degradeUntil atomic.Int64

	hashMu    sync.Mutex
	hashLocal = map[string]map[string]int64{} // key -> field -> 整数值

	rateMu    sync.Mutex
	rateLocal = map[string]rateEntry{} // 限流固定窗口计数（Redis 不可用时的本地降级）
)

type rateEntry struct {
	count  int64
	expire time.Time
}

const degradeWindow = 30 * time.Second

// Enabled Redis 是否已配置。
func Enabled() bool {
	return app_conf.Redicon_on
}

// redisOK 当前是否应该走 Redis（已配置且不在降级期）。
func redisOK() bool {
	if !app_conf.Redicon_on {
		return false
	}
	return time.Now().UnixNano() > degradeUntil.Load()
}

func markDegrade() {
	degradeUntil.Store(time.Now().Add(degradeWindow).UnixNano())
}

// GetJSON 读取并反序列化，命中返回 true。
func GetJSON(key string, dst interface{}) bool {
	data, ok := GetBytes(key)
	if !ok {
		return false
	}
	return json.Unmarshal(data, dst) == nil
}

// SetJSON 序列化后写入缓存。
func SetJSON(key string, value interface{}, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	data, err := json.Marshal(value)
	if err != nil {
		return
	}
	SetBytes(key, data, ttl)
}

// GetString 读取纯字符串缓存（图片临时地址等）。
func GetString(key string) (string, bool) {
	data, ok := GetBytes(key)
	if !ok {
		return "", false
	}
	return string(data), true
}

// SetString 写入纯字符串缓存。
func SetString(key, value string, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	SetBytes(key, []byte(value), ttl)
}

// GetBytes 读取原始字节。
func GetBytes(key string) ([]byte, bool) {
	if redisOK() {
		data, err := Redis.String_getBytes(key)
		if err == nil {
			return data, true
		}
		// redis.Nil 是正常的未命中，不能算故障。
		if !errors.Is(err, redis.Nil) {
			markDegrade()
		} else {
			return nil, false
		}
	}
	if v, ok := local.Load(key); ok {
		e := v.(entry)
		// expire 为零值表示持久化（后台定时刷新写入的看板数据），永不过期。
		if e.expire.IsZero() || time.Now().Before(e.expire) {
			return e.data, true
		}
		local.Delete(key)
	}
	return nil, false
}

// SetBytes 写入原始字节；Redis 与进程内缓存同时写，降级期间仍有本地缓存兜底。
func SetBytes(key string, data []byte, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	local.Store(key, entry{data: data, expire: time.Now().Add(ttl)})
	if redisOK() {
		if err := Redis.String_set(key, data, ttl); err != nil {
			markDegrade()
		}
	}
}

// SetBytesPersist 持久化写入：进程内永不过期，Redis 不设过期时间。
// 供“后台定时刷新、读路径只读缓存”的看板数据使用——只要后台没刷新，首页就一直读到上一份数据。
func SetBytesPersist(key string, data []byte) {
	local.Store(key, entry{data: data, expire: time.Time{}})
	if redisOK() {
		if err := Redis.String_set(key, data, 0); err != nil {
			markDegrade()
		}
	}
}

// SetJSONPersist 序列化后持久化写入缓存。
func SetJSONPersist(key string, value interface{}) {
	data, err := json.Marshal(value)
	if err != nil {
		return
	}
	SetBytesPersist(key, data)
}

// Del 删除缓存键（Redis 与进程内同时清理）。
func Del(keys ...string) {
	for _, key := range keys {
		local.Delete(key)
		if redisOK() {
			if err := Redis.Del(key); err != nil {
				markDegrade()
			}
		}
	}
}

// Incr 版本号自增，用于让“无法枚举的批量键”整体失效。
func Incr(key string) int64 {
	if redisOK() {
		n, err := Redis.String_int64_incr(key, 1)
		if err == nil {
			// 版本号只需覆盖缓存 TTL，过期后自动回到 0，不会无限堆积。
			_ = Redis.Expire(key, 7*24*time.Hour)
			counts.Store(key, n)
			return n
		}
		markDegrade()
	}
	prev, _ := counts.LoadOrStore(key, int64(0))
	next := prev.(int64) + 1
	counts.Store(key, next)
	return next
}

// IncrWithTTL 固定窗口计数自增，首次写入时设置 TTL；Redis 优先，不可用时退化为进程内计数。
// 用于接口限流：key 需包含窗口编号，避免旧计数长期堆积。
func IncrWithTTL(key string, ttl time.Duration) int64 {
	if ttl <= 0 {
		return 0
	}
	if redisOK() {
		n, err := Redis.String_int64_incr(key, 1)
		if err == nil {
			if n == 1 {
				_ = Redis.Expire(key, ttl)
			}
			return n
		}
		markDegrade()
	}
	now := time.Now()
	rateMu.Lock()
	defer rateMu.Unlock()
	if len(rateLocal) > 20000 {
		for k, v := range rateLocal {
			if now.After(v.expire) {
				delete(rateLocal, k)
			}
		}
	}
	e, ok := rateLocal[key]
	if !ok || now.After(e.expire) {
		e = rateEntry{expire: now.Add(ttl)}
	}
	e.count++
	rateLocal[key] = e
	return e.count
}

// Counter 读取版本号，不存在返回 0。
func Counter(key string) int64 {
	if redisOK() {
		n, err := Redis.String_getInt64(key)
		if err == nil {
			return n
		}
		if !errors.Is(err, redis.Nil) {
			markDegrade()
		}
		if v, ok := counts.Load(key); ok {
			return v.(int64)
		}
		return 0
	}
	if v, ok := counts.Load(key); ok {
		return v.(int64)
	}
	return 0
}

// ---------- Hash 整数读写：版块新帖版本 / 每人已读游标 ----------

func rememberHash(key, field string, value int64) {
	hashMu.Lock()
	defer hashMu.Unlock()
	m, ok := hashLocal[key]
	if !ok {
		m = map[string]int64{}
		hashLocal[key] = m
	}
	m[field] = value
}

func localHashIncr(key, field string) int64 {
	hashMu.Lock()
	defer hashMu.Unlock()
	m, ok := hashLocal[key]
	if !ok {
		m = map[string]int64{}
		hashLocal[key] = m
	}
	m[field]++
	return m[field]
}

func localHashGet(key, field string) int64 {
	hashMu.Lock()
	defer hashMu.Unlock()
	return hashLocal[key][field]
}

// HashIncr 对 hash 字段自增；Redis 不可用时退化为进程内计数。
func HashIncr(key, field string) int64 {
	if redisOK() {
		n, err := Redis.Hash_field_incr(key, field, int64(1))
		if err == nil {
			rememberHash(key, field, n)
			return n
		}
		markDegrade()
	}
	return localHashIncr(key, field)
}

// HashSetInt 写入 hash 整数字段。
func HashSetInt(key, field string, value int64) {
	rememberHash(key, field, value)
	if redisOK() {
		if err := Redis.Hash_set(key, field, value); err != nil {
			markDegrade()
		}
	}
}

// HashGetInt 读取 hash 整数字段，不存在返回 0。
func HashGetInt(key, field string) int64 {
	if redisOK() {
		v, err := Redis.Hash_get_field(key, field)
		if err == nil {
			if n, e := strconv.ParseInt(v, 10, 64); e == nil {
				rememberHash(key, field, n)
				return n
			}
		} else if !errors.Is(err, redis.Nil) {
			markDegrade()
		}
	}
	return localHashGet(key, field)
}

// HashGetAllInt 读取整个 hash 的整数值；未命中或 Redis 不可用时回退进程内副本。
func HashGetAllInt(key string) map[string]int64 {
	out := map[string]int64{}
	if redisOK() {
		values, err := Redis.Hash_get_all_int64(key)
		if err == nil {
			for field, n := range values {
				out[field] = n
				rememberHash(key, field, n)
			}
			return out
		}
		markDegrade()
	}
	hashMu.Lock()
	defer hashMu.Unlock()
	for field, n := range hashLocal[key] {
		if _, ok := out[field]; !ok {
			out[field] = n
		}
	}
	return out
}
