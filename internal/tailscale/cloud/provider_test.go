package cloud

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudProviderDevicesAndPolicy(t *testing.T) {
	var pushedETag string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/tailnet/-/devices", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"devices":[{"nodeId":"n103","hostname":"tailscale-gateway","addresses":["100.119.149.66"],"authorized":true,"AdvertisedRoutes":["192.168.1.0/24"],"enabledRoutes":["192.168.1.0/24"]}]}`))
	})
	mux.HandleFunc("/api/v2/tailnet/-/acl", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/hujson")
			w.Header().Set("ETag", `"etag-cloud-1"`)
			_, _ = w.Write([]byte(`// cloud policy` + "\n" + `{"grants": []}`))
		case http.MethodPost:
			pushedETag = r.Header.Get("If-Match")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"grants": []}`))
		}
	})
	mux.HandleFunc("/api/v2/tailnet/-/acl/validate", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	p, err := NewWithBaseURL(srv.URL, "tskey-api-test", "-")
	if err != nil {
		t.Fatalf("NewWithBaseURL: %v", err)
	}

	devs, err := p.ListDevices(context.Background())
	if err != nil || len(devs) != 1 || devs[0].Hostname != "tailscale-gateway" {
		t.Fatalf("unexpected devices: %+v err=%v", devs, err)
	}

	pol, err := p.GetPolicy(context.Background())
	if err != nil {
		t.Fatalf("GetPolicy: %v", err)
	}
	if !strings.Contains(pol.RawHuJSON, "// cloud policy") {
		t.Fatalf("expected raw HuJSON with comment, got %q", pol.RawHuJSON)
	}
	if err := p.ValidatePolicy(context.Background(), pol.RawHuJSON); err != nil {
		t.Fatalf("ValidatePolicy: %v", err)
	}
	if err := p.SetPolicy(context.Background(), pol.RawHuJSON, pol.ETag); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	if pushedETag == "" {
		t.Fatalf("expected If-Match ETag header on policy push")
	}
}
