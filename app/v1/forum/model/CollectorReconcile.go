package model

import (
	"fmt"
	"strings"
)

// MissingThreadTIDs 返回传入 tid 中论坛 bbs_thread 里不存在的那些。
// 供采集端全量对账：本地标记 forum_synced=1 但论坛实际没有的主题需要重推。
// 论坛 tid 与采集端 tid 共用同一编号，不需要经过 bbs_source_map 映射。
func MissingThreadTIDs(tids []int64) ([]int64, error) {
	if len(tids) == 0 {
		return nil, nil
	}
	db, err := collectorExecDB()
	if err != nil {
		return nil, err
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(tids)), ",")
	args := make([]interface{}, len(tids))
	for i, tid := range tids {
		args[i] = tid
	}
	rows, err := db.Query(`SELECT tid FROM bbs_thread WHERE tid IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("查询论坛主题失败: %w", err)
	}
	defer rows.Close()
	exists := make(map[int64]bool, len(tids))
	for rows.Next() {
		var tid int64
		if err := rows.Scan(&tid); err != nil {
			return nil, fmt.Errorf("读取论坛主题 tid 失败: %w", err)
		}
		exists[tid] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历论坛主题失败: %w", err)
	}
	missing := make([]int64, 0)
	for _, tid := range tids {
		if !exists[tid] {
			missing = append(missing, tid)
		}
	}
	return missing, nil
}
