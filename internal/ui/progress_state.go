package ui

import (
	"bytes"
	"strings"
	"sync"
)

// OperationType identifies whether the progress panel is tracking a Connect or
// Disconnect operation.
type OperationType int

const (
	// OperationConnect represents a VPN connect/provisioning operation.
	OperationConnect OperationType = iota
	// OperationDisconnect represents a VPN disconnect/deprovisioning operation.
	OperationDisconnect
)

// String returns a human-readable name for the operation.
func (o OperationType) String() string {
	switch o {
	case OperationConnect:
		return "Connect"
	case OperationDisconnect:
		return "Disconnect"
	default:
		return "Operation"
	}
}

// WindowTitle returns the Fyne window title for the operation.
func (o OperationType) WindowTitle() string {
	switch o {
	case OperationConnect:
		return "My Own VPN - Connecting"
	case OperationDisconnect:
		return "My Own VPN - Disconnecting"
	default:
		return "My Own VPN - Progress"
	}
}

// RunningHeader returns the header text shown while the operation is running.
func (o OperationType) RunningHeader() string {
	switch o {
	case OperationConnect:
		return "Connecting to VPN..."
	case OperationDisconnect:
		return "Disconnecting from VPN..."
	default:
		return "Working..."
	}
}

// FailedHeader returns the header text shown when the operation fails.
func (o OperationType) FailedHeader() string {
	switch o {
	case OperationConnect:
		return "Connection Failed"
	case OperationDisconnect:
		return "Disconnection Failed"
	default:
		return "Operation Failed"
	}
}

// ProgressStatus represents the lifecycle state of the progress panel.
type ProgressStatus int

const (
	// ProgressIdle indicates no operation has started yet.
	ProgressIdle ProgressStatus = iota
	// ProgressRunning indicates an operation is currently in progress.
	ProgressRunning
	// ProgressSucceeded indicates the last operation completed successfully.
	ProgressSucceeded
	// ProgressFailed indicates the last operation failed.
	ProgressFailed
)

// maxProgressMessages caps the number of retained log lines so memory usage
// remains bounded even on very long operations.
const maxProgressMessages = 500

// progressState holds the build-tag-independent state of a ProgressWindow.
type progressState struct {
	operation    OperationType
	status       ProgressStatus
	messages     []string
	errorMessage string
	visible      bool
}

func (s *progressState) start(op OperationType) {
	s.operation = op
	s.status = ProgressRunning
	s.messages = nil
	s.errorMessage = ""
	s.visible = true
}

// appendMessage appends a non-empty trimmed message if the panel is actively
// tracking an operation (running, or failed and still visible for cleanup logs).
// Returns true if the message was recorded.
func (s *progressState) appendMessage(msg string) bool {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return false
	}
	if s.status != ProgressRunning && (s.status != ProgressFailed || !s.visible) {
		return false
	}
	if len(s.messages) >= maxProgressMessages {
		// Drop the oldest line to stay within the cap.
		copy(s.messages, s.messages[1:])
		s.messages[len(s.messages)-1] = msg
	} else {
		s.messages = append(s.messages, msg)
	}
	return true
}

func (s *progressState) succeed() {
	s.status = ProgressSucceeded
	s.errorMessage = ""
	s.visible = false
}

func (s *progressState) fail(errMsg string) {
	s.status = ProgressFailed
	s.errorMessage = strings.TrimSpace(errMsg)
	s.visible = true
}

func (s *progressState) hide() {
	s.visible = false
}

func (s *progressState) formattedMessages() string {
	return strings.Join(s.messages, "\n")
}

func (s *progressState) snapshotMessages() []string {
	out := make([]string, len(s.messages))
	copy(out, s.messages)
	return out
}

// ProgressLogWriter is a thread-safe io.Writer that splits incoming log output
// into lines, normalizes standard library log timestamps for compact display,
// and forwards each line to a callback.
type ProgressLogWriter struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	onLine func(string)
}

// NewProgressLogWriter creates a ProgressLogWriter that invokes onLine for
// every complete non-empty line written to it.
func NewProgressLogWriter(onLine func(string)) *ProgressLogWriter {
	return &ProgressLogWriter{onLine: onLine}
}

// Write implements io.Writer. It never returns an error so it can be safely
// combined with os.Stderr via io.MultiWriter.
func (w *ProgressLogWriter) Write(p []byte) (int, error) {
	var lines []string

	w.mu.Lock()
	w.buf.Write(p)
	for {
		data := w.buf.Bytes()
		idx := bytes.IndexByte(data, '\n')
		if idx < 0 {
			break
		}
		raw := string(data[:idx])
		w.buf.Next(idx + 1)
		if cleaned := formatLogLine(raw); cleaned != "" {
			lines = append(lines, cleaned)
		}
	}
	cb := w.onLine
	w.mu.Unlock()

	if cb != nil {
		for _, line := range lines {
			cb(line)
		}
	}
	return len(p), nil
}

// formatLogLine cleans a log line for display in the progress panel.
// Standard Go log lines start with "YYYY/MM/DD HH:MM:SS "; this strips the
// date portion and formats the time as "[HH:MM:SS] " for readability.
func formatLogLine(line string) string {
	line = strings.TrimSpace(line)
	if line == "" {
		return ""
	}
	// Check for standard log prefix "YYYY/MM/DD HH:MM:SS " (20 chars)
	if len(line) > 20 &&
		line[4] == '/' && line[7] == '/' && line[10] == ' ' &&
		line[13] == ':' && line[16] == ':' && line[19] == ' ' {
		timePart := line[11:19]
		rest := strings.TrimSpace(line[20:])
		if rest == "" {
			return ""
		}
		return "[" + timePart + "] " + rest
	}
	return line
}
