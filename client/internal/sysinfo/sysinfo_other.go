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

func CollectProfile() HardwareProfile {
	host, _ := os.Hostname()
	ip, mac := DetectPrimaryNetwork()
	return HardwareProfile{
		HardwareUUID: ComputeHardwareUUID("", "", runtime.GOARCH, host),
		Hostname:     host,
		OSVersion:    runtime.GOOS,
		Arch:         runtime.GOARCH,
		CPUCores:     runtime.NumCPU(),
		LocalIP:      ip,
		MACAddress:   mac,
	}
}

func QueryForegroundWindow() (string, string) { return "", "" }

func DecodeConsoleOutput(raw []byte) string { return string(raw) }
