package cloud

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	ts "tailscale.com/client/tailscale/v2"

	"github.com/whoamijas0n/lazyscale/internal/config"
	"github.com/whoamijas0n/lazyscale/internal/domain"
)

// Provider implements domain.ControlPlaneProvider against Tailscale Cloud API v2.
type Provider struct {
	client     *ts.Client
	configured bool
}

// New creates a Tailscale Cloud ControlPlaneProvider using OAuth2 (preferred) or an API key.
func New(cfg config.ControlPlaneConfig) *Provider {
	if !cfg.HasTailscaleCloudCreds() {
		return &Provider{configured: false}
	}
	c := &ts.Client{
		Tailnet:   cfg.Tailnet,
		UserAgent: "lazyscale/0.1",
		HTTP:      &http.Client{Timeout: 20 * time.Second},
	}
	if cfg.ClientID != "" && cfg.ClientSecret != "" {
		c.Auth = &ts.OAuth{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
		}
	} else {
		c.APIKey = cfg.APIKey
	}
	return &Provider{client: c, configured: true}
}

// NewWithBaseURL builds a provider pointing to a custom base URL (primarily for unit tests).
func NewWithBaseURL(baseURL, apiKey, tailnet string) (*Provider, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	c := &ts.Client{
		BaseURL: u,
		APIKey:  apiKey,
		Tailnet: tailnet,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
	return &Provider{client: c, configured: true}, nil
}

func (p *Provider) Name() string     { return "Tailscale Cloud" }
func (p *Provider) Configured() bool { return p.configured && p.client != nil }

func (p *Provider) ListDevices(ctx context.Context) ([]domain.ControlPlaneDevice, error) {
	if !p.Configured() {
		return nil, fmt.Errorf("tailscale cloud not configured")
	}
	devs, err := p.client.Devices().ListWithAllFields(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tailscale devices: %w", err)
	}
	out := make([]domain.ControlPlaneDevice, 0, len(devs))
	for _, d := range devs {
		id := d.NodeID
		if id == "" {
			id = d.ID
		}
		var lastSeen time.Time
		if d.LastSeen != nil {
			lastSeen = d.LastSeen.Time
		}
		out = append(out, domain.ControlPlaneDevice{
			ID:                id,
			Name:              d.Name,
			Hostname:          d.Hostname,
			Addresses:         d.Addresses,
			Tags:              d.Tags,
			Authorized:        d.Authorized,
			KeyExpiryDisabled: d.KeyExpiryDisabled,
			AdvertisedRoutes:  d.AdvertisedRoutes,
			EnabledRoutes:     d.EnabledRoutes,
			User:              d.User,
			OS:                d.OS,
			LastSeen:          lastSeen,
		})
	}
	return out, nil
}

func (p *Provider) ListUsers(ctx context.Context) ([]domain.ControlPlaneUser, error) {
	if !p.Configured() {
		return nil, fmt.Errorf("tailscale cloud not configured")
	}
	users, err := p.client.Users().List(ctx, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("list tailscale users: %w", err)
	}
	out := make([]domain.ControlPlaneUser, 0, len(users))
	for _, u := range users {
		out = append(out, domain.ControlPlaneUser{
			ID:          u.ID,
			LoginName:   u.LoginName,
			DisplayName: u.DisplayName,
			Role:        string(u.Role),
			Type:        string(u.Type),
			Status:      string(u.Status),
		})
	}
	return out, nil
}

func (p *Provider) ApproveRoutes(ctx context.Context, deviceID string, routes []string) error {
	if !p.Configured() {
		return fmt.Errorf("tailscale cloud not configured")
	}
	for _, r := range routes {
		if err := domain.ValidateCIDR(r); err != nil {
			return err
		}
	}
	return p.client.Devices().SetSubnetRoutes(ctx, deviceID, routes)
}

func (p *Provider) SetDeviceTags(ctx context.Context, deviceID string, tags []string) error {
	if !p.Configured() {
		return fmt.Errorf("tailscale cloud not configured")
	}
	for _, t := range tags {
		if err := domain.ValidateTag(t); err != nil {
			return err
		}
	}
	return p.client.Devices().SetTags(ctx, deviceID, tags)
}

func (p *Provider) SetKeyExpiryDisabled(ctx context.Context, deviceID string, disabled bool) error {
	if !p.Configured() {
		return fmt.Errorf("tailscale cloud not configured")
	}
	return p.client.Devices().SetKey(ctx, deviceID, ts.DeviceKey{KeyExpiryDisabled: disabled})
}

func (p *Provider) AuthorizeDevice(ctx context.Context, deviceID string) error {
	if !p.Configured() {
		return fmt.Errorf("tailscale cloud not configured")
	}
	return p.client.Devices().SetAuthorized(ctx, deviceID, true)
}

func (p *Provider) DeleteDevice(ctx context.Context, deviceID string) error {
	if !p.Configured() {
		return fmt.Errorf("tailscale cloud not configured")
	}
	return p.client.Devices().Delete(ctx, deviceID)
}

func (p *Provider) CreateAuthKey(ctx context.Context, req domain.AuthKeyRequest) (*domain.AuthKeyResult, error) {
	if !p.Configured() {
		return nil, fmt.Errorf("tailscale cloud not configured")
	}
	for _, t := range req.Tags {
		if err := domain.ValidateTag(t); err != nil {
			return nil, err
		}
	}
	var caps ts.KeyCapabilities
	caps.Devices.Create.Reusable = req.Reusable
	caps.Devices.Create.Ephemeral = req.Ephemeral
	caps.Devices.Create.Preauthorized = req.Preauthorized
	caps.Devices.Create.Tags = req.Tags

	expiry := int64(req.ExpirySeconds)
	if expiry <= 0 {
		expiry = 3600
	}
	key, err := p.client.Keys().CreateAuthKey(ctx, ts.CreateKeyRequest{
		Capabilities:  caps,
		ExpirySeconds: expiry,
		Description:   req.Description,
	})
	if err != nil {
		return nil, fmt.Errorf("create auth key: %w", err)
	}
	return &domain.AuthKeyResult{
		ID:      key.ID,
		Key:     key.Key,
		Created: key.Created,
		Expires: key.Expires,
	}, nil
}

func (p *Provider) GetPolicy(ctx context.Context) (*domain.PolicyDocument, error) {
	if !p.Configured() {
		return nil, fmt.Errorf("tailscale cloud not configured")
	}
	raw, err := p.client.PolicyFile().Raw(ctx)
	if err != nil {
		return nil, fmt.Errorf("get policy file: %w", err)
	}
	return &domain.PolicyDocument{
		RawHuJSON: raw.HuJSON,
		ETag:      raw.ETag,
	}, nil
}

func (p *Provider) ValidatePolicy(ctx context.Context, rawHuJSON string) error {
	if !p.Configured() {
		return fmt.Errorf("tailscale cloud not configured")
	}
	return p.client.PolicyFile().Validate(ctx, rawHuJSON)
}

func (p *Provider) SetPolicy(ctx context.Context, rawHuJSON string, etag string) error {
	if !p.Configured() {
		return fmt.Errorf("tailscale cloud not configured")
	}
	return p.client.PolicyFile().Set(ctx, rawHuJSON, etag)
}
