package pveexec

import "testing"

func TestShellQuotePreventsInjection(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "''"},
		{"vmbr0", "'vmbr0'"},
		{"/etc/pve/lxc/103.conf", "'/etc/pve/lxc/103.conf'"},
		{"a'; rm -rf /; 'b", `'a'\''; rm -rf /; '\''b'`},
	}
	for _, tc := range cases {
		if got := ShellQuote(tc.in); got != tc.want {
			t.Fatalf("ShellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
