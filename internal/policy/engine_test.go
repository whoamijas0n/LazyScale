package policy

import (
	"os"
	"strings"
	"testing"

	"github.com/whoamijas0n/lazyscale/internal/demo"
	"github.com/whoamijas0n/lazyscale/internal/domain"
)

func TestHuJSONPreservesCommentsOnGrantAddAndRemove(t *testing.T) {
	doc, err := ParsePolicy(demo.SamplePolicyHuJSON, "etag-1")
	if err != nil {
		t.Fatalf("ParsePolicy failed: %v", err)
	}
	if doc.Format != domain.PolicyGrants {
		t.Fatalf("expected PolicyGrants, got %s", doc.Format)
	}
	if len(doc.Rules) != 3 {
		t.Fatalf("expected 3 rules, got %d", len(doc.Rules))
	}

	diff, err := AddAccessRule(demo.SamplePolicyHuJSON, domain.AccessGrantSpec{
		Principals:   []string{"dev@example.com"},
		Targets:      []string{"192.168.1.105", "tag:pve-ct-102"},
		Ports:        []string{"tcp:22", "tcp:8080"},
		PreferGrants: true,
	})
	if err != nil {
		t.Fatalf("AddAccessRule failed: %v", err)
	}
	if !diff.HasChanges {
		t.Fatalf("expected diff to report changes")
	}
	// Verify every original comment survived intact!
	for _, comment := range []string{
		"// LazyScale Tailnet Policy File",
		"// Group definitions",
		"// Tag ownership for Proxmox infrastructure",
		"// Access grants (modern Tailscale syntax)",
	} {
		if !strings.Contains(diff.NewRaw, comment) {
			t.Fatalf("comment lost after HuJSON patch: %q\nresult:\n%s", comment, diff.NewRaw)
		}
	}
	if !strings.Contains(diff.Unified, "+") || !strings.Contains(diff.Unified, "dev@example.com") {
		t.Fatalf("expected unified diff with added rule, got:\n%s", diff.Unified)
	}

	// Verify re-parse sees 4 rules
	afterAdd, err := ParsePolicy(diff.NewRaw, "etag-2")
	if err != nil {
		t.Fatalf("re-parse failed: %v", err)
	}
	if len(afterAdd.Rules) != 4 {
		t.Fatalf("expected 4 rules after add, got %d", len(afterAdd.Rules))
	}

	// Remove the newly added rule and confirm comments still survive
	rmDiff, err := RemoveRule(diff.NewRaw, "grant:3")
	if err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	if !strings.Contains(rmDiff.NewRaw, "// LazyScale Tailnet Policy File") {
		t.Fatalf("comment lost after remove")
	}
	afterRm, err := ParsePolicy(rmDiff.NewRaw, "etag-3")
	if err != nil {
		t.Fatalf("re-parse after remove failed: %v", err)
	}
	if len(afterRm.Rules) != 3 {
		t.Fatalf("expected 3 rules after remove, got %d", len(afterRm.Rules))
	}
}

func TestHuJSONLegacyACLModePreservesComments(t *testing.T) {
	legacy := `// Headscale-compatible ACL policy
{
	"acls": [
		// Admins have full access
		{"action": "accept", "src": ["group:admins"], "dst": ["*:*"]},
	],
}
`
	diff, err := AddAccessRule(legacy, domain.AccessGrantSpec{
		Principals:   []string{"alice@example.com"},
		Targets:      []string{"192.168.1.50"},
		Ports:        []string{"5432"},
		PreferGrants: false,
	})
	if err != nil {
		t.Fatalf("legacy ACL add failed: %v", err)
	}
	if !strings.Contains(diff.NewRaw, "// Headscale-compatible ACL policy") || !strings.Contains(diff.NewRaw, "// Admins have full access") {
		t.Fatalf("legacy ACL comments lost:\n%s", diff.NewRaw)
	}
	if !strings.Contains(diff.NewRaw, `"192.168.1.50:5432"`) {
		t.Fatalf("expected host:port ACL destination, got:\n%s", diff.NewRaw)
	}
}

func TestBackupAndRollbackPermissions(t *testing.T) {
	dir := t.TempDir()
	p, err := SaveBackup(dir, demo.SamplePolicyHuJSON)
	if err != nil {
		t.Fatalf("SaveBackup failed: %v", err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat backup failed: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 backup file mode, got %o", info.Mode().Perm())
	}
	latestPath, content, err := LatestBackup(dir)
	if err != nil {
		t.Fatalf("LatestBackup failed: %v", err)
	}
	if latestPath != p || content != demo.SamplePolicyHuJSON {
		t.Fatalf("backup roundtrip mismatch")
	}
}

func TestZeroTrustIsolationGrantsAndACLsPreserveComments(t *testing.T) {
	openGrants := `// Default Tailscale open policy
{
	// Keep this comment!
	"grants": [
		{"src": ["*"], "dst": ["*"], "ip": ["*"]},
	],
}
`
	doc, err := ParsePolicy(openGrants, "e1")
	if err != nil {
		t.Fatalf("ParsePolicy failed: %v", err)
	}
	if !doc.HasOpenAllowAll || len(doc.OpenRuleIDs) != 1 || doc.OpenRuleIDs[0] != "grant:0" {
		t.Fatalf("expected open allow-all grant:0 detected, got %+v", doc)
	}

	diff, err := AddAccessRule(openGrants, domain.AccessGrantSpec{
		Principals:       []string{"guest@example.com"},
		Targets:          []string{"192.168.1.101/32"},
		Ports:            []string{"tcp:22"},
		PreferGrants:     true,
		EnforceIsolation: true,
		AdminPrincipal:   "autogroup:admin",
	})
	if err != nil {
		t.Fatalf("isolated AddAccessRule failed: %v", err)
	}
	for _, want := range []string{
		"// Default Tailscale open policy",
		"// Keep this comment!",
		"autogroup:admin",
		"guest@example.com",
		"192.168.1.101/32",
	} {
		if !strings.Contains(diff.NewRaw, want) {
			t.Fatalf("expected %q in isolated policy:\n%s", want, diff.NewRaw)
		}
	}
	after, err := ParsePolicy(diff.NewRaw, "e2")
	if err != nil {
		t.Fatalf("re-parse isolated grants failed: %v", err)
	}
	if after.HasOpenAllowAll {
		t.Fatalf("expected HasOpenAllowAll=false after isolation, still true:\n%s", diff.NewRaw)
	}

	openACLs := `// Legacy Tailscale/Headscale allow-all
{
	"acls": [
		{"action": "accept", "src": ["*"], "dst": ["*:*"]},
	],
}
`
	aclDoc, err := ParsePolicy(openACLs, "e3")
	if err != nil || !aclDoc.HasOpenAllowAll {
		t.Fatalf("expected legacy ACL allow-all detected, err=%v", err)
	}
	aclDiff, err := AddAccessRule(openACLs, domain.AccessGrantSpec{
		Principals:       []string{"guest@example.com"},
		Targets:          []string{"192.168.1.101/32"},
		Ports:            []string{"5432"},
		PreferGrants:     false,
		EnforceIsolation: true,
	})
	if err != nil {
		t.Fatalf("isolated legacy ACL failed: %v", err)
	}
	if !strings.Contains(aclDiff.NewRaw, "// Legacy Tailscale/Headscale allow-all") || !strings.Contains(aclDiff.NewRaw, "autogroup:admin") {
		t.Fatalf("legacy isolation lost comments or admin replacement:\n%s", aclDiff.NewRaw)
	}
	afterACL, err := ParsePolicy(aclDiff.NewRaw, "e4")
	if err != nil || afterACL.HasOpenAllowAll {
		t.Fatalf("expected HasOpenAllowAll=false on legacy ACL after isolation, err=%v\n%s", err, aclDiff.NewRaw)
	}
}
