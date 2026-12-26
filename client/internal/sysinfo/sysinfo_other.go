//go:build !windows

package sysinfo

import (
	"os"
	"runtime"
)

type Sampler struct{}

func NewSampler() *Sampler { return &Sampler{} }

func (s *Sampler) Sample() Metrics {
	ip, _ := DetectPrimaryNetwork()
	return Metrics{LocalIP: ip}
}

func QueryUptimeSeconds() uint64      { return 0 }
func EnumDiskVolumes() []DiskVolume   { return nil }

func CollectProfile() HardwareProfile {
	host, _ := os.Hostname()
	ip, mac, iface := DetectPrimaryNetworkWithName()
	return HardwareProfile{
		HardwareUUID:   ComputeHardwareUUID("", "", runtime.GOARCH, host),
		Hostname:       host,
		OSVersion:      runtime.GOOS,
		Arch:           runtime.GOARCH,
		CPUCores:       runtime.NumCPU(),
		LogicalCPUs:    runtime.NumCPU(),
		NetworkAdapter: iface,
		LocalIP:        ip,
		MACAddress:     mac,
	}
}

func QueryForegroundWindow() (string, string) { return "", "" }

func DecodeConsoleOutput(raw []byte) string { return string(raw) }
