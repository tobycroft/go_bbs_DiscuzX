package controller

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	authcontroller "main.go/app/v1/auth/controller"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/TokenModel"
)

// 这些测试验证两条登录态需求：
//  1. 同一普通账号可以在多个设备/渠道同时登录，登录不互斥；
//  2. 任一客户端修改密码后，该账号全部 token（登录凭据）立即失效。
//
// 运行需要 DB_* 环境变量（先 source .env 再 go test）；未提供时自动跳过。
// 测试只创建带 zz_authtest_ 前缀的临时账号，并在 t.Cleanup 中清理所有痕迹，
// 不会修改任何真实用户密码或系统开关。

func requireTestDB(t *testing.T) {
	t.Helper()
	if os.Getenv("DB_HOST") == "" || os.Getenv("DB_NAME") == "" {
		t.Skip("未提供 DB_* 环境变量，跳过数据库集成测试")
	}
}

type testMember struct {
	uid      int64
	username string
	password string
}

func createTestMember(t *testing.T, password string) testMember {
	t.Helper()
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("生成测试用户名失败: %v", err)
	}
	username := "zz_authtest_" + hex.EncodeToString(buf)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("生成测试密码哈希失败: %v", err)
	}
	if _, err := CommonModel.RawExec(
		"INSERT INTO bbs_member (username, password_hash, group_name, credits, email, salt, status, regdate, lastvisit, created_at, updated_at) VALUES (?, ?, '注册用户', 0, '', '', 0, NOW(), NOW(), NOW(), NOW())",
		username, string(hash)); err != nil {
		t.Fatalf("插入测试用户失败: %v", err)
	}
	v, err := CommonModel.RawQueryValue("SELECT uid FROM bbs_member WHERE username = ?", username)
	if err != nil {
		t.Fatalf("查询测试用户 uid 失败: %v", err)
	}
	uid, err := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	if err != nil || uid <= 0 {
		t.Fatalf("测试用户 uid 非法: %v", v)
	}
	_, _ = CommonModel.RawExec("INSERT INTO bbs_member_count (uid) VALUES (?)", uid)
	_, _ = CommonModel.RawExec("INSERT INTO bbs_member_profile (uid) VALUES (?)", uid)

	t.Cleanup(func() {
		TokenModel.Api_delete(uid)
		_, _ = CommonModel.RawExec("DELETE FROM bbs_member_count WHERE uid = ?", uid)
		_, _ = CommonModel.RawExec("DELETE FROM bbs_member_profile WHERE uid = ?", uid)
		_, _ = CommonModel.RawExec("DELETE FROM bbs_login_log WHERE uid = ?", uid)
		_, _ = CommonModel.RawExec("DELETE FROM bbs_member WHERE uid = ?", uid)
	})
	return testMember{uid: uid, username: username, password: password}
}

func issueTestToken(t *testing.T, uid int64, channel string) string {
	t.Helper()
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("生成测试 token 失败: %v", err)
	}
	token := hex.EncodeToString(buf)
	if !TokenModel.Api_insert(uid, token, channel) {
		t.Fatalf("写入测试 token 失败")
	}
	return token
}

func tokenCount(t *testing.T, uid int64) int {
	t.Helper()
	v, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM token WHERE uid = ?", uid)
	if err != nil {
		t.Fatalf("统计 token 失败: %v", err)
	}
	n, _ := strconv.Atoi(fmt.Sprint(v))
	return n
}

// newSessionRouter 仅挂载鉴权中间件与被测的登录态接口，避免触发建表 DDL 或系统开关。
func newSessionRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	v1 := r.Group("/v1")
	authcontroller.AuthController(v1.Group("auth"))
	authed := v1.Group("user", BaseController.LoginedController())
	authed.GET("/profile", profile)
	authed.PUT("/account/password", updatePassword)
	return r
}

type retBody struct {
	Code int         `json:"code"`
	Data interface{} `json:"data"`
	Echo string      `json:"echo"`
}

func doRequest(r http.Handler, method, path, uid, token string, form url.Values) retBody {
	var body *strings.Reader
	if form == nil {
		body = strings.NewReader("")
	} else {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if uid != "" {
		req.Header.Set("uid", uid)
	}
	if token != "" {
		req.Header.Set("token", token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out retBody
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

// TestMultipleSessionsCoexistForOrdinaryUser 验证同一普通账号可以在多个设备/渠道同时登录，
// 新登录不会踢掉已有会话；单点登出也只影响当前 token。
func TestMultipleSessionsCoexistForOrdinaryUser(t *testing.T) {
	requireTestDB(t)
	m := createTestMember(t, "old_pass_123")
	r := newSessionRouter()

	webA := issueTestToken(t, m.uid, authcontroller.LoginChannelWeb)
	mobileB := issueTestToken(t, m.uid, authcontroller.LoginChannelMobile)
	webC := issueTestToken(t, m.uid, authcontroller.LoginChannelWeb)

	uidStr := strconv.FormatInt(m.uid, 10)
	sessions := []struct {
		name  string
		token string
	}{
		{"PC-A", webA},
		{"手机-B", mobileB},
		{"PC-C", webC},
	}
	for _, s := range sessions {
		// 先查一次，确保 token 校验缓存被写入，后续新登录不应使其失效。
		if len(TokenModel.Api_find(m.uid, s.token)) == 0 {
			t.Fatalf("%s 会话初始校验失败", s.name)
		}
		if got := doRequest(r, http.MethodGet, "/v1/user/profile", uidStr, s.token, nil); got.Code != 0 {
			t.Fatalf("%s 会话访问 profile 应成功，实际 %+v", s.name, got)
		}
	}
	if n := tokenCount(t, m.uid); n != 3 {
		t.Fatalf("期望同时存在 3 个登录会话，实际 %d", n)
	}

	// 单点登出只删除当前 token，其他设备保持在线。
	if got := doRequest(r, http.MethodPost, "/v1/auth/logout", uidStr, webA, nil); got.Code != 0 {
		t.Fatalf("PC-A 登出应成功，实际 %+v", got)
	}
	if got := doRequest(r, http.MethodGet, "/v1/user/profile", uidStr, webA, nil); got.Code != -1 {
		t.Fatalf("PC-A 登出后应失效，实际 %+v", got)
	}
	for _, s := range sessions[1:] {
		if got := doRequest(r, http.MethodGet, "/v1/user/profile", uidStr, s.token, nil); got.Code != 0 {
			t.Fatalf("%s 不应受 PC-A 登出影响，实际 %+v", s.name, got)
		}
	}
}

// TestPasswordChangeRevokesAllClientSessions 验证问题 1：任一客户端改密后，
// 同一账号所有设备的 token 立即失效（含校验缓存），且旧密码无法再登录。
func TestPasswordChangeRevokesAllClientSessions(t *testing.T) {
	requireTestDB(t)
	const oldPass = "old_pass_123"
	const newPass = "new_pass_456"
	m := createTestMember(t, oldPass)
	r := newSessionRouter()

	webA := issueTestToken(t, m.uid, authcontroller.LoginChannelWeb)
	mobileB := issueTestToken(t, m.uid, authcontroller.LoginChannelMobile)
	webC := issueTestToken(t, m.uid, authcontroller.LoginChannelWeb)
	uidStr := strconv.FormatInt(m.uid, 10)
	allTokens := []string{webA, mobileB, webC}

	// 预热 token 校验缓存，确保改密后失效不是依赖 2 分钟 TTL 自然过期。
	for _, token := range allTokens {
		if len(TokenModel.Api_find(m.uid, token)) == 0 {
			t.Fatalf("改密前 token 应有效")
		}
	}

	form := url.Values{"old_password": {oldPass}, "new_password": {newPass}}
	got := doRequest(r, http.MethodPut, "/v1/user/account/password", uidStr, webA, form)
	if got.Code != 0 {
		t.Fatalf("PC-A 修改密码应成功，实际 %+v", got)
	}

	for i, token := range allTokens {
		name := []string{"发起改密的 PC-A", "其他设备 手机-B", "其他设备 PC-C"}[i]
		if resp := doRequest(r, http.MethodGet, "/v1/user/profile", uidStr, token, nil); resp.Code != -1 || resp.Echo != "未登录" {
			t.Errorf("%s 在改密后应立即被踢下线，实际 %+v", name, resp)
		}
		if row := TokenModel.Api_find(m.uid, token); len(row) > 0 {
			t.Errorf("%s 的 token 校验缓存/记录仍有效: %+v", name, row)
		}
	}
	if n := tokenCount(t, m.uid); n != 0 {
		t.Errorf("改密后 token 表应无残留，实际 %d 条", n)
	}

	rows, err := CommonModel.RawQuery("SELECT password_hash FROM bbs_member WHERE uid = ?", m.uid)
	if err != nil || len(rows) == 0 {
		t.Fatalf("读取改密后哈希失败: %v", err)
	}
	newHash := fmt.Sprint(rows[0]["password_hash"])
	if bcrypt.CompareHashAndPassword([]byte(newHash), []byte(newPass)) != nil {
		t.Error("新密码未生效")
	}
	if bcrypt.CompareHashAndPassword([]byte(newHash), []byte(oldPass)) == nil {
		t.Error("旧密码仍可匹配")
	}
}
