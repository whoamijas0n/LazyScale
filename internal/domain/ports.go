package domain

import "context"

// LocalNodeProvider interacts with the local tailscaled daemon (LocalAPI + controlled CLI).
type LocalNodeProvider interface {
	Status(ctx context.Context) (*HostStatus, error)
	ActiveSessions(ctx context.Context) ([]ActiveSession, error)
	Ping(ctx context.Context, target string, count int) ([]PingResult, error)
	NetCheck(ctx context.Context) (*NetCheckResult, error)
	SetUp(ctx context.Context, opts UpOptions) error
	SetDown(ctx context.Context) error
	SwitchProfile(ctx context.Context, profile string) error
	ServePort(ctx context.Context, targetURL string, funnel bool) error
	ResetServe(ctx context.Context) error
}

// ControlPlaneProvider abstracts Tailscale Cloud API v2 and Headscale behind a single port.
type ControlPlaneProvider interface {
	Name() string
	Configured() bool
	ListDevices(ctx context.Context) ([]ControlPlaneDevice, error)
	ListUsers(ctx context.Context) ([]ControlPlaneUser, error)
	ApproveRoutes(ctx context.Context, deviceID string, routes []string) error
	SetDeviceTags(ctx context.Context, deviceID string, tags []string) error
	SetKeyExpiryDisabled(ctx context.Context, deviceID string, disabled bool) error
	AuthorizeDevice(ctx context.Context, deviceID string) error
	DeleteDevice(ctx context.Context, deviceID string) error
	CreateAuthKey(ctx context.Context, req AuthKeyRequest) (*AuthKeyResult, error)
	GetPolicy(ctx context.Context) (*PolicyDocument, error)
	ValidatePolicy(ctx context.Context, rawHuJSON string) error
	SetPolicy(ctx context.Context, rawHuJSON string, etag string) error
}

// ProxmoxProvider reads Proxmox VE cluster, nodes, LXCs, VMs, and host network state.
type ProxmoxProvider interface {
	Mode() string
	Available(ctx context.Context) bool
	ListNodes(ctx context.Context) ([]ProxmoxNode, error)
	ListGuests(ctx context.Context) ([]ProxmoxGuest, error)
	AuditHostNetwork(ctx context.Context) (*HostNetworkAudit, error)
	ReadLXCConfig(ctx context.Context, vmid int) (string, error)
}

// ExecResult captures command execution stdout, stderr, and exit code.
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// HostExecutor abstracts local vs remote SSH command execution on a Proxmox host.
type HostExecutor interface {
	Target() string
	IsLocal() bool
	Run(ctx context.Context, name string, args ...string) (ExecResult, error)
	ReadFile(ctx context.Context, path string) (string, error)
	WriteFile(ctx context.Context, path string, content string, mode uint32) error
}

// HostSetupOptions configures Proxmox host or gateway LXC network setup.
type HostSetupOptions struct {
	EnableIPForward bool
	EnableUDPGRO    bool
	PrimaryNIC      string
	SubnetCIDRs     []string
	ExposePVEWebUI  bool
	PVEHostIP       string
}

// LXCSetupOptions configures Tailscale deployment inside an unprivileged LXC.
type LXCSetupOptions struct {
	VMID           int
	GuestName      string
	PatchTUN       bool
	RestartIfPatch bool
	InstallTS      bool
	AuthKey        string
	Tags           []string
	AdvertiseRoute string
}

// VMSetupOptions configures Tailscale access or agent setup for a QEMU VM.
type VMSetupOptions struct {
	VMID      int
	GuestName string
	LANIP     string
	UseAgent  bool // true = install via QEMU Guest Agent; false = subnet-router only
	AuthKey   string
	Tags      []string
}

// ProxmoxOperator plans (DryRun) and applies safe Proxmox Tailscale automations.
type ProxmoxOperator interface {
	PlanHostSetup(ctx context.Context, opts HostSetupOptions) (OperationPlan, error)
	ApplyHostSetup(ctx context.Context, opts HostSetupOptions) (OperationResult, error)
	PlanLXCSetup(ctx context.Context, opts LXCSetupOptions) (OperationPlan, error)
	ApplyLXCSetup(ctx context.Context, opts LXCSetupOptions) (OperationResult, error)
	PlanVMSetup(ctx context.Context, opts VMSetupOptions) (OperationPlan, error)
	ApplyVMSetup(ctx context.Context, opts VMSetupOptions) (OperationResult, error)
}
