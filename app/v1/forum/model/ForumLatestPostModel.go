package model

import (
	"fmt"
	"strings"

	"main.go/common/BaseModel/CommonModel"
	"main.go/extend/Cache"
)

/**
 * 板块右侧「最新帖子」独立接口。
 *
 * 与版块树 /tree 解耦：前端在板块行预留位置，单独请求本接口并异步填充，
 * 本接口异常时不影响版块列表主流程。
 *
 * Redis 优化：
 *  - 全站所有板块的最新帖打包成一个 key，读命中即为 1 次 Redis GET、0 次 DB 查询；
 *  - DashboardRefresher 定时刷新与写操作去抖刷新都会重建这份缓存（SetJSONPersist），
 *    保证发帖/回复后及时更新；缓存未命中时回源一次并回填，避免冷启动空白；
 *  - 查询失败只返回空对象，绝不向前端报错。
 */
const cacheKeyForumLatestPosts = "forum:latest-posts"

// ForumLatestPost 是单个板块右侧展示的最新帖摘要。
type ForumLatestPost struct {
	TID    int64  `json:"tid"`
	FID    int64  `json:"fid"`
	Title  string `json:"title"`
	Author string `json:"author"`
	Time   string `json:"time"` // YYYY-MM-DD HH:mm:ss，前端统一格式化
}

// statText 把 RawQuery 返回的 []byte / string / nil 安全转成字符串。
func statText(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}

// buildForumLatestPosts 一次 SQL 聚合出每个板块最新的一篇主题，按 fid 去重。
// 子查询刻意不加 displayorder 条件，让 MySQL 走 idx_fid_lastpost 的松散索引扫描
// （Using index for group-by，只扫板块数级别的行）；外层再按 idx_fid_lastpost 精确回表，
// 并过滤 displayorder >= 0 排除已删除帖。实测 79 万行表耗时约 2.6ms，避免逐板块 N+1 查询。
func buildForumLatestPosts() (map[string]ForumLatestPost, error) {
	rows, err := CommonModel.RawQuery(`
		SELECT t.fid, t.tid, t.title, t.lastposter, t.lastpost, t.author_name
		FROM bbs_thread t
		INNER JOIN (
			SELECT fid, MAX(lastpost) AS max_lastpost
			FROM bbs_thread
			GROUP BY fid
		) m ON m.fid = t.fid AND m.max_lastpost = t.lastpost
		WHERE t.displayorder >= 0
		ORDER BY t.tid DESC`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]ForumLatestPost, len(rows))
	for _, r := range rows {
		fid := statInt(r["fid"])
		if fid <= 0 {
			continue
		}
		key := fmt.Sprint(fid)
		if _, exists := out[key]; exists {
			continue // 同一 fid 同一 lastpost 多条时，取 tid 最大的一条
		}
		author := strings.TrimSpace(statText(r["lastposter"]))
		if author == "" {
			author = strings.TrimSpace(statText(r["author_name"]))
		}
		out[key] = ForumLatestPost{
			TID:    statInt(r["tid"]),
			FID:    fid,
			Title:  statText(r["title"]),
			Author: author,
			Time:   statText(r["lastpost"]),
		}
	}
	return propagateForumLatestPosts(out, forumParentMap()), nil
}

// forumParentMap 读取板块父子关系，用于把只有子分区的容器板块补上最新帖。
func forumParentMap() map[int64]int64 {
	parents := map[int64]int64{}
	rows, err := CommonModel.RawQuery(`SELECT fid, parent_fid FROM bbs_forum WHERE parent_fid > 0`)
	if err != nil {
		return parents
	}
	for _, r := range rows {
		fid, pid := statInt(r["fid"]), statInt(r["parent_fid"])
		if fid > 0 && pid > 0 {
			parents[fid] = pid
		}
	}
	return parents
}

// propagateForumLatestPosts 把子版块的最新帖向上冒泡到父版块：
// 父版块自身没有主题帖（容器版块）时，显示其下所有后代中 lastpost 最新的一篇；
// 父版块自己也有帖时同样取父子中更新的那篇，与 Discuz「最后发表」语义一致。
// bbs_thread.lastpost 为 datetime，格式化后定长 YYYY-MM-DD HH:mm:ss，可直接按字符串比较。
func propagateForumLatestPosts(posts map[string]ForumLatestPost, parents map[int64]int64) map[string]ForumLatestPost {
	out := make(map[string]ForumLatestPost, len(posts))
	for key, post := range posts {
		out[key] = post
	}
	for _, post := range posts {
		if post.FID <= 0 || post.Time == "" {
			continue
		}
		seen := map[int64]bool{post.FID: true}
		for pid := parents[post.FID]; pid > 0 && !seen[pid]; pid = parents[pid] {
			seen[pid] = true
			pkey := fmt.Sprint(pid)
			existing, ok := out[pkey]
			if !ok || post.Time > existing.Time {
				out[pkey] = post
			}
		}
	}
	return out
}

// RefreshForumLatestPosts 重建并写入 Redis 缓存；失败时保留旧值。
func RefreshForumLatestPosts() {
	posts, err := buildForumLatestPosts()
	if err != nil || len(posts) == 0 {
		return
	}
	Cache.SetJSONPersist(cacheKeyForumLatestPosts, posts)
}

// Api_forum_latest_posts 读取全站板块最新帖（key 为 fid 字符串）。
// 优先走 Redis；未命中回源一次并回填，任何失败都返回空对象。
// 共享缓存按当前用户权限过滤后再返回，避免泄露受限板块的最新帖标题。
func Api_forum_latest_posts(viewer *Viewer) map[string]ForumLatestPost {
	posts := map[string]ForumLatestPost{}
	if Cache.GetJSON(cacheKeyForumLatestPosts, &posts) && len(posts) > 0 {
		return FilterForumLatestPosts(viewer, posts)
	}
	built, err := buildForumLatestPosts()
	if err != nil {
		return map[string]ForumLatestPost{}
	}
	if len(built) > 0 {
		Cache.SetJSONPersist(cacheKeyForumLatestPosts, built)
		return FilterForumLatestPosts(viewer, built)
	}
	return posts
}
