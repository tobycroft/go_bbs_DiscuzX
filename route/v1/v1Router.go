package v1

import (
	"github.com/gin-gonic/gin"
	admincontroller "main.go/app/v1/admin/controller"
	authcontroller "main.go/app/v1/auth/controller"
	chatcontroller "main.go/app/v1/chat/controller"
	collectorcontroller "main.go/app/v1/collector/controller"
	forumcontroller "main.go/app/v1/forum/controller"
	guestbookcontroller "main.go/app/v1/guestbook/controller"
	usercontroller "main.go/app/v1/user/controller"
)

// V1Router /v1 全部业务路由
func V1Router(route *gin.RouterGroup) {
	// 认证（公开）
	authcontroller.AuthController(route.Group("auth"))

	// 论坛（公开读 + 已读游标写入）
	forumcontroller.ForumController(route.Group("forum"))
	forumcontroller.ForumReadController(route.Group("forum"))
	forumcontroller.SearchController(route.Group("search"))
	// 站长留言板（公开提交，GIF 验证码防刷）
	guestbookcontroller.GuestbookController(route.Group("guestbook"))
	// 搜索引擎 Spider 专用 HTML 路由：/v1/spider/*，由 Nginx 按 UA 重写页面路径到此。
	forumcontroller.SpiderController(route)

	// 采集器批量写入（共享令牌鉴权）
	collectorcontroller.CollectorController(route.Group("collector"))

	// 主题（公开读 + 登录态写）
	forumcontroller.ThreadController(route.Group("thread"))
	forumcontroller.ThreadWriteController(route.Group("thread"))

	// 用户中心（内部区分公开/登录态）
	usercontroller.UserController(route.Group("user"))

	// 互动（登录态）
	usercontroller.InteractController(route.Group("interact"))

	// 聊天（登录态）
	chatcontroller.ChatController(route.Group("chat"))

	// 内容治理（管理员 / 超级版主 / 对应版主；独立于管理员角色分配接口）
	forumcontroller.ModerationController(route.Group("moderation"))

	// 管理后台（登录态 + 管理员）
	admincontroller.AdminController(route.Group("admin"))

	// 上传（登录态）
	usercontroller.UploadController(route.Group("upload"))
}
