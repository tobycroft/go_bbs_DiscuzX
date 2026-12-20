package controller

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	adminmodel "main.go/app/v1/admin/model"
	"main.go/app/v1/auth/model"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/ForumStatus"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/common/BaseModel/TokenModel"
	"main.go/config/app_conf"
	"main.go/extend/AossCaptcha"
	"main.go/tuuz/Calc"
	"main.go/tuuz/Input"
	"main.go/tuuz/RET"
)

func AuthController(route *gin.RouterGroup) {
	route.Use(BaseController.CorsController())

	route.Any("/captcha", captcha)
	route.POST("/register", register)
	route.POST("/login", login)
	route.POST("/logout", logout)
}

// captcha AOSS V3 逐帧单字符 GIF 验证码：{captcha_id, image(data URI)}
func captcha(c *gin.Context) {
	ident, image, err := AossCaptcha.Create()
	if err != nil {
		RET.Fail(c, 500, nil, "验证码生成失败: "+err.Error())
		return
	}
	RET.Success(c, 0, map[string]interface{}{
		"captcha_id": ident,
		"image":      image,
	}, nil)
}

// register 注册
func register(c *gin.Context) {
	if !SystemParamModel.RegistrationEnabled() {
		RET.Fail(c, 403, nil, "注册已关闭")
		return
	}
	username, ok := Input.Post("username", c, false)
	if !ok {
		return
	}
	password, ok := Input.Post("password", c, false)
	if !ok {
		return
	}
	ident := c.PostForm("captcha_id")
	code := c.PostForm("captcha_code")
	if err := AossCaptcha.Check(ident, code); err != nil {
		RET.Fail(c, 400, nil, "验证码错误")
		return
	}

	username = strings.TrimSpace(username)
	if len(username) < 3 || len(username) > 20 {
		RET.Fail(c, 400, nil, "用户名需要 3~20 个字符")
		return
	}
	if len(password) < 6 {
		RET.Fail(c, 400, nil, "密码至少 6 位")
		return
	}
	if model.Api_find_by_username(username) != nil {
		RET.Fail(c, 400, nil, "用户名已被占用")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		RET.Fail(c, 500, nil, "密码处理失败")
		return
	}
	uid := model.Api_insert(username, string(hash), "注册用户")
	if uid <= 0 {
		RET.Fail(c, 500, nil, "注册失败")
		return
	}
	model.CountInsert(uid)
	model.ProfileInsert(uid)
	token := issueToken(uid)
	RET.Success(c, 0, map[string]interface{}{
		"uid":   uid,
		"token": token,
	}, nil)
}

// login 登录
func login(c *gin.Context) {
	username, ok := Input.Post("username", c, false)
	if !ok {
		return
	}
	password, ok := Input.Post("password", c, false)
	if !ok {
		return
	}
	if !app_conf.TestMode {
		if err := AossCaptcha.Check(c.PostForm("captcha_id"), c.PostForm("captcha_code")); err != nil {
			RET.Fail(c, 400, nil, "验证码错误")
			return
		}
	}
	user := model.Api_find_by_username(strings.TrimSpace(username))
	if user == nil {
		RET.Fail(c, 400, nil, "用户名或密码错误")
		return
	}
	hash, _ := user["password_hash"].(string)
	if hash == "" {
		// 迁移老用户无密码：需要走认领流程（后续设计）
		RET.Fail(c, 403, nil, "该账号为历史导入账号，请先完成账号认领")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		RET.Fail(c, 400, nil, "用户名或密码错误")
		return
	}
	uid := user["uid"]
	uidInt, _ := strconv.ParseInt(fmt.Sprint(uid), 10, 64)
	if !SystemParamModel.LoginEnabled() && !adminmodel.IsAdmin(uidInt) {
		RET.Fail(c, 403, nil, "登录已关闭，仅管理员可登录")
		return
	}
	if ForumStatus.Closed() && !adminmodel.IsAdmin(uidInt) {
		RET.Fail(c, 403, nil, "论坛已关闭，仅管理员可登录")
		return
	}
	model.Api_update_lastvisit(uid)
	adminmodel.RecordLogin(uidInt, fmt.Sprint(user["username"]), c.ClientIP(), c.GetHeader("User-Agent"))
	token := issueToken(uid)
	RET.Success(c, 0, map[string]interface{}{
		"uid":   uid,
		"token": token,
		"profile": map[string]interface{}{
			"uid":        uid,
			"username":   user["username"],
			"group_name": user["group_name"],
			"credits":    user["credits"],
		},
	}, nil)
}

// logout 登出：仅删除当前已验证的 token，避免他人凭 UID 强制下线。
func logout(c *gin.Context) {
	uid := c.GetHeader("uid")
	token := c.GetHeader("token")
	if uid == "" || token == "" || len(TokenModel.Api_find(uid, token)) == 0 {
		RET.Fail(c, -1, "Auth_fail", "未登录")
		return
	}
	TokenModel.Api_delete_token(uid, token)
	RET.Success(c, 0, nil, "已退出")
}

// issueToken 签发登录令牌
func issueToken(uid interface{}) string {
	token := Calc.GenerateToken()
	if !TokenModel.Api_insert(uid, token, "app") {
		return ""
	}
	return token
}
