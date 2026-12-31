package model

import (
	"strings"

	"main.go/common/BaseModel/CommonModel"
)

// FilterVisibleThreads 在已分页的结果集上按当前用户权限过滤可见主题。
// 特意不改搜索/作者列表 SQL：避免 JOIN 或额外条件导致 bbs_search_index 走不上索引或产生 filesort。
// 结果集上限 ≤50 条，仅按主键 tid 批量补齐审核/阅读等级字段后做内存过滤。
func FilterVisibleThreads(uid int64, list []map[string]interface{}) []map[string]interface{} {
	if len(list) == 0 {
		return list
	}
	vis := map[int64]map[string]interface{}{}
	placeholders := make([]string, 0, len(list))
	args := make([]interface{}, 0, len(list))
	seen := map[int64]bool{}
	for _, row := range list {
		tid, ok := ToInt64Export(row["tid"])
		if !ok || tid <= 0 || seen[tid] {
			continue
		}
		seen[tid] = true
		placeholders = append(placeholders, "?")
		args = append(args, tid)
	}
	if len(args) > 0 {
		rows, err := CommonModel.RawQuery(
			"SELECT tid, author_uid, audit_status, read_level FROM "+threadTable+
				" WHERE tid IN ("+strings.Join(placeholders, ",")+")", args...)
		if err == nil {
			for _, r := range rows {
				if tid, ok := ToInt64Export(r["tid"]); ok {
					vis[tid] = r
				}
			}
		}
	}
	viewer := NewViewer(uid)
	out := make([]map[string]interface{}, 0, len(list))
	for _, row := range list {
		fid, ok := ToInt64Export(row["fid"])
		if !ok || fid <= 0 {
			continue
		}
		if _, allowed := viewer.CanAccess(fid); !allowed {
			continue
		}
		if tid, ok := ToInt64Export(row["tid"]); ok {
			if meta := vis[tid]; meta != nil {
				if v, exists := meta["author_uid"]; exists {
					row["author_uid"] = v
				}
				if v, exists := meta["audit_status"]; exists {
					row["audit_status"] = v
				}
				if v, exists := meta["read_level"]; exists {
					row["read_level"] = v
				}
			}
		}
		if !viewer.CanViewThread(row) || !viewer.CanReadThread(row) {
			continue
		}
		out = append(out, row)
	}
	return out
}
