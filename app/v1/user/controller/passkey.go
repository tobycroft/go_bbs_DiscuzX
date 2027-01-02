package controller

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	authmodel "main.go/app/v1/auth/model"
	usermodel "main.go/app/v1/user/model"
	"main.go/config/app_conf"
	"main.go/extend/Passkey"
	"main.go/tuuz/RET"
)

type passkeyRegisterReq struct {
	Session  string          `json:"session"`
	Response json.RawMessage `json:"response"`
	Name     string          `json:"name"`
}

// passkeyUser 读取当前登录用户并构造 webauthn.User（含已有凭据，用于 excludeCredentials）。
func passkeyUser(uid int64) (usermodel.PasskeyUser, bool) {
	u := authmodel.Api_find(uid)
	if u == nil {
		return usermodel.PasskeyUser{}, false
	}
	name := strconv.FormatInt(uid, 10)
	if raw, ok := u["username"].(string); ok && raw != "" {
		name = raw
	}
	return usermodel.LoadPasskeyUser(uid, name, name), true
}

// passkeys 列出当前账号已绑定的通行密钥（不返回任何公钥或私钥材料）。
func passkeys(c *gin.Context) {
	uid := headerUid(c)
	RET.Success(c, 0, map[string]interface{}{
		"list":  usermodel.PasskeyRows(uid),
		"rp_id": app_conf.WebAuthnRPID,
	}, nil)
}

// passkeyRegisterOptions 生成添加密钥的 WebAuthn creationOptions。
func passkeyRegisterOptions(c *gin.Context) {
	uid := headerUid(c)
	user, ok := passkeyUser(uid)
	if !ok {
		RET.Fail(c, 404, nil, "用户不存在")
		return
	}
	options, session, err := Passkey.BeginRegistration(user)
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

// passkeyRegister 校验并完成密钥绑定；同一账号可绑定多个密钥。
func passkeyRegister(c *gin.Context) {
	uid := headerUid(c)
	var req passkeyRegisterReq
	if err := c.ShouldBindJSON(&req); err != nil {
		RET.Fail(c, 400, nil, "请求格式错误")
		return
	}
	if len(req.Response) == 0 {
		RET.Fail(c, 400, nil, "缺少通行密钥响应")
		return
	}
	user, ok := passkeyUser(uid)
	if !ok {
		RET.Fail(c, 404, nil, "用户不存在")
		return
	}
	cred, err := Passkey.FinishRegistration(user, req.Session, req.Response)
	if err != nil {
		RET.Fail(c, 400, nil, "通行密钥验证失败")
		return
	}
	if _, _, _, found := usermodel.PasskeyByCredentialID(cred.ID); found {
		RET.Fail(c, 400, nil, "该密钥已绑定")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "通行密钥 " + strconv.FormatInt(int64(len(user.Credentials))+1, 10)
	}
	id, err := usermodel.InsertPasskey(uid, name, cred)
	if err != nil {
		RET.Fail(c, 500, nil, "保存密钥失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{
		"id":   id,
		"name": name,
		"list": usermodel.PasskeyRows(uid),
	}, "密钥已添加")
}

// passkeyDelete 删除当前账号的指定密钥。
func passkeyDelete(c *gin.Context) {
	uid := headerUid(c)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		RET.Fail(c, 400, nil, "id 参数错误")
		return
	}
	// 删除前先取 credential_id，供客户端调用 WebAuthn Signal API 清理本地残留密钥。
	credentialID := usermodel.PasskeyCredentialID(uid, id)
	if !usermodel.DeletePasskey(uid, id) {
		RET.Fail(c, 404, nil, "密钥不存在")
		return
	}
	RET.Success(c, 0, map[string]interface{}{
		"credential_id": credentialID,
		"list":          usermodel.PasskeyRows(uid),
	}, "密钥已删除")
}
