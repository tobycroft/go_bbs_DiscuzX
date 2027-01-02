package model

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-webauthn/webauthn/webauthn"
	"main.go/common/BaseModel/CommonModel"
	"main.go/tuuz/database"
)

const passkeyTable = "bbs_user_passkey"

// EnsurePasskeyTables 幂等创建通行密钥表（复用个人中心既有建表方式，不引入迁移框架）。
func EnsurePasskeyTables() {
	if database.Database == nil {
		return
	}
	_, _ = CommonModel.RawExec(`CREATE TABLE IF NOT EXISTS bbs_user_passkey (
		id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
		uid BIGINT UNSIGNED NOT NULL,
		credential_id VARCHAR(512) NOT NULL,
		credential_json TEXT NOT NULL,
		name VARCHAR(64) NOT NULL DEFAULT '',
		sign_count BIGINT UNSIGNED NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL,
		last_used_at DATETIME NULL,
		UNIQUE KEY uk_credential_id (credential_id),
		KEY idx_uid (uid)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
}

// PasskeyUser 实现 webauthn.User，userHandle 使用稳定的 uid 编码（不暴露用户名）。
type PasskeyUser struct {
	UID         int64
	Name        string
	DisplayName string
	Credentials []webauthn.Credential
}

func (u PasskeyUser) WebAuthnID() []byte {
	return []byte("bbs_uid:" + strconv.FormatInt(u.UID, 10))
}

func (u PasskeyUser) WebAuthnName() string { return u.Name }

func (u PasskeyUser) WebAuthnDisplayName() string { return u.DisplayName }

func (u PasskeyUser) WebAuthnCredentials() []webauthn.Credential { return u.Credentials }

// LoadPasskeyUser 读取用户及其全部已注册通行密钥。
func LoadPasskeyUser(uid int64, name, displayName string) PasskeyUser {
	return PasskeyUser{
		UID:         uid,
		Name:        name,
		DisplayName: displayName,
		Credentials: PasskeyCredentials(uid),
	}
}

func credentialIDString(id []byte) string {
	return base64.RawURLEncoding.EncodeToString(id)
}

// PasskeyCredentials 解析用户全部 credential_json（损坏记录跳过，不影响其余密钥）。
func PasskeyCredentials(uid int64) []webauthn.Credential {
	rows, err := CommonModel.RawQuery("SELECT credential_json FROM "+passkeyTable+" WHERE uid = ? ORDER BY id ASC", uid)
	if err != nil {
		return nil
	}
	out := make([]webauthn.Credential, 0, len(rows))
	for _, row := range rows {
		raw, _ := row["credential_json"].(string)
		var cred webauthn.Credential
		if raw == "" || json.Unmarshal([]byte(raw), &cred) != nil || len(cred.ID) == 0 {
			continue
		}
		out = append(out, cred)
	}
	return out
}

// PasskeyByCredentialID 按凭据 ID 反查所属用户，供 discoverable（无用户名）登录使用。
// 返回 rowID、uid 与完整凭据；凭据不存在时 ok=false。
func PasskeyByCredentialID(id []byte) (rowID int64, uid int64, cred webauthn.Credential, ok bool) {
	key := credentialIDString(id)
	rows, err := CommonModel.RawQuery(
		"SELECT id, uid, credential_json FROM "+passkeyTable+" WHERE credential_id = ? LIMIT 1", key)
	if err != nil || len(rows) == 0 {
		return 0, 0, cred, false
	}
	rowID = toInt64Value(rows[0]["id"])
	uid = toInt64Value(rows[0]["uid"])
	raw, _ := rows[0]["credential_json"].(string)
	if raw == "" || json.Unmarshal([]byte(raw), &cred) != nil || len(cred.ID) == 0 {
		return 0, 0, webauthn.Credential{}, false
	}
	return rowID, uid, cred, true
}

// PasskeyRows 返回前端可展示的密钥列表（不含公钥/私钥材料）。
// credential_id 仅作凭据标识符，供删除后调用 WebAuthn Signal API 清理本地残留。
func PasskeyRows(uid int64) []map[string]interface{} {
	rows, err := CommonModel.RawQuery(
		"SELECT id, credential_id, name, sign_count, created_at, last_used_at FROM "+passkeyTable+" WHERE uid = ? ORDER BY id DESC", uid)
	if err != nil {
		return []map[string]interface{}{}
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]interface{}{
			"id":            row["id"],
			"credential_id": row["credential_id"],
			"name":          row["name"],
			"created_at":    row["created_at"],
			"last_used_at":  row["last_used_at"],
			"sign_count":    row["sign_count"],
		})
	}
	return out
}

// PasskeyCredentialID 按 uid+id 查询凭据标识符，供删除接口返回给客户端做 Signal API 清理。
func PasskeyCredentialID(uid, id int64) string {
	if uid <= 0 || id <= 0 {
		return ""
	}
	rows, err := CommonModel.RawQuery(
		"SELECT credential_id FROM "+passkeyTable+" WHERE uid = ? AND id = ? LIMIT 1", uid, id)
	if err != nil || len(rows) == 0 {
		return ""
	}
	s, _ := rows[0]["credential_id"].(string)
	return s
}

// InsertPasskey 保存新注册的通行密钥；名称为空时按序号生成默认名。
func InsertPasskey(uid int64, name string, cred *webauthn.Credential) (int64, error) {
	if cred == nil || len(cred.ID) == 0 {
		return 0, fmt.Errorf("invalid credential")
	}
	buf, err := json.Marshal(cred)
	if err != nil {
		return 0, err
	}
	name = strings.TrimSpace(name)
	if len([]rune(name)) > 64 {
		name = string([]rune(name)[:64])
	}
	return CommonModel.RawInsert(
		"INSERT INTO "+passkeyTable+" (uid, credential_id, credential_json, name, sign_count, created_at) VALUES (?, ?, ?, ?, ?, NOW())",
		uid, credentialIDString(cred.ID), string(buf), name, cred.Authenticator.SignCount)
}

// UpdatePasskeyUsage 登录验签成功后回写 signCount 与最近使用时间。
func UpdatePasskeyUsage(cred *webauthn.Credential) {
	if cred == nil || len(cred.ID) == 0 {
		return
	}
	buf, err := json.Marshal(cred)
	if err != nil {
		return
	}
	_, _ = CommonModel.RawExec(
		"UPDATE "+passkeyTable+" SET credential_json = ?, sign_count = ?, last_used_at = NOW() WHERE credential_id = ?",
		string(buf), cred.Authenticator.SignCount, credentialIDString(cred.ID))
}

// DeletePasskey 仅按 uid+id 删除自己的密钥。
func DeletePasskey(uid, id int64) bool {
	if uid <= 0 || id <= 0 {
		return false
	}
	affected, err := CommonModel.RawExec("DELETE FROM "+passkeyTable+" WHERE uid = ? AND id = ?", uid, id)
	return err == nil && affected > 0
}

// DeletePasskeysByUID 删除用户全部通行密钥（测试清理或管理员强制重置时使用）。
func DeletePasskeysByUID(uid int64) {
	_, _ = CommonModel.RawExec("DELETE FROM "+passkeyTable+" WHERE uid = ?", uid)
}

func toInt64Value(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}
