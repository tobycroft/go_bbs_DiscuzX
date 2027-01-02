package controller

import (
	"errors"
	"fmt"
	"testing"

	"github.com/go-webauthn/webauthn/protocol"
	"main.go/extend/Passkey"
)

// TestPasskeyLoginFailureCode 验证 4101 仅在服务端明确查不到凭据时返回，
// 供客户端调用 WebAuthn Signal API 清理本地残留；其他失败一律按普通验证失败处理。
func TestPasskeyLoginFailureCode(t *testing.T) {
	// go-webauthn 会把 DiscoverableUserHandler 的错误包装进 protocol.Error，
	// 这里验证 errors.Is 能穿透包装识别「凭据不存在」。
	wrapped := protocol.ErrBadRequest.
		WithDetails("Failed to lookup Client-side Discoverable Credential").
		WithError(Passkey.ErrUnknownCredential)
	if got := passkeyLoginFailureCode(wrapped, true); got != passkeyCodeUnknownCredential {
		t.Fatalf("凭据不存在应返回 %d，实际 %d", passkeyCodeUnknownCredential, got)
	}
	if got := passkeyLoginFailureCode(Passkey.ErrUnknownCredential, true); got != passkeyCodeUnknownCredential {
		t.Fatalf("哨兵错误应返回 %d，实际 %d", passkeyCodeUnknownCredential, got)
	}
	if got := passkeyLoginFailureCode(errors.New("signature invalid"), true); got != 400 {
		t.Fatalf("签名错误不应触发 Signal API 清理，实际 %d", got)
	}
	if got := passkeyLoginFailureCode(fmt.Errorf("wrapped: %w", Passkey.ErrUnknownCredential), false); got != 400 {
		t.Fatalf("未标记 credentialMissing 不应返回 4101，实际 %d", got)
	}
	if got := passkeyLoginFailureCode(nil, false); got != 400 {
		t.Fatalf("无错误不应返回 4101，实际 %d", got)
	}
}
