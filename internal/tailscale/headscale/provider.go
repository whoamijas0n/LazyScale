package headscale

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/whoamijas0n/lazyscale/internal/config"
	"github.com/whoamijas0n/lazyscale/internal/domain"
)

// Provider implements domain.ControlPlaneProvider against a Headscale REST API (/api/v1/...).
type Provider struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

// New creates a Headscale ControlPlaneProvider.
func New(cfg config.ControlPlaneConfig) *Provider {
	return &Provider{
		baseURL: strings.TrimRight(cfg.HeadscaleURL, "/"),
		apiKey:  cfg.HeadscaleKey,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (p *Provider) Name() string     { return "Headscale" }
func (p *Provider) Configured() bool { return p.baseURL != "" && p.apiKey != "" }

func (p *Provider) ListDevices(ctx context.Context) ([]domain.ControlPlaneDevice, error) {
	if !p.Configured() {
		return nil, fmt.Errorf("headscale not configured")
	}
	body, err := p.do(ctx, http.MethodGet, "/api/v1/node", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Nodes []struct {
			ID           string   `json:"id"`
			Name         string   `json:"name"`
			GivenName    string   `json:"givenName"`
			IPAddresses  []string `json:"ipAddresses"`
			ForcedTags   []string `json:"forcedTags"`
			ValidTags    []string `json:"validTags"`
			Online       bool     `json:"online"`
			User         struct {
				Name string `json:"name"`
			} `json:"user"`
			AvailableRoutes []string `json:"availableRoutes"`
			ApprovedRoutes  []string `json:"approvedRoutes"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode headscale nodes: %w", err)
	}
	out := make([]domain.ControlPlaneDevice, 0, len(resp.Nodes))
	for _, n := range resp.Nodes {
		hn := n.GivenName
		if hn == "" {
			hn = n.Name
		}
		tags := append([]string(nil), n.ForcedTags...)
		for _, vt := range n.ValidTags {
			tags = append(tags, vt)
		}
		out = append(out, domain.ControlPlaneDevice{
			ID:               n.ID,
			Name:             n.Name,
			Hostname:         hn,
			Addresses:        n.IPAddresses,
			Tags:             tags,
			Authorized:       true,
			AdvertisedRoutes: n.AvailableRoutes,
			EnabledRoutes:    n.ApprovedRoutes,
			User:             n.User.Name,
		})
	}
	return out, nil
}

func (p *Provider) ListUsers(ctx context.Context) ([]domain.ControlPlaneUser, error) {
	if !p.Configured() {
		return nil, fmt.Errorf("headscale not configured")
	}
	body, err := p.do(ctx, http.MethodGet, "/api/v1/user", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Users []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			DisplayName string `json:"displayName"`
			Email       string `json:"email"`
		} `json:"users"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode headscale users: %w", err)
	}
	out := make([]domain.ControlPlaneUser, 0, len(resp.Users))
	for _, u := range resp.Users {
		login := u.Email
		if login == "" {
			login = u.Name
		}
		out = append(out, domain.ControlPlaneUser{
			ID:          u.ID,
			LoginName:   login,
			DisplayName: u.DisplayName,
			Role:        "member",
			Status:      "active",
		})
	}
	return out, nil
}

func (p *Provider) ApproveRoutes(ctx context.Context, deviceID string, routes []string) error {
	if !p.Configured() {
		return fmt.Errorf("headscale not configured")
	}
	for _, r := range routes {
		if err := domain.ValidateCIDR(r); err != nil {
			return err
		}
	}
	payload, _ := json.Marshal(map[string]any{"routes": routes})
	_, err := p.do(ctx, http.MethodPost, "/api/v1/node/"+deviceID+"/approve_routes", payload)
	return err
}

func (p *Provider) SetDeviceTags(ctx context.Context, deviceID string, tags []string) error {
	if !p.Configured() {
		return fmt.Errorf("headscale not configured")
	}
	for _, t := range tags {
		if err := domain.ValidateTag(t); err != nil {
			return err
		}
	}
	payload, _ := json.Marshal(map[string]any{"tags": tags})
	_, err := p.do(ctx, http.MethodPost, "/api/v1/node/"+deviceID+"/tags", payload)
	return err
}

func (p *Provider) SetKeyExpiryDisabled(_ context.Context, _ string, _ bool) error {
	return fmt.Errorf("headscale does not expose per-node key expiry toggle over REST v1")
}

func (p *Provider) AuthorizeDevice(_ context.Context, _ string) error {
	return nil
}

func (p *Provider) DeleteDevice(ctx context.Context, deviceID string) error {
	if !p.Configured() {
		return fmt.Errorf("headscale not configured")
	}
	_, err := p.do(ctx, http.MethodDelete, "/api/v1/node/"+deviceID, nil)
	return err
}

func (p *Provider) CreateAuthKey(ctx context.Context, req domain.AuthKeyRequest) (*domain.AuthKeyResult, error) {
	if !p.Configured() {
		return nil, fmt.Errorf("headscale not configured")
	}
	for _, t := range req.Tags {
		if err := domain.ValidateTag(t); err != nil {
			return nil, err
		}
	}
	expSec := req.ExpirySeconds
	if expSec <= 0 {
		expSec = 3600
	}
	payload, _ := json.Marshal(map[string]any{
		"reusable":   req.Reusable,
		"ephemeral":  req.Ephemeral,
		"aclTags":    req.Tags,
		"expiration": time.Now().UTC().Add(time.Duration(expSec) * time.Second).Format(time.RFC3339),
	})
	body, err := p.do(ctx, http.MethodPost, "/api/v1/preauthkey", payload)
	if err != nil {
		return nil, err
	}
	var resp struct {
		PreAuthKey struct {
			ID         string    `json:"id"`
			Key        string    `json:"key"`
			CreatedAt  time.Time `json:"createdAt"`
			Expiration time.Time `json:"expiration"`
		} `json:"preAuthKey"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode preauthkey: %w", err)
	}
	return &domain.AuthKeyResult{
		ID:      resp.PreAuthKey.ID,
		Key:     resp.PreAuthKey.Key,
		Created: resp.PreAuthKey.CreatedAt,
		Expires: resp.PreAuthKey.Expiration,
	}, nil
}

func (p *Provider) GetPolicy(ctx context.Context) (*domain.PolicyDocument, error) {
	if !p.Configured() {
		return nil, fmt.Errorf("headscale not configured")
	}
	body, err := p.do(ctx, http.MethodGet, "/api/v1/policy", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Policy    string `json:"policy"`
		UpdatedAt string `json:"updatedAt"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode headscale policy: %w", err)
	}
	return &domain.PolicyDocument{
		RawHuJSON: resp.Policy,
		ETag:      resp.UpdatedAt,
		Format:    domain.PolicyACLs,
	}, nil
}

func (p *Provider) ValidatePolicy(_ context.Context, rawHuJSON string) error {
	if strings.TrimSpace(rawHuJSON) == "" {
		return fmt.Errorf("policy cannot be empty")
	}
	return nil
}

func (p *Provider) SetPolicy(ctx context.Context, rawHuJSON string, _ string) error {
	if !p.Configured() {
		return fmt.Errorf("headscale not configured")
	}
	payload, _ := json.Marshal(map[string]string{"policy": rawHuJSON})
	_, err := p.do(ctx, http.MethodPut, "/api/v1/policy", payload)
	return err
}

func (p *Provider) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.baseURL+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("headscale %s %s status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(out)))
	}
	return out, nil
}
