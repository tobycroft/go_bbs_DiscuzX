package model

import (
	"strconv"
	"strings"
	"time"

	"main.go/common/BaseModel/CommonModel"
	"main.go/config/app_conf"
	"main.go/extend/Cache"
)

const roleTable = "bbs_user_role"

// 权限快照缓存：角色表 + 历史 moderators 文本字段一次算出，避免按版块逐个查库造成 N+1。
const (
	roleCachePrefix = "forum:role:"
	roleEpochKey    = "forum:role:epoch"
	roleCacheTTL    = 300 * time.Second
)

type roleEntry struct {
	Role string `json:"role"`
	FID  int64  `json:"fid"`
}

// RoleSnapshot 用户权限快照。
type RoleSnapshot struct {
	IsSuperAdmin     bool        `json:"is_super_admin"`
	IsAdmin          bool        `json:"is_admin"`
	IsAdminOrSuper   bool        `json:"is_admin_or_super"`
	IsSuperModerator bool        `json:"is_super_moderator"`
	ModeratorFIDs    []int64     `json:"moderator_fids"`
	Roles            []roleEntry `json:"roles"`
}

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

// inAdminUIDS 部署级管理员名单（ADMIN_UIDS）。
func inAdminUIDS(uid int64) bool {
	for _, id := range app_conf.AdminUIDS {
		if id == uid {
			return true
		}
	}
	return false
}

// roleCacheKey 带全局代际：版块 moderators 文本字段批量变更时递增代际即可整体失效。
func roleCacheKey(uid int64) string {
	return roleCachePrefix + strconv.FormatInt(Cache.Counter(roleEpochKey), 10) + ":" + strconv.FormatInt(uid, 10)
}

// InvalidateRoleCache 失效指定用户的权限快照（角色分配/撤销时调用）。
func InvalidateRoleCache(uid int64) {
	if uid > 0 {
		Cache.Del(roleCacheKey(uid))
	}
}

// InvalidateAllRoleCaches 让全部用户的权限快照失效（历史 moderators 文本字段变更时调用）。
func InvalidateAllRoleCaches() {
	Cache.Incr(roleEpochKey)
}

// RoleSnapshotOf 读取用户权限快照：Redis 优先，未命中回源 MySQL 并写缓存。
func RoleSnapshotOf(uid int64) *RoleSnapshot {
	if uid <= 0 {
		return &RoleSnapshot{}
	}
	snap := &RoleSnapshot{}
	if Cache.GetJSON(roleCacheKey(uid), snap) {
		return snap
	}
	snap = loadRoleSnapshot(uid)
	Cache.SetJSON(roleCacheKey(uid), snap, roleCacheTTL)
	return snap
}

func loadRoleSnapshot(uid int64) *RoleSnapshot {
	snap := &RoleSnapshot{Roles: []roleEntry{}, ModeratorFIDs: []int64{}}
	if rows, err := CommonModel.RawQuery("SELECT role, fid FROM "+roleTable+" WHERE uid = ?", uid); err == nil {
		for _, row := range rows {
			role, _ := row["role"].(string)
			fid, _ := toInt64(row["fid"])
			snap.Roles = append(snap.Roles, roleEntry{Role: role, FID: fid})
			switch {
			case role == "super_admin" && fid == 0:
				snap.IsSuperAdmin = true
			case role == "admin" && fid == 0:
				snap.IsAdmin = true
			case role == "super_moderator" && fid == 0:
				snap.IsSuperModerator = true
			case role == "moderator" && fid > 0:
				snap.ModeratorFIDs = appendUniqueFID(snap.ModeratorFIDs, fid)
			}
		}
	}
	// 兼容历史 bbs_forum.moderators 文本字段（通常只有少数版块非空）。
	if rows, err := CommonModel.RawQuery("SELECT fid, moderators FROM bbs_forum WHERE moderators <> ''"); err == nil {
		for _, forum := range rows {
			fid, ok := toInt64(forum["fid"])
			if !ok || fid <= 0 {
				continue
			}
			text, _ := forum["moderators"].(string)
			if moderatorsContain(text, uid) {
				snap.ModeratorFIDs = appendUniqueFID(snap.ModeratorFIDs, fid)
			}
		}
	}
	if inAdminUIDS(uid) {
		snap.IsSuperAdmin = true
	}
	snap.IsAdmin = snap.IsAdmin || snap.IsSuperAdmin
	snap.IsAdminOrSuper = snap.IsAdmin || snap.IsSuperModerator
	return snap
}

func appendUniqueFID(list []int64, fid int64) []int64 {
	for _, existing := range list {
		if existing == fid {
			return list
		}
	}
	return append(list, fid)
}

func moderatorsContain(text string, uid int64) bool {
	for _, part := range strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '、' || r == ' ' || r == '\n'
	}) {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err == nil && id == uid {
			return true
		}
	}
	return false
}

func snapshotHasFID(list []int64, fid int64) bool {
	for _, id := range list {
		if id == fid {
			return true
		}
	}
	return false
}

// HasRole 判断用户是否拥有指定角色；fid=0 表示全局角色。
func HasRole(uid int64, role string, fid int64) bool {
	if uid <= 0 {
		return false
	}
	snap := RoleSnapshotOf(uid)
	for _, item := range snap.Roles {
		if item.Role == role && item.FID == fid {
			return true
		}
	}
	return false
}

// IsAdminOrSuperModerator 管理员或超级版主可管理所有版面。
// 与 adminmodel.IsAdmin 保持一致：部署级 ADMIN_UIDS 与角色表管理员都算管理员。
func IsAdminOrSuperModerator(uid int64) bool {
	if uid <= 0 {
		return false
	}
	if inAdminUIDS(uid) {
		return true
	}
	return RoleSnapshotOf(uid).IsAdminOrSuper
}

// IsForumModerator 判断版块版主：优先读角色表，兼容历史 moderators 文本字段。
func IsForumModerator(uid, fid int64) bool {
	if uid <= 0 || fid <= 0 {
		return false
	}
	return snapshotHasFID(RoleSnapshotOf(uid).ModeratorFIDs, fid)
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
	if uid <= 0 {
		return []int64{}
	}
	snap := RoleSnapshotOf(uid)
	out := make([]int64, len(snap.ModeratorFIDs))
	copy(out, snap.ModeratorFIDs)
	return out
}

// CanManageReports 是否具备举报处理入口：管理员、超级版主或至少一个版块的版主。
func CanManageReports(uid int64) bool {
	if uid <= 0 {
		return false
	}
	snap := RoleSnapshotOf(uid)
	return snap.IsAdminOrSuper || len(snap.ModeratorFIDs) > 0
}

// CanModerateReport 判断用户是否有权处理指定版块的举报。
func CanModerateReport(uid, fid int64) bool {
	if uid <= 0 {
		return false
	}
	snap := RoleSnapshotOf(uid)
	return snap.IsAdminOrSuper || snapshotHasFID(snap.ModeratorFIDs, fid)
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
	return NewViewer(uid).CanViewThread(thread)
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
	return NewViewer(uid).CanReadThread(thread)
}
