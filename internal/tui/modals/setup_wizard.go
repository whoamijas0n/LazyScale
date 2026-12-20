package modals

import (
	"fmt"

	"charm.land/huh/v2"
	"github.com/whoamijas0n/lazyscale/internal/config"
)

// RunConfigWizard runs an interactive accessible Huh v2 wizard to configure
// Proxmox VE (local or remote from Admin LXC) and Control Plane (Tailscale Cloud / Headscale).
func RunConfigWizard(cfg config.Config) (config.Config, error) {
	cpChoice := cfg.ControlPlane.Provider
	if cpChoice == "" {
		cpChoice = "tailscale"
	}

	form1 := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Control Plane Provider").
				Description("Choose where your tailnet ACLs/Grants and devices are managed").
				Options(
					huh.NewOption("Tailscale Cloud (OAuth2 / API v2)", "tailscale"),
					huh.NewOption("Headscale (Self-hosted REST API)", "headscale"),
					huh.NewOption("Local only (skip control plane API for now)", "auto"),
				).
				Value(&cpChoice),

			huh.NewSelect[string]().
				Title("Proxmox VE Integration Mode").
				Description("Auto-detects local host or connects via SSH/API from an Admin LXC").
				Options(
					huh.NewOption("Auto-detect (local PVE host or configured SSH/API)", "auto"),
					huh.NewOption("Remote PVE Host (from Admin LXC / workstation)", "remote"),
					huh.NewOption("Local PVE Host (running directly on hypervisor)", "local"),
				).
				Value(&cfg.Proxmox.Mode),

			huh.NewInput().
				Title("Proxmox SSH Host (optional for remote/Admin LXC)").
				Placeholder("root@192.168.1.76").
				Value(&cfg.Proxmox.SSHHost),

			huh.NewInput().
				Title("Proxmox REST API URL (optional)").
				Placeholder("https://192.168.1.76:8006").
				Value(&cfg.Proxmox.APIURL),
		),
	)
	if err := form1.Run(); err != nil {
		return cfg, fmt.Errorf("wizard cancelled: %w", err)
	}
	cfg.ControlPlane.Provider = cpChoice

	switch cpChoice {
	case "tailscale":
		authMethod := "oauth"
		if cfg.ControlPlane.APIKey != "" && cfg.ControlPlane.ClientID == "" {
			authMethod = "apikey"
		}
		formTSMethod := huh.NewForm(
			huh.NewGroup(
				huh.NewSelect[string]().
					Title("Tailscale Cloud Authentication Method").
					Description("OAuth2 never expires (Settings → Trust credentials → OAuth). API Key is fastest to test (Settings → Keys → API access tokens, up to 90d).").
					Options(
						huh.NewOption("OAuth2 Client (recommended — never expires)", "oauth"),
						huh.NewOption("Personal API Key (tskey-api-... — fastest to test)", "apikey"),
					).
					Value(&authMethod),
				huh.NewInput().
					Title("Tailscale Tailnet (leave '-' for default)").
					Placeholder("-").
					Value(&cfg.ControlPlane.Tailnet),
			),
		)
		if err := formTSMethod.Run(); err != nil {
			return cfg, fmt.Errorf("tailscale config cancelled: %w", err)
		}

		if authMethod == "apikey" {
			cfg.ControlPlane.ClientID = ""
			cfg.ControlPlane.ClientSecret = ""
			formKey := huh.NewForm(
				huh.NewGroup(
					huh.NewInput().
						Title("Tailscale API Access Token").
						Description("Create in Admin Console → Settings → Keys → API access tokens (starts with tskey-api-)").
						Placeholder("tskey-api-...").
						EchoMode(huh.EchoModePassword).
						Value(&cfg.ControlPlane.APIKey),
				),
			)
			if err := formKey.Run(); err != nil {
				return cfg, fmt.Errorf("tailscale api key cancelled: %w", err)
			}
		} else {
			cfg.ControlPlane.APIKey = ""
			formTS := huh.NewForm(
				huh.NewGroup(
					huh.NewInput().
						Title("OAuth Client ID").
						Description("Admin Console → Settings → Trust credentials → OAuth. Minimal scopes: policy_file (R/W), devices:core (R), devices:routes (R/W), users (R).").
						Value(&cfg.ControlPlane.ClientID),
					huh.NewInput().
						Title("OAuth Client Secret").
						Placeholder("tskey-client-...").
						EchoMode(huh.EchoModePassword).
						Value(&cfg.ControlPlane.ClientSecret),
				),
			)
			if err := formTS.Run(); err != nil {
				return cfg, fmt.Errorf("tailscale config cancelled: %w", err)
			}
		}
	case "headscale":
		formHS := huh.NewForm(
			huh.NewGroup(
				huh.NewInput().
					Title("Headscale Server URL").
					Placeholder("https://hs.example.com").
					Value(&cfg.ControlPlane.HeadscaleURL),
				huh.NewInput().
					Title("Headscale API Key").
					EchoMode(huh.EchoModePassword).
					Value(&cfg.ControlPlane.HeadscaleKey),
			),
		)
		if err := formHS.Run(); err != nil {
			return cfg, fmt.Errorf("headscale config cancelled: %w", err)
		}
	}

	return cfg, nil
}
