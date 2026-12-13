package model

import (
	"strconv"
	"strings"

	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/ForumStatus"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/config/app_conf"
)

const roleTable = "bbs_user_role"

func EnsureTables() {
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
func IsSuperAdmin(uid int64) bool {
	if uid <= 0 {
		return false
	}
	// 防止递归：IsAdmin 会调用 IsSuperAdmin，部署级管理员在此直接判定。
	for _, id := range app_conf.AdminUIDS {
		if id == uid {
			return true
		}
	}
	rows, err := CommonModel.RawQuery("SELECT uid FROM "+roleTable+" WHERE uid = ? AND role = 'super_admin' AND fid = 0", uid)
	return err == nil && len(rows) > 0
}

// IsAdmin 管理员权限：超级管理员或角色表 admin，均可进入管理后台。
func IsAdmin(uid int64) bool {
	if uid <= 0 {
		return false
	}
	if IsSuperAdmin(uid) {
		return true
	}
	rows, err := CommonModel.RawQuery("SELECT uid FROM "+roleTable+" WHERE uid = ? AND role = 'admin' AND fid = 0", uid)
	return err == nil && len(rows) > 0
}

// ValidRole 后台可分配的角色。
func ValidRole(role string) bool {
	switch role {
	case "moderator", "super_moderator", "admin":
		return true
	}
	return false
}

// ListUsers 用户列表，beforeUID=0 表示第一页。
func ListUsers(keyword string, beforeUID, limit int64) []map[string]interface{} {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	where := "1 = 1"
	args := []interface{}{}
	if keyword != "" {
		where += " AND (username LIKE ? OR email LIKE ?)"
		kw := "%" + keyword + "%"
		args = append(args, kw, kw)
	}
	if beforeUID > 0 {
		where += " AND uid < ?"
		args = append(args, beforeUID)
	}
	args = append(args, limit)
	rows, err := CommonModel.RawQuery("SELECT uid, username, email, group_name, credits, status, regdate, lastvisit FROM bbs_member WHERE "+where+" ORDER BY uid DESC LIMIT ?", args...)
	if err != nil {
		return []map[string]interface{}{}
	}
	return rows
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

// DashboardSettings 读取四项数量配置（缺失或非法时回退默认值 12）。
func DashboardSettings() map[string]interface{} {
	kv := SystemParamModel.Api_KV()
	out := make(map[string]interface{}, len(dashboardKeys))
	for _, key := range dashboardKeys {
		out[key] = normalizeDashboardCount(kv[key])
	}
	return out
}

// UpdateDashboardSettings 校验并写入四项数量配置，范围 1~50。
func UpdateDashboardSettings(values map[string]int) bool {
	for _, key := range dashboardKeys {
		n, ok := values[key]
		if !ok || n < dashboardMinCount || n > dashboardMaxCount {
			return false
		}
	}
	for _, key := range dashboardKeys {
		if err := SystemParamModel.Api_set_val(key, strconv.Itoa(values[key])); err != nil {
			return false
		}
	}
	return true
}

// ForumClosed 论坛是否处于关闭维护状态。
func ForumClosed() bool {
	return ForumStatus.Closed()
}

// SetForumClosed 开启或关闭论坛。
func SetForumClosed(closed bool) bool {
	return ForumStatus.Set(closed) == nil
}

// SiteSettings 读取站点名称与 Logo 配置。
func SiteSettings() map[string]string {
	return SystemParamModel.SiteSettings()
}

// UpdateSiteSettings 校验并写入站点名称与 Logo；名称不能为空，Logo 允许为空以恢复默认文字 Logo。
func UpdateSiteSettings(name, logo string) bool {
	name = strings.TrimSpace(name)
	logo = strings.TrimSpace(logo)
	if name == "" || len([]rune(name)) > 60 || len([]rune(logo)) > 500 {
		return false
	}
	if err := SystemParamModel.Api_set_val(SystemParamModel.SiteKeyName, name); err != nil {
		return false
	}
	if err := SystemParamModel.Api_set_val(SystemParamModel.SiteKeyLogo, logo); err != nil {
		return false
	}
	return true
}
