package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/whoamijas0n/lazyscale/internal/config"
	"github.com/whoamijas0n/lazyscale/internal/correlator"
	"github.com/whoamijas0n/lazyscale/internal/demo"
	"github.com/whoamijas0n/lazyscale/internal/domain"
	pveapi "github.com/whoamijas0n/lazyscale/internal/proxmox/api"
	pveexec "github.com/whoamijas0n/lazyscale/internal/proxmox/exec"
	pveops "github.com/whoamijas0n/lazyscale/internal/proxmox/ops"
	"github.com/whoamijas0n/lazyscale/internal/tailscale/cloud"
	"github.com/whoamijas0n/lazyscale/internal/tailscale/headscale"
	"github.com/whoamijas0n/lazyscale/internal/tailscale/localapi"
	"github.com/whoamijas0n/lazyscale/internal/tui"
	"github.com/whoamijas0n/lazyscale/internal/tui/modals"
)

var (
	version = "0.1.0-dev"

	flagConfig       string
	flagProfile      string
	flagPVEHost      string
	flagControlPlane string
	flagTheme        string
	flagNoColor      bool
	flagASCII        bool
	flagDryRun       bool
	flagDemo         bool
	flagJSON         bool
	flagYes          bool
)

func main() {
	root := &cobra.Command{
		Use:     "lazyscale",
		Short:   "TUI for managing Tailscale across Linux and Proxmox VE",
		Version: version,
		RunE:    runTUI,
	}

	pf := root.PersistentFlags()
	pf.StringVar(&flagConfig, "config", "", "Path to config.yaml (default ~/.config/lazyscale/config.yaml)")
	pf.StringVar(&flagProfile, "profile", "", "Named profile from config.yaml (multi-cluster / Headscale / Cloud)")
	pf.StringVar(&flagPVEHost, "pve-host", "", "Proxmox VE host (e.g. root@192.168.1.76 or 192.168.1.76)")
	pf.StringVar(&flagControlPlane, "control-plane", "", "Control plane provider: auto, tailscale, headscale")
	pf.StringVar(&flagTheme, "theme", "", "Color theme: auto, dark, light")
	pf.BoolVar(&flagNoColor, "no-color", false, "Disable colors (also respects NO_COLOR)")
	pf.BoolVar(&flagASCII, "ascii", false, "Use ASCII-only borders and symbols")
	pf.BoolVar(&flagDryRun, "dry-run", false, "Preview all system/policy mutations without applying")
	pf.BoolVar(&flagDemo, "demo", false, "Run with realistic mock Tailscale + Proxmox data")

	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Print non-interactive plain-text or JSON status summary (no ANSI escapes)",
		RunE:  runStatus,
	}
	statusCmd.Flags().BoolVar(&flagJSON, "json", false, "Output snapshot as JSON")
	root.AddCommand(statusCmd)

	setupCmd := &cobra.Command{
		Use:   "setup",
		Short: "Interactive wizard to configure Proxmox VE and Tailscale Cloud / Headscale",
		RunE:  runSetup,
	}
	root.AddCommand(setupCmd)

	pveCmd := &cobra.Command{
		Use:   "pve",
		Short: "Proxmox VE host/guest audit and safe dry-run Tailscale planners",
	}
	pveAuditCmd := &cobra.Command{
		Use:   "audit",
		Short: "Audit Proxmox host networking (physical NIC, UDP GRO, IP forwarding, bridges)",
		RunE:  runPVEAudit,
	}
	pvePlanLXCCmd := &cobra.Command{
		Use:   "plan-lxc <vmid>",
		Short: "Preview unified diff & commands to enable /dev/net/tun and Tailscale on an LXC",
		Args:  cobra.ExactArgs(1),
		RunE:  runPVEPlanLXC,
	}
	pvePlanLXCCmd.Flags().BoolVar(&flagYes, "yes", false, "Apply planned changes after automatic 0600 backup (default: dry-run preview only)")
	pvePlanHostCmd := &cobra.Command{
		Use:   "plan-host",
		Short: "Preview sysctl, systemd UDP GRO unit, Subnet Router, and Serve :8006 plan for Proxmox host",
		RunE:  runPVEPlanHost,
	}
	pveCmd.AddCommand(pveAuditCmd, pvePlanLXCCmd, pvePlanHostCmd)
	root.AddCommand(pveCmd)

	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func loadRuntimeConfig() (config.Config, error) {
	cfg, err := config.Load(flagConfig)
	if err != nil {
		return cfg, err
	}
	if flagProfile != "" {
		if err := cfg.ApplyProfile(flagProfile); err != nil {
			return cfg, err
		}
	}
	if flagTheme != "" {
		cfg.Theme = flagTheme
	}
	if flagNoColor {
		cfg.NoColor = true
	}
	if flagASCII {
		cfg.ASCII = true
	}
	if flagControlPlane != "" {
		cfg.ControlPlane.Provider = flagControlPlane
	}
	if flagPVEHost != "" {
		if strings.Contains(flagPVEHost, "@") {
			cfg.Proxmox.SSHHost = flagPVEHost
		} else {
			cfg.Proxmox.SSHHost = "root@" + flagPVEHost
		}
		if cfg.Proxmox.APIURL == "" {
			hostOnly := flagPVEHost
			if _, after, ok := strings.Cut(flagPVEHost, "@"); ok {
				hostOnly = after
			}
			cfg.Proxmox.APIURL = "https://" + hostOnly + ":8006"
		}
	}
	return cfg, nil
}

func buildDeps(cfg config.Config) tui.Dependencies {
	if flagDemo {
		ps := demo.NewProviderSet()
		op := pveops.New(ps.Executor, cfg.BackupDir)
		return tui.Dependencies{
			Config:       cfg,
			Correlator:   correlator.New(ps.Local, ps.Proxmox, ps.ControlPlane, ps.Executor),
			Local:        ps.Local,
			Proxmox:      ps.Proxmox,
			ControlPlane: ps.ControlPlane,
			Operator:     op,
			Executor:     ps.Executor,
			DryRun:       flagDryRun,
		}
	}

	var local domain.LocalNodeProvider = localapi.New(cfg.Tailscale.SocketPath)

	// Select Proxmox HostExecutor: local PVE host vs remote SSH (Admin LXC / workstation)
	var exec domain.HostExecutor
	switch strings.ToLower(cfg.Proxmox.Mode) {
	case "local":
		exec = pveexec.NewLocalExecutor()
	case "remote":
		if cfg.Proxmox.SSHHost != "" {
			exec = pveexec.NewSSHExecutor(cfg.Proxmox.SSHHost, cfg.Proxmox.SSHPort, cfg.Proxmox.SSHIdentityFile)
		}
	default: // "auto"
		if pveexec.IsLocalPVEHost() {
			exec = pveexec.NewLocalExecutor()
		} else if cfg.Proxmox.SSHHost != "" {
			exec = pveexec.NewSSHExecutor(cfg.Proxmox.SSHHost, cfg.Proxmox.SSHPort, cfg.Proxmox.SSHIdentityFile)
		}
	}

	var pve domain.ProxmoxProvider
	var op domain.ProxmoxOperator
	if exec != nil || (cfg.Proxmox.APIURL != "" && cfg.Proxmox.APITokenID != "") {
		pve = pveapi.New(cfg.Proxmox, exec)
	}
	if exec != nil {
		op = pveops.New(exec, cfg.BackupDir)
	}

	// Select Control Plane provider (Tailscale Cloud or Headscale)
	var cp domain.ControlPlaneProvider
	switch strings.ToLower(cfg.ControlPlane.Provider) {
	case "headscale":
		cp = headscale.New(cfg.ControlPlane)
	case "tailscale", "cloud":
		cp = cloud.New(cfg.ControlPlane)
	default: // "auto"
		if cfg.ControlPlane.HasHeadscaleCreds() && !cfg.ControlPlane.HasTailscaleCloudCreds() {
			cp = headscale.New(cfg.ControlPlane)
		} else {
			cp = cloud.New(cfg.ControlPlane)
		}
	}

	corr := correlator.New(local, pve, cp, exec)
	return tui.Dependencies{
		Config:       cfg,
		Correlator:   corr,
		Local:        local,
		Proxmox:      pve,
		ControlPlane: cp,
		Operator:     op,
		Executor:     exec,
		DryRun:       flagDryRun,
	}
}

func runTUI(_ *cobra.Command, _ []string) error {
	cfg, err := loadRuntimeConfig()
	if err != nil {
		return err
	}
	deps := buildDeps(cfg)
	model := tui.New(deps)
	p := tea.NewProgram(model)
	_, err = p.Run()
	return err
}

func runSetup(_ *cobra.Command, _ []string) error {
	cfg, err := loadRuntimeConfig()
	if err != nil {
		return err
	}
	updated, err := modals.RunConfigWizard(cfg)
	if err != nil {
		return err
	}
	target := flagConfig
	if target == "" {
		target = config.DefaultConfigPath()
	}
	if err := config.Save(target, updated); err != nil {
		return err
	}
	fmt.Printf("Saved configuration with 0600 permissions to %s\n", target)
	return nil
}

func runStatus(_ *cobra.Command, _ []string) error {
	cfg, err := loadRuntimeConfig()
	if err != nil {
		return err
	}
	deps := buildDeps(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	snap, err := deps.Correlator.Collect(ctx)
	if err != nil && snap == nil {
		return err
	}
	if flagJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(snap)
	}

	// Clean plain-text output (zero ANSI escape codes for pipes / CI / non-TTY)
	fmt.Printf("LazyScale %s | Topology: %s\n", version, snap.Topology)
	if snap.Local != nil {
		fmt.Printf("Tailscale: %s | Host: %s (%s) | Tailnet: %s | Peers: %d | Sessions: %d\n",
			snap.Local.BackendState,
			snap.Local.Self.HostName,
			snap.Local.Self.PrimaryIP(),
			snap.Local.TailnetName,
			len(snap.Local.Peers),
			len(snap.Sessions),
		)
		if len(snap.Local.AdvertisedRoutes) > 0 {
			fmt.Printf("Advertised Routes: %s\n", strings.Join(snap.Local.AdvertisedRoutes, ", "))
		}
		for _, p := range snap.Local.Peers {
			state := "offline"
			if p.Online {
				state = "online"
			}
			fmt.Printf("  - %-20s %-15s %-7s %-12s rx=%d tx=%d\n",
				p.HostName, p.PrimaryIP(), state, p.RouteLabel(), p.RxBytes, p.TxBytes)
		}
		if len(snap.Sessions) > 0 {
			fmt.Println("Active Inbound Tailscale Sessions:")
			for _, s := range snap.Sessions {
				fmt.Printf("  - %s (%s) %s:%d -> :%d [%s]\n",
					s.UserLogin, s.PeerHostName, s.RemoteIP, s.RemotePort, s.LocalPort, s.State)
			}
		}
	}
	if snap.ProxmoxEnabled {
		fmt.Printf("Proxmox (%s): %d nodes, %d guests\n", snap.ProxmoxMode, len(snap.ProxmoxNodes), len(snap.Guests))
		for _, g := range snap.Guests {
			fmt.Printf("  - %-4s %-4d %-20s %-8s lan=%-15s coverage=%-13s tun=%v\n",
				g.Guest.Type, g.Guest.VMID, g.Guest.Name, g.Guest.Status, g.Guest.PrimaryLANIP(), g.Coverage, g.Guest.HasTUN)
		}
		if snap.HostAudit != nil {
			a := snap.HostAudit
			fmt.Printf("Host Network Audit (%s): ipv4_fwd=%v udp_gro=%v(%s) bridges=%d ts_host=%v\n",
				a.HostLabel, a.IPv4Forwarding, a.UDPGROEnabled, a.PrimaryNIC, len(a.Bridges), a.TailscaleInstalled)
		}
	}
	if snap.ControlPlaneConnected {
		rules := 0
		if snap.Policy != nil {
			rules = len(snap.Policy.Rules)
		}
		fmt.Printf("Control Plane: %s | Devices: %d | Users: %d | Policy Rules: %d\n",
			snap.ControlPlaneName, len(snap.CPDevices), len(snap.CPUsers), rules)
		if snap.Policy == nil && snap.ControlPlaneError != "" {
			fmt.Printf("Control Plane Policy Warning: %s\n", snap.ControlPlaneError)
		}
	} else if snap.ControlPlaneConfigured {
		fmt.Printf("Control Plane: %s (ERROR: %s)\n", snap.ControlPlaneName, snap.ControlPlaneError)
	} else if snap.ControlPlaneName != "" {
		fmt.Printf("Control Plane: %s (not configured — run 'lazyscale setup' to manage permissions)\n", snap.ControlPlaneName)
	}
	for _, w := range snap.Warnings {
		fmt.Printf("Warning: %s\n", w)
	}
	return nil
}

func runPVEAudit(_ *cobra.Command, _ []string) error {
	cfg, err := loadRuntimeConfig()
	if err != nil {
		return err
	}
	deps := buildDeps(cfg)
	if deps.Proxmox == nil {
		return fmt.Errorf("Proxmox VE not detected; pass --pve-host root@<host> or run on a PVE node")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	audit, err := deps.Proxmox.AuditHostNetwork(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("Proxmox Host Audit (%s | mode=%s)\n", audit.HostLabel, deps.Proxmox.Mode())
	fmt.Printf("  IPv4 Forwarding:     %v\n", audit.IPv4Forwarding)
	fmt.Printf("  IPv6 Forwarding:     %v\n", audit.IPv6Forwarding)
	fmt.Printf("  Physical NIC:        %s\n", audit.PrimaryNIC)
	fmt.Printf("  UDP GRO Forwarding:  %v\n", audit.UDPGROEnabled)
	fmt.Printf("  Tailscale on Host:   installed=%v running=%v\n", audit.TailscaleInstalled, audit.TailscaleRunning)
	for _, br := range audit.Bridges {
		fmt.Printf("  Bridge %-8s      addr=%s cidr=%s\n", br.Name, br.Address, br.CIDR)
	}
	for _, n := range audit.Notes {
		fmt.Printf("  Note: %s\n", n)
	}
	return nil
}

func runPVEPlanLXC(_ *cobra.Command, args []string) error {
	vmid, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid VMID %q: %w", args[0], err)
	}
	cfg, err := loadRuntimeConfig()
	if err != nil {
		return err
	}
	deps := buildDeps(cfg)
	if deps.Operator == nil {
		return fmt.Errorf("Proxmox HostExecutor unavailable; pass --pve-host root@<host> or run on PVE node")
	}
	opts := domain.LXCSetupOptions{
		VMID:           vmid,
		GuestName:      fmt.Sprintf("CT%d", vmid),
		PatchTUN:       true,
		RestartIfPatch: true,
		InstallTS:      true,
		Tags:           []string{fmt.Sprintf("tag:pve-ct-%d", vmid)},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	plan, err := deps.Operator.PlanLXCSetup(ctx, opts)
	if err != nil {
		return err
	}
	printOperationPlan(plan)
	if !flagYes || flagDryRun {
		fmt.Println("\n[DRY-RUN] No changes applied. Re-run with --yes (without --dry-run) to execute.")
		return nil
	}
	applyCtx, cancel2 := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel2()
	res, err := deps.Operator.ApplyLXCSetup(applyCtx, opts)
	if err != nil {
		return err
	}
	fmt.Printf("\nApplied! Backup: %s\n%s", res.BackupPath, res.Output)
	return nil
}

func runPVEPlanHost(_ *cobra.Command, _ []string) error {
	cfg, err := loadRuntimeConfig()
	if err != nil {
		return err
	}
	deps := buildDeps(cfg)
	if deps.Proxmox == nil || deps.Operator == nil {
		return fmt.Errorf("Proxmox HostExecutor unavailable; pass --pve-host root@<host> or run on PVE node")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	audit, err := deps.Proxmox.AuditHostNetwork(ctx)
	if err != nil {
		return err
	}
	opts := domain.HostSetupOptions{
		EnableIPForward: true,
		EnableUDPGRO:    true,
		PrimaryNIC:      audit.PrimaryNIC,
		ExposePVEWebUI:  true,
	}
	for _, br := range audit.Bridges {
		if br.CIDR != "" {
			opts.SubnetCIDRs = append(opts.SubnetCIDRs, br.CIDR)
		}
		if opts.PVEHostIP == "" && br.Address != "" {
			opts.PVEHostIP = br.Address
		}
	}
	plan, err := deps.Operator.PlanHostSetup(ctx, opts)
	if err != nil {
		return err
	}
	printOperationPlan(plan)
	fmt.Println("\n[DRY-RUN] Review the plan above or run interactively with [w] inside the TUI.")
	return nil
}

func printOperationPlan(plan domain.OperationPlan) {
	fmt.Printf("Plan: %s\nTarget: %s\n", plan.Title, plan.TargetHost)
	if plan.BackupPath != "" {
		fmt.Printf("Backup: %s\n", plan.BackupPath)
	}
	if plan.RequiresRestart {
		fmt.Println("Warning: Requires container restart to activate /dev/net/tun")
	}
	if len(plan.Commands) > 0 {
		fmt.Println("\nPlanned commands:")
		for _, c := range plan.Commands {
			fmt.Printf("  $ %s\n", c)
		}
	}
	if plan.FileDiff != "" {
		fmt.Println("\nUnified Diff Preview:")
		fmt.Println(plan.FileDiff)
	}
}
