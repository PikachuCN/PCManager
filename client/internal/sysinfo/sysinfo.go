package sysinfo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
)

// DiskVolume 描述单个逻辑磁盘分区的容量、卷标与文件系统信息。
type DiskVolume struct {
	Drive       string  `json:"drive"`      // 例如 C:\
	Label       string  `json:"label"`      // 卷标，如 系统 / Data
	FileSystem  string  `json:"fileSystem"` // NTFS / exFAT / FAT32
	TotalGB     float64 `json:"totalGb"`
	FreeGB      float64 `json:"freeGb"`
	UsedGB      float64 `json:"usedGb"`
	UsedPercent float64 `json:"usedPercent"`
	IsRemovable bool    `json:"isRemovable"`
}

// HardwareProfile 描述用于一机一密注册、MCMS V5 资产对账与维修级配置看板的完整硬件画像。
type HardwareProfile struct {
	HardwareUUID   string   `json:"hardwareUuid"`
	Hostname       string   `json:"hostname"`
	Username       string   `json:"username"`
	OSVersion      string   `json:"osVersion"`
	Arch           string   `json:"arch"`
	Manufacturer   string   `json:"manufacturer"`
	ProductModel   string   `json:"productModel"`
	BoardVendor    string   `json:"boardVendor"`
	BoardModel     string   `json:"boardModel"`
	BIOSVersion    string   `json:"biosVersion"`
	CPUModel       string   `json:"cpuModel"`
	CPUCores       int      `json:"cpuCores"`
	LogicalCPUs    int      `json:"logicalCpus"`
	GPUModels      []string `json:"gpuModels"`
	TotalMemoryMB  uint64   `json:"totalMemoryMb"`
	DiskTotalGB    float64  `json:"diskTotalGb"`
	DiskFreeGB     float64  `json:"diskFreeGb"`
	NetworkAdapter string   `json:"networkAdapter"`
	LocalIP        string   `json:"localIp"`
	MACAddress     string   `json:"macAddress"`
	SerialNumber   string   `json:"serialNumber"`
	SMBIOSUUID     string   `json:"smbiosUuid"`
	BoardSerial    string   `json:"boardSerial"`
}

// Metrics 描述周期心跳与 LiteUI 宽屏看板展示的实时资源、运行时长与全盘分区指标。
type Metrics struct {
	CPUPercent        float64      `json:"cpuPercent"`
	MemoryPercent     float64      `json:"memoryPercent"`
	MemoryUsedGB      float64      `json:"memoryUsedGb"`
	MemoryTotalGB     float64      `json:"memoryTotalGb"`
	DiskCPercent      float64      `json:"diskCPercent"`
	DiskCUsedGB       float64      `json:"diskCUsedGb"`
	DiskCTotalGB      float64      `json:"diskCTotalGb"`
	DiskCFreeGB       float64      `json:"diskCFreeGb"`
	Disks             []DiskVolume `json:"disks"`
	UptimeSeconds     uint64       `json:"uptimeSeconds"`
	LocalIP           string       `json:"localIp"`
	ForegroundWindow  string       `json:"foregroundWindow"`
	ForegroundProcess string       `json:"foregroundProcess"`
}

// ComputeHardwareUUID 根据稳定硬件标识组件确定性地派生标准 UUID 格式的 HardwareUUID。
func ComputeHardwareUUID(smbiosUUID, boardSerial, cpuID, systemDiskOrGuid string) string {
	parts := []string{
		normalizeFingerprintPart(smbiosUUID),
		normalizeFingerprintPart(boardSerial),
		normalizeFingerprintPart(cpuID),
		normalizeFingerprintPart(systemDiskOrGuid),
	}
	joined := strings.Join(parts, "|")
	if joined == "|||" {
		host, _ := os.Hostname()
		joined = "FALLBACK|" + normalizeFingerprintPart(host) + "|" + runtime.GOARCH
	}
	sum := sha256.Sum256([]byte("PCManager:HWID:v1:" + joined))
	var b [16]byte
	copy(b[:], sum[:16])
	b[6] = (b[6] & 0x0f) | 0x50
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

func normalizeFingerprintPart(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	switch s {
	case "", "NONE", "N/A", "DEFAULT STRING", "TO BE FILLED BY O.E.M.",
		"00000000-0000-0000-0000-000000000000", "FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF":
		return ""
	}
	return s
}

func cleanVendorText(raw string) string {
	s := strings.TrimSpace(raw)
	switch strings.ToUpper(s) {
	case "", "NONE", "N/A", "DEFAULT STRING", "TO BE FILLED BY O.E.M.", "SYSTEM MANUFACTURER", "SYSTEM PRODUCT NAME":
		return ""
	}
	return s
}

// DetectPrimaryNetworkWithName 返回首选非回环 IPv4 地址、MAC 地址及网卡名称。
func DetectPrimaryNetworkWithName() (ipAddr, macAddr, ifaceName string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", "", ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		lower := strings.ToLower(iface.Name)
		if strings.Contains(lower, "vethernet") || strings.Contains(lower, "loopback") || strings.Contains(lower, "wsl") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() {
				continue
			}
			return v4.String(), strings.ToUpper(iface.HardwareAddr.String()), strings.TrimSpace(iface.Name)
		}
	}
	return "", "", ""
}

// DetectPrimaryNetwork 返回首选非回环 IPv4 地址及对应 MAC 地址。
func DetectPrimaryNetwork() (ipAddr, macAddr string) {
	ip, mac, _ := DetectPrimaryNetworkWithName()
	return ip, mac
}

// FormatUptime 将开机秒数格式化为简洁中文时长（零 Emoji）。
func FormatUptime(seconds uint64) string {
	if seconds < 60 {
		return fmt.Sprintf("%d 秒", seconds)
	}
	mins := seconds / 60
	hours := mins / 60
	days := hours / 24
	remHours := hours % 24
	remMins := mins % 60
	if days > 0 {
		return fmt.Sprintf("%d 天 %d 小时 %d 分", days, remHours, remMins)
	}
	if hours > 0 {
		return fmt.Sprintf("%d 小时 %d 分", hours, remMins)
	}
	return fmt.Sprintf("%d 分钟", remMins)
}

// FormatDiagnosticSummary 生成工整、适合现场 IT 维修与工单报修一键复制的《本机硬件与网络配置单》。
// 可选参数 brandName 用于替换首行定制品牌名（留空默认 "PCManager"）。
func FormatDiagnosticSummary(
	prof HardwareProfile,
	m Metrics,
	assetCode, groupName, publicIP, serverURL, clientVersion string,
	serviceInstalled bool,
	brandName ...string,
) string {
	brand := "PCManager"
	if len(brandName) > 0 && strings.TrimSpace(brandName[0]) != "" {
		brand = strings.TrimSpace(brandName[0])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "================ %s 整机硬件与网络配置单 ================\n", brand)
	fmt.Fprintf(&b, "计算机名称 : %s\n", fallbackText(prof.Hostname, "未知"))
	fmt.Fprintf(&b, "MCMS资产号 : %s", fallbackText(assetCode, "未绑定"))
	if strings.TrimSpace(groupName) != "" {
		fmt.Fprintf(&b, "  (分组: %s)", groupName)
	}
	b.WriteString("\n")
	svcLabel := "未安装服务"
	if serviceInstalled {
		svcLabel = "服务守护中 (PCManagerService)"
	}
	fmt.Fprintf(&b, "守护状态   : %s  |  客户端版本: %s\n", svcLabel, fallbackText(clientVersion, "dev"))
	if strings.TrimSpace(serverURL) != "" {
		fmt.Fprintf(&b, "接入服务端 : %s\n", serverURL)
	}
	b.WriteString("----------------------------------------------------------------\n")

	threads := prof.LogicalCPUs
	if threads <= 0 {
		threads = prof.CPUCores
	}
	fmt.Fprintf(&b, "处理器 CPU : %s (%d 逻辑线程)\n", fallbackText(prof.CPUModel, "未知"), threads)

	machine := strings.TrimSpace(strings.Join(nonEmptySlice(prof.Manufacturer, prof.ProductModel), " "))
	board := strings.TrimSpace(strings.Join(nonEmptySlice(prof.BoardVendor, prof.BoardModel), " "))
	switch {
	case machine != "" && board != "" && !strings.EqualFold(machine, board):
		fmt.Fprintf(&b, "整机 / 主板: %s  /  %s", machine, board)
	case machine != "":
		fmt.Fprintf(&b, "整机 / 主板: %s", machine)
	case board != "":
		fmt.Fprintf(&b, "整机 / 主板: %s", board)
	default:
		b.WriteString("整机 / 主板: 未知")
	}
	if prof.BIOSVersion != "" {
		fmt.Fprintf(&b, "  (BIOS %s)", prof.BIOSVersion)
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "序列号 SN  : %s  |  硬件UUID: %s\n", fallbackText(prof.SerialNumber, "--"), fallbackText(prof.HardwareUUID, "--"))
	gpuText := "未知显卡"
	if len(prof.GPUModels) > 0 {
		gpuText = strings.Join(prof.GPUModels, " + ")
	}
	fmt.Fprintf(&b, "显卡 GPU   : %s\n", gpuText)

	memTotal := m.MemoryTotalGB
	if memTotal <= 0 && prof.TotalMemoryMB > 0 {
		memTotal = float64(prof.TotalMemoryMB) / 1024.0
	}
	fmt.Fprintf(&b, "物理内存   : %.1f GB (已用 %.1f GB / 占用 %.0f%%)\n", memTotal, m.MemoryUsedGB, m.MemoryPercent)
	fmt.Fprintf(&b, "操作系统   : %s (%s)\n", fallbackText(prof.OSVersion, runtime.GOOS), prof.Arch)
	fmt.Fprintf(&b, "当前用户   : %s  |  开机运行时长: %s\n", fallbackText(prof.Username, "--"), FormatUptime(m.UptimeSeconds))

	netLine := fallbackText(prof.LocalIP, "--")
	if m.LocalIP != "" {
		netLine = m.LocalIP
	}
	if strings.TrimSpace(publicIP) != "" {
		netLine += " / 出口 " + publicIP
	}
	if prof.MACAddress != "" {
		netLine += "  |  MAC " + prof.MACAddress
	}
	if prof.NetworkAdapter != "" {
		netLine = prof.NetworkAdapter + " · " + netLine
	}
	fmt.Fprintf(&b, "网络接口   : %s\n", netLine)

	if len(m.Disks) > 0 {
		b.WriteString("磁盘分区   :\n")
		for _, d := range m.Disks {
			lbl := ""
			if strings.TrimSpace(d.Label) != "" {
				lbl = " [" + strings.TrimSpace(d.Label) + "]"
			}
			fsName := fallbackText(d.FileSystem, "RAW")
			fmt.Fprintf(&b, "  - %-3s%s (%s): 可用 %.1f GB / 总 %.1f GB (已用 %.0f%%)\n",
				d.Drive, lbl, fsName, d.FreeGB, d.TotalGB, d.UsedPercent)
		}
	}
	b.WriteString("================================================================")
	return b.String()
}

func fallbackText(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return strings.TrimSpace(s)
}

func nonEmptySlice(items ...string) []string {
	var out []string
	for _, s := range items {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}
