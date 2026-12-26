package wechat

import (
	"strings"
	"sync"
	"time"

	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
)

// ActivityEvent 表示被动采集的办公窗口会话活动记录（仅只读窗口标题与进程名，严禁注入）。
type ActivityEvent struct {
	ProcessName string `json:"processName"`
	WindowTitle string `json:"windowTitle"`
	Timestamp   int64  `json:"timestamp"`
}

// ActivityTracker 记录办公微信与企业应用前台窗口变更时间线。
type ActivityTracker struct {
	mu       sync.Mutex
	capacity int
	lastKey  string
	events   []ActivityEvent
}

// NewActivityTracker 创建被动窗口活动追踪器。
func NewActivityTracker(capacity int) *ActivityTracker {
	if capacity <= 0 {
		capacity = 200
	}
	return &ActivityTracker{
		capacity: capacity,
		events:   make([]ActivityEvent, 0, capacity),
	}
}

// SampleOnce 被动读取当前前台窗口，若相对上次记录发生切换则记入时间线。
func (t *ActivityTracker) SampleOnce() (ActivityEvent, bool) {
	title, proc := sysinfo.QueryForegroundWindow()
	return t.Record(proc, title, time.Now())
}

// Record 记录一条窗口活动事件（相邻完全相同的进程与标题自动去重）。
func (t *ActivityTracker) Record(procName, windowTitle string, ts time.Time) (ActivityEvent, bool) {
	proc := strings.TrimSpace(procName)
	title := strings.TrimSpace(windowTitle)
	if proc == "" && title == "" {
		return ActivityEvent{}, false
	}
	key := strings.ToLower(proc) + "|" + title

	t.mu.Lock()
	defer t.mu.Unlock()
	if key == t.lastKey {
		return ActivityEvent{}, false
	}
	t.lastKey = key
	ev := ActivityEvent{
		ProcessName: proc,
		WindowTitle: title,
		Timestamp:   ts.Unix(),
	}
	if len(t.events) >= t.capacity {
		copy(t.events, t.events[1:])
		t.events[len(t.events)-1] = ev
	} else {
		t.events = append(t.events, ev)
	}
	return ev, true
}

// Drain 取出并清空当前累计的待上报活动事件。
func (t *ActivityTracker) Drain() []ActivityEvent {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.events) == 0 {
		return nil
	}
	out := make([]ActivityEvent, len(t.events))
	copy(out, t.events)
	t.events = t.events[:0]
	return out
}
