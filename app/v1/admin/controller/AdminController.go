package controller

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	adminmodel "main.go/app/v1/admin/model"
	"main.go/common/BaseController"
	"main.go/tuuz/RET"
)

func AdminController(route *gin.RouterGroup) {
	adminmodel.EnsureTables()
	authed := route.Group("", BaseController.LoginedController(), adminOnly)
	{
		authed.GET("/users", users)
		authed.PUT("/users/:uid/credits", adjustCredits)
		authed.GET("/roles", roles)
		authed.POST("/roles", assignRole)
		authed.DELETE("/roles", revokeRole)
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
	if !adminmodel.RevokeRole(uid, role, fid) {
		RET.Fail(c, 400, nil, "角色或版块参数错误")
		return
	}
	RET.Success(c, 0, nil, "角色已撤销")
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
