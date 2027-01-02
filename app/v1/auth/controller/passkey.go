package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-webauthn/webauthn/webauthn"
	adminmodel "main.go/app/v1/admin/model"
	"main.go/app/v1/auth/model"
	usermodel "main.go/app/v1/user/model"
	"main.go/common/BaseModel/ForumStatus"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/config/app_conf"
	"main.go/extend/Passkey"
	"main.go/tuuz/RET"
)

type passkeyLoginOptionsReq struct {
	Client string `json:"client"`
}

type passkeyLoginVerifyReq struct {
	Session  string          `json:"session"`
	Response json.RawMessage `json:"response"`
	Client   string          `json:"client"`
}

// passkeyCodeUnknownCredential 表示服务端已不存在该凭据（被删除、重置或数据库迁移等）。
// 客户端仅在收到此码时调用 WebAuthn Signal API 清理本地残留密钥，避免误删有效密钥。
const passkeyCodeUnknownCredential = 4101

// passkeyLoginFailureCode 只在服务端明确按 credential_id 查不到凭据时返回专用码，
// 避免把签名错误、用户 handle 不匹配、账号禁用等误判成「可删本地密钥」。
func passkeyLoginFailureCode(err error, credentialMissing bool) int {
	if credentialMissing && errors.Is(err, Passkey.ErrUnknownCredential) {
		return passkeyCodeUnknownCredential
	}
	return 400
}

// passkeyLoginOptions 生成 discoverable（免用户名）通行密钥挑战；不要求 Turnstile。
func passkeyLoginOptions(c *gin.Context) {
	options, session, err := Passkey.BeginDiscoverableLogin()
	if err != nil {
		RET.Fail(c, 500, nil, "通行密钥暂不可用")
		return
	}
	RET.Success(c, 0, map[string]interface{}{
		"session": session,
		"options": options,
		"rp_id":   app_conf.WebAuthnRPID,
	}, nil)
}

// passkeyLoginVerify 校验通行密钥签名并签发与密码登录完全相同的 token。
// 这里刻意不走 Turnstile：WebAuthn 挑战-签名具备抗钓鱼与抗自动化能力。
func passkeyLoginVerify(c *gin.Context) {
	var req passkeyLoginVerifyReq
	if err := c.ShouldBindJSON(&req); err != nil {
		RET.Fail(c, 400, nil, "请求格式错误")
		return
	}
	if len(req.Response) == 0 {
		RET.Fail(c, 400, nil, "缺少通行密钥响应")
		return
	}
	credentialMissing := false
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		_, credUID, _, found := usermodel.PasskeyByCredentialID(rawID)
		if !found {
			credentialMissing = true
			return nil, Passkey.ErrUnknownCredential
		}
		uid, err := uidFromHandle(userHandle)
		if err != nil || uid != credUID {
			return nil, fmt.Errorf("invalid user handle")
		}
		u := model.Api_find(uid)
		if u == nil {
			return nil, fmt.Errorf("用户不存在")
		}
		name := fmt.Sprint(u["username"])
		return usermodel.LoadPasskeyUser(uid, name, name), nil
	}
	user, cred, err := Passkey.FinishDiscoverableLogin(req.Session, req.Response, handler)
	if err != nil {
		if passkeyLoginFailureCode(err, credentialMissing) == passkeyCodeUnknownCredential {
			RET.Fail(c, passkeyCodeUnknownCredential, nil, "该通行密钥已在服务端失效，请改用密码登录")
			return
		}
		RET.Fail(c, 400, nil, "通行密钥验证失败")
		return
	}
	pu, ok := user.(usermodel.PasskeyUser)
	if !ok || pu.UID <= 0 {
		RET.Fail(c, 400, nil, "通行密钥验证失败")
		return
	}
	uidInt := pu.UID
	u := model.Api_find(uidInt)
	if u == nil {
		RET.Fail(c, 404, nil, "用户不存在")
		return
	}
	if !SystemParamModel.LoginEnabled() && !adminmodel.IsAdmin(uidInt) {
		RET.Fail(c, 403, nil, "登录已关闭，仅管理员可登录")
		return
	}
	if ForumStatus.Closed() && !adminmodel.IsAdmin(uidInt) {
		RET.Fail(c, 403, nil, "论坛已关闭，仅管理员可登录")
		return
	}
	// 与密码登录一致：管理员按渠道单会话互斥，在签发新令牌之前执行。
	channel := normalizeLoginChannel(req.Client)
	if adminmodel.IsAdmin(uidInt) {
		adminLoginMu.Lock()
		revokeChannelAdminSessions(dbLoginSessionStore{}, channel, adminmodel.IsAdmin)
		adminLoginMu.Unlock()
	}
	model.Api_update_lastvisit(u["uid"])
	adminmodel.RecordLogin(uidInt, fmt.Sprint(u["username"]), c.ClientIP(), c.GetHeader("User-Agent"))
	token := issueToken(u["uid"], channel)
	usermodel.UpdatePasskeyUsage(cred)
	RET.Success(c, 0, map[string]interface{}{
		"uid":     u["uid"],
		"token":   token,
		"channel": channel,
		"profile": map[string]interface{}{
			"uid":        u["uid"],
			"username":   u["username"],
			"group_name": u["group_name"],
			"credits":    u["credits"],
		},
	}, nil)
}

func uidFromHandle(handle []byte) (int64, error) {
	s := strings.TrimSpace(string(handle))
	if !strings.HasPrefix(s, "bbs_uid:") {
		return 0, fmt.Errorf("invalid user handle")
	}
	uid, err := strconv.ParseInt(strings.TrimPrefix(s, "bbs_uid:"), 10, 64)
	if err != nil || uid <= 0 {
		return 0, fmt.Errorf("invalid user handle")
	}
	return uid, nil
}
