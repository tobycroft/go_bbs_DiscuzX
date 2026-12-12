package main

import (
	"fmt"
	"log"
	"os"

	"main.go/common/BaseModel/CommonModel"
)

// clean_attachments 把历史采集留下的 /attachment/<bucket>/<md5>.<ext> 永久地址
// 拆成结构化的 aoss_md5 + aoss_bucket，供 /file/ 临时地址按 md5+bucket 签发。
// 可重复执行；--dry-run 只打印将要执行的 SQL。

const batchSize = 100000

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

func main() {
	dryRun := len(os.Args) > 1 && os.Args[1] == "--dry-run"

	col := value("SELECT COUNT(*) AS n FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'bbs_attachment' AND COLUMN_NAME = 'aoss_bucket'")
	if toInt64(col) == 0 {
		sql := "ALTER TABLE bbs_attachment ADD COLUMN aoss_bucket VARCHAR(64) NOT NULL DEFAULT '' AFTER aoss_md5"
		if dryRun {
			fmt.Println("[dry-run]", sql)
		} else if _, err := CommonModel.RawExec(sql); err != nil {
			log.Fatalf("添加 aoss_bucket 失败: %v", err)
		} else {
			fmt.Println("已添加 aoss_bucket 列")
		}
	}

	maxID := toInt64(value("SELECT COALESCE(MAX(id), 0) AS n FROM bbs_attachment"))
	fmt.Printf("附件总数=%d，已有 md5=%d，待清洗最大 id=%d\n",
		toInt64(value("SELECT COUNT(*) AS n FROM bbs_attachment")),
		toInt64(value("SELECT COUNT(*) AS n FROM bbs_attachment WHERE aoss_md5 <> ''")),
		maxID,
	)

	// 按主键分段更新，避免一次性锁住 550 万行。
	const pattern = "/attachment/[A-Za-z0-9_-]+/[0-9a-fA-F]{32}\\."
	src := "COALESCE(NULLIF(remote_url, ''), url)"
	update := "UPDATE bbs_attachment SET " +
		"aoss_bucket = SUBSTRING_INDEX(SUBSTRING_INDEX(" + src + ", '/attachment/', -1), '/', 1), " +
		"aoss_md5 = LOWER(SUBSTRING_INDEX(SUBSTRING_INDEX(SUBSTRING_INDEX(" + src + ", '/attachment/', -1), '/', -1), '.', 1)) " +
		"WHERE id > ? AND id <= ? AND aoss_bucket = '' AND " + src + " REGEXP ?"

	changed := int64(0)
	for from := int64(0); from < maxID; from += batchSize {
		to := from + batchSize
		if to > maxID {
			to = maxID
		}
		if dryRun {
			fmt.Printf("[dry-run] id (%d, %d]\n", from, to)
			continue
		}
		n, err := CommonModel.RawExec(update, from, to, pattern)
		if err != nil {
			log.Fatalf("清洗 id (%d, %d] 失败: %v", from, to, err)
		}
		changed += n
		fmt.Printf("已清洗 id (%d, %d]，本批 %d 行\n", from, to, n)
	}

	fmt.Printf("完成：更新 %d 行；当前有 bucket 的附件 %d 行；无 md5 的历史源站记录 %d 行（无 AOSS 副本，无法签发 file 地址）\n",
		changed,
		toInt64(value("SELECT COUNT(*) AS n FROM bbs_attachment WHERE aoss_bucket <> ''")),
		toInt64(value("SELECT COUNT(*) AS n FROM bbs_attachment WHERE aoss_md5 = ''")),
	)
}
