package AossTempUrl

import (
	"strconv"
	"strings"

	"main.go/config/app_conf"
)

/**
 * 附件/正文图片临时地址有效期配置（后台可调）。
 *
 * 优先级：后台 system_param.aoss_temp_url_ttl > 部署环境变量 AOSS_TEMP_URL_TTL > 默认 24h。
 * 有效期越长，同一 URL 复用越久，CDN 缓存命中越高；到期后下次访问自动重新签发。
 */

const (
	// KeyTempURLTTL 后台配置的临时地址有效期（秒）。
	KeyTempURLTTL = "aoss_temp_url_ttl"
	// TempURLTTLMin 最短有效期 15 分钟：需覆盖帖子详情缓存(5min) + 提前续签余量。
	TempURLTTLMin = 900
	// TempURLTTLMax AOSS 临时地址上限 7 天。
	TempURLTTLMax = 604800
	// DefaultTempURLTTL 未配置时的默认有效期 24h。
	DefaultTempURLTTL = 86400
)

// TempURLTTL 读取当前生效的临时地址有效期（秒）。
func TempURLTTL() int {
	if raw := paramValue(KeyTempURLTTL); raw != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n >= TempURLTTLMin && n <= TempURLTTLMax {
			return n
		}
	}
	if raw := strings.TrimSpace(app_conf.AossTempUrlTTL); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= TempURLTTLMax {
			return n
		}
	}
	return DefaultTempURLTTL
}
