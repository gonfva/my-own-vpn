package mobile

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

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
