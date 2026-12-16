package provider

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestValidateWireGuardPublicKey(t *testing.T) {
	valid := base64.StdEncoding.EncodeToString(make([]byte, 32))

	tests := []struct {
		name    string
		key     string
		wantErr bool
	}{
		{"valid", valid, false},
		{"empty", "", true},
		{"too short", base64.StdEncoding.EncodeToString(make([]byte, 31)), true},
		{"too long", base64.StdEncoding.EncodeToString(make([]byte, 33)), true},
		{"not base64", strings.Repeat("!", 44), true},
		{"shell injection", valid + "\n$(reboot)", true},
		{"heredoc terminator", "WGEOF", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateWireGuardPublicKey(tt.key)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateWireGuardPublicKey(%q) error = %v, wantErr %v", tt.key, err, tt.wantErr)
			}
		})
	}
}
