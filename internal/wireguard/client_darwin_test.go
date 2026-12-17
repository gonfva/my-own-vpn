//go:build darwin

package wireguard

import (
	"os"
	"path/filepath"
	"slices"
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
	got := buildWgQuickShellCmd("/opt/local/bin/wg-quick", "up", "/Users/test/.config/my-own-vpn/my-own-vpn.conf")
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin", "/opt/local/sbin"} {
		if !strings.Contains(got, dir) {
			t.Errorf("expected %q in command PATH, got %q", dir, got)
		}
	}
	if !strings.Contains(got, "'/opt/local/bin/wg-quick' up '/Users/test/.config/my-own-vpn/my-own-vpn.conf'") {
		t.Errorf("unexpected wg-quick invocation: %q", got)
	}
}

func TestDarwinBinDirsIncludesMacPorts(t *testing.T) {
	for _, want := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin", "/opt/local/sbin"} {
		if !slices.Contains(darwinBinDirs, want) {
			t.Errorf("darwinBinDirs missing %q: %v", want, darwinBinDirs)
		}
	}
}

func TestFindDarwinToolFallbackDirs(t *testing.T) {
	tmpDir := t.TempDir()
	fakeTool := filepath.Join(tmpDir, "wg-quick-test-fake")
	if err := os.WriteFile(fakeTool, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatalf("failed to create fake tool: %v", err)
	}

	origDirs := darwinBinDirs
	darwinBinDirs = []string{tmpDir}
	t.Cleanup(func() { darwinBinDirs = origDirs })
	t.Setenv("PATH", "")

	got, err := findDarwinTool("wg-quick-test-fake")
	if err != nil {
		t.Fatalf("findDarwinTool() failed: %v", err)
	}
	if got != fakeTool {
		t.Errorf("findDarwinTool() = %q, want %q", got, fakeTool)
	}

	_, err = findDarwinTool("nonexistent-wg-tool")
	if err == nil {
		t.Fatal("expected error for missing tool, got nil")
	}
	if !strings.Contains(err.Error(), "MacPorts") || !strings.Contains(err.Error(), "Homebrew") {
		t.Errorf("expected error to mention both Homebrew and MacPorts, got %q", err.Error())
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
