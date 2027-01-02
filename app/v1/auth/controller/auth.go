package controller

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	adminmodel "main.go/app/v1/admin/model"
	"main.go/app/v1/auth/model"
	"main.go/common/BaseModel/ForumStatus"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/common/BaseModel/TokenModel"
	"main.go/config/app_conf"
	"main.go/extend/AossCaptcha"
	"main.go/extend/Turnstile"
	"main.go/tuuz/Input"
	"main.go/tuuz/RET"
)

const (
	// 登录渠道：token.type 区分 PC 控制台与手机端控制台，实现按渠道单管理员在线。
	LoginChannelWeb    = "web"
	LoginChannelMobile = "mobile"
)

// adminLoginMu 串行化进程内的管理员登录互斥，避免并发登录同时通过检查。
var adminLoginMu sync.Mutex

// normalizeLoginChannel 将登录端归一为 web / mobile 两个独立渠道。
// 未传 client 时默认 web，保持现有 PC 前端行为不变；历史 token.type="app" 仍可由 Api_find 正常校验。
func normalizeLoginChannel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mobile", "app", "ios", "android", "flutter":
		return LoginChannelMobile
	default:
		return LoginChannelWeb
	}
}

type loginSession struct {
	uid   int64
	token string
}

type loginSessionStore interface {
	byChannel(channel string) []loginSession
	delete(uid int64, token string) bool
}

type dbLoginSessionStore struct{}

func (dbLoginSessionStore) byChannel(channel string) []loginSession {
	rows := TokenModel.TokensByType(channel)
	out := make([]loginSession, 0, len(rows))
	for _, row := range rows {
		uid, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(row["uid"])), 10, 64)
		if err != nil || uid <= 0 {
			continue
		}
		token := fmt.Sprint(row["token"])
		if token == "" {
			continue
		}
		out = append(out, loginSession{uid: uid, token: token})
	}
	return out
}

func (dbLoginSessionStore) delete(uid int64, token string) bool {
	return TokenModel.Api_delete_token(uid, token)
}

// revokeChannelAdminSessions 清理指定渠道内所有管理员会话（含同一管理员的旧令牌）。
// 普通用户会话与其他渠道令牌一律不动：PC 与手机端各自只允许一个管理员在线，但互不踢下线。
func revokeChannelAdminSessions(store loginSessionStore, channel string, isAdmin func(int64) bool) []loginSession {
	roleCache := make(map[int64]bool)
	revoked := make([]loginSession, 0)
	for _, session := range store.byChannel(channel) {
		admin, ok := roleCache[session.uid]
		if !ok {
			admin = isAdmin(session.uid)
			roleCache[session.uid] = admin
		}
		if !admin {
			continue
		}
		if store.delete(session.uid, session.token) {
			revoked = append(revoked, session)
		}
	}
	return revoked
}

func AuthController(route *gin.RouterGroup) {
	route.Any("/captcha", captcha)
	route.GET("/turnstile/sitekey", turnstileSiteKey)
	route.GET("/turnstile/challenge", turnstileChallenge)
	route.POST("/register", register)
	route.POST("/login", login)
	route.POST("/logout", logout)
	// 通行密钥（MFA）登录：免 Turnstile，走 WebAuthn 挑战-签名。
	route.POST("/passkey/login/options", passkeyLoginOptions)
	route.POST("/passkey/login/verify", passkeyLoginVerify)
}

// turnstileSiteKey 返回公开的 Turnstile 站点密钥，供 Web/APP 动态渲染控件。
func turnstileSiteKey(c *gin.Context) {
	RET.Success(c, 0, map[string]interface{}{
		"sitekey": app_conf.TurnstileSiteKey,
	}, nil)
}

var turnstileChallengeTmpl = template.Must(template.New("turnstile_challenge").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1">
<title>人机验证</title>
<style>
html,body{margin:0;height:100%;background:transparent;color:#888;font:13px system-ui;display:flex;align-items:center;justify-content:center;overflow:hidden}
#widget{transform:scale(.92);transform-origin:center}
</style>
<script src="https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit" async defer></script>
</head>
<body>
<div id="widget"></div>
<script>
(function(){
  var sitekey = {{.SiteKey}};
  var theme = {{.Theme}};
  function emit(token){ try{ if(window.TurnstileBridge){window.TurnstileBridge.postMessage(token||'');} }catch(e){} }
  function mount(){
    if(!window.turnstile || !window.turnstile.render){ setTimeout(mount,120); return; }
    window.turnstile.render('#widget', {
      sitekey: sitekey,
      theme: theme,
      callback: emit,
      'expired-callback': function(){ emit(''); },
      'error-callback': function(){ emit(''); }
    });
  }
  mount();
})();
</script>
</body>
</html>`))

// turnstileChallenge 供手机端 WebView 加载的可嵌入 Turnstile 挑战页。
// 由本站域名托管，避免 WebView 用 about:blank / data URI 时被 Cloudflare 判为第三方上下文。
func turnstileChallenge(c *gin.Context) {
	theme := c.Query("theme")
	if theme != "light" && theme != "dark" {
		theme = "auto"
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	_ = turnstileChallengeTmpl.Execute(c.Writer, map[string]interface{}{
		"SiteKey": app_conf.TurnstileSiteKey,
		"Theme":   theme,
	})
}

// captcha AOSS V3 逐帧单字符 GIF 验证码（仅站长留言板继续使用）：{captcha_id, image(data URI)}
func captcha(c *gin.Context) {
	ident, image, err := AossCaptcha.Create()
	if err != nil {
		RET.Fail(c, 500, nil, "验证码生成失败")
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
	if Turnstile.Reject(c, Turnstile.VerifyFresh(c, Turnstile.TokenFromRequest(c))) {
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
	channel := normalizeLoginChannel(c.PostForm("client"))
	token := issueToken(uid, channel)
	RET.Success(c, 0, map[string]interface{}{
		"uid":     uid,
		"token":   token,
		"channel": channel,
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
	if Turnstile.Reject(c, Turnstile.VerifyFresh(c, Turnstile.TokenFromRequest(c))) {
		return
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
	channel := normalizeLoginChannel(c.PostForm("client"))
	// 管理员登录按渠道单会话互斥：PC 端只与 PC 端互斥，手机端只与手机端互斥。
	// 在签发新令牌之前执行，避免把本次新登录一并踢掉。
	if adminmodel.IsAdmin(uidInt) {
		adminLoginMu.Lock()
		revokeChannelAdminSessions(dbLoginSessionStore{}, channel, adminmodel.IsAdmin)
		adminLoginMu.Unlock()
	}
	model.Api_update_lastvisit(uid)
	adminmodel.RecordLogin(uidInt, fmt.Sprint(user["username"]), c.ClientIP(), c.GetHeader("User-Agent"))
	token := issueToken(uid, channel)
	RET.Success(c, 0, map[string]interface{}{
		"uid":     uid,
		"token":   token,
		"channel": channel,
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

// issueToken 按登录渠道签发登录令牌（crypto/rand 256 bit，避免可预测的 MD5 时间戳令牌）。
func issueToken(uid interface{}, channel string) string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	token := hex.EncodeToString(buf)
	if !TokenModel.Api_insert(uid, token, channel) {
		return ""
	}
	return token
}
