package domain

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

var (
	tagRegex       = regexp.MustCompile(`^tag:[a-z0-9][a-z0-9-]*$`)
	ifaceRegex     = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,32}$`)
	nodeNameRegex  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	principalRegex = regexp.MustCompile(`^[a-zA-Z0-9@._:*+-]{1,128}$`)
)

// ValidateVMID ensures a Proxmox VMID is within Proxmox's valid positive range.
func ValidateVMID(vmid int) error {
	if vmid < 100 || vmid > 999999999 {
		return fmt.Errorf("invalid VMID %d: must be between 100 and 999999999", vmid)
	}
	return nil
}

// ValidateTag enforces Tailscale tag syntax (^tag:[a-z0-9][a-z0-9-]*$).
func ValidateTag(tag string) error {
	if !tagRegex.MatchString(tag) {
		return fmt.Errorf("invalid Tailscale tag %q: expected format tag:lowercase-name", tag)
	}
	return nil
}

// ValidateCIDR parses and validates an IPv4/IPv6 CIDR prefix.
func ValidateCIDR(cidr string) error {
	if _, err := netip.ParsePrefix(cidr); err != nil {
		return fmt.Errorf("invalid CIDR %q: %w", cidr, err)
	}
	return nil
}

// ValidateIP parses and validates an IPv4/IPv6 address.
func ValidateIP(ip string) error {
	if _, err := netip.ParseAddr(ip); err != nil {
		return fmt.Errorf("invalid IP %q: %w", ip, err)
	}
	return nil
}

// ValidateIfaceName ensures a Linux network interface name contains no shell metacharacters.
func ValidateIfaceName(iface string) error {
	if !ifaceRegex.MatchString(iface) {
		return fmt.Errorf("invalid interface name %q", iface)
	}
	return nil
}

// ValidateNodeName ensures a Proxmox node name is safe for API paths and SSH commands.
func ValidateNodeName(name string) error {
	if !nodeNameRegex.MatchString(name) {
		return fmt.Errorf("invalid node name %q", name)
	}
	return nil
}

// ValidatePrincipal validates a Tailscale ACL/Grant principal (user, group, tag, autogroup, or *).
func ValidatePrincipal(p string) error {
	if !principalRegex.MatchString(p) {
		return fmt.Errorf("invalid principal %q", p)
	}
	return nil
}

// ValidatePortSpec validates "*", a port number ("22"), or a port range ("8000-8010").
func ValidatePortSpec(spec string) error {
	s := strings.TrimSpace(spec)
	if s == "*" {
		return nil
	}
	if strings.Contains(s, "-") {
		parts := strings.Split(s, "-")
		if len(parts) != 2 {
			return fmt.Errorf("invalid port range %q", spec)
		}
		lo, err1 := strconv.Atoi(parts[0])
		hi, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || lo < 1 || hi > 65535 || lo > hi {
			return fmt.Errorf("invalid port range %q", spec)
		}
		return nil
	}
	port, err := strconv.Atoi(s)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid port %q", spec)
	}
	return nil
}
