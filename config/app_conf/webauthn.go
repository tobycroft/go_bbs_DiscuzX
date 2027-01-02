package app_conf

import (
	"strings"

	"main.go/tuuz/ConfEnv"
)

// WebAuthn 通行密钥（MFA）配置。
// RP ID 必须是站点有效域名（不带协议与端口），且浏览器页面与该域名同源；
// 线上站点为 https://stboy.tuuz.fun，前端通过同域 /api 调用后端，因此 WebAuthn 可直接使用。
var (
	WebAuthnRPID           = strings.TrimSpace(ConfEnv.Or("", "WEBAUTHN_RP_ID"))
	WebAuthnRPDisplayName  = strings.TrimSpace(ConfEnv.Or("", "WEBAUTHN_RP_DISPLAY_NAME"))
	WebAuthnRPOrigins      = splitList(ConfEnv.Or("", "WEBAUTHN_RP_ORIGINS"))
	WebAuthnOpaqueOrigins  = splitList(ConfEnv.Or("", "WEBAUTHN_OPAQUE_ORIGINS"))
	WebAuthnAppleAppIDs    = splitList(ConfEnv.Or("", "WEBAUTHN_APPLE_APP_IDS"))
	WebAuthnAndroidPackage = strings.TrimSpace(ConfEnv.Or("", "WEBAUTHN_ANDROID_PACKAGE"))
	WebAuthnAndroidSHA256  = splitList(ConfEnv.Or("", "WEBAUTHN_ANDROID_SHA256_FINGERPRINTS"))
)

const DefaultWebAuthnRPID = "stboy.tuuz.fun"
const DefaultWebAuthnRPDisplayName = "DiscuzX 社区"

func init() {
	if WebAuthnRPID == "" {
		WebAuthnRPID = DefaultWebAuthnRPID
	}
	if WebAuthnRPDisplayName == "" {
		WebAuthnRPDisplayName = DefaultWebAuthnRPDisplayName
	}
	if len(WebAuthnRPOrigins) == 0 {
		// 线上正式域名 + 本地开发同源地址；生产部署可用 WEBAUTHN_RP_ORIGINS 精确收紧。
		WebAuthnRPOrigins = []string{
			"https://" + WebAuthnRPID,
			"http://localhost:5178",
			"http://127.0.0.1:5178",
		}
	}
}
