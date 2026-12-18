package ui

import (
	"testing"

	"github.com/nmarsollier/mount_panel/internal/dual_scope"
)

func TestDualScopeFlipFork(t *testing.T) {
	// A fork (Polar) never flips, and that is reliably known without any mount.
	flipped, known := dualScopeFlip(dual_scope.Calibration{AlignmentMode: "Polar"}, 90, -30)
	if flipped || !known {
		t.Fatalf("flip = %v/%v, want false/true for a fork", flipped, known)
	}
}

func TestDualScopeFlipUnknownWhenUnavailable(t *testing.T) {
	// A German equatorial whose destination side cannot be determined (here: no
	// connected mount) is reported as unknown, never silently assumed.
	cal := dual_scope.Calibration{AlignmentMode: "GermanPolar", SideOfPier: "pierWest"}
	flipped, known := dualScopeFlip(cal, 90, -30)
	if flipped || known {
		t.Fatalf("flip = %v/%v, want false/false when the mount planner is unavailable", flipped, known)
	}
}

func TestDualScopeFlipUnknownGeometry(t *testing.T) {
	flipped, known := dualScopeFlip(dual_scope.Calibration{AlignmentMode: "AltAz"}, 90, -30)
	if flipped || known {
		t.Fatalf("flip = %v/%v, want false/false for an unknown geometry", flipped, known)
	}
}

func TestNinaControlsOurMount(t *testing.T) {
	if ninaControlsOurMount(dual_scope.Calibration{}) {
		t.Fatal("empty recorded identity must never verify as our mount")
	}
	if !ninaControlsOurMount(dual_scope.Calibration{MountName: "NRM TELESCOPE"}) {
		t.Fatal("matching telescope name should verify as our mount")
	}
	if !ninaControlsOurMount(dual_scope.Calibration{MountDeviceId: "nrm-telescope"}) {
		t.Fatal("matching telescope unique id should verify as our mount")
	}
	if ninaControlsOurMount(dual_scope.Calibration{MountName: "Some Other Telescope"}) {
		t.Fatal("mismatched identity must not verify as our mount")
	}
}

func TestDualScopeSendAdjustedRefusesUnknownFlip(t *testing.T) {
	a := &App{}
	err := a.DualScopeSendAdjusted(dual_scope.Calibration{}, "http://127.0.0.1:1888", 90, -30, false, false)
	if err == nil {
		t.Fatal("send with an unknown flip succeeded, want error")
	}
}
