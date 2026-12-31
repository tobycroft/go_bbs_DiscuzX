package route

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/config/app_conf"
	"main.go/extend/Cache"
	"main.go/tuuz/RET"
)

// RateLimitMiddleware 统一请求体大小限制与 IP / 单账号限流。
// 配置由后台 system_param 提供，部署级 SECURE_RATE_LIMIT_PER_MINUTE、SECURE_WHITELIST_IPS 作为缺省与白名单。
// 计数优先级：Redis 原子自增（跨实例生效），Redis 不可用时自动退化为本进程固定窗口计数。
func RateLimitMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		if !enforceBodyLimit(c) {
			return
		}
		cfg := currentRateLimitConfig()
		if !cfg.enabled || isWhitelistedIP(c.ClientIP()) {
			c.Next()
			return
		}
		window := strconv.FormatInt(time.Now().Unix()/60, 10)
		if cfg.ipPerMinute > 0 {
			ip := c.ClientIP()
			if ip != "" {
				key := "ratelimit:ip:" + ip + ":" + window
				if Cache.IncrWithTTL(key, 61*time.Second) > int64(cfg.ipPerMinute) {
					rejectRateLimit(c)
					return
				}
			}
		}
		if cfg.uidPerMinute > 0 {
			uid := BaseController.AuthUID(c)
			if uid > 0 {
				key := "ratelimit:uid:" + strconv.FormatInt(uid, 10) + ":" + window
				if Cache.IncrWithTTL(key, 61*time.Second) > int64(cfg.uidPerMinute) {
					rejectRateLimit(c)
					return
				}
			}
		}
		c.Next()
	}
}

func enforceBodyLimit(c *gin.Context) bool {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	limit := int64(app_conf.MaxRequestBodySize)
	if c.Request.ContentLength > limit {
		c.Status(http.StatusRequestEntityTooLarge)
		c.Abort()
		return false
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		c.Status(http.StatusRequestEntityTooLarge)
		c.Abort()
		return false
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	c.Request.ContentLength = int64(len(body))
	return true
}

func rejectRateLimit(c *gin.Context) {
	c.Header("Retry-After", "60")
	RET.Fail(c, 429, nil, "请求过于频繁，请稍后再试")
}

type rateLimitConfig struct {
	enabled      bool
	ipPerMinute  int
	uidPerMinute int
}

var (
	rateCfgMu   sync.Mutex
	rateCfgAt   time.Time
	rateCfgSnap rateLimitConfig
)

// 后台配置 10 秒内复用，避免每个请求都读写配置缓存。
func currentRateLimitConfig() rateLimitConfig {
	rateCfgMu.Lock()
	defer rateCfgMu.Unlock()
	if time.Since(rateCfgAt) < 10*time.Second {
		return rateCfgSnap
	}
	s := SystemParamModel.RateLimitSettings()
	rateCfgSnap = rateLimitConfig{
		enabled:      s["enabled"].(bool),
		ipPerMinute:  s["ip_per_minute"].(int),
		uidPerMinute: s["uid_per_minute"].(int),
	}
	rateCfgAt = time.Now()
	return rateCfgSnap
}

func isWhitelistedIP(ip string) bool {
	if ip == "" || len(app_conf.WhitelistIPs) == 0 {
		return false
	}
	parsed := net.ParseIP(ip)
	for _, raw := range app_conf.WhitelistIPs {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if item == ip {
			return true
		}
		if parsed != nil && strings.Contains(item, "/") {
			if _, cidr, err := net.ParseCIDR(item); err == nil && cidr.Contains(parsed) {
				return true
			}
		}
	}
	return false
}
