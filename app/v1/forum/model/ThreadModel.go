package model

import (
	"errors"
	"strings"
	"time"

	"main.go/common/BaseModel/CommonModel"
	"main.go/tuuz"
	"main.go/tuuz/Log"
	"main.go/tuuz/database"
)

const threadTable = "bbs_thread"
const threadFieldTable = "bbs_threadfield"
const postTable = "bbs_post"
const postFieldTable = "bbs_postfield"
const attachTable = "bbs_attachment"

// ---------- 主题列表（游标分页，禁深 OFFSET） ----------

// Api_list_by_forum 版块主题列表：cursor 为上一页最后一条的 (排序字段值, tid)
func Api_list_by_forum(fids []interface{}, cursorField string, cursorValue interface{}, lastTid, typeid int64, digestOnly bool, order string, limit int) []map[string]interface{} {
	if len(fids) == 0 {
		return []map[string]interface{}{}
	}
	switch order {
	case "views", "replies", "dateline":
	default:
		order = "lastpost"
	}
	placeholders := make([]string, len(fids))
	args := make([]interface{}, 0, len(fids)+6)
	for i, fid := range fids {
		placeholders[i] = "?"
		args = append(args, fid)
	}
	// _lastpost_unix 用数据库时区换算，供入参已读时间比较（调用方读完会删除，不下发给前端）。
	sql := "SELECT *, UNIX_TIMESTAMP(COALESCE(lastpost, dateline)) AS _lastpost_unix FROM " + threadTable + " WHERE fid IN (" + strings.Join(placeholders, ",") + ")"
	if typeid > 0 {
		sql += " AND typeid = ?"
		args = append(args, typeid)
	}
	if digestOnly {
		sql += " AND digest > 0"
	}
	if cursorField == order && cursorValue != nil && cursorValue != "" {
		sql += " AND (" + order + " < ? OR (" + order + " = ? AND tid < ?))"
		args = append(args, cursorValue, cursorValue, lastTid)
	}
	orders := make([]string, 0, 3)
	if order == "lastpost" {
		orders = append(orders, "displayorder desc")
	}
	orders = append(orders, order+" desc", "tid desc")
	sql += " ORDER BY " + strings.Join(orders, ", ") + " LIMIT ?"
	args = append(args, limit)
	rows, err := CommonModel.RawQuery(sql, args...)
	if err != nil {
		Log.Dbrr(err, sql)
		return nil
	}
	return rows
}

// Api_latest_threads 全站新贴游标分页：按 dateline DESC, tid DESC 倒序，
// 仅返回访问等级、审核状态与阅读等级均允许的主题。
func Api_latest_threads(viewer *Viewer, cursorDateline string, cursorTid int64, limit int) ([]map[string]interface{}, bool) {
	if limit <= 0 {
		limit = 20
	}
	sql := "SELECT tid, fid, typeid, type_name, title, author_uid, author_name, dateline, lastpost, lastposter, replies, views, likes, digest, read_level, audit_status, displayorder FROM " + threadTable + " WHERE displayorder >= 0"
	args := make([]interface{}, 0, 3)
	if cursorDateline != "" && cursorTid > 0 {
		sql += " AND (dateline < ? OR (dateline = ? AND tid < ?))"
		args = append(args, cursorDateline, cursorDateline, cursorTid)
	}
	sql += " ORDER BY dateline DESC, tid DESC LIMIT ?"
	args = append(args, limit+1)
	rows, err := CommonModel.RawQuery(sql, args...)
	if err != nil {
		Log.Dbrr(err, sql)
		return []map[string]interface{}{}, false
	}
	list := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, _ := ToInt64Export(row["fid"])
		if _, allowed := viewer.CanAccess(fid); !allowed {
			continue
		}
		if !viewer.CanViewThread(row) || !viewer.CanReadThread(row) {
			continue
		}
		list = append(list, row)
	}
	hasMore := len(list) > limit
	if hasMore {
		list = list[:limit]
	}
	return list, hasMore
}

// Api_list_by_author 用户主题列表（空间页）
func Api_list_by_author(uid interface{}, beforeTid int64, limit int) []map[string]interface{} {
	db := tuuz.Db().Table(threadTable)
	db.Where(map[string]interface{}{"author_uid": uid})
	if beforeTid > 0 {
		db.Where("tid", "<", beforeTid)
	}
	db.OrderBy("tid desc")
	db.Limit(limit)
	ret, err := db.Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	return toMaps(ret)
}

// Api_find_thread 主题详情（瘦表）
func Api_find_thread(tid interface{}) map[string]interface{} {
	db := tuuz.Db().Table(threadTable)
	db.Where(map[string]interface{}{"tid": tid})
	ret, err := db.First()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	if ret == nil {
		return nil
	}
	return map[string]interface{}(ret)
}

// Api_field 主题正文
func Api_field(tid interface{}) map[string]interface{} {
	db := tuuz.Db().Table(threadFieldTable)
	db.Where(map[string]interface{}{"tid": tid})
	ret, err := db.First()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	if ret == nil {
		return nil
	}
	return map[string]interface{}(ret)
}

// Api_posts 楼层列表（按 position 分页）
func Api_posts(tid interface{}, page, limit int) []map[string]interface{} {
	db := tuuz.Db().Table(postTable)
	db.Where(map[string]interface{}{"tid": tid})
	db.OrderBy("position asc")
	db.Limit(limit)
	db.Offset((page - 1) * limit)
	ret, err := db.Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	return toMaps(ret)
}

// Api_post_count 楼层总数
func Api_post_count(tid interface{}) int64 {
	db := tuuz.Db().Table(postTable)
	db.Where(map[string]interface{}{"tid": tid})
	n, err := db.Count()
	if err != nil {
		return 0
	}
	return n
}

// Api_posts_by_author 「只看楼主」楼层列表：只取指定作者的楼层，按真实 position 分页。
func Api_posts_by_author(tid interface{}, authorUID interface{}, page, limit int) []map[string]interface{} {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := CommonModel.RawQuery(
		"SELECT * FROM "+postTable+" WHERE tid = ? AND author_uid = ? ORDER BY position ASC LIMIT ? OFFSET ?",
		tid, authorUID, limit, (page-1)*limit)
	if err != nil {
		Log.Dbrr(err, "Api_posts_by_author")
		return nil
	}
	return rows
}

// Api_post_count_by_author 「只看楼主」楼层总数。
func Api_post_count_by_author(tid interface{}, authorUID interface{}) int64 {
	v, err := CommonModel.RawQueryValue(
		"SELECT COUNT(*) FROM "+postTable+" WHERE tid = ? AND author_uid = ?", tid, authorUID)
	if err != nil {
		return 0
	}
	n, _ := ToInt64Export(v)
	return n
}

// Api_post_fields 批量楼层正文（keyed by pid）
func Api_post_fields(pids []interface{}) map[int64]map[string]interface{} {
	if len(pids) == 0 {
		return nil
	}
	db := tuuz.Db().Table(postFieldTable)
	db.WhereIn("pid", pids)
	ret, err := db.Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	out := map[int64]map[string]interface{}{}
	for _, r := range ret {
		if pid, ok := ToInt64Export(r["pid"]); ok {
			out[pid] = map[string]interface{}(r)
		}
	}
	return out
}

// Api_attachments 主题附件：只返回已上传到 AOSS、可按 md5+bucket 签发 file 地址的记录
func Api_attachments(tid interface{}) []map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT id, pid, name, aoss_md5, aoss_bucket FROM "+attachTable+" WHERE tid = ? AND aoss_md5 <> '' ORDER BY id ASC", tid)
	if err != nil {
		Log.Dbrr(err, "Api_attachments")
		return nil
	}
	return rows
}

// ---------- 发帖 / 回复（database/sql 事务） ----------

// Tx_create_thread 新建主题：首帖 pid 由 bbs_post 自增分配，返回 tid
func Tx_create_thread(uid, authorName, fid, typeid interface{}, typeName, title, contentHTML, contentText string, readLevel, auditStatus, onlyAuthor int64) (int64, error) {
	now := time.Now().Format("2006-01-02 15:04:05")
	tx, err := database.Database.GetExecuteDB().Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec("INSERT INTO "+threadTable+
		" (fid, typeid, type_name, title, author_uid, author_name, dateline, lastpost, lastposter, replies, views, read_level, audit_status, only_author, created_at, updated_at)"+
		" VALUES (?,?,?,?,?,?,?,?,?,0,1,?,?,?,?,?)",
		fid, typeid, typeName, title, uid, authorName, now, now, authorName, readLevel, auditStatus, onlyAuthor, now, now)
	if err != nil {
		return 0, err
	}
	tid, _ := res.LastInsertId()
	// 首帖 pid 由 bbs_post 自增分配，避免与历史 pid/tid 号段冲突。
	postRes, err := tx.Exec("INSERT INTO "+postTable+
		" (tid, position, pid, author_uid, author_name, dateline, subject, quote_pid, image_count, created_at) VALUES (?,?,NULL,?,?,?,?,?,?,?)",
		tid, 1, uid, authorName, now, title, 0, 0, now)
	if err != nil {
		return 0, err
	}
	firstPid, _ := postRes.LastInsertId()
	if _, err = tx.Exec("UPDATE "+threadTable+" SET first_pid = ? WHERE tid = ?", firstPid, tid); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("INSERT INTO "+threadFieldTable+" (tid, content_html, content_text) VALUES (?,?,?)", tid, contentHTML, contentText); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("INSERT INTO "+postFieldTable+" (pid, content_html, content_text) VALUES (?,?,?)", firstPid, contentHTML, contentText); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("UPDATE bbs_forum SET threads = threads + 1, posts = posts + 1 WHERE fid = ?", fid); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("UPDATE bbs_member_count SET threads = threads + 1 WHERE uid = ?", uid); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	IndexThread(tid, title, contentText)
	// 只有真正新建主题才触发版块「有新帖」提示，回复不调用。
	MarkForumNewThread(statInt(fid))
	return tid, nil
}

// ModerationThreadList 内容管理帖子列表：管理员与超级版主看全部，版主只看自己版块。
// 只返回当前已开启新帖审核的版块：未开启审核的版块历史帖不进入待审核/已审核列表。
// 审核开关切换只改变后续新帖的默认状态，不会回填历史帖。
func ModerationThreadList(uid, status, beforeTid, limit int64) []map[string]interface{} {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	auditFIDs := ForumAuditEnabledFIDs()
	if len(auditFIDs) == 0 {
		return []map[string]interface{}{}
	}
	args := []interface{}{}
	where := "1 = 1"
	auditParts := make([]string, 0, len(auditFIDs))
	for _, fid := range auditFIDs {
		auditParts = append(auditParts, "?")
		args = append(args, fid)
	}
	where += " AND fid IN (" + strings.Join(auditParts, ",") + ")"
	if !IsAdminOrSuperModerator(uid) {
		fids := ModeratorForumIDs(uid)
		if len(fids) == 0 {
			return []map[string]interface{}{}
		}
		parts := make([]string, 0, len(fids))
		for _, fid := range fids {
			parts = append(parts, "?")
			args = append(args, fid)
		}
		where += " AND fid IN (" + strings.Join(parts, ",") + ")"
	}
	sql := "SELECT tid, fid, title, author_uid, author_name, read_level, audit_status, dateline FROM " + threadTable + " WHERE " + where
	if status >= 0 && status <= 2 {
		sql += " AND audit_status = ?"
		args = append(args, status)
	}
	if beforeTid > 0 {
		sql += " AND tid < ?"
		args = append(args, beforeTid)
	}
	sql += " ORDER BY tid DESC LIMIT ?"
	args = append(args, limit)
	rows, err := CommonModel.RawQuery(sql, args...)
	if err != nil {
		return []map[string]interface{}{}
	}
	return rows
}

// SetThreadAudit 设置主题审核状态：0 待审核，1 通过，2 拒绝。
func SetThreadAudit(tid, status int64) bool {
	if tid <= 0 || status < 0 || status > 2 {
		return false
	}
	_, err := CommonModel.RawExec("UPDATE "+threadTable+" SET audit_status = ?, updated_at = NOW() WHERE tid = ?", status, tid)
	return err == nil
}

// MoveThread 把主题移动到目标版块，并同步两个版块的主题/回复计数。
func MoveThread(tid, fromFid, toFid int64) bool {
	if tid <= 0 || fromFid <= 0 || toFid <= 0 || fromFid == toFid {
		return false
	}
	tx, err := database.Database.GetExecuteDB().Begin()
	if err != nil {
		return false
	}
	defer tx.Rollback()
	var replies int64
	if err = tx.QueryRow("SELECT COALESCE(replies,0) FROM "+threadTable+" WHERE tid = ? AND fid = ? FOR UPDATE", tid, fromFid).Scan(&replies); err != nil {
		return false
	}
	if _, err = tx.Exec("UPDATE "+threadTable+" SET fid = ?, updated_at = NOW() WHERE tid = ?", toFid, tid); err != nil {
		return false
	}
	if _, err = tx.Exec("UPDATE "+forumTable+" SET threads = GREATEST(threads - 1, 0), posts = GREATEST(posts - ?, 0) WHERE fid = ?", replies+1, fromFid); err != nil {
		return false
	}
	if _, err = tx.Exec("UPDATE "+forumTable+" SET threads = threads + 1, posts = posts + ? WHERE fid = ?", replies+1, toFid); err != nil {
		return false
	}
	return tx.Commit() == nil
}

// MoveForumThreads 把一个版块的全部主题迁移到另一个版块。
func MoveForumThreads(fromFid, toFid int64) (int64, error) {
	if fromFid <= 0 || toFid <= 0 || fromFid == toFid {
		return 0, errors.New("版块参数错误")
	}
	tx, err := database.Database.GetExecuteDB().Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var count, replySum int64
	if err = tx.QueryRow("SELECT COUNT(*), COALESCE(SUM(COALESCE(replies,0)),0) FROM "+threadTable+" WHERE fid = ? FOR UPDATE", fromFid).Scan(&count, &replySum); err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, nil
	}
	if _, err = tx.Exec("UPDATE "+threadTable+" SET fid = ?, updated_at = NOW() WHERE fid = ?", toFid, fromFid); err != nil {
		return 0, err
	}
	total := count + replySum
	if _, err = tx.Exec("UPDATE "+forumTable+" SET threads = 0, posts = GREATEST(posts - ?, 0) WHERE fid = ?", total, fromFid); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("UPDATE "+forumTable+" SET threads = threads + ?, posts = posts + ? WHERE fid = ?", count, total, toFid); err != nil {
		return 0, err
	}
	return count, tx.Commit()
}

// SetThreadReadLevel 管理员调整主题阅读等级。
func SetThreadReadLevel(tid, level int64) bool {
	if tid <= 0 || level < 0 || level > MaxUserLevel {
		return false
	}
	_, err := CommonModel.RawExec("UPDATE "+threadTable+" SET read_level = ?, updated_at = NOW() WHERE tid = ?", level, tid)
	return err == nil
}

// Tx_reply 回帖：position = MAX(position)+1，返回 pid
func Tx_reply(tid int64, uid interface{}, authorName, subject, contentHTML, contentText string, quotePid int64, imageCount int) (int64, error) {
	now := time.Now().Format("2006-01-02 15:04:05")
	tx, err := database.Database.GetExecuteDB().Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var maxPos int64
	if err = tx.QueryRow("SELECT COALESCE(MAX(position),1) FROM "+postTable+" WHERE tid = ? FOR UPDATE", tid).Scan(&maxPos); err != nil {
		return 0, err
	}
	res, err := tx.Exec("INSERT INTO "+postTable+
		" (tid, position, pid, author_uid, author_name, dateline, subject, quote_pid, image_count, created_at) VALUES (?,?,NULL,?,?,?,?,?,?,?)",
		tid, maxPos+1, uid, authorName, now, subject, quotePid, imageCount, now)
	if err != nil {
		return 0, err
	}
	pid, _ := res.LastInsertId()
	if _, err = tx.Exec("INSERT INTO "+postFieldTable+" (pid, content_html, content_text) VALUES (?,?,?)", pid, contentHTML, contentText); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("UPDATE bbs_forum f JOIN bbs_thread t ON t.fid = f.fid SET f.posts = f.posts + 1 WHERE t.tid = ?", tid); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("UPDATE "+threadTable+" SET replies = replies + 1, lastpost = ?, lastposter = ? WHERE tid = ?", now, authorName, tid); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("UPDATE bbs_member_count SET replies = replies + 1 WHERE uid = ?", uid); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return pid, nil
}

// Api_incr_views 浏览数 +1（失败忽略）
func Api_incr_views(tid interface{}) {
	_, _ = tuuz.Db().Table(threadTable).Where(map[string]interface{}{"tid": tid}).Increment("views", 1)
}

// Api_set_displayorder 置顶 / 删除(-1)
func Api_set_displayorder(tid interface{}, level int) bool {
	db := tuuz.Db().Table(threadTable)
	db.Where(map[string]interface{}{"tid": tid})
	db.Data(map[string]interface{}{"displayorder": level, "updated_at": time.Now().Format("2006-01-02 15:04:05")})
	_, err := db.Update()
	return err == nil
}

// Api_set_digest 精华
func Api_set_digest(tid interface{}, level int) bool {
	db := tuuz.Db().Table(threadTable)
	db.Where(map[string]interface{}{"tid": tid})
	db.Data(map[string]interface{}{"digest": level, "updated_at": time.Now().Format("2006-01-02 15:04:05")})
	_, err := db.Update()
	return err == nil
}

// ToInt64Export 包外可用的数值转换
func ToInt64Export(v interface{}) (int64, bool) {
	return toInt64(v)
}

// toInt64 通用数值转换
func toInt64(v interface{}) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case uint64:
		return int64(x), true
	case float64:
		return int64(x), true
	case []byte:
		var n int64
		for _, c := range string(x) {
			if c < '0' || c > '9' {
				return 0, false
			}
			n = n*10 + int64(c-'0')
		}
		return n, true
	case string:
		var n int64
		for _, c := range x {
			if c < '0' || c > '9' {
				return 0, false
			}
			n = n*10 + int64(c-'0')
		}
		return n, true
	}
	return 0, false
}
