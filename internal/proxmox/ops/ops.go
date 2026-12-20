package ops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/whoamijas0n/lazyscale/internal/domain"
	"github.com/whoamijas0n/lazyscale/internal/policy"
)

const (
	tunCgroupLine = "lxc.cgroup2.devices.allow: c 10:200 rwm"
	tunMountLine  = "lxc.mount.entry: /dev/net/tun dev/net/tun none bind,create=file"
)

// Operator implements safe, dry-run-first, backup-protected Proxmox Tailscale operations.
type Operator struct {
	exec      domain.HostExecutor
	backupDir string
}

// New creates a Proxmox Operator backed by LocalExecutor or SSHExecutor.
func New(exec domain.HostExecutor, backupDir string) *Operator {
	return &Operator{exec: exec, backupDir: backupDir}
}

// PlanLXCSetup computes exact config diff, backup path, and command sequence without mutating anything.
func (o *Operator) PlanLXCSetup(ctx context.Context, opts domain.LXCSetupOptions) (domain.OperationPlan, error) {
	if err := domain.ValidateVMID(opts.VMID); err != nil {
		return domain.OperationPlan{}, err
	}
	for _, t := range opts.Tags {
		if err := domain.ValidateTag(t); err != nil {
			return domain.OperationPlan{}, err
		}
	}
	if opts.AdvertiseRoute != "" {
		if err := domain.ValidateCIDR(opts.AdvertiseRoute); err != nil {
			return domain.OperationPlan{}, err
		}
	}
	if o.exec == nil {
		return domain.OperationPlan{}, fmt.Errorf("HostExecutor not configured")
	}

	confPath := fmt.Sprintf("/etc/pve/lxc/%d.conf", opts.VMID)
	oldConf, err := o.exec.ReadFile(ctx, confPath)
	if err != nil {
		return domain.OperationPlan{}, fmt.Errorf("read %s: %w", confPath, err)
	}

	plan := domain.OperationPlan{
		Title:       fmt.Sprintf("Configure Tailscale for LXC %d (%s)", opts.VMID, opts.GuestName),
		Description: "Enable /dev/net/tun and install/configure Tailscale safely",
		DryRun:      true,
		TargetHost:  o.exec.Target(),
		BackupPath:  filepath.Join(o.backupDir, fmt.Sprintf("lxc-%d-<timestamp>.conf (0600)", opts.VMID)),
	}

	newConf := PatchLXCTUNConfig(oldConf)
	if opts.PatchTUN && newConf != oldConf {
		plan.FileDiff = policy.UnifiedDiff(confPath+" (current)", confPath+" (proposed)", oldConf, newConf)
		plan.Commands = append(plan.Commands, fmt.Sprintf("patch %s (+/dev/net/tun)", confPath))
		if opts.RestartIfPatch {
			plan.RequiresRestart = true
			plan.Commands = append(plan.Commands, fmt.Sprintf("pct reboot %d", opts.VMID))
		}
	} else if !opts.PatchTUN {
		plan.FileDiff = "(no /etc/pve/lxc config changes needed — /dev/net/tun already enabled)"
	}

	if opts.InstallTS {
		plan.Commands = append(plan.Commands,
			fmt.Sprintf("pct exec %d -- sh -c 'command -v tailscale || curl -fsSL https://tailscale.com/install.sh | sh'", opts.VMID),
		)
	}
	if opts.AuthKey != "" || len(opts.Tags) > 0 || opts.AdvertiseRoute != "" {
		upPreview := fmt.Sprintf("pct exec %d -- tailscale up", opts.VMID)
		if opts.AuthKey != "" {
			upPreview += " --auth-key=<REDACTED>"
		}
		if len(opts.Tags) > 0 {
			upPreview += " --advertise-tags=" + strings.Join(opts.Tags, ",")
		}
		if opts.AdvertiseRoute != "" {
			upPreview += " --advertise-routes=" + opts.AdvertiseRoute
		}
		plan.Commands = append(plan.Commands, upPreview)
	}

	return plan, nil
}

// ApplyLXCSetup executes the planned LXC TUN + Tailscale setup with mandatory local backup first.
func (o *Operator) ApplyLXCSetup(ctx context.Context, opts domain.LXCSetupOptions) (domain.OperationResult, error) {
	plan, err := o.PlanLXCSetup(ctx, opts)
	if err != nil {
		return domain.OperationResult{}, err
	}
	plan.DryRun = false

	confPath := fmt.Sprintf("/etc/pve/lxc/%d.conf", opts.VMID)
	oldConf, err := o.exec.ReadFile(ctx, confPath)
	if err != nil {
		return domain.OperationResult{}, err
	}

	var output strings.Builder
	var backupPath string

	newConf := PatchLXCTUNConfig(oldConf)
	if opts.PatchTUN && newConf != oldConf {
		// Always store backup outside /etc/pve/lxc so pmxcfs stays clean!
		backupPath, err = o.saveLocalBackup(fmt.Sprintf("lxc-%d", opts.VMID), oldConf)
		if err != nil {
			return domain.OperationResult{}, fmt.Errorf("backup %s failed (aborted): %w", confPath, err)
		}
		if err := o.exec.WriteFile(ctx, confPath, newConf, 0o640); err != nil {
			return domain.OperationResult{}, fmt.Errorf("write %s failed (backup at %s): %w", confPath, backupPath, err)
		}
		output.WriteString("Patched " + confPath + " for /dev/net/tun.\n")
		if opts.RestartIfPatch {
			if _, err := o.exec.Run(ctx, "pct", "reboot", strconv.Itoa(opts.VMID)); err != nil {
				return domain.OperationResult{BackupPath: backupPath, Plan: plan}, fmt.Errorf("pct reboot %d: %w", opts.VMID, err)
			}
			output.WriteString(fmt.Sprintf("Rebooted LXC %d.\n", opts.VMID))
		}
	}

	if opts.InstallTS {
		check, err := o.exec.Run(ctx, "pct", "exec", strconv.Itoa(opts.VMID), "--", "which", "tailscale")
		if err != nil || strings.TrimSpace(check.Stdout) == "" {
			res, iErr := o.exec.Run(ctx, "pct", "exec", strconv.Itoa(opts.VMID), "--", "sh", "-c", "curl -fsSL https://tailscale.com/install.sh | sh")
			if iErr != nil {
				return domain.OperationResult{BackupPath: backupPath, Plan: plan, Output: res.Stdout + res.Stderr}, iErr
			}
			output.WriteString("Installed Tailscale inside LXC.\n")
		} else {
			output.WriteString("Tailscale already installed inside LXC.\n")
		}
	}

	if opts.AuthKey != "" || len(opts.Tags) > 0 || opts.AdvertiseRoute != "" {
		upArgs := []string{"exec", strconv.Itoa(opts.VMID), "--", "tailscale", "up"}
		if opts.AuthKey != "" {
			upArgs = append(upArgs, "--auth-key="+opts.AuthKey)
		}
		if len(opts.Tags) > 0 {
			upArgs = append(upArgs, "--advertise-tags="+strings.Join(opts.Tags, ","))
		}
		if opts.AdvertiseRoute != "" {
			upArgs = append(upArgs, "--advertise-routes="+opts.AdvertiseRoute)
		}
		res, uErr := o.exec.Run(ctx, "pct", upArgs...)
		if uErr != nil {
			return domain.OperationResult{BackupPath: backupPath, Plan: plan, Output: res.Stdout + res.Stderr}, uErr
		}
		output.WriteString("Executed tailscale up inside LXC.\n")
	}

	return domain.OperationResult{
		Applied:    true,
		BackupPath: backupPath,
		Output:     output.String(),
		Plan:       plan,
	}, nil
}

// PlanHostSetup builds a transparent dry-run plan for Proxmox Host / Gateway optimization.
func (o *Operator) PlanHostSetup(_ context.Context, opts domain.HostSetupOptions) (domain.OperationPlan, error) {
	if opts.PrimaryNIC != "" {
		if err := domain.ValidateIfaceName(opts.PrimaryNIC); err != nil {
			return domain.OperationPlan{}, err
		}
	}
	for _, c := range opts.SubnetCIDRs {
		if err := domain.ValidateCIDR(c); err != nil {
			return domain.OperationPlan{}, err
		}
	}
	if opts.PVEHostIP != "" {
		if err := domain.ValidateIP(opts.PVEHostIP); err != nil {
			return domain.OperationPlan{}, err
		}
	}
	if o.exec == nil {
		return domain.OperationPlan{}, fmt.Errorf("HostExecutor not configured")
	}

	plan := domain.OperationPlan{
		Title:       "Optimize Proxmox Host / Gateway Networking for Tailscale",
		Description: "Configure IP forwarding, UDP GRO forwarding, Subnet Router & Proxmox :8006 Serve",
		DryRun:      true,
		TargetHost:  o.exec.Target(),
	}

	var diffs []string
	if opts.EnableIPForward {
		sysctlContent := "net.ipv4.ip_forward = 1\nnet.ipv6.conf.all.forwarding = 1\n"
		diffs = append(diffs, policy.UnifiedDiff("/etc/sysctl.d/99-lazyscale-tailscale.conf (absent)", "/etc/sysctl.d/99-lazyscale-tailscale.conf (new)", "", sysctlContent))
		plan.Commands = append(plan.Commands, "sysctl -p /etc/sysctl.d/99-lazyscale-tailscale.conf")
	}
	if opts.EnableUDPGRO && opts.PrimaryNIC != "" {
		unitContent := RenderUDPGROService(opts.PrimaryNIC)
		diffs = append(diffs, policy.UnifiedDiff(
			"/etc/systemd/system/lazyscale-udp-gro.service (absent)",
			"/etc/systemd/system/lazyscale-udp-gro.service (new)",
			"",
			unitContent,
		))
		plan.Commands = append(plan.Commands,
			fmt.Sprintf("ethtool -K %s rx-udp-gro-forwarding on rx-gro-list off", opts.PrimaryNIC),
			"systemctl daemon-reload && systemctl enable --now lazyscale-udp-gro.service",
		)
	}
	if len(opts.SubnetCIDRs) > 0 {
		plan.Commands = append(plan.Commands,
			fmt.Sprintf("tailscale set --advertise-routes=%s", strings.Join(opts.SubnetCIDRs, ",")),
		)
	}
	if opts.ExposePVEWebUI {
		target := "https+insecure://127.0.0.1:8006"
		if opts.PVEHostIP != "" {
			target = fmt.Sprintf("https+insecure://%s:8006", opts.PVEHostIP)
		}
		plan.Commands = append(plan.Commands, fmt.Sprintf("tailscale serve --bg %s", target))
	}

	plan.FileDiff = strings.Join(diffs, "\n")
	return plan, nil
}

// ApplyHostSetup applies validated Proxmox Host / Gateway networking settings.
func (o *Operator) ApplyHostSetup(ctx context.Context, opts domain.HostSetupOptions) (domain.OperationResult, error) {
	plan, err := o.PlanHostSetup(ctx, opts)
	if err != nil {
		return domain.OperationResult{}, err
	}
	plan.DryRun = false

	var out strings.Builder
	if opts.EnableIPForward {
		content := "net.ipv4.ip_forward = 1\nnet.ipv6.conf.all.forwarding = 1\n"
		if err := o.exec.WriteFile(ctx, "/etc/sysctl.d/99-lazyscale-tailscale.conf", content, 0o644); err != nil {
			return domain.OperationResult{Plan: plan}, err
		}
		if _, err := o.exec.Run(ctx, "sysctl", "-p", "/etc/sysctl.d/99-lazyscale-tailscale.conf"); err != nil {
			return domain.OperationResult{Plan: plan}, err
		}
		out.WriteString("Enabled IPv4/IPv6 forwarding.\n")
	}
	if opts.EnableUDPGRO && opts.PrimaryNIC != "" {
		unitPath := "/etc/systemd/system/lazyscale-udp-gro.service"
		if err := o.exec.WriteFile(ctx, unitPath, RenderUDPGROService(opts.PrimaryNIC), 0o644); err != nil {
			return domain.OperationResult{Plan: plan}, err
		}
		if _, err := o.exec.Run(ctx, "ethtool", "-K", opts.PrimaryNIC, "rx-udp-gro-forwarding", "on", "rx-gro-list", "off"); err != nil {
			return domain.OperationResult{Plan: plan}, err
		}
		_, _ = o.exec.Run(ctx, "systemctl", "daemon-reload")
		_, _ = o.exec.Run(ctx, "systemctl", "enable", "--now", "lazyscale-udp-gro.service")
		out.WriteString("Enabled and persisted UDP GRO forwarding on " + opts.PrimaryNIC + ".\n")
	}
	if len(opts.SubnetCIDRs) > 0 {
		if _, err := o.exec.Run(ctx, "which", "tailscale"); err == nil {
			if _, err := o.exec.Run(ctx, "tailscale", "set", "--advertise-routes="+strings.Join(opts.SubnetCIDRs, ",")); err != nil {
				return domain.OperationResult{Plan: plan, Output: out.String()}, err
			}
			out.WriteString("Advertised subnet routes: " + strings.Join(opts.SubnetCIDRs, ",") + "\n")
		}
	}
	if opts.ExposePVEWebUI {
		if _, err := o.exec.Run(ctx, "which", "tailscale"); err == nil {
			target := "https+insecure://127.0.0.1:8006"
			if opts.PVEHostIP != "" {
				target = fmt.Sprintf("https+insecure://%s:8006", opts.PVEHostIP)
			}
			if _, err := o.exec.Run(ctx, "tailscale", "serve", "--bg", target); err != nil {
				return domain.OperationResult{Plan: plan, Output: out.String()}, err
			}
			out.WriteString("Configured tailscale serve for Proxmox WebUI (" + target + ").\n")
		}
	}
	return domain.OperationResult{Applied: true, Output: out.String(), Plan: plan}, nil
}

// PlanVMSetup builds a safe dry-run plan for integrating a QEMU VM (via QEMU Guest Agent or Subnet Router).
func (o *Operator) PlanVMSetup(_ context.Context, opts domain.VMSetupOptions) (domain.OperationPlan, error) {
	if err := domain.ValidateVMID(opts.VMID); err != nil {
		return domain.OperationPlan{}, err
	}
	if opts.LANIP != "" {
		if err := domain.ValidateIP(opts.LANIP); err != nil {
			return domain.OperationPlan{}, err
		}
	}
	for _, t := range opts.Tags {
		if err := domain.ValidateTag(t); err != nil {
			return domain.OperationPlan{}, err
		}
	}
	if o.exec == nil {
		return domain.OperationPlan{}, fmt.Errorf("HostExecutor not configured")
	}

	plan := domain.OperationPlan{
		Title:      fmt.Sprintf("Configure Tailscale for QEMU VM %d (%s)", opts.VMID, opts.GuestName),
		DryRun:     true,
		TargetHost: o.exec.Target(),
	}

	if !opts.UseAgent {
		plan.Description = "Agentless Subnet Router mode (no guest changes required)"
		plan.FileDiff = fmt.Sprintf("VM %d (%s) LAN IP: %s\nUse [g] Grant Access in LazyScale to allow users to reach %s via your Subnet Router.",
			opts.VMID, opts.GuestName, opts.LANIP, opts.LANIP)
		return plan, nil
	}

	plan.Description = "Install and register Tailscale inside QEMU VM via QEMU Guest Agent"
	plan.Commands = append(plan.Commands,
		fmt.Sprintf("qm guest exec %d -- sh -c 'command -v tailscale || curl -fsSL https://tailscale.com/install.sh | sh'", opts.VMID),
	)
	upPreview := fmt.Sprintf("qm guest exec %d -- tailscale up", opts.VMID)
	if opts.AuthKey != "" {
		upPreview += " --auth-key=<REDACTED>"
	}
	if len(opts.Tags) > 0 {
		upPreview += " --advertise-tags=" + strings.Join(opts.Tags, ",")
	}
	plan.Commands = append(plan.Commands, upPreview)
	plan.Warnings = append(plan.Warnings, "Requires qemu-guest-agent running inside the VM")
	return plan, nil
}

// ApplyVMSetup executes QEMU Guest Agent Tailscale installation and registration.
func (o *Operator) ApplyVMSetup(ctx context.Context, opts domain.VMSetupOptions) (domain.OperationResult, error) {
	plan, err := o.PlanVMSetup(ctx, opts)
	if err != nil {
		return domain.OperationResult{}, err
	}
	plan.DryRun = false
	if !opts.UseAgent {
		return domain.OperationResult{Applied: false, Output: "Agentless mode: create a policy grant targeting " + opts.LANIP, Plan: plan}, nil
	}

	var out strings.Builder
	res, err := o.exec.Run(ctx, "qm", "guest", "exec", strconv.Itoa(opts.VMID), "--", "sh", "-c", "command -v tailscale || curl -fsSL https://tailscale.com/install.sh | sh")
	if err != nil {
		return domain.OperationResult{Plan: plan, Output: res.Stdout + res.Stderr}, fmt.Errorf("qm guest exec install: %w", err)
	}
	out.WriteString("Verified/installed Tailscale inside VM.\n")

	if opts.AuthKey != "" || len(opts.Tags) > 0 {
		args := []string{"guest", "exec", strconv.Itoa(opts.VMID), "--", "tailscale", "up"}
		if opts.AuthKey != "" {
			args = append(args, "--auth-key="+opts.AuthKey)
		}
		if len(opts.Tags) > 0 {
			args = append(args, "--advertise-tags="+strings.Join(opts.Tags, ","))
		}
		res2, err := o.exec.Run(ctx, "qm", args...)
		if err != nil {
			return domain.OperationResult{Plan: plan, Output: res2.Stdout + res2.Stderr}, fmt.Errorf("qm guest exec tailscale up: %w", err)
		}
		out.WriteString("Executed tailscale up inside VM.\n")
	}
	return domain.OperationResult{Applied: true, Output: out.String(), Plan: plan}, nil
}

// RenderUDPGROService generates a persistent systemd unit applying Tailscale's UDP GRO optimization at boot.
func RenderUDPGROService(nic string) string {
	return fmt.Sprintf(`[Unit]
Description=LazyScale Tailscale UDP GRO Forwarding Optimization (%s)
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/sbin/ethtool -K %s rx-udp-gro-forwarding on rx-gro-list off

[Install]
WantedBy=multi-user.target
`, nic, nic)
}

// PatchLXCTUNConfig idempotently appends the two required /dev/net/tun lines for unprivileged LXCs.
func PatchLXCTUNConfig(conf string) string {
	hasCgroup := strings.Contains(conf, "10:200")
	hasMount := strings.Contains(conf, "/dev/net/tun")
	if hasCgroup && hasMount {
		return conf
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(conf, "\n"))
	b.WriteString("\n")
	if !hasCgroup {
		b.WriteString(tunCgroupLine + "\n")
	}
	if !hasMount {
		b.WriteString(tunMountLine + "\n")
	}
	return b.String()
}

func (o *Operator) saveLocalBackup(prefix, content string) (string, error) {
	dir := o.backupDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "lazyscale-backups")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%s.conf", prefix, time.Now().UTC().Format("20060102-150405"))
	full := filepath.Join(dir, name)
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		return "", err
	}
	return full, nil
}
