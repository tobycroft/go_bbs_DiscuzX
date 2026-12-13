package ForumStatus

import (
	"strings"
	"sync"
	"time"

	"main.go/common/BaseModel/SystemParamModel"
)

// 论坛开闭状态持久化在 system_param，AdminUIDS 之外的用户一律只读。
const (
	Key      = "forum_closed"
	cacheTTL = 5 * time.Second
)

var (
	mu      sync.RWMutex
	cached  bool
	cacheAt time.Time
)

// Closed 读取论坛是否已关闭；短时缓存避免每个请求都查库。
func Closed() bool {
	mu.RLock()
	fresh := time.Since(cacheAt) < cacheTTL
	val := cached
	mu.RUnlock()
	if fresh {
		return val
	}
	val = load()
	mu.Lock()
	cached = val
	cacheAt = time.Now()
	mu.Unlock()
	return val
}

func load() bool {
	raw := SystemParamModel.Api_find_val(Key)
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v) == "1"
	case []byte:
		return strings.TrimSpace(string(v)) == "1"
	case int64:
		return v == 1
	case int:
		return v == 1
	case float64:
		return v == 1
	}
	return false
}

// Set 写入论坛开闭状态并刷新缓存。
func Set(closed bool) error {
	val := "0"
	if closed {
		val = "1"
	}
	if err := SystemParamModel.Api_set_val(Key, val); err != nil {
		return err
	}
	mu.Lock()
	cached = closed
	cacheAt = time.Now()
	mu.Unlock()
	return nil
}
