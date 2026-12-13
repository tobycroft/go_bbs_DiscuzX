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

func AdminController(route *gin.RouterGroup) {
	adminmodel.EnsureTables()
	forummodel.EnsureForumSchema()
	authed := route.Group("", BaseController.LoginedController(), adminOnly)
	{
		authed.GET("/users", users)
		authed.PUT("/users/:uid/credits", adjustCredits)
		authed.PUT("/users/:uid/level", setUserLevel)
		authed.GET("/login-records", loginRecords)
		authed.GET("/roles", roles)
		authed.POST("/roles", assignRole)
		authed.DELETE("/roles", revokeRole)
		authed.GET("/dashboard-settings", dashboardSettings)
		authed.PUT("/dashboard-settings", updateDashboardSettings)
		authed.GET("/site-settings", siteSettings)
		authed.PUT("/site-settings", updateSiteSettings)
		authed.GET("/forum-status", forumStatus)
		authed.PUT("/forum-status", superAdminOnly, updateForumStatus)
		authed.GET("/forum-levels", forumLevels)
		authed.PUT("/forum-levels", updateForumLevels)
		authed.GET("/forum-tree", adminForumTree)
		authed.PUT("/forum-tree", updateForumTree)
		authed.GET("/forum-audit", forumAuditList)
		authed.PUT("/forum-audit", updateForumAudit)
		authed.GET("/threads", adminThreads)
		authed.PUT("/threads/:tid/audit", auditThread)
		authed.PUT("/threads/:tid/read-level", setThreadReadLevel)
	}
}

func adminOnly(c *gin.Context) {
	uid, err := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
	if err != nil || !adminmodel.IsAdmin(uid) {
		RET.Fail(c, 403, nil, "需要管理员权限")
		return
	}
	c.Next()
}

func superAdminOnly(c *gin.Context) {
	uid, err := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
	if err != nil || !adminmodel.IsSuperAdmin(uid) {
		RET.Fail(c, 403, nil, "需要超级管理员权限")
		return
	}
	c.Next()
}

func users(c *gin.Context) {
	beforeUID, _ := strconv.ParseInt(c.Query("before_uid"), 10, 64)
	limit, _ := strconv.ParseInt(c.Query("limit"), 10, 64)
	list := adminmodel.ListUsers(strings.TrimSpace(c.Query("q")), beforeUID, limit)
	RET.Success(c, 0, map[string]interface{}{"list": list, "has_more": len(list) >= int(limitOr(limit, 30))}, nil)
}

func adjustCredits(c *gin.Context) {
	uid, err := strconv.ParseInt(c.Param("uid"), 10, 64)
	if err != nil || uid <= 0 {
		RET.Fail(c, 400, nil, "uid 参数错误")
		return
	}
	delta, err := strconv.ParseInt(c.PostForm("delta"), 10, 64)
	if err != nil || delta == 0 {
		RET.Fail(c, 400, nil, "delta 参数错误")
		return
	}
	credits, ok := adminmodel.AdjustCredits(uid, delta, strings.TrimSpace(c.PostForm("remark")))
	if !ok {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	RET.Success(c, 0, adminmodel.LevelInfo(credits), "积分已调整")
}

func roles(c *gin.Context) {
	uid, err := strconv.ParseInt(c.Query("uid"), 10, 64)
	if err != nil || uid <= 0 {
		RET.Fail(c, 400, nil, "uid 参数错误")
		return
	}
	RET.Success(c, 0, adminmodel.ListRoles(uid), nil)
}

func assignRole(c *gin.Context) {
	uid, err := strconv.ParseInt(c.PostForm("uid"), 10, 64)
	if err != nil || uid <= 0 {
		RET.Fail(c, 400, nil, "uid 参数错误")
		return
	}
	role := strings.TrimSpace(c.PostForm("role"))
	fid, _ := strconv.ParseInt(c.PostForm("fid"), 10, 64)
	if role == "admin" {
		actorUID, err := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
		if err != nil || !adminmodel.IsSuperAdmin(actorUID) {
			RET.Fail(c, 403, nil, "只有超级管理员可以分配管理员")
			return
		}
	}
	if !adminmodel.AssignRole(uid, role, fid) {
		RET.Fail(c, 400, nil, "角色或版块参数错误")
		return
	}
	RET.Success(c, 0, nil, "角色已分配")
}

func revokeRole(c *gin.Context) {
	uid, err := strconv.ParseInt(adminParam(c, "uid"), 10, 64)
	if err != nil || uid <= 0 {
		RET.Fail(c, 400, nil, "uid 参数错误")
		return
	}
	role := strings.TrimSpace(adminParam(c, "role"))
	fid, _ := strconv.ParseInt(adminParam(c, "fid"), 10, 64)
	if role == "admin" {
		actorUID, err := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
		if err != nil || !adminmodel.IsSuperAdmin(actorUID) {
			RET.Fail(c, 403, nil, "只有超级管理员可以撤销管理员")
			return
		}
	}
	if !adminmodel.RevokeRole(uid, role, fid) {
		RET.Fail(c, 400, nil, "角色或版块参数错误")
		return
	}
	RET.Success(c, 0, nil, "角色已撤销")
}

func dashboardSettings(c *gin.Context) {
	RET.Success(c, 0, adminmodel.DashboardSettings(), nil)
}

func updateDashboardSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	values := map[string]int{}
	for _, key := range adminmodel.DashboardKeys() {
		v := body[key]
		if v == nil {
			v = adminParam(c, key)
		}
		n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(v)))
		if err != nil {
			n = 0
		}
		values[key] = n
	}
	if !adminmodel.UpdateDashboardSettings(values) {
		RET.Fail(c, 400, nil, "数量必须是 1 到 50 之间的整数")
		return
	}
	RET.Success(c, 0, adminmodel.DashboardSettings(), "看板配置已保存")
}

func siteSettings(c *gin.Context) {
	RET.Success(c, 0, adminmodel.SiteSettings(), nil)
}

func updateSiteSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	name := adminParam(c, "site_name")
	if v, ok := body["site_name"]; ok && v != nil {
		name = fmt.Sprint(v)
	}
	logo := adminParam(c, "site_logo")
	if v, ok := body["site_logo"]; ok && v != nil {
		logo = fmt.Sprint(v)
	}
	logoHash := adminParam(c, "site_logo_hash")
	if v, ok := body["site_logo_hash"]; ok && v != nil {
		logoHash = fmt.Sprint(v)
	}
	footer := adminParam(c, "site_footer")
	if v, ok := body["site_footer"]; ok && v != nil {
		footer = fmt.Sprint(v)
	}
	if !adminmodel.UpdateSiteSettings(name, logo, logoHash, footer) {
		RET.Fail(c, 400, nil, "站点名称或 Logo 参数错误")
		return
	}
	RET.Success(c, 0, adminmodel.SiteSettings(), "站点设置已保存")
}

// forumStatus 论坛开闭状态，供后台开关回显。
func forumStatus(c *gin.Context) {
	RET.Success(c, 0, map[string]interface{}{"closed": adminmodel.ForumClosed()}, nil)
}

func updateForumStatus(c *gin.Context) {
	raw := adminParam(c, "closed")
	if raw == "" {
		var body map[string]interface{}
		if err := c.ShouldBindJSON(&body); err == nil {
			if v, ok := body["closed"]; ok && v != nil {
				raw = fmt.Sprint(v)
			}
		}
	}
	if raw == "" {
		RET.Fail(c, 400, nil, "closed 参数错误")
		return
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		raw = "1"
	case "0", "false", "no", "off":
		raw = "0"
	default:
		RET.Fail(c, 400, nil, "closed 参数错误")
		return
	}
	closed := raw == "1"
	if !adminmodel.SetForumClosed(closed) {
		RET.Fail(c, 500, nil, "论坛状态保存失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"closed": closed}, "论坛状态已更新")
}

// forumLevels 后台读取全部版块的访问/发帖等级门槛。
func forumLevels(c *gin.Context) {
	RET.Success(c, 0, map[string]interface{}{"list": forummodel.ForumLevelList()}, nil)
}

// updateForumLevels 管理员设置指定版块的访问/发帖等级门槛。
func updateForumLevels(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	fid := adminInt(c, body, "fid")
	view := adminInt(c, body, "view_level")
	post := adminInt(c, body, "post_level")
	if fid <= 0 || view < 1 || view > forummodel.MaxForumLevel || post < 1 || post > forummodel.MaxForumLevel {
		RET.Fail(c, 400, nil, "fid 或等级参数错误")
		return
	}
	if err := forummodel.SetForumLevels(fid, view, post); err != nil {
		RET.Fail(c, 500, nil, "保存失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{
		"fid": fid, "view_level": view, "post_level": post,
	}, "版块等级门槛已保存")
}

func setUserLevel(c *gin.Context) {
	uid, err := strconv.ParseInt(c.Param("uid"), 10, 64)
	level := adminInt(c, nil, "level")
	actor, _ := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
	if err != nil || uid <= 0 || !adminmodel.SetUserLevel(uid, level, actor) {
		RET.Fail(c, 400, nil, "用户等级必须是 1 到 6 之间的整数")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"uid": uid, "level": level}, "用户等级已保存")
}

func loginRecords(c *gin.Context) {
	uid, _ := strconv.ParseInt(c.Query("uid"), 10, 64)
	beforeID, _ := strconv.ParseInt(c.Query("before_id"), 10, 64)
	limit, _ := strconv.ParseInt(c.Query("limit"), 10, 64)
	RET.Success(c, 0, map[string]interface{}{"list": adminmodel.LoginRecords(uid, beforeID, limit)}, nil)
}

func adminForumTree(c *gin.Context) {
	RET.Success(c, 0, map[string]interface{}{"list": forummodel.AdminForumTree()}, nil)
}

func updateForumTree(c *gin.Context) {
	var payload struct {
		List []map[string]interface{} `json:"list"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil {
		RET.Fail(c, 400, nil, "板块层级参数错误")
		return
	}
	if err := forummodel.UpdateForumTree(payload.List); err != nil {
		RET.Fail(c, 400, nil, err.Error())
		return
	}
	RET.Success(c, 0, map[string]interface{}{"list": forummodel.AdminForumTree()}, "板块层级已保存")
}

func forumAuditList(c *gin.Context) {
	RET.Success(c, 0, map[string]interface{}{"list": forummodel.ForumAuditList()}, nil)
}

func updateForumAudit(c *gin.Context) {
	fid := adminInt(c, nil, "fid")
	enabled := strings.EqualFold(strings.TrimSpace(adminParam(c, "audit_new_threads")), "true") || adminInt(c, nil, "audit_new_threads") == 1
	if fid <= 0 || forummodel.SetForumAudit(fid, enabled) != nil {
		RET.Fail(c, 400, nil, "参数错误")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"fid": fid, "audit_new_threads": enabled}, "审核设置已保存")
}

func adminThreads(c *gin.Context) {
	status, _ := strconv.ParseInt(c.Query("status"), 10, 64)
	if status == 0 && c.Query("status") == "" {
		status = -1
	}
	beforeTid, _ := strconv.ParseInt(c.Query("before_tid"), 10, 64)
	limit, _ := strconv.ParseInt(c.Query("limit"), 10, 64)
	RET.Success(c, 0, map[string]interface{}{"list": forummodel.AdminThreadList(status, beforeTid, limit)}, nil)
}

func auditThread(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	status := adminInt(c, nil, "status")
	if err != nil || tid <= 0 || !forummodel.SetThreadAudit(tid, status) {
		RET.Fail(c, 400, nil, "审核参数错误")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"tid": tid, "status": status}, "审核状态已保存")
}

func setThreadReadLevel(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	level := adminInt(c, nil, "read_level")
	if err != nil || tid <= 0 || !forummodel.SetThreadReadLevel(tid, level) {
		RET.Fail(c, 400, nil, "阅读等级必须是 0 到 6 之间的整数")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"tid": tid, "read_level": level}, "阅读等级已保存")
}

func adminInt(c *gin.Context, body map[string]interface{}, key string) int64 {
	if v, ok := body[key]; ok && v != nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(v)), 10, 64); err == nil {
			return n
		}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(adminParam(c, key)), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func adminParam(c *gin.Context, key string) string {
	if v := c.PostForm(key); v != "" {
		return v
	}
	return c.Query(key)
}

func limitOr(limit, fallback int64) int64 {
	if limit <= 0 || limit > 100 {
		return fallback
	}
	return limit
}
