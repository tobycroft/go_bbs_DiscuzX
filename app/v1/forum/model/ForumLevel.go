package model

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/extend/Cache"
)

// 版块看帖/发帖/回帖等级门槛存在 system_param，避免改动历史 bbs_forum 表结构。
const (
	viewLevelKey  = "forum_view_level_%d"
	viewScopeKey  = "forum_view_scope_%d"
	postLevelKey  = "forum_post_level_%d"
	replyLevelKey = "forum_reply_level_%d"
	auditLevelKey = "forum_audit_new_threads_%d"
	MaxForumLevel = 100
	MaxUserLevel  = 6
)

// 用户等级缓存：后台调整等级/积分时主动失效，普通等级变化最多延迟 TTL 生效。
const (
	userLevelCachePrefix = "forum:ulevel:"
	userLevelCacheTTL    = 60 * time.Second
)

func userLevelCacheKey(uid int64) string {
	return userLevelCachePrefix + strconv.FormatInt(uid, 10)
}

// InvalidateUserLevelCache 失效指定用户的等级缓存（后台改等级/积分时调用）。
func InvalidateUserLevelCache(uid int64) {
	if uid > 0 {
		Cache.Del(userLevelCacheKey(uid))
	}
}

// levelKV 读取参数快照（SystemParamModel 已做 Redis 缓存，写入会主动失效）。
func levelKV() map[string]string {
	kv := SystemParamModel.Api_KV()
	if kv == nil {
		kv = map[string]string{}
	}
	return kv
}

func levelOf(kv map[string]string, key string) int {
	n, err := strconv.Atoi(strings.TrimSpace(kv[key]))
	if err != nil || n < 1 {
		return 1
	}
	if n > MaxForumLevel {
		return MaxForumLevel
	}
	return n
}

// ForumViewScopeFromKV 在已持有系统参数快照时读取版块可见范围，避免循环内重复读缓存。
func ForumViewScopeFromKV(kv map[string]string, fid int64) int {
	n, err := strconv.Atoi(strings.TrimSpace(kv[fmt.Sprintf(viewScopeKey, fid)]))
	if err != nil || n < 0 || n > 2 {
		return 0
	}
	return n
}

// ForumViewScope 返回版块可见范围：0 游客可见，1 登录用户可见，2 LV1+ 可见（默认 0）。
func ForumViewScope(fid int64) int {
	return ForumViewScopeFromKV(levelKV(), fid)
}

// SetForumViewScope 写入版块可见范围。
func SetForumViewScope(fid int64, scope int64) error {
	if scope < 0 || scope > 2 {
		scope = 0
	}
	if err := SystemParamModel.Api_set_val(fmt.Sprintf(viewScopeKey, fid), strconv.FormatInt(scope, 10)); err != nil {
		return err
	}
	invalidateForumPermissionCaches(fid)
	return nil
}

// invalidateForumPermissionCaches 权限门槛变更后失效 Spider/看板缓存，
// 避免旧缓存继续对外暴露已收紧版块的标题、正文与图片。
func invalidateForumPermissionCaches(fid int64) {
	InvalidateSpiderForum(fid)
	ScheduleDashboardRefresh()
}

// ForumLevelsFromKV 在已持有系统参数快照时读取版块等级门槛。
func ForumLevelsFromKV(kv map[string]string, fid int64) (view, post, reply int) {
	return levelOf(kv, fmt.Sprintf(viewLevelKey, fid)), levelOf(kv, fmt.Sprintf(postLevelKey, fid)), levelOf(kv, fmt.Sprintf(replyLevelKey, fid))
}

// ForumLevels 返回版块所需的看帖、发帖与回帖等级（默认 1 级）。
func ForumLevels(fid int64) (view, post, reply int) {
	return ForumLevelsFromKV(levelKV(), fid)
}

// SetForumLevels 写入版块等级门槛。
func SetForumLevels(fid int64, view, post, reply int64) error {
	normalize := func(v int64) int64 {
		if v < 1 {
			return 1
		}
		if v > MaxForumLevel {
			return MaxForumLevel
		}
		return v
	}
	if err := SystemParamModel.Api_set_val(fmt.Sprintf(viewLevelKey, fid), strconv.FormatInt(normalize(view), 10)); err != nil {
		return err
	}
	if err := SystemParamModel.Api_set_val(fmt.Sprintf(postLevelKey, fid), strconv.FormatInt(normalize(post), 10)); err != nil {
		return err
	}
	if err := SystemParamModel.Api_set_val(fmt.Sprintf(replyLevelKey, fid), strconv.FormatInt(normalize(reply), 10)); err != nil {
		return err
	}
	invalidateForumPermissionCaches(fid)
	return nil
}

// ForumLevelList 后台配置用：全部版块及当前等级门槛。
func ForumLevelList() []map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT fid, name FROM bbs_forum ORDER BY fid ASC")
	if err != nil {
		return []map[string]interface{}{}
	}
	kv := levelKV()
	out := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, _ := ToInt64Export(row["fid"])
		view, post, reply := ForumLevelsFromKV(kv, fid)
		out = append(out, map[string]interface{}{
			"fid": fid, "name": row["name"],
			"view_scope": ForumViewScopeFromKV(kv, fid),
			"view_level": view, "post_level": post, "reply_level": reply,
		})
	}
	return out
}

// UserLevel 用户等级：优先读取管理员设定，否则每 100 积分 1 级；未登录返回 0。
func UserLevel(uid int64) int64 {
	if uid <= 0 {
		return 0
	}
	key := userLevelCacheKey(uid)
	if raw, ok := Cache.GetString(key); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && n >= 1 && n <= MaxUserLevel {
			return n
		}
	}
	level := loadUserLevel(uid)
	Cache.SetString(key, strconv.FormatInt(level, 10), userLevelCacheTTL)
	return level
}

func loadUserLevel(uid int64) int64 {
	raw, err := CommonModel.RawQueryValue("SELECT level FROM bbs_user_level WHERE uid = ?", uid)
	if err == nil && raw != nil {
		level, _ := ToInt64Export(raw)
		if level >= 1 && level <= MaxUserLevel {
			return level
		}
	}
	raw, err = CommonModel.RawQueryValue("SELECT credits FROM bbs_member WHERE uid = ?", uid)
	if err != nil {
		return 1
	}
	credits, _ := ToInt64Export(raw)
	level := credits/100 + 1
	if level > MaxUserLevel {
		return MaxUserLevel
	}
	return level
}

// ForumAuditFromKV 在已持有系统参数快照时读取版块新帖审核开关。
func ForumAuditFromKV(kv map[string]string, fid int64) bool {
	return strings.TrimSpace(kv[fmt.Sprintf(auditLevelKey, fid)]) == "1"
}

// ForumAudit 版块新帖是否需要审核。
func ForumAudit(fid int64) bool {
	return ForumAuditFromKV(levelKV(), fid)
}

// ForumAuditEnabledFIDs 返回当前启用了新帖审核的版块。
// 内容管理的待审核/已审核列表只展示这些版块：未开启审核的版块历史帖一律不进入审核列表。
func ForumAuditEnabledFIDs() []int64 {
	kv := levelKV()
	prefix := strings.TrimSuffix(fmt.Sprintf(auditLevelKey, int64(0)), "0")
	out := make([]int64, 0, len(kv))
	for key, value := range kv {
		if !strings.HasPrefix(key, prefix) || strings.TrimSpace(value) != "1" {
			continue
		}
		fid, err := strconv.ParseInt(strings.TrimPrefix(key, prefix), 10, 64)
		if err == nil && fid > 0 {
			out = append(out, fid)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// SetForumAudit 设置版块新帖审核开关。
// 只影响开关变更后新建的帖子，不回填既有主题：之前发布的帖子保持原审核状态。
func SetForumAudit(fid int64, enabled bool) error {
	val := "0"
	if enabled {
		val = "1"
	}
	return SystemParamModel.Api_set_val(fmt.Sprintf(auditLevelKey, fid), val)
}

// ForumAuditList 后台版块审核配置列表。
func ForumAuditList() []map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT fid, name FROM bbs_forum ORDER BY display_order ASC, fid ASC")
	if err != nil {
		return []map[string]interface{}{}
	}
	kv := levelKV()
	out := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, _ := ToInt64Export(row["fid"])
		out = append(out, map[string]interface{}{
			"fid":               fid,
			"name":              row["name"],
			"audit_new_threads": ForumAuditFromKV(kv, fid),
		})
	}
	return out
}

// Viewer 请求级权限视图：参数快照、权限快照与用户等级只加载一次，
// 之后按版块判断全是内存运算，避免树接口按 200+ 版块逐个查库/Redis。
type Viewer struct {
	UID int64

	snap        *RoleSnapshot
	kv          map[string]string
	level       int64
	levelLoaded bool
}

// NewViewer 构造请求级权限视图。
func NewViewer(uid int64) *Viewer {
	v := &Viewer{UID: uid, kv: levelKV()}
	if uid > 0 && !inAdminUIDS(uid) {
		v.snap = RoleSnapshotOf(uid)
	}
	return v
}

// IsAdminOrSuper 是否管理员或超级版主。
func (v *Viewer) IsAdminOrSuper() bool {
	if v.UID <= 0 {
		return false
	}
	if inAdminUIDS(v.UID) {
		return true
	}
	return v.snap != nil && v.snap.IsAdminOrSuper
}

// IsModerator 是否该版块版主。
func (v *Viewer) IsModerator(fid int64) bool {
	if v.UID <= 0 || fid <= 0 || v.snap == nil {
		return false
	}
	return snapshotHasFID(v.snap.ModeratorFIDs, fid)
}

// CanModerate 是否可管理该版块内容。
func (v *Viewer) CanModerate(fid int64) bool {
	return v.IsAdminOrSuper() || v.IsModerator(fid)
}

// UserLevel 当前用户等级（懒加载一次）。
func (v *Viewer) UserLevel() int64 {
	if v.UID <= 0 {
		return 0
	}
	if !v.levelLoaded {
		v.level = UserLevel(v.UID)
		v.levelLoaded = true
	}
	return v.level
}

// ForumLevels 版块看帖/发帖/回帖等级门槛。
func (v *Viewer) ForumLevels(fid int64) (view, post, reply int) {
	return levelOf(v.kv, fmt.Sprintf(viewLevelKey, fid)), levelOf(v.kv, fmt.Sprintf(postLevelKey, fid)), levelOf(v.kv, fmt.Sprintf(replyLevelKey, fid))
}

// ViewScope 版块可见范围。
func (v *Viewer) ViewScope(fid int64) int {
	n, err := strconv.Atoi(strings.TrimSpace(v.kv[fmt.Sprintf(viewScopeKey, fid)]))
	if err != nil || n < 0 || n > 2 {
		return 0
	}
	return n
}

// Audit 版块新帖是否需要审核。
func (v *Viewer) Audit(fid int64) bool {
	return strings.TrimSpace(v.kv[fmt.Sprintf(auditLevelKey, fid)]) == "1"
}

// CanAccess 版块访问门槛。
func (v *Viewer) CanAccess(fid int64) (int, bool) {
	required, _, _ := v.ForumLevels(fid)
	scope := v.ViewScope(fid)
	if v.UID > 0 && v.CanModerate(fid) {
		return required, true
	}
	if scope >= 2 {
		if v.UID <= 0 || v.UserLevel() < 1 {
			return 1, false
		}
	} else if scope == 1 && v.UID <= 0 {
		return required, false
	}
	if required <= 1 {
		return required, true
	}
	return required, v.UID > 0 && v.UserLevel() >= int64(required)
}

// AccessDeniedReason 版块访问被拒时的统一文案与附加字段。
// 优先级：未登录先判 view_scope（登录要求），已登录后再判 User Level。
func (v *Viewer) AccessDeniedReason(fid int64) (string, map[string]interface{}) {
	scope := v.ViewScope(fid)
	required, _, _ := v.ForumLevels(fid)
	data := map[string]interface{}{
		"fid":        fid,
		"view_scope": scope,
		"view_level": required,
		"user_level": v.UserLevel(),
		"can_access": false,
	}
	if v.UID <= 0 {
		switch scope {
		case 1:
			return "该版块仅登录用户可访问", data
		case 2:
			return "该版块需要 LV1 及以上用户才能访问", data
		}
	}
	return fmt.Sprintf("该版块需要 %d 级用户才能访问", required), data
}

// ForumAccessDeniedReason 按 uid 返回版块访问被拒时的统一文案与附加字段。
func ForumAccessDeniedReason(uid, fid int64) (string, map[string]interface{}) {
	return NewViewer(uid).AccessDeniedReason(fid)
}

// CanPost 发帖门槛。
func (v *Viewer) CanPost(fid int64) (int, bool) {
	_, required, _ := v.ForumLevels(fid)
	if v.UID <= 0 {
		return required, false
	}
	if required <= 1 || v.CanModerate(fid) {
		return required, true
	}
	return required, v.UserLevel() >= int64(required)
}

// CanReply 回帖门槛。
func (v *Viewer) CanReply(fid int64) (int, bool) {
	_, _, required := v.ForumLevels(fid)
	if v.UID <= 0 {
		return required, false
	}
	if required <= 1 || v.CanModerate(fid) {
		return required, true
	}
	return required, v.UserLevel() >= int64(required)
}

// CanViewThread 主题审核状态是否可见：待审核/拒绝仅作者和管理员可见。
func (v *Viewer) CanViewThread(thread map[string]interface{}) bool {
	if thread == nil {
		return false
	}
	status, ok := toInt64(thread["audit_status"])
	if !ok || status == 1 {
		return true
	}
	author, _ := toInt64(thread["author_uid"])
	if v.UID > 0 && author == v.UID {
		return true
	}
	if v.IsAdminOrSuper() {
		return true
	}
	fid, _ := toInt64(thread["fid"])
	return v.UID > 0 && v.IsModerator(fid)
}

// CanReadThread 阅读等级是否允许：作者本人与管理员不受限制。
func (v *Viewer) CanReadThread(thread map[string]interface{}) bool {
	if thread == nil {
		return false
	}
	required, ok := toInt64(thread["read_level"])
	if !ok || required <= 0 {
		return true
	}
	author, _ := toInt64(thread["author_uid"])
	if v.UID > 0 && author == v.UID {
		return true
	}
	if v.IsAdminOrSuper() {
		return true
	}
	return v.UID > 0 && v.UserLevel() >= required
}

// ForumAccessLevel 检查版块访问门槛，返回要求等级与是否允许。
func ForumAccessLevel(uid, fid int64) (int, bool) {
	return NewViewer(uid).CanAccess(fid)
}

// ForumPostLevel 检查发帖门槛；发帖必须登录。
func ForumPostLevel(uid, fid int64) (int, bool) {
	return NewViewer(uid).CanPost(fid)
}

// ForumReplyLevel 检查回帖门槛；回帖必须登录。
func ForumReplyLevel(uid, fid int64) (int, bool) {
	return NewViewer(uid).CanReply(fid)
}
