package mobile

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const activeSessionFile = "active_session.json"

// activeSession records minimal non-sensitive metadata about an in-flight or
// running cloud VPN session so that if Android kills the app process, the next
// launch can detect and clean up any orphaned cloud VM.
type activeSession struct {
	Provider  string    `json:"provider"`
	Region    string    `json:"region"`
	StartedAt time.Time `json:"started_at"`
}

func activeSessionPath(dataDir string) string {
	return filepath.Join(dataDir, activeSessionFile)
}

func saveActiveSession(dataDir string, s activeSession) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("failed to create data dir: %w", err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal active session: %w", err)
	}
	path := activeSessionPath(dataDir)
	// #nosec G306 -- Restrictive permissions on session state file
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("failed to write active session: %w", err)
	}
	return nil
}

func loadActiveSession(dataDir string) (*activeSession, error) {
	path := activeSessionPath(dataDir)
	// #nosec G304 -- Path is constructed from app dataDir and constant filename
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read active session: %w", err)
	}
	var s activeSession
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("failed to parse active session: %w", err)
	}
	return &s, nil
}

func clearActiveSession(dataDir string) error {
	path := activeSessionPath(dataDir)
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
