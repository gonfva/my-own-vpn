//go:build darwin

package wireguard

import (
	"strings"
	"testing"
)

func TestShellQuote(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"/usr/local/bin/wg-quick", "'/usr/local/bin/wg-quick'"},
		{"/Users/jane doe/.config/my-own-vpn/my-own-vpn.conf", "'/Users/jane doe/.config/my-own-vpn/my-own-vpn.conf'"},
		{"/Users/o'reilly/my-own-vpn.conf", `'/Users/o'\''reilly/my-own-vpn.conf'`},
	}
	for _, tt := range tests {
		if got := shellQuote(tt.in); got != tt.want {
			t.Errorf("shellQuote(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestAppleScriptEscape(t *testing.T) {
	in := `PATH='/opt/homebrew/bin' "quoted" \slash`
	want := `PATH='/opt/homebrew/bin' \"quoted\" \\slash`
	if got := appleScriptEscape(in); got != want {
		t.Errorf("appleScriptEscape(%q) = %q, want %q", in, got, want)
	}
}

func TestBuildWgQuickShellCmd(t *testing.T) {
	got := buildWgQuickShellCmd("/usr/local/bin/wg-quick", "up", "/Users/test/.config/my-own-vpn/my-own-vpn.conf")
	if !strings.Contains(got, "/opt/homebrew/bin:/usr/local/bin") {
		t.Errorf("expected Homebrew paths in command, got %q", got)
	}
	if !strings.Contains(got, "'/usr/local/bin/wg-quick' up '/Users/test/.config/my-own-vpn/my-own-vpn.conf'") {
		t.Errorf("unexpected wg-quick invocation: %q", got)
	}
}

func TestDarwinConfigPath(t *testing.T) {
	p, err := darwinConfigPath()
	if err != nil {
		t.Fatalf("darwinConfigPath() failed: %v", err)
	}
	if strings.HasPrefix(p, "/etc/wireguard") {
		t.Errorf("darwinConfigPath() should not use /etc/wireguard, got %q", p)
	}
	if !strings.HasSuffix(p, "/.config/my-own-vpn/my-own-vpn.conf") {
		t.Errorf("unexpected darwinConfigPath(): %q", p)
	}
}
