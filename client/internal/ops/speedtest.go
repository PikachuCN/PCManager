package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	SpeedModeServer   = "server"
	SpeedModeInternet = "internet"

	defaultServerDownBytes = 50_331_648 // 48 MiB
	defaultServerUpBytes   = 25_165_824 // 24 MiB
	defaultInternetMaxDown = 67_108_864 // 64 MiB 安全上限（防止万兆宽带过量消耗流量）
	defaultInternetMaxUp   = 12_582_912 // 12 MiB
	speedDownloadTimeout   = 4500 * time.Millisecond
	speedUploadTimeout     = 3500 * time.Millisecond
	speedSampleInterval    = 200 * time.Millisecond
)

// SpeedSource 描述单个外网公共高速测速候选源。
type SpeedSource struct {
	Name string
	URL  string
}

var defaultInternetDownSources = []SpeedSource{
	{
		Name: "阿里云开源镜像",
		URL:  "https://mirrors.aliyun.com/centos-vault/7.9.2009/isos/x86_64/CentOS-7-x86_64-Minimal-2009.iso",
	},
	{
		Name: "腾讯云镜像源",
		URL:  "https://mirrors.cloud.tencent.com/centos-vault/7.9.2009/isos/x86_64/CentOS-7-x86_64-Minimal-2009.iso",
	},
	{
		Name: "中科大镜像源",
		URL:  "https://mirrors.ustc.edu.cn/centos-vault/7.9.2009/isos/x86_64/CentOS-7-x86_64-Minimal-2009.iso",
	},
	{
		Name: "Cloudflare 测速节点",
		URL:  "https://speed.cloudflare.com/__down?bytes=25000000",
	},
}

const defaultInternetUploadURL = "https://speed.cloudflare.com/__up"

// SpeedTestOptions 配置双模式流式网速测试参数。
type SpeedTestOptions struct {
	Mode              string // "server" | "internet"
	ServerURL         string
	DeviceID          string
	DeviceSecret      string
	HTTPClient        *http.Client
	InternetSources   []SpeedSource // 可选覆盖默认外网下载候选源（便于单元测试注入 httptest.Server）
	InternetUploadURL string        // 可选覆盖默认外网上传端点
	DownloadDuration  time.Duration // 默认 4.5s
	UploadDuration    time.Duration // 默认 3.5s
	ServerDownBytes   int64         // 默认 48 MiB
	ServerUpBytes     int64         // 默认 24 MiB
}

// SpeedProgress 描述流式测速期间实时回调给界面的瞬时进度与速率。
type SpeedProgress struct {
	Phase       string  `json:"phase"` // ping | download | upload | done
	StageText   string  `json:"stageText"`
	Provider    string  `json:"provider"`
	CurrentMbps float64 `json:"currentMbps"`
	Percent     float64 `json:"percent"`
}

// SpeedTestResult 汇总双模网速测试最终结果（严格对齐服务端与 Web 端 JSON 契约）。
type SpeedTestResult struct {
	Mode             string    `json:"mode"`
	Provider         string    `json:"provider"`
	DownloadMbps     float64   `json:"downloadMbps"`
	UploadMbps       float64   `json:"uploadMbps"`
	PingMs           float64   `json:"pingMs"`
	JitterMs         float64   `json:"jitterMs"`
	SamplesMbps      []float64 `json:"samplesMbps"`
	UploadRestricted bool      `json:"uploadRestricted"`
	Note             string    `json:"note,omitempty"`
	Error            string    `json:"error,omitempty"`
}

// 预初始化只读 64 KiB 伪随机字节块（不可压缩且零重复分配，用于流式上传测速）。
var uploadPseudoRandomBlock = func() []byte {
	buf := make([]byte, 64*1024)
	var x uint64 = 0x9E3779B97F4A7C15
	for i := range buf {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		buf[i] = byte(x)
	}
	return buf
}()

func newSpeedHTTPClient(override *http.Client) (*http.Client, func()) {
	if override != nil {
		return override, func() {}
	}
	tr := &http.Transport{
		DisableCompression: true, // 禁止透明 gzip，确保测得真实链路吞吐
		MaxIdleConnsPerHost: 4,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 15 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 6 * time.Second,
	}
	return &http.Client{Transport: tr}, tr.CloseIdleConnections
}

// RunSpeedTest 执行「内网服务端链路测速」或「外网宽带多源竞速测速」。
// 任意时刻取消 ctx 均可立即中止底层流式连接，绝不在后台偷跑流量。
func RunSpeedTest(ctx context.Context, opts SpeedTestOptions, onProgress func(SpeedProgress)) SpeedTestResult {
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != SpeedModeInternet {
		mode = SpeedModeServer
	}
	if opts.DownloadDuration <= 0 {
		opts.DownloadDuration = speedDownloadTimeout
	}
	if opts.UploadDuration <= 0 {
		opts.UploadDuration = speedUploadTimeout
	}
	if opts.ServerDownBytes <= 0 {
		opts.ServerDownBytes = defaultServerDownBytes
	}
	if opts.ServerUpBytes <= 0 {
		opts.ServerUpBytes = defaultServerUpBytes
	}

	cli, cleanup := newSpeedHTTPClient(opts.HTTPClient)
	defer cleanup()

	if mode == SpeedModeServer {
		return runServerSpeedTest(ctx, cli, opts, onProgress)
	}
	return runInternetSpeedTest(ctx, cli, opts, onProgress)
}

func emitProgress(cb func(SpeedProgress), p SpeedProgress) {
	if cb != nil {
		cb(p)
	}
}

func runServerSpeedTest(ctx context.Context, cli *http.Client, opts SpeedTestOptions, onProgress func(SpeedProgress)) SpeedTestResult {
	res := SpeedTestResult{
		Mode:        SpeedModeServer,
		Provider:    "管理服务端内网链路",
		SamplesMbps: []float64{},
	}
	base := strings.TrimRight(strings.TrimSpace(opts.ServerURL), "/")
	if base == "" {
		res.Error = "尚未配置管理服务端地址，无法进行内网服务端测速"
		return res
	}
	if strings.TrimSpace(opts.DeviceID) == "" || strings.TrimSpace(opts.DeviceSecret) == "" {
		res.Error = "客户端尚未完成一机一密注册，请等待上线后再测速"
		return res
	}
	if host := ExtractHostFromURL(base); host != "" {
		res.Provider = "管理服务端 (" + host + ")"
	}

	applyAgentHeaders := func(req *http.Request) {
		req.Header.Set("X-Device-ID", strings.TrimSpace(opts.DeviceID))
		req.Header.Set("X-Device-Secret", strings.TrimSpace(opts.DeviceSecret))
		req.Header.Set("Cache-Control", "no-store")
	}

	// 1. 基准延迟与抖动（5 次 ping）
	emitProgress(onProgress, SpeedProgress{Phase: "ping", StageText: "正在测量服务端基准延迟与抖动...", Provider: res.Provider, Percent: 8})
	pingMs, jitterMs, err := measureHTTPPing(ctx, cli, base+"/api/v1/agent/speedtest/ping", 5, applyAgentHeaders)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.PingMs = pingMs
	res.JitterMs = jitterMs

	// 2. 流式下载测速（限时 4.5s，每 200ms 采样实时速率）
	emitProgress(onProgress, SpeedProgress{Phase: "download", StageText: "正在进行内网服务端下行流式测速...", Provider: res.Provider, Percent: 20})
	downURL := fmt.Sprintf("%s/api/v1/agent/speedtest/down?bytes=%d", base, opts.ServerDownBytes)
	dlMbps, dlSamples, err := measureStreamDownload(ctx, cli, downURL, opts.DownloadDuration, opts.ServerDownBytes, applyAgentHeaders, func(mbps float64, frac float64) {
		emitProgress(onProgress, SpeedProgress{
			Phase:       "download",
			StageText:   fmt.Sprintf("内网下载测速中 · %.1f Mbps", mbps),
			Provider:    res.Provider,
			CurrentMbps: mbps,
			Percent:     20 + frac*40,
		})
	})
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.DownloadMbps = dlMbps
	res.SamplesMbps = append(res.SamplesMbps, dlSamples...)

	// 3. 流式上传测速（限时 3.5s / 上限 24 MiB）
	emitProgress(onProgress, SpeedProgress{Phase: "upload", StageText: "正在进行内网服务端上行流式测速...", Provider: res.Provider, Percent: 65})
	upURL := base + "/api/v1/agent/speedtest/up"
	upMbps, err := measureStreamUpload(ctx, cli, upURL, opts.UploadDuration, opts.ServerUpBytes, applyAgentHeaders, func(mbps float64, frac float64) {
		emitProgress(onProgress, SpeedProgress{
			Phase:       "upload",
			StageText:   fmt.Sprintf("内网上传测速中 · %.1f Mbps", mbps),
			Provider:    res.Provider,
			CurrentMbps: mbps,
			Percent:     65 + frac*30,
		})
	})
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.UploadMbps = upMbps
	emitProgress(onProgress, SpeedProgress{Phase: "done", StageText: "内网服务端测速完成", Provider: res.Provider, CurrentMbps: dlMbps, Percent: 100})
	return res
}

func runInternetSpeedTest(ctx context.Context, cli *http.Client, opts SpeedTestOptions, onProgress func(SpeedProgress)) SpeedTestResult {
	res := SpeedTestResult{
		Mode:        SpeedModeInternet,
		SamplesMbps: []float64{},
	}

	sources := opts.InternetSources
	if len(sources) == 0 {
		sources = defaultInternetDownSources
	}
	upURL := strings.TrimSpace(opts.InternetUploadURL)
	if upURL == "" {
		upURL = defaultInternetUploadURL
	}

	// 1. 多源快速竞速选优（1.5s 超时选最快可用源）
	emitProgress(onProgress, SpeedProgress{Phase: "ping", StageText: "正在竞速探测最优外网高速测速源...", Percent: 8})
	best, firstLatency, err := raceInternetSources(ctx, cli, sources)
	if err != nil {
		res.Error = "未找到可用的外网测速节点（可能处于纯内网或被防火墙拦截）：" + err.Error()
		return res
	}
	res.Provider = best.Name

	// 2. 测量 3 次轻量请求延迟与抖动
	pingMs, jitterMs, pErr := measureHTTPPing(ctx, cli, best.URL, 3, func(req *http.Request) {
		req.Header.Set("Range", "bytes=0-1023")
		req.Header.Set("Cache-Control", "no-store")
	})
	if pErr == nil && pingMs > 0 {
		res.PingMs = pingMs
		res.JitterMs = jitterMs
	} else {
		res.PingMs = round1(firstLatency)
	}

	// 3. 限时流式下载测速（最多 4.5s 且封顶 64 MiB，超时立即取消断流）
	emitProgress(onProgress, SpeedProgress{Phase: "download", StageText: "正在通过 " + best.Name + " 进行外网下载测速...", Provider: res.Provider, Percent: 22})
	dlMbps, dlSamples, err := measureStreamDownload(ctx, cli, best.URL, opts.DownloadDuration, defaultInternetMaxDown, func(req *http.Request) {
		req.Header.Set("Cache-Control", "no-store")
	}, func(mbps float64, frac float64) {
		emitProgress(onProgress, SpeedProgress{
			Phase:       "download",
			StageText:   fmt.Sprintf("外网下载中 (%s) · %.1f Mbps", best.Name, mbps),
			Provider:    res.Provider,
			CurrentMbps: mbps,
			Percent:     22 + frac*43,
		})
	})
	if err != nil {
		res.Error = "外网下载测速失败：" + err.Error()
		return res
	}
	res.DownloadMbps = dlMbps
	res.SamplesMbps = append(res.SamplesMbps, dlSamples...)

	// 4. 限时外网上传测速（若企业防火墙拦截 POST 上传则优雅降级，保留完整下载成绩）
	emitProgress(onProgress, SpeedProgress{Phase: "upload", StageText: "正在测量外网上行带宽...", Provider: res.Provider, Percent: 70})
	upMbps, upErr := measureStreamUpload(ctx, cli, upURL, opts.UploadDuration, defaultInternetMaxUp, func(req *http.Request) {
		req.Header.Set("Cache-Control", "no-store")
	}, func(mbps float64, frac float64) {
		emitProgress(onProgress, SpeedProgress{
			Phase:       "upload",
			StageText:   fmt.Sprintf("外网上传中 · %.1f Mbps", mbps),
			Provider:    res.Provider,
			CurrentMbps: mbps,
			Percent:     70 + frac*25,
		})
	})
	if upErr != nil {
		if ctx.Err() != nil {
			res.Error = "测速已手动取消"
			return res
		}
		res.UploadRestricted = true
		res.Note = "外网上传测速节点受企业防火墙或网络策略限制，已保留真实外网下载测速成绩"
	} else {
		res.UploadMbps = upMbps
	}

	emitProgress(onProgress, SpeedProgress{Phase: "done", StageText: "外网宽带测速完成", Provider: res.Provider, CurrentMbps: dlMbps, Percent: 100})
	return res
}

func raceInternetSources(ctx context.Context, cli *http.Client, sources []SpeedSource) (SpeedSource, float64, error) {
	type winner struct {
		src       SpeedSource
		latencyMs float64
	}
	raceCtx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
	defer cancel()

	winCh := make(chan winner, len(sources))
	var wg sync.WaitGroup
	for _, s := range sources {
		src := s
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequestWithContext(raceCtx, http.MethodGet, src.URL, nil)
			if err != nil {
				return
			}
			req.Header.Set("Range", "bytes=0-16383")
			req.Header.Set("Cache-Control", "no-store")
			started := time.Now()
			resp, err := cli.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return
			}
			// 至少读出 1 KiB 确认节点真正开始吐数据
			var probe [1024]byte
			n, _ := io.ReadFull(resp.Body, probe[:])
			if n <= 0 {
				return
			}
			ms := float64(time.Since(started).Microseconds()) / 1000.0
			select {
			case winCh <- winner{src: src, latencyMs: ms}:
			default:
			}
		}()
	}

	doneAll := make(chan struct{})
	go func() {
		wg.Wait()
		close(doneAll)
	}()

	select {
	case w := <-winCh:
		cancel()
		return w.src, w.latencyMs, nil
	case <-doneAll:
		select {
		case w := <-winCh:
			return w.src, w.latencyMs, nil
		default:
			return SpeedSource{}, 0, errors.New("全部外网候选测速源均无响应")
		}
	case <-raceCtx.Done():
		if ctx.Err() != nil {
			return SpeedSource{}, 0, errors.New("测速已取消")
		}
		return SpeedSource{}, 0, errors.New("外网测速源首包探测超时")
	}
}

func measureHTTPPing(
	ctx context.Context,
	cli *http.Client,
	targetURL string,
	attempts int,
	decorate func(*http.Request),
) (avgMs, jitterMs float64, err error) {
	if attempts <= 0 {
		attempts = 3
	}
	samples := make([]float64, 0, attempts)
	var lastErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return 0, 0, errors.New("测速已取消")
		}
		pctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		req, rErr := http.NewRequestWithContext(pctx, http.MethodGet, targetURL, nil)
		if rErr != nil {
			cancel()
			return 0, 0, rErr
		}
		if decorate != nil {
			decorate(req)
		}
		started := time.Now()
		resp, dErr := cli.Do(req)
		if dErr != nil {
			cancel()
			lastErr = dErr
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		elapsed := float64(time.Since(started).Microseconds()) / 1000.0
		cancel()

		if resp.StatusCode == http.StatusTooManyRequests {
			return 0, 0, errors.New("服务端测速通道繁忙（并发已达上限），请稍后重试")
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return 0, 0, fmt.Errorf("测速鉴权失败 (HTTP %d)", resp.StatusCode)
		}
		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		samples = append(samples, elapsed)
	}

	if len(samples) == 0 {
		if lastErr != nil {
			return 0, 0, fmt.Errorf("延迟探测失败：%v", lastErr)
		}
		return 0, 0, errors.New("延迟探测失败")
	}
	var sum float64
	var jitterSum float64
	for i, v := range samples {
		sum += v
		if i > 0 {
			jitterSum += math.Abs(v - samples[i-1])
		}
	}
	avgMs = round1(sum / float64(len(samples)))
	if len(samples) > 1 {
		jitterMs = round1(jitterSum / float64(len(samples)-1))
	}
	return avgMs, jitterMs, nil
}

func measureStreamDownload(
	ctx context.Context,
	cli *http.Client,
	targetURL string,
	duration time.Duration,
	maxBytes int64,
	decorate func(*http.Request),
	onSample func(mbps float64, fraction float64),
) (avgMbps float64, samples []float64, err error) {
	dlCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, nil, err
	}
	if decorate != nil {
		decorate(req)
	}
	resp, err := cli.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, errors.New("测速已取消")
		}
		return 0, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return 0, nil, errors.New("服务端测速通道繁忙（最多允许 4 台并发测速），请稍后重试")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, nil, fmt.Errorf("下载测速接口返回 HTTP %d", resp.StatusCode)
	}

	buf := make([]byte, 64*1024)
	started := time.Now()
	lastTick := started
	var totalBytes int64
	var windowBytes int64

	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			totalBytes += int64(n)
			windowBytes += int64(n)
			now := time.Now()
			if now.Sub(lastTick) >= speedSampleInterval {
				sec := now.Sub(lastTick).Seconds()
				if sec > 0 {
					mbps := round2(float64(windowBytes*8) / sec / 1e6)
					samples = append(samples, mbps)
					if onSample != nil {
						frac := now.Sub(started).Seconds() / duration.Seconds()
						if frac > 1 {
							frac = 1
						}
						onSample(mbps, frac)
					}
				}
				windowBytes = 0
				lastTick = now
			}
			if maxBytes > 0 && totalBytes >= maxBytes {
				break
			}
		}
		if rErr != nil {
			if errors.Is(rErr, io.EOF) || dlCtx.Err() != nil {
				break
			}
			if totalBytes > 0 {
				break
			}
			return 0, samples, rErr
		}
	}

	// 若是用户主动取消父 ctx，视为取消而非正常结束
	if ctx.Err() != nil {
		return 0, samples, errors.New("测速已取消")
	}
	elapsed := time.Since(started).Seconds()
	if totalBytes == 0 || elapsed <= 0 {
		return 0, samples, errors.New("下载测速未收到有效数据")
	}
	avgMbps = round2(float64(totalBytes*8) / elapsed / 1e6)
	if len(samples) == 0 {
		samples = append(samples, avgMbps)
	}
	return avgMbps, samples, nil
}

type timedUploadReader struct {
	ctx        context.Context
	deadline   time.Time
	maxBytes   int64
	sentBytes  int64
	started    time.Time
	lastTick   time.Time
	winBytes   int64
	duration   time.Duration
	onSample   func(mbps float64, frac float64)
}

func (r *timedUploadReader) Read(p []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, r.ctx.Err()
	}
	now := time.Now()
	if now.After(r.deadline) || r.sentBytes >= r.maxBytes {
		return 0, io.EOF
	}
	rem := r.maxBytes - r.sentBytes
	n := len(p)
	if int64(n) > rem {
		n = int(rem)
	}
	if n > len(uploadPseudoRandomBlock) {
		n = len(uploadPseudoRandomBlock)
	}
	copy(p[:n], uploadPseudoRandomBlock[:n])
	r.sentBytes += int64(n)
	r.winBytes += int64(n)
	if now.Sub(r.lastTick) >= speedSampleInterval {
		sec := now.Sub(r.lastTick).Seconds()
		if sec > 0 && r.onSample != nil {
			mbps := round2(float64(r.winBytes*8) / sec / 1e6)
			frac := now.Sub(r.started).Seconds() / r.duration.Seconds()
			if frac > 1 {
				frac = 1
			}
			r.onSample(mbps, frac)
		}
		r.winBytes = 0
		r.lastTick = now
	}
	return n, nil
}

func measureStreamUpload(
	ctx context.Context,
	cli *http.Client,
	targetURL string,
	duration time.Duration,
	maxBytes int64,
	decorate func(*http.Request),
	onSample func(mbps float64, fraction float64),
) (float64, error) {
	started := time.Now()
	reader := &timedUploadReader{
		ctx:      ctx,
		deadline: started.Add(duration),
		maxBytes: maxBytes,
		started:  started,
		lastTick: started,
		duration: duration,
		onSample: onSample,
	}

	reqCtx, cancel := context.WithTimeout(ctx, duration+3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if decorate != nil {
		decorate(req)
	}

	resp, err := cli.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, errors.New("测速已取消")
		}
		return 0, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode == http.StatusTooManyRequests {
		return 0, errors.New("服务端测速通道繁忙（最多允许 4 台并发测速），请稍后重试")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("上传测速接口返回 HTTP %d", resp.StatusCode)
	}

	elapsed := time.Since(started).Seconds()
	sent := reader.sentBytes

	// 若服务端返回了精准 receivedBytes 与 durationMs（PCManager 内网端点），以服务端实收字节兜底校验
	var env struct {
		Code int `json:"code"`
		Data struct {
			ReceivedBytes int64 `json:"receivedBytes"`
			DurationMs    int64 `json:"durationMs"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &env) == nil && env.Data.ReceivedBytes > 0 {
		sent = env.Data.ReceivedBytes
		if env.Data.DurationMs > 0 {
			srvSec := float64(env.Data.DurationMs) / 1000.0
			if srvSec > elapsed {
				elapsed = srvSec
			}
		}
	}

	if sent <= 0 || elapsed <= 0 {
		return 0, errors.New("上传测速未发送有效数据")
	}
	return round2(float64(sent*8) / elapsed / 1e6), nil
}
