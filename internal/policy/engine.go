package policy

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tailscale/hujson"
	"github.com/whoamijas0n/lazyscale/internal/domain"
)

// rawPolicy mirrors the subset of Tailscale/Headscale HuJSON policy fields we inspect.
type rawPolicy struct {
	Groups    map[string][]string `json:"groups"`
	TagOwners map[string][]string `json:"tagOwners"`
	ACLs      []rawACLRule        `json:"acls"`
	Grants    []rawGrantRule      `json:"grants"`
}

type rawACLRule struct {
	Action string   `json:"action"`
	Src    []string `json:"src"`
	Dst    []string `json:"dst"`
}

type rawGrantRule struct {
	Src []string `json:"src"`
	Dst []string `json:"dst"`
	IP  []string `json:"ip"`
}

// ParsePolicy parses a HuJSON policy document while keeping the original raw string intact.
func ParsePolicy(rawHuJSON, etag string) (*domain.PolicyDocument, error) {
	if strings.TrimSpace(rawHuJSON) == "" {
		return &domain.PolicyDocument{
			RawHuJSON: rawHuJSON,
			ETag:      etag,
			Format:    domain.PolicyGrants,
			Groups:    map[string][]string{},
			TagOwners: map[string][]string{},
		}, nil
	}

	val, err := hujson.Parse([]byte(rawHuJSON))
	if err != nil {
		return nil, fmt.Errorf("parse HuJSON policy: %w", err)
	}
	std := val.Clone()
	std.Standardize()

	var parsed rawPolicy
	if err := json.Unmarshal(std.Pack(), &parsed); err != nil {
		return nil, fmt.Errorf("decode policy structure: %w", err)
	}

	doc := &domain.PolicyDocument{
		RawHuJSON: rawHuJSON,
		ETag:      etag,
		Groups:    parsed.Groups,
		TagOwners: parsed.TagOwners,
	}
	if doc.Groups == nil {
		doc.Groups = map[string][]string{}
	}
	if doc.TagOwners == nil {
		doc.TagOwners = map[string][]string{}
	}

	hasGrants := len(parsed.Grants) > 0
	hasACLs := len(parsed.ACLs) > 0
	switch {
	case hasGrants && hasACLs:
		doc.Format = domain.PolicyMixed
	case hasACLs && !hasGrants:
		doc.Format = domain.PolicyACLs
	default:
		doc.Format = domain.PolicyGrants
	}

	for i, g := range parsed.Grants {
		ports := g.IP
		if len(ports) == 0 {
			ports = []string{"*"}
		}
		rule := domain.AccessRule{
			ID:           fmt.Sprintf("grant:%d", i),
			Kind:         domain.PolicyGrants,
			Sources:      g.Src,
			Destinations: g.Dst,
			Ports:        ports,
		}
		if isOpenAllowAll(rule) {
			doc.HasOpenAllowAll = true
			doc.OpenRuleIDs = append(doc.OpenRuleIDs, rule.ID)
		}
		doc.Rules = append(doc.Rules, rule)
	}

	for i, a := range parsed.ACLs {
		if a.Action != "" && a.Action != "accept" {
			continue
		}
		dsts, ports := splitACLDests(a.Dst)
		rule := domain.AccessRule{
			ID:           fmt.Sprintf("acl:%d", i),
			Kind:         domain.PolicyACLs,
			Sources:      a.Src,
			Destinations: dsts,
			Ports:        ports,
		}
		if isOpenAllowAll(rule) {
			doc.HasOpenAllowAll = true
			doc.OpenRuleIDs = append(doc.OpenRuleIDs, rule.ID)
		}
		doc.Rules = append(doc.Rules, rule)
	}

	return doc, nil
}

func isOpenAllowAll(r domain.AccessRule) bool {
	return containsStr(r.Sources, "*") && containsStr(r.Destinations, "*") && containsStr(r.Ports, "*")
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if strings.TrimSpace(s) == target {
			return true
		}
	}
	return false
}

// AddAccessRule patches rawHuJSON using RFC 6902 HuJSON Patch so all existing comments survive intact.
func AddAccessRule(rawHuJSON string, spec domain.AccessGrantSpec) (domain.PolicyDiff, error) {
	if len(spec.Principals) == 0 {
		return domain.PolicyDiff{}, fmt.Errorf("at least one principal is required")
	}
	if len(spec.Targets) == 0 {
		return domain.PolicyDiff{}, fmt.Errorf("at least one target is required")
	}
	for _, p := range spec.Principals {
		if err := domain.ValidatePrincipal(p); err != nil {
			return domain.PolicyDiff{}, err
		}
	}
	ports := spec.Ports
	if len(ports) == 0 {
		ports = []string{"*"}
	}
	for _, port := range ports {
		cleaned := strings.TrimPrefix(strings.TrimPrefix(port, "tcp:"), "udp:")
		if err := domain.ValidatePortSpec(cleaned); err != nil {
			return domain.PolicyDiff{}, err
		}
	}

	val, err := hujson.Parse([]byte(rawHuJSON))
	if err != nil {
		return domain.PolicyDiff{}, fmt.Errorf("parse HuJSON: %w", err)
	}
	updated := val.Clone()

	// If EnforceIsolation is requested, replace any open allow-all (* -> *) rule's src
	// with AdminPrincipal (default autogroup:admin) so the target user truly ONLY sees
	// the explicitly granted container(s)/VM(s) instead of the whole network.
	if spec.EnforceIsolation {
		adminPrincipal := strings.TrimSpace(spec.AdminPrincipal)
		if adminPrincipal == "" {
			adminPrincipal = "autogroup:admin"
		}
		if err := domain.ValidatePrincipal(adminPrincipal); err != nil {
			return domain.PolicyDiff{}, err
		}
		doc, parseErr := ParsePolicy(rawHuJSON, "")
		if parseErr == nil && doc.HasOpenAllowAll {
			var isoOps []map[string]any
			for _, id := range doc.OpenRuleIDs {
				kind, idxStr, ok := strings.Cut(id, ":")
				if !ok {
					continue
				}
				switch kind {
				case "grant":
					isoOps = append(isoOps, map[string]any{
						"op":    "replace",
						"path":  "/grants/" + idxStr + "/src",
						"value": []string{adminPrincipal},
					})
				case "acl":
					isoOps = append(isoOps, map[string]any{
						"op":    "replace",
						"path":  "/acls/" + idxStr + "/src",
						"value": []string{adminPrincipal},
					})
				}
			}
			if len(isoOps) > 0 {
				isoPatch, mErr := json.Marshal(isoOps)
				if mErr != nil {
					return domain.PolicyDiff{}, fmt.Errorf("encode isolation patch: %w", mErr)
				}
				if err := updated.Patch(isoPatch); err != nil {
					return domain.PolicyDiff{}, fmt.Errorf("apply isolation patch: %w", err)
				}
			}
		}
	}

	useGrants := spec.PreferGrants
	if !useGrants {
		// Auto-detect: prefer grants if already present or if acls is absent
		if updated.Find("/grants") != nil || updated.Find("/acls") == nil {
			useGrants = true
		}
	}

	var patchBytes []byte
	if useGrants {
		if updated.Find("/grants") == nil {
			initPatch := []byte(`[{"op":"add","path":"/grants","value":[]}]`)
			if err := updated.Patch(initPatch); err != nil {
				return domain.PolicyDiff{}, fmt.Errorf("initialize grants array: %w", err)
			}
		}
		entry := map[string]any{
			"src": spec.Principals,
			"dst": spec.Targets,
			"ip":  ports,
		}
		patchObj := []map[string]any{
			{"op": "add", "path": "/grants/-", "value": entry},
		}
		patchBytes, err = json.Marshal(patchObj)
	} else {
		if updated.Find("/acls") == nil {
			initPatch := []byte(`[{"op":"add","path":"/acls","value":[]}]`)
			if err := updated.Patch(initPatch); err != nil {
				return domain.PolicyDiff{}, fmt.Errorf("initialize acls array: %w", err)
			}
		}
		aclDst := make([]string, 0, len(spec.Targets)*len(ports))
		for _, target := range spec.Targets {
			for _, p := range ports {
				portOnly := strings.TrimPrefix(strings.TrimPrefix(p, "tcp:"), "udp:")
				aclDst = append(aclDst, fmt.Sprintf("%s:%s", target, portOnly))
			}
		}
		entry := map[string]any{
			"action": "accept",
			"src":    spec.Principals,
			"dst":    aclDst,
		}
		patchObj := []map[string]any{
			{"op": "add", "path": "/acls/-", "value": entry},
		}
		patchBytes, err = json.Marshal(patchObj)
	}
	if err != nil {
		return domain.PolicyDiff{}, fmt.Errorf("encode HuJSON patch: %w", err)
	}

	if err := updated.Patch(patchBytes); err != nil {
		return domain.PolicyDiff{}, fmt.Errorf("apply HuJSON patch: %w", err)
	}
	updated.Format()

	newRaw := string(updated.Pack())
	return domain.PolicyDiff{
		OldRaw:     rawHuJSON,
		NewRaw:     newRaw,
		Unified:    UnifiedDiff("policy.hujson (current)", "policy.hujson (proposed)", rawHuJSON, newRaw),
		HasChanges: rawHuJSON != newRaw,
	}, nil
}

// RemoveRule removes a rule by its parsed ID ("grant:<idx>" or "acl:<idx>") preserving all comments.
func RemoveRule(rawHuJSON, ruleID string) (domain.PolicyDiff, error) {
	kind, idxStr, ok := strings.Cut(ruleID, ":")
	if !ok {
		return domain.PolicyDiff{}, fmt.Errorf("invalid rule id %q", ruleID)
	}
	var path string
	switch kind {
	case "grant":
		path = "/grants/" + idxStr
	case "acl":
		path = "/acls/" + idxStr
	default:
		return domain.PolicyDiff{}, fmt.Errorf("unknown rule kind %q", kind)
	}

	val, err := hujson.Parse([]byte(rawHuJSON))
	if err != nil {
		return domain.PolicyDiff{}, fmt.Errorf("parse HuJSON: %w", err)
	}
	updated := val.Clone()
	patchBytes, err := json.Marshal([]map[string]any{
		{"op": "remove", "path": path},
	})
	if err != nil {
		return domain.PolicyDiff{}, err
	}
	if err := updated.Patch(patchBytes); err != nil {
		return domain.PolicyDiff{}, fmt.Errorf("remove rule %s: %w", ruleID, err)
	}
	updated.Format()

	newRaw := string(updated.Pack())
	return domain.PolicyDiff{
		OldRaw:     rawHuJSON,
		NewRaw:     newRaw,
		Unified:    UnifiedDiff("policy.hujson (current)", "policy.hujson (proposed)", rawHuJSON, newRaw),
		HasChanges: rawHuJSON != newRaw,
	}, nil
}

// SaveBackup stores a timestamped HuJSON policy snapshot with 0700/0600 permissions.
func SaveBackup(backupDir, rawHuJSON string) (string, error) {
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}
	name := fmt.Sprintf("policy-%s.hujson", time.Now().UTC().Format("20060102-150405.000"))
	full := filepath.Join(backupDir, name)
	if err := os.WriteFile(full, []byte(rawHuJSON), 0o600); err != nil {
		return "", fmt.Errorf("write backup: %w", err)
	}
	return full, nil
}

// LatestBackup returns the path and content of the most recent local policy backup.
func LatestBackup(backupDir string) (string, string, error) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return "", "", fmt.Errorf("read backup dir: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "policy-") && strings.HasSuffix(e.Name(), ".hujson") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return "", "", fmt.Errorf("no policy backups found in %s", backupDir)
	}
	sort.Strings(names)
	latest := filepath.Join(backupDir, names[len(names)-1])
	data, err := os.ReadFile(latest)
	if err != nil {
		return "", "", err
	}
	return latest, string(data), nil
}

// UnifiedDiff computes a clean, readable unified diff between two multi-line strings.
func UnifiedDiff(oldLabel, newLabel, oldText, newText string) string {
	if oldText == newText {
		return "(no changes)"
	}
	a := splitLines(oldText)
	b := splitLines(newText)

	// LCS dynamic programming table
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	type opLine struct {
		kind byte // ' ', '-', '+'
		text string
	}
	var ops []opLine
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			ops = append(ops, opLine{' ', a[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			ops = append(ops, opLine{'-', a[i]})
			i++
		} else {
			ops = append(ops, opLine{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, opLine{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, opLine{'+', b[j]})
	}

	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", oldLabel, newLabel)

	const ctx = 3
	// Mark indices within ctx lines of any change
	keep := make([]bool, len(ops))
	for idx, op := range ops {
		if op.kind != ' ' {
			lo := max(0, idx-ctx)
			hi := min(len(ops)-1, idx+ctx)
			for k := lo; k <= hi; k++ {
				keep[k] = true
			}
		}
	}

	inHunk := false
	for idx, op := range ops {
		if !keep[idx] {
			inHunk = false
			continue
		}
		if !inHunk {
			out.WriteString("@@ ... @@\n")
			inHunk = true
		}
		out.WriteByte(op.kind)
		out.WriteString(op.text)
		out.WriteByte('\n')
	}
	return strings.TrimRight(out.String(), "\n")
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func splitACLDests(raw []string) ([]string, []string) {
	dstSet := map[string]struct{}{}
	portSet := map[string]struct{}{}
	var dsts, ports []string
	for _, entry := range raw {
		idx := strings.LastIndex(entry, ":")
		if idx <= 0 {
			if _, ok := dstSet[entry]; !ok {
				dstSet[entry] = struct{}{}
				dsts = append(dsts, entry)
			}
			continue
		}
		d := entry[:idx]
		p := entry[idx+1:]
		if _, ok := dstSet[d]; !ok {
			dstSet[d] = struct{}{}
			dsts = append(dsts, d)
		}
		if _, ok := portSet[p]; !ok {
			portSet[p] = struct{}{}
			ports = append(ports, p)
		}
	}
	if len(ports) == 0 {
		ports = []string{"*"}
	}
	return dsts, ports
}
