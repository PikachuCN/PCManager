package logger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRingLoggerCapacityAndFileAppend(t *testing.T) {
	l := New(3)
	logFile := filepath.Join(t.TempDir(), "logs", "agent.log")
	l.SetFilePath(logFile)

	l.Info("boot", "line-1")
	l.Warn("net", "line-2")
	l.Error("ota", "line-3")
	l.Info("sync", "line-4")

	entries := l.Entries()
	if len(entries) != 3 {
		t.Fatalf("环形缓冲应保留 3 条，实际 %d", len(entries))
	}
	if entries[0].Message != "line-2" || entries[2].Message != "line-4" {
		t.Fatalf("环形覆盖顺序错误: %+v", entries)
	}
	recent := l.RecentLines(2)
	if len(recent) != 2 || !strings.Contains(recent[0], "line-4") || !strings.Contains(recent[1], "line-3") {
		t.Fatalf("RecentLines 返回倒序异常: %+v", recent)
	}
	raw, err := os.ReadFile(logFile)
	if err != nil || !strings.Contains(string(raw), "line-4") {
		t.Fatalf("日志落盘失败: err=%v content=%q", err, string(raw))
	}
}
