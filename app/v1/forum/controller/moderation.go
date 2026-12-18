package controller

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	adminmodel "main.go/app/v1/admin/model"
	forummodel "main.go/app/v1/forum/model"
	"main.go/common/BaseController"
	"main.go/tuuz/RET"
)

// ModerationController 内容治理：管理员、超级版主、对应版主共用。
// 角色分配仍保留在 /admin 下且仅管理员可访问，超级版主/版主不能授予他人权限。
func ModerationController(route *gin.RouterGroup) {
	forummodel.EnsureRoleTables()
	forummodel.EnsureReportTable()
	route.Use(BaseController.LoginedController())
	route.Use(moderationOnly)

	route.GET("/scope", moderationScope)
	route.GET("/reports", reports)
	route.PUT("/reports/:id/handle", handleReport)
	route.GET("/forum-audit", moderationForumAudit)
	route.PUT("/forum-audit", moderationUpdateForumAudit)
	route.GET("/threads", moderationThreads)
	route.PUT("/threads/:tid/audit", moderationAuditThread)
	route.PUT("/threads/:tid/read-level", moderationSetThreadReadLevel)
}

func moderationOnly(c *gin.Context) {
	uid := BaseController.CurrentUID(c)
	if uid <= 0 || !forummodel.CanManageReports(uid) {
		RET.Fail(c, 403, nil, "需要内容管理权限")
		return
	}
	c.Next()
}

// moderationScope 返回当前用户可管理的版块范围，供后台菜单与筛选使用。
func moderationScope(c *gin.Context) {
	uid := BaseController.CurrentUID(c)
	fids := forummodel.ModeratorForumIDs(uid)
	RET.Success(c, 0, map[string]interface{}{
		"uid":                uid,
		"is_admin":           adminmodel.IsAdmin(uid),
		"is_super_admin":     adminmodel.IsSuperAdmin(uid),
		"is_super_moderator": forummodel.HasRole(uid, "super_moderator", 0),
		"is_moderator":       len(fids) > 0,
		"moderator_fids":     fids,
		"can_manage_reports": forummodel.CanManageReports(uid),
	}, nil)
}

// reports 举报列表：管理员/超级版主看全部，版主只看自己负责的版块。
func reports(c *gin.Context) {
	uid := BaseController.CurrentUID(c)
	rows := forummodel.ReportList(uid)
	for _, row := range rows {
		fid, ok := forummodel.ToInt64Export(row["fid"])
		if !ok || fid <= 0 {
			row["forum_name"] = ""
			continue
		}
		row["forum_name"] = forummodel.ReportForumName(fid)
	}
	RET.Success(c, 0, map[string]interface{}{"list": rows}, nil)
}

// handleReport 处理举报：status 1=确认处理 2=忽略。
func handleReport(c *gin.Context) {
	uid := BaseController.CurrentUID(c)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		RET.Fail(c, 400, nil, "id 参数错误")
		return
	}
	raw := strings.TrimSpace(c.PostForm("status"))
	if raw == "" {
		raw = strings.TrimSpace(c.Query("status"))
	}
	if raw == "" {
		var body map[string]interface{}
		if e := c.ShouldBindJSON(&body); e == nil {
			if v, ok := body["status"]; ok && v != nil {
				raw = strings.TrimSpace(fmt.Sprint(v))
			}
		}
	}
	status, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || (status != 1 && status != 2) {
		RET.Fail(c, 400, nil, "status 参数错误")
		return
	}
	if !forummodel.HandleReport(uid, id, status) {
		RET.Fail(c, 403, nil, "举报不存在或无权处理")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"id": id, "status": status}, "举报已处理")
}

// moderationManagedFIDs 返回可管理版块集合，nil 表示全站。
func moderationManagedFIDs(uid int64) map[int64]bool {
	if forummodel.IsAdminOrSuperModerator(uid) {
		return nil
	}
	out := map[int64]bool{}
	for _, fid := range forummodel.ModeratorForumIDs(uid) {
		out[fid] = true
	}
	return out
}

// moderationBody 只解析一次 JSON 主体，供多个参数读取复用。
func moderationBody(c *gin.Context) map[string]interface{} {
	body := map[string]interface{}{}
	_ = c.ShouldBindJSON(&body)
	return body
}

func moderationValue(c *gin.Context, body map[string]interface{}, key string) string {
	raw := strings.TrimSpace(c.PostForm(key))
	if raw == "" {
		raw = strings.TrimSpace(c.Query(key))
	}
	if raw == "" {
		if v, ok := body[key]; ok && v != nil {
			raw = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return raw
}

// moderationForumAudit 新帖审核开关仅管理员可查看/设置；版主与超级版主不能切换。
func moderationForumAudit(c *gin.Context) {
	uid := BaseController.CurrentUID(c)
	if !adminmodel.IsAdmin(uid) {
		RET.Success(c, 0, map[string]interface{}{"list": []map[string]interface{}{}}, nil)
		return
	}
	allowed := moderationManagedFIDs(uid)
	rows := forummodel.ForumAuditList()
	out := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, ok := forummodel.ToInt64Export(row["fid"])
		if !ok || (allowed != nil && !allowed[fid]) {
			continue
		}
		out = append(out, row)
	}
	RET.Success(c, 0, map[string]interface{}{"list": out}, nil)
}

func moderationUpdateForumAudit(c *gin.Context) {
	uid := BaseController.CurrentUID(c)
	body := moderationBody(c)
	fid, _ := strconv.ParseInt(moderationValue(c, body, "fid"), 10, 64)
	raw := moderationValue(c, body, "audit_new_threads")
	enabled := strings.EqualFold(raw, "true") || raw == "1"
	if fid <= 0 || !adminmodel.IsAdmin(uid) || !forummodel.CanModerateForum(uid, fid) {
		RET.Fail(c, 403, nil, "仅管理员可以设置新帖审核")
		return
	}
	if forummodel.SetForumAudit(fid, enabled) != nil {
		RET.Fail(c, 400, nil, "审核设置保存失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"fid": fid, "audit_new_threads": enabled}, "审核设置已保存")
}

// moderationThreads 内容管理中的帖子列表，仅返回当前用户有权管理的版块。
func moderationThreads(c *gin.Context) {
	uid := BaseController.CurrentUID(c)
	status, _ := strconv.ParseInt(c.Query("status"), 10, 64)
	if c.Query("status") == "" {
		status = -1
	}
	beforeTid, _ := strconv.ParseInt(c.Query("before_tid"), 10, 64)
	limit, _ := strconv.ParseInt(c.Query("limit"), 10, 64)
	rows := forummodel.ModerationThreadList(uid, status, beforeTid, limit)
	for _, row := range rows {
		fid, _ := forummodel.ToInt64Export(row["fid"])
		row["forum_name"] = forummodel.ReportForumName(fid)
	}
	RET.Success(c, 0, map[string]interface{}{"list": rows}, nil)
}

func moderationAuditThread(c *gin.Context) {
	uid := BaseController.CurrentUID(c)
	body := moderationBody(c)
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	status, _ := strconv.ParseInt(moderationValue(c, body, "status"), 10, 64)
	if err != nil || tid <= 0 || status < 0 || status > 2 || !forummodel.CanModerateThread(uid, tid) {
		RET.Fail(c, 400, nil, "审核参数错误")
		return
	}
	if !forummodel.SetThreadAudit(tid, status) {
		RET.Fail(c, 400, nil, "审核状态保存失败")
		return
	}
	forummodel.InvalidateThread(tid)
	forummodel.ScheduleDashboardRefresh()
	RET.Success(c, 0, map[string]interface{}{"tid": tid, "status": status}, "审核状态已保存")
}

func moderationSetThreadReadLevel(c *gin.Context) {
	uid := BaseController.CurrentUID(c)
	body := moderationBody(c)
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	level, _ := strconv.ParseInt(moderationValue(c, body, "read_level"), 10, 64)
	if err != nil || tid <= 0 || level < 0 || level > 6 || !forummodel.CanModerateThread(uid, tid) {
		RET.Fail(c, 400, nil, "阅读等级必须是 0 到 6 之间的整数")
		return
	}
	if !forummodel.SetThreadReadLevel(tid, level) {
		RET.Fail(c, 400, nil, "阅读等级保存失败")
		return
	}
	forummodel.InvalidateThread(tid)
	RET.Success(c, 0, map[string]interface{}{"tid": tid, "read_level": level}, "阅读等级已保存")
}
