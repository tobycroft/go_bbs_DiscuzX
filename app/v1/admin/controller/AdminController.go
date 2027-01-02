package controller

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	adminmodel "main.go/app/v1/admin/model"
	forummodel "main.go/app/v1/forum/model"
	guestbookcontroller "main.go/app/v1/guestbook/controller"
	guestbookmodel "main.go/app/v1/guestbook/model"
	usermodel "main.go/app/v1/user/model"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/tuuz/RET"
)

func AdminController(route *gin.RouterGroup) {
	adminmodel.EnsureTables()
	forummodel.EnsureForumSchema()
	guestbookmodel.EnsureGuestbookTable()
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
		authed.GET("/user-cache-settings", userCacheSettings)
		authed.PUT("/user-cache-settings", updateUserCacheSettings)
		authed.GET("/rate-limit-settings", rateLimitSettings)
		authed.PUT("/rate-limit-settings", updateRateLimitSettings)
		authed.POST("/user-cache-clear", clearUserCache)
		authed.GET("/dashboard-refresh", dashboardRefreshStatus)
		authed.POST("/dashboard-refresh", dashboardRefreshNow)
		authed.GET("/site-settings", siteSettings)
		authed.PUT("/site-settings", updateSiteSettings)
		authed.GET("/seo-settings", seoSettings)
		authed.PUT("/seo-settings", updateSEOSettings)
		authed.GET("/collector-settings", collectorSettings)
		authed.PUT("/collector-settings", updateCollectorSettings)
		authed.GET("/attach-domain-settings", attachDomainSettings)
		authed.PUT("/attach-domain-settings", updateAttachDomainSettings)
		authed.GET("/attach-link-settings", attachLinkSettings)
		authed.PUT("/attach-link-settings", updateAttachLinkSettings)
		authed.GET("/sitemap-settings", sitemapSettings)
		authed.PUT("/sitemap-settings", updateSitemapSettings)
		authed.GET("/sitemap-status", sitemapStatus)
		authed.POST("/sitemap-refresh", sitemapRefreshNow)
		authed.GET("/forum-status", forumStatus)
		authed.PUT("/forum-status", superAdminOnly, updateForumStatus)
		authed.GET("/forum-levels", forumLevels)
		authed.PUT("/forum-levels", updateForumLevels)
		authed.GET("/forum-tree", adminForumTree)
		authed.PUT("/forum-tree", updateForumTree)
		authed.POST("/forums", createForum)
		authed.DELETE("/forums/:fid", deleteForum)
		// 站长反馈列表：仅超级管理员可查看、标记已读与批量删除
		authed.GET("/guestbook/messages", superAdminOnly, guestbookcontroller.AdminGuestbookMessages)
		authed.PUT("/guestbook/read", superAdminOnly, guestbookcontroller.AdminGuestbookMarkRead)
		authed.DELETE("/guestbook/messages", superAdminOnly, guestbookcontroller.AdminGuestbookDelete)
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
	page, _ := strconv.ParseInt(c.Query("page"), 10, 64)
	limit, _ := strconv.ParseInt(c.Query("limit"), 10, 64)
	list, total, pageCount := adminmodel.ListUsers(strings.TrimSpace(c.Query("q")), page, limit)
	RET.Success(c, 0, map[string]interface{}{
		"list": list, "total": total, "page": page, "page_count": pageCount,
	}, nil)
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
	usermodel.InvalidateUserCard(uid)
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

// userCacheSettings 读取用户信息缓存配置。
func userCacheSettings(c *gin.Context) {
	RET.Success(c, 0, adminmodel.UserCacheSettings(), nil)
}

// updateUserCacheSettings 保存用户信息缓存时长；保存后立即刷新进程内 TTL 缓存。
func updateUserCacheSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	raw := adminBodyValue(c, body, SystemParamModel.UserCacheKeyTTL)
	ttl, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || !adminmodel.UpdateUserCacheSettings(ttl) {
		RET.Fail(c, 400, nil, "缓存时长需为 0~604800 秒（0=关闭缓存）")
		return
	}
	usermodel.RefreshUserCacheTTL()
	RET.Success(c, 0, adminmodel.UserCacheSettings(), "用户信息缓存设置已保存")
}

// rateLimitSettings 读取全局限流配置（按 IP / 按单账号）。
func rateLimitSettings(c *gin.Context) {
	RET.Success(c, 0, SystemParamModel.RateLimitSettings(), nil)
}

// updateRateLimitSettings 更新全局限流配置。
func updateRateLimitSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	enabled := adminBodyBool(adminBodyValue(c, body, "enabled"), SystemParamModel.RateLimitEnabled())
	ipRaw := strings.TrimSpace(adminBodyValue(c, body, "ip_per_minute"))
	ipPerMin := SystemParamModel.RateLimitIPPerMinute()
	if ipRaw != "" {
		n, err := strconv.Atoi(ipRaw)
		if err != nil {
			RET.Fail(c, 400, nil, "IP 限流需为 0~100000 的整数（0=不限制）")
			return
		}
		ipPerMin = n
	}
	uidRaw := strings.TrimSpace(adminBodyValue(c, body, "uid_per_minute"))
	uidPerMin := SystemParamModel.RateLimitUIDPerMinute()
	if uidRaw != "" {
		n, err := strconv.Atoi(uidRaw)
		if err != nil {
			RET.Fail(c, 400, nil, "单账号限流需为 0~100000 的整数（0=不限制）")
			return
		}
		uidPerMin = n
	}
	if !SystemParamModel.UpdateRateLimitSettings(enabled, ipPerMin, uidPerMin) {
		RET.Fail(c, 400, nil, "限流参数错误：每分钟上限需在 0~100000 之间")
		return
	}
	RET.Success(c, 0, SystemParamModel.RateLimitSettings(), "限流设置已保存")
}

// clearUserCache 递增缓存代际，一次性让全部用户卡片缓存失效。
func clearUserCache(c *gin.Context) {
	usermodel.ClearAllUserCards()
	RET.Success(c, 0, nil, "用户缓存已清空")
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
	// 来源板块：支持数组或逗号分隔字符串；不传则保持原值。
	sourceFids := SystemParamModel.DashboardSourceFids()
	if raw, ok := body[SystemParamModel.DashboardKeySourceFids]; ok && raw != nil {
		sourceFids = parseFidList(raw)
	}
	// 刷新间隔：不传则保持原值。
	refreshInterval := SystemParamModel.DashboardRefreshInterval()
	if raw, ok := body[SystemParamModel.DashboardKeyRefreshInterval]; ok && raw != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(raw))); err == nil {
			refreshInterval = n
		}
	}
	if !adminmodel.UpdateDashboardSettings(values, sourceFids, refreshInterval) {
		RET.Fail(c, 400, nil, "看板配置不合法：数量需为 1~50，刷新间隔需为 5~86400 秒")
		return
	}
	// 保存后异步刷新一次，让新条数/新间隔尽快生效；不阻塞请求，旧缓存期间照常展示。
	forummodel.ScheduleDashboardRefresh()
	RET.Success(c, 0, adminmodel.DashboardSettings(), "看板配置已保存")
}

// dashboardRefreshStatus 返回看板后台刷新的当前状态（间隔、上次刷新、距下次刷新）。
func dashboardRefreshStatus(c *gin.Context) {
	RET.Success(c, 0, forummodel.DashboardRefreshStatus(), nil)
}

// dashboardRefreshNow 立即同步重建一次看板缓存，用于后台手动干预。
func dashboardRefreshNow(c *gin.Context) {
	forummodel.RefreshDashboard()
	RET.Success(c, 0, forummodel.DashboardRefreshStatus(), "看板已立即刷新")
}

// parseFidList 兼容前端传数组（[1,2,3]）或字符串（"1,2,3"）两种形式。
func parseFidList(raw interface{}) []int64 {
	switch v := raw.(type) {
	case []interface{}:
		out := make([]int64, 0, len(v))
		for _, item := range v {
			if fid, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(item)), 10, 64); err == nil && fid > 0 {
				out = append(out, fid)
			}
		}
		return out
	}
	return SystemParamModel.ParseSourceFids(fmt.Sprint(raw))
}

func siteSettings(c *gin.Context) {
	RET.Success(c, 0, adminmodel.SiteSettings(), nil)
}

func collectorSettings(c *gin.Context) {
	RET.Success(c, 0, adminmodel.CollectorSettings(), nil)
}

func attachDomainSettings(c *gin.Context) {
	RET.Success(c, 0, adminmodel.AttachDomainSettings(), nil)
}

func updateAttachDomainSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	enabled := adminBodyBool(adminBodyValue(c, body, "enabled"), true)
	domain := adminBodyValue(c, body, "domain")
	if !adminmodel.UpdateAttachDomainSettings(enabled, domain) {
		RET.Fail(c, 400, nil, "附件域名格式错误：仅支持 http/https 域名，例如 https://attach.tuuz.cc")
		return
	}
	RET.Success(c, 0, adminmodel.AttachDomainSettings(), "附件域名配置已保存")
}

func attachLinkSettings(c *gin.Context) {
	RET.Success(c, 0, adminmodel.AttachLinkSettings(), nil)
}

func updateAttachLinkSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	raw := adminBodyValue(c, body, "temp_url_ttl")
	ttl, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || !adminmodel.UpdateAttachLinkSettings(ttl) {
		RET.Fail(c, 400, nil, "附件链接有效期需为 900~604800 秒（15 分钟~7 天）")
		return
	}
	RET.Success(c, 0, adminmodel.AttachLinkSettings(), "附件链接有效期已保存")
}

func sitemapSettings(c *gin.Context) {
	RET.Success(c, 0, forummodel.SitemapSettings(), nil)
}

func updateSitemapSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	ttl, err := strconv.Atoi(strings.TrimSpace(adminBodyValue(c, body, "cache_ttl")))
	if err != nil || !forummodel.ValidSitemapTTL(ttl) {
		RET.Fail(c, 400, nil, fmt.Sprintf("缓存时长需为 %d~%d 秒", forummodel.SitemapTTLMin, forummodel.SitemapTTLMax))
		return
	}
	// 单个子 sitemap 链接数：未传时保持原值。
	pageSize := forummodel.SitemapPageSize()
	if raw := strings.TrimSpace(adminBodyValue(c, body, "page_size")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || !forummodel.ValidSitemapPageSize(n) {
			RET.Fail(c, 400, nil, fmt.Sprintf("单个 Sitemap 链接数需为 %d~%d", forummodel.SitemapPageSizeMin, forummodel.SitemapPageSizeMax))
			return
		}
		pageSize = n
	}
	// 站点地址：未传时保持原值；传空字符串表示按请求域名自动生成。
	baseURL := forummodel.SitemapBaseURL()
	if v, ok := body["base_url"]; ok && v != nil {
		baseURL = fmt.Sprint(v)
	} else if v, exists := c.GetPostForm("base_url"); exists {
		baseURL = v
	} else if v, exists := c.GetQuery("base_url"); exists {
		baseURL = v
	}
	if !forummodel.UpdateSitemapSettings(ttl, baseURL, pageSize) {
		RET.Fail(c, 400, nil, "站点地址格式错误：仅支持 http/https 地址，例如 https://stb.tuuz.cc")
		return
	}
	RET.Success(c, 0, forummodel.SitemapSettings(), "Sitemap 设置已保存")
}

func sitemapStatus(c *gin.Context) {
	RET.Success(c, 0, forummodel.SitemapStatus(), nil)
}

func sitemapRefreshNow(c *gin.Context) {
	if !forummodel.RefreshSitemap() {
		RET.Fail(c, 500, nil, "Sitemap 生成失败，请检查数据库连接")
		return
	}
	RET.Success(c, 0, forummodel.SitemapStatus(), "Sitemap 已立即更新")
}

func updateCollectorSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	token := adminBodyValue(c, body, "token")
	clearToken := adminBodyBool(adminBodyValue(c, body, "clear_token"), false)
	enabled := adminBodyBool(adminBodyValue(c, body, "enabled"), adminmodel.CollectorSettings()["enabled"].(bool))
	if !adminmodel.UpdateCollectorSettings(token, clearToken, enabled) {
		RET.Fail(c, 400, nil, "采集器参数错误：令牌需 8~128 字符")
		return
	}
	RET.Success(c, 0, adminmodel.CollectorSettings(), "采集器配置已保存")
}

func updateSiteSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	// 未提交的字段沿用数据库原始参数值（不是 SiteSettings 现签后的 Logo 临时地址），
	// 支持只提交需要修改的字段；显式传空字符串仍可清空验证标签、页脚等配置。
	kv := SystemParamModel.Api_KV()
	name := siteSettingValue(c, body, kv, SystemParamModel.SiteKeyName)
	logo := siteSettingValue(c, body, kv, SystemParamModel.SiteKeyLogo)
	logoHash := siteSettingValue(c, body, kv, SystemParamModel.SiteKeyLogoHash)
	footer := siteSettingValue(c, body, kv, SystemParamModel.SiteKeyFooter)
	theme := siteSettingValue(c, body, kv, SystemParamModel.SiteKeyTheme)
	verifyMeta := siteSettingValue(c, body, kv, SystemParamModel.SiteKeyVerifyMeta)
	description := siteSettingValue(c, body, kv, SystemParamModel.SiteKeyDescription)
	if !adminmodel.UpdateSiteSettings(name, logo, logoHash, footer, theme, verifyMeta, description) {
		RET.Fail(c, 400, nil, "站点名称、SEO 描述、Logo、界面风格或搜索引擎验证标签参数错误")
		return
	}
	RET.Success(c, 0, adminmodel.SiteSettings(), "站点设置已保存")
}

// seoSettings 返回 SEO 专项配置，供后台「SEO 设置」面板回显。
func seoSettings(c *gin.Context) {
	RET.Success(c, 0, adminmodel.SEOSettings(), nil)
}

// seoParam 按 JSON body → 表单 → Query 顺序读取字段；未传时保持原值，兼容旧客户端。
func seoParam(c *gin.Context, body map[string]interface{}, key, fallback string) string {
	if v, ok := body[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	if v, exists := c.GetPostForm(key); exists {
		return v
	}
	if v, exists := c.GetQuery(key); exists {
		return v
	}
	return fallback
}

func updateSEOSettings(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	current := adminmodel.SEOSettings()
	get := func(key string) string {
		return seoParam(c, body, key, current[key])
	}
	if !adminmodel.UpdateSEOSettings(
		get(SystemParamModel.SeoKeySiteURL),
		get(SystemParamModel.SeoKeyLanguage),
		get(SystemParamModel.SeoKeyKeywords),
		get(SystemParamModel.SeoKeyTitleSeparator),
		get(SystemParamModel.SeoKeyDescSupplement),
		get(SystemParamModel.SeoKeyICP),
		get(SystemParamModel.SeoKeyRobotsExtra),
		get(SystemParamModel.SeoKeyForumTopicsLimit),
		get(SystemParamModel.SeoKeyThreadPostsLimit),
	) {
		RET.Fail(c, 400, nil, "SEO 设置参数错误：请检查站点地址、语言、标题分隔符、ICP、robots 规则或输出上限")
		return
	}
	RET.Success(c, 0, adminmodel.SEOSettings(), "SEO 设置已保存")
}

// forumStatus 论坛开闭状态与注册/登录开关，供后台面板回显。
func forumStatus(c *gin.Context) {
	out := map[string]interface{}{"closed": adminmodel.ForumClosed()}
	for k, v := range adminmodel.AuthSettings() {
		out[k] = v
	}
	RET.Success(c, 0, out, nil)
}

func updateForumStatus(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	raw := adminBodyValue(c, body, "closed")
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
	// 未传的开关保持原值，避免老客户端一次性覆盖成关闭。
	current := adminmodel.AuthSettings()
	registration := current["registration_enabled"].(bool)
	login := current["login_enabled"].(bool)
	if v := adminBodyValue(c, body, "registration_enabled"); v != "" {
		registration = adminBodyBool(v, registration)
	}
	if v := adminBodyValue(c, body, "login_enabled"); v != "" {
		login = adminBodyBool(v, login)
	}
	if !adminmodel.SetForumClosed(closed) || !adminmodel.UpdateAuthSettings(registration, login) {
		RET.Fail(c, 500, nil, "论坛状态保存失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{
		"closed":               closed,
		"registration_enabled": registration,
		"login_enabled":        login,
	}, "论坛状态已更新")
}

// forumLevels 后台读取全部版块的看帖/发帖/回帖等级门槛。
func forumLevels(c *gin.Context) {
	RET.Success(c, 0, map[string]interface{}{"list": forummodel.ForumLevelList()}, nil)
}

// updateForumLevels 管理员设置指定版块的看帖/发帖/回帖等级门槛。
func updateForumLevels(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	fid := adminInt(c, body, "fid")
	view := adminInt(c, body, "view_level")
	post := adminInt(c, body, "post_level")
	reply := adminInt(c, body, "reply_level")
	scope := adminInt(c, body, "view_scope")
	if fid <= 0 || view < 1 || view > forummodel.MaxForumLevel || post < 1 || post > forummodel.MaxForumLevel || reply < 1 || reply > forummodel.MaxForumLevel || scope < 0 || scope > 2 {
		RET.Fail(c, 400, nil, "fid 或等级参数错误")
		return
	}
	if err := forummodel.SetForumLevels(fid, view, post, reply); err != nil {
		RET.Fail(c, 500, nil, "保存失败")
		return
	}
	if err := forummodel.SetForumViewScope(fid, scope); err != nil {
		RET.Fail(c, 500, nil, "保存失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{
		"fid": fid, "view_scope": scope, "view_level": view, "post_level": post, "reply_level": reply,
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

func createForum(c *gin.Context) {
	var body map[string]interface{}
	if err := c.ShouldBindJSON(&body); err != nil {
		body = map[string]interface{}{}
	}
	gid := adminInt(c, body, "group_id")
	parent := adminInt(c, body, "parent_fid")
	if gid <= 0 {
		groups := forummodel.AdminForumTree()
		if len(groups) > 0 {
			gid, _ = forummodel.ToInt64Export(groups[0]["group_id"])
		}
	}
	name := strings.TrimSpace(adminParam(c, "name"))
	if name == "" {
		if v, ok := body["name"]; ok && v != nil {
			name = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	fid, err := forummodel.CreateForum(name, gid, parent)
	if err != nil {
		RET.Fail(c, 400, nil, err.Error())
		return
	}
	RET.Success(c, 0, map[string]interface{}{"fid": fid}, "版块已新增")
}

func deleteForum(c *gin.Context) {
	fid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil || fid <= 0 {
		RET.Fail(c, 400, nil, "版块参数错误")
		return
	}
	if err := forummodel.DeleteForum(fid); err != nil {
		RET.Fail(c, 400, nil, err.Error())
		return
	}
	RET.Success(c, 0, map[string]interface{}{"fid": fid}, "版块已删除")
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

// siteSettingValue 按 JSON body > 表单/查询参数 > 数据库原始参数值 的优先级读取站点设置字段。
// 仅提交部分字段时，未提交的字段保持数据库原值；body 中显式传 "" 仍可清空对应配置。
func siteSettingValue(c *gin.Context, body map[string]interface{}, kv map[string]string, key string) string {
	if v, ok := body[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	if v := adminParam(c, key); v != "" {
		return v
	}
	return kv[key]
}

func adminBodyValue(c *gin.Context, body map[string]interface{}, key string) string {
	if v, ok := body[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return adminParam(c, key)
}

func adminBodyBool(raw string, fallback bool) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	return raw == "1" || strings.EqualFold(raw, "true") || strings.EqualFold(raw, "on")
}

func limitOr(limit, fallback int64) int64 {
	if limit <= 0 || limit > 100 {
		return fallback
	}
	return limit
}
