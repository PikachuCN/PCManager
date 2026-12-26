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

// HardwareProfile 描述用于一机一密注册与 MCMS V5 资产对账的硬件基线信息。
type HardwareProfile struct {
	HardwareUUID  string `json:"hardwareUuid"`
	Hostname      string `json:"hostname"`
	Username      string `json:"username"`
	OSVersion     string `json:"osVersion"`
	Arch          string `json:"arch"`
	CPUModel      string `json:"cpuModel"`
	CPUCores      int    `json:"cpuCores"`
	TotalMemoryMB uint64 `json:"totalMemoryMb"`
	DiskTotalGB   float64 `json:"diskTotalGb"`
	DiskFreeGB    float64 `json:"diskFreeGb"`
	LocalIP       string `json:"localIp"`
	MACAddress    string `json:"macAddress"`
	SerialNumber  string `json:"serialNumber"`
	SMBIOSUUID    string `json:"smbiosUuid"`
	BoardSerial   string `json:"boardSerial"`
}

// Metrics 描述周期心跳与 LiteUI 展示的实时资源指标。
type Metrics struct {
	CPUPercent        float64 `json:"cpuPercent"`
	MemoryPercent     float64 `json:"memoryPercent"`
	MemoryUsedGB      float64 `json:"memoryUsedGb"`
	MemoryTotalGB     float64 `json:"memoryTotalGb"`
	DiskCPercent      float64 `json:"diskCPercent"`
	DiskCUsedGB       float64 `json:"diskCUsedGb"`
	DiskCTotalGB      float64 `json:"diskCTotalGb"`
	DiskCFreeGB       float64 `json:"diskCFreeGb"`
	LocalIP           string  `json:"localIp"`
	ForegroundWindow  string  `json:"foregroundWindow"`
	ForegroundProcess string  `json:"foregroundProcess"`
}

// ComputeHardwareUUID 根据稳定硬件标识组件确定性地派生标准 UUID 格式的 HardwareUUID。
// 输入顺序：SMBIOS UUID、主板序列号、CPU 标识、系统盘/MachineGuid。
// 相同硬件输入在任何时间、任何平台上都产生完全一致的 36 字符小写 UUID。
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
	// 按 RFC 4122 v5 样式设置版本位与变体位，确保格式完全兼容服务端 UUID/ExternalId 校验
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

// DetectPrimaryNetwork 返回首选非回环 IPv4 地址及对应 MAC 地址。
func DetectPrimaryNetwork() (ipAddr, macAddr string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", ""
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
			return v4.String(), strings.ToUpper(iface.HardwareAddr.String())
		}
	}
	return "", ""
}
