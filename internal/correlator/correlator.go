package correlator

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/whoamijas0n/lazyscale/internal/domain"
	"github.com/whoamijas0n/lazyscale/internal/policy"
)

// Service orchestrates concurrent reads across Local Tailscale, Proxmox VE, and Control Plane
// and produces a correlated Snapshot for the TUI.
type Service struct {
	local        domain.LocalNodeProvider
	proxmox      domain.ProxmoxProvider
	controlPlane domain.ControlPlaneProvider
	executor     domain.HostExecutor
}

// New creates a new Correlator service. Any optional provider (proxmox, controlPlane) may be nil.
func New(
	local domain.LocalNodeProvider,
	proxmox domain.ProxmoxProvider,
	controlPlane domain.ControlPlaneProvider,
	executor domain.HostExecutor,
) *Service {
	return &Service{
		local:        local,
		proxmox:      proxmox,
		controlPlane: controlPlane,
		executor:     executor,
	}
}

// Collect fetches fresh state in parallel across all configured providers and correlates guests,
// Tailscale peers, active sessions, and effective permissions.
func (s *Service) Collect(ctx context.Context) (*domain.Snapshot, error) {
	snap := &domain.Snapshot{
		Timestamp: time.Now(),
		Topology:  domain.TopologyStandaloneLinux,
	}

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		localErr error
	)

	addWarn := func(msg string) {
		mu.Lock()
		snap.Warnings = append(snap.Warnings, msg)
		mu.Unlock()
	}

	// 1. Local Tailscale daemon + active sessions
	if s.local != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := s.local.Status(ctx)
			mu.Lock()
			if err != nil {
				localErr = err
			} else {
				snap.Local = st
			}
			mu.Unlock()
			if err == nil {
				if sessions, sErr := s.local.ActiveSessions(ctx); sErr == nil {
					mu.Lock()
					snap.Sessions = sessions
					mu.Unlock()
				}
			}
		}()
	}

	// 2. Proxmox VE (nodes, guests, host audit)
	var rawGuests []domain.ProxmoxGuest
	if s.proxmox != nil && s.proxmox.Available(ctx) {
		snap.ProxmoxEnabled = true
		snap.ProxmoxMode = s.proxmox.Mode()
		wg.Add(1)
		go func() {
			defer wg.Done()
			if nodes, err := s.proxmox.ListNodes(ctx); err == nil {
				mu.Lock()
				snap.ProxmoxNodes = nodes
				mu.Unlock()
			} else {
				addWarn(fmt.Sprintf("Proxmox nodes: %v", err))
			}

			if guests, err := s.proxmox.ListGuests(ctx); err == nil {
				mu.Lock()
				rawGuests = guests
				mu.Unlock()
			} else {
				addWarn(fmt.Sprintf("Proxmox guests: %v", err))
			}

			if audit, err := s.proxmox.AuditHostNetwork(ctx); err == nil {
				mu.Lock()
				snap.HostAudit = audit
				mu.Unlock()
			}
		}()
	}

	// 3. Control Plane (Tailscale Cloud / Headscale)
	if s.controlPlane != nil {
		snap.ControlPlaneName = s.controlPlane.Name()
		snap.ControlPlaneConfigured = s.controlPlane.Configured()
		if s.controlPlane.Configured() {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var cpOK bool
				var cpErrs []string
				var policyErr error

				if devices, err := s.controlPlane.ListDevices(ctx); err == nil {
					cpOK = true
					mu.Lock()
					snap.CPDevices = devices
					mu.Unlock()
				} else {
					cpErrs = append(cpErrs, fmt.Sprintf("devices: %v", err))
					addWarn(fmt.Sprintf("Control plane devices: %v", err))
				}

				if users, err := s.controlPlane.ListUsers(ctx); err == nil {
					cpOK = true
					mu.Lock()
					snap.CPUsers = users
					mu.Unlock()
				} else {
					addWarn(fmt.Sprintf("Control plane users: %v", err))
				}

				if pol, err := s.controlPlane.GetPolicy(ctx); err == nil && pol != nil {
					cpOK = true
					parsed, pErr := policy.ParsePolicy(pol.RawHuJSON, pol.ETag)
					if pErr != nil {
						addWarn(fmt.Sprintf("Policy parse warning: %v", pErr))
						parsed = pol
					}
					mu.Lock()
					snap.Policy = parsed
					mu.Unlock()
				} else if err != nil {
					policyErr = err
					cpErrs = append(cpErrs, fmt.Sprintf("policy: %v", err))
					addWarn(fmt.Sprintf("Control plane policy: %v", err))
				}

				mu.Lock()
				snap.ControlPlaneConnected = cpOK
				if !cpOK && len(cpErrs) > 0 {
					snap.ControlPlaneError = strings.Join(cpErrs, "; ")
				} else if policyErr != nil {
					snap.ControlPlaneError = fmt.Sprintf("policy: %v", policyErr)
				}
				mu.Unlock()
			}()
		}
	}

	wg.Wait()

	// Determine deployment topology
	snap.Topology = detectTopology(snap, s.executor)

	// Correlate Proxmox guests <-> Tailscale peers <-> Subnet Routers <-> Policy rules
	if len(rawGuests) > 0 {
		sort.Slice(rawGuests, func(i, j int) bool { return rawGuests[i].VMID < rawGuests[j].VMID })
		snap.Guests = correlateGuests(rawGuests, snap.Local, snap.CPDevices, snap.Sessions, snap.Policy)
	}

	if snap.Local != nil {
		sort.Slice(snap.Local.Peers, func(i, j int) bool {
			if snap.Local.Peers[i].Online != snap.Local.Peers[j].Online {
				return snap.Local.Peers[i].Online
			}
			return strings.ToLower(snap.Local.Peers[i].HostName) < strings.ToLower(snap.Local.Peers[j].HostName)
		})
	}

	if localErr != nil && !snap.ProxmoxEnabled {
		return snap, localErr
	}
	if localErr != nil {
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("Local Tailscale unavailable: %v", localErr))
	}
	return snap, nil
}

func detectTopology(snap *domain.Snapshot, exec domain.HostExecutor) domain.TopologyKind {
	if !snap.ProxmoxEnabled {
		return domain.TopologyStandaloneLinux
	}
	if exec != nil && exec.IsLocal() {
		return domain.TopologyPVEHost
	}
	if snap.Local != nil && len(snap.Local.AdvertisedRoutes) > 0 {
		return domain.TopologyAdminLXC
	}
	return domain.TopologyRemoteWorkstation
}

func correlateGuests(
	guests []domain.ProxmoxGuest,
	local *domain.HostStatus,
	cpDevices []domain.ControlPlaneDevice,
	sessions []domain.ActiveSession,
	pol *domain.PolicyDocument,
) []domain.CorrelatedGuest {
	var allPeers []domain.Peer
	if local != nil {
		allPeers = append(allPeers, local.Self)
		allPeers = append(allPeers, local.Peers...)
	} else if len(cpDevices) > 0 {
		for _, d := range cpDevices {
			allPeers = append(allPeers, d.ToPeer())
		}
	}

	type routerRoute struct {
		peer   *domain.Peer
		prefix netip.Prefix
	}
	var routers []routerRoute
	for i := range allPeers {
		p := &allPeers[i]
		if !p.Online && !p.IsSelf {
			continue
		}
		for _, r := range p.PrimaryRoutes {
			if pfx, err := netip.ParsePrefix(r); err == nil && pfx.Bits() > 0 {
				routers = append(routers, routerRoute{peer: p, prefix: pfx})
			}
		}
		if p.IsSelf && local != nil {
			for _, r := range local.AdvertisedRoutes {
				if pfx, err := netip.ParsePrefix(r); err == nil && pfx.Bits() > 0 {
					routers = append(routers, routerRoute{peer: p, prefix: pfx})
				}
			}
		}
	}

	out := make([]domain.CorrelatedGuest, 0, len(guests))
	for _, g := range guests {
		cg := domain.CorrelatedGuest{
			Guest:    g,
			Coverage: domain.CoverageNone,
		}

		// Match own Tailscale peer by expected tag, hostname, or shared IP
		expectedTag := fmt.Sprintf("tag:pve-%s-%d", guestTagPrefix(g.Type), g.VMID)
		for i := range allPeers {
			p := &allPeers[i]
			if peerMatchesGuest(p, g, expectedTag) {
				peerCopy := *p
				cg.TailscalePeer = &peerCopy
				cg.Coverage = domain.CoverageOwnNode
				break
			}
		}

		// Check Subnet Router coverage for LAN IPs
		for _, ipStr := range g.LANIPs {
			addr, err := netip.ParseAddr(ipStr)
			if err != nil {
				continue
			}
			for _, rr := range routers {
				if rr.prefix.Contains(addr) {
					rCopy := *rr.peer
					cg.SubnetRouter = &rCopy
					if cg.Coverage == domain.CoverageNone {
						cg.Coverage = domain.CoverageSubnetRouter
					}
					break
				}
			}
			if cg.SubnetRouter != nil {
				break
			}
		}

		// Attach matching active sessions if guest matches local self or known peer IP
		for _, s := range sessions {
			if cg.TailscalePeer != nil && (s.PeerHostName == cg.TailscalePeer.HostName || s.RemoteIP == cg.TailscalePeer.PrimaryIP()) {
				cg.ActiveSessions = append(cg.ActiveSessions, s)
			}
		}

		// Compute effective permissions from HuJSON policy
		if pol != nil {
			cg.EffectiveUsers = evaluateGuestAccess(cg, pol)
		}

		out = append(out, cg)
	}
	return out
}

func guestTagPrefix(t domain.GuestType) string {
	if t == domain.GuestVM {
		return "vm"
	}
	return "ct"
}

func peerMatchesGuest(p *domain.Peer, g domain.ProxmoxGuest, expectedTag string) bool {
	for _, t := range p.Tags {
		if strings.EqualFold(t, expectedTag) {
			return true
		}
	}
	if g.Name != "" && strings.EqualFold(p.HostName, g.Name) {
		return true
	}
	for _, lanIP := range g.LANIPs {
		for _, tsIP := range p.TailscaleIPs {
			if lanIP != "" && lanIP == tsIP {
				return true
			}
		}
	}
	return false
}

func evaluateGuestAccess(cg domain.CorrelatedGuest, pol *domain.PolicyDocument) []domain.UserAccessSummary {
	var summaries []domain.UserAccessSummary
	seen := map[string]struct{}{}

	for _, rule := range pol.Rules {
		via := matchRuleTarget(rule.Destinations, cg)
		if via == "" {
			continue
		}
		for _, src := range rule.Sources {
			key := src + "|" + via + "|" + strings.Join(rule.Ports, ",")
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			summaries = append(summaries, domain.UserAccessSummary{
				Principal: src,
				Ports:     rule.Ports,
				Via:       via,
				Allowed:   true,
			})
		}
	}
	return summaries
}

func matchRuleTarget(dsts []string, cg domain.CorrelatedGuest) string {
	for _, d := range dsts {
		if d == "*" {
			return "wildcard (*)"
		}
		if cg.TailscalePeer != nil {
			for _, tag := range cg.TailscalePeer.Tags {
				if strings.EqualFold(d, tag) {
					return tag
				}
			}
			for _, ip := range cg.TailscalePeer.TailscaleIPs {
				if d == ip {
					return "TS IP " + ip
				}
			}
		}
		for _, lanIP := range cg.Guest.LANIPs {
			if d == lanIP {
				return "LAN " + lanIP
			}
			if pfx, err := netip.ParsePrefix(d); err == nil {
				if addr, err := netip.ParseAddr(lanIP); err == nil && pfx.Contains(addr) {
					if pfx.IsSingleIP() {
						return "Host " + d
					}
					return "Subnet " + d
				}
			}
		}
	}
	return ""
}
