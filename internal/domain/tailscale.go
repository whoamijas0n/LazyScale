package domain

import "time"

// HostStatus represents the state of the local Tailscale daemon and tailnet peers.
type HostStatus struct {
	BackendState      string
	Version           string
	TailnetName       string
	MagicDNSSuffix    string
	CurrentProfile    string
	Self              Peer
	Peers             []Peer
	ExitNodeID        string
	ExitNodeName      string
	AcceptRoutes      bool
	RunSSH            bool
	AdvertisedRoutes  []string
	AdvertiseExitNode bool
	Serve             ServeConfig
	HealthWarnings    []string
	ObservedAt        time.Time
}

// Peer represents a single Tailscale node (self or remote peer).
type Peer struct {
	ID              string
	HostName        string
	DNSName         string
	OS              string
	TailscaleIPs    []string
	UserID          int64
	UserLogin       string
	UserDisplayName string
	Tags            []string
	Online          bool
	Active          bool
	DirectAddr      string
	Relay           string
	RelayLatencyMs  float64
	RxBytes         int64
	TxBytes         int64
	LastHandshake   time.Time
	LastSeen        time.Time
	ExitNodeOption  bool
	ExitNodeActive  bool
	PrimaryRoutes   []string
	AllowedIPs      []string
	KeyExpiry       time.Time
	IsSelf          bool
}

// PrimaryIP returns the first IPv4 (preferred) or IPv6 Tailscale address of the peer.
func (p Peer) PrimaryIP() string {
	for _, ip := range p.TailscaleIPs {
		if len(ip) > 0 && !containsColon(ip) {
			return ip
		}
	}
	if len(p.TailscaleIPs) > 0 {
		return p.TailscaleIPs[0]
	}
	return ""
}

// RouteLabel returns a human-readable connection route descriptor.
func (p Peer) RouteLabel() string {
	if p.IsSelf {
		return "Local"
	}
	if !p.Online {
		return "Offline"
	}
	if p.DirectAddr != "" {
		return "Direct"
	}
	if p.Relay != "" {
		return "DERP-" + p.Relay
	}
	return "Idle"
}

func containsColon(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == ':' {
			return true
		}
	}
	return false
}

// ActiveSession represents a live inbound connection to the local node from a Tailscale peer.
type ActiveSession struct {
	RemoteIP        string
	RemotePort      uint16
	LocalPort       uint16
	Proto           string
	State           string
	PeerHostName    string
	PeerDNSName     string
	UserLogin       string
	UserDisplayName string
	Tags            []string
}

// PingResult holds a single Tailscale ping sample.
type PingResult struct {
	Target     string
	IP         string
	LatencyMs  float64
	ViaDERP    bool
	DERPRegion string
	Endpoint   string
	Err        string
	Timestamp  time.Time
}

// NetCheckResult holds the summary from tailscale netcheck.
type NetCheckResult struct {
	UDP                   bool
	IPv4                  bool
	IPv6                  bool
	MappingVariesByDestIP bool
	HairPinning           bool
	PreferredDERP         string
	RegionLatency         map[string]float64
	GlobalV4              string
	GlobalV6              string
	RawOutput             string
	CheckedAt             time.Time
}

// ServeConfig represents active tailscale serve / funnel exposure rules.
type ServeConfig struct {
	FunnelEnabled bool
	Entries       []ServeEntry
}

// ServeEntry describes a single exposed local endpoint via tailscale serve or funnel.
type ServeEntry struct {
	Protocol string
	Listen   string
	Target   string
	Funnel   bool
}

// UpOptions defines mutable local daemon settings.
type UpOptions struct {
	AcceptRoutes      *bool
	RunSSH            *bool
	AdvertiseExitNode *bool
	ExitNode          *string
	AdvertiseRoutes   []string
	AuthKey           string
	Hostname          string
}
