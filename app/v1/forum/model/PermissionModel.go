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
	return HasRole(uid, "super_admin", 0) || HasRole(uid, "admin", 0) || HasRole(uid, "super_moderator", 0)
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

// ModeratorForumIDs 版主可管理的版块：角色表 + 历史 moderators 文本字段。
func ModeratorForumIDs(uid int64) []int64 {
	out := []int64{}
	if uid <= 0 {
		return out
	}
	seen := map[int64]bool{}
	rows, err := CommonModel.RawQuery("SELECT fid FROM "+roleTable+" WHERE uid = ? AND role = 'moderator'", uid)
	if err == nil {
		for _, row := range rows {
			if fid, ok := toInt64(row["fid"]); ok && fid > 0 && !seen[fid] {
				seen[fid] = true
				out = append(out, fid)
			}
		}
	}
	forums, err := CommonModel.RawQuery("SELECT fid, moderators FROM bbs_forum")
	if err == nil {
		for _, forum := range forums {
			fid, ok := toInt64(forum["fid"])
			if !ok || fid <= 0 || seen[fid] {
				continue
			}
			text, _ := forum["moderators"].(string)
			for _, part := range strings.FieldsFunc(text, func(r rune) bool {
				return r == ',' || r == '，' || r == ';' || r == '；' || r == '、' || r == ' ' || r == '\n'
			}) {
				id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
				if err == nil && id == uid {
					seen[fid] = true
					out = append(out, fid)
					break
				}
			}
		}
	}
	return out
}

// CanManageReports 是否具备举报处理入口：管理员、超级版主或至少一个版块的版主。
func CanManageReports(uid int64) bool {
	return uid > 0 && (IsAdminOrSuperModerator(uid) || len(ModeratorForumIDs(uid)) > 0)
}

// CanModerateReport 判断用户是否有权处理指定版块的举报。
func CanModerateReport(uid, fid int64) bool {
	if uid <= 0 {
		return false
	}
	if IsAdminOrSuperModerator(uid) {
		return true
	}
	for _, id := range ModeratorForumIDs(uid) {
		if id == fid {
			return true
		}
	}
	return false
}

// CanModerateForum 管理版面内容权限。
func CanModerateForum(uid, fid int64) bool {
	return IsAdminOrSuperModerator(uid) || IsForumModerator(uid, fid)
}

// CanMoveThreadTo 判断用户能否把主题移动到目标版块。
// 普通用户不能移动；版主只能在自己管理的版块之间移动；超级版主与管理员不受限。
func CanMoveThreadTo(uid, fromFid, toFid int64) bool {
	if uid <= 0 || fromFid <= 0 || toFid <= 0 || fromFid == toFid {
		return false
	}
	if IsAdminOrSuperModerator(uid) {
		return true
	}
	return CanModerateForum(uid, fromFid) && CanModerateForum(uid, toFid)
}

// CanModerateThread 是否可管理指定主题的内容审核。
func CanModerateThread(uid, tid int64) bool {
	if uid <= 0 || tid <= 0 {
		return false
	}
	rows, err := CommonModel.RawQuery("SELECT fid FROM bbs_thread WHERE tid = ?", tid)
	if err != nil || len(rows) == 0 {
		return false
	}
	fid, ok := toInt64(rows[0]["fid"])
	return ok && CanModerateForum(uid, fid)
}

// CanViewThread 主题审核状态是否可见：待审核/拒绝仅作者和管理员可见。
func CanViewThread(uid int64, thread map[string]interface{}) bool {
	if thread == nil {
		return false
	}
	status, ok := toInt64(thread["audit_status"])
	if !ok || status == 1 {
		return true
	}
	author, _ := toInt64(thread["author_uid"])
	if uid > 0 && author == uid {
		return true
	}
	if IsAdminOrSuperModerator(uid) {
		return true
	}
	fid, _ := toInt64(thread["fid"])
	return uid > 0 && IsForumModerator(uid, fid)
}

// CanSeeOnlyAuthorContent 是否可以看到「此帖仅作者可见」主题的全部回复内容：
// 楼主本人、管理员、超级版主、本版版主可看，其余人只能看到自己的回复。
func CanSeeOnlyAuthorContent(uid int64, thread map[string]interface{}) bool {
	if uid <= 0 || thread == nil {
		return false
	}
	if author, ok := toInt64(thread["author_uid"]); ok && author == uid {
		return true
	}
	fid, _ := toInt64(thread["fid"])
	return CanModerateForum(uid, fid)
}

// CanReadThread 阅读等级是否允许：作者本人与管理员不受限制。
func CanReadThread(uid int64, thread map[string]interface{}) bool {
	if thread == nil {
		return false
	}
	required, ok := toInt64(thread["read_level"])
	if !ok || required <= 0 {
		return true
	}
	author, _ := toInt64(thread["author_uid"])
	if uid > 0 && author == uid {
		return true
	}
	if IsAdminOrSuperModerator(uid) {
		return true
	}
	return uid > 0 && UserLevel(uid) >= required
}
