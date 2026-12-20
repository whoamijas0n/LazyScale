package domain

import "time"

// PolicyFormat indicates which section a policy file uses.
type PolicyFormat string

const (
	PolicyGrants PolicyFormat = "grants"
	PolicyACLs   PolicyFormat = "acls"
	PolicyMixed  PolicyFormat = "mixed"
)

// PolicyDocument represents a parsed Tailnet Policy File (HuJSON) with original source preserved.
type PolicyDocument struct {
	RawHuJSON       string
	ETag            string
	Format          PolicyFormat
	HasOpenAllowAll bool
	OpenRuleIDs     []string
	Groups          map[string][]string
	TagOwners       map[string][]string
	Rules           []AccessRule
}

// AccessRule is a control-plane agnostic permission rule between principals and targets.
type AccessRule struct {
	ID           string
	Kind         PolicyFormat
	Sources      []string
	Destinations []string
	Ports        []string
	Comment      string
}

// AccessGrantSpec is a high-level intent to grant or revoke access for principals to targets.
type AccessGrantSpec struct {
	Principals       []string
	Targets          []string
	Ports            []string
	Comment          string
	PreferGrants     bool
	EnforceIsolation bool   // Replace open allow-all (* -> *) with AdminPrincipal -> * so user only accesses Targets
	AdminPrincipal   string // Defaults to "autogroup:admin" when EnforceIsolation is true
}

// PolicyDiff contains before/after raw HuJSON and a unified diff string.
type PolicyDiff struct {
	OldRaw     string
	NewRaw     string
	Unified    string
	HasChanges bool
}

// ControlPlaneDevice represents a node as seen by Tailscale Cloud or Headscale.
type ControlPlaneDevice struct {
	ID                string
	Name              string
	Hostname          string
	Addresses         []string
	Tags              []string
	Authorized        bool
	KeyExpiryDisabled bool
	AdvertisedRoutes  []string
	EnabledRoutes     []string
	User              string
	OS                string
	LastSeen          time.Time
}

// ToPeer converts a control-plane device record into a Peer representation for
// correlation and display when a local tailscaled daemon is not available.
func (d ControlPlaneDevice) ToPeer() Peer {
	hostname := d.Hostname
	if hostname == "" {
		hostname = d.Name
	}
	online := d.Authorized && (d.LastSeen.IsZero() || time.Since(d.LastSeen) < 15*time.Minute)
	return Peer{
		ID:            d.ID,
		HostName:      hostname,
		DNSName:       d.Name,
		OS:            d.OS,
		TailscaleIPs:  append([]string(nil), d.Addresses...),
		UserLogin:     d.User,
		Tags:          append([]string(nil), d.Tags...),
		Online:        online,
		LastSeen:      d.LastSeen,
		PrimaryRoutes: append([]string(nil), d.EnabledRoutes...),
	}
}

// ControlPlaneUser represents a user account in the tailnet.
type ControlPlaneUser struct {
	ID          string
	LoginName   string
	DisplayName string
	Role        string
	Type        string
	Status      string
}

// AuthKeyRequest defines parameters for generating a Tailscale or Headscale pre-auth key.
type AuthKeyRequest struct {
	Description   string
	Reusable      bool
	Ephemeral     bool
	Preauthorized bool
	Tags          []string
	ExpirySeconds int
}

// AuthKeyResult holds the generated authentication key material.
type AuthKeyResult struct {
	ID      string
	Key     string
	Created time.Time
	Expires time.Time
}
