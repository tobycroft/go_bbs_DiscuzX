package model

import (
	"time"

	"main.go/common/BaseModel/CommonModel"
)

// EnsureTables 幂等创建聊天消息表。
func EnsureTables() {
	_, _ = CommonModel.RawExec(`CREATE TABLE IF NOT EXISTS bbs_chat_message (
		id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
		from_uid BIGINT UNSIGNED NOT NULL,
		to_uid BIGINT UNSIGNED NOT NULL,
		content VARCHAR(2000) NOT NULL,
		is_read TINYINT NOT NULL DEFAULT 0,
		created_at DATETIME NOT NULL,
		PRIMARY KEY (id),
		KEY idx_pair_from (from_uid, to_uid, id),
		KEY idx_pair_to (to_uid, from_uid, id)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
}

// IsFriend 聊天只允许互为好友的用户。
func IsFriend(uid, peerUID int64) bool {
	if uid <= 0 || peerUID <= 0 || uid == peerUID {
		return false
	}
	v, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_friend WHERE uid = ? AND friend_uid = ?", uid, peerUID)
	if err != nil {
		return false
	}
	switch n := v.(type) {
	case int64:
		return n > 0
	case int:
		return n > 0
	case float64:
		return n > 0
	}
	return false
}

// SaveMessage 持久化消息并返回完整消息体。
func SaveMessage(fromUID, toUID int64, content string) map[string]interface{} {
	now := time.Now().Format("2006-01-02 15:04:05")
	n, err := CommonModel.RawExec("INSERT INTO bbs_chat_message (from_uid, to_uid, content, is_read, created_at) VALUES (?,?,?,0,?)", fromUID, toUID, content, now)
	if err != nil || n <= 0 {
		return nil
	}
	id, _ := CommonModel.RawQueryValue("SELECT LAST_INSERT_ID()")
	return map[string]interface{}{
		"id":         id,
		"from_uid":   fromUID,
		"to_uid":     toUID,
		"content":    content,
		"is_read":    0,
		"created_at": now,
	}
}

// History 查询两个好友之间的消息，beforeID=0 表示最新一页。
func History(uid, peerUID, beforeID, limit int64) []map[string]interface{} {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	where := "(from_uid = ? AND to_uid = ?) OR (from_uid = ? AND to_uid = ?)"
	args := []interface{}{uid, peerUID, peerUID, uid}
	if beforeID > 0 {
		where += " AND id < ?"
		args = append(args, beforeID)
	}
	args = append(args, limit)
	rows, err := CommonModel.RawQuery("SELECT id, from_uid, to_uid, content, is_read, created_at FROM bbs_chat_message WHERE "+where+" ORDER BY id DESC LIMIT ?", args...)
	if err != nil {
		return []map[string]interface{}{}
	}
	return rows
}

// MarkRead 标记对方发来的消息为已读。
func MarkRead(uid, peerUID int64) {
	_, _ = CommonModel.RawExec("UPDATE bbs_chat_message SET is_read = 1 WHERE from_uid = ? AND to_uid = ? AND is_read = 0", peerUID, uid)
}
