package netiputil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const (
	defaultPublicIPTimeout = 4 * time.Second
	maxPublicIPBodyBytes   = 512
)

var defaultPublicIPEndpoints = []string{
	"https://4.ipw.cn",
	"https://myip.ipip.net/ip",
	"https://api.ipify.org",
	"https://ipv4.icanhazip.com",
	"https://ifconfig.me/ip",
}

var reservedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("100::/64"),
}

func cleanIP(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = s[1 : len(s)-1]
	}
	if idx := strings.IndexByte(s, '%'); idx > 0 {
		s = s[:idx]
	}
	return s
}

func isReserved(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	for _, p := range reservedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// IsPrivateIP reports whether ipStr parses as a private, loopback, CGNAT, or reserved IP.
func IsPrivateIP(ipStr string) bool {
	addr, err := netip.ParseAddr(cleanIP(ipStr))
	if err != nil {
		return false
	}
	return isReserved(addr)
}

// IsPublicIP reports whether ipStr is a valid globally routable public IPv4/IPv6 address.
func IsPublicIP(ipStr string) bool {
	raw := strings.TrimSpace(ipStr)
	if raw == "" || strings.Contains(raw, "%") {
		return false
	}
	addr, err := netip.ParseAddr(cleanIP(raw))
	if err != nil || addr.Zone() != "" {
		return false
	}
	return !isReserved(addr)
}

// CanonicalPublicIP returns the unmapped canonical public IP or "".
func CanonicalPublicIP(ipStr string) string {
	if !IsPublicIP(ipStr) {
		return ""
	}
	addr, err := netip.ParseAddr(cleanIP(ipStr))
	if err != nil {
		return ""
	}
	return addr.Unmap().String()
}

// SelectPreferredPublicIP prefers a valid reported public IP without letting private/CGNAT IPs clobber an existing public IP.
func SelectPreferredPublicIP(existingIP, reportedIP string) (chosen string, updated bool) {
	if pub := CanonicalPublicIP(reportedIP); pub != "" {
		prev := CanonicalPublicIP(existingIP)
		return pub, pub != prev
	}
	if prev := CanonicalPublicIP(existingIP); prev != "" {
		return prev, false
	}
	return "", false
}

// DetectPublicIP races the built-in plain-text endpoints in parallel and returns the first valid public IP.
func DetectPublicIP(ctx context.Context) (string, string, error) {
	return DetectPublicIPWithEndpoints(ctx, nil, defaultPublicIPEndpoints)
}

// DetectPublicIPWithEndpoints queries plain-text IP endpoints concurrently, prioritizing public IPv4.
func DetectPublicIPWithEndpoints(ctx context.Context, client *http.Client, endpoints []string) (string, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(endpoints) == 0 {
		return "", "", errors.New("no endpoints configured")
	}
	if client == nil {
		client = &http.Client{Timeout: defaultPublicIPTimeout}
	}

	type result struct {
		ip       string
		isV4     bool
		endpoint string
		err      error
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	ch := make(chan result, len(endpoints))
	for _, ep := range endpoints {
		endpoint := strings.TrimSpace(ep)
		go func() {
			ip, isV4, err := fetchIP(runCtx, client, endpoint)
			ch <- result{ip: ip, isV4: isV4, endpoint: endpoint, err: err}
		}()
	}

	var firstV6, firstV6EP string
	var lastErr error
	for i := 0; i < len(endpoints); i++ {
		select {
		case <-ctx.Done():
			if firstV6 != "" {
				return firstV6, firstV6EP, nil
			}
			return "", "", ctx.Err()
		case r := <-ch:
			if r.err != nil {
				lastErr = r.err
				continue
			}
			if r.isV4 {
				cancel()
				return r.ip, r.endpoint, nil
			}
			if firstV6 == "" {
				firstV6 = r.ip
				firstV6EP = r.endpoint
			}
		}
	}

	if firstV6 != "" {
		return firstV6, firstV6EP, nil
	}
	if lastErr != nil {
		return "", "", fmt.Errorf("detect public IP failed: %w", lastErr)
	}
	return "", "", errors.New("no valid public IP returned")
}

func fetchIP(ctx context.Context, client *http.Client, endpoint string) (string, bool, error) {
	reqCtx, cancel := context.WithTimeout(ctx, defaultPublicIPTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", "PCManager-Server/1.0")
	req.Header.Set("Accept", "text/plain")

	resp, err := client.Do(req)
	if err != nil {
		return "", false, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", false, fmt.Errorf("HTTP %d from %s", resp.StatusCode, endpoint)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml") {
		return "", false, fmt.Errorf("HTML response from %s", endpoint)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPublicIPBodyBytes))
	if err != nil {
		return "", false, err
	}
	raw := strings.TrimSpace(string(body))
	if raw == "" || strings.ContainsAny(raw, "<>\r\n\t ") {
		return "", false, fmt.Errorf("invalid body from %s", endpoint)
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil || addr.Zone() != "" {
		return "", false, fmt.Errorf("non-IP body from %s", endpoint)
	}
	addr = addr.Unmap()
	if isReserved(addr) {
		return "", false, fmt.Errorf("non-public IP %s from %s", addr, endpoint)
	}
	return addr.String(), addr.Is4(), nil
}
