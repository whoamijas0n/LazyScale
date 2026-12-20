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
		formTS := huh.NewForm(
			huh.NewGroup(
				huh.NewInput().
					Title("Tailscale Tailnet (leave '-' for default)").
					Placeholder("-").
					Value(&cfg.ControlPlane.Tailnet),
				huh.NewInput().
					Title("OAuth Client ID (recommended; or leave empty to use env vars)").
					Value(&cfg.ControlPlane.ClientID),
				huh.NewInput().
					Title("OAuth Client Secret").
					EchoMode(huh.EchoModePassword).
					Value(&cfg.ControlPlane.ClientSecret),
			),
		)
		if err := formTS.Run(); err != nil {
			return cfg, fmt.Errorf("tailscale config cancelled: %w", err)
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
