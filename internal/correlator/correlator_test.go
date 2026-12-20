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
