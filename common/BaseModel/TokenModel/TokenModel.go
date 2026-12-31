package TokenModel

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/tobycroft/gorose-pro"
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
		"uid":   uid,
		"token": token,
		"type":  Type,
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

// Api_find 校验 uid+token；有效结果按哈希键缓存，避免每个接口请求都查一次 token 表。
func Api_find(uid, token interface{}) gorose.Data {
	uidStr := tokenField(uid)
	tokenStr := tokenField(token)
	if uidStr == "" || tokenStr == "" || uidStr == "<nil>" || tokenStr == "<nil>" {
		return nil
	}
	key := tokenCacheKey(uidStr, tokenStr)
	if v, ok := Cache.GetString(key); ok && v == "1" {
		return gorose.Data{"uid": uid, "token": token}
	}
	db := tuuz.Db().Table(table)
	where := map[string]interface{}{
		"uid":   uid,
		"token": token,
	}
	db.Where(where)
	ret, err := db.First()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	if len(ret) > 0 {
		Cache.SetString(key, "1", tokenCacheTTL)
	}
	return ret
}

func Api_find_type(uid, token, Type interface{}) gorose.Data {
	db := tuuz.Db().Table(table)
	where := map[string]interface{}{
		"uid":   uid,
		"token": token,
		"type":  Type,
	}
	db.Where(where)
	ret, err := db.First()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	} else {
		return ret
	}
}
