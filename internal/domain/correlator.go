package domain

import "time"

// CoverageMode describes how a Proxmox guest is reachable over Tailscale.
type CoverageMode string

const (
	CoverageOwnNode      CoverageMode = "own_node"
	CoverageSubnetRouter CoverageMode = "subnet_router"
	CoverageNone         CoverageMode = "none"
)

// TopologyKind identifies how LazyScale is currently deployed.
type TopologyKind string

const (
	TopologyStandaloneLinux   TopologyKind = "standalone_linux"
	TopologyPVEHost           TopologyKind = "pve_host"
	TopologyAdminLXC          TopologyKind = "admin_lxc"
	TopologyRemoteWorkstation TopologyKind = "remote_workstation"
)

// UserAccessSummary describes effective permission for a user/group on a resource.
type UserAccessSummary struct {
	Principal string
	Ports     []string
	Via       string
	Allowed   bool
}

// CorrelatedGuest links a Proxmox VM/LXC with its Tailscale presence, sessions, and permissions.
type CorrelatedGuest struct {
	Guest          ProxmoxGuest
	Coverage       CoverageMode
	TailscalePeer  *Peer
	SubnetRouter   *Peer
	ActiveSessions []ActiveSession
	EffectiveUsers []UserAccessSummary
}

// Snapshot is an immutable point-in-time aggregate consumed by the TUI.
type Snapshot struct {
	Timestamp             time.Time
	Topology              TopologyKind
	Local                 *HostStatus
	Sessions              []ActiveSession
	ProxmoxEnabled        bool
	ProxmoxMode           string
	ProxmoxNodes          []ProxmoxNode
	Guests                []CorrelatedGuest
	HostAudit             *HostNetworkAudit
	ControlPlaneName       string
	ControlPlaneConfigured bool
	ControlPlaneConnected  bool
	ControlPlaneError      string
	Policy                 *PolicyDocument
	CPDevices             []ControlPlaneDevice
	CPUsers               []ControlPlaneUser
	Warnings              []string
}
