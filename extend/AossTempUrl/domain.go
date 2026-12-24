package AossTempUrl

import (
	"fmt"
	"net/url"
	"strings"

	"main.go/common/BaseModel/CommonModel"
	"main.go/extend/Cache"
)

/**
 * 附件输出域名覆盖（后台可开关）。
 *
 * AOSS 签发的 /file/ 临时地址默认使用 AOSS 返回的域名（image.tuuz.cc）。
 * 开启后只替换协议 + 域名，path 与签名查询参数保持不变，改走 CDN（默认 https://attach.tuuz.cc）。
 * 缓存里只存 AOSS 原始地址，覆盖在输出时进行，因此后台切换开关/域名后立即生效。
 */

const (
	// KeyAttachDomainEnabled 覆盖开关：空/1/true/on 视为开启，0/false/off 关闭。
	KeyAttachDomainEnabled = "aoss_attach_domain_enabled"
	// KeyAttachDomain 覆盖域名，支持 "attach.tuuz.cc" 或 "https://attach.tuuz.cc"。
	KeyAttachDomain = "aoss_attach_domain"
	// DefaultAttachDomain 未配置覆盖域名时的默认 CDN 域名。
	DefaultAttachDomain = "https://attach.tuuz.cc"

	paramKeyKV = "system_param:kv"
)

// paramValue 读取 system_param 参数值。
// 优先读 SystemParamModel 写入的统一 KV 快照；缓存未命中时直接查表，
// 反向依赖 SystemParamModel 会造成循环引用（其已依赖本包签发 Logo）。
func paramValue(key string) string {
	var kv map[string]string
	if Cache.GetJSON(paramKeyKV, &kv) && kv != nil {
		return strings.TrimSpace(kv[key])
	}
	v, err := CommonModel.RawQueryValue("SELECT `val` FROM system_param WHERE `key` = ?", key)
	if err != nil || v == nil {
		return ""
	}
	if b, ok := v.([]byte); ok {
		return strings.TrimSpace(string(b))
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// NormalizeAttachDomain 校验并归一化覆盖域名为 scheme://host。
// 仅允许 http/https，不接受路径、查询串或片段；未写协议时默认补 https://。
func NormalizeAttachDomain(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	host := strings.ToLower(u.Host)
	if len(host) > 200 || strings.ContainsAny(host, " \t\r\n/") {
		return "", false
	}
	return scheme + "://" + host, true
}

// attachDomainEnabled 覆盖开关是否开启；未配置时默认开启，开箱即走 CDN。
func attachDomainEnabled() bool {
	switch strings.ToLower(paramValue(KeyAttachDomainEnabled)) {
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

// attachDomainOrigin 当前生效的覆盖域名来源；关闭或配置非法时返回空串。
func attachDomainOrigin() string {
	if !attachDomainEnabled() {
		return ""
	}
	raw := paramValue(KeyAttachDomain)
	if raw == "" {
		return DefaultAttachDomain
	}
	origin, ok := NormalizeAttachDomain(raw)
	if !ok {
		return ""
	}
	return origin
}

// rewriteWithOrigin 把 raw 的协议 + 域名替换为 origin，保留 path 与 query；origin 为空时原样返回。
func rewriteWithOrigin(raw, origin string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || origin == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	b, err := url.Parse(origin)
	if err != nil || b.Host == "" {
		return raw
	}
	u.Scheme = b.Scheme
	u.Host = b.Host
	return u.String()
}

// rewriteDomain 按后台配置覆盖输出地址的协议 + 域名。
func rewriteDomain(raw string) string {
	return rewriteWithOrigin(raw, attachDomainOrigin())
}

// AttachDomainSettings 返回后台回显所需的开关与域名（未配置时给出默认值）。
func AttachDomainSettings() (enabled bool, domain string) {
	enabled = attachDomainEnabled()
	domain = paramValue(KeyAttachDomain)
	if domain == "" {
		domain = DefaultAttachDomain
	} else if origin, ok := NormalizeAttachDomain(domain); ok {
		domain = origin
	}
	return enabled, domain
}
