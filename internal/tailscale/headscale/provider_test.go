package headscale

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/whoamijas0n/lazyscale/internal/config"
	"github.com/whoamijas0n/lazyscale/internal/domain"
)

func TestHeadscaleProviderRoundtrip(t *testing.T) {
	savedPolicy := ""
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/node", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer hs-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"nodes":[{"id":"1","name":"pve-gw","givenName":"pve-gw","ipAddresses":["100.64.0.1"],"availableRoutes":["192.168.1.0/24"],"approvedRoutes":[]}]}`))
	})
	mux.HandleFunc("/api/v1/policy", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"policy":"// headscale acl\n{\"acls\":[]}","updatedAt":"2026-12-19T22:00:00Z"}`))
		case http.MethodPut:
			buf := make([]byte, 1024)
			n, _ := r.Body.Read(buf)
			savedPolicy = string(buf[:n])
			_, _ = w.Write([]byte(`{"policy":"ok"}`))
		}
	})
	mux.HandleFunc("/api/v1/preauthkey", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"preAuthKey":{"id":"9","key":"hskey-test-123"}}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := New(config.ControlPlaneConfig{
		HeadscaleURL: srv.URL,
		HeadscaleKey: "hs-secret",
	})

	devs, err := p.ListDevices(context.Background())
	if err != nil || len(devs) != 1 || devs[0].Hostname != "pve-gw" {
		t.Fatalf("unexpected headscale nodes: %+v err=%v", devs, err)
	}
	pol, err := p.GetPolicy(context.Background())
	if err != nil || !strings.Contains(pol.RawHuJSON, "// headscale acl") {
		t.Fatalf("unexpected headscale policy: %+v err=%v", pol, err)
	}
	if err := p.SetPolicy(context.Background(), pol.RawHuJSON, pol.ETag); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	if !strings.Contains(savedPolicy, "headscale acl") {
		t.Fatalf("expected policy body sent to PUT /api/v1/policy, got %q", savedPolicy)
	}
	k, err := p.CreateAuthKey(context.Background(), domain.AuthKeyRequest{Tags: []string{"tag:pve-ct-103"}})
	if err != nil || k.Key != "hskey-test-123" {
		t.Fatalf("CreateAuthKey: %+v err=%v", k, err)
	}
}
