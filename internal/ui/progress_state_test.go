package ui

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"testing"
)

func TestOperationTypeLabels(t *testing.T) {
	tests := []struct {
		op          OperationType
		wantString  string
		wantTitle   string
		wantRunning string
		wantFailed  string
	}{
		{
			op:          OperationConnect,
			wantString:  "Connect",
			wantTitle:   "My Own VPN - Connecting",
			wantRunning: "Connecting to VPN...",
			wantFailed:  "Connection Failed",
		},
		{
			op:          OperationDisconnect,
			wantString:  "Disconnect",
			wantTitle:   "My Own VPN - Disconnecting",
			wantRunning: "Disconnecting from VPN...",
			wantFailed:  "Disconnection Failed",
		},
		{
			op:          OperationType(99),
			wantString:  "Operation",
			wantTitle:   "My Own VPN - Progress",
			wantRunning: "Working...",
			wantFailed:  "Operation Failed",
		},
	}

	for _, tt := range tests {
		if got := tt.op.String(); got != tt.wantString {
			t.Errorf("String() = %q, want %q", got, tt.wantString)
		}
		if got := tt.op.WindowTitle(); got != tt.wantTitle {
			t.Errorf("WindowTitle() = %q, want %q", got, tt.wantTitle)
		}
		if got := tt.op.RunningHeader(); got != tt.wantRunning {
			t.Errorf("RunningHeader() = %q, want %q", got, tt.wantRunning)
		}
		if got := tt.op.FailedHeader(); got != tt.wantFailed {
			t.Errorf("FailedHeader() = %q, want %q", got, tt.wantFailed)
		}
	}
}

func TestProgressState_Lifecycle(t *testing.T) {
	var st progressState

	// Idle state ignores messages
	if st.appendMessage("ignored") {
		t.Error("expected idle state to ignore messages")
	}

	// Start opens panel and resets messages
	st.start(OperationConnect)
	if !st.visible || st.status != ProgressRunning {
		t.Fatalf("after start: visible=%v status=%v, want true/Running", st.visible, st.status)
	}

	if !st.appendMessage("  Step 1: Creating VPC  ") {
		t.Error("expected message to be appended while running")
	}
	if st.appendMessage("   ") {
		t.Error("expected blank message to be ignored")
	}
	if !st.appendMessage("Step 2: Launching instance") {
		t.Error("expected second message to be appended")
	}

	wantText := "Step 1: Creating VPC\nStep 2: Launching instance"
	if got := st.formattedMessages(); got != wantText {
		t.Errorf("formattedMessages() = %q, want %q", got, wantText)
	}

	// Succeed hides panel and stops capturing
	st.succeed()
	if st.visible || st.status != ProgressSucceeded {
		t.Fatalf("after succeed: visible=%v status=%v, want false/Succeeded", st.visible, st.status)
	}
	if st.appendMessage("after success") {
		t.Error("expected succeeded state to ignore messages")
	}

	// Start a new operation clears previous messages
	st.start(OperationDisconnect)
	if len(st.messages) != 0 {
		t.Errorf("expected start to clear previous messages, got %v", st.messages)
	}
	st.appendMessage("Disconnecting WireGuard...")
	st.fail("failed to delete instance")

	if !st.visible || st.status != ProgressFailed {
		t.Fatalf("after fail: visible=%v status=%v, want true/Failed", st.visible, st.status)
	}
	if st.errorMessage != "failed to delete instance" {
		t.Errorf("errorMessage = %q, want %q", st.errorMessage, "failed to delete instance")
	}

	// Cleanup logs arriving while failed panel is visible are still recorded
	if !st.appendMessage("Cleanup finished") {
		t.Error("expected cleanup message to be appended while failed panel is visible")
	}

	// Once hidden, messages are no longer recorded
	st.hide()
	if st.visible {
		t.Error("expected panel to be hidden after hide()")
	}
	if st.appendMessage("after hide") {
		t.Error("expected hidden failed panel to ignore messages")
	}
}

func TestProgressState_MessageCap(t *testing.T) {
	var st progressState
	st.start(OperationConnect)

	total := maxProgressMessages + 25
	for i := 0; i < total; i++ {
		st.appendMessage(fmt.Sprintf("line %d", i))
	}

	msgs := st.snapshotMessages()
	if len(msgs) != maxProgressMessages {
		t.Fatalf("len(messages) = %d, want %d", len(msgs), maxProgressMessages)
	}
	if msgs[0] != "line 25" {
		t.Errorf("oldest message = %q, want %q", msgs[0], "line 25")
	}
	wantLast := fmt.Sprintf("line %d", total-1)
	if msgs[len(msgs)-1] != wantLast {
		t.Errorf("newest message = %q, want %q", msgs[len(msgs)-1], wantLast)
	}
}

func TestProgressLogWriter_LineSplittingAndFormatting(t *testing.T) {
	var mu sync.Mutex
	var got []string

	w := NewProgressLogWriter(func(line string) {
		mu.Lock()
		got = append(got, line)
		mu.Unlock()
	})

	// Partial writes across multiple Write calls
	_, _ = w.Write([]byte("2026/12/17 19:10:24 [aws] Step 1/5: "))
	_, _ = w.Write([]byte("Creating networking...\n2026/12/17 19:10:25 [aws] Created VPC\n"))
	_, _ = w.Write([]byte("plain message\n\n"))

	mu.Lock()
	defer mu.Unlock()
	want := []string{
		"[19:10:24] [aws] Step 1/5: Creating networking...",
		"[19:10:25] [aws] Created VPC",
		"plain message",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestProgressLogWriter_WithStdLoggerAndConcurrency(t *testing.T) {
	var mu sync.Mutex
	var lines []string

	w := NewProgressLogWriter(func(line string) {
		mu.Lock()
		lines = append(lines, line)
		mu.Unlock()
	})
	logger := log.New(w, "", log.LstdFlags)

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			logger.Printf("[worker-%d] progress step", id)
		}(i)
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(lines) != 10 {
		t.Fatalf("got %d lines, want 10", len(lines))
	}
	for _, line := range lines {
		if !strings.Contains(line, "progress step") {
			t.Errorf("unexpected log line: %q", line)
		}
	}
}
