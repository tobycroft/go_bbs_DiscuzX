package PerfModel

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/tobycroft/gorose-pro"
)

// sqlNanos 累计全部 SQL（含 ORM 与原生）执行耗时，单位纳秒。
var sqlNanos atomic.Uint64

// requestCounters 保存正在处理中的请求 goroutine 对应的 SQL 计时器。
//
// 为什么用 goroutine 编号而不是 context：
// gorose 不传递 context，所有 ORM 查询都以 context.Background 下发到驱动层，
// 用 context 携带计数器会漏掉大部分查询；而 database/sql 的驱动调用与业务代码
// 同步执行在同一 goroutine，按 goroutine 编号归属即可让并发请求与后台定时任务互不污染。
var requestCounters sync.Map // goroutine id(uint64) -> *atomic.Uint64

// SQLNanos 返回当前累计 SQL 耗时（纳秒）。
func SQLNanos() uint64 {
	return sqlNanos.Load()
}

// goid 读取当前 goroutine 编号（runtime.Stack 输出形如 "goroutine 123 [running]:"）。
func goid() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	const prefix = "goroutine "
	if n <= len(prefix) {
		return 0
	}
	var id uint64
	for i := len(prefix); i < n; i++ {
		c := buf[i]
		if c < '0' || c > '9' {
			break
		}
		id = id*10 + uint64(c-'0')
	}
	return id
}

// BeginRequest 注册当前 goroutine 的请求级 SQL 计时器并返回计数器。
// 调用方（性能中间件）必须在请求结束时调用 EndRequest。
func BeginRequest() *atomic.Uint64 {
	counter := &atomic.Uint64{}
	requestCounters.Store(goid(), counter)
	return counter
}

// EndRequest 注销当前 goroutine 的请求级 SQL 计时器。
func EndRequest() {
	requestCounters.Delete(goid())
}

func addSQL(d time.Duration) {
	if d <= 0 {
		return
	}
	n := uint64(d)
	sqlNanos.Add(n)
	if v, ok := requestCounters.Load(goid()); ok {
		v.(*atomic.Uint64).Add(n)
	}
}

const timedDriverName = "mysql_timed"

func init() {
	// 注册带耗时统计的 MySQL driver；底层仍是 go-sql-driver/mysql，方言不变。
	sql.Register(timedDriverName, &timedDriver{base: &mysql.MySQLDriver{}})
	// gorose 用 driver 名选择构建器，这里注册为 MySQL 方言别名，避免 nil builder。
	gorose.NewBuilderDriver().Register(timedDriverName, gorose.NewBuilderMysql())
}

// DriverName 返回供 gorose.Config.Driver 使用的 driver 名。
func DriverName() string {
	return timedDriverName
}

// timedDriver 包装 MySQL driver，拦截查询与执行以记录耗时。
type timedDriver struct {
	base *mysql.MySQLDriver
}

func (d *timedDriver) Open(name string) (driver.Conn, error) {
	conn, err := d.base.Open(name)
	if err != nil {
		return nil, err
	}
	return &timedConn{Conn: conn}, nil
}

// timedConn 转发底层连接的所有可选接口，并仅在查询/执行处叠加计时。
type timedConn struct {
	driver.Conn
}

func (c *timedConn) Prepare(query string) (driver.Stmt, error) {
	stmt, err := c.Conn.Prepare(query)
	if err != nil {
		return nil, err
	}
	return &timedStmt{Stmt: stmt}, nil
}

func (c *timedConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	pc, ok := c.Conn.(driver.ConnPrepareContext)
	if !ok {
		return c.Prepare(query)
	}
	stmt, err := pc.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	return &timedStmt{Stmt: stmt}, nil
}

func (c *timedConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *timedConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if bt, ok := c.Conn.(driver.ConnBeginTx); ok {
		return bt.BeginTx(ctx, opts)
	}
	return c.Conn.Begin()
}

func (c *timedConn) Close() error {
	return c.Conn.Close()
}

func (c *timedConn) Ping(ctx context.Context) error {
	if p, ok := c.Conn.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

func (c *timedConn) ResetSession(ctx context.Context) error {
	if r, ok := c.Conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

func (c *timedConn) IsValid() bool {
	if v, ok := c.Conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

func (c *timedConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	qc, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	start := time.Now()
	rows, err := qc.QueryContext(ctx, query, args)
	addSQL(time.Since(start))
	return rows, err
}

func (c *timedConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	ec, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	start := time.Now()
	result, err := ec.ExecContext(ctx, query, args)
	addSQL(time.Since(start))
	return result, err
}

// timedStmt 覆盖 prepare 路径的查询/执行计时。
type timedStmt struct {
	driver.Stmt
}

func (s *timedStmt) Exec(args []driver.Value) (driver.Result, error) {
	start := time.Now()
	result, err := s.Stmt.Exec(args)
	addSQL(time.Since(start))
	return result, err
}

func (s *timedStmt) Query(args []driver.Value) (driver.Rows, error) {
	start := time.Now()
	rows, err := s.Stmt.Query(args)
	addSQL(time.Since(start))
	return rows, err
}

func (s *timedStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	sec, ok := s.Stmt.(driver.StmtExecContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	start := time.Now()
	result, err := sec.ExecContext(ctx, args)
	addSQL(time.Since(start))
	return result, err
}

func (s *timedStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	sqc, ok := s.Stmt.(driver.StmtQueryContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	start := time.Now()
	rows, err := sqc.QueryContext(ctx, args)
	addSQL(time.Since(start))
	return rows, err
}

func (s *timedStmt) ColumnConverter(idx int) driver.ValueConverter {
	if cc, ok := s.Stmt.(driver.ColumnConverter); ok {
		return cc.ColumnConverter(idx)
	}
	return driver.DefaultParameterConverter
}
