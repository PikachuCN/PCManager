package netiputil

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

// GeoResolver provides offline IP location resolution with zero external network calls:
//   - Private / LAN / Loopback / CGNAT addresses are labeled clearly ("局域网" / "本机环回" / "运营商内网").
//   - Optional offline qqwry.dat (placed under <DataDir>/geo/qqwry.dat) resolves public IPv4 geolocation.
type GeoResolver struct {
	dir string

	mu    sync.RWMutex
	qqwry []byte
	first uint32
	last  uint32
}

func NewGeoResolver(dir string) *GeoResolver {
	r := &GeoResolver{dir: dir}
	r.Reload()
	return r
}

// Reload loads <dir>/qqwry.dat into memory if present.
func (r *GeoResolver) Reload() {
	if r == nil || strings.TrimSpace(r.dir) == "" {
		return
	}
	path := filepath.Join(r.dir, "qqwry.dat")
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) < 8 {
		return
	}
	first := binary.LittleEndian.Uint32(raw[0:4])
	last := binary.LittleEndian.Uint32(raw[4:8])
	if int(last)+7 > len(raw) || first > last {
		return
	}
	r.mu.Lock()
	r.qqwry = raw
	r.first = first
	r.last = last
	r.mu.Unlock()
}

// HasDatabase reports whether an offline qqwry.dat database is loaded.
func (r *GeoResolver) HasDatabase() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.qqwry) > 8
}

// Close releases in-memory database buffers.
func (r *GeoResolver) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.qqwry = nil
	r.mu.Unlock()
}

// Lookup returns a human-readable location string for an IP address.
func (r *GeoResolver) Lookup(ipStr string) string {
	cleaned := cleanIP(ipStr)
	if cleaned == "" {
		return ""
	}
	addr, err := netip.ParseAddr(cleaned)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()

	if addr.IsLoopback() {
		return "本机环回"
	}
	if addr.IsPrivate() || addr.IsLinkLocalUnicast() {
		return "局域网"
	}
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	if cgnat.Contains(addr) {
		return "运营商内网"
	}
	if isReserved(addr) {
		return "保留地址"
	}

	if addr.Is4() {
		if loc := r.lookupQQWry(addr.As4()); loc != "" {
			return loc
		}
	}
	return "公网 IP"
}

func (r *GeoResolver) lookupQQWry(ip [4]byte) string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	data := r.qqwry
	first := r.first
	last := r.last
	r.mu.RUnlock()

	if len(data) < 8 {
		return ""
	}

	target := binary.BigEndian.Uint32(ip[:])
	low := uint32(0)
	high := (last - first) / 7

	var recOffset uint32
	for low <= high {
		mid := (low + high) / 2
		off := first + mid*7
		if int(off+7) > len(data) {
			return ""
		}
		startIP := binary.LittleEndian.Uint32(data[off : off+4])
		if target < startIP {
			if mid == 0 {
				return ""
			}
			high = mid - 1
		} else {
			recOff := readUint24(data, off+4)
			if int(recOff+4) > len(data) {
				return ""
			}
			endIP := binary.LittleEndian.Uint32(data[recOff : recOff+4])
			if target > endIP {
				low = mid + 1
			} else {
				recOffset = recOff
				break
			}
		}
	}
	if recOffset == 0 {
		return ""
	}

	country, area := parseQQWryRecord(data, recOffset+4)
	country = cleanQQWryField(country)
	area = cleanQQWryField(area)
	if country != "" && area != "" && !strings.Contains(country, area) {
		return country + " " + area
	}
	if country != "" {
		return country
	}
	return area
}

func readUint24(b []byte, off uint32) uint32 {
	return uint32(b[off]) | uint32(b[off+1])<<8 | uint32(b[off+2])<<16
}

func parseQQWryRecord(data []byte, off uint32) (string, string) {
	if int(off) >= len(data) {
		return "", ""
	}
	mode := data[off]
	switch mode {
	case 0x01:
		nextOff := readUint24(data, off+1)
		return parseQQWryRecord(data, nextOff)
	case 0x02:
		countryOff := readUint24(data, off+1)
		country, _ := readGBKString(data, countryOff)
		area := readQQWryArea(data, off+4)
		return country, area
	default:
		country, nextOff := readGBKString(data, off)
		area := readQQWryArea(data, nextOff)
		return country, area
	}
}

func readQQWryArea(data []byte, off uint32) string {
	if int(off) >= len(data) {
		return ""
	}
	if data[off] == 0x01 || data[off] == 0x02 {
		ptr := readUint24(data, off+1)
		if ptr == 0 {
			return ""
		}
		s, _ := readGBKString(data, ptr)
		return s
	}
	s, _ := readGBKString(data, off)
	return s
}

func readGBKString(data []byte, off uint32) (string, uint32) {
	if int(off) >= len(data) {
		return "", off
	}
	end := off
	for int(end) < len(data) && data[end] != 0 {
		end++
	}
	raw := data[off:end]
	reader := transform.NewReader(bytes.NewReader(raw), simplifiedchinese.GB18030.NewDecoder())
	decoded, err := io.ReadAll(reader)
	if err != nil {
		return string(raw), end + 1
	}
	return string(decoded), end + 1
}

func cleanQQWryField(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.Contains(s, "CZ88.NET") {
		return ""
	}
	return s
}
