package localapi

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

var (
	tailscaleCGNAT = netip.MustParsePrefix("100.64.0.0/10")
	tailscaleULA   = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// ProcTCPConn holds a parsed ESTABLISHED inbound TCP connection from a Tailscale peer.
type ProcTCPConn struct {
	LocalIP    string
	LocalPort  uint16
	RemoteIP   string
	RemotePort uint16
	Proto      string
	State      string
}

// ReadProcNetTailscaleTCP reads /proc/net/tcp and /proc/net/tcp6 and returns active Tailscale peer connections.
func ReadProcNetTailscaleTCP() ([]ProcTCPConn, error) {
	var all []ProcTCPConn
	if data, err := os.ReadFile("/proc/net/tcp"); err == nil {
		all = append(all, ParseProcNetTCP(string(data), false)...)
	}
	if data, err := os.ReadFile("/proc/net/tcp6"); err == nil {
		all = append(all, ParseProcNetTCP(string(data), true)...)
	}
	return all, nil
}

// ParseProcNetTCP parses Linux /proc/net/tcp (or tcp6) content and keeps ESTABLISHED connections from Tailscale IPs.
func ParseProcNetTCP(content string, ipv6 bool) []ProcTCPConn {
	var out []ProcTCPConn
	seen := map[string]struct{}{}
	sc := bufio.NewScanner(strings.NewReader(content))
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		// State 01 == TCP_ESTABLISHED
		if fields[3] != "01" {
			continue
		}
		localAddr, localPort, ok1 := parseProcAddr(fields[1], ipv6)
		remoteAddr, remotePort, ok2 := parseProcAddr(fields[2], ipv6)
		if !ok1 || !ok2 {
			continue
		}
		if !isTailscaleAddr(remoteAddr) {
			continue
		}
		localAddr = localAddr.Unmap()
		remoteAddr = remoteAddr.Unmap()
		// Exclude self-to-self connections where local == remote
		if localAddr == remoteAddr {
			continue
		}
		key := fmt.Sprintf("%s:%d->%d", remoteAddr.String(), remotePort, localPort)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		proto := "tcp"
		if ipv6 {
			proto = "tcp6"
		}
		out = append(out, ProcTCPConn{
			LocalIP:    localAddr.String(),
			LocalPort:  localPort,
			RemoteIP:   remoteAddr.String(),
			RemotePort: remotePort,
			Proto:      proto,
			State:      "ESTABLISHED",
		})
	}
	return out
}

func isTailscaleAddr(addr netip.Addr) bool {
	if addr.Is4In6() {
		addr = addr.Unmap()
	}
	return tailscaleCGNAT.Contains(addr) || tailscaleULA.Contains(addr)
}

func parseProcAddr(token string, ipv6 bool) (netip.Addr, uint16, bool) {
	ipHex, portHex, ok := strings.Cut(token, ":")
	if !ok {
		return netip.Addr{}, 0, false
	}
	p64, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return netip.Addr{}, 0, false
	}
	if !ipv6 {
		if len(ipHex) != 8 {
			return netip.Addr{}, 0, false
		}
		b, err := hex.DecodeString(ipHex)
		if err != nil || len(b) != 4 {
			return netip.Addr{}, 0, false
		}
		// Linux /proc/net/tcp stores IPv4 in host little-endian 32-bit word
		addr := netip.AddrFrom4([4]byte{b[3], b[2], b[1], b[0]})
		return addr, uint16(p64), true
	}

	if len(ipHex) != 32 {
		return netip.Addr{}, 0, false
	}
	b, err := hex.DecodeString(ipHex)
	if err != nil || len(b) != 16 {
		return netip.Addr{}, 0, false
	}
	var out [16]byte
	// Each 4-byte group is little-endian in /proc/net/tcp6
	for g := 0; g < 16; g += 4 {
		out[g+0] = b[g+3]
		out[g+1] = b[g+2]
		out[g+2] = b[g+1]
		out[g+3] = b[g+0]
	}
	return netip.AddrFrom16(out), uint16(p64), true
}
