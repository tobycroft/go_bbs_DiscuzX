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
