package CommonModel

import (
	"database/sql"
	"time"

	"main.go/tuuz/database"
)

/**
 * 原生 SQL 助手：gorose IOrm 不暴露 Query/Exec，
 * 聚合查询/多表 JOIN/事务统一走 Engin 底层的 *sql.DB。
 */

// rawQueryDB 只读连接池
func rawQueryDB() *sql.DB {
	return database.Database.GetQueryDB()
}

// rawExecDB 写连接池
func rawExecDB() *sql.DB {
	return database.Database.GetExecuteDB()
}

// RowsToMaps 把 *sql.Rows 转成 []map（datetime 转 string）
func RowsToMaps(rows *sql.Rows) ([]map[string]interface{}, error) {
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, 0, 16)
	for rows.Next() {
		values := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]interface{}, len(cols))
		for i, c := range cols {
			row[c] = normalize(values[i])
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func normalize(v interface{}) interface{} {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	default:
		return v
	}
}

// RawQuery 多行查询 → []map
func RawQuery(sqlStr string, args ...interface{}) ([]map[string]interface{}, error) {
	rows, err := rawQueryDB().Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return RowsToMaps(rows)
}

// RawQueryRow 单值查询
func RawQueryValue(sqlStr string, args ...interface{}) (interface{}, error) {
	var v interface{}
	err := rawQueryDB().QueryRow(sqlStr, args...).Scan(&v)
	return v, err
}

// RawExec 写操作，返回影响行数
func RawExec(sqlStr string, args ...interface{}) (int64, error) {
	res, err := rawExecDB().Exec(sqlStr, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RawInsert 写操作，返回自增主键（用于写入后立即广播完整通知）。
func RawInsert(sqlStr string, args ...interface{}) (int64, error) {
	res, err := rawExecDB().Exec(sqlStr, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
