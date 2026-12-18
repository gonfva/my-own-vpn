//go:build linux || android

package mobile

import (
	"encoding/hex"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// embeddedWGDevice wraps a userspace wireguard-go device running in the same
// Go runtime as the rest of the mobile engine, avoiding the fatal dual-Go-runtime
// crash (golang/go#35744) caused by loading libwg-go.so alongside libgojni.so.
type embeddedWGDevice struct {
	mu  sync.Mutex
	dev *device.Device
}

func newEmbeddedWGDevice() *embeddedWGDevice {
	return &embeddedWGDevice{}
}

// Up creates a wireguard-go Device on the given Android VpnService TUN file
// descriptor, applies the WireGuard UAPI configuration, and brings the tunnel up.
func (w *embeddedWGDevice) Up(tunFD int, privateKeyB64, serverPublicKeyB64, endpoint string, allowedIPs []string) error {
	if tunFD < 0 {
		return fmt.Errorf("invalid TUN file descriptor: %d", tunFD)
	}

	uapiConfig, err := buildUAPIConfig(privateKeyB64, serverPublicKeyB64, endpoint, allowedIPs)
	if err != nil {
		return err
	}

	tunDev, name, err := tun.CreateUnmonitoredTUNFromFD(tunFD)
	if err != nil {
		return fmt.Errorf("failed to create TUN from fd %d: %w", tunFD, err)
	}

	logger := &device.Logger{
		Verbosef: func(format string, args ...any) {},
		Errorf: func(format string, args ...any) {
			log.Printf("[wg-go:%s] ERROR: "+format, append([]any{name}, args...)...)
		},
	}

	dev := device.NewDevice(tunDev, conn.NewDefaultBind(), logger)
	if err := dev.IpcSet(uapiConfig); err != nil {
		dev.Close()
		return fmt.Errorf("failed to configure WireGuard device: %w", err)
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return fmt.Errorf("failed to bring up WireGuard device: %w", err)
	}

	w.mu.Lock()
	old := w.dev
	w.dev = dev
	w.mu.Unlock()

	if old != nil {
		old.Close()
	}

	log.Printf("[wg-go] Tunnel %s is UP (endpoint %s)", name, endpoint)
	return nil
}

// Down shuts down and closes the active wireguard-go Device (which also closes
// the underlying TUN file descriptor).
func (w *embeddedWGDevice) Down() {
	w.mu.Lock()
	dev := w.dev
	w.dev = nil
	w.mu.Unlock()

	if dev != nil {
		dev.Close()
	}
}

// IsUp reports whether a wireguard-go Device is currently active.
func (w *embeddedWGDevice) IsUp() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.dev != nil
}

// Stats queries wireguard-go's UAPI for cumulative transmitted and received bytes.
func (w *embeddedWGDevice) Stats() (txBytes, rxBytes uint64) {
	w.mu.Lock()
	dev := w.dev
	w.mu.Unlock()

	if dev == nil {
		return 0, 0
	}
	ipc, err := dev.IpcGet()
	if err != nil {
		return 0, 0
	}
	return parseIpcStats(ipc)
}

func buildUAPIConfig(privateKeyB64, serverPublicKeyB64, endpoint string, allowedIPs []string) (string, error) {
	privKey, err := wgtypes.ParseKey(strings.TrimSpace(privateKeyB64))
	if err != nil {
		return "", fmt.Errorf("invalid client private key: %w", err)
	}
	pubKey, err := wgtypes.ParseKey(strings.TrimSpace(serverPublicKeyB64))
	if err != nil {
		return "", fmt.Errorf("invalid server public key: %w", err)
	}

	var b strings.Builder
	b.WriteString("private_key=")
	b.WriteString(hex.EncodeToString(privKey[:]))
	b.WriteString("\n")
	b.WriteString("replace_peers=true\n")
	b.WriteString("public_key=")
	b.WriteString(hex.EncodeToString(pubKey[:]))
	b.WriteString("\n")
	b.WriteString("endpoint=")
	b.WriteString(strings.TrimSpace(endpoint))
	b.WriteString("\n")
	for _, cidr := range allowedIPs {
		cidr = strings.TrimSpace(cidr)
		if cidr != "" {
			b.WriteString("allowed_ip=")
			b.WriteString(cidr)
			b.WriteString("\n")
		}
	}
	b.WriteString("persistent_keepalive_interval=25\n")
	return b.String(), nil
}

func parseIpcStats(ipc string) (txBytes, rxBytes uint64) {
	for _, line := range strings.Split(ipc, "\n") {
		if v, ok := strings.CutPrefix(line, "tx_bytes="); ok {
			if n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64); err == nil {
				txBytes += n
			}
		} else if v, ok := strings.CutPrefix(line, "rx_bytes="); ok {
			if n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64); err == nil {
				rxBytes += n
			}
		}
	}
	return txBytes, rxBytes
}
