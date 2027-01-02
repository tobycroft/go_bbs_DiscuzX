package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/tobycroft/gorose-pro"
	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/extend/AossTempUrl"
	"main.go/extend/Cache"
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

// Api_tree 版块树：分组 + 版块。结果带 TTL 缓存到 Redis，
// 版块结构/名称/moderators 变更时由 InvalidateForumTree 主动失效。
func Api_tree() []map[string]interface{} {
	var cached []map[string]interface{}
	if Cache.GetJSON(cacheKeyForumTree, &cached) && len(cached) > 0 {
		normalizeCachedTree(cached)
		return cached
	}
	tree := buildForumTree()
	if len(tree) > 0 {
		Cache.SetJSON(cacheKeyForumTree, tree, forumTreeTTL)
	}
	return tree
}

// normalizeCachedTree JSON 反序列化后嵌套数组会变成 []interface{}，
// 这里还原成 []map，保持与直接查库返回的结构一致。
func normalizeCachedTree(tree []map[string]interface{}) {
	var walk func(list []map[string]interface{})
	walk = func(list []map[string]interface{}) {
		for _, f := range list {
			raw, ok := f["subforums"]
			if !ok || raw == nil {
				continue
			}
			switch subs := raw.(type) {
			case []map[string]interface{}:
				walk(subs)
			case []interface{}:
				conv := make([]map[string]interface{}, 0, len(subs))
				for _, item := range subs {
					if m, ok := item.(map[string]interface{}); ok {
						conv = append(conv, m)
					}
				}
				f["subforums"] = conv
				walk(conv)
			}
		}
	}
	for _, group := range tree {
		raw, ok := group["forums"]
		if !ok || raw == nil {
			continue
		}
		switch list := raw.(type) {
		case []map[string]interface{}:
			walk(list)
		case []interface{}:
			conv := make([]map[string]interface{}, 0, len(list))
			for _, item := range list {
				if m, ok := item.(map[string]interface{}); ok {
					conv = append(conv, m)
				}
			}
			group["forums"] = conv
			walk(conv)
		}
	}
}

func buildForumTree() []map[string]interface{} {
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
	// 历史数据 is_container 全为 0，按是否拥有子版块动态识别容器版块，并把子版块计数并入父版块。
	kidsByParent := map[int64][]map[string]interface{}{}
	for _, f := range forumMaps {
		if pid := statInt(f["parent_fid"]); pid > 0 {
			kidsByParent[pid] = append(kidsByParent[pid], f)
		}
	}
	for _, f := range forumMaps {
		withSubforumCounts(f, kidsByParent[statInt(f["fid"])])
	}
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

// withSubforumCounts 把子版块的主题/帖子/今日发帖并入父版块，并补上 subforums 字段。
func withSubforumCounts(forum map[string]interface{}, kids []map[string]interface{}) map[string]interface{} {
	if forum == nil || len(kids) == 0 {
		return forum
	}
	forum["is_container"] = 1
	forum["subforum_count"] = len(kids)
	forum["subforums"] = kids
	var threads, posts, today int64
	for _, kid := range kids {
		threads += statInt(kid["threads"])
		posts += statInt(kid["posts"])
		today += statInt(kid["today_posts"])
	}
	forum["threads"] = statInt(forum["threads"]) + threads
	forum["posts"] = statInt(forum["posts"]) + posts
	forum["today_posts"] = statInt(forum["today_posts"]) + today
	return forum
}

// Api_child_fids 返回某版块的直接子版块 fid 列表
func Api_child_fids(fid interface{}) ([]interface{}, error) {
	rows, err := CommonModel.RawQuery("SELECT fid FROM "+forumTable+" WHERE parent_fid = ? ORDER BY fid ASC", fid)
	if err != nil {
		return nil, err
	}
	out := make([]interface{}, 0, len(rows))
	for _, r := range rows {
		if v, ok := ToInt64Export(r["fid"]); ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// Api_find 单版块（含子版块与汇总计数）
func Api_find(fid interface{}) map[string]interface{} {
	db := tuuz.Db().Table(forumTable)
	db.Where(map[string]interface{}{"fid": fid})
	ret, err := db.First()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	}
	if ret == nil {
		return nil
	}
	forum := map[string]interface{}(ret)
	kids, kidsErr := CommonModel.RawQuery("SELECT fid, parent_fid, name, description, rules, is_container, threads, posts, today_posts FROM "+forumTable+" WHERE parent_fid = ? ORDER BY fid ASC", fid)
	if kidsErr != nil {
		Log.Dbrr(kidsErr, "Api_find subforums")
		kids = nil
	}
	return withSubforumCounts(forum, kids)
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

// Api_stats 站点统计：只读缓存，由后台定时刷新写入；未命中返回空对象，前端按 0/— 归一展示。
func Api_stats() map[string]interface{} {
	if cached, ok := LoadCachedMap(cacheKeyStats); ok {
		return cached
	}
	return map[string]interface{}{}
}

// buildStats 站点统计（冗余计数求和，不实时 COUNT 大表）
func buildStats() map[string]interface{} {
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
	// 今日/昨日按帖子真实发布时间统计（bbs_forum.today_posts 是采集快照，跨天不会归零，不能用）。
	if v, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_post WHERE dateline >= CURDATE()"); err == nil {
		ret["today_posts"] = statInt(v)
	}
	if v, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_post WHERE dateline >= CURDATE() - INTERVAL 1 DAY AND dateline < CURDATE()"); err == nil {
		ret["yesterday_posts"] = statInt(v)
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

// dashboardCount 读取单项看板数量配置（1~50，默认 12）。
func dashboardCount(key string) int {
	v := SystemParamModel.Api_find_val(key)
	if v == nil {
		return 12
	}
	n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(v)))
	if err != nil || n < 1 || n > 50 {
		return 12
	}
	return n
}

// dashboardFidClause 首页「最新主题 / 最新回复」的来源板块过滤条件。
// 后台勾选了来源板块就只从这些板块取，未配置则不限板块。
func dashboardFidClause() string {
	fids := SystemParamModel.DashboardSourceFids()
	if len(fids) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fids))
	for _, fid := range fids {
		parts = append(parts, strconv.FormatInt(fid, 10))
	}
	return " AND fid IN (" + strings.Join(parts, ",") + ")"
}

// buildDashboardThreads 最新主题：按发帖时间倒序，排除隐藏主题。
// 不能用 tid 倒序：采集器补采老帖、后台测试帖都会拿到更大的自增 tid，
// 会把几个月前的帖子顶到首页最前面（与源站 Discuz 的“最新主题”顺序不一致）。
func buildDashboardThreads() ([]map[string]interface{}, error) {
	count := dashboardCount(SystemParamModel.DashboardKeyThreads)
	return CommonModel.RawQuery("SELECT tid, fid, type_name, title, author_name, dateline, replies, views FROM bbs_thread WHERE displayorder >= 0" + dashboardFidClause() + " ORDER BY dateline DESC, tid DESC LIMIT " + strconv.Itoa(count))
}

// Api_dashboard_threads 只读缓存；后台未刷新到数据时返回空数组，不回源查库。
// 按请求用户权限过滤，避免共享缓存泄露受限版块内容。
func Api_dashboard_threads(viewer *Viewer) []map[string]interface{} {
	if rows, ok := LoadCachedRows(cacheKeyDashThreads); ok {
		return FilterDashboardRows(viewer, rows)
	}
	return []map[string]interface{}{}
}

// buildDashboardReplies 最新回复：按 lastpost 倒序，取真正有回复的主题。
func buildDashboardReplies() ([]map[string]interface{}, error) {
	count := dashboardCount(SystemParamModel.DashboardKeyReplies)
	return CommonModel.RawQuery("SELECT tid, fid, title, lastposter AS author_name, lastpost AS dateline, replies FROM bbs_thread WHERE displayorder >= 0 AND replies > 0" + dashboardFidClause() + " ORDER BY lastpost DESC LIMIT " + strconv.Itoa(count))
}

// Api_dashboard_replies 只读缓存；后台未刷新到数据时返回空数组。
func Api_dashboard_replies(viewer *Viewer) []map[string]interface{} {
	if rows, ok := LoadCachedRows(cacheKeyDashReplies); ok {
		return FilterDashboardRows(viewer, rows)
	}
	return []map[string]interface{}{}
}

// buildDashboardHot 热门主题：近 7 天按浏览量 + 点赞排序。
func buildDashboardHot() ([]map[string]interface{}, error) {
	count := dashboardCount(SystemParamModel.DashboardKeyHot)
	return CommonModel.RawQuery("SELECT tid, fid, title, views, likes, replies, author_name FROM bbs_thread WHERE dateline >= DATE_SUB(NOW(), INTERVAL 7 DAY) AND displayorder >= 0 ORDER BY (views + likes * 10) DESC LIMIT " + strconv.Itoa(count))
}

// Api_dashboard_hot 只读缓存；后台未刷新到数据时返回空数组。
func Api_dashboard_hot(viewer *Viewer) []map[string]interface{} {
	if rows, ok := LoadCachedRows(cacheKeyDashHot); ok {
		return FilterDashboardRows(viewer, rows)
	}
	return []map[string]interface{}{}
}

// buildDashboardImages 最新图片：正文含 aoss:// 引用的主题，提取首个 md5 签临时地址。
func buildDashboardImages() ([]map[string]interface{}, error) {
	count := dashboardCount(SystemParamModel.DashboardKeyImage)
	images := make([]map[string]interface{}, 0, count)
	rows, err := CommonModel.RawQuery("SELECT t.tid, t.fid, t.title, f.content_html FROM bbs_thread t JOIN bbs_threadfield f ON f.tid = t.tid WHERE t.displayorder >= 0 AND f.content_html LIKE '%aoss://%' ORDER BY t.dateline DESC, t.tid DESC LIMIT " + strconv.Itoa(count*4))
	if err != nil {
		return images, err
	}
	// 看板封面图批量签发：先收集每行的第一张图，再一次性换取临时地址。
	firstRefs := make([]AossTempUrl.Ref, len(rows))
	refs := make([]AossTempUrl.Ref, 0, len(rows))
	for i, row := range rows {
		html, _ := row["content_html"].(string)
		bucket, hash := AossTempUrl.FirstRef(html)
		ref := AossTempUrl.Ref{Bucket: bucket, Hash: hash}
		firstRefs[i] = ref
		if ref.Hash != "" {
			refs = append(refs, ref)
		}
	}
	signer := AossTempUrl.SignerFor(AossTempUrl.SignMany(refs))
	for i, r := range rows {
		ref := firstRefs[i]
		url := signer(ref.Bucket, ref.Hash)
		if url == "" {
			continue // 只输出临时地址，签不到就跳过该图
		}
		images = append(images, map[string]interface{}{
			"tid":   r["tid"],
			"fid":   r["fid"],
			"title": r["title"],
			"url":   url,
		})
		if len(images) >= count {
			break
		}
	}
	return images, nil
}

// Api_dashboard_images 只读缓存；后台未刷新到数据时返回空数组。
func Api_dashboard_images(viewer *Viewer) []map[string]interface{} {
	if rows, ok := LoadCachedRows(cacheKeyDashImages); ok {
		return FilterDashboardRows(viewer, rows)
	}
	return []map[string]interface{}{}
}

// Api_dashboard 聚合接口（兼容旧客户端）：内部复用四个独立函数。
func Api_dashboard(viewer *Viewer) map[string]interface{} {
	return map[string]interface{}{
		"latest_threads": Api_dashboard_threads(viewer),
		"latest_replies": Api_dashboard_replies(viewer),
		"hot_topics":     Api_dashboard_hot(viewer),
		"latest_images":  Api_dashboard_images(viewer),
	}
}

// EnsureForumSchema 幂等补齐后台需要的字段与表。
func EnsureForumSchema() {
	ensureColumn(forumTable, "display_order", "INT NOT NULL DEFAULT 0")
	ensureColumn(forumTable, "audit_new_threads", "TINYINT(1) NOT NULL DEFAULT 0")
	ensureColumn(threadTable, "read_level", "INT NOT NULL DEFAULT 0")
	ensureColumn(threadTable, "audit_status", "TINYINT(1) NOT NULL DEFAULT 1")
	// only_author=1 表示「此帖仅作者可见」：回复内容仅楼主与管理人员可见。
	ensureColumn(threadTable, "only_author", "TINYINT(1) NOT NULL DEFAULT 0")
	// icon 为版主手工指定的帖子图标（预设 key）；空字符串表示按类型/已读状态自动显示。
	ensureColumn(threadTable, "icon", "VARCHAR(32) NOT NULL DEFAULT ''")
	// 首页「最新回复」按 lastpost 全局倒序，缺索引会全表扫描 + filesort。
	ensureIndex(threadTable, "idx_lastpost", "(lastpost)")
	_, _ = CommonModel.RawExec("CREATE TABLE IF NOT EXISTS bbs_user_level (uid BIGINT UNSIGNED NOT NULL PRIMARY KEY, level INT NOT NULL DEFAULT 1, updated_by BIGINT UNSIGNED NOT NULL DEFAULT 0, updated_at DATETIME NOT NULL)")
}

func ensureIndex(table, index, definition string) {
	raw, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?", table, index)
	if err != nil {
		return
	}
	n, _ := ToInt64Export(raw)
	if n == 0 {
		_, _ = CommonModel.RawExec("ALTER TABLE " + table + " ADD INDEX " + index + " " + definition)
	}
}

func ensureColumn(table, column, definition string) {
	raw, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?", table, column)
	if err != nil {
		return
	}
	n, _ := ToInt64Export(raw)
	if n == 0 {
		_, _ = CommonModel.RawExec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + definition)
	}
}

// AdminForumTree 后台树形配置：按分组返回嵌套版块，全部节点带 parent_fid/display_order/audit_new_threads。
func AdminForumTree() []map[string]interface{} {
	groups, err := CommonModel.RawQuery("SELECT group_id, name FROM bbs_forum_group ORDER BY sort_order ASC, group_id ASC")
	if err != nil {
		return []map[string]interface{}{}
	}
	rows, err := CommonModel.RawQuery("SELECT fid, parent_fid, group_id, name, audit_new_threads, display_order FROM " + forumTable + " ORDER BY display_order ASC, fid ASC")
	if err != nil {
		return []map[string]interface{}{}
	}
	all := map[int64]map[string]interface{}{}
	byParent := map[int64][]map[string]interface{}{}
	ordered := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, ok := ToInt64Export(row["fid"])
		if !ok || fid <= 0 {
			continue
		}
		row["fid"] = fid
		row["parent_fid"] = statInt(row["parent_fid"])
		row["group_id"] = statInt(row["group_id"])
		row["audit_new_threads"] = statInt(row["audit_new_threads"]) == 1
		row["display_order"] = statInt(row["display_order"])
		all[fid] = row
		ordered = append(ordered, row)
		pid := row["parent_fid"].(int64)
		byParent[pid] = append(byParent[pid], row)
	}
	var buildNode func(map[string]interface{}, map[int64]bool) map[string]interface{}
	buildNode = func(node map[string]interface{}, seen map[int64]bool) map[string]interface{} {
		fid := node["fid"].(int64)
		seen[fid] = true
		copyNode := map[string]interface{}{}
		for k, v := range node {
			copyNode[k] = v
		}
		children := make([]map[string]interface{}, 0)
		for _, child := range byParent[fid] {
			childFid := child["fid"].(int64)
			if seen[childFid] {
				continue
			}
			children = append(children, buildNode(child, seen))
		}
		copyNode["children"] = children
		return copyNode
	}
	out := make([]map[string]interface{}, 0, len(groups))
	for _, g := range groups {
		gid, _ := ToInt64Export(g["group_id"])
		forums := make([]map[string]interface{}, 0)
		for _, node := range ordered {
			if node["group_id"].(int64) != gid {
				continue
			}
			pid := node["parent_fid"].(int64)
			if pid != 0 {
				if _, exists := all[pid]; exists {
					continue
				}
			}
			forums = append(forums, buildNode(node, map[int64]bool{}))
		}
		out = append(out, map[string]interface{}{
			"group_id": gid,
			"name":     g["name"],
			"forums":   forums,
		})
	}
	return out
}

// UpdateForumTree 保存拖拽后的父子关系与排序，拒绝跨分组挂载和环形结构。
func UpdateForumTree(nodes []map[string]interface{}) error {
	rows, err := CommonModel.RawQuery("SELECT fid, group_id FROM " + forumTable)
	if err != nil {
		return err
	}
	groups := map[int64]int64{}
	for _, row := range rows {
		fid, ok := ToInt64Export(row["fid"])
		if !ok {
			continue
		}
		groups[fid] = statInt(row["group_id"])
	}
	parents := map[int64]int64{}
	orders := map[int64]int64{}
	for _, node := range nodes {
		fid, ok := ToInt64Export(node["fid"])
		if !ok || groups[fid] == 0 {
			return errors.New("版块不存在")
		}
		parent := nodeInt(node["parent_fid"])
		if parent != 0 {
			if groups[parent] == 0 {
				return errors.New("父版块不存在")
			}
			if groups[parent] != groups[fid] {
				return errors.New("不能跨分组挂载版块")
			}
		}
		parents[fid] = parent
		orders[fid] = nodeInt(node["display_order"])
	}
	for fid := range parents {
		seen := map[int64]bool{}
		cur := fid
		for cur != 0 {
			if seen[cur] {
				return errors.New("版块层级不能形成循环")
			}
			seen[cur] = true
			cur = parents[cur]
		}
	}
	for fid, parent := range parents {
		if _, err := CommonModel.RawExec("UPDATE "+forumTable+" SET parent_fid = ?, display_order = ? WHERE fid = ?", parent, orders[fid], fid); err != nil {
			return err
		}
	}
	InvalidateForumTree()
	return nil
}

// MovableForumOptions 返回用户可把帖子移动到的版块：普通用户为空，超级版主/管理员为全部，版主为自己管理的版块。
func MovableForumOptions(uid int64) []map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT fid, group_id, name, parent_fid FROM " + forumTable + " ORDER BY display_order ASC, fid ASC")
	if err != nil {
		return []map[string]interface{}{}
	}
	out := make([]map[string]interface{}, 0, len(rows))
	all := IsAdminOrSuperModerator(uid)
	fids := ModeratorForumIDs(uid)
	allowed := map[int64]bool{}
	for _, fid := range fids {
		allowed[fid] = true
	}
	for _, row := range rows {
		fid, ok := ToInt64Export(row["fid"])
		if !ok || fid <= 0 || (!all && !allowed[fid]) {
			continue
		}
		out = append(out, map[string]interface{}{"fid": fid, "name": row["name"]})
	}
	return out
}

func nodeInt(v interface{}) int64 {
	if b, ok := v.(bool); ok && b {
		return 1
	}
	return statInt(v)
}

// CreateForum 新增版块，返回新 fid。
func CreateForum(name string, groupID, parentFid int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" || groupID <= 0 {
		return 0, errors.New("版块名称与分组不能为空")
	}
	if parentFid > 0 {
		rows, err := CommonModel.RawQuery("SELECT group_id FROM "+forumTable+" WHERE fid = ?", parentFid)
		if err != nil || len(rows) == 0 {
			return 0, errors.New("父版块不存在")
		}
		if statInt(rows[0]["group_id"]) != groupID {
			return 0, errors.New("不能跨分组新增子版块")
		}
	}
	maxOrderRaw, _ := CommonModel.RawQueryValue("SELECT COALESCE(MAX(display_order),0) FROM "+forumTable+" WHERE group_id = ?", groupID)
	maxOrder, _ := ToInt64Export(maxOrderRaw)
	if _, err := CommonModel.RawExec("INSERT INTO "+forumTable+" (name, group_id, parent_fid, display_order, threads, posts, today_posts, audit_new_threads) VALUES (?,?,?,?,0,0,0,0)", name, groupID, parentFid, maxOrder+1); err != nil {
		return 0, err
	}
	InvalidateForumTree()
	row, err := CommonModel.RawQuery("SELECT fid FROM "+forumTable+" WHERE name = ? AND group_id = ? AND parent_fid = ? ORDER BY fid DESC LIMIT 1", name, groupID, parentFid)
	if err != nil || len(row) == 0 {
		return 0, errors.New("新增成功但未获取到版块编号")
	}
	fid, _ := ToInt64Export(row[0]["fid"])
	return fid, nil
}

// ForumDeleteBlockers 返回删除版块前的前置条件：有无子版块与帖子数。
func ForumDeleteBlockers(fid int64) (int64, int64, error) {
	childRaw, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM "+forumTable+" WHERE parent_fid = ?", fid)
	if err != nil {
		return 0, 0, err
	}
	threadRaw, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM "+threadTable+" WHERE fid = ?", fid)
	if err != nil {
		return 0, 0, err
	}
	childCount, _ := ToInt64Export(childRaw)
	threadCount, _ := ToInt64Export(threadRaw)
	return childCount, threadCount, nil
}

// DeleteForum 删除空版块（无子版块、无帖子）。
func DeleteForum(fid int64) error {
	if fid <= 0 {
		return errors.New("版块参数错误")
	}
	children, threads, err := ForumDeleteBlockers(fid)
	if err != nil {
		return err
	}
	if children > 0 {
		return errors.New("请先删除子版块")
	}
	if threads > 0 {
		return errors.New("版块内还有帖子，不能删除")
	}
	_, err = CommonModel.RawExec("DELETE FROM "+forumTable+" WHERE fid = ?", fid)
	if err == nil {
		InvalidateForumTree()
	}
	return err
}
