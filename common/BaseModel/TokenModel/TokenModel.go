package TokenModel

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	"github.com/tobycroft/gorose-pro"
	"main.go/common/BaseModel/CommonModel"
	"main.go/config/app_conf"
	"main.go/extend/Cache"
	"main.go/tuuz"
	"main.go/tuuz/Log"
)

const table = "token"

// tokenCacheTTL 登录态校验缓存时长：只缓存“有效”结果，键为 SHA-256(uid+token)，
// 不在 Redis 里存原始 token；删除 token（登出/后台清理）时主动失效对应键。
// 外部直接改库删除 token 时最多延迟一个 TTL 生效，因此 TTL 取保守的 2 分钟。
const tokenCacheTTL = 120 * time.Second

func tokenCacheKey(uid, token string) string {
	sum := sha256.Sum256([]byte(uid + "\x00" + token))
	return "auth:token:" + hex.EncodeToString(sum[:])
}

// tokenField 把 uid/token 字段统一成字符串，兼容驱动返回 string / []byte / 数字类型。
func tokenField(v interface{}) string {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case string:
		return x
	default:
		return fmt.Sprint(v)
	}
}

func invalidateTokenKeys(uid interface{}, token interface{}) {
	Cache.Del(tokenCacheKey(tokenField(uid), tokenField(token)))
}

// invalidateTokensByWhere 删除前先查出 token 列表，再逐个失效校验缓存。
func invalidateTokensByWhere(where map[string]interface{}) {
	db := tuuz.Db().Table(table)
	db.Where(where)
	rows, err := db.Get()
	if err != nil {
		return
	}
	for _, row := range rows {
		Cache.Del(tokenCacheKey(tokenField(row["uid"]), tokenField(row["token"])))
	}
}

func Api_delete(uid interface{}) bool {
	where := map[string]interface{}{
		"uid": uid,
	}
	invalidateTokensByWhere(where)
	db := tuuz.Db().Table(table)
	db.Where(where)
	_, err := db.Delete()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return false
	} else {
		return true
	}
}

// Api_delete_token 仅删除该 UID 下的指定 token，避免影响其他登录会话。
func Api_delete_token(uid, token interface{}) bool {
	db := tuuz.Db().Table(table)
	where := map[string]interface{}{
		"uid":   uid,
		"token": token,
	}
	db.Where(where)
	_, err := db.Delete()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return false
	}
	invalidateTokenKeys(uid, token)
	return true
}

func Api_delete_byType(uid, Type interface{}) bool {
	where := map[string]interface{}{
		"uid":  uid,
		"type": Type,
	}
	invalidateTokensByWhere(where)
	db := tuuz.Db().Table(table)
	db.Where(where)
	_, err := db.Delete()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return false
	} else {
		return true
	}
}

func Api_insert(uid, token, Type interface{}) bool {
	db := tuuz.Db().Table(table)
	data := map[string]interface{}{
		"uid":      uid,
		"token":    token,
		"type":     Type,
		"dateline": time.Now().Format("2006-01-02 15:04:05"),
	}
	db.Data(data)
	_, err := db.Insert()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return false
	} else {
		return true
	}
}

// TokensByType 返回指定登录渠道（token.type）下的全部会话记录。
// 用于管理员按渠道单会话互斥：只检查同渠道令牌，不影响其他渠道的登录态。
func TokensByType(Type interface{}) []gorose.Data {
	db := tuuz.Db().Table(table)
	db.Where(map[string]interface{}{"type": Type})
	rows, err := db.Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	return rows
}

// isTokenExpired 按部署级 TokenTTL 判断会话是否过期。
func isTokenExpired(issuedAt int64) bool {
	ttl := int64(app_conf.TokenTTL / time.Second)
	return issuedAt <= 0 || time.Now().Unix()-issuedAt > ttl
}

// deleteExpiredToken 清理单条过期会话及其校验缓存。
func deleteExpiredToken(uid, token interface{}, cacheKey string) {
	db := tuuz.Db().Table(table)
	db.Where(map[string]interface{}{"uid": uid, "token": token})
	if _, err := db.Delete(); err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
	}
	if cacheKey != "" {
		Cache.Del(cacheKey)
	}
}

// CleanExpiredTokens 批量清理过期 token，并为历史未记录 dateline 的会话补齐签发时间。
func CleanExpiredTokens() {
	_, _ = CommonModel.RawExec("UPDATE " + table + " SET dateline = NOW() WHERE dateline IS NULL")
	_, _ = CommonModel.RawExec(
		"DELETE FROM "+table+" WHERE dateline < DATE_SUB(NOW(), INTERVAL ? SECOND)",
		int64(app_conf.TokenTTL/time.Second),
	)
}

// Api_find 校验 uid+token 并强制 TokenTTL 有效期；有效结果按哈希键缓存签发时间，
// 缓存命中时同样校验 TTL，登出/改密或过期后都会立即失效。
func Api_find(uid, token interface{}) gorose.Data {
	uidStr := tokenField(uid)
	tokenStr := tokenField(token)
	if uidStr == "" || tokenStr == "" || uidStr == "<nil>" || tokenStr == "<nil>" {
		return nil
	}
	key := tokenCacheKey(uidStr, tokenStr)
	if v, ok := Cache.GetString(key); ok {
		issuedAt, err := strconv.ParseInt(v, 10, 64)
		if err == nil && !isTokenExpired(issuedAt) {
			return gorose.Data{"uid": uid, "token": token}
		}
		Cache.Del(key)
	}
	rows, err := CommonModel.RawQuery(
		"SELECT uid, token, type, UNIX_TIMESTAMP(dateline) AS issued_at FROM "+table+
			" WHERE uid = ? AND token = ? LIMIT 1", uid, token)
	if err != nil || len(rows) == 0 {
		return nil
	}
	issuedAt, _ := strconv.ParseInt(tokenField(rows[0]["issued_at"]), 10, 64)
	if issuedAt <= 0 {
		// 历史 token 的 dateline 为 NULL（升级前未写）：按当前时间补齐，避免所有旧会话被强制登出。
		_, _ = CommonModel.RawExec(
			"UPDATE "+table+" SET dateline = NOW() WHERE uid = ? AND token = ? AND dateline IS NULL", uid, token)
		issuedAt = time.Now().Unix()
	}
	if isTokenExpired(issuedAt) {
		deleteExpiredToken(uid, token, key)
		return nil
	}
	Cache.SetString(key, strconv.FormatInt(issuedAt, 10), tokenCacheTTL)
	return gorose.Data(rows[0])
}

func Api_find_type(uid, token, Type interface{}) gorose.Data {
	rows, err := CommonModel.RawQuery(
		"SELECT uid, token, type, UNIX_TIMESTAMP(dateline) AS issued_at FROM "+table+
			" WHERE uid = ? AND token = ? AND type = ? LIMIT 1", uid, token, Type)
	if err != nil || len(rows) == 0 {
		return nil
	}
	issuedAt, _ := strconv.ParseInt(tokenField(rows[0]["issued_at"]), 10, 64)
	if issuedAt <= 0 {
		_, _ = CommonModel.RawExec(
			"UPDATE "+table+" SET dateline = NOW() WHERE uid = ? AND token = ? AND type = ? AND dateline IS NULL",
			uid, token, Type)
		issuedAt = time.Now().Unix()
	}
	if isTokenExpired(issuedAt) {
		return nil
	}
	return gorose.Data(rows[0])
}
