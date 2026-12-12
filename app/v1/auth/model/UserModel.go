package model

import (
	"time"

	"main.go/tuuz"
	"main.go/tuuz/Log"
)

const table = "bbs_member"

// Api_find_by_username 用户名查用户（登录/注册查重）
func Api_find_by_username(username interface{}) map[string]interface{} {
	db := tuuz.Db().Table(table)
	db.Where(map[string]interface{}{"username": username})
	ret, err := db.First()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	return ret
}

// Api_find uid 查用户
func Api_find(uid interface{}) map[string]interface{} {
	db := tuuz.Db().Table(table)
	db.Where(map[string]interface{}{"uid": uid})
	ret, err := db.First()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	return ret
}

// Api_insert 注册新用户（uid 从 300 万自增）
func Api_insert(username, passwordHash, groupName interface{}) int64 {
	db := tuuz.Db().Table(table)
	now := time.Now().Format("2006-01-02 15:04:05")
	data := map[string]interface{}{
		"username":      username,
		"password_hash": passwordHash,
		"group_name":    groupName,
		"credits":       0,
		"regdate":       now,
		"lastvisit":     now,
		"created_at":    now,
		"updated_at":    now,
	}
	db.Data(data)
	uid, err := db.InsertGetId()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return 0
	}
	return uid
}

// Api_update_lastvisit 更新最近访问
func Api_update_lastvisit(uid interface{}) bool {
	db := tuuz.Db().Table(table)
	db.Where(map[string]interface{}{"uid": uid})
	now := time.Now().Format("2006-01-02 15:04:05")
	db.Data(map[string]interface{}{"lastvisit": now, "updated_at": now})
	_, err := db.Update()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return false
	}
	return true
}

const countTable = "bbs_member_count"

// CountInsert 注册时初始化计数行
func CountInsert(uid interface{}) bool {
	db := tuuz.Db().Table(countTable)
	db.Data(map[string]interface{}{"uid": uid})
	_, err := db.Insert()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return false
	}
	return true
}

const profileTable = "bbs_member_profile"

// ProfileInsert 注册时初始化资料行
func ProfileInsert(uid interface{}) bool {
	db := tuuz.Db().Table(profileTable)
	db.Data(map[string]interface{}{"uid": uid})
	_, err := db.Insert()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return false
	}
	return true
}

// ProfileFind 查资料
func ProfileFind(uid interface{}) map[string]interface{} {
	db := tuuz.Db().Table(profileTable)
	db.Where(map[string]interface{}{"uid": uid})
	ret, err := db.First()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	return ret
}

// ProfileUpdate 更新资料
func ProfileUpdate(uid interface{}, data map[string]interface{}) bool {
	db := tuuz.Db().Table(profileTable)
	db.Where(map[string]interface{}{"uid": uid})
	data["updated_at"] = time.Now().Format("2006-01-02 15:04:05")
	db.Data(data)
	_, err := db.Update()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return false
	}
	return true
}
