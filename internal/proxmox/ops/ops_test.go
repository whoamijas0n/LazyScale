package ops

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/whoamijas0n/lazyscale/internal/demo"
	"github.com/whoamijas0n/lazyscale/internal/domain"
)

func TestPlanAndApplyLXCTUNWithBackup(t *testing.T) {
	execMock := demo.NewExecMock()
	backupDir := t.TempDir()
	op := New(execMock, backupDir)

	opts := domain.LXCSetupOptions{
		VMID:           105,
		GuestName:      "lab-app",
		PatchTUN:       true,
		RestartIfPatch: true,
		InstallTS:      true,
		Tags:           []string{"tag:pve-ct-105"},
	}

	plan, err := op.PlanLXCSetup(context.Background(), opts)
	if err != nil {
		t.Fatalf("PlanLXCSetup failed: %v", err)
	}
	if !plan.DryRun || !plan.RequiresRestart {
		t.Fatalf("expected DryRun=true and RequiresRestart=true: %+v", plan)
	}
	if !strings.Contains(plan.FileDiff, "+lxc.mount.entry: /dev/net/tun") {
		t.Fatalf("expected TUN mount line in diff, got:\n%s", plan.FileDiff)
	}
	// Plan must NOT mutate files
	if strings.Contains(execMock.Files["/etc/pve/lxc/105.conf"], "/dev/net/tun") {
		t.Fatalf("DryRun plan mutated LXC config!")
	}

	// Now apply
	res, err := op.ApplyLXCSetup(context.Background(), opts)
	if err != nil {
		t.Fatalf("ApplyLXCSetup failed: %v", err)
	}
	if !res.Applied || res.BackupPath == "" {
		t.Fatalf("expected applied with backup path: %+v", res)
	}
	if _, err := os.Stat(res.BackupPath); err != nil {
		t.Fatalf("backup file missing at %s: %v", res.BackupPath, err)
	}
	updated := execMock.Files["/etc/pve/lxc/105.conf"]
	if !strings.Contains(updated, tunCgroupLine) || !strings.Contains(updated, tunMountLine) {
		t.Fatalf("patched LXC conf missing TUN lines:\n%s", updated)
	}
	// Idempotency check
	if PatchLXCTUNConfig(updated) != updated {
		t.Fatalf("PatchLXCTUNConfig is not idempotent")
	}
}

func TestPlanHostSetupValidatesInputs(t *testing.T) {
	op := New(demo.NewExecMock(), t.TempDir())
	if _, err := op.PlanHostSetup(context.Background(), domain.HostSetupOptions{PrimaryNIC: "eth0;id"}); err == nil {
		t.Fatalf("expected injection NIC to fail validation")
	}
	plan, err := op.PlanHostSetup(context.Background(), domain.HostSetupOptions{
		EnableIPForward: true,
		EnableUDPGRO:    true,
		PrimaryNIC:      "eno1",
		SubnetCIDRs:     []string{"192.168.1.0/24"},
		ExposePVEWebUI:  true,
		PVEHostIP:       "192.168.1.76",
	})
	if err != nil {
		t.Fatalf("PlanHostSetup failed: %v", err)
	}
	if len(plan.Commands) < 3 {
		t.Fatalf("expected >=3 host setup commands, got %v", plan.Commands)
	}
	if !strings.Contains(plan.FileDiff, "lazyscale-udp-gro.service") || !strings.Contains(plan.FileDiff, "ethtool -K eno1") {
		t.Fatalf("expected systemd UDP GRO unit diff, got:\n%s", plan.FileDiff)
	}
}

func TestPlanAndApplyVMSetup(t *testing.T) {
	execMock := demo.NewExecMock()
	op := New(execMock, t.TempDir())

	plan, err := op.PlanVMSetup(context.Background(), domain.VMSetupOptions{
		VMID:      201,
		GuestName: "postgres-vm",
		LANIP:     "192.168.1.50",
		UseAgent:  true,
		Tags:      []string{"tag:pve-vm-201"},
	})
	if err != nil {
		t.Fatalf("PlanVMSetup failed: %v", err)
	}
	if len(plan.Commands) != 2 || !strings.Contains(plan.Commands[0], "qm guest exec 201") {
		t.Fatalf("unexpected VM plan commands: %v", plan.Commands)
	}

	res, err := op.ApplyVMSetup(context.Background(), domain.VMSetupOptions{
		VMID:      201,
		GuestName: "postgres-vm",
		LANIP:     "192.168.1.50",
		UseAgent:  true,
		Tags:      []string{"tag:pve-vm-201"},
	})
	if err != nil || !res.Applied {
		t.Fatalf("ApplyVMSetup failed: %+v err=%v", res, err)
	}
}
