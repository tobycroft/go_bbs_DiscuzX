package SystemParamModel

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tobycroft/gorose-pro"
	"main.go/common/BaseModel/CommonModel"
	"main.go/config/app_conf"
	"main.go/extend/AossTempUrl"
	"main.go/extend/Cache"
	"main.go/tuuz"
	"main.go/tuuz/Log"
)

const Table = "system_param"

const (
	// cacheKeyKV 全部参数的统一缓存键；写入统一走 Api_set_val，失败即删键。
	cacheKeyKV = "system_param:kv"
	kvCacheTTL = 300 * time.Second
)

// Api_find_val 读取单个参数，走与 Api_KV 相同的缓存快照。
func Api_find_val(key interface{}) interface{} {
	kv := Api_KV()
	if kv == nil {
		return nil
	}
	if v, ok := kv[fmt.Sprint(key)]; ok {
		return v
	}
	return nil
}

// Api_KV 读取全部参数：变更频率低，统一从 Redis 缓存快照读取（自动降级进程内），
// 由 Api_set_val 在写入后失效，避免每个请求都全表查一次 system_param。
func Api_KV() map[string]string {
	var cached map[string]string
	if Cache.GetJSON(cacheKeyKV, &cached) && cached != nil {
		return cached
	}
	db := tuuz.Db().Table(Table)
	ret, err := db.Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	arr := map[string]string{}
	for _, data := range ret {
		key, _ := data["key"].(string)
		val, _ := data["val"].(string)
		arr[key] = val
	}
	Cache.SetJSON(cacheKeyKV, arr, kvCacheTTL)
	return arr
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
	// SiteKeyDescription 站点 SEO 描述，用于 Spider simple HTML 与 SPA 的 meta description。
	SiteKeyDescription = "site_description"
	// SiteKeyTheme 全站默认界面风格：default=现行样式，classic=老版 Discuz 风格。
	SiteKeyTheme = "site_theme"
	// SiteKeyVerifyMeta 搜索引擎站点验证 meta 标签，按行存储（仅保留 name/content 属性）。
	SiteKeyVerifyMeta = "site_verify_meta"
	// SEO 专项设置：规范域名、语言、关键词、标题分隔符、描述补充、ICP 备案、robots 附加规则与 Spider 输出上限。
	SeoKeySiteURL          = "site_url"
	SeoKeyLanguage         = "site_language"
	SeoKeyKeywords         = "site_keywords"
	SeoKeyTitleSeparator   = "seo_title_separator"
	SeoKeyDescSupplement   = "seo_description_supplement"
	SeoKeyICP              = "site_icp"
	SeoKeyRobotsExtra      = "robots_extra"
	SeoKeyForumTopicsLimit = "spider_forum_topics_limit"
	SeoKeyThreadPostsLimit = "spider_thread_posts_limit"

	// 注册 / 登录开关：缺省视为开启，兼容尚未写入这两个键的旧部署。
	RegistrationKeyEnabled = "registration_enabled"
	LoginKeyEnabled        = "login_enabled"

	// 全局限流配置：按 IP 与按单账号每分钟请求上限；0 表示该项不限制。
	RateLimitKeyEnabled   = "rate_limit_enabled"
	RateLimitKeyIPPerMin  = "rate_limit_ip_per_minute"
	RateLimitKeyUIDPerMin = "rate_limit_uid_per_minute"
	RateLimitMaxPerMinute = 100000
)

const (
	DefaultSiteName        = "DiscuzX 社区"
	DefaultSiteDescription = "一个专注于分享与交流的论坛社区，汇集版块讨论、主题发帖、经验分享与问答互动，欢迎浏览热门内容并参与交流，一起发现有价值的信息与观点，共建活跃友好的讨论氛围。"
	DefaultSiteLogo        = ""
	DefaultSiteFooter      = ""

	DefaultSiteLanguage      = "zh-CN"
	DefaultTitleSeparator    = "-"
	DefaultDescSupplement    = "搜同-亚洲大型同志论坛（www.stboy.net）原版内容镜像归档，按原站版块与主题结构保存公开帖子，供不便访问原站的用户浏览查阅；本站仅作镜像备份，不发布原创内容、不提供注册与发帖服务。"
	DefaultSpiderForumTopics = 100
	DefaultSpiderThreadPosts = 2000

	SpiderForumTopicsMin = 10
	SpiderForumTopicsMax = 100
	SpiderThreadPostsMin = 10
	SpiderThreadPostsMax = 2000

	ThemeDefault = "default"
	ThemeClassic = "classic"
)

var (
	seoLanguageRe = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)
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

// SiteSettings 读取站点名称、SEO 描述、Logo 与页脚；Logo 存 AOSS hash 时按 hash 现签临时地址。
func SiteSettings() map[string]string {
	kv := Api_KV()
	name := kv[SiteKeyName]
	if name == "" {
		name = DefaultSiteName
	}
	description := kv[SiteKeyDescription]
	if description == "" {
		description = DefaultSiteDescription
	}
	logo := kv[SiteKeyLogo]
	logoHash := strings.ToLower(strings.TrimSpace(kv[SiteKeyLogoHash]))
	if logoHash != "" {
		if signed := AossTempUrl.Get(logoHash); signed != "" {
			logo = signed
		}
	}
	language, _ := NormalizeSiteLanguage(kv[SeoKeyLanguage])
	keywords, _ := NormalizeSiteKeywords(kv[SeoKeyKeywords])
	icp, _ := NormalizeSiteICP(kv[SeoKeyICP])
	siteURL, _ := NormalizeSiteURL(kv[SeoKeySiteURL])
	separator, _ := NormalizeTitleSeparator(kv[SeoKeyTitleSeparator])
	return map[string]string{
		"site_name":            name,
		"site_description":     description,
		"site_language":        language,
		"site_keywords":        keywords,
		"site_icp":             icp,
		"site_url":             siteURL,
		"seo_title_separator":  separator,
		"site_logo":            logo,
		"site_logo_hash":       logoHash,
		"site_footer":          kv[SiteKeyFooter],
		"site_theme":           NormalizeSiteTheme(kv[SiteKeyTheme]),
		"site_verify_meta":     kv[SiteKeyVerifyMeta],
		"registration_enabled": EnabledValue(EnabledFlag(kv[RegistrationKeyEnabled])),
		"login_enabled":        EnabledValue(EnabledFlag(kv[LoginKeyEnabled])),
	}
}

// NormalizeSiteDescription 校验并归一站点 SEO 描述：最多 300 字符，空白与换行折叠为空格。
// 空值返回默认描述，保证 Spider/SPA 的 meta description 始终非空（Bing 诊断要求）。
func NormalizeSiteDescription(raw string) (string, bool) {
	raw = strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if raw == "" {
		return DefaultSiteDescription, true
	}
	if len([]rune(raw)) > 300 {
		return "", false
	}
	return raw, true
}

// SEOSettings 读取全部 SEO 专项配置，空值或非法值自动回退默认值。
// 返回 map 供后台回显与 Spider/SPA/Sitemap 渲染共用，保证前后端口径一致。
// seoKV 安全读取参数快照：DB 未初始化或临时不可用时返回 nil，让 SEO 配置回退默认值，
// 避免 Spider 页与 robots.txt 因参数读取失败整体崩溃。
func seoKV() (kv map[string]string) {
	defer func() {
		if recover() != nil {
			kv = nil
		}
	}()
	return Api_KV()
}

func SEOSettings() map[string]string {
	kv := seoKV()
	siteURL, _ := NormalizeSiteURL(kv[SeoKeySiteURL])
	language, _ := NormalizeSiteLanguage(kv[SeoKeyLanguage])
	keywords, _ := NormalizeSiteKeywords(kv[SeoKeyKeywords])
	separator, _ := NormalizeTitleSeparator(kv[SeoKeyTitleSeparator])
	supplement, _ := NormalizeDescSupplement(kv[SeoKeyDescSupplement])
	icp, _ := NormalizeSiteICP(kv[SeoKeyICP])
	robotsExtra, _ := NormalizeRobotsExtra(kv[SeoKeyRobotsExtra])
	forumLimit, _ := NormalizeSpiderLimit(kv[SeoKeyForumTopicsLimit], SpiderForumTopicsMin, SpiderForumTopicsMax, DefaultSpiderForumTopics)
	threadLimit, _ := NormalizeSpiderLimit(kv[SeoKeyThreadPostsLimit], SpiderThreadPostsMin, SpiderThreadPostsMax, DefaultSpiderThreadPosts)
	return map[string]string{
		SeoKeySiteURL:          siteURL,
		SeoKeyLanguage:         language,
		SeoKeyKeywords:         keywords,
		SeoKeyTitleSeparator:   separator,
		SeoKeyDescSupplement:   supplement,
		SeoKeyICP:              icp,
		SeoKeyRobotsExtra:      robotsExtra,
		SeoKeyForumTopicsLimit: strconv.Itoa(forumLimit),
		SeoKeyThreadPostsLimit: strconv.Itoa(threadLimit),
	}
}

// NormalizeSiteURL 校验 canonical 站点地址：只允许 http/https scheme + host（可带端口），
// 不允许路径、查询、片段与用户信息，避免把 Spider 站内链接拼出错误地址。
func NormalizeSiteURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	if len(raw) > 200 {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), true
}

// NormalizeSiteLanguage 校验语言标签（如 zh-CN / en-US），空值回退 zh-CN。
func NormalizeSiteLanguage(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultSiteLanguage, true
	}
	if len(raw) > 20 || !seoLanguageRe.MatchString(raw) {
		return "", false
	}
	return raw, true
}

func NormalizeSiteKeywords(raw string) (string, bool) {
	raw = strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if len([]rune(raw)) > 300 {
		return "", false
	}
	return raw, true
}

// NormalizeTitleSeparator 白名单校验标题分隔符，避免拼接出非法 title。
func NormalizeTitleSeparator(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultTitleSeparator, true
	}
	switch raw {
	case "-", "|", "·", "_", "—":
		return raw, true
	default:
		return "", false
	}
}

func NormalizeDescSupplement(raw string) (string, bool) {
	raw = strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if raw == "" {
		return DefaultDescSupplement, true
	}
	if len([]rune(raw)) > 300 {
		return "", false
	}
	return raw, true
}

// NormalizeSiteICP 校验 ICP 备案号：只做纯文本长度与字符过滤，不允 HTML 标签。
func NormalizeSiteICP(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if len([]rune(raw)) > 100 || strings.ContainsAny(raw, "<>&\"'") {
		return "", false
	}
	for _, r := range raw {
		if r < 32 && r != '\t' {
			return "", false
		}
	}
	return raw, true
}

// NormalizeRobotsExtra 校验 robots.txt 附加规则：按行去空白、拒绝控制字符与 HTML 符号，
// 最多 50 行、2000 字符；只追加在内置规则之后，不允许覆盖 Sitemap 声明。
func NormalizeRobotsExtra(raw string) (string, bool) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len([]rune(line)) > 500 || strings.ContainsAny(line, "<>&\"'") || strings.HasPrefix(strings.ToLower(line), "sitemap:") {
			return "", false
		}
		for _, r := range line {
			if r < 32 || r == 127 {
				return "", false
			}
		}
		out = append(out, line)
	}
	joined := strings.Join(out, "\n")
	if len(out) > 50 || len([]rune(joined)) > 2000 {
		return "", false
	}
	return joined, true
}

// NormalizeSpiderLimit 校验 Spider 页面输出条数上限，空值回退默认值。
func NormalizeSpiderLimit(raw string, min, max, def int) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min || n > max {
		return 0, false
	}
	return n, true
}

var (
	verifyMetaTagRe  = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	verifyMetaAttrRe = regexp.MustCompile(`(?is)([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
	verifyMetaNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$`)
)

const (
	verifyMetaMaxTags    = 20
	verifyMetaMaxContent = 500
)

// NormalizeVerifyMeta 从后台输入中提取搜索引擎验证 meta 标签，统一归一为
// <meta name="..." content="..." /> 每行一个；空输入表示清空。
// 只保留 name/content 属性，避免后台写入脚本、刷新跳转等危险标签。
func NormalizeVerifyMeta(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	tags := verifyMetaTagRe.FindAllString(raw, -1)
	if len(tags) == 0 || len(tags) > verifyMetaMaxTags {
		return "", false
	}
	type verifyMeta struct {
		name    string
		content string
	}
	seen := map[string]int{}
	list := make([]verifyMeta, 0, len(tags))
	for _, tag := range tags {
		name, content := "", ""
		for _, m := range verifyMetaAttrRe.FindAllStringSubmatch(tag, -1) {
			key := strings.ToLower(strings.TrimSpace(m[1]))
			val := m[2]
			if val == "" {
				val = m[3]
			}
			if val == "" {
				val = m[4]
			}
			switch key {
			case "name":
				name = strings.TrimSpace(html.UnescapeString(val))
			case "content":
				content = strings.TrimSpace(html.UnescapeString(val))
			}
		}
		if !verifyMetaNameRe.MatchString(name) || content == "" || len([]rune(content)) > verifyMetaMaxContent {
			return "", false
		}
		for _, ch := range content {
			if ch < 0x20 && ch != '\t' {
				return "", false
			}
		}
		if idx, ok := seen[name]; ok {
			list[idx].content = content
			continue
		}
		seen[name] = len(list)
		list = append(list, verifyMeta{name: name, content: content})
	}
	lines := make([]string, 0, len(list))
	for _, item := range list {
		lines = append(lines, fmt.Sprintf(`<meta name="%s" content="%s" />`, escapeMetaAttr(item.name), escapeMetaAttr(item.content)))
	}
	return strings.Join(lines, "\n"), true
}

func escapeMetaAttr(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

// Api_set_val 按主键 key 写入/更新 KV 参数（upsert），成功后失效参数快照缓存。
func Api_set_val(key string, val string) error {
	_, err := CommonModel.RawExec(
		"INSERT INTO "+Table+" (`key`, `val`, `updated_at`) VALUES (?, ?, NOW()) ON DUPLICATE KEY UPDATE `val` = VALUES(`val`), `updated_at` = NOW()",
		key, val,
	)
	if err != nil {
		return err
	}
	Cache.Del(cacheKeyKV)
	return nil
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

// RateLimitEnabled 全局限流总开关，缺省开启。
func RateLimitEnabled() bool {
	v := stringValue(Api_find_val(RateLimitKeyEnabled))
	if v == "" {
		return true
	}
	return v != "0" && !strings.EqualFold(v, "false")
}

// RateLimitIPPerMinute 单 IP 每分钟请求上限；缺省取部署级 SECURE_RATE_LIMIT_PER_MINUTE。
func RateLimitIPPerMinute() int {
	v := stringValue(Api_find_val(RateLimitKeyIPPerMin))
	if v == "" {
		return app_conf.RateLimitPerMinute
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > RateLimitMaxPerMinute {
		return app_conf.RateLimitPerMinute
	}
	return n
}

// RateLimitUIDPerMinute 单账号每分钟请求上限；0 表示不限制，缺省关闭。
func RateLimitUIDPerMinute() int {
	v := stringValue(Api_find_val(RateLimitKeyUIDPerMin))
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > RateLimitMaxPerMinute {
		return 0
	}
	return n
}

// RateLimitSettings 后台限流配置视图。
func RateLimitSettings() map[string]interface{} {
	return map[string]interface{}{
		"enabled":        RateLimitEnabled(),
		"ip_per_minute":  RateLimitIPPerMinute(),
		"uid_per_minute": RateLimitUIDPerMinute(),
		"whitelist_ips":  app_conf.WhitelistIPs,
		"max_body_bytes": app_conf.MaxRequestBodySize,
		"max_per_minute": RateLimitMaxPerMinute,
	}
}

// UpdateRateLimitSettings 写入后台限流配置。
func UpdateRateLimitSettings(enabled bool, ipPerMin, uidPerMin int) bool {
	if ipPerMin < 0 || ipPerMin > RateLimitMaxPerMinute ||
		uidPerMin < 0 || uidPerMin > RateLimitMaxPerMinute {
		return false
	}
	on := "0"
	if enabled {
		on = "1"
	}
	if err := Api_set_val(RateLimitKeyEnabled, on); err != nil {
		return false
	}
	if err := Api_set_val(RateLimitKeyIPPerMin, strconv.Itoa(ipPerMin)); err != nil {
		return false
	}
	if err := Api_set_val(RateLimitKeyUIDPerMin, strconv.Itoa(uidPerMin)); err != nil {
		return false
	}
	return true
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
