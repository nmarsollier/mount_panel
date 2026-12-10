package ui

import (
	"testing"

	"github.com/nmarsollier/mount_panel/internal/mount"
)

// TestAppBindingDelegation verifies the Wails binding delegates to the mount model.
// It uses a disconnected Mount (no hardware), so only the delegation — not the
// firmware behaviour — is exercised. This is a binding-contract test, not a
// frontend-to-backend integration test.
func TestAppBindingDelegation(t *testing.T) {
	m := mount.NewForTest(nil, 0, true, nil)
	mount.SetInstance(m)
	defer func() { mount.SetInstance(nil) }()

	a := NewApp()

	// Status delegates: a disconnected mount reports "disconnected".
	if st := a.Status(); st.Status != "disconnected" {
		t.Fatalf("Status() status = %q, want disconnected", st.Status)
	}

	// MoveAxisSpeed delegates: a disconnected mount returns errNotConnected.
	if err := a.MoveAxisSpeed(0.5, 0.5); err == nil {
		t.Fatal("MoveAxisSpeed() = nil, want errNotConnected on a disconnected mount")
	}

	// SetTracking("none") delegates to SetTracking(false): errNotConnected.
	if err := a.SetTracking("none"); err == nil {
		t.Fatal("SetTracking(none) = nil, want errNotConnected on a disconnected mount")
	}
}
