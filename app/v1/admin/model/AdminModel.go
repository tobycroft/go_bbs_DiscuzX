package model

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	forummodel "main.go/app/v1/forum/model"
	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/ForumStatus"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/config/app_conf"
	"main.go/extend/AossTempUrl"
	"main.go/extend/Cache"
)

const roleTable = "bbs_user_role"

const (
	adminMemberTotalCacheKey = "bbs_admin:member_total"
	adminMemberTotalCacheTTL = 60 * time.Second
)

// InvalidateMemberTotalCache 在成员总数需要立即刷新时调用；平时由 TTL 自动过期。
func InvalidateMemberTotalCache() {
	Cache.Del(adminMemberTotalCacheKey)
}

func EnsureTables() {
	_, _ = CommonModel.RawExec("CREATE TABLE IF NOT EXISTS bbs_user_level (uid BIGINT UNSIGNED NOT NULL PRIMARY KEY, level INT NOT NULL DEFAULT 1, updated_by BIGINT UNSIGNED NOT NULL DEFAULT 0, updated_at DATETIME NOT NULL, KEY idx_level (level)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4")
	_, _ = CommonModel.RawExec("CREATE TABLE IF NOT EXISTS bbs_login_log (id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY, uid BIGINT UNSIGNED NOT NULL, username VARCHAR(100) NOT NULL DEFAULT '', ip VARCHAR(64) NOT NULL DEFAULT '', user_agent VARCHAR(500) NOT NULL DEFAULT '', dateline DATETIME NOT NULL, KEY idx_uid_time (uid, dateline), KEY idx_time (dateline)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4")
	_, _ = CommonModel.RawExec(`CREATE TABLE IF NOT EXISTS bbs_user_role (
		uid BIGINT UNSIGNED NOT NULL,
		role VARCHAR(32) NOT NULL,
		fid BIGINT UNSIGNED NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL,
		PRIMARY KEY (uid, role, fid),
		KEY idx_role_fid (role, fid)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
}

// IsSuperAdmin 超级管理员：部署级 ADMIN_UIDS 或角色表 super_admin。
// 超级管理员可设定普通管理员，并且是唯一能操作论坛开关的角色。
// 复用论坛权限快照缓存（角色变更时主动失效）。
func IsSuperAdmin(uid int64) bool {
	if uid <= 0 {
		return false
	}
	return forummodel.RoleSnapshotOf(uid).IsSuperAdmin
}

// IsAdmin 管理员权限：超级管理员或角色表 admin，均可进入管理后台。
func IsAdmin(uid int64) bool {
	if uid <= 0 {
		return false
	}
	return forummodel.RoleSnapshotOf(uid).IsAdmin
}

// ValidRole 后台可分配的角色。
func ValidRole(role string) bool {
	switch role {
	case "moderator", "super_moderator", "admin":
		return true
	}
	return false
}

// ListUsers 用户列表：按注册时间倒序分页，返回当前页与总数。
func ListUsers(keyword string, page, limit int64) ([]map[string]interface{}, int64, int64) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if page < 1 {
		page = 1
	}
	where := "1 = 1"
	args := []interface{}{}
	if keyword != "" {
		where += " AND (m.username LIKE ? OR m.email LIKE ?)"
		kw := "%" + keyword + "%"
		args = append(args, kw, kw)
	}
	// 无搜索条件的总数走 60 秒短缓存，避免每次翻页都扫 53 万行索引做精确 COUNT；
	// 带关键词的搜索仍实时统计，保证结果准确。
	cacheable := keyword == ""
	var total int64
	totalCached := false
	if cacheable {
		if raw, ok := Cache.GetString(adminMemberTotalCacheKey); ok {
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n >= 0 {
				total = n
				totalCached = true
			}
		}
	}
	if !totalCached {
		if raw, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_member m WHERE "+where, args...); err == nil {
			total, _ = strconv.ParseInt(strings.TrimSpace(fmt.Sprint(raw)), 10, 64)
		}
		if cacheable {
			Cache.SetString(adminMemberTotalCacheKey, strconv.FormatInt(total, 10), adminMemberTotalCacheTTL)
		}
	}
	pageCount := (total + limit - 1) / limit
	queryArgs := append([]interface{}{}, args...)
	queryArgs = append(queryArgs, (page-1)*limit, limit)
	rows, err := CommonModel.RawQuery("SELECT m.uid, m.username, m.email, m.group_name, m.credits, m.status, m.regdate, m.lastvisit, COALESCE(ul.level, LEAST(m.credits DIV 100 + 1, 6)) AS level FROM bbs_member m LEFT JOIN bbs_user_level ul ON ul.uid = m.uid WHERE "+where+" ORDER BY m.regdate DESC, m.uid DESC LIMIT ?, ?", queryArgs...)
	if err != nil {
		return []map[string]interface{}{}, total, pageCount
	}
	return rows, total, pageCount
}

// ListRoles 查看某用户角色。
func ListRoles(uid int64) []map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT uid, role, fid, created_at FROM "+roleTable+" WHERE uid = ? ORDER BY role, fid", uid)
	if err != nil {
		return []map[string]interface{}{}
	}
	return rows
}

// AssignRole 分配角色；版主必须指定 fid，全局角色 fid 固定为 0。
func AssignRole(uid int64, role string, fid int64) bool {
	if uid <= 0 || !ValidRole(role) {
		return false
	}
	if role == "moderator" && fid <= 0 {
		return false
	}
	if role != "moderator" {
		fid = 0
	}
	_, err := CommonModel.RawExec("INSERT IGNORE INTO "+roleTable+" (uid, role, fid, created_at) VALUES (?,?,?,NOW())", uid, role, fid)
	if err == nil {
		forummodel.InvalidateRoleCache(uid)
	}
	return err == nil
}

// RevokeRole 撤销角色。
func RevokeRole(uid int64, role string, fid int64) bool {
	if uid <= 0 || !ValidRole(role) {
		return false
	}
	if role != "moderator" {
		fid = 0
	}
	_, err := CommonModel.RawExec("DELETE FROM "+roleTable+" WHERE uid = ? AND role = ? AND fid = ?", uid, role, fid)
	if err == nil {
		forummodel.InvalidateRoleCache(uid)
	}
	return err == nil
}

// AdjustCredits 调整积分并写流水。
func AdjustCredits(uid, delta int64, remark string) (int64, bool) {
	if uid <= 0 || delta == 0 {
		return 0, false
	}
	if _, err := CommonModel.RawExec("UPDATE bbs_member SET credits = GREATEST(credits + ?, 0), updated_at = NOW() WHERE uid = ?", delta, uid); err != nil {
		return 0, false
	}
	v, err := CommonModel.RawQueryValue("SELECT credits FROM bbs_member WHERE uid = ?", uid)
	if err != nil {
		return 0, false
	}
	credits := toInt64(v)
	_, _ = CommonModel.RawExec(`INSERT INTO bbs_credit_log (uid, action, delta, credits_after, remark, dateline)
		VALUES (?, 'admin_adjust', ?, ?, ?, NOW())`, uid, delta, credits, remark)
	forummodel.InvalidateUserLevelCache(uid)
	return credits, true
}

// LevelInfo 按积分自动计算等级：每 100 积分升一级，1 级起步。
func LevelInfo(credits int64) map[string]interface{} {
	if credits < 0 {
		credits = 0
	}
	level := credits/100 + 1
	current := (level - 1) * 100
	next := level * 100
	return map[string]interface{}{
		"level":         level,
		"credits":       credits,
		"current_level": current,
		"next_level":    next,
		"progress":      credits - current,
		"need":          next - credits,
	}
}

func toInt64(v interface{}) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case uint64:
		return int64(n)
	case []byte:
		result := int64(0)
		for _, c := range string(n) {
			if c < '0' || c > '9' {
				return 0
			}
			result = result*10 + int64(c-'0')
		}
		return result
	case string:
		result := int64(0)
		for _, c := range n {
			if c < '0' || c > '9' {
				return 0
			}
			result = result*10 + int64(c-'0')
		}
		return result
	}
	return 0
}

func trim(v string) string {
	return strings.TrimSpace(v)
}

const (
	dashboardDefaultCount = 12
	dashboardMinCount     = 1
	dashboardMaxCount     = 50
)

var dashboardKeys = []string{
	SystemParamModel.DashboardKeyImage,
	SystemParamModel.DashboardKeyThreads,
	SystemParamModel.DashboardKeyReplies,
	SystemParamModel.DashboardKeyHot,
}

// DashboardKeys 后台接口据此遍历/校验四项配置。
func DashboardKeys() []string {
	return append([]string(nil), dashboardKeys...)
}

func normalizeDashboardCount(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < dashboardMinCount || n > dashboardMaxCount {
		return dashboardDefaultCount
	}
	return n
}

// DashboardSettings 读取四项数量配置（缺失或非法时回退默认值 12）、来源板块与刷新间隔。
func DashboardSettings() map[string]interface{} {
	kv := SystemParamModel.Api_KV()
	out := make(map[string]interface{}, len(dashboardKeys)+2)
	for _, key := range dashboardKeys {
		out[key] = normalizeDashboardCount(kv[key])
	}
	out[SystemParamModel.DashboardKeySourceFids] = SystemParamModel.DashboardSourceFids()
	out[SystemParamModel.DashboardKeyRefreshInterval] = SystemParamModel.DashboardRefreshInterval()
	return out
}

// UserCacheSettings 读取用户信息缓存配置（秒）。
func UserCacheSettings() map[string]interface{} {
	return map[string]interface{}{
		SystemParamModel.UserCacheKeyTTL: SystemParamModel.UserCacheTTL(),
	}
}

// UpdateUserCacheSettings 校验并写入用户信息缓存时长（0~604800 秒，0=关闭缓存）。
func UpdateUserCacheSettings(ttl int) bool {
	if ttl < SystemParamModel.UserCacheTTLMin || ttl > SystemParamModel.UserCacheTTLMax {
		return false
	}
	return SystemParamModel.Api_set_val(SystemParamModel.UserCacheKeyTTL, strconv.Itoa(ttl)) == nil
}

// AttachDomainSettings 附件输出域名覆盖配置：开关与生效域名（未配置时为默认 CDN 域名）。
func AttachDomainSettings() map[string]interface{} {
	enabled, domain := AossTempUrl.AttachDomainSettings()
	return map[string]interface{}{
		"enabled":        enabled,
		"domain":         domain,
		"default_domain": AossTempUrl.DefaultAttachDomain,
	}
}

// UpdateAttachDomainSettings 保存附件输出域名覆盖开关与域名。
// 仅接受 scheme://host（无协议默认补 https://）；关闭时也保留域名，方便下次直接开启。
func UpdateAttachDomainSettings(enabled bool, domain string) bool {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		domain = AossTempUrl.DefaultAttachDomain
	}
	origin, ok := AossTempUrl.NormalizeAttachDomain(domain)
	if !ok {
		return false
	}
	if err := SystemParamModel.Api_set_val(AossTempUrl.KeyAttachDomainEnabled, SystemParamModel.EnabledValue(enabled)); err != nil {
		return false
	}
	return SystemParamModel.Api_set_val(AossTempUrl.KeyAttachDomain, origin) == nil
}

// AttachLinkSettings 正文/附件图片临时地址有效期配置（秒）。
func AttachLinkSettings() map[string]interface{} {
	return map[string]interface{}{
		"temp_url_ttl": AossTempUrl.TempURLTTL(),
		"min_ttl":      AossTempUrl.TempURLTTLMin,
		"max_ttl":      AossTempUrl.TempURLTTLMax,
	}
}

// UpdateAttachLinkSettings 校验并写入附件临时地址有效期（900~604800 秒）。
// 已生成的链接按各自到期时间失效，到期后按新配置重新签发。
func UpdateAttachLinkSettings(ttl int) bool {
	if ttl < AossTempUrl.TempURLTTLMin || ttl > AossTempUrl.TempURLTTLMax {
		return false
	}
	return SystemParamModel.Api_set_val(AossTempUrl.KeyTempURLTTL, strconv.Itoa(ttl)) == nil
}

// UpdateDashboardSettings 校验并写入四项数量配置（1~50）、来源板块与刷新间隔（5~86400 秒）。
func UpdateDashboardSettings(values map[string]int, sourceFids []int64, refreshInterval int) bool {
	for _, key := range dashboardKeys {
		n, ok := values[key]
		if !ok || n < dashboardMinCount || n > dashboardMaxCount {
			return false
		}
	}
	if refreshInterval < SystemParamModel.DashboardRefreshMin || refreshInterval > SystemParamModel.DashboardRefreshMax {
		return false
	}
	for _, key := range dashboardKeys {
		if err := SystemParamModel.Api_set_val(key, strconv.Itoa(values[key])); err != nil {
			return false
		}
	}
	if err := SystemParamModel.Api_set_val(SystemParamModel.DashboardKeySourceFids, joinSourceFids(sourceFids)); err != nil {
		return false
	}
	return SystemParamModel.Api_set_val(SystemParamModel.DashboardKeyRefreshInterval, strconv.Itoa(refreshInterval)) == nil
}

// joinSourceFids 只保留真实存在的板块，避免后台存进脏 fid 让看板整个空掉。
func joinSourceFids(fids []int64) string {
	if len(fids) == 0 {
		return ""
	}
	rows, err := CommonModel.RawQuery("SELECT fid FROM bbs_forum")
	if err != nil {
		return ""
	}
	exists := make(map[int64]bool, len(rows))
	for _, row := range rows {
		if fid, ok := commonToInt64(row["fid"]); ok {
			exists[fid] = true
		}
	}
	parts := make([]string, 0, len(fids))
	seen := map[int64]bool{}
	for _, fid := range fids {
		if fid <= 0 || seen[fid] || !exists[fid] {
			continue
		}
		seen[fid] = true
		parts = append(parts, strconv.FormatInt(fid, 10))
	}
	return strings.Join(parts, ",")
}

func commonToInt64(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case []byte:
		parsed, err := strconv.ParseInt(string(n), 10, 64)
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseInt(n, 10, 64)
		return parsed, err == nil
	case float64:
		return int64(n), true
	}
	return 0, false
}

// SetUserLevel 管理员设定用户等级，范围 1~6。
func SetUserLevel(uid, level, actor int64) bool {
	if uid <= 0 || level < 1 || level > 6 {
		return false
	}
	_, err := CommonModel.RawExec("INSERT INTO bbs_user_level (uid, level, updated_by, updated_at) VALUES (?,?,?,NOW()) ON DUPLICATE KEY UPDATE level = VALUES(level), updated_by = VALUES(updated_by), updated_at = NOW()", uid, level, actor)
	if err == nil {
		forummodel.InvalidateUserLevelCache(uid)
	}
	return err == nil
}

// LoginRecords 用户登录记录，uid=0 表示全部用户。
func LoginRecords(uid, beforeID, limit int64) []map[string]interface{} {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	sql := "SELECT l.id, l.uid, COALESCE(NULLIF(l.username,''), m.username) AS username, l.ip, l.user_agent, l.dateline FROM bbs_login_log l LEFT JOIN bbs_member m ON m.uid = l.uid WHERE 1=1"
	args := []interface{}{}
	if uid > 0 {
		sql += " AND l.uid = ?"
		args = append(args, uid)
	}
	if beforeID > 0 {
		sql += " AND l.id < ?"
		args = append(args, beforeID)
	}
	sql += " ORDER BY l.id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := CommonModel.RawQuery(sql, args...)
	if err != nil {
		return []map[string]interface{}{}
	}
	return rows
}

// RecordLogin 记录一次成功登录。
func RecordLogin(uid int64, username, ip, userAgent string) {
	if uid <= 0 {
		return
	}
	_, _ = CommonModel.RawExec("INSERT INTO bbs_login_log (uid, username, ip, user_agent, dateline) VALUES (?,?,?,?,NOW())", uid, username, ip, userAgent)
}

// ForumClosed 论坛是否处于关闭维护状态。
func ForumClosed() bool {
	return ForumStatus.Closed()
}

// SetForumClosed 开启或关闭论坛。
func SetForumClosed(closed bool) bool {
	return ForumStatus.Set(closed) == nil
}

// AuthSettings 注册与登录开关状态，供后台面板回显。
func AuthSettings() map[string]interface{} {
	kv := SystemParamModel.Api_KV()
	return map[string]interface{}{
		"registration_enabled": SystemParamModel.EnabledFlag(kv[SystemParamModel.RegistrationKeyEnabled]),
		"login_enabled":        SystemParamModel.EnabledFlag(kv[SystemParamModel.LoginKeyEnabled]),
	}
}

// UpdateAuthSettings 保存注册与登录开关。
func UpdateAuthSettings(registration, login bool) bool {
	if err := SystemParamModel.Api_set_val(SystemParamModel.RegistrationKeyEnabled, SystemParamModel.EnabledValue(registration)); err != nil {
		return false
	}
	return SystemParamModel.Api_set_val(SystemParamModel.LoginKeyEnabled, SystemParamModel.EnabledValue(login)) == nil
}

// SiteSettings 读取站点名称、Logo 与 Footer 配置。
func SiteSettings() map[string]string {
	return SystemParamModel.SiteSettings()
}

// SEOSettings 读取 SEO 专项配置（规范域名、语言、关键词、标题分隔符、描述补充、ICP、robots 与输出上限）。
func SEOSettings() map[string]string {
	return SystemParamModel.SEOSettings()
}

// UpdateSEOSettings 校验并写入全部 SEO 专项配置；任一字段非法则不落库。
// 空字符串表示清空（语言/分隔符/描述补充/输出上限回退默认值）。
func UpdateSEOSettings(siteURL, language, keywords, separator, supplement, icp, robotsExtra, forumLimit, threadLimit string) bool {
	normURL, ok := SystemParamModel.NormalizeSiteURL(siteURL)
	if !ok {
		return false
	}
	normLang, ok := SystemParamModel.NormalizeSiteLanguage(language)
	if !ok {
		return false
	}
	normKeywords, ok := SystemParamModel.NormalizeSiteKeywords(keywords)
	if !ok {
		return false
	}
	normSep, ok := SystemParamModel.NormalizeTitleSeparator(separator)
	if !ok {
		return false
	}
	normSupplement, ok := SystemParamModel.NormalizeDescSupplement(supplement)
	if !ok {
		return false
	}
	normICP, ok := SystemParamModel.NormalizeSiteICP(icp)
	if !ok {
		return false
	}
	normRobots, ok := SystemParamModel.NormalizeRobotsExtra(robotsExtra)
	if !ok {
		return false
	}
	normForum, ok := SystemParamModel.NormalizeSpiderLimit(forumLimit,
		SystemParamModel.SpiderForumTopicsMin, SystemParamModel.SpiderForumTopicsMax, SystemParamModel.DefaultSpiderForumTopics)
	if !ok {
		return false
	}
	normThread, ok := SystemParamModel.NormalizeSpiderLimit(threadLimit,
		SystemParamModel.SpiderThreadPostsMin, SystemParamModel.SpiderThreadPostsMax, SystemParamModel.DefaultSpiderThreadPosts)
	if !ok {
		return false
	}
	values := map[string]string{
		SystemParamModel.SeoKeySiteURL:          normURL,
		SystemParamModel.SeoKeyLanguage:         normLang,
		SystemParamModel.SeoKeyKeywords:         normKeywords,
		SystemParamModel.SeoKeyTitleSeparator:   normSep,
		SystemParamModel.SeoKeyDescSupplement:   normSupplement,
		SystemParamModel.SeoKeyICP:              normICP,
		SystemParamModel.SeoKeyRobotsExtra:      normRobots,
		SystemParamModel.SeoKeyForumTopicsLimit: strconv.Itoa(normForum),
		SystemParamModel.SeoKeyThreadPostsLimit: strconv.Itoa(normThread),
	}
	for key, val := range values {
		if err := SystemParamModel.Api_set_val(key, val); err != nil {
			return false
		}
	}
	return true
}

// UpdateSiteSettings 校验并写入站点名称、SEO 描述、Logo、Footer、界面风格与搜索引擎验证 meta 标签。
// Logo 走 AOSS 上传时只存 hash，展示时由前端按 hash 现签临时地址，避免临时 URL 过期。
func UpdateSiteSettings(name, logo, logoHash, footer, theme, verifyMeta, description string) bool {
	name = strings.TrimSpace(name)
	logo = strings.TrimSpace(logo)
	logoHash = strings.ToLower(strings.TrimSpace(logoHash))
	footer = strings.TrimSpace(footer)
	theme = strings.ToLower(strings.TrimSpace(theme))
	if theme != "" && theme != SystemParamModel.ThemeDefault && theme != SystemParamModel.ThemeClassic {
		return false
	}
	if name == "" || len([]rune(name)) > 60 || len([]rune(logo)) > 500 || len([]rune(footer)) > 2000 {
		return false
	}
	normalizedDesc, ok := SystemParamModel.NormalizeSiteDescription(description)
	if !ok {
		return false
	}
	normalizedVerifyMeta, ok := SystemParamModel.NormalizeVerifyMeta(verifyMeta)
	if !ok {
		return false
	}
	if logoHash != "" {
		if len(logoHash) != 32 {
			return false
		}
		for _, ch := range logoHash {
			if !strings.ContainsRune("0123456789abcdef", ch) {
				return false
			}
		}
		logo = ""
	}
	if err := SystemParamModel.Api_set_val(SystemParamModel.SiteKeyName, name); err != nil {
		return false
	}
	if err := SystemParamModel.Api_set_val(SystemParamModel.SiteKeyLogo, logo); err != nil {
		return false
	}
	if err := SystemParamModel.Api_set_val(SystemParamModel.SiteKeyLogoHash, logoHash); err != nil {
		return false
	}
	if err := SystemParamModel.Api_set_val(SystemParamModel.SiteKeyFooter, footer); err != nil {
		return false
	}
	if err := SystemParamModel.Api_set_val(SystemParamModel.SiteKeyDescription, normalizedDesc); err != nil {
		return false
	}
	if err := SystemParamModel.Api_set_val(SystemParamModel.SiteKeyVerifyMeta, normalizedVerifyMeta); err != nil {
		return false
	}
	if theme != "" {
		if err := SystemParamModel.Api_set_val(SystemParamModel.SiteKeyTheme, theme); err != nil {
			return false
		}
	}
	return true
}

// CollectorSettings 返回采集器配置，包含当前生效令牌，便于后台查看与复制。
// 生效令牌与 CollectorAuth 一致：后台配置优先，未配置时回退部署级环境变量。
func CollectorSettings() map[string]interface{} {
	kv := SystemParamModel.Api_KV()
	token := strings.TrimSpace(kv[SystemParamModel.CollectorKeyToken])
	if token == "" {
		token = app_conf.CollectorToken
	}
	return map[string]interface{}{
		"token":            token,
		"token_configured": token != "",
		"enabled":          SystemParamModel.CollectorEnabled(),
	}
}

// UpdateCollectorSettings 更新采集器开关与令牌。token 留空表示保持原令牌，
// clearToken=true 时清空后台令牌（随后回退到部署级配置，若也没有则拒绝写入）。
func UpdateCollectorSettings(token string, clearToken, enabled bool) bool {
	if clearToken {
		if err := SystemParamModel.Api_set_val(SystemParamModel.CollectorKeyToken, ""); err != nil {
			return false
		}
	} else if token = strings.TrimSpace(token); token != "" {
		if len(token) < 8 || len(token) > 128 {
			return false
		}
		if err := SystemParamModel.Api_set_val(SystemParamModel.CollectorKeyToken, token); err != nil {
			return false
		}
	}
	value := "0"
	if enabled {
		value = "1"
	}
	return SystemParamModel.Api_set_val(SystemParamModel.CollectorKeyEnabled, value) == nil
}
