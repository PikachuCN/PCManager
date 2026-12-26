//go:build !windows

package ops

import (
	"net"
	"time"
)

func PingICMP(host string, timeout time.Duration) (float64, string, error) {
	ip, err := ResolveIPv4(host)
	if err != nil {
		return 0, "", err
	}
	ms, err := PingTCP(net.JoinHostPort(ip.String(), "80"), timeout)
	return ms, ip.String(), err
}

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
