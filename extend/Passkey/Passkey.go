package Passkey

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"main.go/config/app_conf"
	"main.go/extend/Cache"
)

const (
	sessionCachePrefix = "webauthn:ceremony:"
	sessionTTL         = 5 * time.Minute
)

var (
	ErrNotConfigured     = errors.New("通行密钥未配置")
	ErrInvalidSession    = errors.New("验证会话已过期或无效")
	ErrUnknownCredential = errors.New("credential not found")
	mu                   sync.Mutex
	instance             *webauthn.WebAuthn
	initErr              error
)

// Instance 返回按当前 RP 配置构造的 WebAuthn 实例（环境变量启动时确定，只需构造一次）。
func Instance() (*webauthn.WebAuthn, error) {
	mu.Lock()
	defer mu.Unlock()
	if instance != nil {
		return instance, nil
	}
	if initErr != nil {
		return nil, initErr
	}
	cfg := &webauthn.Config{
		RPID:          app_conf.WebAuthnRPID,
		RPDisplayName: app_conf.WebAuthnRPDisplayName,
		RPOrigins:     append([]string(nil), app_conf.WebAuthnRPOrigins...),
	}
	if len(app_conf.WebAuthnOpaqueOrigins) > 0 {
		cfg.RPOpaqueOrigins = append([]string(nil), app_conf.WebAuthnOpaqueOrigins...)
	}
	cfg.AuthenticatorSelection = protocol.AuthenticatorSelection{
		// 必须是可发现凭据（Passkey），才能免用户名直接登录。
		RequireResidentKey: protocol.ResidentKeyRequired(),
		ResidentKey:        protocol.ResidentKeyRequirementRequired,
		UserVerification:   protocol.VerificationRequired,
	}
	instance, initErr = webauthn.New(cfg)
	if initErr != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotConfigured, initErr)
	}
	return instance, nil
}

type ceremonySession struct {
	Purpose string               `json:"purpose"`
	UID     int64                `json:"uid,omitempty"`
	Data    webauthn.SessionData `json:"data"`
}

func newSessionToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func saveSession(s ceremonySession) (string, error) {
	token, err := newSessionToken()
	if err != nil {
		return "", err
	}
	Cache.SetJSON(sessionCachePrefix+token, s, sessionTTL)
	return token, nil
}

func uidFromWebAuthnID(id []byte) int64 {
	var uid int64
	if _, err := fmt.Sscanf(string(id), "bbs_uid:%d", &uid); err != nil {
		return 0
	}
	return uid
}

// consumeSession 取出并立即删除会话，保证挑战一次性使用、不可重放。
func consumeSession(token, purpose string) (ceremonySession, error) {
	var s ceremonySession
	token = strings.TrimSpace(token)
	if len(token) < 32 || len(token) > 128 {
		return s, ErrInvalidSession
	}
	key := sessionCachePrefix + token
	if !Cache.GetJSON(key, &s) {
		return s, ErrInvalidSession
	}
	Cache.Del(key)
	if s.Purpose != purpose || s.Data.Challenge == "" {
		return s, ErrInvalidSession
	}
	return s, nil
}

// BeginRegistration 生成添加通行密钥的 creationOptions 与一次性会话令牌。
func BeginRegistration(user webauthn.User) (*protocol.CredentialCreation, string, error) {
	w, err := Instance()
	if err != nil {
		return nil, "", err
	}
	options, session, err := w.BeginRegistration(user)
	if err != nil {
		return nil, "", err
	}
	// 注册时会话绑定 uid，防止中途替换用户。
	token, err := saveSession(ceremonySession{
		Purpose: "register",
		UID:     uidFromWebAuthnID(user.WebAuthnID()),
		Data:    *session,
	})
	if err != nil {
		return nil, "", err
	}
	return options, token, nil
}

// FinishRegistration 校验注册响应并生成凭据记录。
func FinishRegistration(user webauthn.User, token string, response json.RawMessage) (*webauthn.Credential, error) {
	s, err := consumeSession(token, "register")
	if err != nil {
		return nil, err
	}
	if uid := uidFromWebAuthnID(user.WebAuthnID()); uid != s.UID {
		return nil, ErrInvalidSession
	}
	w, err := Instance()
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return nil, err
	}
	return w.CreateCredential(user, s.Data, parsed)
}

// BeginDiscoverableLogin 生成免用户名的通行密钥登录挑战（不要求 Turnstile）。
func BeginDiscoverableLogin() (*protocol.CredentialAssertion, string, error) {
	w, err := Instance()
	if err != nil {
		return nil, "", err
	}
	options, session, err := w.BeginDiscoverableLogin()
	if err != nil {
		return nil, "", err
	}
	token, err := saveSession(ceremonySession{Purpose: "login", Data: *session})
	if err != nil {
		return nil, "", err
	}
	return options, token, nil
}

// FinishDiscoverableLogin 校验登录断言，返回凭据所属用户与使用的凭据。
func FinishDiscoverableLogin(token string, response json.RawMessage, handler webauthn.DiscoverableUserHandler) (webauthn.User, *webauthn.Credential, error) {
	s, err := consumeSession(token, "login")
	if err != nil {
		return nil, nil, err
	}
	w, err := Instance()
	if err != nil {
		return nil, nil, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return nil, nil, err
	}
	return w.ValidatePasskeyLogin(handler, s.Data, parsed)
}

// AppleAppSiteAssociation 返回 iOS/macOS 关联域文件；未配置 App ID 时返回空。
func AppleAppSiteAssociation() string {
	if len(app_conf.WebAuthnAppleAppIDs) == 0 {
		return ""
	}
	apps := make([]string, 0, len(app_conf.WebAuthnAppleAppIDs))
	for _, id := range app_conf.WebAuthnAppleAppIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			apps = append(apps, id)
		}
	}
	if len(apps) == 0 {
		return ""
	}
	buf, _ := json.Marshal(map[string]interface{}{
		"webcredentials": map[string]interface{}{"apps": apps},
	})
	return string(buf)
}

// AndroidAssetLinks 返回 Android Digital Asset Links 文件内容；未配置时返回空。
func AndroidAssetLinks() string {
	if app_conf.WebAuthnAndroidPackage == "" || len(app_conf.WebAuthnAndroidSHA256) == 0 {
		return ""
	}
	statements := make([]map[string]interface{}, 0, len(app_conf.WebAuthnAndroidSHA256))
	for _, fp := range app_conf.WebAuthnAndroidSHA256 {
		fp = strings.TrimSpace(fp)
		if fp == "" {
			continue
		}
		statements = append(statements, map[string]interface{}{
			"relation": []string{
				"delegate_permission/common.get_login_creds",
				"delegate_permission/common.handle_all_urls",
			},
			"target": map[string]interface{}{
				"namespace":          "android_app",
				"package_name":       app_conf.WebAuthnAndroidPackage,
				"sha256_cert_fingerprints": []string{fp},
			},
		})
	}
	if len(statements) == 0 {
		return ""
	}
	buf, _ := json.Marshal(statements)
	return string(buf)
}
