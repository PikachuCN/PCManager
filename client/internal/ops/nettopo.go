package ops

import (
	"fmt"
	"net/url"
	"strings"
)

// NetworkTopology 描述通过 Win32 原生接口毫秒级提取的主出网物理网卡、默认网关与 DNS 拓扑信息。
type NetworkTopology struct {
	AdapterName   string   `json:"adapterName"`
	Description   string   `json:"description"`
	InterfaceType string   `json:"interfaceType"` // "ethernet" | "wifi" | "other"
	LinkSpeedMbps uint64   `json:"linkSpeedMbps"`
	LinkDegraded  bool     `json:"linkDegraded"`
	LinkWarning   string   `json:"linkWarning,omitempty"`
	LocalIP       string   `json:"localIp"`
	CIDRPrefix    int      `json:"cidrPrefix"`
	MACAddress    string   `json:"macAddress"`
	GatewayIP     string   `json:"gatewayIp"`
	DNSServers    []string `json:"dnsServers"`
}

// EvaluateLinkDegradation 判断有线网卡是否出现 100 Mbps 及以下的百兆降速并填充中文告警提示。
func EvaluateLinkDegradation(topo *NetworkTopology) {
	if topo == nil {
		return
	}
	topo.LinkDegraded = false
	topo.LinkWarning = ""
	if topo.InterfaceType == "ethernet" && topo.LinkSpeedMbps > 0 && topo.LinkSpeedMbps <= 100 {
		topo.LinkDegraded = true
		topo.LinkWarning = fmt.Sprintf("有线网卡当前协商速率仅 %d Mbps（百兆降速），请检查网线水晶头或交换机端口", topo.LinkSpeedMbps)
	}
}

// InterfaceTypeLabel 返回网卡类型的简洁中文名称。
func InterfaceTypeLabel(ifaceType string) string {
	switch strings.ToLower(strings.TrimSpace(ifaceType)) {
	case "ethernet":
		return "有线网卡"
	case "wifi":
		return "无线 Wi-Fi"
	default:
		return "网络适配器"
	}
}

func isVirtualAdapter(name, desc string) bool {
	combined := strings.ToLower(name + " " + desc)
	keywords := []string{
		"vethernet", "hyper-v", "wsl", "vmware", "virtualbox", "vbox",
		"loopback", "teredo", "isatap", "6to4", "tap-windows", "wintun",
		"wireguard", "tailscale", "zerotier", "clash", "mihomo", "npcap",
		"bluetooth", "wan miniport", "pseudo-interface", "vpn", "virtual",
	}
	for _, kw := range keywords {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}

// ExtractHostFromURL 从 HTTP(S) URL 中提取纯主机名/IP（供一键 Ping 管理服务端使用）。
func ExtractHostFromURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(u.Hostname())
}
