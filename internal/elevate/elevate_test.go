package elevate

import (
	"runtime"
	"strings"
	"testing"
)

func TestEnsureNoOpOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Ensure would show a UAC prompt on Windows")
	}
	exit, err := Ensure()
	if exit || err != nil {
		t.Fatalf("Ensure() = (%v, %v), want (false, nil)", exit, err)
	}
}

func TestRequiredMessageMentionsAdministrator(t *testing.T) {
	if !strings.Contains(requiredMessage, "administrator") {
		t.Errorf("requiredMessage should tell the user administrator rights are needed: %q", requiredMessage)
	}
}
