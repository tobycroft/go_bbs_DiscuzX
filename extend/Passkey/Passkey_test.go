package Passkey

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/webauthn"
	"main.go/app/v1/user/model"
	"main.go/config/app_conf"
)

type virtualPasskey struct {
	key         *ecdsa.PrivateKey
	credID      []byte
	signCount   uint32
	userHandle  []byte
	rpIDHash    [32]byte
	origin      string
}

func newVirtualPasskey(t *testing.T, rpID, origin string, userHandle []byte) *virtualPasskey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	credID := make([]byte, 32)
	if _, err := rand.Read(credID); err != nil {
		t.Fatal(err)
	}
	return &virtualPasskey{
		key:        key,
		credID:     credID,
		signCount:  1,
		userHandle: userHandle,
		rpIDHash:   sha256.Sum256([]byte(rpID)),
		origin:     origin,
	}
}

func (v *virtualPasskey) clientData(typ, challenge string) []byte {
	raw, _ := json.Marshal(map[string]interface{}{
		"type":        typ,
		"challenge":   challenge,
		"origin":      v.origin,
		"crossOrigin": false,
	})
	return raw
}

func b64u(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (v *virtualPasskey) creationResponse(challenge string) json.RawMessage {
	// flags: UP(0x01) | UV(0x04) | BE(0x08) | BS(0x10) | AT(0x40) = 0x5D
	flags := byte(0x5D)
	authData := make([]byte, 0, 32+1+4+16+2+len(v.credID)+128)
	authData = append(authData, v.rpIDHash[:]...)
	authData = append(authData, flags, byte(v.signCount>>24), byte(v.signCount>>16), byte(v.signCount>>8), byte(v.signCount))
	authData = append(authData, make([]byte, 16)...) // AAGUID
	authData = append(authData, byte(len(v.credID)>>8), byte(len(v.credID)))
	authData = append(authData, v.credID...)
	coseKey := map[int]interface{}{
		1:  2,   // kty: EC2
		3:  -7,  // alg: ES256
		-1: 1,   // crv: P-256
		-2: v.key.PublicKey.X.FillBytes(make([]byte, 32)),
		-3: v.key.PublicKey.Y.FillBytes(make([]byte, 32)),
	}
	keyCBOR, _ := cbor.Marshal(coseKey)
	authData = append(authData, keyCBOR...)
	attObj, _ := cbor.Marshal(map[string]interface{}{
		"fmt":      "none",
		"authData": authData,
		"attStmt":  map[string]interface{}{},
	})
	clientData := v.clientData("webauthn.create", challenge)
	out, _ := json.Marshal(map[string]interface{}{
		"id":       b64u(v.credID),
		"rawId":    b64u(v.credID),
		"type":     "public-key",
		"response": map[string]interface{}{
			"clientDataJSON":    b64u(clientData),
			"attestationObject": b64u(attObj),
			"transports":        []string{"internal"},
		},
		"clientExtensionResults": map[string]interface{}{},
	})
	return out
}

func (v *virtualPasskey) assertionResponse(challenge string) json.RawMessage {
	v.signCount++
	// flags: UP(0x01) | UV(0x04) | BE(0x08) | BS(0x10)
	authData := make([]byte, 0, 37)
	authData = append(authData, v.rpIDHash[:]...)
	authData = append(authData, 0x1D, byte(v.signCount>>24), byte(v.signCount>>16), byte(v.signCount>>8), byte(v.signCount))
	clientData := v.clientData("webauthn.get", challenge)
	clientHash := sha256.Sum256(clientData)
	signed := append(append([]byte(nil), authData...), clientHash[:]...)
	digest := sha256.Sum256(signed)
	r, s, err := ecdsa.Sign(rand.Reader, v.key, digest[:])
	if err != nil {
		panic(err)
	}
	sig, err := asn1MarshalECDSA(r, s)
	if err != nil {
		panic(err)
	}
	out, _ := json.Marshal(map[string]interface{}{
		"id":       b64u(v.credID),
		"rawId":    b64u(v.credID),
		"type":     "public-key",
		"response": map[string]interface{}{
			"clientDataJSON":    b64u(clientData),
			"authenticatorData": b64u(authData),
			"signature":         b64u(sig),
			"userHandle":        b64u(v.userHandle),
		},
		"clientExtensionResults": map[string]interface{}{},
	})
	return out
}

func asn1MarshalECDSA(r, s *big.Int) ([]byte, error) {
	return asn1.Marshal(struct{ R, S *big.Int }{r, s})
}

func TestPasskeyRegistrationAndDiscoverableLogin(t *testing.T) {
	user := model.PasskeyUser{UID: 4242, Name: "alice", DisplayName: "alice"}
	v := newVirtualPasskey(t, "stboy.tuuz.fun", "https://stboy.tuuz.fun", user.WebAuthnID())

	options, session, err := BeginRegistration(user)
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	if options.Response.RelyingParty.ID != "stboy.tuuz.fun" {
		t.Fatalf("rp.id=%q", options.Response.RelyingParty.ID)
	}
	if options.Response.User.ID == nil || options.Response.User.ID == "" {
		t.Fatal("缺少 user.id")
	}
	cred, err := FinishRegistration(user, session, v.creationResponse(b64u(options.Response.Challenge)))
	if err != nil {
		t.Fatalf("FinishRegistration: %v", err)
	}
	if string(cred.ID) != string(v.credID) {
		t.Fatal("凭据 ID 不匹配")
	}
	if cred.Authenticator.SignCount != 1 {
		t.Fatalf("signCount=%d", cred.Authenticator.SignCount)
	}

	// 挑战一次性：重放同一会话必须失败。
	if _, err := FinishRegistration(user, session, v.creationResponse(b64u(options.Response.Challenge))); err == nil {
		t.Fatal("重复消费同一注册会话应失败")
	}

	loginOptions, loginSession, err := BeginDiscoverableLogin()
	if err != nil {
		t.Fatalf("BeginDiscoverableLogin: %v", err)
	}
	if len(loginOptions.Response.AllowedCredentials) != 0 {
		t.Fatal("discoverable 登录不应带 allowCredentials")
	}
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		if string(userHandle) != string(user.WebAuthnID()) {
			return nil, ErrInvalidSession
		}
		return model.PasskeyUser{UID: 4242, Name: "alice", DisplayName: "alice", Credentials: []webauthn.Credential{*cred}}, nil
	}
	gotUser, gotCred, err := FinishDiscoverableLogin(loginSession, v.assertionResponse(b64u(loginOptions.Response.Challenge)), handler)
	if err != nil {
		t.Fatalf("FinishDiscoverableLogin: %v", err)
	}
	if gotUser.WebAuthnID()[len("bbs_uid:"):] == nil || gotUser.(model.PasskeyUser).UID != 4242 {
		t.Fatalf("登录用户不正确: %+v", gotUser)
	}
	if gotCred.Authenticator.SignCount != 2 {
		t.Fatalf("登录后 signCount=%d", gotCred.Authenticator.SignCount)
	}
	if _, _, err := FinishDiscoverableLogin(loginSession, v.assertionResponse(b64u(loginOptions.Response.Challenge)), handler); err == nil {
		t.Fatal("重复消费同一登录会话应失败")
	}
}

func TestOpaqueOriginConfigAndWellKnown(t *testing.T) {
	if !strings.Contains(strings.Join(app_conf.WebAuthnRPOrigins, ","), "https://stboy.tuuz.fun") {
		t.Fatal("默认 RP origins 缺少正式站点")
	}
	if AppleAppSiteAssociation() != "" || AndroidAssetLinks() != "" {
		t.Fatal("未配置原生 App 时 .well-known 应为空")
	}
}
