package model

import (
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

// Api_stats 站点统计（冗余计数求和，不实时 COUNT 大表）
func Api_stats() map[string]interface{} {
	ret := map[string]interface{}{}
	ret["today_posts"] = 0
	if v, err := CommonModel.RawQueryValue("SELECT COALESCE(SUM(threads),0) FROM bbs_forum"); err == nil {
		ret["threads"] = v
	} else {
		ret["threads"] = 0
	}
	if v, err := CommonModel.RawQueryValue("SELECT COALESCE(SUM(posts),0) FROM bbs_forum"); err == nil {
		ret["posts"] = v
	} else {
		ret["posts"] = 0
	}
	if v, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_member"); err == nil {
		ret["members"] = v
	} else {
		ret["members"] = 0
	}
	return ret
}
