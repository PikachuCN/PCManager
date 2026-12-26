package logger

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Level 表示日志级别。
type Level string

const (
	LevelInfo  Level = "INFO"
	LevelWarn  Level = "WARN"
	LevelError Level = "ERROR"
)

// Entry 表示单条环形缓冲日志记录。
type Entry struct {
	Time    time.Time `json:"time"`
	Level   Level     `json:"level"`
	Scope   string    `json:"scope"`
	Message string    `json:"message"`
}

// String 返回便于 UI 与文件展示的单行日志文本。
func (e Entry) String() string {
	return fmt.Sprintf("[%s] [%s] [%s] %s", e.Time.Format("15:04:05"), e.Level, e.Scope, e.Message)
}

// RingLogger 线程安全的环形缓冲日志器，支持可选磁盘文件追加。
type RingLogger struct {
	mu       sync.RWMutex
	capacity int
	entries  []Entry
	filePath string
}

var defaultLogger = New(300)

// Default 返回全局默认日志器。
func Default() *RingLogger {
	return defaultLogger
}

// New 创建指定容量的环形日志器。
func New(capacity int) *RingLogger {
	if capacity <= 0 {
		capacity = 200
	}
	return &RingLogger{
		capacity: capacity,
		entries:  make([]Entry, 0, capacity),
	}
}

// SetFilePath 配置日志持久化输出文件路径（目录自动创建）。
func (l *RingLogger) SetFilePath(path string) {
	l.mu.Lock()
	l.filePath = path
	l.mu.Unlock()
	if path != "" {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
	}
}

// Log 写入一条日志记录。
func (l *RingLogger) Log(level Level, scope, format string, args ...any) {
	msg := format
	if len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	}
	if scope == "" {
		scope = "agent"
	}
	entry := Entry{
		Time:    time.Now(),
		Level:   level,
		Scope:   scope,
		Message: msg,
	}

	l.mu.Lock()
	if len(l.entries) >= l.capacity {
		copy(l.entries, l.entries[1:])
		l.entries[len(l.entries)-1] = entry
	} else {
		l.entries = append(l.entries, entry)
	}
	fp := l.filePath
	l.mu.Unlock()

	if fp != "" {
		l.appendFile(fp, entry)
	}
}

func (l *RingLogger) appendFile(path string, e Entry) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s [%s] [%s] %s\n", e.Time.Format("2006-01-02 15:04:05"), e.Level, e.Scope, e.Message)
}

// Info 记录普通信息日志。
func (l *RingLogger) Info(scope, format string, args ...any) {
	l.Log(LevelInfo, scope, format, args...)
}

// Warn 记录警告日志。
func (l *RingLogger) Warn(scope, format string, args ...any) {
	l.Log(LevelWarn, scope, format, args...)
}

// Error 记录错误日志。
func (l *RingLogger) Error(scope, format string, args ...any) {
	l.Log(LevelError, scope, format, args...)
}

// Entries 返回按时间正序拷贝的日志快照。
func (l *RingLogger) Entries() []Entry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]Entry, len(l.entries))
	copy(out, l.entries)
	return out
}

// RecentLines 返回最近 limit 条日志行（按最新优先，limit<=0 返回全部）。
func (l *RingLogger) RecentLines(limit int) []string {
	entries := l.Entries()
	if limit > 0 && len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}
	lines := make([]string, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		lines = append(lines, entries[i].String())
	}
	return lines
}

// Clear 清空内存环形缓冲。
func (l *RingLogger) Clear() {
	l.mu.Lock()
	l.entries = l.entries[:0]
	l.mu.Unlock()
}

// Info 使用全局日志器记录普通信息。
func Info(scope, format string, args ...any) { defaultLogger.Info(scope, format, args...) }

// Warn 使用全局日志器记录警告。
func Warn(scope, format string, args ...any) { defaultLogger.Warn(scope, format, args...) }

// Error 使用全局日志器记录错误。
func Error(scope, format string, args ...any) { defaultLogger.Error(scope, format, args...) }
