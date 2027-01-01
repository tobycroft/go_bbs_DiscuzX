package app_conf

import ConfEnv "main.go/tuuz/ConfEnv"

// DefaultTurnstileSiteKey 为公开的 Cloudflare Turnstile 站点密钥。
// 站点密钥本身不构成机密，可由 TURNSTILE_SITE_KEY 覆盖；私密密钥只从 TURNSTILE_SECRET_KEY 读取。
const DefaultTurnstileSiteKey = "0x4AAAAAAGkejroteDaumuaG"

var (
	TurnstileSiteKey = ConfEnv.Or("", "TURNSTILE_SITE_KEY")
	TurnstileSecret  = ConfEnv.Or("", "TURNSTILE_SECRET_KEY")
)

func init() {
	if TurnstileSiteKey == "" {
		TurnstileSiteKey = DefaultTurnstileSiteKey
	}
}
