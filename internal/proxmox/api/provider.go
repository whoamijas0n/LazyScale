package pveapi

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/whoamijas0n/lazyscale/internal/config"
	"github.com/whoamijas0n/lazyscale/internal/domain"
)

// Provider implements domain.ProxmoxProvider using Proxmox VE REST API (/api2/json)
// and/or HostExecutor (local on PVE node or SSH from a dedicated admin LXC).
type Provider struct {
	cfg        config.ProxmoxConfig
	exec       domain.HostExecutor
	httpClient *http.Client
	hasAPI     bool
}

// New creates a dual-mode Proxmox VE provider.
func New(cfg config.ProxmoxConfig, exec domain.HostExecutor) *Provider {
	hasAPI := cfg.APIURL != "" && cfg.APITokenID != "" && cfg.APITokenSecret != ""
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.InsecureTLS, //nolint:gosec // configurable for homelab self-signed PVE certs
		},
	}
	return &Provider{
		cfg:  cfg,
		exec: exec,
		httpClient: &http.Client{
			Transport: tr,
			Timeout:   8 * time.Second,
		},
		hasAPI: hasAPI,
	}
}

func (p *Provider) Mode() string {
	switch {
	case p.hasAPI && p.exec != nil && p.exec.IsLocal():
		return "local+api"
	case p.hasAPI && p.exec != nil:
		return "remote-api+ssh (" + p.exec.Target() + ")"
	case p.hasAPI:
		return "remote-api (" + p.cfg.APIURL + ")"
	case p.exec != nil && p.exec.IsLocal():
		return "local-host"
	case p.exec != nil:
		return "remote-ssh (" + p.exec.Target() + ")"
	default:
		return "disabled"
	}
}

func (p *Provider) Available(ctx context.Context) bool {
	if p.cfg.Enabled != nil && !*p.cfg.Enabled {
		return false
	}
	if p.hasAPI {
		return true
	}
	if p.exec == nil {
		return false
	}
	if p.exec.IsLocal() {
		return true
	}
	// Quick connectivity check over SSH when running remotely
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := p.exec.Run(c, "which", "pct")
	return err == nil
}

func (p *Provider) ListNodes(ctx context.Context) ([]domain.ProxmoxNode, error) {
	if p.hasAPI {
		if nodes, err := p.listNodesAPI(ctx); err == nil {
			return nodes, nil
		}
	}
	if p.exec == nil {
		return nil, fmt.Errorf("no Proxmox API or HostExecutor available")
	}
	res, err := p.exec.Run(ctx, "pvesh", "get", "/nodes", "--output-format", "json")
	if err == nil {
		if nodes, pErr := parsePVENodesJSON([]byte(res.Stdout)); pErr == nil && len(nodes) > 0 {
			return nodes, nil
		}
	}
	// Minimal hostname fallback
	hn, err := p.exec.Run(ctx, "hostname", "-s")
	if err != nil {
		return nil, err
	}
	return []domain.ProxmoxNode{{Name: strings.TrimSpace(hn.Stdout), Status: "online"}}, nil
}

func (p *Provider) ListGuests(ctx context.Context) ([]domain.ProxmoxGuest, error) {
	if p.hasAPI {
		if guests, err := p.listGuestsAPI(ctx); err == nil {
			return guests, nil
		}
	}
	if p.exec == nil {
		return nil, fmt.Errorf("no Proxmox API or HostExecutor available")
	}
	return p.listGuestsExec(ctx)
}

func (p *Provider) ReadLXCConfig(ctx context.Context, vmid int) (string, error) {
	if err := domain.ValidateVMID(vmid); err != nil {
		return "", err
	}
	if p.exec != nil {
		return p.exec.ReadFile(ctx, fmt.Sprintf("/etc/pve/lxc/%d.conf", vmid))
	}
	return "", fmt.Errorf("HostExecutor required to read /etc/pve/lxc/%d.conf", vmid)
}

func (p *Provider) AuditHostNetwork(ctx context.Context) (*domain.HostNetworkAudit, error) {
	if p.exec == nil {
		return nil, fmt.Errorf("HostExecutor required for host network audit")
	}
	audit := &domain.HostNetworkAudit{
		HostLabel: p.exec.Target(),
	}

	if res, err := p.exec.Run(ctx, "sysctl", "-n", "net.ipv4.ip_forward"); err == nil {
		audit.IPv4Forwarding = strings.TrimSpace(res.Stdout) == "1"
	}
	if res, err := p.exec.Run(ctx, "sysctl", "-n", "net.ipv6.conf.all.forwarding"); err == nil {
		audit.IPv6Forwarding = strings.TrimSpace(res.Stdout) == "1"
	}

	// Default route NIC — if it is a Linux bridge (e.g. vmbr0), resolve its underlying physical NIC
	// so ethtool UDP GRO targets the real hardware interface instead of the virtual bridge.
	if res, err := p.exec.Run(ctx, "ip", "-o", "route", "show", "default"); err == nil {
		nic := parseDefaultNIC(res.Stdout)
		if strings.HasPrefix(nic, "vmbr") && domain.ValidateIfaceName(nic) == nil {
			if brRes, bErr := p.exec.Run(ctx, "ls", "-1", "/sys/class/net/"+nic+"/brif"); bErr == nil {
				if phys := PickPhysicalNIC(brRes.Stdout); phys != "" {
					nic = phys
				}
			}
		}
		audit.PrimaryNIC = nic
	}

	// UDP GRO status on primary NIC
	if audit.PrimaryNIC != "" && domain.ValidateIfaceName(audit.PrimaryNIC) == nil {
		if res, err := p.exec.Run(ctx, "ethtool", "-k", audit.PrimaryNIC); err == nil {
			audit.UDPGROEnabled = strings.Contains(res.Stdout, "rx-udp-gro-forwarding: on")
		}
	}

	// Bridges (vmbr*)
	if res, err := p.exec.Run(ctx, "ip", "-o", "-4", "addr", "show"); err == nil {
		audit.Bridges = ParseBridgeAddrs(res.Stdout)
	}

	// Tailscale daemon status on Proxmox host itself
	if _, err := p.exec.Run(ctx, "which", "tailscale"); err == nil {
		audit.TailscaleInstalled = true
		if st, sErr := p.exec.Run(ctx, "systemctl", "is-active", "tailscaled"); sErr == nil && strings.TrimSpace(st.Stdout) == "active" {
			audit.TailscaleRunning = true
		}
	} else {
		audit.Notes = append(audit.Notes, "Hypervisor has no tailscale installed (clean PVE host — Gateway LXC topology).")
	}

	return audit, nil
}

// --- Proxmox REST API (/api2/json) ---

func (p *Provider) apiGet(ctx context.Context, path string) ([]byte, error) {
	base := strings.TrimRight(p.cfg.APIURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api2/json"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf("PVEAPIToken=%s=%s", p.cfg.APITokenID, p.cfg.APITokenSecret))
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("pve api %s status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("decode pve envelope: %w", err)
	}
	return env.Data, nil
}

func (p *Provider) listNodesAPI(ctx context.Context) ([]domain.ProxmoxNode, error) {
	data, err := p.apiGet(ctx, "/nodes")
	if err != nil {
		return nil, err
	}
	return parsePVENodesJSON(data)
}

func (p *Provider) listGuestsAPI(ctx context.Context) ([]domain.ProxmoxGuest, error) {
	nodes, err := p.listNodesAPI(ctx)
	if err != nil {
		return nil, err
	}
	var guests []domain.ProxmoxGuest
	for _, n := range nodes {
		if domain.ValidateNodeName(n.Name) != nil {
			continue
		}
		// LXCs
		if lxcData, err := p.apiGet(ctx, "/nodes/"+n.Name+"/lxc"); err == nil {
			var items []struct {
				VMID   int    `json:"vmid"`
				Name   string `json:"name"`
				Status string `json:"status"`
				Tags   string `json:"tags"`
			}
			if json.Unmarshal(lxcData, &items) == nil {
				for _, it := range items {
					g := domain.ProxmoxGuest{
						VMID:       it.VMID,
						Name:       it.Name,
						Type:       domain.GuestLXC,
						Node:       n.Name,
						Status:     it.Status,
						Tags:       splitTags(it.Tags),
						ConfigPath: fmt.Sprintf("/etc/pve/lxc/%d.conf", it.VMID),
					}
					if cfgData, cErr := p.apiGet(ctx, fmt.Sprintf("/nodes/%s/lxc/%d/config", n.Name, it.VMID)); cErr == nil {
						enrichLXCFromAPIConfig(&g, cfgData)
					}
					if p.exec != nil && !g.HasTUN {
						if rawCfg, rErr := p.ReadLXCConfig(ctx, it.VMID); rErr == nil {
							EnrichGuestFromLXCConf(&g, rawCfg)
						}
					}
					guests = append(guests, g)
				}
			}
		}

		// QEMU VMs
		if vmData, err := p.apiGet(ctx, "/nodes/"+n.Name+"/qemu"); err == nil {
			var items []struct {
				VMID   int    `json:"vmid"`
				Name   string `json:"name"`
				Status string `json:"status"`
				Tags   string `json:"tags"`
			}
			if json.Unmarshal(vmData, &items) == nil {
				for _, it := range items {
					g := domain.ProxmoxGuest{
						VMID:   it.VMID,
						Name:   it.Name,
						Type:   domain.GuestVM,
						Node:   n.Name,
						Status: it.Status,
						Tags:   splitTags(it.Tags),
					}
					if it.Status == "running" {
						if gaData, gErr := p.apiGet(ctx, fmt.Sprintf("/nodes/%s/qemu/%d/agent/network-get-interfaces", n.Name, it.VMID)); gErr == nil {
							g.LANIPs = ParseGuestAgentIPs(gaData)
						}
					}
					guests = append(guests, g)
				}
			}
		}
	}
	return guests, nil
}

// --- HostExecutor discovery fallback (works immediately with SSH keys!) ---

func (p *Provider) listGuestsExec(ctx context.Context) ([]domain.ProxmoxGuest, error) {
	nodeName := p.cfg.DefaultNode
	if nodeName == "" {
		if hn, err := p.exec.Run(ctx, "hostname", "-s"); err == nil {
			nodeName = strings.TrimSpace(hn.Stdout)
		} else {
			nodeName = "pve"
		}
	}

	var guests []domain.ProxmoxGuest

	// 1. LXC containers via `pct list`
	if res, err := p.exec.Run(ctx, "pct", "list"); err == nil {
		lxcs := ParsePctList(res.Stdout, nodeName)
		for i := range lxcs {
			g := &lxcs[i]
			if rawCfg, cErr := p.exec.ReadFile(ctx, g.ConfigPath); cErr == nil {
				EnrichGuestFromLXCConf(g, rawCfg)
			}
			// If DHCP or IP missing from .conf and container is running, query live IP inside LXC
			if g.Status == "running" && len(g.LANIPs) == 0 {
				if ipRes, iErr := p.exec.Run(ctx, "pct", "exec", strconv.Itoa(g.VMID), "--", "hostname", "-I"); iErr == nil {
					g.LANIPs = parseHostnameI(ipRes.Stdout)
				}
			}
			guests = append(guests, *g)
		}
	}

	// 2. QEMU VMs via `qm list`
	if res, err := p.exec.Run(ctx, "qm", "list"); err == nil {
		vms := ParseQmList(res.Stdout, nodeName)
		for i := range vms {
			g := &vms[i]
			if rawCfg, cErr := p.exec.ReadFile(ctx, fmt.Sprintf("/etc/pve/qemu-server/%d.conf", g.VMID)); cErr == nil {
				g.Bridges = parseNetBridges(rawCfg)
			}
			if g.Status == "running" {
				if gaRes, gErr := p.exec.Run(ctx, "qm", "guest", "cmd", strconv.Itoa(g.VMID), "network-get-interfaces"); gErr == nil {
					g.LANIPs = ParseGuestAgentIPs([]byte(gaRes.Stdout))
				}
			}
			guests = append(guests, *g)
		}
	}

	return guests, nil
}

// --- Pure parsers (100% unit-testable) ---

func parsePVENodesJSON(raw []byte) ([]domain.ProxmoxNode, error) {
	var items []struct {
		Node   string  `json:"node"`
		Status string  `json:"status"`
		CPU    float64 `json:"cpu"`
		MaxCPU int     `json:"maxcpu"`
		Mem    int64   `json:"mem"`
		MaxMem int64   `json:"maxmem"`
		Uptime int64   `json:"uptime"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	out := make([]domain.ProxmoxNode, 0, len(items))
	for _, it := range items {
		out = append(out, domain.ProxmoxNode{
			Name:      it.Node,
			Status:    it.Status,
			CPU:       it.CPU,
			MaxCPU:    it.MaxCPU,
			MemBytes:  it.Mem,
			MaxMem:    it.MaxMem,
			UptimeSec: it.Uptime,
		})
	}
	return out, nil
}

// ParsePctList parses `pct list` output.
func ParsePctList(raw, node string) []domain.ProxmoxGuest {
	var out []domain.ProxmoxGuest
	sc := bufio.NewScanner(strings.NewReader(raw))
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			if strings.HasPrefix(line, "VMID") {
				continue
			}
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		vmid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		status := fields[1]
		name := fields[len(fields)-1]
		if len(fields) == 2 {
			name = fmt.Sprintf("ct-%d", vmid)
		}
		out = append(out, domain.ProxmoxGuest{
			VMID:       vmid,
			Name:       name,
			Type:       domain.GuestLXC,
			Node:       node,
			Status:     status,
			ConfigPath: fmt.Sprintf("/etc/pve/lxc/%d.conf", vmid),
		})
	}
	return out
}

// ParseQmList parses `qm list` output.
func ParseQmList(raw, node string) []domain.ProxmoxGuest {
	var out []domain.ProxmoxGuest
	sc := bufio.NewScanner(strings.NewReader(raw))
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			if strings.HasPrefix(line, "VMID") {
				continue
			}
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		vmid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		out = append(out, domain.ProxmoxGuest{
			VMID:   vmid,
			Name:   fields[1],
			Type:   domain.GuestVM,
			Node:   node,
			Status: fields[2],
		})
	}
	return out
}

var (
	ipParamRe     = regexp.MustCompile(`ip=([0-9.]+)(?:/\d+)?`)
	bridgeParamRe = regexp.MustCompile(`bridge=([a-zA-Z0-9._-]+)`)
)

// EnrichGuestFromLXCConf parses /etc/pve/lxc/<vmid>.conf to detect unprivileged, IPs, bridges, and /dev/net/tun.
func EnrichGuestFromLXCConf(g *domain.ProxmoxGuest, conf string) {
	hasCgroup := false
	hasMount := false
	sc := bufio.NewScanner(strings.NewReader(conf))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "unprivileged:"):
			g.Unprivileged = strings.TrimSpace(strings.TrimPrefix(line, "unprivileged:")) == "1"
		case strings.HasPrefix(line, "ostype:"):
			g.OSType = strings.TrimSpace(strings.TrimPrefix(line, "ostype:"))
		case strings.HasPrefix(line, "net"):
			if m := ipParamRe.FindStringSubmatch(line); m != nil && m[1] != "dhcp" {
				g.LANIPs = appendUnique(g.LANIPs, m[1])
			}
			if m := bridgeParamRe.FindStringSubmatch(line); m != nil {
				g.Bridges = appendUnique(g.Bridges, m[1])
			}
		case strings.Contains(line, "10:200"):
			hasCgroup = true
		case strings.Contains(line, "/dev/net/tun"):
			hasMount = true
		}
	}
	g.HasTUN = hasCgroup && hasMount
}

func enrichLXCFromAPIConfig(g *domain.ProxmoxGuest, raw []byte) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return
	}
	if u, ok := m["unprivileged"].(float64); ok && u == 1 {
		g.Unprivileged = true
	}
	for k, v := range m {
		if strings.HasPrefix(k, "net") {
			if s, ok := v.(string); ok {
				if match := ipParamRe.FindStringSubmatch(s); match != nil && match[1] != "dhcp" {
					g.LANIPs = appendUnique(g.LANIPs, match[1])
				}
				if match := bridgeParamRe.FindStringSubmatch(s); match != nil {
					g.Bridges = appendUnique(g.Bridges, match[1])
				}
			}
		}
	}
}

// ParseGuestAgentIPs extracts non-loopback LAN IPv4 addresses from QEMU Guest Agent JSON.
func ParseGuestAgentIPs(raw []byte) []string {
	var wrapped struct {
		Result []guestAgentIface `json:"result"`
	}
	var direct []guestAgentIface
	var ifaces []guestAgentIface
	if err := json.Unmarshal(raw, &wrapped); err == nil && len(wrapped.Result) > 0 {
		ifaces = wrapped.Result
	} else if err := json.Unmarshal(raw, &direct); err == nil {
		ifaces = direct
	}
	var ips []string
	for _, ifc := range ifaces {
		if ifc.Name == "lo" || strings.HasPrefix(ifc.Name, "tailscale") || strings.HasPrefix(ifc.Name, "docker") {
			continue
		}
		for _, a := range ifc.IPAddresses {
			if a.Type == "ipv4" && a.Address != "" && !strings.HasPrefix(a.Address, "127.") {
				ips = appendUnique(ips, a.Address)
			}
		}
	}
	return ips
}

type guestAgentIface struct {
	Name        string `json:"name"`
	IPAddresses []struct {
		Address string `json:"ip-address"`
		Type    string `json:"ip-address-type"`
	} `json:"ip-addresses"`
}

// ParseBridgeAddrs extracts vmbr* IPv4 addresses and normalized network CIDRs from `ip -o -4 addr show`.
func ParseBridgeAddrs(raw string) []domain.BridgeInfo {
	var out []domain.BridgeInfo
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		iface := fields[1]
		if !strings.HasPrefix(iface, "vmbr") {
			continue
		}
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "inet" {
				pfx, err := netip.ParsePrefix(fields[i+1])
				if err == nil {
					out = append(out, domain.BridgeInfo{
						Name:    iface,
						Address: pfx.Addr().String(),
						CIDR:    pfx.Masked().String(),
					})
				}
			}
		}
	}
	return out
}

func parseDefaultNIC(raw string) string {
	fields := strings.Fields(raw)
	for i := 0; i < len(fields)-1; i++ {
		if fields[i] == "dev" {
			return fields[i+1]
		}
	}
	return ""
}

// PickPhysicalNIC selects the real hardware NIC from /sys/class/net/<bridge>/brif listing,
// skipping virtual container/VM interfaces (veth*, tap*, fwpr*, fwln*).
func PickPhysicalNIC(brifListing string) string {
	for _, line := range strings.Split(brifListing, "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		if strings.HasPrefix(name, "veth") ||
			strings.HasPrefix(name, "tap") ||
			strings.HasPrefix(name, "fw") ||
			strings.HasPrefix(name, "docker") ||
			strings.HasPrefix(name, "br-") {
			continue
		}
		if domain.ValidateIfaceName(name) == nil {
			return name
		}
	}
	return ""
}

func parseHostnameI(raw string) []string {
	var out []string
	for _, tok := range strings.Fields(raw) {
		addr, err := netip.ParseAddr(tok)
		if err != nil || !addr.Is4() || addr.IsLoopback() {
			continue
		}
		// Exclude Tailscale CGNAT when discovering guest LAN IPs
		if netip.MustParsePrefix("100.64.0.0/10").Contains(addr) {
			continue
		}
		out = appendUnique(out, addr.String())
	}
	return out
}

func parseNetBridges(conf string) []string {
	var out []string
	for _, m := range bridgeParamRe.FindAllStringSubmatch(conf, -1) {
		out = appendUnique(out, m[1])
	}
	return out
}

func splitTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.FieldsFunc(raw, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func appendUnique(list []string, v string) []string {
	for _, existing := range list {
		if existing == v {
			return list
		}
	}
	return append(list, v)
}
