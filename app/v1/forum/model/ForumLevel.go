package model

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/SystemParamModel"
)

// 版块访问/发帖等级门槛存在 system_param，避免改动历史 bbs_forum 表结构。
const (
	viewLevelKey  = "forum_view_level_%d"
	postLevelKey  = "forum_post_level_%d"
	MaxForumLevel = 100
)

var levelCache = struct {
	sync.RWMutex
	kv map[string]string
	at time.Time
}{}

func levelKV() map[string]string {
	levelCache.RLock()
	fresh := time.Since(levelCache.at) < 10*time.Second
	kv := levelCache.kv
	levelCache.RUnlock()
	if fresh && kv != nil {
		return kv
	}
	kv = SystemParamModel.Api_KV()
	if kv == nil {
		kv = map[string]string{}
	}
	levelCache.Lock()
	levelCache.kv = kv
	levelCache.at = time.Now()
	levelCache.Unlock()
	return kv
}

func levelOf(kv map[string]string, key string) int {
	n, err := strconv.Atoi(strings.TrimSpace(kv[key]))
	if err != nil || n < 1 {
		return 1
	}
	if n > MaxForumLevel {
		return MaxForumLevel
	}
	return n
}

// ForumLevels 返回版块所需的访问等级与发帖等级（默认 1 级）。
func ForumLevels(fid int64) (view, post int) {
	kv := levelKV()
	return levelOf(kv, fmt.Sprintf(viewLevelKey, fid)), levelOf(kv, fmt.Sprintf(postLevelKey, fid))
}

// SetForumLevels 写入版块等级门槛。
func SetForumLevels(fid int64, view, post int64) error {
	normalize := func(v int64) int64 {
		if v < 1 {
			return 1
		}
		if v > MaxForumLevel {
			return MaxForumLevel
		}
		return v
	}
	if err := SystemParamModel.Api_set_val(fmt.Sprintf(viewLevelKey, fid), strconv.FormatInt(normalize(view), 10)); err != nil {
		return err
	}
	if err := SystemParamModel.Api_set_val(fmt.Sprintf(postLevelKey, fid), strconv.FormatInt(normalize(post), 10)); err != nil {
		return err
	}
	levelCache.Lock()
	levelCache.kv = nil
	levelCache.Unlock()
	return nil
}

// ForumLevelList 后台配置用：全部版块及当前等级门槛。
func ForumLevelList() []map[string]interface{} {
	rows, err := CommonModel.RawQuery("SELECT fid, name FROM bbs_forum ORDER BY fid ASC")
	if err != nil {
		return []map[string]interface{}{}
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, _ := ToInt64Export(row["fid"])
		view, post := ForumLevels(fid)
		out = append(out, map[string]interface{}{
			"fid": fid, "name": row["name"],
			"view_level": view, "post_level": post,
		})
	}
	return out
}

// UserLevel 用户等级：每 100 积分 1 级，1 级起步；未登录返回 0。
func UserLevel(uid int64) int64 {
	if uid <= 0 {
		return 0
	}
	raw, err := CommonModel.RawQueryValue("SELECT credits FROM bbs_member WHERE uid = ?", uid)
	if err != nil {
		return 1
	}
	credits, _ := ToInt64Export(raw)
	return credits/100 + 1
}

// ForumAccessLevel 检查版块访问门槛，返回要求等级与是否允许。
func ForumAccessLevel(uid, fid int64) (int, bool) {
	required, _ := ForumLevels(fid)
	if required <= 1 {
		return required, true
	}
	if uid > 0 && (IsAdminOrSuperModerator(uid) || IsForumModerator(uid, fid)) {
		return required, true
	}
	return required, uid > 0 && UserLevel(uid) >= int64(required)
}

// ForumPostLevel 检查发帖/回帖门槛；发帖必须登录。
func ForumPostLevel(uid, fid int64) (int, bool) {
	_, required := ForumLevels(fid)
	if uid <= 0 {
		return required, false
	}
	if required <= 1 || IsAdminOrSuperModerator(uid) || IsForumModerator(uid, fid) {
		return required, true
	}
	return required, UserLevel(uid) >= int64(required)
}
