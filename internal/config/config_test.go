package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadAndEnvOverlay(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")

	orig := DefaultConfig()
	orig.Theme = "dark"
	orig.Proxmox.SSHHost = "root@192.168.1.76"
	if err := Save(cfgPath, orig); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", perm)
	}

	t.Setenv("NO_COLOR", "1")
	t.Setenv("LAZYSCALE_PVE_TOKEN", "root@pam!lazy=secret-uuid")
	t.Setenv("LAZYSCALE_TS_CLIENT_ID", "cid-123")
	t.Setenv("LAZYSCALE_TS_CLIENT_SECRET", "csec-456")

	loaded, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if !loaded.NoColor {
		t.Fatalf("expected NoColor=true from NO_COLOR env")
	}
	if loaded.Proxmox.APITokenID != "root@pam!lazy" || loaded.Proxmox.APITokenSecret != "secret-uuid" {
		t.Fatalf("unexpected PVE token parse: id=%q sec=%q", loaded.Proxmox.APITokenID, loaded.Proxmox.APITokenSecret)
	}
	if !loaded.ControlPlane.HasTailscaleCloudCreds() {
		t.Fatalf("expected Tailscale Cloud credentials detected")
	}
}

func TestMultiProfileOverlay(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Profiles = map[string]ProfileConfig{
		"headscale-lab": {
			ControlPlane: &ControlPlaneConfig{
				Provider:     "headscale",
				HeadscaleURL: "https://hs.local",
				HeadscaleKey: "hs-key-123",
			},
			Proxmox: &ProxmoxConfig{
				Mode:    "remote",
				SSHHost: "root@192.168.1.76",
			},
		},
	}
	if err := cfg.ApplyProfile("headscale-lab"); err != nil {
		t.Fatalf("ApplyProfile failed: %v", err)
	}
	if cfg.ActiveProfile != "headscale-lab" || cfg.ControlPlane.Provider != "headscale" || cfg.Proxmox.SSHHost != "root@192.168.1.76" {
		t.Fatalf("unexpected profile overlay: %+v", cfg)
	}
	if err := cfg.ApplyProfile("nonexistent"); err == nil {
		t.Fatalf("expected error for unknown profile")
	}
}
