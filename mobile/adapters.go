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
// android.net.VpnService + com.wireguard.android:tunnel) to bring the local
// WireGuard tunnel up and down.
type TunnelBackend interface {
	// Connect activates the WireGuard tunnel using the generated INI config.
	Connect(wgConfigINI string, serverIP string) error
	// Disconnect deactivates the active WireGuard tunnel.
	Disconnect() error
	// IsConnected reports whether the tunnel is currently up.
	IsConnected() bool
	// BytesSent returns total bytes transmitted through the tunnel.
	BytesSent() int64
	// BytesReceived returns total bytes received through the tunnel.
	BytesReceived() int64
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

// tunnelAdapter adapts a native TunnelBackend to wireguard.Client.
type tunnelAdapter struct {
	mu       sync.RWMutex
	backend  TunnelBackend
	keyPair  *wireguard.KeyPair
	serverIP string
}

func newTunnelAdapter(backend TunnelBackend) *tunnelAdapter {
	return &tunnelAdapter{backend: backend}
}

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
	wgCfg.PrivateKey = clientKeyPair.PrivateKey.String()
	wgCfg.ServerPublicKey = serverInfo.ServerPublicKey
	wgCfg.ServerEndpoint = fmt.Sprintf("%s:%d", serverInfo.PublicIP, serverInfo.WireGuardPort)

	iniContent, err := wgCfg.Generate()
	if err != nil {
		return fmt.Errorf("failed to generate WireGuard config: %w", err)
	}

	if err := t.backend.Connect(iniContent, serverInfo.PublicIP); err != nil {
		return fmt.Errorf("native tunnel connect failed: %w", err)
	}

	t.mu.Lock()
	t.keyPair = clientKeyPair
	t.serverIP = serverInfo.PublicIP
	t.mu.Unlock()
	return nil
}

func (t *tunnelAdapter) Disconnect(_ context.Context) error {
	if t.backend == nil {
		return nil
	}
	err := t.backend.Disconnect()
	t.mu.Lock()
	t.serverIP = ""
	t.mu.Unlock()
	return err
}

func (t *tunnelAdapter) Status() wireguard.ConnectionStatus {
	t.mu.RLock()
	serverIP := t.serverIP
	backend := t.backend
	t.mu.RUnlock()

	if backend == nil {
		return wireguard.ConnectionStatus{}
	}

	connected := backend.IsConnected()
	sent := backend.BytesSent()
	if sent < 0 {
		sent = 0
	}
	recv := backend.BytesReceived()
	if recv < 0 {
		recv = 0
	}

	var lastHandshake time.Time
	if connected {
		lastHandshake = time.Now()
	}

	return wireguard.ConnectionStatus{
		Connected:     connected,
		ServerIP:      serverIP,
		BytesSent:     uint64(sent),
		BytesReceived: uint64(recv),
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
