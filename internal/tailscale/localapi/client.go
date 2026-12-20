package localapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/whoamijas0n/lazyscale/internal/domain"
)

var defaultSockets = []string{
	"/run/tailscale/tailscaled.sock",
	"/var/run/tailscale/tailscaled.sock",
}

// Client implements domain.LocalNodeProvider using tailscaled's LocalAPI Unix Domain Socket
// plus controlled CLI invocations for streaming diagnostics and daemon actions.
type Client struct {
	socketPath string
	httpClient *http.Client
	binPath    string
}

// New creates a LocalAPI client targeting socketPath (auto-detected if empty).
func New(socketPath string) *Client {
	if socketPath == "" {
		socketPath = detectSocket()
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
	}
	bin := "tailscale"
	if p, err := exec.LookPath("tailscale"); err == nil {
		bin = p
	}
	return &Client{
		socketPath: socketPath,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   8 * time.Second,
		},
		binPath: bin,
	}
}

func detectSocket() string {
	for _, p := range defaultSockets {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return defaultSockets[0]
}

// SocketPath returns the active Unix domain socket path.
func (c *Client) SocketPath() string { return c.socketPath }

// Status fetches tailscaled status, prefs, and serve configuration.
func (c *Client) Status(ctx context.Context) (*domain.HostStatus, error) {
	body, err := c.get(ctx, "/localapi/v0/status")
	if err != nil {
		// Controlled fallback to `tailscale status --json` if socket is restricted
		out, cliErr := c.runCLI(ctx, "status", "--json")
		if cliErr != nil {
			return nil, fmt.Errorf("localapi (%v) and cli fallback (%v)", err, cliErr)
		}
		body = []byte(out)
	}

	st, err := parseStatusJSON(body)
	if err != nil {
		return nil, err
	}

	// Best-effort prefs enrichment (AcceptRoutes, AdvertiseRoutes, RunSSH, ExitNode)
	if prefBody, pErr := c.get(ctx, "/localapi/v0/prefs"); pErr == nil {
		applyPrefsJSON(st, prefBody)
	}

	// Best-effort serve config enrichment
	if serveBody, sErr := c.get(ctx, "/localapi/v0/serve-config"); sErr == nil {
		st.Serve = parseServeJSON(serveBody)
	}

	return st, nil
}

// WhoIs queries /localapi/v0/whois for a remote Tailscale IP:port.
func (c *Client) WhoIs(ctx context.Context, addr string) (*WhoIsResponse, error) {
	u := "/localapi/v0/whois?addr=" + url.QueryEscape(addr)
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp WhoIsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode whois: %w", err)
	}
	return &resp, nil
}

// ActiveSessions detects live inbound TCP connections from Tailscale CGNAT/ULA peers to this node.
func (c *Client) ActiveSessions(ctx context.Context) ([]domain.ActiveSession, error) {
	conns, err := ReadProcNetTailscaleTCP()
	if err != nil {
		return nil, err
	}
	out := make([]domain.ActiveSession, 0, len(conns))
	for _, conn := range conns {
		sess := domain.ActiveSession{
			RemoteIP:   conn.RemoteIP,
			RemotePort: conn.RemotePort,
			LocalPort:  conn.LocalPort,
			Proto:      conn.Proto,
			State:      conn.State,
		}
		addr := net.JoinHostPort(conn.RemoteIP, strconv.Itoa(int(conn.RemotePort)))
		if wi, err := c.WhoIs(ctx, addr); err == nil && wi != nil {
			sess.PeerHostName = strings.TrimSuffix(wi.Node.ComputedName, ".")
			if sess.PeerHostName == "" {
				sess.PeerHostName = wi.Node.Name
			}
			sess.PeerDNSName = strings.TrimSuffix(wi.Node.Name, ".")
			sess.UserLogin = wi.UserProfile.LoginName
			sess.UserDisplayName = wi.UserProfile.DisplayName
			sess.Tags = wi.Node.Tags
		}
		out = append(out, sess)
	}
	return out, nil
}

// Ping runs tailscale ping against a peer IP or hostname and parses Direct vs DERP latency.
func (c *Client) Ping(ctx context.Context, target string, count int) ([]domain.PingResult, error) {
	target = strings.TrimSpace(target)
	if target == "" || strings.HasPrefix(target, "-") {
		return nil, fmt.Errorf("invalid ping target %q", target)
	}
	if count <= 0 || count > 10 {
		count = 3
	}
	out, err := c.runCLI(ctx, "ping", "--c", strconv.Itoa(count), target)
	results := ParsePingOutput(target, out)
	if err != nil && len(results) == 0 {
		return nil, fmt.Errorf("tailscale ping %s: %w (%s)", target, err, strings.TrimSpace(out))
	}
	return results, nil
}

// NetCheck runs tailscale netcheck and parses DERP latencies and NAT diagnostics.
func (c *Client) NetCheck(ctx context.Context) (*domain.NetCheckResult, error) {
	out, err := c.runCLI(ctx, "netcheck", "--format=json")
	if err == nil {
		if nc, pErr := ParseNetCheckJSON([]byte(out)); pErr == nil {
			return nc, nil
		}
	}
	// Fallback to human-readable output
	raw, err2 := c.runCLI(ctx, "netcheck")
	if err2 != nil {
		return nil, fmt.Errorf("tailscale netcheck: %w", err2)
	}
	return ParseNetCheckText(raw), nil
}

// SetUp updates local tailscale daemon flags using `tailscale set` / `tailscale up`.
func (c *Client) SetUp(ctx context.Context, opts domain.UpOptions) error {
	args := []string{"set"}
	hasSetFlag := false
	if opts.AcceptRoutes != nil {
		args = append(args, fmt.Sprintf("--accept-routes=%v", *opts.AcceptRoutes))
		hasSetFlag = true
	}
	if opts.RunSSH != nil {
		args = append(args, fmt.Sprintf("--ssh=%v", *opts.RunSSH))
		hasSetFlag = true
	}
	if opts.AdvertiseExitNode != nil {
		args = append(args, fmt.Sprintf("--advertise-exit-node=%v", *opts.AdvertiseExitNode))
		hasSetFlag = true
	}
	if opts.ExitNode != nil {
		args = append(args, "--exit-node="+*opts.ExitNode)
		hasSetFlag = true
	}
	if opts.AdvertiseRoutes != nil {
		for _, r := range opts.AdvertiseRoutes {
			if err := domain.ValidateCIDR(r); err != nil {
				return err
			}
		}
		args = append(args, "--advertise-routes="+strings.Join(opts.AdvertiseRoutes, ","))
		hasSetFlag = true
	}
	if !hasSetFlag {
		upArgs := []string{"up"}
		if opts.AuthKey != "" {
			upArgs = append(upArgs, "--auth-key="+opts.AuthKey)
		}
		if opts.Hostname != "" {
			upArgs = append(upArgs, "--hostname="+opts.Hostname)
		}
		_, err := c.runCLI(ctx, upArgs...)
		return err
	}
	_, err := c.runCLI(ctx, args...)
	return err
}

// SetDown disconnects the local Tailscale daemon.
func (c *Client) SetDown(ctx context.Context) error {
	_, err := c.runCLI(ctx, "down")
	return err
}

// SwitchProfile switches Tailscale account profile.
func (c *Client) SwitchProfile(ctx context.Context, profile string) error {
	profile = strings.TrimSpace(profile)
	if profile == "" || strings.HasPrefix(profile, "-") {
		return fmt.Errorf("invalid profile %q", profile)
	}
	_, err := c.runCLI(ctx, "switch", profile)
	return err
}

// ServePort exposes a local target URL via `tailscale serve --bg` (or `funnel --bg`).
func (c *Client) ServePort(ctx context.Context, targetURL string, funnel bool) error {
	targetURL = strings.TrimSpace(targetURL)
	if targetURL == "" || strings.HasPrefix(targetURL, "-") {
		return fmt.Errorf("invalid serve target %q", targetURL)
	}
	sub := "serve"
	if funnel {
		sub = "funnel"
	}
	_, err := c.runCLI(ctx, sub, "--bg", targetURL)
	return err
}

// ResetServe clears local tailscale serve configuration.
func (c *Client) ResetServe(ctx context.Context) error {
	_, err := c.runCLI(ctx, "serve", "reset")
	return err
}

func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://local-tailscaled.sock"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Sec-Tailscale", "localapi")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("localapi %s status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

func (c *Client) runCLI(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, c.binPath, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// --- JSON models matching tailscaled /localapi/v0 payloads ---

type apiStatus struct {
	Version        string                 `json:"Version"`
	BackendState   string                 `json:"BackendState"`
	Health         []string               `json:"Health"`
	MagicDNSSuffix string                 `json:"MagicDNSSuffix"`
	CurrentTailnet *apiTailnet            `json:"CurrentTailnet"`
	Self           *apiPeer               `json:"Self"`
	Peer           map[string]*apiPeer    `json:"Peer"`
	User           map[string]apiUserProf `json:"User"`
	ExitNodeStatus *struct {
		ID string `json:"ID"`
	} `json:"ExitNodeStatus"`
}

type apiTailnet struct {
	Name           string `json:"Name"`
	MagicDNSSuffix string `json:"MagicDNSSuffix"`
}

type apiUserProf struct {
	ID          int64  `json:"ID"`
	LoginName   string `json:"LoginName"`
	DisplayName string `json:"DisplayName"`
}

type apiPeer struct {
	ID             string     `json:"ID"`
	HostName       string     `json:"HostName"`
	DNSName        string     `json:"DNSName"`
	OS             string     `json:"OS"`
	UserID         int64      `json:"UserID"`
	TailscaleIPs   []string   `json:"TailscaleIPs"`
	Tags           []string   `json:"Tags"`
	PrimaryRoutes  []string   `json:"PrimaryRoutes"`
	AllowedIPs     []string   `json:"AllowedIPs"`
	CurAddr        string     `json:"CurAddr"`
	Relay          string     `json:"Relay"`
	RxBytes        int64      `json:"RxBytes"`
	TxBytes        int64      `json:"TxBytes"`
	LastHandshake  *time.Time `json:"LastHandshake"`
	LastSeen       *time.Time `json:"LastSeen"`
	Online         bool       `json:"Online"`
	Active         bool       `json:"Active"`
	ExitNode       bool       `json:"ExitNode"`
	ExitNodeOption bool       `json:"ExitNodeOption"`
	KeyExpiry      *time.Time `json:"KeyExpiry"`
}

type apiPrefs struct {
	RouteAll        bool     `json:"RouteAll"`
	RunSSH          bool     `json:"RunSSH"`
	ExitNodeID      string   `json:"ExitNodeID"`
	AdvertiseRoutes []string `json:"AdvertiseRoutes"`
}

// WhoIsResponse matches /localapi/v0/whois.
type WhoIsResponse struct {
	Node struct {
		Name         string   `json:"Name"`
		ComputedName string   `json:"ComputedName"`
		Tags         []string `json:"Tags"`
	} `json:"Node"`
	UserProfile struct {
		LoginName   string `json:"LoginName"`
		DisplayName string `json:"DisplayName"`
	} `json:"UserProfile"`
}

func parseStatusJSON(raw []byte) (*domain.HostStatus, error) {
	var s apiStatus
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("parse tailscale status json: %w", err)
	}
	usersByID := map[int64]apiUserProf{}
	for _, u := range s.User {
		usersByID[u.ID] = u
	}

	toPeer := func(ap *apiPeer, isSelf bool) domain.Peer {
		if ap == nil {
			return domain.Peer{IsSelf: isSelf}
		}
		p := domain.Peer{
			ID:             ap.ID,
			HostName:       ap.HostName,
			DNSName:        strings.TrimSuffix(ap.DNSName, "."),
			OS:             ap.OS,
			TailscaleIPs:   ap.TailscaleIPs,
			UserID:         ap.UserID,
			Tags:           ap.Tags,
			Online:         ap.Online || isSelf,
			Active:         ap.Active,
			DirectAddr:     ap.CurAddr,
			Relay:          ap.Relay,
			RxBytes:        ap.RxBytes,
			TxBytes:        ap.TxBytes,
			ExitNodeOption: ap.ExitNodeOption,
			ExitNodeActive: ap.ExitNode,
			PrimaryRoutes:  ap.PrimaryRoutes,
			AllowedIPs:     ap.AllowedIPs,
			IsSelf:         isSelf,
		}
		if u, ok := usersByID[ap.UserID]; ok {
			p.UserLogin = u.LoginName
			p.UserDisplayName = u.DisplayName
		}
		if ap.LastHandshake != nil {
			p.LastHandshake = *ap.LastHandshake
		}
		if ap.LastSeen != nil {
			p.LastSeen = *ap.LastSeen
		}
		if ap.KeyExpiry != nil {
			p.KeyExpiry = *ap.KeyExpiry
		}
		return p
	}

	hs := &domain.HostStatus{
		BackendState:   s.BackendState,
		Version:        s.Version,
		MagicDNSSuffix: s.MagicDNSSuffix,
		HealthWarnings: s.Health,
		Self:           toPeer(s.Self, true),
		ObservedAt:     time.Now(),
	}
	if s.CurrentTailnet != nil {
		hs.TailnetName = s.CurrentTailnet.Name
		if hs.MagicDNSSuffix == "" {
			hs.MagicDNSSuffix = s.CurrentTailnet.MagicDNSSuffix
		}
	}
	if hs.Self.UserLogin != "" {
		hs.CurrentProfile = hs.Self.UserLogin
	}
	if s.ExitNodeStatus != nil {
		hs.ExitNodeID = s.ExitNodeStatus.ID
	}

	for _, ap := range s.Peer {
		peer := toPeer(ap, false)
		if peer.ExitNodeActive {
			hs.ExitNodeID = peer.ID
			hs.ExitNodeName = peer.HostName
		}
		hs.Peers = append(hs.Peers, peer)
	}
	if len(hs.Self.PrimaryRoutes) > 0 {
		hs.AdvertisedRoutes = append([]string(nil), hs.Self.PrimaryRoutes...)
	}
	return hs, nil
}

func applyPrefsJSON(st *domain.HostStatus, raw []byte) {
	var p apiPrefs
	if err := json.Unmarshal(raw, &p); err != nil {
		return
	}
	st.AcceptRoutes = p.RouteAll
	st.RunSSH = p.RunSSH
	if p.ExitNodeID != "" && st.ExitNodeID == "" {
		st.ExitNodeID = p.ExitNodeID
	}
	if len(p.AdvertiseRoutes) > 0 {
		var routes []string
		for _, r := range p.AdvertiseRoutes {
			if r == "0.0.0.0/0" || r == "::/0" {
				st.AdvertiseExitNode = true
				continue
			}
			routes = append(routes, r)
		}
		if len(routes) > 0 {
			st.AdvertisedRoutes = routes
		}
	}
}

func parseServeJSON(raw []byte) domain.ServeConfig {
	var sc struct {
		TCP map[string]struct {
			HTTPS   bool   `json:"HTTPS"`
			TCPForward string `json:"TCPForward"`
		} `json:"TCP"`
		Web map[string]struct {
			Handlers map[string]struct {
				Proxy string `json:"Proxy"`
				Text  string `json:"Text"`
				Path  string `json:"Path"`
			} `json:"Handlers"`
		} `json:"Web"`
		AllowFunnel map[string]bool `json:"AllowFunnel"`
	}
	var out domain.ServeConfig
	if err := json.Unmarshal(raw, &sc); err != nil {
		return out
	}
	for hostPort, webCfg := range sc.Web {
		funnel := sc.AllowFunnel[hostPort]
		if funnel {
			out.FunnelEnabled = true
		}
		for mount, h := range webCfg.Handlers {
			target := h.Proxy
			if target == "" {
				target = h.Path
			}
			if target == "" {
				target = h.Text
			}
			out.Entries = append(out.Entries, domain.ServeEntry{
				Protocol: "https",
				Listen:   hostPort + mount,
				Target:   target,
				Funnel:   funnel,
			})
		}
	}
	for port, tcpCfg := range sc.TCP {
		if tcpCfg.TCPForward != "" {
			out.Entries = append(out.Entries, domain.ServeEntry{
				Protocol: "tcp",
				Listen:   ":" + port,
				Target:   tcpCfg.TCPForward,
			})
		}
	}
	return out
}

var (
	pingDERPRe   = regexp.MustCompile(`pong from ([^\s]+)\s+\(([^)]+)\)\s+via DERP\(([^)]+)\)\s+in\s+([0-9.]+)(ms|µs|us|s)`)
	pingDirectRe = regexp.MustCompile(`pong from ([^\s]+)\s+\(([^)]+)\)\s+via\s+([^\s]+)\s+in\s+([0-9.]+)(ms|µs|us|s)`)
)

// ParsePingOutput parses `tailscale ping` stdout into structured PingResult slices.
func ParsePingOutput(target, raw string) []domain.PingResult {
	var out []domain.PingResult
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if m := pingDERPRe.FindStringSubmatch(line); m != nil {
			out = append(out, domain.PingResult{
				Target:     m[1],
				IP:         m[2],
				ViaDERP:    true,
				DERPRegion: m[3],
				LatencyMs:  toMillis(m[4], m[5]),
				Timestamp:  time.Now(),
			})
			continue
		}
		if m := pingDirectRe.FindStringSubmatch(line); m != nil {
			out = append(out, domain.PingResult{
				Target:    m[1],
				IP:        m[2],
				ViaDERP:   false,
				Endpoint:  m[3],
				LatencyMs: toMillis(m[4], m[5]),
				Timestamp: time.Now(),
			})
		}
	}
	return out
}

func toMillis(valStr, unit string) float64 {
	v, _ := strconv.ParseFloat(valStr, 64)
	switch unit {
	case "s":
		return v * 1000
	case "µs", "us":
		return v / 1000
	default:
		return v
	}
}

// ParseNetCheckJSON parses `tailscale netcheck --format=json`.
func ParseNetCheckJSON(raw []byte) (*domain.NetCheckResult, error) {
	var j struct {
		UDP                   bool               `json:"UDP"`
		IPv4                  bool               `json:"IPv4"`
		IPv6                  bool               `json:"IPv6"`
		MappingVariesByDestIP bool               `json:"MappingVariesByDestIP"`
		HairPinning           bool               `json:"HairPinning"`
		PreferredDERP         int                `json:"PreferredDERP"`
		RegionLatency         map[string]float64 `json:"RegionLatency"`
		GlobalV4              string             `json:"GlobalV4"`
		GlobalV6              string             `json:"GlobalV6"`
	}
	if err := json.Unmarshal(raw, &j); err != nil {
		return nil, err
	}
	nc := &domain.NetCheckResult{
		UDP:                   j.UDP,
		IPv4:                  j.IPv4,
		IPv6:                  j.IPv6,
		MappingVariesByDestIP: j.MappingVariesByDestIP,
		HairPinning:           j.HairPinning,
		PreferredDERP:         fmt.Sprintf("region-%d", j.PreferredDERP),
		RegionLatency:         map[string]float64{},
		GlobalV4:              j.GlobalV4,
		GlobalV6:              j.GlobalV6,
		RawOutput:             string(raw),
		CheckedAt:             time.Now(),
	}
	for k, ns := range j.RegionLatency {
		// tailscale netcheck --format=json reports nanoseconds for RegionLatency
		if ns > 10000 {
			nc.RegionLatency[k] = ns / 1e6
		} else {
			nc.RegionLatency[k] = ns
		}
	}
	return nc, nil
}

// ParseNetCheckText parses standard `tailscale netcheck` text output as fallback.
func ParseNetCheckText(raw string) *domain.NetCheckResult {
	nc := &domain.NetCheckResult{
		RegionLatency: map[string]float64{},
		RawOutput:     raw,
		CheckedAt:     time.Now(),
	}
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "* UDP:"):
			nc.UDP = strings.Contains(line, "true")
		case strings.HasPrefix(line, "* IPv4:"):
			nc.IPv4 = strings.Contains(line, "yes") || strings.Contains(line, "true")
			if idx := strings.Index(line, ", "); idx > 0 {
				nc.GlobalV4 = strings.TrimSpace(line[idx+2:])
			}
		case strings.HasPrefix(line, "* IPv6:"):
			nc.IPv6 = strings.Contains(line, "yes") || strings.Contains(line, "true")
		case strings.HasPrefix(line, "* Nearest DERP:"):
			nc.PreferredDERP = strings.TrimSpace(strings.TrimPrefix(line, "* Nearest DERP:"))
		case strings.HasPrefix(line, "- "):
			// e.g. "- Madrid: 14.2ms"
			rest := strings.TrimPrefix(line, "- ")
			if name, val, ok := strings.Cut(rest, ":"); ok {
				val = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(val), "ms"))
				if ms, err := strconv.ParseFloat(val, 64); err == nil {
					nc.RegionLatency[strings.TrimSpace(name)] = ms
				}
			}
		}
	}
	return nc
}
