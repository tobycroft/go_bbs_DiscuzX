package model

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/SystemParamModel"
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

var levelCache = struct {
	sync.RWMutex
	kv map[string]string
	at time.Time
}{}

func levelKV() map[string]string {
	levelCache.RLock()
	fresh := time.Since(levelCache.at) < 10*time.Second
	kv := levelCache.kv
	levelCache.RUnlock()
	if fresh && kv != nil {
		return kv
	}
	kv = SystemParamModel.Api_KV()
	if kv == nil {
		kv = map[string]string{}
	}
	levelCache.Lock()
	levelCache.kv = kv
	levelCache.at = time.Now()
	levelCache.Unlock()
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

// ForumViewScope 返回版块可见范围：0 游客可见，1 登录用户可见，2 LV1+ 可见（默认 0）。
func ForumViewScope(fid int64) int {
	n, err := strconv.Atoi(strings.TrimSpace(levelKV()[fmt.Sprintf(viewScopeKey, fid)]))
	if err != nil || n < 0 || n > 2 {
		return 0
	}
	return n
}

// SetForumViewScope 写入版块可见范围。
func SetForumViewScope(fid int64, scope int64) error {
	if scope < 0 || scope > 2 {
		scope = 0
	}
	if err := SystemParamModel.Api_set_val(fmt.Sprintf(viewScopeKey, fid), strconv.FormatInt(scope, 10)); err != nil {
		return err
	}
	levelCache.Lock()
	levelCache.kv = nil
	levelCache.Unlock()
	return nil
}

// ForumLevels 返回版块所需的看帖、发帖与回帖等级（默认 1 级）。
func ForumLevels(fid int64) (view, post, reply int) {
	kv := levelKV()
	return levelOf(kv, fmt.Sprintf(viewLevelKey, fid)), levelOf(kv, fmt.Sprintf(postLevelKey, fid)), levelOf(kv, fmt.Sprintf(replyLevelKey, fid))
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
	levelCache.Lock()
	levelCache.kv = nil
	levelCache.Unlock()
	return nil
}

// ForumLevelList 后台配置用：全部版块及当前等级门槛。
func ForumLevelList() []map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT fid, name FROM bbs_forum ORDER BY fid ASC")
	if err != nil {
		return []map[string]interface{}{}
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, _ := ToInt64Export(row["fid"])
		view, post, reply := ForumLevels(fid)
		out = append(out, map[string]interface{}{
			"fid": fid, "name": row["name"],
			"view_scope": ForumViewScope(fid),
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

// ForumAudit 版块新帖是否需要审核。
func ForumAudit(fid int64) bool {
	return strings.TrimSpace(levelKV()[fmt.Sprintf(auditLevelKey, fid)]) == "1"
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
	if err := SystemParamModel.Api_set_val(fmt.Sprintf(auditLevelKey, fid), val); err != nil {
		return err
	}
	levelCache.Lock()
	levelCache.kv = nil
	levelCache.Unlock()
	return nil
}

// ForumAuditList 后台版块审核配置列表。
func ForumAuditList() []map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT fid, name FROM bbs_forum ORDER BY display_order ASC, fid ASC")
	if err != nil {
		return []map[string]interface{}{}
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, _ := ToInt64Export(row["fid"])
		out = append(out, map[string]interface{}{
			"fid":               fid,
			"name":              row["name"],
			"audit_new_threads": ForumAudit(fid),
		})
	}
	return out
}

// ForumAccessLevel 检查版块访问门槛，返回要求等级与是否允许。
func ForumAccessLevel(uid, fid int64) (int, bool) {
	required, _, _ := ForumLevels(fid)
	scope := ForumViewScope(fid)
	if uid > 0 && (IsAdminOrSuperModerator(uid) || IsForumModerator(uid, fid)) {
		return required, true
	}
	if scope >= 2 {
		if uid <= 0 || UserLevel(uid) < 1 {
			return 1, false
		}
	} else if scope == 1 && uid <= 0 {
		return required, false
	}
	if required <= 1 {
		return required, true
	}
	return required, uid > 0 && UserLevel(uid) >= int64(required)
}

// ForumPostLevel 检查发帖门槛；发帖必须登录。
func ForumPostLevel(uid, fid int64) (int, bool) {
	_, required, _ := ForumLevels(fid)
	if uid <= 0 {
		return required, false
	}
	if required <= 1 || IsAdminOrSuperModerator(uid) || IsForumModerator(uid, fid) {
		return required, true
	}
	return required, UserLevel(uid) >= int64(required)
}

// ForumReplyLevel 检查回帖门槛；回帖必须登录。
func ForumReplyLevel(uid, fid int64) (int, bool) {
	_, _, required := ForumLevels(fid)
	if uid <= 0 {
		return required, false
	}
	if required <= 1 || IsAdminOrSuperModerator(uid) || IsForumModerator(uid, fid) {
		return required, true
	}
	return required, UserLevel(uid) >= int64(required)
}
