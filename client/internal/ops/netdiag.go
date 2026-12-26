package ops

import (
	"math"
	"net"
	"sync"
	"time"
)

// PingSample 描述单次免提权 ICMP Ping 采样点。
type PingSample struct {
	Seq     int           `json:"seq"`
	Time    time.Time     `json:"time"`
	Success bool          `json:"success"`
	RTTMs   float64       `json:"rttMs"`
	Error   string        `json:"error,omitempty"`
}

// PingStats 汇总当前连续测速序列的延迟、丢包率与抖动，供原生折线图渲染。
type PingStats struct {
	Target      string       `json:"target"`
	ResolvedIP  string       `json:"resolvedIp"`
	Samples     []PingSample `json:"samples"`
	Sent        int          `json:"sent"`
	Received    int          `json:"received"`
	LossPercent float64      `json:"lossPercent"`
	LastMs      float64      `json:"lastMs"`
	MinMs       float64      `json:"minMs"`
	AvgMs       float64      `json:"avgMs"`
	MaxMs       float64      `json:"maxMs"`
	JitterMs    float64      `json:"jitterMs"`
}

// PingTracker 线程安全地维护最近 N 次 Ping 采样并实时计算统计指标。
type PingTracker struct {
	mu       sync.RWMutex
	capacity int
	target   string
	resolved string
	samples  []PingSample
	sent     int
	received int
}

// NewPingTracker 创建网络诊断统计器（默认保留最近 60 个点绘制折线图）。
func NewPingTracker(target string, capacity int) *PingTracker {
	if capacity <= 0 {
		capacity = 60
	}
	return &PingTracker{
		capacity: capacity,
		target:   target,
		samples:  make([]PingSample, 0, capacity),
	}
}

// Reset 重置目标主机与历史序列。
func (t *PingTracker) Reset(target, resolvedIP string) {
	t.mu.Lock()
	t.target = target
	t.resolved = resolvedIP
	t.samples = t.samples[:0]
	t.sent = 0
	t.received = 0
	t.mu.Unlock()
}

// Record 追加一次采样结果并返回最新汇总统计。
func (t *PingTracker) Record(success bool, rttMs float64, errMsg string) PingStats {
	t.mu.Lock()
	t.sent++
	if success {
		t.received++
	}
	sample := PingSample{
		Seq:     t.sent,
		Time:    time.Now(),
		Success: success,
		RTTMs:   rttMs,
		Error:   errMsg,
	}
	if len(t.samples) >= t.capacity {
		copy(t.samples, t.samples[1:])
		t.samples[len(t.samples)-1] = sample
	} else {
		t.samples = append(t.samples, sample)
	}
	st := t.snapshotLocked()
	t.mu.Unlock()
	return st
}

// Stats 返回当前统计快照。
func (t *PingTracker) Stats() PingStats {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.snapshotLocked()
}

func (t *PingTracker) snapshotLocked() PingStats {
	cp := make([]PingSample, len(t.samples))
	copy(cp, t.samples)

	st := PingStats{
		Target:     t.target,
		ResolvedIP: t.resolved,
		Samples:    cp,
		Sent:       t.sent,
		Received:   t.received,
	}
	if t.sent > 0 {
		st.LossPercent = float64(t.sent-t.received) / float64(t.sent) * 100.0
	}
	var (
		okCount    int
		sum        float64
		minV       = math.MaxFloat64
		maxV       float64
		prevOK     bool
		prevRTT    float64
		jitterSum  float64
		jitterCnt  int
	)
	for _, s := range cp {
		if !s.Success {
			continue
		}
		okCount++
		sum += s.RTTMs
		st.LastMs = s.RTTMs
		if s.RTTMs < minV {
			minV = s.RTTMs
		}
		if s.RTTMs > maxV {
			maxV = s.RTTMs
		}
		if prevOK {
			jitterSum += math.Abs(s.RTTMs - prevRTT)
			jitterCnt++
		}
		prevOK = true
		prevRTT = s.RTTMs
	}
	if okCount > 0 {
		st.MinMs = minV
		st.AvgMs = sum / float64(okCount)
		st.MaxMs = maxV
	}
	if jitterCnt > 0 {
		st.JitterMs = jitterSum / float64(jitterCnt)
	}
	return st
}

// ResolveIPv4 将主机名或 IP 字符串解析为首个 IPv4 地址。
func ResolveIPv4(host string) (net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
	}
	return nil, &net.DNSError{Err: "no IPv4 address found", Name: host}
}
