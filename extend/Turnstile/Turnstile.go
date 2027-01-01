package Turnstile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"main.go/config/app_conf"
	"main.go/tuuz/RET"
)

const (
	verifyEndpoint = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	// reuseTTL 允许短时间内复用已通过验证的 token，供搜索翻页使用；
	// Cloudflare 对同一 token 二次校验会返回 timeout-or-duplicate。
	reuseTTL      = 5 * time.Minute
	maxCachedKeys = 4096
)

// ErrNotConfigured 表示服务端未配置 TURNSTILE_SECRET_KEY。
var ErrNotConfigured = errors.New("Turnstile 私密密钥未配置")

// VerifyURL 可被单测替换为本地 mock 服务。
var VerifyURL = verifyEndpoint

// HTTPClient 可被单测替换。
var HTTPClient = &http.Client{Timeout: 8 * time.Second}

var (
	cacheMu sync.Mutex
	// verified 记录已通过 Cloudflare 校验的 token 摘要 → 过期时间。
	verified = make(map[string]time.Time)
)

// TokenFromRequest 按 Header → 表单/JSON 转换后的 PostForm → Query 顺序提取 turnstile token。
// 后端 JSONBodyToForm 中间件会将 JSON body 写入 PostForm。
func TokenFromRequest(c *gin.Context) string {
	if token := strings.TrimSpace(c.GetHeader("X-Turnstile-Token")); token != "" {
		return token
	}
	if token := strings.TrimSpace(c.PostForm("turnstile_token")); token != "" {
		return token
	}
	return strings.TrimSpace(c.Query("turnstile_token"))
}

// Reject 将校验错误转换为 RET 响应；配置缺失返回 500，其余返回 400。返回 true 表示已终止请求。
func Reject(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrNotConfigured) {
		RET.Fail(c, http.StatusInternalServerError, nil, "人机验证暂不可用，请稍后重试")
		return true
	}
	RET.Fail(c, http.StatusBadRequest, nil, err.Error())
	return true
}

// Verify 校验人机验证 token，允许在 reuseTTL 内复用已验证 token（用于搜索分页）。
func Verify(c *gin.Context, token string) error {
	return verify(token, clientIP(c), true)
}

// VerifyFresh 校验人机验证 token 且不允许复用缓存（用于登录/注册）。
func VerifyFresh(c *gin.Context, token string) error {
	return verify(token, clientIP(c), false)
}

func clientIP(c *gin.Context) string {
	if c == nil {
		return ""
	}
	return c.ClientIP()
}

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(app_conf.TurnstileSecret) + ":" + token))
	return hex.EncodeToString(sum[:])
}

func cached(key string) bool {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	exp, ok := verified[key]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(verified, key)
		return false
	}
	return true
}

func remember(key string) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	now := time.Now()
	if len(verified) >= maxCachedKeys {
		for k, exp := range verified {
			if now.After(exp) {
				delete(verified, k)
			}
		}
		if len(verified) >= maxCachedKeys {
			// 仍超限时随机淘汰一小批，避免无界增长。
			n := 0
			for k := range verified {
				delete(verified, k)
				n++
				if n >= 256 {
					break
				}
			}
		}
	}
	verified[key] = now.Add(reuseTTL)
}

func verify(token, remoteIP string, allowReuse bool) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("请完成人机验证")
	}
	secret := strings.TrimSpace(app_conf.TurnstileSecret)
	if secret == "" {
		return ErrNotConfigured
	}
	key := tokenKey(token)
	if allowReuse && cached(key) {
		return nil
	}

	form := url.Values{}
	form.Set("secret", secret)
	form.Set("response", token)
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequest(http.MethodPost, VerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("人机验证请求构造失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("人机验证服务不可用: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("人机验证响应读取失败: %w", err)
	}
	var result struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("人机验证响应解析失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK || !result.Success {
		for _, code := range result.ErrorCodes {
			if code == "timeout-or-duplicate" {
				return errors.New("人机验证已过期，请重新验证")
			}
		}
		return errors.New("人机验证失败，请重试")
	}
	remember(key)
	return nil
}
