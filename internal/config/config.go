package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config holds all runtime configuration for LazyScale.
type Config struct {
	Theme          string                   `yaml:"theme"`
	ASCII          bool                     `yaml:"ascii"`
	NoColor        bool                     `yaml:"no_color"`
	RefreshSeconds int                      `yaml:"refresh_seconds"`
	BackupDir      string                   `yaml:"backup_dir"`
	ActiveProfile  string                   `yaml:"active_profile,omitempty"`
	Tailscale      TailscaleConfig          `yaml:"tailscale"`
	ControlPlane   ControlPlaneConfig       `yaml:"control_plane"`
	Proxmox        ProxmoxConfig            `yaml:"proxmox"`
	Profiles       map[string]ProfileConfig `yaml:"profiles,omitempty"`
}

// ProfileConfig allows defining multiple Proxmox hosts or Tailnets (Cloud / Headscale).
type ProfileConfig struct {
	Tailscale    *TailscaleConfig    `yaml:"tailscale,omitempty"`
	ControlPlane *ControlPlaneConfig `yaml:"control_plane,omitempty"`
	Proxmox      *ProxmoxConfig      `yaml:"proxmox,omitempty"`
}

// TailscaleConfig configures local tailscaled access.
type TailscaleConfig struct {
	SocketPath string `yaml:"socket_path"`
	SSHUser    string `yaml:"ssh_user"`
}

// ControlPlaneConfig configures Tailscale Cloud or Headscale access.
type ControlPlaneConfig struct {
	Provider     string `yaml:"provider"` // "tailscale", "headscale", or "auto"
	Tailnet      string `yaml:"tailnet"`
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	APIKey       string `yaml:"api_key"`
	HeadscaleURL string `yaml:"headscale_url"`
	HeadscaleKey string `yaml:"headscale_key"`
}

// ProxmoxConfig configures local or remote Proxmox VE access.
type ProxmoxConfig struct {
	Enabled         *bool  `yaml:"enabled,omitempty"` // nil = auto-detect
	Mode            string `yaml:"mode"`              // "auto", "local", "remote"
	APIURL          string `yaml:"api_url"`           // e.g. https://192.168.1.76:8006
	APITokenID      string `yaml:"api_token_id"`      // user@pam!tokenid
	APITokenSecret  string `yaml:"api_token_secret"`
	InsecureTLS     bool   `yaml:"insecure_tls"`
	SSHHost         string `yaml:"ssh_host"` // e.g. root@192.168.1.76
	SSHPort         int    `yaml:"ssh_port"`
	SSHIdentityFile string `yaml:"ssh_identity_file"`
	DefaultNode     string `yaml:"default_node"`
}

// DefaultConfig returns safe defaults suitable for any Linux machine.
func DefaultConfig() Config {
	return Config{
		Theme:          "auto",
		RefreshSeconds: 5,
		BackupDir:      DefaultBackupDir(),
		Tailscale: TailscaleConfig{
			SocketPath: "",
			SSHUser:    "",
		},
		ControlPlane: ControlPlaneConfig{
			Provider: "auto",
			Tailnet:  "-",
		},
		Proxmox: ProxmoxConfig{
			Mode:        "auto",
			SSHPort:     22,
			InsecureTLS: true,
		},
	}
}

// DefaultConfigPath returns ~/.config/lazyscale/config.yaml.
func DefaultConfigPath() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "lazyscale", "config.yaml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "config.yaml"
	}
	return filepath.Join(home, ".config", "lazyscale", "config.yaml")
}

// DefaultBackupDir returns ~/.local/state/lazyscale/backups.
func DefaultBackupDir() string {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "lazyscale", "backups")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "lazyscale-backups")
	}
	return filepath.Join(home, ".local", "state", "lazyscale", "backups")
}

// Load reads config from path (missing file is non-fatal) and overlays environment variables.
func Load(path string) (Config, error) {
	cfg := DefaultConfig()
	if path == "" {
		path = DefaultConfigPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return cfg, fmt.Errorf("read config %s: %w", path, err)
		}
	} else {
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return cfg, fmt.Errorf("parse config %s: %w", path, err)
		}
	}
	if cfg.ActiveProfile != "" {
		_ = cfg.ApplyProfile(cfg.ActiveProfile)
	}
	applyEnv(&cfg)
	normalize(&cfg)
	return cfg, nil
}

// ApplyProfile overlays a named multi-cluster/tailnet profile onto the active config.
func (c *Config) ApplyProfile(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	prof, ok := c.Profiles[name]
	if !ok {
		return fmt.Errorf("profile %q not found in config", name)
	}
	c.ActiveProfile = name
	if prof.Tailscale != nil {
		if prof.Tailscale.SocketPath != "" {
			c.Tailscale.SocketPath = prof.Tailscale.SocketPath
		}
		if prof.Tailscale.SSHUser != "" {
			c.Tailscale.SSHUser = prof.Tailscale.SSHUser
		}
	}
	if prof.ControlPlane != nil {
		cp := *prof.ControlPlane
		if cp.Provider != "" {
			c.ControlPlane.Provider = cp.Provider
		}
		if cp.Tailnet != "" {
			c.ControlPlane.Tailnet = cp.Tailnet
		}
		if cp.ClientID != "" {
			c.ControlPlane.ClientID = cp.ClientID
		}
		if cp.ClientSecret != "" {
			c.ControlPlane.ClientSecret = cp.ClientSecret
		}
		if cp.APIKey != "" {
			c.ControlPlane.APIKey = cp.APIKey
		}
		if cp.HeadscaleURL != "" {
			c.ControlPlane.HeadscaleURL = cp.HeadscaleURL
		}
		if cp.HeadscaleKey != "" {
			c.ControlPlane.HeadscaleKey = cp.HeadscaleKey
		}
	}
	if prof.Proxmox != nil {
		p := *prof.Proxmox
		if p.Enabled != nil {
			c.Proxmox.Enabled = p.Enabled
		}
		if p.Mode != "" {
			c.Proxmox.Mode = p.Mode
		}
		if p.APIURL != "" {
			c.Proxmox.APIURL = p.APIURL
		}
		if p.APITokenID != "" {
			c.Proxmox.APITokenID = p.APITokenID
		}
		if p.APITokenSecret != "" {
			c.Proxmox.APITokenSecret = p.APITokenSecret
		}
		if p.SSHHost != "" {
			c.Proxmox.SSHHost = p.SSHHost
		}
		if p.SSHPort > 0 {
			c.Proxmox.SSHPort = p.SSHPort
		}
		if p.SSHIdentityFile != "" {
			c.Proxmox.SSHIdentityFile = p.SSHIdentityFile
		}
		if p.DefaultNode != "" {
			c.Proxmox.DefaultNode = p.DefaultNode
		}
	}
	normalize(c)
	return nil
}

// Save writes configuration to path using restrictive 0700/0600 permissions.
func Save(path string, cfg Config) error {
	if path == "" {
		path = DefaultConfigPath()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// RefreshInterval returns a bounded polling interval.
func (c Config) RefreshInterval() time.Duration {
	if c.RefreshSeconds < 2 {
		return 2 * time.Second
	}
	if c.RefreshSeconds > 300 {
		return 300 * time.Second
	}
	return time.Duration(c.RefreshSeconds) * time.Second
}

// HasTailscaleCloudCreds reports whether OAuth2 or API key credentials are available.
func (c ControlPlaneConfig) HasTailscaleCloudCreds() bool {
	return (c.ClientID != "" && c.ClientSecret != "") || c.APIKey != ""
}

// HasHeadscaleCreds reports whether Headscale URL and API key are configured.
func (c ControlPlaneConfig) HasHeadscaleCreds() bool {
	return c.HeadscaleURL != "" && c.HeadscaleKey != ""
}

func applyEnv(cfg *Config) {
	if v := os.Getenv("LAZYSCALE_PROFILE"); v != "" {
		_ = cfg.ApplyProfile(v)
	}
	if v := os.Getenv("NO_COLOR"); v != "" {
		cfg.NoColor = true
	}
	if v := os.Getenv("LAZYSCALE_THEME"); v != "" {
		cfg.Theme = v
	}
	if v := os.Getenv("LAZYSCALE_TS_SOCKET"); v != "" {
		cfg.Tailscale.SocketPath = v
	}
	if v := os.Getenv("LAZYSCALE_CONTROL_PLANE"); v != "" {
		cfg.ControlPlane.Provider = v
	}
	if v := os.Getenv("LAZYSCALE_TS_TAILNET"); v != "" {
		cfg.ControlPlane.Tailnet = v
	}
	if v := os.Getenv("LAZYSCALE_TS_CLIENT_ID"); v != "" {
		cfg.ControlPlane.ClientID = v
	}
	if v := os.Getenv("LAZYSCALE_TS_CLIENT_SECRET"); v != "" {
		cfg.ControlPlane.ClientSecret = v
	}
	if v := os.Getenv("LAZYSCALE_TS_API_KEY"); v != "" {
		cfg.ControlPlane.APIKey = v
	}
	if v := os.Getenv("LAZYSCALE_HEADSCALE_URL"); v != "" {
		cfg.ControlPlane.HeadscaleURL = v
	}
	if v := os.Getenv("LAZYSCALE_HEADSCALE_KEY"); v != "" {
		cfg.ControlPlane.HeadscaleKey = v
	}
	if v := os.Getenv("LAZYSCALE_PVE_URL"); v != "" {
		cfg.Proxmox.APIURL = v
	}
	if v := os.Getenv("LAZYSCALE_PVE_TOKEN"); v != "" {
		if id, sec, ok := strings.Cut(v, "="); ok {
			cfg.Proxmox.APITokenID = strings.TrimSpace(id)
			cfg.Proxmox.APITokenSecret = strings.TrimSpace(sec)
		}
	}
	if v := os.Getenv("LAZYSCALE_PVE_SSH_HOST"); v != "" {
		cfg.Proxmox.SSHHost = v
	}
	if v := os.Getenv("LAZYSCALE_PVE_HOST"); v != "" {
		// Convenience shorthand: sets SSH host (root@<host> if no user) and API URL if unset.
		if cfg.Proxmox.SSHHost == "" {
			if strings.Contains(v, "@") {
				cfg.Proxmox.SSHHost = v
			} else {
				cfg.Proxmox.SSHHost = "root@" + v
			}
		}
		if cfg.Proxmox.APIURL == "" {
			hostOnly := v
			if _, after, ok := strings.Cut(v, "@"); ok {
				hostOnly = after
			}
			cfg.Proxmox.APIURL = "https://" + hostOnly + ":8006"
		}
	}
}

func normalize(cfg *Config) {
	if cfg.Theme == "" {
		cfg.Theme = "auto"
	}
	if cfg.RefreshSeconds <= 0 {
		cfg.RefreshSeconds = 5
	}
	if cfg.BackupDir == "" {
		cfg.BackupDir = DefaultBackupDir()
	}
	if cfg.ControlPlane.Provider == "" {
		cfg.ControlPlane.Provider = "auto"
	}
	if cfg.ControlPlane.Tailnet == "" {
		cfg.ControlPlane.Tailnet = "-"
	}
	if cfg.Proxmox.Mode == "" {
		cfg.Proxmox.Mode = "auto"
	}
	if cfg.Proxmox.SSHPort <= 0 {
		cfg.Proxmox.SSHPort = 22
	}
}
