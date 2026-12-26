//go:build windows

package ops

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modIphlpapi         = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreateFile  = modIphlpapi.NewProc("IcmpCreateFile")
	procIcmpCloseHandle = modIphlpapi.NewProc("IcmpCloseHandle")
	procIcmpSendEcho    = modIphlpapi.NewProc("IcmpSendEcho")
)

// icmpEchoReply 对应 Win32 ICMP_ECHO_REPLY（amd64/arm64 64 位对齐结构）。
type icmpEchoReply struct {
	Address       uint32
	Status        uint32
	RoundTripTime uint32
	DataSize      uint16
	Reserved      uint16
	Data          uintptr
	Options       struct {
		TTL         uint8
		TOS         uint8
		Flags       uint8
		OptionsSize uint8
		OptionsData uintptr
	}
}

// PingICMP 使用 Win32 iphlpapi.dll IcmpSendEcho 执行免管理员权限 ICMP Ping 测速。
func PingICMP(host string, timeout time.Duration) (rttMs float64, resolvedIP string, err error) {
	ip, err := ResolveIPv4(host)
	if err != nil {
		return 0, "", fmt.Errorf("解析主机 %s 失败: %w", host, err)
	}
	resolvedIP = ip.String()
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}

	h, _, callErr := procIcmpCreateFile.Call()
	if h == 0 || h == uintptr(windows.InvalidHandle) {
		return 0, resolvedIP, fmt.Errorf("IcmpCreateFile 失败: %v", callErr)
	}
	defer procIcmpCloseHandle.Call(h)

	// IPAddr 为网络字节序 uint32（小端内存按 4 字节 IP 顺序排布）
	addr := binary.LittleEndian.Uint32(ip.To4())
	payload := []byte("PCManagerICMPDiagPingPayload0001")
	replySize := unsafe.Sizeof(icmpEchoReply{}) + uintptr(len(payload)) + 64
	replyBuf := make([]byte, replySize)

	timeoutMs := uint32(timeout / time.Millisecond)
	if timeoutMs < 100 {
		timeoutMs = 100
	}

	started := time.Now()
	ret, _, sendErr := procIcmpSendEcho.Call(
		h,
		uintptr(addr),
		uintptr(unsafe.Pointer(&payload[0])),
		uintptr(len(payload)),
		0,
		uintptr(unsafe.Pointer(&replyBuf[0])),
		replySize,
		uintptr(timeoutMs),
	)
	elapsedMs := float64(time.Since(started).Microseconds()) / 1000.0
	if ret == 0 {
		if sendErr != nil && sendErr != windows.ERROR_SUCCESS {
			return 0, resolvedIP, fmt.Errorf("请求超时 (%v)", sendErr)
		}
		return 0, resolvedIP, errors.New("ICMP 请求超时")
	}

	rep := (*icmpEchoReply)(unsafe.Pointer(&replyBuf[0]))
	if rep.Status != 0 {
		return 0, resolvedIP, fmt.Errorf("ICMP 不可达 (status=%d)", rep.Status)
	}
	// 当内核返回 0ms（局域网亚毫秒）时保留微秒级实测精度，否则取内核 RTT
	if rep.RoundTripTime > 0 {
		rttMs = float64(rep.RoundTripTime)
	} else {
		rttMs = elapsedMs
		if rttMs < 0.1 {
			rttMs = 0.1
		}
	}
	return rttMs, resolvedIP, nil
}

// PingTCP 兜底 TCP 建连测速（供服务端 HTTP 连通性探测使用）。
func PingTCP(address string, timeout time.Duration) (float64, error) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	started := time.Now()
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return 0, err
	}
	_ = conn.Close()
	return float64(time.Since(started).Microseconds()) / 1000.0, nil
}
