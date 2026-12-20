package domain

import "testing"

func TestValidateInputs(t *testing.T) {
	if err := ValidateVMID(100); err != nil {
		t.Fatalf("expected valid VMID 100, got %v", err)
	}
	if err := ValidateVMID(99); err == nil {
		t.Fatalf("expected VMID 99 to fail")
	}
	if err := ValidateTag("tag:pve-ct-103"); err != nil {
		t.Fatalf("expected valid tag, got %v", err)
	}
	if err := ValidateTag("tag:Bad;rm -rf /"); err == nil {
		t.Fatalf("expected invalid tag to fail")
	}
	if err := ValidateCIDR("192.168.1.0/24"); err != nil {
		t.Fatalf("expected valid CIDR, got %v", err)
	}
	if err := ValidateCIDR("192.168.1.0/99"); err == nil {
		t.Fatalf("expected invalid CIDR to fail")
	}
	if err := ValidateIfaceName("vmbr0"); err != nil {
		t.Fatalf("expected valid iface, got %v", err)
	}
	if err := ValidateIfaceName("eth0;id"); err == nil {
		t.Fatalf("expected shell injection iface to fail")
	}
	if err := ValidatePortSpec("*"); err != nil {
		t.Fatalf("expected * valid, got %v", err)
	}
	if err := ValidatePortSpec("8000-8010"); err != nil {
		t.Fatalf("expected port range valid, got %v", err)
	}
	if err := ValidatePortSpec("8010-8000"); err == nil {
		t.Fatalf("expected inverted port range to fail")
	}
}
