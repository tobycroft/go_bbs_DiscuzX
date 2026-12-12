package model

import (
	"strings"

	"github.com/tobycroft/gorose-pro"
	"main.go/common/BaseModel/CommonModel"
	"main.go/tuuz"
	"main.go/tuuz/Log"
)

const forumTable = "bbs_forum"
const groupTable = "bbs_forum_group"

// toMaps gorose []Data → []map[string]interface{}
func toMaps(src []gorose.Data) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(src))
	for _, d := range src {
		out = append(out, map[string]interface{}(d))
	}
	return out
}

// Api_tree 版块树：分组 + 版块
func Api_tree() []map[string]interface{} {
	db := tuuz.Db().Table(groupTable)
	groups, err := db.OrderBy("sort_order asc").Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	db2 := tuuz.Db().Table(forumTable)
	forums, err := db2.OrderBy("fid asc").Get()
	if err != nil {
		Log.DBrrsql(err, db2, tuuz.FUNCTION_ALL())
		return nil
	}
	forumMaps := toMaps(forums)
	tree := make([]map[string]interface{}, 0, len(groups))
	for _, g := range groups {
		gid := g["group_id"]
		kids := make([]map[string]interface{}, 0)
		for _, f := range forumMaps {
			if f["group_id"] == gid || (f["parent_fid"] == g["group_id"]) {
				kids = append(kids, f)
			}
		}
		tree = append(tree, map[string]interface{}{
			"group_id": gid,
			"name":     g["name"],
			"forums":   kids,
		})
	}
	return tree
}

// Api_find 单版块
func Api_find(fid interface{}) map[string]interface{} {
	db := tuuz.Db().Table(forumTable)
	db.Where(map[string]interface{}{"fid": fid})
	ret, err := db.First()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	return map[string]interface{}(ret)
}

// Api_types 版块主题分类（从已有主题聚合，避免额外元数据表）
func Api_types(fid interface{}) []map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT typeid, type_name, COUNT(*) AS count FROM bbs_thread WHERE fid = ? GROUP BY typeid, type_name ORDER BY count DESC LIMIT 50", fid)
	if err != nil {
		return []map[string]interface{}{}
	}
	return rows
}

// statInt RawQueryValue 返回 []byte 数字，转成 int64 避免 JSON 序列化成 base64
func statInt(v interface{}) int64 {
	n, _ := ToInt64Export(v)
	return n
}

// Api_stats 站点统计（冗余计数求和，不实时 COUNT 大表）
func Api_stats() map[string]interface{} {
	ret := map[string]interface{}{}
	ret["threads"] = int64(0)
	ret["posts"] = int64(0)
	ret["members"] = int64(0)
	ret["today_posts"] = int64(0)
	ret["yesterday_posts"] = int64(0)
	ret["new_members"] = int64(0)
	ret["newest_member"] = ""
	ret["online"] = map[string]interface{}{"total": 0, "members": 0, "guests": 0, "max_today": 0}
	ret["hot_topics"] = []map[string]interface{}{}
	ret["announcements"] = []map[string]interface{}{}
	ret["online_members"] = []map[string]interface{}{}

	if v, err := CommonModel.RawQueryValue("SELECT COALESCE(SUM(threads),0) FROM bbs_forum"); err == nil {
		ret["threads"] = statInt(v)
	}
	if v, err := CommonModel.RawQueryValue("SELECT COALESCE(SUM(posts),0) FROM bbs_forum"); err == nil {
		ret["posts"] = statInt(v)
	}
	if v, err := CommonModel.RawQueryValue("SELECT COALESCE(SUM(today_posts),0) FROM bbs_forum"); err == nil {
		ret["today_posts"] = statInt(v)
	}
	if v, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_member"); err == nil {
		ret["members"] = statInt(v)
	}
	if v, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_member WHERE regdate >= CURDATE()"); err == nil {
		ret["new_members"] = statInt(v)
	}
	if rows, err := CommonModel.RawQuery("SELECT username FROM bbs_member ORDER BY uid DESC LIMIT 1"); err == nil && len(rows) > 0 {
		ret["newest_member"] = rows[0]["username"]
	}
	if v, err := CommonModel.RawQueryValue("SELECT COUNT(DISTINCT uid) FROM token WHERE dateline >= DATE_SUB(NOW(), INTERVAL 30 MINUTE)"); err == nil {
		n := statInt(v)
		ret["online"] = map[string]interface{}{"total": n, "members": n, "guests": 0, "max_today": n}
	}
	if rows, err := CommonModel.RawQuery("SELECT m.uid AS id, m.username AS name, 'member' AS role FROM token t JOIN bbs_member m ON m.uid = t.uid WHERE t.dateline >= DATE_SUB(NOW(), INTERVAL 30 MINUTE) GROUP BY m.uid LIMIT 30"); err == nil {
		ret["online_members"] = rows
	}
	// 热帖：近 7 天按浏览量 + 点赞排序，只读瘦表
	if rows, err := CommonModel.RawQuery("SELECT tid, title, views, likes, replies, fid FROM bbs_thread WHERE dateline >= DATE_SUB(NOW(), INTERVAL 7 DAY) ORDER BY (views + likes * 10) DESC LIMIT 10"); err == nil {
		ret["hot_topics"] = rows
	}
	// 公告：站务分组内置顶主题，作为首页公告来源
	if rows, err := CommonModel.RawQuery("SELECT t.tid AS id, t.title, t.lastpost AS time FROM bbs_thread t JOIN bbs_forum f ON f.fid = t.fid WHERE f.group_id = 2 AND t.displayorder > 0 ORDER BY t.displayorder DESC, t.lastpost DESC LIMIT 5"); err == nil {
		ret["announcements"] = rows
	}
	return ret
}

// Api_search_by_forum 版块内标题搜索（游标分页；全站搜索待独立搜索引擎）
func Api_search_by_forum(fid interface{}, keyword string, beforeTid int64, limit int) []map[string]interface{} {
	keyword = strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(strings.TrimSpace(keyword))
	if keyword == "" {
		return []map[string]interface{}{}
	}
	sql := "SELECT tid, fid, typeid, type_name, title, author_uid, author_name, dateline, lastpost, replies, views, displayorder, digest, likes FROM bbs_thread WHERE fid = ? AND title LIKE ?"
	args := []interface{}{fid, "%" + keyword + "%"}
	if beforeTid > 0 {
		sql += " AND tid < ?"
		args = append(args, beforeTid)
	}
	sql += " ORDER BY tid DESC LIMIT ?"
	args = append(args, limit)
	rows, err := CommonModel.RawQuery(sql, args...)
	if err != nil {
		Log.Dbrr(err, sql)
		return []map[string]interface{}{}
	}
	return rows
}
