package model

import "main.go/common/BaseModel/CommonModel"

// EnsureTables 创建个人中心新增表。项目此前没有迁移框架，路由初始化时幂等建表。
func EnsureTables() {
	_, _ = CommonModel.RawExec(`CREATE TABLE IF NOT EXISTS bbs_user_history (
		uid BIGINT UNSIGNED NOT NULL,
		tid BIGINT UNSIGNED NOT NULL,
		dateline DATETIME NOT NULL,
		PRIMARY KEY (uid, tid),
		KEY idx_uid_dateline (uid, dateline)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
	_, _ = CommonModel.RawExec(`CREATE TABLE IF NOT EXISTS bbs_user_privacy (
		uid BIGINT UNSIGNED NOT NULL PRIMARY KEY,
		allow_search TINYINT NOT NULL DEFAULT 1,
		allow_friend TINYINT NOT NULL DEFAULT 1,
		show_online TINYINT NOT NULL DEFAULT 1,
		history_enabled TINYINT NOT NULL DEFAULT 1,
		updated_at DATETIME NOT NULL,
		KEY idx_allow_search (allow_search)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
}

// RecordHistory 记录浏览历史；用户关闭历史记录时跳过。
func RecordHistory(uid, tid int64) {
	if uid <= 0 || tid <= 0 {
		return
	}
	rows, err := CommonModel.RawQuery("SELECT history_enabled FROM bbs_user_privacy WHERE uid = ?", uid)
	if err == nil && len(rows) > 0 {
		if enabled, ok := rows[0]["history_enabled"].(int64); ok && enabled == 0 {
			return
		}
	}
	_, _ = CommonModel.RawExec(`INSERT INTO bbs_user_history (uid, tid, dateline) VALUES (?,?,NOW())
		ON DUPLICATE KEY UPDATE dateline = NOW()`, uid, tid)
}

// HistoryList 游标分页浏览历史。
func HistoryList(uid, beforeTid, limit int64) []map[string]interface{} {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var rows []map[string]interface{}
	var err error
	if beforeTid > 0 {
		rows, err = CommonModel.RawQuery(`SELECT h.tid, h.dateline, t.fid, t.title, t.author_name
			FROM bbs_user_history h LEFT JOIN bbs_thread t ON t.tid = h.tid
			WHERE h.uid = ? AND h.tid < ? ORDER BY h.tid DESC LIMIT ?`, uid, beforeTid, limit)
	} else {
		rows, err = CommonModel.RawQuery(`SELECT h.tid, h.dateline, t.fid, t.title, t.author_name
			FROM bbs_user_history h LEFT JOIN bbs_thread t ON t.tid = h.tid
			WHERE h.uid = ? ORDER BY h.tid DESC LIMIT ?`, uid, limit)
	}
	if err != nil {
		return []map[string]interface{}{}
	}
	return rows
}

// GetPrivacy 读取隐私设置，缺失时返回默认值。
func GetPrivacy(uid int64) map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT allow_search, allow_friend, show_online, history_enabled FROM bbs_user_privacy WHERE uid = ?", uid)
	if err == nil && len(rows) > 0 {
		return rows[0]
	}
	return map[string]interface{}{
		"allow_search":    1,
		"allow_friend":    1,
		"show_online":     1,
		"history_enabled": 1,
	}
}

// UpdatePrivacy 更新隐私设置，首次设置时自动插入。
func UpdatePrivacy(uid int64, data map[string]interface{}) bool {
	if len(data) == 0 {
		return true
	}
	cols := []string{"uid"}
	vals := []interface{}{uid}
	updates := make([]string, 0, len(data))
	for _, key := range []string{"allow_search", "allow_friend", "show_online", "history_enabled"} {
		v, ok := data[key]
		if !ok {
			continue
		}
		cols = append(cols, key)
		vals = append(vals, v)
		updates = append(updates, key+" = VALUES("+key+")")
	}
	if len(cols) == 1 {
		return true
	}
	placeholders := ""
	for i := range cols {
		if i > 0 {
			placeholders += ","
		}
		placeholders += "?"
	}
	sql := "INSERT INTO bbs_user_privacy (" + joinStrings(cols, ",") + ") VALUES (" + placeholders + ") ON DUPLICATE KEY UPDATE " + joinStrings(updates, ",") + ", updated_at = NOW()"
	_, err := CommonModel.RawExec(sql, vals...)
	return err == nil
}

// AllowFriend 目标用户是否允许接收好友申请。
func AllowFriend(uid int64) bool {
	rows, err := CommonModel.RawQuery("SELECT allow_friend FROM bbs_user_privacy WHERE uid = ?", uid)
	if err != nil || len(rows) == 0 {
		return true
	}
	v, ok := rows[0]["allow_friend"].(int64)
	return !ok || v != 0
}

func joinStrings(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}
