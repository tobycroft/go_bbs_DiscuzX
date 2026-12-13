package model

import (
	"strings"
	"sync"
	"time"
	"unicode"

	"main.go/common/BaseModel/CommonModel"
)

const searchTable = "bbs_search_index"

var backfillOnce sync.Once

// EnsureSearchTables 幂等创建全文倒排索引表。
func EnsureSearchTables() {
	_, _ = CommonModel.RawExec(`CREATE TABLE IF NOT EXISTS bbs_search_index (
		token VARCHAR(64) NOT NULL,
		tid BIGINT UNSIGNED NOT NULL,
		weight TINYINT NOT NULL DEFAULT 1,
		PRIMARY KEY (token, tid),
		KEY idx_tid (tid)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
}

// tokenize 中文按单字+双字，英文数字按单词。关键词最多取 32 个 token，正文最多 300 个。
func tokenize(text string, max int) []string {
	lower := strings.ToLower(text)
	runes := []rune(lower)
	out := []string{}
	seen := map[string]bool{}
	add := func(token string) bool {
		token = strings.TrimSpace(token)
		if token == "" || len([]byte(token)) > 64 || seen[token] {
			return false
		}
		seen[token] = true
		out = append(out, token)
		return len(out) < max
	}
	word := []rune{}
	han := []rune{}
	flushWord := func() bool {
		if len(word) > 0 {
			if !add(string(word)) {
				return false
			}
			word = word[:0]
		}
		return true
	}
	flushHan := func() bool {
		for i, r := range han {
			if !add(string(r)) {
				return false
			}
			if i+1 < len(han) && !add(string(han[i:i+2])) {
				return false
			}
		}
		han = han[:0]
		return true
	}
	for _, r := range runes {
		if unicode.Is(unicode.Han, r) {
			if !flushWord() {
				return out
			}
			han = append(han, r)
			continue
		}
		if !flushHan() {
			return out
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			word = append(word, r)
		} else if !flushWord() {
			return out
		}
	}
	if !flushHan() || !flushWord() {
		return out
	}
	return out
}

// IndexThread 重建一个主题的搜索索引（标题权重更高）。
func IndexThread(tid int64, title, content string) {
	if tid <= 0 {
		return
	}
	_, _ = CommonModel.RawExec("DELETE FROM "+searchTable+" WHERE tid = ?", tid)
	insertTokens(tid, title, 3, 120)
	insertTokens(tid, content, 1, 300)
}

func insertTokens(tid int64, text string, weight, max int) {
	tokens := tokenize(text, max)
	for start := 0; start < len(tokens); start += 80 {
		end := start + 80
		if end > len(tokens) {
			end = len(tokens)
		}
		chunk := tokens[start:end]
		placeholders := make([]string, 0, len(chunk))
		args := make([]interface{}, 0, len(chunk)*3)
		for _, token := range chunk {
			placeholders = append(placeholders, "(?,?,?)")
			args = append(args, token, tid, weight)
		}
		_, _ = CommonModel.RawExec("INSERT IGNORE INTO "+searchTable+" (token,tid,weight) VALUES "+strings.Join(placeholders, ","), args...)
	}
}

// Search 全文搜索：按命中 token 数排序，再按 tid 倒序。
func Search(keyword string, fid, beforeTid, limit int64) []map[string]interface{} {
	tokens := tokenize(keyword, 32)
	if len(tokens) == 0 {
		return []map[string]interface{}{}
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	placeholders := make([]string, len(tokens))
	args := make([]interface{}, 0, len(tokens)+3)
	for i, token := range tokens {
		placeholders[i] = "?"
		args = append(args, token)
	}
	sql := `SELECT t.tid, t.fid, t.type_name, t.title, t.author_name, t.dateline, t.lastpost,
		t.replies, t.views, t.likes, COUNT(DISTINCT i.token) AS score,
		SUM(i.weight) AS weight
		FROM bbs_search_index i JOIN bbs_thread t ON t.tid = i.tid
		WHERE i.token IN (` + strings.Join(placeholders, ",") + `) AND t.displayorder >= 0`
	if fid > 0 {
		sql += " AND t.fid = ?"
		args = append(args, fid)
	}
	if beforeTid > 0 {
		sql += " AND t.tid < ?"
		args = append(args, beforeTid)
	}
	sql += " GROUP BY t.tid ORDER BY score DESC, weight DESC, t.tid DESC LIMIT ?"
	args = append(args, limit)
	rows, err := CommonModel.RawQuery(sql, args...)
	if err != nil {
		return []map[string]interface{}{}
	}
	return rows
}

// StartSearchBackfill 后台分批补历史索引，不阻塞启动。
func StartSearchBackfill() {
	backfillOnce.Do(func() {
		go func() {
			var last int64
			for {
				rows, err := CommonModel.RawQuery(`SELECT t.tid, t.title, COALESCE(f.content_text,'') AS content_text
					FROM bbs_thread t LEFT JOIN bbs_threadfield f ON f.tid = t.tid
					WHERE t.tid > ? ORDER BY t.tid LIMIT 200`, last)
				if err != nil || len(rows) == 0 {
					return
				}
				var maxTid int64
				for _, row := range rows {
					tid, ok := ToInt64Export(row["tid"])
					if !ok {
						continue
					}
					title, _ := row["title"].(string)
					content, _ := row["content_text"].(string)
					IndexThread(tid, title, content)
					maxTid = tid
				}
				if maxTid <= last {
					return
				}
				last = maxTid
				time.Sleep(50 * time.Millisecond)
			}
		}()
	})
}
