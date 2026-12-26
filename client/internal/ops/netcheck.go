package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	LayerGateway  = "L1_GATEWAY"
	LayerDNS      = "L2_DNS"
	LayerServer   = "L3_SERVER"
	LayerInternet = "L4_INTERNET"
)

// HopCheckResult 描述四层全链路体检中单一跳点的探测结果。
type HopCheckResult struct {
	Layer       string  `json:"layer"`       // L1_GATEWAY | L2_DNS | L3_SERVER | L4_INTERNET
	Title       string  `json:"title"`       // 层级中文标题
	Target      string  `json:"target"`      // 探测目标 IP / 域名 / URL
	Status      string  `json:"status"`      // ok | warn | fail | skip
	LatencyMs   float64 `json:"latencyMs"`   // 平均耗时（ms）
	LossPercent float64 `json:"lossPercent"` // 丢包率（0~100）
	Detail      string  `json:"detail"`      // 中文明细
}

// LinkCheckResult 汇总四层全链路体检的逐跳数据与智能中文故障定界结论。
type LinkCheckResult struct {
	Verdict string           `json:"verdict"` // ok | warn | fail
	Summary string           `json:"summary"`
	Advice  string           `json:"advice"`
	Hops    []HopCheckResult `json:"hops"`
}

// TCPProbeResult 描述对指定 IP:端口 的 TCP 握手连通性探测结果。
type TCPProbeResult struct {
	Target       string  `json:"target"`
	Reachable    bool    `json:"reachable"`
	Attempts     int     `json:"attempts"`
	Succeeded    int     `json:"succeeded"`
	AvgLatencyMs float64 `json:"avgLatencyMs"`
	Error        string  `json:"error,omitempty"`
}

// NetDiagnoseRequest 对齐服务端 POST /api/v1/devices/:id/net-diagnose 与 Smux net_diagnose RPC 请求体。
type NetDiagnoseRequest struct {
	RunLinkCheck   bool   `json:"runLinkCheck"`
	RunSpeedTest   bool   `json:"runSpeedTest"`
	SpeedMode      string `json:"speedMode,omitempty"` // server | internet
	TCPProbeTarget string `json:"tcpProbeTarget,omitempty"`
}

// NetDiagnoseReport 对齐服务端与 Web 端展示的完整远程/本地网络体检与测速报告。
type NetDiagnoseReport struct {
	CheckedAt string           `json:"checkedAt"`
	Topology  NetworkTopology  `json:"topology"`
	LinkCheck *LinkCheckResult `json:"linkCheck,omitempty"`
	TCPProbe  *TCPProbeResult  `json:"tcpProbe,omitempty"`
	SpeedTest *SpeedTestResult `json:"speedTest,omitempty"`
}

type linkCheckDeps struct {
	getTopology func() NetworkTopology
	pingOnce    func(host string, timeout time.Duration) (float64, string, error)
	lookupHost  func(ctx context.Context, host string) ([]string, error)
	httpProbe   func(ctx context.Context, rawURL string) (statusCode int, latencyMs float64, err error)
}

func defaultLinkCheckDeps() linkCheckDeps {
	cli := &http.Client{
		Timeout: 3500 * time.Millisecond,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: (&net.Dialer{
				Timeout: 2500 * time.Millisecond,
			}).DialContext,
		},
	}
	return linkCheckDeps{
		getTopology: GetNetworkTopology,
		pingOnce:    PingICMP,
		lookupHost:  net.DefaultResolver.LookupHost,
		httpProbe: func(ctx context.Context, rawURL string) (int, float64, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
			if err != nil {
				return 0, 0, err
			}
			req.Header.Set("Cache-Control", "no-store")
			started := time.Now()
			resp, err := cli.Do(req)
			if err != nil {
				return 0, 0, err
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			return resp.StatusCode, round1(float64(time.Since(started).Microseconds()) / 1000.0), nil
		},
	}
}

// RunFullLinkCheck 执行 L1 默认网关 -> L2 DNS 解析 -> L3 管理服务端 -> L4 公共互联网四层全链路体检。
func RunFullLinkCheck(ctx context.Context, serverURL string) LinkCheckResult {
	return runFullLinkCheckWithDeps(ctx, serverURL, defaultLinkCheckDeps())
}

func runFullLinkCheckWithDeps(ctx context.Context, serverURL string, deps linkCheckDeps) LinkCheckResult {
	topo := deps.getTopology()

	hop1 := checkGatewayHop(ctx, topo, deps)
	hop2 := checkDNSHop(ctx, topo, deps)
	hop3 := checkServerHop(ctx, serverURL, deps)
	hop4, internetIPOK := checkInternetHop(ctx, deps)

	hops := []HopCheckResult{hop1, hop2, hop3, hop4}
	verdict, summary, advice := DiagnoseLinkVerdict(topo, hops, internetIPOK)
	return LinkCheckResult{
		Verdict: verdict,
		Summary: summary,
		Advice:  advice,
		Hops:    hops,
	}
}

func checkGatewayHop(ctx context.Context, topo NetworkTopology, deps linkCheckDeps) HopCheckResult {
	hop := HopCheckResult{
		Layer:  LayerGateway,
		Title:  "默认网关",
		Target: topo.GatewayIP,
	}
	if strings.TrimSpace(topo.GatewayIP) == "" {
		hop.Status = "fail"
		hop.LossPercent = 100
		hop.Detail = "未检测到默认网关，网线可能未插好或未获取到 DHCP 地址"
		return hop
	}

	const attempts = 3
	var sumMs float64
	var okCnt int
	var lastErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			break
		}
		rtt, _, err := deps.pingOnce(topo.GatewayIP, 1200*time.Millisecond)
		if err != nil {
			lastErr = err
			continue
		}
		okCnt++
		sumMs += rtt
	}
	hop.LossPercent = round1(float64(attempts-okCnt) / float64(attempts) * 100.0)
	if okCnt == 0 {
		hop.Status = "fail"
		msg := "默认网关不可达（ICMP 全部超时）"
		if lastErr != nil {
			msg = fmt.Sprintf("默认网关不可达：%v", lastErr)
		}
		hop.Detail = msg
		return hop
	}

	avgMs := round1(sumMs / float64(okCnt))
	hop.LatencyMs = avgMs
	if hop.LossPercent > 0 || avgMs > 30 {
		hop.Status = "warn"
		hop.Detail = fmt.Sprintf("局域网平均 %.1f ms，丢包 %.0f%%（延迟偏高或线路存在抖动）", avgMs, hop.LossPercent)
		return hop
	}
	hop.Status = "ok"
	hop.Detail = fmt.Sprintf("局域网链路畅通，平均 %.1f ms，0%% 丢包", avgMs)
	return hop
}

func checkDNSHop(ctx context.Context, topo NetworkTopology, deps linkCheckDeps) HopCheckResult {
	dnsTarget := "系统默认 DNS"
	dnsIP := ""
	if len(topo.DNSServers) > 0 {
		dnsIP = topo.DNSServers[0]
		dnsTarget = dnsIP
	}
	hop := HopCheckResult{
		Layer:  LayerDNS,
		Title:  "DNS 解析",
		Target: dnsTarget,
	}

	var dnsPingNote string
	if dnsIP != "" {
		if rtt, _, err := deps.pingOnce(dnsIP, 1000*time.Millisecond); err == nil {
			dnsPingNote = fmt.Sprintf("DNS 响应 %.1f ms；", rtt)
		}
	}

	domains := []string{"www.baidu.com", "www.qq.com"}
	var resolvedAddrs []string
	var resolveMs float64
	var lastErr error
	for _, domain := range domains {
		dctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		started := time.Now()
		addrs, err := deps.lookupHost(dctx, domain)
		elapsed := round1(float64(time.Since(started).Microseconds()) / 1000.0)
		cancel()
		if err == nil && len(addrs) > 0 {
			resolvedAddrs = addrs
			resolveMs = elapsed
			break
		}
		lastErr = err
	}

	if len(resolvedAddrs) == 0 {
		hop.Status = "fail"
		hop.LossPercent = 100
		if lastErr != nil {
			hop.Detail = fmt.Sprintf("%s域名解析失败：%v", dnsPingNote, lastErr)
		} else {
			hop.Detail = dnsPingNote + "域名解析返回空记录"
		}
		return hop
	}

	hop.LatencyMs = resolveMs
	if resolveMs > 600 {
		hop.Status = "warn"
		hop.Detail = fmt.Sprintf("%s域名解析偏慢（%.0f ms -> %s）", dnsPingNote, resolveMs, resolvedAddrs[0])
		return hop
	}
	hop.Status = "ok"
	hop.Detail = fmt.Sprintf("%s域名解析正常（%.0f ms -> %s）", dnsPingNote, resolveMs, resolvedAddrs[0])
	return hop
}

func checkServerHop(ctx context.Context, serverURL string, deps linkCheckDeps) HopCheckResult {
	base := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	hop := HopCheckResult{
		Layer:  LayerServer,
		Title:  "管理服务端",
		Target: ExtractHostFromURL(base),
	}
	if base == "" {
		hop.Target = "未配置"
		hop.Status = "skip"
		hop.Detail = "尚未配置管理服务端接入地址"
		return hop
	}

	sctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
	defer cancel()
	code, ms, err := deps.httpProbe(sctx, base+"/api/v1/system/version")
	if err != nil {
		hop.Status = "fail"
		hop.LossPercent = 100
		hop.Detail = fmt.Sprintf("服务端不可达：%v", err)
		return hop
	}
	hop.LatencyMs = ms
	if code >= 500 {
		hop.Status = "fail"
		hop.Detail = fmt.Sprintf("服务端返回异常状态 HTTP %d（%.0f ms）", code, ms)
		return hop
	}
	if ms > 500 {
		hop.Status = "warn"
		hop.Detail = fmt.Sprintf("服务端握手延迟偏高（HTTP %d，%.0f ms）", code, ms)
		return hop
	}
	hop.Status = "ok"
	hop.Detail = fmt.Sprintf("服务端握手正常（HTTP %d，%.0f ms）", code, ms)
	return hop
}

func checkInternetHop(ctx context.Context, deps linkCheckDeps) (HopCheckResult, bool) {
	hop := HopCheckResult{
		Layer:  LayerInternet,
		Title:  "公共互联网",
		Target: "223.5.5.5 / HTTP",
	}

	const icmpTries = 2
	var icmpOK int
	var icmpSum float64
	for i := 0; i < icmpTries; i++ {
		if ctx.Err() != nil {
			break
		}
		if rtt, _, err := deps.pingOnce("223.5.5.5", 1500*time.Millisecond); err == nil {
			icmpOK++
			icmpSum += rtt
		}
	}
	ipReachable := icmpOK > 0
	hop.LossPercent = round1(float64(icmpTries-icmpOK) / float64(icmpTries) * 100.0)

	probeURLs := []string{
		"https://connect.rom.miui.com/generate_204",
		"https://www.baidu.com",
	}
	var httpOK bool
	var httpMs float64
	var httpErr error
	for _, u := range probeURLs {
		hctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		code, ms, err := deps.httpProbe(hctx, u)
		cancel()
		if err == nil && code > 0 && code < 500 {
			httpOK = true
			httpMs = ms
			break
		}
		httpErr = err
	}

	if httpOK {
		if ipReachable {
			icmpAvg := round1(icmpSum / float64(icmpOK))
			hop.LatencyMs = icmpAvg
			if icmpAvg > 150 || httpMs > 1200 {
				hop.Status = "warn"
				hop.Detail = fmt.Sprintf("外网可达但延迟偏高（ICMP %.1f ms / HTTP %.0f ms）", icmpAvg, httpMs)
				return hop, true
			}
			hop.Status = "ok"
			hop.Detail = fmt.Sprintf("外网连通正常（ICMP %.1f ms / HTTP %.0f ms）", icmpAvg, httpMs)
			return hop, true
		}
		hop.LatencyMs = httpMs
		hop.LossPercent = 0
		hop.Status = "ok"
		hop.Detail = fmt.Sprintf("外网 HTTP 连通正常（%.0f ms，ICMP 可能被网关禁 Ping）", httpMs)
		return hop, true
	}

	if ipReachable {
		icmpAvg := round1(icmpSum / float64(icmpOK))
		hop.LatencyMs = icmpAvg
		hop.Status = "warn"
		hop.Detail = fmt.Sprintf("公网 IP 可达（%.1f ms），但 HTTP/HTTPS 探测受限：%v", icmpAvg, httpErr)
		return hop, true
	}

	hop.Status = "fail"
	hop.LossPercent = 100
	hop.Detail = "公网 IP 与 HTTP 探测均不可达（可能处于纯内网或外网出口中断）"
	return hop, false
}

// DiagnoseLinkVerdict 根据拓扑与 L1~L4 逐跳结果输出中文故障定界结论与可操作排障建议。
func DiagnoseLinkVerdict(topo NetworkTopology, hops []HopCheckResult, internetIPOK bool) (verdict, summary, advice string) {
	byLayer := make(map[string]HopCheckResult, len(hops))
	for _, h := range hops {
		byLayer[h.Layer] = h
	}
	l1 := byLayer[LayerGateway]
	l2 := byLayer[LayerDNS]
	l3 := byLayer[LayerServer]
	l4 := byLayer[LayerInternet]

	switch {
	case l1.Status == "fail":
		return "fail",
			"内网接入中断：本机无法连通默认网关",
			"请检查网线水晶头/交换机端口指示灯或 Wi-Fi 信号，确认网卡是否正常获取到 IP 与默认网关。"

	case l2.Status == "fail" && (internetIPOK || l4.Status != "fail"):
		return "fail",
			"DNS 域名解析异常：网关与公网链路正常，但域名无法解析",
			"建议点击「一键刷新 DNS」清理缓存；若仍无效请检查首选 DNS 配置，可临时测试 223.5.5.5 或 114.114.114.114。"

	case l2.Status == "fail" && l4.Status == "fail":
		if l3.Status == "ok" {
			return "warn",
				"纯内网环境或外网中断：网关与管理服务端正常，DNS 与公网不可达",
				"若当前为企业纯内网隔离环境属正常现象；如需访问互联网请检查路由器外网拨号或企业上网代理。"
		}
		return "fail",
			"外网出口与 DNS 中断：内网网关正常，但 DNS 与公共互联网均不可达",
			"请检查上联路由器、防火墙外网拨号状态或企业上网行为管理策略。"

	case l3.Status == "fail":
		return "fail",
			"管理服务端连接异常：本机基础网络正常，但无法访问管理服务端",
			"请核对管理服务端地址、端口放行策略或确认服务端运行状态。"

	case l4.Status == "fail":
		if l3.Status == "ok" {
			return "warn",
				"仅内网连通：默认网关、DNS 与管理服务端正常，无法访问公共互联网",
				"若本机按企业策略仅限内网办公属正常；否则请检查网关外网出口或代理配置。"
		}
		return "fail",
			"公共互联网不可达：内网网关正常，但外网访问失败",
			"请检查上联宽带线路、出口网关 NAT 或防火墙规则。"
	}

	// 检查告警态（百兆降速或任意跳点 warn）
	if topo.LinkDegraded {
		return "warn",
			fmt.Sprintf("链路连通但检测到有线网卡百兆降速（当前 %d Mbps）", topo.LinkSpeedMbps),
			topo.LinkWarning + "；建议更换超五类/六类网线并复测内网服务端速率。"
	}
	for _, h := range hops {
		if h.Status == "warn" {
			return "warn",
				fmt.Sprintf("全链路基本连通，但「%s」存在延迟偏高或丢包告警", h.Title),
				"建议切换至「连续 Ping」观察波动曲线，或运行「网速测试」排查带宽瓶颈。"
		}
	}

	return "ok",
		"四层全链路体检正常：本机网卡、默认网关、DNS、服务端与外网均畅通",
		"当前网络链路健康；如体感访问仍偏慢，可切换至「网速测试」实测内网与外网真实带宽。"
}

// ProbeTCPPort 对 host:port 执行多次 TCP 握手探测并返回可达性与平均耗时。
func ProbeTCPPort(ctx context.Context, hostPort string, attempts int, timeout time.Duration) TCPProbeResult {
	target := strings.TrimSpace(hostPort)
	res := TCPProbeResult{Target: target}
	if target == "" {
		res.Error = "请输入目标地址与端口（如 192.168.1.1:80）"
		return res
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil || strings.TrimSpace(host) == "" || strings.TrimSpace(port) == "" {
		res.Error = "目标格式无效，请使用 主机:端口（如 192.168.1.1:445）"
		return res
	}
	if attempts <= 0 {
		attempts = 3
	}
	if attempts > 5 {
		attempts = 5
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	res.Attempts = attempts

	dialer := &net.Dialer{Timeout: timeout}
	var sumMs float64
	var lastErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		pctx, cancel := context.WithTimeout(ctx, timeout)
		started := time.Now()
		conn, dErr := dialer.DialContext(pctx, "tcp", target)
		elapsed := float64(time.Since(started).Microseconds()) / 1000.0
		cancel()
		if dErr != nil {
			lastErr = dErr
			continue
		}
		_ = conn.Close()
		res.Succeeded++
		sumMs += elapsed
	}

	if res.Succeeded > 0 {
		res.Reachable = true
		res.AvgLatencyMs = round1(sumMs / float64(res.Succeeded))
		return res
	}
	if lastErr != nil {
		if errors.Is(lastErr, context.DeadlineExceeded) {
			res.Error = "连接超时（端口可能被防火墙拦截或主机不可达）"
		} else {
			res.Error = lastErr.Error()
		}
	}
	return res
}

// RunNetDiagnose 聚合执行远程/本地综合网络诊断（供 Smux net_diagnose RPC 直接调用）。
func RunNetDiagnose(ctx context.Context, req NetDiagnoseRequest, serverURL, deviceID, deviceSecret string) NetDiagnoseReport {
	if !req.RunLinkCheck && !req.RunSpeedTest && strings.TrimSpace(req.TCPProbeTarget) == "" {
		req.RunLinkCheck = true
	}

	topo := GetNetworkTopology()
	rep := NetDiagnoseReport{
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
		Topology:  topo,
	}

	if req.RunLinkCheck {
		lc := RunFullLinkCheck(ctx, serverURL)
		rep.LinkCheck = &lc
	}
	if target := strings.TrimSpace(req.TCPProbeTarget); target != "" {
		tp := ProbeTCPPort(ctx, target, 3, 2*time.Second)
		rep.TCPProbe = &tp
	}
	if req.RunSpeedTest {
		mode := strings.ToLower(strings.TrimSpace(req.SpeedMode))
		if mode != SpeedModeInternet {
			mode = SpeedModeServer
		}
		st := RunSpeedTest(ctx, SpeedTestOptions{
			Mode:         mode,
			ServerURL:    serverURL,
			DeviceID:     deviceID,
			DeviceSecret: deviceSecret,
		}, nil)
		rep.SpeedTest = &st
	}
	return rep
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
