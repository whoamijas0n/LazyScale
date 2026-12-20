package pveapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/whoamijas0n/lazyscale/internal/config"
	"github.com/whoamijas0n/lazyscale/internal/domain"
)

func TestProxmoxParsers(t *testing.T) {
	pctOut := `VMID       Status     Lock         Name
101        running                 checkpoint-db
103        running                 tailscale-gateway
104        stopped                 CT104
`
	lxcs := ParsePctList(pctOut, "pve")
	if len(lxcs) != 3 {
		t.Fatalf("expected 3 lxcs, got %d", len(lxcs))
	}
	if lxcs[1].VMID != 103 || lxcs[1].Name != "tailscale-gateway" || lxcs[1].Status != "running" {
		t.Fatalf("unexpected lxc[1]: %+v", lxcs[1])
	}

	qmOut := `      VMID NAME                 STATUS     MEM(MB)    BOOTDISK(GB) PID
       201 postgres-vm          running    4096              32.00 18422
`
	vms := ParseQmList(qmOut, "pve")
	if len(vms) != 1 || vms[0].VMID != 201 || vms[0].Name != "postgres-vm" {
		t.Fatalf("unexpected vms: %+v", vms)
	}

	conf := `arch: amd64
cores: 2
hostname: tailscale-gateway
net0: name=eth0,bridge=vmbr0,gw=192.168.1.1,hwaddr=BC:24:11:AA:BB:CC,ip=192.168.1.103/24,type=veth
unprivileged: 1
lxc.cgroup2.devices.allow: c 10:200 rwm
lxc.mount.entry: /dev/net/tun dev/net/tun none bind,create=file
`
	g := lxcs[1]
	EnrichGuestFromLXCConf(&g, conf)
	if !g.Unprivileged || !g.HasTUN || g.PrimaryLANIP() != "192.168.1.103" || len(g.Bridges) != 1 || g.Bridges[0] != "vmbr0" {
		t.Fatalf("unexpected enriched LXC: %+v", g)
	}

	bridges := ParseBridgeAddrs(`4: vmbr0    inet 192.168.1.76/24 scope global vmbr0\       valid_lft forever
2: eno1    inet 10.0.0.2/24 scope global eno1`)
	if len(bridges) != 1 || bridges[0].Name != "vmbr0" || bridges[0].CIDR != "192.168.1.0/24" || bridges[0].Address != "192.168.1.76" {
		t.Fatalf("unexpected bridges: %+v", bridges)
	}

	ga := []byte(`{"result":[{"name":"lo","ip-addresses":[{"ip-address":"127.0.0.1","ip-address-type":"ipv4"}]},{"name":"ens18","ip-addresses":[{"ip-address":"192.168.1.50","ip-address-type":"ipv4"}]}]}`)
	ips := ParseGuestAgentIPs(ga)
	if len(ips) != 1 || ips[0] != "192.168.1.50" {
		t.Fatalf("unexpected guest agent IPs: %+v", ips)
	}

	phys := PickPhysicalNIC("veth101i0\nveth103i0\nfwpr102p0\nenp3s0\ntap201i0\n")
	if phys != "enp3s0" {
		t.Fatalf("expected physical NIC enp3s0, got %q", phys)
	}
}

func TestProxmoxRESTAPIClient(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api2/json/nodes", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken=root@pam!lazy=sec" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"node":"pve","status":"online","cpu":0.12,"maxcpu":4,"mem":2048,"maxmem":8192}]}`))
	})
	mux.HandleFunc("/api2/json/nodes/pve/lxc", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"vmid":103,"name":"tailscale-gateway","status":"running"}]}`))
	})
	mux.HandleFunc("/api2/json/nodes/pve/lxc/103/config", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"unprivileged":1,"net0":"name=eth0,bridge=vmbr0,ip=192.168.1.103/24"}}`))
	})
	mux.HandleFunc("/api2/json/nodes/pve/qemu", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	})

	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	cfg := config.ProxmoxConfig{
		APIURL:         srv.URL,
		APITokenID:     "root@pam!lazy",
		APITokenSecret: "sec",
		InsecureTLS:    true,
	}
	p := New(cfg, nil)
	guests, err := p.ListGuests(context.Background())
	if err != nil {
		t.Fatalf("ListGuests API failed: %v", err)
	}
	if len(guests) != 1 || guests[0].VMID != 103 || guests[0].Type != domain.GuestLXC || guests[0].PrimaryLANIP() != "192.168.1.103" {
		t.Fatalf("unexpected API guests: %+v", guests)
	}
}
