package model

import (
	"strconv"

	"main.go/extend/Cache"
)

/**
 * 版块级「有新帖」提示。
 *
 * 判定单位是「新主题」而不是「新回复」：
 *   - 全局版本 forum:newthread:ver 是 hash(fid -> 递增计数)，只在真正新建主题时 +1；
 *   - 每人已读 forum:read:{uid} 是 hash(fid -> 已读版本)，进入版块后推到当前版本；
 *   - 版本高于已读版本即亮标。Redis 不可用时由 Cache 层退化为进程内副本，不影响接口。
 *
 * 首次上线没有历史版本，所有人默认已读；只有上线后新进的主题会亮标。
 */

const (
	cacheKeyForumNewThreadVersion = "forum:newthread:ver"
	forumReadKeyPrefix            = "forum:read:"
)

// MarkForumNewThread 版块新建主题时递增全局版本；回复不调用，因此不会触发角标。
func MarkForumNewThread(fid int64) {
	if fid <= 0 {
		return
	}
	Cache.HashIncr(cacheKeyForumNewThreadVersion, strconv.FormatInt(fid, 10))
}

// ForumNewThreadVersions 返回各版块当前新帖版本。
func ForumNewThreadVersions() map[string]int64 {
	return Cache.HashGetAllInt(cacheKeyForumNewThreadVersion)
}

// ForumReadVersions 返回指定用户各版块的已读版本；游客一律视为已读。
func ForumReadVersions(uid int64) map[string]int64 {
	if uid <= 0 {
		return map[string]int64{}
	}
	return Cache.HashGetAllInt(forumReadKeyPrefix + strconv.FormatInt(uid, 10))
}

// MarkForumRead 把用户在该版块的已读版本推到当前版本。
func MarkForumRead(uid, fid int64) {
	if uid <= 0 || fid <= 0 {
		return
	}
	field := strconv.FormatInt(fid, 10)
	versions := Cache.HashGetAllInt(cacheKeyForumNewThreadVersion)
	Cache.HashSetInt(forumReadKeyPrefix+strconv.FormatInt(uid, 10), field, versions[field])
}

// ForumNewThreadCount 返回该版块用户未读的新主题数。
// 直接取「全局新主题版本 - 已读版本」的差，纯内存减法、零额外 Redis 命令；
// Redis 数据丢失时两个 hash 均为空，差值自然为 0（视为无更新）。
func ForumNewThreadCount(fid int64, versions, seen map[string]int64) int64 {
	if fid <= 0 {
		return 0
	}
	field := strconv.FormatInt(fid, 10)
	n := versions[field] - seen[field]
	if n < 0 {
		return 0
	}
	return n
}

// ForumHasNewThread 判断该版块是否有用户未读的新主题。
func ForumHasNewThread(fid int64, versions, seen map[string]int64) bool {
	return ForumNewThreadCount(fid, versions, seen) > 0
}
