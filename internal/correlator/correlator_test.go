package correlator

import (
	"context"
	"testing"

	"github.com/whoamijas0n/lazyscale/internal/demo"
	"github.com/whoamijas0n/lazyscale/internal/domain"
)

func TestCorrelateDemoTopology(t *testing.T) {
	ps := demo.NewProviderSet()
	svc := New(ps.Local, ps.Proxmox, ps.ControlPlane, ps.Executor)

	snap, err := svc.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if snap.Topology != domain.TopologyAdminLXC {
		t.Fatalf("expected TopologyAdminLXC, got %s", snap.Topology)
	}
	if len(snap.Guests) != 4 {
		t.Fatalf("expected 4 correlated guests, got %d", len(snap.Guests))
	}

	byID := map[int]domain.CorrelatedGuest{}
	for _, g := range snap.Guests {
		byID[g.Guest.VMID] = g
	}

	// CT 102 has its own Tailscale peer (jellyfin-ct) + family/admins permissions
	ct102 := byID[102]
	if ct102.Coverage != domain.CoverageOwnNode || ct102.TailscalePeer == nil {
		t.Fatalf("expected CT 102 CoverageOwnNode, got %s", ct102.Coverage)
	}
	if len(ct102.EffectiveUsers) < 2 {
		t.Fatalf("expected >=2 effective user rules on CT 102, got %d", len(ct102.EffectiveUsers))
	}

	// VM 201 has no local TS agent, covered via Subnet Router (192.168.1.0/24) + devs :5432 access
	vm201 := byID[201]
	if vm201.Coverage != domain.CoverageSubnetRouter || vm201.SubnetRouter == nil {
		t.Fatalf("expected VM 201 CoverageSubnetRouter, got %s", vm201.Coverage)
	}
	foundDevs := false
	for _, u := range vm201.EffectiveUsers {
		if u.Principal == "group:devs" {
			foundDevs = true
		}
	}
	if !foundDevs {
		t.Fatalf("expected group:devs access on VM 201 via LAN IP 192.168.1.50, got %+v", vm201.EffectiveUsers)
	}
}

func TestCorrelatePVEHostWithoutLocalTailscaled(t *testing.T) {
	ps := demo.NewProviderSet()
	// Simulate running directly on a PVE host (like 192.168.1.76) with no local tailscaled,
	// while Control Plane API is configured and returns tailnet devices + policy.
	svc := New(nil, ps.Proxmox, ps.ControlPlane, ps.Executor)

	snap, err := svc.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if !snap.ControlPlaneConfigured || !snap.ControlPlaneConnected {
		t.Fatalf("expected control plane configured & connected, got configured=%v connected=%v err=%q",
			snap.ControlPlaneConfigured, snap.ControlPlaneConnected, snap.ControlPlaneError)
	}
	if snap.Policy == nil || len(snap.Policy.Rules) == 0 {
		t.Fatalf("expected policy rules to load even without local tailscaled")
	}

	byID := map[int]domain.CorrelatedGuest{}
	for _, g := range snap.Guests {
		byID[g.Guest.VMID] = g
	}

	// CT 102 should correlate with its Control Plane device (tag:pve-ct-102)
	ct102 := byID[102]
	if ct102.Coverage != domain.CoverageOwnNode || ct102.TailscalePeer == nil {
		t.Fatalf("expected CT 102 CoverageOwnNode via Control Plane fallback, got %s", ct102.Coverage)
	}
	// VM 201 should correlate via Subnet Router enabled routes from Control Plane
	vm201 := byID[201]
	if vm201.Coverage != domain.CoverageSubnetRouter || vm201.SubnetRouter == nil {
		t.Fatalf("expected VM 201 CoverageSubnetRouter via Control Plane fallback, got %s", vm201.Coverage)
	}
}
