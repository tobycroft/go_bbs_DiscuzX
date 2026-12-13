package model

import (
	"strconv"
	"strings"

	"main.go/common/BaseModel/CommonModel"
	"main.go/config/app_conf"
)

const roleTable = "bbs_user_role"

// EnsureRoleTables 幂等创建角色表，供编辑权限与后台权限分配共用。
func EnsureRoleTables() {
	_, _ = CommonModel.RawExec(`CREATE TABLE IF NOT EXISTS bbs_user_role (
		uid BIGINT UNSIGNED NOT NULL,
		role VARCHAR(32) NOT NULL,
		fid BIGINT UNSIGNED NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL,
		PRIMARY KEY (uid, role, fid),
		KEY idx_role_fid (role, fid)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
}

// HasRole 判断用户是否拥有指定角色；fid=0 表示全局角色。
func HasRole(uid int64, role string, fid int64) bool {
	if uid <= 0 {
		return false
	}
	rows, err := CommonModel.RawQuery("SELECT uid FROM "+roleTable+" WHERE uid = ? AND role = ? AND fid = ?", uid, role, fid)
	return err == nil && len(rows) > 0
}

// IsAdminOrSuperModerator 管理员或超级版主可管理所有版面。
// 与 adminmodel.IsAdmin 保持一致：部署级 ADMIN_UIDS 与角色表管理员都算管理员。
func IsAdminOrSuperModerator(uid int64) bool {
	if uid <= 0 {
		return false
	}
	for _, id := range app_conf.AdminUIDS {
		if id == uid {
			return true
		}
	}
	return HasRole(uid, "admin", 0) || HasRole(uid, "super_moderator", 0)
}

// IsForumModerator 判断版块版主：优先读角色表，兼容历史 moderators 文本字段。
func IsForumModerator(uid, fid int64) bool {
	if uid <= 0 || fid <= 0 {
		return false
	}
	if HasRole(uid, "moderator", fid) {
		return true
	}
	rows, err := CommonModel.RawQuery("SELECT moderators FROM bbs_forum WHERE fid = ?", fid)
	if err != nil || len(rows) == 0 {
		return false
	}
	moderators, _ := rows[0]["moderators"].(string)
	for _, part := range strings.FieldsFunc(moderators, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '、' || r == ' ' || r == '\n'
	}) {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err == nil && id == uid {
			return true
		}
	}
	return false
}

// CanEditThread 作者本人、管理员、超级版主、本版版主均可编辑主题。
func CanEditThread(uid, tid int64) bool {
	if uid <= 0 || tid <= 0 {
		return false
	}
	rows, err := CommonModel.RawQuery("SELECT author_uid, fid FROM bbs_thread WHERE tid = ?", tid)
	if err != nil || len(rows) == 0 {
		return false
	}
	authorUID, _ := toInt64(rows[0]["author_uid"])
	fid, _ := toInt64(rows[0]["fid"])
	if authorUID == uid {
		return true
	}
	return IsAdminOrSuperModerator(uid) || IsForumModerator(uid, fid)
}

// CanModerateForum 管理版面内容权限。
func CanModerateForum(uid, fid int64) bool {
	return IsAdminOrSuperModerator(uid) || IsForumModerator(uid, fid)
}
