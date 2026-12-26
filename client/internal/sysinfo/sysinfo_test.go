package sysinfo

import (
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestComputeHardwareUUIDDeterministicAndNormalized(t *testing.T) {
	uuidPattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	u1 := ComputeHardwareUUID("4C4C4544-004A-3210-8051-C4C04F4A3333", "SN-ABC-01", "GenuineIntel-06A1", "A1B2C3D4")
	u2 := ComputeHardwareUUID("  4c4c4544-004a-3210-8051-c4c04f4a3333 ", "sn-abc-01", "GENUINEINTEL-06A1", "a1b2c3d4")
	if u1 != u2 {
		t.Fatalf("相同硬件信息大小写/空白归一化后应生成相同 UUID: %q != %q", u1, u2)
	}
	if !uuidPattern.MatchString(u1) {
		t.Fatalf("HardwareUUID 不符合标准 UUID 格式: %q", u1)
	}

	// OEM 占位字符串应被视为缺失并归一化为空
	p1 := ComputeHardwareUUID("To be filled by O.E.M.", "Default string", "CPU-1", "VOL-1")
	p2 := ComputeHardwareUUID("", "NONE", "CPU-1", "VOL-1")
	if p1 != p2 {
		t.Fatalf("OEM 无效占位符应等价于空值: %q != %q", p1, p2)
	}

	u3 := ComputeHardwareUUID("4C4C4544-004A-3210-8051-C4C04F4A3333", "SN-DIFF-99", "GenuineIntel-06A1", "A1B2C3D4")
	if u1 == u3 {
		t.Fatalf("不同主板序列号不应碰撞为相同 UUID: %q", u1)
	}
}

func TestCollectProfileDisksAndSamplerSmoke(t *testing.T) {
	prof := CollectProfile()
	if prof.HardwareUUID == "" || prof.CPUCores <= 0 || prof.LogicalCPUs <= 0 || prof.Arch == "" {
		t.Fatalf("CollectProfile 返回字段异常: %+v", prof)
	}
	s := NewSampler()
	m := s.Sample()
	if m.CPUPercent < 0 || m.CPUPercent > 100 {
		t.Fatalf("CPU 采样百分比越界: %v", m.CPUPercent)
	}
	if runtime.GOOS == "windows" && len(m.Disks) == 0 {
		t.Fatalf("Windows 下全盘分区枚举不应为空")
	}
	if DecodeConsoleOutput([]byte("OK")) != "OK" {
		t.Fatalf("DecodeConsoleOutput ASCII 解码异常")
	}
}

func TestFormatUptimeAndDiagnosticSummary(t *testing.T) {
	if got := FormatUptime(42); got != "42 秒" {
		t.Fatalf("FormatUptime(42) = %q", got)
	}
	if got := FormatUptime(185); got != "3 分钟" {
		t.Fatalf("FormatUptime(185) = %q", got)
	}
	if got := FormatUptime(2*3600 + 15*60); got != "2 小时 15 分" {
		t.Fatalf("FormatUptime(2h15m) = %q", got)
	}
	if got := FormatUptime(3*86400 + 4*3600 + 5*60); got != "3 天 4 小时 5 分" {
		t.Fatalf("FormatUptime(3d4h5m) = %q", got)
	}

	prof := HardwareProfile{
		HardwareUUID:   "aaaaaaaa-bbbb-5ccc-8ddd-eeeeeeeeeeee",
		Hostname:       "FINANCE-PC-08",
		Username:       "zhangsan",
		OSVersion:      "Windows 11 Pro 24H2 (Build 26100)",
		Arch:           "amd64",
		Manufacturer:   "LENOVO",
		ProductModel:   "ThinkCentre M90t",
		BoardVendor:    "LENOVO",
		BoardModel:     "31C9",
		BIOSVersion:    "M3CKT45A",
		CPUModel:       "Intel Core i7-13700",
		CPUCores:       16,
		LogicalCPUs:    24,
		GPUModels:      []string{"Intel UHD Graphics 770", "NVIDIA RTX 3060"},
		TotalMemoryMB:  32768,
		NetworkAdapter: "Intel Ethernet I219-LM",
		LocalIP:        "10.20.30.40",
		MACAddress:     "AA:BB:CC:DD:EE:FF",
		SerialNumber:   "PC29ABCD",
	}
	m := Metrics{
		MemoryTotalGB: 32.0,
		MemoryUsedGB:  14.2,
		MemoryPercent: 44.4,
		UptimeSeconds: 90061,
		LocalIP:       "10.20.30.40",
		Disks: []DiskVolume{
			{Drive: `C:\`, Label: "系统", FileSystem: "NTFS", TotalGB: 256, FreeGB: 96, UsedGB: 160, UsedPercent: 62.5},
			{Drive: `D:\`, Label: "数据", FileSystem: "NTFS", TotalGB: 1024, FreeGB: 640, UsedGB: 384, UsedPercent: 37.5},
		},
	}

	doc := FormatDiagnosticSummary(prof, m, "ZC-2026008", "财务部", "203.0.113.8", "https://pc.example.com", "v1.0.0", true)
	for _, want := range []string{
		"FINANCE-PC-08",
		"ZC-2026008",
		"服务守护中",
		"Intel Core i7-13700 (24 逻辑线程)",
		"LENOVO ThinkCentre M90t",
		"BIOS M3CKT45A",
		"PC29ABCD",
		"NVIDIA RTX 3060",
		"Intel Ethernet I219-LM",
		`C:\`,
		`D:\`,
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("配置单缺少关键信息 %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, "便携") {
		t.Fatalf("配置单不应包含便携字样:\n%s", doc)
	}

	customDoc := FormatDiagnosticSummary(prof, m, "ZC-2026008", "财务部", "203.0.113.8", "https://pc.example.com", "v1.0.0", true, "智维终端管家")
	if !strings.HasPrefix(customDoc, "================ 智维终端管家 整机硬件与网络配置单 ================") {
		t.Fatalf("配置单首行未使用定制品牌名:\n%s", customDoc)
	}
}
