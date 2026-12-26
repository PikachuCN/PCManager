package ops

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBackupAnalyzeHardlinksRetentionAndNonDestructiveRestore(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src_docs")
	destRoot := filepath.Join(root, "usb_drive")
	restoreDir := filepath.Join(root, "restored_docs")

	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	firstFile := filepath.Join(srcDir, "sub", "report.bin")
	secondFile := filepath.Join(srcDir, "sub", "report_link.bin")
	if err := os.WriteFile(firstFile, make([]byte, 128), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(firstFile, secondFile); err != nil {
		t.Fatalf("创建测试硬链接失败: %v", err)
	}

	targets := []BackupTarget{{
		Key:         "Documents",
		DisplayName: "我的文档",
		SourcePath:  srcDir,
		Exists:      true,
	}}

	// 1. 预估分析：Windows 下可精准识别硬链接展开体积
	analysis := AnalyzeTargets(context.Background(), targets, nil)
	if analysis.TotalLogicalBytes != 256 {
		t.Fatalf("逻辑总字节数应为 256，实际 %d", analysis.TotalLogicalBytes)
	}
	if runtime.GOOS == "windows" {
		if analysis.HardlinkedFiles != 2 || analysis.UniqueBytes != 128 || analysis.SharedBytes != 128 {
			t.Fatalf("硬链接物理体积分析异常: %+v", analysis)
		}
	}

	// 2. 完整自包含复制备份 + Retention=1 旧份清理
	oldDir := filepath.Join(destRoot, BackupFolderName, sanitizeFileName(hostnameOrDefault())+"_20200101_000000")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	backupDir, manifest, err := BackupTargets(context.Background(), targets, destRoot, 1, nil)
	if err != nil {
		t.Fatalf("BackupTargets 失败: %v", err)
	}
	if manifest.LogicalBytes != 256 || len(manifest.Items) != 1 {
		t.Fatalf("manifest 摘要异常: %+v", manifest)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("Retention=1 应已清理旧备份目录 %s", oldDir)
	}

	// 3. 非破坏还原：不覆盖目标目录已存在文件
	if err := os.MkdirAll(filepath.Join(restoreDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	existingTarget := filepath.Join(restoreDir, "sub", "report.bin")
	if err := os.WriteFile(existingTarget, []byte("KEEP-ME"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = RestoreBackup(
		context.Background(),
		backupDir,
		map[string]bool{"Documents": true},
		map[string]string{"Documents": restoreDir},
		false,
		nil,
	)
	if err != nil {
		t.Fatalf("非破坏还原失败: %v", err)
	}
	gotKeep, _ := os.ReadFile(existingTarget)
	if string(gotKeep) != "KEEP-ME" {
		t.Fatalf("非破坏还原误覆盖了已存在文件: %q", string(gotKeep))
	}
	if _, err := os.Stat(filepath.Join(restoreDir, "sub", "report_link.bin")); err != nil {
		t.Fatalf("非破坏还原未补齐缺失文件: %v", err)
	}
}

func hostnameOrDefault() string {
	h, _ := os.Hostname()
	if h == "" {
		return "PC"
	}
	return h
}

func TestMigrationValidateAndCopyVerify(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "Desktop")
	destBase := filepath.Join(root, "D_Drive")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 禁止原地迁移与迁入自身子目录
	if err := ValidateMigrationPaths(src, src); err == nil {
		t.Fatal("原地迁移应被拦截")
	}
	if err := ValidateMigrationPaths(src, filepath.Join(src, "child")); err == nil {
		t.Fatal("迁移到源目录内部应被拦截")
	}

	configUpdated := false
	newPath, err := MigrateTarget(
		context.Background(),
		MigrationTarget{
			Key:         "Desktop",
			DisplayName: "桌面",
			CurrentPath: src,
			FolderName:  "Desktop",
			Kind:        MigrateDesktop,
			Exists:      true,
		},
		destBase,
		true,
		func(_ MigrationTarget, _, _ string) error {
			configUpdated = true
			return nil
		},
		nil,
	)
	if err != nil {
		t.Fatalf("MigrateTarget 失败: %v", err)
	}
	if !configUpdated {
		t.Fatal("未调用配置更新回调")
	}
	got, err := os.ReadFile(filepath.Join(newPath, "note.txt"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("迁移目标文件校验失败: err=%v content=%q", err, string(got))
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("deleteSource=true 应在校验与配置更新成功后删除源目录")
	}
}

func TestActivationElevationGuardAndPingTracker(t *testing.T) {
	if act, err := DecideElevationAction(false, false); err != nil || act != ElevationRequest {
		t.Fatalf("非管理员首次调用应请求一次提权: act=%v err=%v", act, err)
	}
	if act, err := DecideElevationAction(false, true); err != nil || act != ElevationExecute {
		t.Fatalf("管理员应直接执行: act=%v err=%v", act, err)
	}
	if _, err := DecideElevationAction(true, false); err == nil {
		t.Fatal("已尝试提权仍非管理员应报错阻止 UAC 循环")
	}
	if LicenseStatusLabel(1) != "已激活" {
		t.Fatalf("LicenseStatusLabel(1) 异常: %s", LicenseStatusLabel(1))
	}

	tr := NewPingTracker("127.0.0.1", 10)
	tr.Record(true, 10, "")
	tr.Record(true, 20, "")
	tr.Record(false, 0, "timeout")
	tr.Record(true, 30, "")
	st := tr.Stats()
	if st.Sent != 4 || st.Received != 3 || st.LossPercent != 25 || st.MinMs != 10 || st.MaxMs != 30 || st.AvgMs != 20 || st.JitterMs != 10 {
		t.Fatalf("PingTracker 统计异常: %+v", st)
	}

	if runtime.GOOS == "windows" {
		rtt, ip, err := PingICMP("127.0.0.1", time.Second)
		if err != nil || ip != "127.0.0.1" || rtt <= 0 {
			t.Fatalf("Win32 iphlpapi 免提权 Ping 127.0.0.1 失败: rtt=%v ip=%q err=%v", rtt, ip, err)
		}
	}
}

func TestNetworkTopologyAndDegradation(t *testing.T) {
	// 1. 百兆降速判定：有线 100Mbps 触发告警，千兆不告警，Wi-Fi 72Mbps 不误报有线降速
	eth100 := NetworkTopology{InterfaceType: "ethernet", LinkSpeedMbps: 100}
	EvaluateLinkDegradation(&eth100)
	if !eth100.LinkDegraded || !strings.Contains(eth100.LinkWarning, "100 Mbps") {
		t.Fatalf("有线 100Mbps 未触发百兆降速告警: %+v", eth100)
	}

	eth1000 := NetworkTopology{InterfaceType: "ethernet", LinkSpeedMbps: 1000}
	EvaluateLinkDegradation(&eth1000)
	if eth1000.LinkDegraded || eth1000.LinkWarning != "" {
		t.Fatalf("有线千兆不应触发降速告警: %+v", eth1000)
	}

	wifi72 := NetworkTopology{InterfaceType: "wifi", LinkSpeedMbps: 72}
	EvaluateLinkDegradation(&wifi72)
	if wifi72.LinkDegraded {
		t.Fatalf("Wi-Fi 不应误报有线百兆降速: %+v", wifi72)
	}

	// 2. Windows 实机采集拓扑与 DNS 缓存刷新冒烟
	topo := GetNetworkTopology()
	if runtime.GOOS == "windows" {
		if topo.LocalIP == "" || topo.AdapterName == "" {
			t.Fatalf("Windows GetNetworkTopology 未识别本机活动网卡: %+v", topo)
		}
	}
}

func TestFourLayerLinkCheckFaultLocalization(t *testing.T) {
	baseTopo := NetworkTopology{
		AdapterName:   "以太网",
		InterfaceType: "ethernet",
		LinkSpeedMbps: 1000,
		LocalIP:       "192.168.10.25",
		CIDRPrefix:    24,
		GatewayIP:     "192.168.10.1",
		DNSServers:    []string{"223.5.5.5"},
	}

	// 场景 1：四层全畅通
	okDeps := linkCheckDeps{
		getTopology: func() NetworkTopology { return baseTopo },
		pingOnce:    func(host string, _ time.Duration) (float64, string, error) { return 2.5, host, nil },
		lookupHost:  func(_ context.Context, _ string) ([]string, error) { return []string{"110.242.68.66"}, nil },
		httpProbe:   func(_ context.Context, _ string) (int, float64, error) { return 200, 18.0, nil },
	}
	resOK := runFullLinkCheckWithDeps(context.Background(), "https://pc.example.com", okDeps)
	if resOK.Verdict != "ok" || len(resOK.Hops) != 4 {
		t.Fatalf("全畅通场景定界异常: %+v", resOK)
	}

	// 场景 2：L1 默认网关不通
	gwFailDeps := okDeps
	gwFailDeps.pingOnce = func(host string, _ time.Duration) (float64, string, error) {
		if host == "192.168.10.1" {
			return 0, host, errors.New("timeout")
		}
		return 12, host, nil
	}
	resGW := runFullLinkCheckWithDeps(context.Background(), "https://pc.example.com", gwFailDeps)
	if resGW.Verdict != "fail" || !strings.Contains(resGW.Summary, "默认网关") {
		t.Fatalf("网关故障定界异常: %+v", resGW)
	}

	// 场景 3：网关和公网 IP 通，但 DNS 域名解析失败
	dnsFailDeps := okDeps
	dnsFailDeps.lookupHost = func(_ context.Context, _ string) ([]string, error) {
		return nil, errors.New("no such host")
	}
	resDNS := runFullLinkCheckWithDeps(context.Background(), "https://pc.example.com", dnsFailDeps)
	if resDNS.Verdict != "fail" || !strings.Contains(resDNS.Summary, "DNS") || !strings.Contains(resDNS.Advice, "刷新 DNS") {
		t.Fatalf("DNS 故障定界异常: %+v", resDNS)
	}

	// 场景 4：全链路连通但有线网卡 100Mbps 百兆降速 -> warn
	degTopo := baseTopo
	degTopo.LinkSpeedMbps = 100
	EvaluateLinkDegradation(&degTopo)
	degDeps := okDeps
	degDeps.getTopology = func() NetworkTopology { return degTopo }
	resDeg := runFullLinkCheckWithDeps(context.Background(), "https://pc.example.com", degDeps)
	if resDeg.Verdict != "warn" || !strings.Contains(resDeg.Summary, "百兆降速") {
		t.Fatalf("百兆降速告警定界异常: %+v", resDeg)
	}
}

func TestTCPPortProbe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	res := ProbeTCPPort(context.Background(), ln.Addr().String(), 3, time.Second)
	if !res.Reachable || res.Succeeded != 3 || res.Attempts != 3 {
		t.Fatalf("本地 TCP 监听端口探测失败: %+v", res)
	}

	bad := ProbeTCPPort(context.Background(), "invalid-no-port", 2, time.Second)
	if bad.Reachable || bad.Error == "" {
		t.Fatalf("无效格式端口探测应报错: %+v", bad)
	}
}

func TestDualModeStreamingSpeedTest(t *testing.T) {
	// 1. 模拟服务端 /api/v1/agent/speedtest/{ping,down,up}
	var busy429 atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Device-ID") != "42" || r.Header.Get("X-Device-Secret") != "sec-ok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if busy429.Load() {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		switch r.URL.Path {
		case "/api/v1/agent/speedtest/ping":
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"pong": true}})
		case "/api/v1/agent/speedtest/down":
			w.Header().Set("Content-Type", "application/octet-stream")
			// 写出 2 MiB 测试流并模拟小间隔让采样回调触发
			chunk := uploadPseudoRandomBlock
			for i := 0; i < 32; i++ {
				if _, err := w.Write(chunk); err != nil {
					return
				}
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				time.Sleep(10 * time.Millisecond)
			}
		case "/api/v1/agent/speedtest/up":
			started := time.Now()
			n, _ := io.Copy(io.Discard, r.Body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"receivedBytes": n,
					"durationMs":    time.Since(started).Milliseconds(),
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var progCount atomic.Int32
	srvRes := RunSpeedTest(context.Background(), SpeedTestOptions{
		Mode:             SpeedModeServer,
		ServerURL:        srv.URL,
		DeviceID:         "42",
		DeviceSecret:     "sec-ok",
		HTTPClient:       srv.Client(),
		DownloadDuration: 800 * time.Millisecond,
		UploadDuration:   500 * time.Millisecond,
		ServerDownBytes:  2 * 1024 * 1024,
		ServerUpBytes:    2 * 1024 * 1024,
	}, func(SpeedProgress) {
		progCount.Add(1)
	})
	if srvRes.Error != "" || srvRes.DownloadMbps <= 0 || srvRes.UploadMbps <= 0 || len(srvRes.SamplesMbps) == 0 {
		t.Fatalf("内网服务端双向上下行测速失败: %+v", srvRes)
	}
	if progCount.Load() == 0 {
		t.Fatal("测速进度回调未被触发")
	}

	// 2. 服务端 429 并发限流友好提示
	busy429.Store(true)
	res429 := RunSpeedTest(context.Background(), SpeedTestOptions{
		Mode:         SpeedModeServer,
		ServerURL:    srv.URL,
		DeviceID:     "42",
		DeviceSecret: "sec-ok",
		HTTPClient:   srv.Client(),
	}, nil)
	if !strings.Contains(res429.Error, "繁忙") {
		t.Fatalf("429 限流应返回中文繁忙提示: %+v", res429)
	}

	// 3. 外网宽带测速：模拟下载正常 + 企业防火墙拦截外网上传（403）优雅降级
	inetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down" {
			chunk := uploadPseudoRandomBlock
			for i := 0; i < 24; i++ {
				_, _ = w.Write(chunk)
				time.Sleep(10 * time.Millisecond)
			}
			return
		}
		if r.URL.Path == "/up" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		http.NotFound(w, r)
	}))
	defer inetSrv.Close()

	inetRes := RunSpeedTest(context.Background(), SpeedTestOptions{
		Mode:              SpeedModeInternet,
		HTTPClient:        inetSrv.Client(),
		InternetSources:   []SpeedSource{{Name: "测试镜像节点", URL: inetSrv.URL + "/down"}},
		InternetUploadURL: inetSrv.URL + "/up",
		DownloadDuration:  600 * time.Millisecond,
		UploadDuration:    400 * time.Millisecond,
	}, nil)
	if inetRes.Error != "" || inetRes.DownloadMbps <= 0 || !inetRes.UploadRestricted || inetRes.Provider != "测试镜像节点" {
		t.Fatalf("外网宽带测速及上传受限降级异常: %+v", inetRes)
	}
}
