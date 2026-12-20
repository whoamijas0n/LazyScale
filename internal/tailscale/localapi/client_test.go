package localapi

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

func TestLocalAPIUnixSocketStatusAndWhoIs(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "tailscaled.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/localapi/v0/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"Version": "1.92.0",
			"BackendState": "Running",
			"MagicDNSSuffix": "tail1234.ts.net",
			"CurrentTailnet": {"Name": "whoamijas0n.ts.net"},
			"Self": {
				"ID": "nSelf",
				"HostName": "ts-lxc",
				"DNSName": "ts-lxc.tail1234.ts.net.",
				"OS": "linux",
				"UserID": 10,
				"TailscaleIPs": ["100.64.0.103"],
				"PrimaryRoutes": ["192.168.1.0/24"],
				"Online": true
			},
			"Peer": {
				"pk1": {
					"ID": "nPeer1",
					"HostName": "workstation",
					"DNSName": "workstation.tail1234.ts.net.",
					"OS": "linux",
					"UserID": 10,
					"TailscaleIPs": ["100.64.0.21"],
					"CurAddr": "192.168.1.44:41641",
					"Relay": "mad",
					"Online": true,
					"Active": true,
					"RxBytes": 1024,
					"TxBytes": 2048
				}
			},
			"User": {
				"10": {"ID": 10, "LoginName": "jason@example.com", "DisplayName": "Jason"}
			}
		}`))
	})
	mux.HandleFunc("/localapi/v0/prefs", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"RouteAll": true, "RunSSH": true, "AdvertiseRoutes": ["192.168.1.0/24"]}`))
	})
	mux.HandleFunc("/localapi/v0/serve-config", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Web": {"ts-lxc.tail1234.ts.net:443": {"Handlers": {"/": {"Proxy": "https+insecure://192.168.1.76:8006"}}}}}`))
	})
	mux.HandleFunc("/localapi/v0/whois", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Node": {"ComputedName": "workstation", "Name": "workstation.tail1234.ts.net."}, "UserProfile": {"LoginName": "jason@example.com", "DisplayName": "Jason"}}`))
	})

	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	c := New(sock)
	st, err := c.Status(context.Background())
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if st.Self.HostName != "ts-lxc" || !st.AcceptRoutes || !st.RunSSH {
		t.Fatalf("unexpected status: %+v", st)
	}
	if len(st.Peers) != 1 || st.Peers[0].UserLogin != "jason@example.com" || st.Peers[0].DirectAddr != "192.168.1.44:41641" {
		t.Fatalf("unexpected peers: %+v", st.Peers)
	}
	if len(st.Serve.Entries) != 1 || st.Serve.Entries[0].Target != "https+insecure://192.168.1.76:8006" {
		t.Fatalf("unexpected serve config: %+v", st.Serve)
	}

	wi, err := c.WhoIs(context.Background(), "100.64.0.21:54321")
	if err != nil || wi.UserProfile.LoginName != "jason@example.com" {
		t.Fatalf("unexpected whois: %+v err=%v", wi, err)
	}
}

func TestParseProcNetTCP(t *testing.T) {
	// 100.64.0.103 -> hex bytes 64 40 00 67 -> little endian: 67004064
	// 100.64.0.21  -> hex bytes 64 40 00 15 -> little endian: 15004064
	// 192.168.1.50 -> hex bytes C0 A8 01 32 -> little endian: 3201A8C0 (non-tailscale, should be ignored)
	sample := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 67004064:0016 15004064:C350 01 00000000:00000000 00:00000000 00000000     0        0 12345
   1: 67004064:0016 3201A8C0:C351 01 00000000:00000000 00:00000000 00000000     0        0 12346
   2: 67004064:0016 15004064:C352 0A 00000000:00000000 00:00000000 00000000     0        0 12347
`
	conns := ParseProcNetTCP(sample, false)
	if len(conns) != 1 {
		t.Fatalf("expected 1 Tailscale ESTABLISHED conn, got %d (%+v)", len(conns), conns)
	}
	if conns[0].RemoteIP != "100.64.0.21" || conns[0].LocalPort != 22 || conns[0].RemotePort != 50000 {
		t.Fatalf("unexpected parsed conn: %+v", conns[0])
	}
}

func TestParsePingAndNetCheck(t *testing.T) {
	pingRaw := `pong from laptop-arch (100.64.0.21) via DERP(mad) in 34.5ms
pong from laptop-arch (100.64.0.21) via 192.168.1.44:41641 in 1.2ms`
	res := ParsePingOutput("laptop-arch", pingRaw)
	if len(res) != 2 {
		t.Fatalf("expected 2 ping samples, got %d", len(res))
	}
	if !res[0].ViaDERP || res[0].DERPRegion != "mad" || res[0].LatencyMs != 34.5 {
		t.Fatalf("unexpected DERP ping: %+v", res[0])
	}
	if res[1].ViaDERP || res[1].Endpoint != "192.168.1.44:41641" || res[1].LatencyMs != 1.2 {
		t.Fatalf("unexpected direct ping: %+v", res[1])
	}

	nc := ParseNetCheckText(`
Report:
	* UDP: true
	* IPv4: yes, 198.51.100.1:41641
	* IPv6: no
	* Nearest DERP: Madrid
	* DERP latency:
		- Madrid: 14.2ms
		- Frankfurt: 29.1ms
`)
	if !nc.UDP || !nc.IPv4 || nc.PreferredDERP != "Madrid" || nc.RegionLatency["Madrid"] != 14.2 {
		t.Fatalf("unexpected netcheck text parse: %+v", nc)
	}
}
