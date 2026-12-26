//go:build windows

package ops

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modDnsapi                 = windows.NewLazySystemDLL("dnsapi.dll")
	procDnsFlushResolverCache = modDnsapi.NewProc("DnsFlushResolverCache")
)

const (
	// unknownLinkSpeedThreshold Windows 在未知物理速率时常返回 ^uint64(0) 或极大哨兵值。
	unknownLinkSpeedThreshold = uint64(10_000_000_000_000) // 10 Tbps 上限过滤哨兵值
)

// GetNetworkTopology 调用 Win32 iphlpapi.dll!GetAdaptersAddresses（AF_INET + GAA_FLAG_INCLUDE_GATEWAYS）
// 免拉起 PowerShell 直接提取本机首选出网物理网卡、物理协商速率、默认网关与 DNS 服务器。
func GetNetworkTopology() NetworkTopology {
	var bufLen uint32 = 16384
	var buf []byte
	flags := uint32(windows.GAA_FLAG_INCLUDE_GATEWAYS | windows.GAA_FLAG_INCLUDE_PREFIX)

	for attempt := 0; attempt < 3; attempt++ {
		buf = make([]byte, bufLen)
		addr := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET, flags, 0, addr, &bufLen)
		if err == nil {
			break
		}
		if errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) && bufLen > 0 {
			continue
		}
		return NetworkTopology{DNSServers: []string{}}
	}

	var best NetworkTopology
	bestScore := -1
	bestMetric := uint32(^uint32(0))

	for aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); aa != nil; aa = aa.Next {
		if aa.OperStatus != windows.IfOperStatusUp {
			continue
		}
		if aa.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK {
			continue
		}

		friendly := strings.TrimSpace(windows.UTF16PtrToString(aa.FriendlyName))
		desc := strings.TrimSpace(windows.UTF16PtrToString(aa.Description))

		var localIP string
		var prefixLen int
		for ua := aa.FirstUnicastAddress; ua != nil; ua = ua.Next {
			ip := ua.Address.IP()
			if ip == nil {
				continue
			}
			v4 := ip.To4()
			if v4 == nil || v4.IsLoopback() {
				continue
			}
			if localIP == "" || !v4.IsLinkLocalUnicast() {
				localIP = v4.String()
				prefixLen = int(ua.OnLinkPrefixLength)
				if !v4.IsLinkLocalUnicast() {
					break
				}
			}
		}
		if localIP == "" {
			continue
		}

		var gatewayIP string
		for gw := aa.FirstGatewayAddress; gw != nil; gw = gw.Next {
			ip := gw.Address.IP()
			if ip == nil {
				continue
			}
			v4 := ip.To4()
			if v4 == nil || v4.IsUnspecified() || v4.IsLoopback() {
				continue
			}
			gatewayIP = v4.String()
			break
		}

		dnsSeen := make(map[string]struct{})
		var dnsServers []string
		for ds := aa.FirstDnsServerAddress; ds != nil; ds = ds.Next {
			ip := ds.Address.IP()
			if ip == nil {
				continue
			}
			v4 := ip.To4()
			if v4 == nil || v4.IsUnspecified() {
				continue
			}
			s := v4.String()
			if _, ok := dnsSeen[s]; !ok {
				dnsSeen[s] = struct{}{}
				dnsServers = append(dnsServers, s)
			}
		}

		var macAddr string
		if aa.PhysicalAddressLength > 0 {
			n := int(aa.PhysicalAddressLength)
			if n > len(aa.PhysicalAddress) {
				n = len(aa.PhysicalAddress)
			}
			macAddr = strings.ToUpper(net.HardwareAddr(aa.PhysicalAddress[:n]).String())
		}

		ifaceType := "other"
		switch aa.IfType {
		case windows.IF_TYPE_ETHERNET_CSMACD:
			ifaceType = "ethernet"
		case windows.IF_TYPE_IEEE80211:
			ifaceType = "wifi"
		}

		var speedMbps uint64
		rawSpeed := aa.TransmitLinkSpeed
		if rawSpeed == 0 || rawSpeed >= unknownLinkSpeedThreshold {
			rawSpeed = aa.ReceiveLinkSpeed
		}
		if rawSpeed > 0 && rawSpeed < unknownLinkSpeedThreshold {
			speedMbps = rawSpeed / 1_000_000
		}

		score := 0
		if gatewayIP != "" {
			score += 1000
		}
		if parsed := net.ParseIP(localIP); parsed != nil && !parsed.IsLinkLocalUnicast() {
			score += 500
		}
		if !isVirtualAdapter(friendly, desc) {
			score += 250
		}
		if ifaceType == "ethernet" {
			score += 120
		} else if ifaceType == "wifi" {
			score += 100
		}
		if len(dnsServers) > 0 {
			score += 50
		}
		if speedMbps > 0 {
			score += 20
		}

		if score > bestScore || (score == bestScore && aa.Ipv4Metric < bestMetric) {
			bestScore = score
			bestMetric = aa.Ipv4Metric
			best = NetworkTopology{
				AdapterName:   friendly,
				Description:   desc,
				InterfaceType: ifaceType,
				LinkSpeedMbps: speedMbps,
				LocalIP:       localIP,
				CIDRPrefix:    prefixLen,
				MACAddress:    macAddr,
				GatewayIP:     gatewayIP,
				DNSServers:    dnsServers,
			}
		}
	}

	if best.DNSServers == nil {
		best.DNSServers = []string{}
	}
	EvaluateLinkDegradation(&best)
	return best
}

// FlushDNSCache 调用 Win32 dnsapi.dll!DnsFlushResolverCache 免子进程清空本机 DNS 解析缓存。
func FlushDNSCache() error {
	if err := procDnsFlushResolverCache.Find(); err != nil {
		return fmt.Errorf("未找到 dnsapi.dll!DnsFlushResolverCache: %w", err)
	}
	r, _, callErr := procDnsFlushResolverCache.Call()
	if r == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return fmt.Errorf("刷新本机 DNS 缓存失败: %v", callErr)
		}
		return errors.New("刷新本机 DNS 缓存失败")
	}
	return nil
}
