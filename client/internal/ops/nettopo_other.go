//go:build !windows

package ops

import (
	"errors"
	"net"
	"strings"
)

// GetNetworkTopology 非 Windows 平台的轻量网络拓扑回退实现。
func GetNetworkTopology() NetworkTopology {
	topo := NetworkTopology{
		InterfaceType: "other",
		DNSServers:    []string{},
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return topo
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualAdapter(iface.Name, "") {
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
			ones, _ := ipNet.Mask.Size()
			topo.AdapterName = iface.Name
			topo.Description = iface.Name
			topo.InterfaceType = "ethernet"
			topo.LocalIP = v4.String()
			topo.CIDRPrefix = ones
			topo.MACAddress = strings.ToUpper(iface.HardwareAddr.String())
			return topo
		}
	}
	return topo
}

// FlushDNSCache 非 Windows 平台占位返回。
func FlushDNSCache() error {
	return errors.New("当前操作系统不支持 Win32 DnsFlushResolverCache")
}
