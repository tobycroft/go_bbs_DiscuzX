package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-webauthn/webauthn/webauthn"
	authcontroller "main.go/app/v1/auth/controller"
	usermodel "main.go/app/v1/user/model"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/TokenModel"
	"main.go/extend/Passkey"
)

// TestPasswordChangeRevokesPasskeyLoginSessions 验证改密后所有登录态（含使用通行密钥登录的会话）
// 全部失效；已绑定的通行密钥本身保留，用户可用新会话或密钥重新登录。
func TestPasswordChangeRevokesPasskeyLoginSessions(t *testing.T) {
	requireTestDB(t)
	usermodel.EnsurePasskeyTables()
	const oldPass = "old_pass_123"
	const newPass = "new_pass_456"
	m := createTestMember(t, oldPass)
	r := newSessionRouter()

	// 模拟密码登录与通行密钥登录各自签发的会话（共用 token 表）。
	webToken := issueTestToken(t, m.uid, authcontroller.LoginChannelWeb)
	passkeyToken := issueTestToken(t, m.uid, authcontroller.LoginChannelMobile)
	uidStr := strconv.FormatInt(m.uid, 10)
	for _, token := range []string{webToken, passkeyToken} {
		if len(TokenModel.Api_find(m.uid, token)) == 0 {
			t.Fatal("初始会话应有效")
		}
	}

	form := url.Values{"old_password": {oldPass}, "new_password": {newPass}}
	got := doRequest(r, http.MethodPut, "/v1/user/account/password", uidStr, webToken, form)
	if got.Code != 0 {
		t.Fatalf("改密应成功，实际 %+v", got)
	}
	for _, token := range []string{webToken, passkeyToken} {
		if resp := doRequest(r, http.MethodGet, "/v1/user/profile", uidStr, token, nil); resp.Code != -1 {
			t.Errorf("改密后会话应失效，实际 %+v", resp)
		}
	}
	if n := tokenCount(t, m.uid); n != 0 {
		t.Errorf("改密后 token 表应无残留，实际 %d", n)
	}
}

// TestPasskeyLoginOptionsSkipsTurnstile 验证通行密钥登录入口不弹出 Turnstile：
// 空表单即可拿到 WebAuthn 挑战，服务端不校验 turnstile_token。
func TestPasskeyLoginOptionsSkipsTurnstile(t *testing.T) {
	r := newSessionRouter()
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/passkey/login/options", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var body struct {
		Code int `json:"code"`
		Data struct {
			Session string          `json:"session"`
			Options json.RawMessage `json:"options"`
			RpID    string          `json:"rp_id"`
		} `json:"data"`
		Echo string `json:"echo"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v / %s", err, w.Body.String())
	}
	if body.Code != 0 {
		t.Fatalf("期望无需 Turnstile 直接获得挑战，实际 %+v", body)
	}
	if body.Data.Session == "" || !strings.Contains(string(body.Data.Options), "challenge") {
		t.Fatalf("挑战内容不完整: %+v", body.Data)
	}
	if _, _, err := Passkey.BeginDiscoverableLogin(); err != nil {
		t.Fatalf("WebAuthn 实例初始化失败: %v", err)
	}
}

// TestPasskeyLoginVerifyRejectsBadSession 验证伪造/缺失挑战被拒绝。
func TestPasskeyLoginVerifyRejectsBadSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	authcontroller.AuthController(r.Group("/v1/auth"))
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/passkey/login/verify",
		strings.NewReader(`{"session":"invalid","response":{"id":"abc"}}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var body retBody
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body.Code == 0 {
		t.Fatal("无效会话不应通过通行密钥验证")
	}
}

// TestPasskeyListAndDeleteReturnCredentialID 验证列表与删除接口下发 credential_id，
// 供客户端调用 WebAuthn Signal API 清理浏览器/系统凭据管理器中的失效密钥。
func TestPasskeyListAndDeleteReturnCredentialID(t *testing.T) {
	requireTestDB(t)
	usermodel.EnsurePasskeyTables()
	m := createTestMember(t, "pass_123456")
	t.Cleanup(func() { usermodel.DeletePasskeysByUID(m.uid) })

	cred := &webauthn.Credential{
		ID: []byte("zz_authtest_credential_" + strconv.FormatInt(m.uid, 10)),
		Authenticator: webauthn.Authenticator{
			SignCount: 1,
		},
	}
	id, err := usermodel.InsertPasskey(m.uid, "测试密钥", cred)
	if err != nil {
		t.Fatalf("插入测试密钥失败: %v", err)
	}
	wantID := usermodel.PasskeyCredentialID(m.uid, id)
	if wantID == "" {
		t.Fatal("应能查到新插入密钥的 credential_id")
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	authed := r.Group("/v1/user", BaseController.LoginedController())
	authed.GET("/passkeys", passkeys)
	authed.DELETE("/passkeys/:id", passkeyDelete)
	uidStr := strconv.FormatInt(m.uid, 10)
	token := issueTestToken(t, m.uid, authcontroller.LoginChannelWeb)

	listResp := doRequest(r, http.MethodGet, "/v1/user/passkeys", uidStr, token, nil)
	if listResp.Code != 0 {
		t.Fatalf("列表应成功，实际 %+v", listResp)
	}
	rawList, _ := json.Marshal(listResp.Data)
	if !strings.Contains(string(rawList), `"credential_id":"`+wantID+`"`) {
		t.Fatalf("列表应包含 credential_id，实际 %s", rawList)
	}

	delResp := doRequest(r, http.MethodDelete, "/v1/user/passkeys/"+strconv.FormatInt(id, 10), uidStr, token, nil)
	if delResp.Code != 0 {
		t.Fatalf("删除应成功，实际 %+v", delResp)
	}
	rawDel, _ := json.Marshal(delResp.Data)
	if !strings.Contains(string(rawDel), `"credential_id":"`+wantID+`"`) {
		t.Fatalf("删除响应应包含 credential_id，实际 %s", rawDel)
	}
}
