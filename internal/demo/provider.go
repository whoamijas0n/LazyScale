package demo

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/whoamijas0n/lazyscale/internal/domain"
)

const SamplePolicyHuJSON = `// LazyScale Tailnet Policy File (comments are preserved by hujson)
{
	// Group definitions
	"groups": {
		"group:admins": ["admin@example.com"],
		"group:devs": ["dev@example.com", "alice@example.com"],
		"group:family": ["family@example.com"],
	},

	// Tag ownership for Proxmox infrastructure
	"tagOwners": {
		"tag:pve-gateway": ["group:admins"],
		"tag:pve-ct-102": ["group:admins"],
		"tag:pve-vm-201": ["group:admins"],
		"tag:pve-all": ["group:admins"],
	},

	// Access grants (modern Tailscale syntax)
	"grants": [
		{
			"src": ["group:admins"],
			"dst": ["*"],
			"ip": ["*"],
		},
		{
			"src": ["group:devs"],
			"dst": ["192.168.1.50"],
			"ip": ["tcp:5432", "tcp:22"],
		},
		{
			"src": ["group:family"],
			"dst": ["tag:pve-ct-102"],
			"ip": ["tcp:8096"],
		},
	],
}
`

// ProviderSet bundles deterministic mock providers for --demo and unit tests.
type ProviderSet struct {
	Local        *LocalMock
	Proxmox      *ProxmoxMock
	ControlPlane *ControlPlaneMock
	Executor     *ExecMock
}

// NewProviderSet constructs a realistic homelab demo environment matching LXC gateway + PVE host.
func NewProviderSet() *ProviderSet {
	return &ProviderSet{
		Local:        NewLocalMock(),
		Proxmox:      NewProxmoxMock(),
		ControlPlane: NewControlPlaneMock(),
		Executor:     NewExecMock(),
	}
}

type LocalMock struct {
	mu               sync.Mutex
	up               bool
	acceptRoutes     bool
	exitNode         string
	advertisedRoutes []string
}

func NewLocalMock() *LocalMock {
	return &LocalMock{
		up:               true,
		acceptRoutes:     true,
		advertisedRoutes: []string{"192.168.1.0/24"},
	}
}

func (m *LocalMock) Status(_ context.Context) (*domain.HostStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	state := "Running"
	if !m.up {
		state = "Stopped"
	}
	self := domain.Peer{
		ID:              "nSelf103",
		HostName:        "tailscale-admin",
		DNSName:         "tailscale-admin.tailnet.ts.net.",
		OS:              "linux",
		TailscaleIPs:    []string{"100.64.0.103", "fd7a:115c:a1e0::103"},
		UserLogin:       "admin@example.com",
		UserDisplayName: "Admin",
		Tags:            []string{"tag:pve-gateway"},
		Online:          m.up,
		Active:          m.up,
		PrimaryRoutes:   append([]string(nil), m.advertisedRoutes...),
		IsSelf:          true,
	}
	peers := []domain.Peer{
		{
			ID:              "nPeer1",
			HostName:        "laptop-arch",
			DNSName:         "laptop-arch.tailnet.ts.net.",
			OS:              "linux",
			TailscaleIPs:    []string{"100.64.0.21"},
			UserLogin:       "admin@example.com",
			UserDisplayName: "Admin",
			Online:          true,
			Active:          true,
			DirectAddr:      "192.168.1.44:41641",
			Relay:           "mad",
			RelayLatencyMs:  14.2,
			RxBytes:         18_400_000,
			TxBytes:         142_000_000,
			LastHandshake:   now.Add(-12 * time.Second),
		},
		{
			ID:              "nPeer2",
			HostName:        "jellyfin-ct",
			DNSName:         "jellyfin-ct.tailnet.ts.net.",
			OS:              "linux",
			TailscaleIPs:    []string{"100.64.0.102"},
			UserLogin:       "tagged-devices",
			Tags:            []string{"tag:pve-ct-102", "tag:pve-all"},
			Online:          true,
			Active:          true,
			DirectAddr:      "192.168.1.102:41641",
			Relay:           "mad",
			RelayLatencyMs:  9.1,
			RxBytes:         4_200_000,
			TxBytes:         980_000_000,
			LastHandshake:   now.Add(-4 * time.Second),
		},
		{
			ID:              "nPeer3",
			HostName:        "pixel-phone",
			DNSName:         "pixel-phone.tailnet.ts.net.",
			OS:              "android",
			TailscaleIPs:    []string{"100.64.0.55"},
			UserLogin:       "family@example.com",
			UserDisplayName: "Family",
			Online:          true,
			Active:          true,
			Relay:           "mad",
			RelayLatencyMs:  38.5,
			RxBytes:         620_000,
			TxBytes:         12_400_000,
			LastHandshake:   now.Add(-45 * time.Second),
		},
		{
			ID:              "nPeer4",
			HostName:        "vps-exit-eu",
			DNSName:         "vps-exit-eu.tailnet.ts.net.",
			OS:              "linux",
			TailscaleIPs:    []string{"100.64.0.200"},
			UserLogin:       "admin@example.com",
			Online:          true,
			Active:          false,
			DirectAddr:      "203.0.113.10:41641",
			Relay:           "fra",
			RelayLatencyMs:  29.0,
			ExitNodeOption:  true,
			ExitNodeActive:  m.exitNode == "nPeer4",
		},
		{
			ID:              "nPeer5",
			HostName:        "backup-nas",
			DNSName:         "backup-nas.tailnet.ts.net.",
			OS:              "linux",
			TailscaleIPs:    []string{"100.64.0.80"},
			UserLogin:       "admin@example.com",
			Online:          false,
			LastSeen:        now.Add(-6 * time.Hour),
		},
	}
	return &domain.HostStatus{
		BackendState:     state,
		Version:          "1.92.0-demo",
		TailnetName:      "whoamijas0n.ts.net",
		MagicDNSSuffix:   "tailnet.ts.net",
		CurrentProfile:   "admin@example.com",
		Self:             self,
		Peers:            peers,
		ExitNodeID:       m.exitNode,
		AcceptRoutes:     m.acceptRoutes,
		RunSSH:           true,
		AdvertisedRoutes: append([]string(nil), m.advertisedRoutes...),
		Serve: domain.ServeConfig{
			Entries: []domain.ServeEntry{
				{Protocol: "https", Listen: ":443", Target: "https+insecure://192.168.1.76:8006"},
			},
		},
		ObservedAt: now,
	}, nil
}

func (m *LocalMock) ActiveSessions(_ context.Context) ([]domain.ActiveSession, error) {
	return []domain.ActiveSession{
		{
			RemoteIP:        "100.64.0.21",
			RemotePort:      52318,
			LocalPort:       22,
			Proto:           "tcp",
			State:           "ESTABLISHED",
			PeerHostName:    "laptop-arch",
			PeerDNSName:     "laptop-arch.tailnet.ts.net",
			UserLogin:       "admin@example.com",
			UserDisplayName: "Admin",
		},
		{
			RemoteIP:        "100.64.0.55",
			RemotePort:      49112,
			LocalPort:       443,
			Proto:           "tcp",
			State:           "ESTABLISHED",
			PeerHostName:    "pixel-phone",
			PeerDNSName:     "pixel-phone.tailnet.ts.net",
			UserLogin:       "family@example.com",
			UserDisplayName: "Family",
		},
	}, nil
}

func (m *LocalMock) Ping(_ context.Context, target string, count int) ([]domain.PingResult, error) {
	if count <= 0 {
		count = 3
	}
	res := make([]domain.PingResult, 0, count)
	for i := 0; i < count; i++ {
		viaDERP := i == 0
		lat := 11.4 + float64(i)*0.7
		region := ""
		ep := "192.168.1.44:41641"
		if viaDERP {
			lat = 36.2
			region = "mad"
			ep = ""
		}
		res = append(res, domain.PingResult{
			Target:     target,
			IP:         "100.64.0.21",
			LatencyMs:  lat,
			ViaDERP:    viaDERP,
			DERPRegion: region,
			Endpoint:   ep,
			Timestamp:  time.Now(),
		})
	}
	return res, nil
}

func (m *LocalMock) NetCheck(_ context.Context) (*domain.NetCheckResult, error) {
	return &domain.NetCheckResult{
		UDP:           true,
		IPv4:          true,
		IPv6:          false,
		HairPinning:   true,
		PreferredDERP: "Madrid (mad)",
		GlobalV4:      "198.51.100.42:41641",
		RegionLatency: map[string]float64{
			"mad": 14.2,
			"fra": 28.9,
			"par": 22.1,
			"lhr": 31.4,
		},
		CheckedAt: time.Now(),
	}, nil
}

func (m *LocalMock) SetUp(_ context.Context, opts domain.UpOptions) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.up = true
	if opts.AcceptRoutes != nil {
		m.acceptRoutes = *opts.AcceptRoutes
	}
	if opts.ExitNode != nil {
		m.exitNode = *opts.ExitNode
	}
	if opts.AdvertiseRoutes != nil {
		m.advertisedRoutes = append([]string(nil), opts.AdvertiseRoutes...)
	}
	return nil
}

func (m *LocalMock) SetDown(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.up = false
	return nil
}

func (m *LocalMock) SwitchProfile(_ context.Context, _ string) error { return nil }
func (m *LocalMock) ServePort(_ context.Context, _ string, _ bool) error { return nil }
func (m *LocalMock) ResetServe(_ context.Context) error { return nil }

type ProxmoxMock struct{}

func NewProxmoxMock() *ProxmoxMock { return &ProxmoxMock{} }
func (p *ProxmoxMock) Mode() string { return "remote-ssh (demo -> 192.168.1.76)" }
func (p *ProxmoxMock) Available(_ context.Context) bool { return true }

func (p *ProxmoxMock) ListNodes(_ context.Context) ([]domain.ProxmoxNode, error) {
	return []domain.ProxmoxNode{
		{
			Name:       "pve",
			Status:     "online",
			CPU:        0.14,
			MaxCPU:     8,
			MemBytes:   6_400_000_000,
			MaxMem:     16_000_000_000,
			UptimeSec:  86400 * 12,
			PVEVersion: "8.3.0",
		},
	}, nil
}

func (p *ProxmoxMock) ListGuests(_ context.Context) ([]domain.ProxmoxGuest, error) {
	return []domain.ProxmoxGuest{
		{
			VMID: 102, Name: "jellyfin-ct", Type: domain.GuestLXC, Node: "pve",
			Status: "running", Unprivileged: true, LANIPs: []string{"192.168.1.102"},
			Bridges: []string{"vmbr0"}, HasTUN: true, ConfigPath: "/etc/pve/lxc/102.conf",
		},
		{
			VMID: 103, Name: "tailscale-admin", Type: domain.GuestLXC, Node: "pve",
			Status: "running", Unprivileged: true, LANIPs: []string{"192.168.1.103"},
			Bridges: []string{"vmbr0"}, HasTUN: true, ConfigPath: "/etc/pve/lxc/103.conf",
		},
		{
			VMID: 105, Name: "lab-app", Type: domain.GuestLXC, Node: "pve",
			Status: "running", Unprivileged: true, LANIPs: []string{"192.168.1.105"},
			Bridges: []string{"vmbr0"}, HasTUN: false, ConfigPath: "/etc/pve/lxc/105.conf",
		},
		{
			VMID: 201, Name: "postgres-vm", Type: domain.GuestVM, Node: "pve",
			Status: "running", LANIPs: []string{"192.168.1.50"}, Bridges: []string{"vmbr0"},
		},
	}, nil
}

func (p *ProxmoxMock) AuditHostNetwork(_ context.Context) (*domain.HostNetworkAudit, error) {
	return &domain.HostNetworkAudit{
		HostLabel:          "root@192.168.1.76",
		IPv4Forwarding:     true,
		IPv6Forwarding:     false,
		UDPGROEnabled:      false,
		PrimaryNIC:         "eno1",
		TailscaleInstalled: false,
		TailscaleRunning:   false,
		ServePVEEnabled:    true,
		Bridges: []domain.BridgeInfo{
			{Name: "vmbr0", Address: "192.168.1.76", CIDR: "192.168.1.0/24"},
		},
		Notes: []string{"Tailscale runs on dedicated Gateway LXC (192.168.1.103); UDP GRO can be enabled on eno1."},
	}, nil
}

func (p *ProxmoxMock) ReadLXCConfig(_ context.Context, vmid int) (string, error) {
	if vmid == 105 {
		return "arch: amd64\ncores: 2\nhostname: lab-app\nmemory: 1024\nnet0: name=eth0,bridge=vmbr0,ip=192.168.1.105/24,gw=192.168.1.1\nunprivileged: 1\n", nil
	}
	return fmt.Sprintf("arch: amd64\nhostname: ct-%d\nunprivileged: 1\nlxc.cgroup2.devices.allow: c 10:200 rwm\nlxc.mount.entry: /dev/net/tun dev/net/tun none bind,create=file\n", vmid), nil
}

type ControlPlaneMock struct {
	mu      sync.Mutex
	raw     string
	etag    string
	devices []domain.ControlPlaneDevice
}

func NewControlPlaneMock() *ControlPlaneMock {
	return &ControlPlaneMock{
		raw:  SamplePolicyHuJSON,
		etag: "demo-etag-1",
		devices: []domain.ControlPlaneDevice{
			{
				ID: "nSelf103", Name: "tailscale-admin.tailnet.ts.net", Hostname: "tailscale-admin",
				Addresses: []string{"100.64.0.103"}, Tags: []string{"tag:pve-gateway"},
				Authorized: true, KeyExpiryDisabled: true,
				AdvertisedRoutes: []string{"192.168.1.0/24", "10.10.0.0/24"},
				EnabledRoutes:    []string{"192.168.1.0/24"},
				User: "admin@example.com", OS: "linux", LastSeen: time.Now(),
			},
			{
				ID: "nPeer2", Name: "jellyfin-ct.tailnet.ts.net", Hostname: "jellyfin-ct",
				Addresses: []string{"100.64.0.102"}, Tags: []string{"tag:pve-ct-102", "tag:pve-all"},
				Authorized: true, KeyExpiryDisabled: true, User: "tagged-devices", OS: "linux", LastSeen: time.Now(),
			},
		},
	}
}

func (c *ControlPlaneMock) Name() string     { return "Tailscale Cloud (demo)" }
func (c *ControlPlaneMock) Configured() bool { return true }
func (c *ControlPlaneMock) ListDevices(_ context.Context) ([]domain.ControlPlaneDevice, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]domain.ControlPlaneDevice, len(c.devices))
	copy(out, c.devices)
	return out, nil
}
func (c *ControlPlaneMock) ListUsers(_ context.Context) ([]domain.ControlPlaneUser, error) {
	return []domain.ControlPlaneUser{
		{ID: "u1", LoginName: "admin@example.com", DisplayName: "Admin", Role: "owner", Status: "active"},
		{ID: "u2", LoginName: "dev@example.com", DisplayName: "Dev", Role: "member", Status: "active"},
		{ID: "u3", LoginName: "family@example.com", DisplayName: "Family", Role: "member", Status: "active"},
	}, nil
}
func (c *ControlPlaneMock) ApproveRoutes(_ context.Context, deviceID string, routes []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.devices {
		if c.devices[i].ID == deviceID {
			c.devices[i].EnabledRoutes = append([]string(nil), routes...)
		}
	}
	return nil
}
func (c *ControlPlaneMock) SetDeviceTags(_ context.Context, deviceID string, tags []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.devices {
		if c.devices[i].ID == deviceID {
			c.devices[i].Tags = append([]string(nil), tags...)
		}
	}
	return nil
}
func (c *ControlPlaneMock) SetKeyExpiryDisabled(_ context.Context, _ string, _ bool) error { return nil }
func (c *ControlPlaneMock) AuthorizeDevice(_ context.Context, _ string) error              { return nil }
func (c *ControlPlaneMock) DeleteDevice(_ context.Context, _ string) error                 { return nil }
func (c *ControlPlaneMock) CreateAuthKey(_ context.Context, req domain.AuthKeyRequest) (*domain.AuthKeyResult, error) {
	return &domain.AuthKeyResult{
		ID:      "kDemo123",
		Key:     "tskey-auth-demo-EXAMPLE-NOT-REAL",
		Created: time.Now(),
		Expires: time.Now().Add(24 * time.Hour),
	}, nil
}
func (c *ControlPlaneMock) GetPolicy(_ context.Context) (*domain.PolicyDocument, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return &domain.PolicyDocument{RawHuJSON: c.raw, ETag: c.etag}, nil
}
func (c *ControlPlaneMock) ValidatePolicy(_ context.Context, _ string) error { return nil }
func (c *ControlPlaneMock) SetPolicy(_ context.Context, raw string, _ string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.raw = raw
	c.etag = fmt.Sprintf("demo-etag-%d", time.Now().Unix())
	return nil
}

type ExecMock struct {
	mu    sync.Mutex
	Files map[string]string
	Ran   []string
}

func NewExecMock() *ExecMock {
	return &ExecMock{
		Files: map[string]string{
			"/etc/pve/lxc/105.conf": "arch: amd64\ncores: 2\nhostname: lab-app\nmemory: 1024\nnet0: name=eth0,bridge=vmbr0,ip=192.168.1.105/24,gw=192.168.1.1\nunprivileged: 1\n",
		},
	}
}

func (e *ExecMock) Target() string { return "demo@192.168.1.76" }
func (e *ExecMock) IsLocal() bool  { return false }
func (e *ExecMock) Run(_ context.Context, name string, args ...string) (domain.ExecResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Ran = append(e.Ran, fmt.Sprintf("%s %v", name, args))
	return domain.ExecResult{Stdout: "ok (demo)\n"}, nil
}
func (e *ExecMock) ReadFile(_ context.Context, path string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, ok := e.Files[path]; ok {
		return c, nil
	}
	return "", fmt.Errorf("file not found: %s", path)
}
func (e *ExecMock) WriteFile(_ context.Context, path string, content string, _ uint32) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Files[path] = content
	return nil
}
