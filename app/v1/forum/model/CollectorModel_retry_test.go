package model

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestIsCollectorRetryableTxErr(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"1020 结构化", &mysql.MySQLError{Number: 1020, Message: "Record has changed since last read in table 'bbs_forum'"}, true},
		{"1213 死锁", &mysql.MySQLError{Number: 1213, Message: "Deadlock found"}, true},
		{"1062 重复键", &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"}, false},
		{"其他错误", errors.New("connection refused"), false},
		{"1020 文本兜底", errors.New("Error 1020 (HY000): Record has changed since last read"), true},
		{"1020 被包装", fmt.Errorf("upsert failed: %w", &mysql.MySQLError{Number: 1020}), true},
	}
	for _, c := range cases {
		if got := isCollectorRetryableTxErr(c.err); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCollectorTxBackoff(t *testing.T) {
	for attempt := 0; attempt < 5; attempt++ {
		d := collectorTxBackoff(attempt)
		if d < 0 || d > collectorTxMaxDelay {
			t.Errorf("attempt=%d backoff=%v 越界", attempt, d)
		}
	}
	// 无抖动时第 0 次应接近 baseDelay
	if d := collectorTxBackoff(0); d < collectorTxBaseDelay/2 || d > collectorTxBaseDelay*3/2 {
		t.Errorf("attempt=0 backoff=%v 偏离 baseDelay=%v", d, collectorTxBaseDelay)
	}
	// 高次attempt 应封顶在上限内
	if d := collectorTxBackoff(20); d > collectorTxMaxDelay {
		t.Errorf("attempt=20 backoff=%v 超过上限", d)
	}
	_ = time.Second // 确保 time 被使用，避免后续调整 import 时编译失败
}

func TestCollectorTxRetry(t *testing.T) {
	conflict := &mysql.MySQLError{Number: 1020, Message: "Record has changed since last read"}

	t.Run("前两次冲突第三次成功", func(t *testing.T) {
		calls := 0
		err := collectorTxRetry(func() error {
			calls++
			if calls <= 2 {
				return conflict
			}
			return nil
		})
		if err != nil || calls != 3 {
			t.Errorf("err=%v calls=%d, want nil/3", err, calls)
		}
	})

	t.Run("非冲突错误立即返回不重试", func(t *testing.T) {
		calls := 0
		want := errors.New("connection refused")
		err := collectorTxRetry(func() error {
			calls++
			return want
		})
		if err != want || calls != 1 {
			t.Errorf("err=%v calls=%d, want connection-refused/1", err, calls)
		}
	})

	t.Run("持续冲突耗尽后返回最后一次错误", func(t *testing.T) {
		calls := 0
		err := collectorTxRetry(func() error {
			calls++
			return &mysql.MySQLError{Number: 1020, Message: fmt.Sprintf("attempt %d", calls)}
		})
		if err == nil || calls != collectorTxMaxAttempts {
			t.Errorf("err=%v calls=%d, want error/%d", err, calls, collectorTxMaxAttempts)
		}
	})
}
