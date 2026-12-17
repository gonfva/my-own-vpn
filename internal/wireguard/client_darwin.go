//go:build darwin

package wireguard

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/gonfva/my-own-vpn/internal/provider"
)

const (
	tunnelNameDarwin = "my-own-vpn"
	wgQuickCmd       = "wg-quick"
	wgCmd            = "wg"
	darwinPathEnv    = "/opt/homebrew/bin:/usr/local/bin:/opt/local/bin:/opt/local/sbin:/usr/sbin:/sbin:/usr/bin:/bin"
)

// darwinBinDirs lists standard package manager binary locations (Homebrew and
// MacPorts) that are missing from PATH when a macOS .app bundle is launched
// from Finder.
var darwinBinDirs = []string{
	"/opt/homebrew/bin", // Homebrew (Apple Silicon)
	"/usr/local/bin",    // Homebrew (Intel)
	"/opt/local/bin",    // MacPorts
	"/opt/local/sbin",   // MacPorts
}

// darwinClient implements the Client interface for macOS using wg-quick.
type darwinClient struct {
	mu         sync.RWMutex
	configPath string
	keyPair    *KeyPair
	serverIP   string
	connected  bool
}

// NewClient creates a new WireGuard client for macOS.
func NewClient() (Client, error) {
	return &darwinClient{}, nil
}

// darwinConfigPath returns a user-writable path for the WireGuard config file.
// wg-quick accepts an explicit .conf path, avoiding the need to create /etc/wireguard.
func darwinConfigPath() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve home directory: %w", err)
	}
	return filepath.Join(homeDir, ".config", tunnelNameDarwin, tunnelNameDarwin+".conf"), nil
}

// findDarwinTool locates a WireGuard CLI binary (wg-quick or wg) in PATH or
// standard Homebrew/MacPorts locations.
func findDarwinTool(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	for _, dir := range darwinBinDirs {
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s not found: install wireguard-tools via Homebrew ('brew install wireguard-tools') or MacPorts ('sudo port install wireguard-tools')", name)
}

// shellQuote wraps s in POSIX single quotes, escaping embedded single quotes.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// appleScriptEscape escapes backslashes and double quotes for an AppleScript string literal.
func appleScriptEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

// buildWgQuickShellCmd builds the shell command line for running wg-quick with
// Homebrew and MacPorts directories in PATH (so wg-quick can find wg and wireguard-go).
func buildWgQuickShellCmd(wgQuickPath, action, configPath string) string {
	return fmt.Sprintf("PATH=%s %s %s %s",
		shellQuote(darwinPathEnv),
		shellQuote(wgQuickPath),
		action,
		shellQuote(configPath),
	)
}

// runWgQuick executes wg-quick up/down with administrator privileges.
// When already running as root, it executes wg-quick directly; otherwise it uses
// osascript to trigger the native macOS administrator authorization dialog.
func runWgQuick(ctx context.Context, action, configPath string) ([]byte, error) {
	wgQuickPath, err := findDarwinTool(wgQuickCmd)
	if err != nil {
		return nil, err
	}

	if os.Geteuid() == 0 {
		// #nosec G204 - wgQuickPath is resolved via findDarwinTool and action is "up"/"down"
		cmd := exec.CommandContext(ctx, wgQuickPath, action, configPath)
		cmd.Env = append(os.Environ(), "PATH="+darwinPathEnv)
		return cmd.CombinedOutput()
	}

	shellCmd := buildWgQuickShellCmd(wgQuickPath, action, configPath)
	script := `do shell script "` + appleScriptEscape(shellCmd) + `" with administrator privileges`
	// #nosec G204 - script arguments are strictly quoted and escaped
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	return cmd.CombinedOutput()
}

// Connect establishes the VPN tunnel using wg-quick.
func (c *darwinClient) Connect(ctx context.Context, serverInfo *provider.ServerInfo, clientKeyPair *KeyPair) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.connected {
		return fmt.Errorf("already connected")
	}

	configPath, err := darwinConfigPath()
	if err != nil {
		return err
	}
	c.configPath = configPath

	// Generate configuration
	config := DefaultConfig()
	config.PrivateKey = clientKeyPair.PrivateKeyString()
	config.ServerPublicKey = serverInfo.ServerPublicKey
	config.ServerEndpoint = fmt.Sprintf("%s:%d", serverInfo.PublicIP, serverInfo.WireGuardPort)

	// Write config file in user-writable directory with 0600 permissions
	if err := config.WriteToFile(c.configPath); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}

	// Bring up the tunnel using wg-quick
	output, err := runWgQuick(ctx, "up", c.configPath)
	if err != nil {
		_ = os.Remove(c.configPath)
		return fmt.Errorf("failed to bring up tunnel: %w, output: %s", err, strings.TrimSpace(string(output)))
	}

	c.keyPair = clientKeyPair
	c.serverIP = serverInfo.PublicIP
	c.connected = true

	return nil
}

// Disconnect tears down the VPN tunnel using wg-quick down.
func (c *darwinClient) Disconnect(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.connected {
		return nil
	}

	output, err := runWgQuick(ctx, "down", c.configPath)
	if err != nil {
		return fmt.Errorf("failed to bring down tunnel: %w, output: %s", err, strings.TrimSpace(string(output)))
	}

	// Clean up config file
	if c.configPath != "" {
		_ = os.Remove(c.configPath)
	}

	c.connected = false
	c.serverIP = ""

	return nil
}

// Status returns the current connection status.
func (c *darwinClient) Status() ConnectionStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()

	status := ConnectionStatus{
		Connected: c.connected,
		ServerIP:  c.serverIP,
	}

	if !c.connected || os.Geteuid() != 0 {
		return status
	}

	wgPath, err := findDarwinTool(wgCmd)
	if err != nil {
		return status
	}

	iface := tunnelNameDarwin
	if data, err := os.ReadFile("/var/run/wireguard/" + tunnelNameDarwin + ".name"); err == nil {
		if name := strings.TrimSpace(string(data)); name != "" {
			iface = name
		}
	}

	// #nosec G204 - wgPath is resolved via findDarwinTool and iface is read from wg-quick's runtime file
	cmd := exec.Command(wgPath, "show", iface)
	output, err := cmd.Output()
	if err != nil {
		return status
	}

	status.BytesSent, status.BytesReceived, status.LastHandshake = parseWgShowOutput(string(output))
	return status
}

// GetPublicKey returns the client's public key.
func (c *darwinClient) GetPublicKey() string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.keyPair == nil {
		return ""
	}
	return c.keyPair.PublicKeyString()
}
