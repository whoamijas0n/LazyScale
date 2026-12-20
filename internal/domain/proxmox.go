package domain

// GuestType identifies a Proxmox VE virtual guest kind.
type GuestType string

const (
	GuestLXC GuestType = "lxc"
	GuestVM  GuestType = "qemu"
)

// ProxmoxNode describes a Proxmox VE hypervisor node.
type ProxmoxNode struct {
	Name       string
	Status     string
	CPU        float64
	MaxCPU     int
	MemBytes   int64
	MaxMem     int64
	UptimeSec  int64
	PVEVersion string
}

// ProxmoxGuest describes an LXC container or QEMU VM hosted on Proxmox VE.
type ProxmoxGuest struct {
	VMID         int
	Name         string
	Type         GuestType
	Node         string
	Status       string
	Unprivileged bool
	LANIPs       []string
	Bridges      []string
	Tags         []string
	HasTUN       bool
	ConfigPath   string
	OSType       string
}

// PrimaryLANIP returns the first non-loopback IPv4 LAN address if known.
func (g ProxmoxGuest) PrimaryLANIP() string {
	for _, ip := range g.LANIPs {
		if ip != "" && ip != "127.0.0.1" && !containsColon(ip) {
			return ip
		}
	}
	if len(g.LANIPs) > 0 {
		return g.LANIPs[0]
	}
	return ""
}

// BridgeInfo describes a network bridge and its subnet on a Proxmox host.
type BridgeInfo struct {
	Name    string
	Address string
	CIDR    string
}

// HostNetworkAudit captures Tailscale-relevant networking configuration on a PVE host or gateway.
type HostNetworkAudit struct {
	HostLabel          string
	IPv4Forwarding     bool
	IPv6Forwarding     bool
	UDPGROEnabled      bool
	PrimaryNIC         string
	Bridges            []BridgeInfo
	TailscaleInstalled bool
	TailscaleRunning   bool
	ServePVEEnabled    bool
	Notes              []string
}

// OperationPlan describes a system change before execution (supports DryRun and Diff modals).
type OperationPlan struct {
	Title           string
	Description     string
	DryRun          bool
	TargetHost      string
	BackupPath      string
	FileDiff        string
	Commands        []string
	Warnings        []string
	RequiresRestart bool
}

// OperationResult summarizes the outcome of executing an OperationPlan.
type OperationResult struct {
	Applied    bool
	BackupPath string
	Output     string
	Plan       OperationPlan
}
