package model

import (
	"fmt"
	"strings"

	"main.go/common/BaseModel/CommonModel"
)

const reportTable = "bbs_report"

// EnsureReportTable 幂等创建举报表。
func EnsureReportTable() {
	_, _ = CommonModel.RawExec(`CREATE TABLE IF NOT EXISTS bbs_report (
		id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
		tid BIGINT UNSIGNED NOT NULL,
		pid BIGINT UNSIGNED NOT NULL DEFAULT 0,
		fid BIGINT UNSIGNED NOT NULL,
		reporter_uid BIGINT UNSIGNED NOT NULL,
		reason VARCHAR(200) NOT NULL,
		status TINYINT NOT NULL DEFAULT 0,
		handled_by BIGINT UNSIGNED NOT NULL DEFAULT 0,
		dateline DATETIME NOT NULL,
		handled_at DATETIME NULL,
		PRIMARY KEY (id),
		KEY idx_status_fid (status, fid),
		KEY idx_tid (tid)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
}

// CreateReport 同一用户对同一主题/楼层只保留一条待处理举报。
func CreateReport(uid, tid, pid, fid int64, reason string) bool {
	if uid <= 0 || tid <= 0 || fid <= 0 || strings.TrimSpace(reason) == "" {
		return false
	}
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		reason = string([]rune(reason)[:200])
	}
	_, err := CommonModel.RawExec(
		"INSERT INTO "+reportTable+" (tid, pid, fid, reporter_uid, reason, dateline) VALUES (?,?,?,?,?,NOW())",
		tid, pid, fid, uid, reason)
	return err == nil
}

// HasPendingReport 判断同一用户是否已对同一主题/楼层提交待处理举报。
func HasPendingReport(uid, tid, pid int64) bool {
	if uid <= 0 || tid <= 0 {
		return true
	}
	rows, err := CommonModel.RawQuery("SELECT id FROM "+reportTable+" WHERE reporter_uid = ? AND tid = ? AND pid = ? AND status = 0 LIMIT 1", uid, tid, pid)
	return err == nil && len(rows) > 0
}

// ReportList 按用户管理范围返回举报；管理员与超级版主看全部，版主只看自己版块。
func ReportList(uid int64) []map[string]interface{} {
	args := []interface{}{}
	where := "1 = 1"
	if !IsAdminOrSuperModerator(uid) {
		fids := ModeratorForumIDs(uid)
		if len(fids) == 0 {
			return []map[string]interface{}{}
		}
		parts := make([]string, 0, len(fids))
		for _, fid := range fids {
			parts = append(parts, "?")
			args = append(args, fid)
		}
		where += " AND r.fid IN (" + strings.Join(parts, ",") + ")"
	}
	sql := "SELECT r.id, r.tid, r.pid, r.fid, r.reporter_uid, m.username AS reporter_name, t.title, r.reason, r.status, r.handled_by, r.dateline, r.handled_at FROM " + reportTable +
		" r LEFT JOIN bbs_member m ON m.uid = r.reporter_uid LEFT JOIN bbs_thread t ON t.tid = r.tid WHERE " + where +
		" ORDER BY r.status ASC, r.id DESC LIMIT 200"
	rows, err := CommonModel.RawQuery(sql, args...)
	if err != nil {
		return []map[string]interface{}{}
	}
	return rows
}

// HandleReport 按管理范围处理举报；status 1=确认处理 2=忽略。
func HandleReport(uid, id, status int64) bool {
	if uid <= 0 || id <= 0 || (status != 1 && status != 2) {
		return false
	}
	rows, err := CommonModel.RawQuery("SELECT fid FROM "+reportTable+" WHERE id = ?", id)
	if err != nil || len(rows) == 0 {
		return false
	}
	fid, ok := ToInt64Export(rows[0]["fid"])
	if !ok || !CanModerateReport(uid, fid) {
		return false
	}
	_, err = CommonModel.RawExec("UPDATE "+reportTable+" SET status = ?, handled_by = ?, handled_at = NOW() WHERE id = ?", status, uid, id)
	return err == nil
}

// ForumName 后台列表展示用版块名。
func ReportForumName(fid int64) string {
	rows, err := CommonModel.RawQuery("SELECT name FROM bbs_forum WHERE fid = ?", fid)
	if err != nil || len(rows) == 0 {
		return fmt.Sprintf("版块 %d", fid)
	}
	name, _ := rows[0]["name"].(string)
	return name
}
