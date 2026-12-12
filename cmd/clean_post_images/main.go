package main

import (
	"fmt"
	"log"
	"os"

	"main.go/common/BaseModel/CommonModel"
)

// clean_post_images 把富文本正文里写死的永久 attachment 地址清洗成 aoss://<bucket>/<md5> 引用。
// 展示层再按 bucket+md5 现签临时地址，正文不再存任何带域名/签名的 URL。
// 可重复执行（已是引用的行不会再被匹配）；--dry-run 只统计将要更新的行数。

const batchSize = 50000

// 与 AossTempUrl.aossURLRe 保持一致；用 [.] 避免 Go/SQL 两层反斜杠转义。
const urlPattern = `https?://image[.]tuuz[.]cc(?::[0-9]+)?/attachment/([A-Za-z0-9_-]+)/([0-9a-fA-F]{32})[.][A-Za-z0-9]+`
const rowPattern = `https?://image[.]tuuz[.]cc(?::[0-9]+)?/attachment/`
const refReplacement = `aoss://\1/\2`

func toInt64(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		var n int64
		for _, c := range string(x) {
			if c < '0' || c > '9' {
				return 0
			}
			n = n*10 + int64(c-'0')
		}
		return n
	case string:
		var n int64
		for _, c := range x {
			if c < '0' || c > '9' {
				return 0
			}
			n = n*10 + int64(c-'0')
		}
		return n
	}
	return 0
}

func value(sql string, args ...interface{}) interface{} {
	rows, err := CommonModel.RawQuery(sql, args...)
	if err != nil || len(rows) == 0 {
		return nil
	}
	for _, v := range rows[0] {
		return v
	}
	return nil
}

type target struct {
	table string
	key   string
}

func main() {
	dryRun := len(os.Args) > 1 && os.Args[1] == "--dry-run"
	targets := []target{
		{table: "bbs_postfield", key: "pid"},
		{table: "bbs_threadfield", key: "tid"},
	}

	grand := int64(0)
	for _, t := range targets {
		maxID := toInt64(value("SELECT COALESCE(MAX(" + t.key + "),0) AS n FROM " + t.table))
		fmt.Printf("[%s] 最大主键=%d\n", t.table, maxID)
		changed := int64(0)
		for from := int64(0); from < maxID; from += batchSize {
			to := from + batchSize
			if to > maxID {
				to = maxID
			}
			where := t.key + " > ? AND " + t.key + " <= ? AND content_html REGEXP ?"
			if dryRun {
				n := toInt64(value("SELECT COUNT(*) AS n FROM "+t.table+" WHERE "+where, from, to, rowPattern))
				changed += n
				if n > 0 {
					fmt.Printf("  [dry-run] (%d,%d] 待清洗 %d 行\n", from, to, n)
				}
				continue
			}
			sql := "UPDATE " + t.table +
				" SET content_html = REGEXP_REPLACE(content_html, ?, ?) WHERE " + where
			n, err := CommonModel.RawExec(sql, urlPattern, refReplacement, from, to, rowPattern)
			if err != nil {
				log.Fatalf("[%s] 清洗 (%d,%d] 失败: %v", t.table, from, to, err)
			}
			changed += n
			if n > 0 {
				fmt.Printf("  (%d,%d] 已清洗 %d 行\n", from, to, n)
			}
		}
		fmt.Printf("[%s] 完成：%s %d 行\n", t.table, map[bool]string{true: "待清洗", false: "已清洗"}[dryRun], changed)
		grand += changed
	}
	fmt.Printf("总计：%s %d 行\n", map[bool]string{true: "待清洗", false: "已清洗"}[dryRun], grand)
}
