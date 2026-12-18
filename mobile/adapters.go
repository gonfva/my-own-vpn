// Package mobile provides a gomobile-compatible bridge to the shared Go core
// for the Android (and future iOS) mobile clients.
package mobile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gonfva/my-own-vpn/internal/credentials"
	"github.com/gonfva/my-own-vpn/internal/provider"
	"github.com/gonfva/my-own-vpn/internal/wireguard"
)

// TunnelBackend is implemented on the native mobile side (e.g., Kotlin using
// android.net.VpnService.Builder) to establish and tear down the OS TUN device.
// The WireGuard protocol itself runs in the embedded Go wireguard-go device so
// only a single Go runtime is loaded in the process.
type TunnelBackend interface {
	// OpenTunnel creates the OS VPN TUN interface and returns its detached POSIX
	// file descriptor (ownership transfers to wireguard-go).
	OpenTunnel(addressCIDR string, dnsCSV string, allowedIPsCSV string, mtu int32) (int32, error)
	// CloseTunnel tears down any OS-side VPN interface state on disconnect.
	CloseTunnel() error
}

// CredentialStore is implemented on the native mobile side (e.g., Kotlin using
// Android Keystore + Tink) to securely persist cloud credentials.
type CredentialStore interface {
	SaveAWS(accessKeyID string, secretAccessKey string) error
	LoadAWSAccessKeyID() (string, error)
	LoadAWSSecretAccessKey() (string, error)
	DeleteAWS() error
	SaveHetzner(apiToken string) error
	LoadHetzner() (string, error)
	DeleteHetzner() error
	HasCredentials(provider string) bool
}

// EventListener receives asynchronous state, log, and error events from Engine.
type EventListener interface {
	OnStateChange(state string, message string)
	OnLog(line string)
	OnError(errMsg string)
}

type wgDeviceRunner interface {
	Up(tunFD int, privateKeyB64, serverPublicKeyB64, endpoint string, allowedIPs []string) error
	Down()
	IsUp() bool
	Stats() (txBytes, rxBytes uint64)
}

// tunnelAdapter adapts a native TunnelBackend + embedded wireguard-go device
// to wireguard.Client.
type tunnelAdapter struct {
	mu       sync.RWMutex
	backend  TunnelBackend
	wgDev    wgDeviceRunner
	keyPair  *wireguard.KeyPair
	serverIP string
}

func newTunnelAdapter(backend TunnelBackend) *tunnelAdapter {
	return &tunnelAdapter{
		backend: backend,
		wgDev:   newEmbeddedWGDevice(),
	}
}

const defaultAndroidMTU = 1280

func (t *tunnelAdapter) Connect(_ context.Context, serverInfo *provider.ServerInfo, clientKeyPair *wireguard.KeyPair) error {
	if t.backend == nil {
		return errors.New("tunnel backend is not configured")
	}
	if serverInfo == nil {
		return errors.New("server info is required")
	}
	if clientKeyPair == nil {
		return errors.New("client key pair is required")
	}

	wgCfg := wireguard.DefaultConfig()
	endpoint := fmt.Sprintf("%s:%d", serverInfo.PublicIP, serverInfo.WireGuardPort)

	tunFD, err := t.backend.OpenTunnel(
		wgCfg.Address,
		strings.Join(wgCfg.DNS, ","),
		strings.Join(wgCfg.AllowedIPs, ","),
		defaultAndroidMTU,
	)
	if err != nil {
		return fmt.Errorf("failed to open Android VPN TUN interface: %w", err)
	}

	if err := t.wgDev.Up(
		int(tunFD),
		clientKeyPair.PrivateKey.String(),
		serverInfo.ServerPublicKey,
		endpoint,
		wgCfg.AllowedIPs,
	); err != nil {
		_ = t.backend.CloseTunnel()
		return fmt.Errorf("failed to start embedded WireGuard tunnel: %w", err)
	}

	t.mu.Lock()
	t.keyPair = clientKeyPair
	t.serverIP = serverInfo.PublicIP
	t.mu.Unlock()
	return nil
}

func (t *tunnelAdapter) Disconnect(_ context.Context) error {
	t.wgDev.Down()
	var err error
	if t.backend != nil {
		err = t.backend.CloseTunnel()
	}
	t.mu.Lock()
	t.serverIP = ""
	t.mu.Unlock()
	return err
}

func (t *tunnelAdapter) Status() wireguard.ConnectionStatus {
	t.mu.RLock()
	serverIP := t.serverIP
	t.mu.RUnlock()

	connected := t.wgDev.IsUp()
	sent, recv := t.wgDev.Stats()

	var lastHandshake time.Time
	if connected {
		lastHandshake = time.Now()
	}

	return wireguard.ConnectionStatus{
		Connected:     connected,
		ServerIP:      serverIP,
		BytesSent:     sent,
		BytesReceived: recv,
		LastHandshake: lastHandshake,
	}
}

func (t *tunnelAdapter) GetPublicKey() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.keyPair == nil {
		return ""
	}
	return t.keyPair.PublicKey.String()
}

// credentialAdapter adapts a native CredentialStore to credentials.Manager.
type credentialAdapter struct {
	store CredentialStore
}

func newCredentialAdapter(store CredentialStore) *credentialAdapter {
	return &credentialAdapter{store: store}
}

func (c *credentialAdapter) SaveAWS(_ context.Context, creds credentials.AWSCredentials) error {
	if c.store == nil {
		return errors.New("credential store is not configured")
	}
	return c.store.SaveAWS(creds.AccessKeyID, creds.SecretAccessKey)
}

func (c *credentialAdapter) LoadAWS(_ context.Context) (*credentials.AWSCredentials, error) {
	if c.store == nil {
		return nil, errors.New("credential store is not configured")
	}
	accessKey, err := c.store.LoadAWSAccessKeyID()
	if err != nil {
		return nil, err
	}
	secretKey, err := c.store.LoadAWSSecretAccessKey()
	if err != nil {
		return nil, err
	}
	if accessKey == "" && secretKey == "" {
		return nil, nil
	}
	return &credentials.AWSCredentials{
		AccessKeyID:     accessKey,
		SecretAccessKey: secretKey,
	}, nil
}

func (c *credentialAdapter) DeleteAWS(_ context.Context) error {
	if c.store == nil {
		return errors.New("credential store is not configured")
	}
	return c.store.DeleteAWS()
}

func (c *credentialAdapter) SaveHetzner(_ context.Context, creds credentials.HetznerCredentials) error {
	if c.store == nil {
		return errors.New("credential store is not configured")
	}
	return c.store.SaveHetzner(creds.APIToken)
}

func (c *credentialAdapter) LoadHetzner(_ context.Context) (*credentials.HetznerCredentials, error) {
	if c.store == nil {
		return nil, errors.New("credential store is not configured")
	}
	token, err := c.store.LoadHetzner()
	if err != nil {
		return nil, err
	}
	if token == "" {
		return nil, nil
	}
	return &credentials.HetznerCredentials{APIToken: token}, nil
}

func (c *credentialAdapter) DeleteHetzner(_ context.Context) error {
	if c.store == nil {
		return errors.New("credential store is not configured")
	}
	return c.store.DeleteHetzner()
}

func (c *credentialAdapter) HasCredentials(_ context.Context, providerName string) bool {
	if c.store == nil {
		return false
	}
	return c.store.HasCredentials(strings.ToLower(strings.TrimSpace(providerName)))
}

// logForwarder splits incoming log writes into lines and sends them to EventListener.
type logForwarder struct {
	mu       sync.Mutex
	listener EventListener
	buf      bytes.Buffer
}

func newLogForwarder(listener EventListener) *logForwarder {
	return &logForwarder{listener: listener}
}

func (l *logForwarder) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.listener == nil {
		return len(p), nil
	}

	l.buf.Write(p)
	for {
		line, err := l.buf.ReadString('\n')
		if err != nil {
			// Put back partial line
			l.buf.WriteString(line)
			break
		}
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			l.listener.OnLog(trimmed)
		}
	}
	return len(p), nil
}
