package model

import (
	"fmt"
	"strconv"
	"time"

	"main.go/common/BaseModel/CommonModel"
	"main.go/extend/Cache"
)

/**
 * SEO Spider 页面原始数据包。
 *
 * 与前端详情接口（buildThreadContent）的区别：
 *  - 前端按 page/limit 分页并即时把 AOSS 引用签成 24h 临时地址，缓存 5 分钟；
 *  - Spider 接口一次输出主贴 + 全部回复，Redis 里只保存数据库原样内容
 *    （正文保留 aoss://bucket/md5 引用，不做 MD5 计算、不存签名 URL），
 *    输出 HTML 时再按引用里的 md5 批量签发临时地址。
 *
 * 这样同一份 Redis 数据可长期复用，写入时只需 InvalidateThread(tid) 失效一次，
 * 且不会因临时图片地址过期而让搜索引擎抓到死链。
 */

const (
	spiderThreadKeyPrefix = "seo:spider:thread:"
	spiderForumKeyPrefix  = "seo:spider:forum:"
	spiderHomeKey         = "seo:spider:home"

	// Spider 缓存在线时限；写帖/回复/编辑/审核/删除会主动失效，TTL 仅作兜底。
	spiderThreadTTL = 6 * time.Hour
	spiderListTTL   = 30 * time.Minute

	// 单帖最多输出的楼层数，防止异常超大主题把 Spider 响应打爆。
	spiderMaxPosts = 2000
)

// SpiderPostData 楼层原始正文与元数据（不含签名地址）。
type SpiderPostData struct {
	Pid         int64  `json:"pid"`
	Position    int64  `json:"position"`
	AuthorName  string `json:"author_name"`
	Dateline    string `json:"dateline"`
	Subject     string `json:"subject"`
	ContentHTML string `json:"content_html"`
}

// SpiderAttachmentData 附件引用，只保留 bucket+md5，输出时再签发。
type SpiderAttachmentData struct {
	ID         int64  `json:"id"`
	PID        int64  `json:"pid"`
	Name       string `json:"name"`
	AossMD5    string `json:"aoss_md5"`
	AossBucket string `json:"aoss_bucket"`
}

// SpiderThreadData 主题原始数据包：主贴 + 全部回复 + 附件，全部来自数据库原样内容。
type SpiderThreadData struct {
	Tid         int64                  `json:"tid"`
	Fid         int64                  `json:"fid"`
	Title       string                 `json:"title"`
	TypeName    string                 `json:"type_name"`
	AuthorName  string                 `json:"author_name"`
	Dateline    string                 `json:"dateline"`
	LastPost    string                 `json:"lastpost"`
	Replies     int64                  `json:"replies"`
	Views       int64                  `json:"views"`
	ContentHTML string                 `json:"content_html"`
	Posts       []SpiderPostData       `json:"posts"`
	Attachments []SpiderAttachmentData `json:"attachments"`
}

// SpiderListItem Sitemap / 版块页展示用的主题条目。
type SpiderListItem struct {
	Tid        int64  `json:"tid"`
	Title      string `json:"title"`
	AuthorName string `json:"author_name"`
	Dateline   string `json:"dateline"`
	LastPost   string `json:"lastpost"`
	Replies    int64  `json:"replies"`
	Views      int64  `json:"views"`
}

// SpiderForumItem 首页展示用的版块条目。
type SpiderForumItem struct {
	Fid         int64  `json:"fid"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Threads     int64  `json:"threads"`
	Posts       int64  `json:"posts"`
}

func spiderThreadKey(tid int64) string {
	return spiderThreadKeyPrefix + strconv.FormatInt(tid, 10)
}

func spiderForumKey(fid int64) string {
	return spiderForumKeyPrefix + strconv.FormatInt(fid, 10)
}

// InvalidateSpiderThread 失效单个主题的 Spider 原始数据包。
func InvalidateSpiderThread(tid int64) {
	if tid <= 0 {
		return
	}
	Cache.Del(spiderThreadKey(tid))
}

// LoadSpiderThread 优先读 Redis 原始数据包，未命中则从 MySQL 构建并回填。
// 只返回 sitemap 收录范围内的公开主题；不存在或无权访问返回 nil。
// 缓存命中也必须复核版块权限：后台调整 view_scope / view_level 后，
// 6 小时的 Spider 缓存不能成为绕过权限泄露正文与附件的通道。
func LoadSpiderThread(tid int64) *SpiderThreadData {
	if tid <= 0 {
		return nil
	}
	viewer := NewViewer(0)
	var data SpiderThreadData
	if Cache.GetJSON(spiderThreadKey(tid), &data) && data.Tid == tid {
		if !spiderThreadAllowed(viewer, &data) {
			return nil
		}
		return &data
	}
	dataPtr := buildSpiderThread(tid)
	if !spiderThreadAllowed(viewer, dataPtr) {
		return nil
	}
	Cache.SetJSON(spiderThreadKey(tid), dataPtr, spiderThreadTTL)
	return dataPtr
}

// spiderThreadAllowed 按游客权限判断 Spider 主题数据包是否可输出；
// 缓存命中与回源构建共用同一判定，避免缓存成为权限绕过通道。
func spiderThreadAllowed(viewer *Viewer, data *SpiderThreadData) bool {
	if data == nil || data.Fid <= 0 {
		return false
	}
	_, allowed := viewer.CanAccess(data.Fid)
	return allowed
}

// spiderHomeAllowed 按游客权限过滤 Spider 首页缓存列表。
func spiderHomeAllowed(viewer *Viewer, items []SpiderForumItem) []SpiderForumItem {
	out := make([]SpiderForumItem, 0, len(items))
	for _, item := range items {
		if _, allowed := viewer.CanAccess(item.Fid); allowed {
			out = append(out, item)
		}
	}
	return out
}

// buildSpiderThread 一次性从数据库读取主题、主贴正文、全部楼层正文与附件引用。
func buildSpiderThread(tid int64) *SpiderThreadData {
	rows, err := CommonModel.RawQuery(
		"SELECT tid, fid, title, type_name, author_name, dateline, lastpost, replies, views, displayorder, audit_status, read_level, only_author FROM "+
			threadTable+" WHERE tid = ? AND displayorder >= 0 AND audit_status = 1 AND read_level <= 0 LIMIT 1", tid)
	if err != nil || len(rows) == 0 {
		return nil
	}
	thread := rows[0]
	fid, ok := ToInt64Export(thread["fid"])
	if !ok || fid <= 0 {
		return nil
	}
	// 与 sitemap 收录条件一致：游客不能访问的版块不给 Spider 输出。
	if _, allowed := NewViewer(0).CanAccess(fid); !allowed {
		return nil
	}

	data := &SpiderThreadData{
		Tid:        tid,
		Fid:        fid,
		Title:      spiderStr(thread["title"]),
		TypeName:   spiderStr(thread["type_name"]),
		AuthorName: spiderStr(thread["author_name"]),
		Dateline:   spiderStr(thread["dateline"]),
		LastPost:   spiderStr(thread["lastpost"]),
		Replies:    spiderInt(thread["replies"]),
		Views:      spiderInt(thread["views"]),
		Posts:      []SpiderPostData{},
		Attachments: []SpiderAttachmentData{},
	}

	// 主贴正文：原样保留 aoss://bucket/md5 引用。
	fieldRows, err := CommonModel.RawQuery("SELECT content_html FROM "+threadFieldTable+" WHERE tid = ? LIMIT 1", tid)
	if err == nil && len(fieldRows) > 0 {
		data.ContentHTML = spiderStr(fieldRows[0]["content_html"])
	}

	// 「此帖仅作者可见」对游客只公开首帖，与前端 maskOnlyAuthorContent 保持一致。
	onlyAuthor := spiderInt(thread["only_author"]) == 1
	postRows, err := CommonModel.RawQuery(
		"SELECT pid, position, author_name, dateline, subject FROM "+postTable+
			" WHERE tid = ? ORDER BY position ASC LIMIT ?", tid, spiderMaxPosts)
	if err == nil {
		pids := make([]interface{}, 0, len(postRows))
		for _, p := range postRows {
			pid, ok := ToInt64Export(p["pid"])
			if !ok || pid <= 0 {
				continue
			}
			position := spiderInt(p["position"])
			if onlyAuthor && position > 1 {
				continue
			}
			pids = append(pids, pid)
			data.Posts = append(data.Posts, SpiderPostData{
				Pid:        pid,
				Position:   position,
				AuthorName: spiderStr(p["author_name"]),
				Dateline:   spiderStr(p["dateline"]),
				Subject:    spiderStr(p["subject"]),
			})
		}
		// 批量取楼层正文，避免逐楼层查库。
		if len(pids) > 0 {
			fields := Api_post_fields(pids)
			for i := range data.Posts {
				if f := fields[data.Posts[i].Pid]; f != nil {
					data.Posts[i].ContentHTML = spiderStr(f["content_html"])
				}
			}
		}
	}

	attachRows, err := CommonModel.RawQuery(
		"SELECT id, pid, name, aoss_md5, aoss_bucket FROM "+attachTable+
			" WHERE tid = ? AND aoss_md5 <> '' ORDER BY id ASC", tid)
	if err == nil {
		visiblePIDs := make(map[int64]bool, len(data.Posts))
		for _, p := range data.Posts {
			visiblePIDs[p.Pid] = true
		}
		for _, a := range attachRows {
			pid := spiderInt(a["pid"])
			if onlyAuthor && !visiblePIDs[pid] {
				continue
			}
			data.Attachments = append(data.Attachments, SpiderAttachmentData{
				ID:         spiderInt(a["id"]),
				PID:        pid,
				Name:       spiderStr(a["name"]),
				AossMD5:    spiderStr(a["aoss_md5"]),
				AossBucket: spiderStr(a["aoss_bucket"]),
			})
		}
	}
	return data
}

// LoadSpiderForum 读取公开版块可索引的主题列表（Redis 缓存，未命中回源并回填）。
// 权限检查放在缓存读取之前，命中缓存同样受当前 view_scope / view_level 约束。
func LoadSpiderForum(fid int64) (string, []SpiderListItem) {
	if fid <= 0 {
		return "", nil
	}
	if _, allowed := NewViewer(0).CanAccess(fid); !allowed {
		return "", nil
	}
	var cached struct {
		Name  string           `json:"name"`
		Items []SpiderListItem `json:"items"`
	}
	if Cache.GetJSON(spiderForumKey(fid), &cached) {
		return cached.Name, cached.Items
	}
	rows, err := CommonModel.RawQuery("SELECT name FROM "+forumTable+" WHERE fid = ? LIMIT 1", fid)
	if err != nil || len(rows) == 0 {
		return "", nil
	}
	name := spiderStr(rows[0]["name"])
	items := []SpiderListItem{}
	threadRows, err := CommonModel.RawQuery(
		"SELECT tid, title, author_name, dateline, lastpost, replies, views FROM "+threadTable+
			" WHERE fid = ? AND displayorder >= 0 AND audit_status = 1 AND read_level <= 0 ORDER BY tid DESC LIMIT 100", fid)
	if err == nil {
		for _, r := range threadRows {
			items = append(items, SpiderListItem{
				Tid:        spiderInt(r["tid"]),
				Title:      spiderStr(r["title"]),
				AuthorName: spiderStr(r["author_name"]),
				Dateline:   spiderStr(r["dateline"]),
				LastPost:   spiderStr(r["lastpost"]),
				Replies:    spiderInt(r["replies"]),
				Views:      spiderInt(r["views"]),
			})
		}
	}
	Cache.SetJSON(spiderForumKey(fid), map[string]interface{}{"name": name, "items": items}, spiderListTTL)
	return name, items
}

// LoadSpiderHome 读取首页公开版块列表（Redis 缓存）。
// 缓存命中时同样按当前游客权限过滤，避免权限收紧后首页仍列出受限版块。
func LoadSpiderHome() []SpiderForumItem {
	var items []SpiderForumItem
	if Cache.GetJSON(spiderHomeKey, &items) {
		return spiderHomeAllowed(NewViewer(0), items)
	}
	rows, err := CommonModel.RawQuery("SELECT fid, name, description, threads, posts FROM "+forumTable+" ORDER BY display_order ASC, fid ASC LIMIT 200")
	if err != nil {
		return nil
	}
	items = []SpiderForumItem{}
	viewer := NewViewer(0)
	for _, r := range rows {
		fid := spiderInt(r["fid"])
		if fid <= 0 {
			continue
		}
		if _, allowed := viewer.CanAccess(fid); !allowed {
			continue
		}
		items = append(items, SpiderForumItem{
			Fid:         fid,
			Name:        spiderStr(r["name"]),
			Description: spiderStr(r["description"]),
			Threads:     spiderInt(r["threads"]),
			Posts:       spiderInt(r["posts"]),
		})
	}
	Cache.SetJSON(spiderHomeKey, items, spiderListTTL)
	return items
}

// InvalidateSpiderLists 版块/主题权限或元数据变化时失效首页与版块列表缓存。
func InvalidateSpiderLists() {
	Cache.Del(spiderHomeKey)
}

// InvalidateSpiderForum 失效单个版块的 Spider 列表缓存（权限门槛变更时调用）。
func InvalidateSpiderForum(fid int64) {
	if fid > 0 {
		Cache.Del(spiderForumKey(fid))
	}
	InvalidateSpiderLists()
}

func spiderStr(v interface{}) string {
	if v == nil {
		return ""
	}
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return fmt.Sprint(v)
}

func spiderInt(v interface{}) int64 {
	n, _ := ToInt64Export(v)
	return n
}
