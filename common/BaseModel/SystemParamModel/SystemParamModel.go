package SystemParamModel

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/tobycroft/gorose-pro"
	"main.go/common/BaseModel/CommonModel"
	"main.go/extend/AossTempUrl"
	"main.go/tuuz"
	"main.go/tuuz/Log"
)

const Table = "system_param"

func Api_find_val(key interface{}) interface{} {
	db := tuuz.Db().Table(Table)
	where := map[string]interface{}{
		"key": key,
	}
	db.Where(where)
	ret, err := db.Value("val")
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	} else {
		return ret
	}
}

func Api_KV() map[string]string {
	db := tuuz.Db().Table(Table)
	ret, err := db.Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	} else {
		arr := map[string]string{}
		for _, data := range ret {
			arr[data["key"].(string)] = data["val"].(string)
		}
		return arr
	}
}

func Api_select() []gorose.Data {
	db := tuuz.Db().Table(Table)
	ret, err := db.Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	} else {
		return ret
	}
}

// 首页看板四类数量配置键，后台接口与看板接口共用，避免各处硬编码漂移。
const (
	DashboardKeyImage   = "dashboard_image_count"
	DashboardKeyThreads = "dashboard_latest_threads_count"
	DashboardKeyReplies = "dashboard_latest_replies_count"
	DashboardKeyHot     = "dashboard_hot_topics_count"
	// DashboardKeySourceFids 首页「最新主题 / 最新回复」的来源板块，逗号分隔 fid；空=全部板块。
	DashboardKeySourceFids = "dashboard_source_fids"
	// DashboardKeyRefreshInterval 首页看板后台定时刷新间隔（秒）；缺省 60，合法范围 5~86400。
	DashboardKeyRefreshInterval = "dashboard_refresh_interval"
	// UserCacheKeyTTL 用户信息缓存时长（秒）；缺省 300，合法范围 0~604800，0=关闭缓存。
	UserCacheKeyTTL = "user_cache_ttl"

	// SiteKeyName / SiteKeyLogo / SiteKeyLogoHash / SiteKeyFooter 站点名称、Logo 与页脚。
	SiteKeyName     = "site_name"
	SiteKeyLogo     = "site_logo"
	SiteKeyLogoHash = "site_logo_hash"
	SiteKeyFooter   = "site_footer"
	// SiteKeyTheme 全站默认界面风格：default=现行样式，classic=老版 Discuz 风格。
	SiteKeyTheme = "site_theme"

	// 注册 / 登录开关：缺省视为开启，兼容尚未写入这两个键的旧部署。
	RegistrationKeyEnabled = "registration_enabled"
	LoginKeyEnabled        = "login_enabled"
)

const (
	DefaultSiteName   = "DiscuzX 社区"
	DefaultSiteLogo   = ""
	DefaultSiteFooter = ""

	ThemeDefault = "default"
	ThemeClassic = "classic"
)

// ParseSourceFids 解析逗号分隔的板块 fid；非法项直接丢弃，空串返回空切片（表示不限板块）。
func ParseSourceFids(raw string) []int64 {
	out := make([]int64, 0, 8)
	seen := map[int64]bool{}
	for _, part := range strings.Split(raw, ",") {
		fid, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || fid <= 0 || seen[fid] {
			continue
		}
		seen[fid] = true
		out = append(out, fid)
	}
	return out
}

// DashboardSourceFids 首页「最新主题 / 最新回复」的来源板块；空表示全部板块。
func DashboardSourceFids() []int64 {
	return ParseSourceFids(fmt.Sprint(Api_find_val(DashboardKeySourceFids)))
}

const (
	DashboardRefreshDefault = 60
	DashboardRefreshMin     = 5
	DashboardRefreshMax     = 86400
)

// NormalizeDashboardRefreshInterval 校验刷新间隔（秒），非法或越界回退默认值。
func NormalizeDashboardRefreshInterval(v int) int {
	if v < DashboardRefreshMin || v > DashboardRefreshMax {
		return DashboardRefreshDefault
	}
	return v
}

// DashboardRefreshInterval 读取后台配置的看板刷新间隔（秒），已 clamp 到合法范围。
func DashboardRefreshInterval() int {
	n := DashboardRefreshDefault
	if raw := Api_find_val(DashboardKeyRefreshInterval); raw != nil {
		if v, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
			n = v
		}
	}
	return NormalizeDashboardRefreshInterval(n)
}

const (
	UserCacheTTLDefault = 300
	UserCacheTTLMin     = 0      // 0 表示关闭缓存，用户信息每次回源 MySQL
	UserCacheTTLMax     = 604800 // 7 天
)

// NormalizeUserCacheTTL 校验用户信息缓存时长（秒），非法或越界回退默认值。
func NormalizeUserCacheTTL(v int) int {
	if v < UserCacheTTLMin || v > UserCacheTTLMax {
		return UserCacheTTLDefault
	}
	return v
}

// UserCacheTTL 读取后台配置的用户信息缓存时长（秒），已 clamp 到合法范围。
func UserCacheTTL() int {
	n := UserCacheTTLDefault
	if raw := Api_find_val(UserCacheKeyTTL); raw != nil {
		if v, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
			n = v
		}
	}
	return NormalizeUserCacheTTL(n)
}

// NormalizeSiteTheme 校验界面风格键；空值或未知值回退默认风格。
func NormalizeSiteTheme(theme string) string {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case ThemeClassic:
		return ThemeClassic
	default:
		return ThemeDefault
	}
}

// EnabledFlag 解析开关值；空值（未配置）视为开启，保持旧部署行为不变。
func EnabledFlag(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// EnabledValue 把开关值归一为 "1"/"0"。
func EnabledValue(enabled bool) string {
	if enabled {
		return "1"
	}
	return "0"
}

// RegistrationEnabled / LoginEnabled 供接口层直接判断，不依赖 SiteSettings 的 KV 快照。
func RegistrationEnabled() bool {
	return EnabledFlag(stringValue(Api_find_val(RegistrationKeyEnabled)))
}

func LoginEnabled() bool {
	return EnabledFlag(stringValue(Api_find_val(LoginKeyEnabled)))
}

// SiteSettings 读取站点名称、Logo 与页脚；Logo 存 AOSS hash 时按 hash 现签临时地址。
func SiteSettings() map[string]string {
	kv := Api_KV()
	name := kv[SiteKeyName]
	if name == "" {
		name = DefaultSiteName
	}
	logo := kv[SiteKeyLogo]
	logoHash := strings.ToLower(strings.TrimSpace(kv[SiteKeyLogoHash]))
	if logoHash != "" {
		if signed := AossTempUrl.Get(logoHash); signed != "" {
			logo = signed
		}
	}
	return map[string]string{
		"site_name":            name,
		"site_logo":            logo,
		"site_logo_hash":       logoHash,
		"site_footer":          kv[SiteKeyFooter],
		"site_theme":           NormalizeSiteTheme(kv[SiteKeyTheme]),
		"registration_enabled": EnabledValue(EnabledFlag(kv[RegistrationKeyEnabled])),
		"login_enabled":        EnabledValue(EnabledFlag(kv[LoginKeyEnabled])),
	}
}

// Api_set_val 按主键 key 写入/更新 KV 参数（upsert）。
func Api_set_val(key string, val string) error {
	_, err := CommonModel.RawExec(
		"INSERT INTO "+Table+" (`key`, `val`, `updated_at`) VALUES (?, ?, NOW()) ON DUPLICATE KEY UPDATE `val` = VALUES(`val`), `updated_at` = NOW()",
		key, val,
	)
	return err
}

// 采集器配置键：令牌只存 DB，不回显明文；enabled=0 时 ingest 直接拒绝。
const (
	CollectorKeyToken   = "collector_token"
	CollectorKeyEnabled = "collector_enabled"
)

func stringValue(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

// CollectorToken 返回后台配置的采集器令牌；为空时由调用方回退部署级配置。
func CollectorToken() string {
	return stringValue(Api_find_val(CollectorKeyToken))
}

// CollectorEnabled 返回采集器写入是否启用，缺省视为启用，兼容旧部署。
func CollectorEnabled() bool {
	v := stringValue(Api_find_val(CollectorKeyEnabled))
	// 未配置时保持旧行为：只要令牌有效就允许写入。
	return v == "" || (v != "0" && !strings.EqualFold(v, "false"))
}
