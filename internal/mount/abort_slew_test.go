package mount

import (
	"fmt"
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// stateRespFlags builds a 21-field STATE with an explicit execution state,
// maintained flag, per-axis component flags, position_uncertain, power,
// operation_id and termination_reason.
func stateRespFlags(id, state, maintained, moveRa, moveDec, pgRa, pgDec, posUncertain, power, opID, term int) string {
	return fmt.Sprintf("2,%d,0,%d,12.500000,-33.000000,%d,%d,%d,%d,%d,0,%d,%d,%d,0,%d,3,9999,0.000000000,0.000000000\n",
		id, state, maintained, moveRa, moveDec, pgRa, pgDec, posUncertain, power, opID, term)
}

func newAbortMount(t *testing.T, lines ...string) (*Mount, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(lines...)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, germanCaps())
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}
	return m, p
}

// Case 1: maintained tracking without corrections — preserve tracking, no command.
func TestAbortSlewMaintainedNoCorrections(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0))
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n" {
		t.Fatalf("wire = %q, want a single fresh STATE read (no motion command)", got)
	}
}

// Case 2: maintained tracking with a manual correction — cancel it, preserve tracking.
func TestAbortSlewMaintainedManualCorrection(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 2, 1, 1, 0, 0, 0, 0, 1, 42, 0), "10,2,0\n")
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n10,2,0,0\n" {
		t.Fatalf("wire = %q, want fresh STATE then MOVE_AXIS(0,0), no STOP/TRACKING_START", got)
	}
}

// Case 3: maintained tracking with a timed correction — STOP + safety-guarded restore.
func TestAbortSlewMaintainedTimedCorrection(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 1, 0, 0, 1, 42, 0),
		"13,2,0\n",
		stateRespFlags(3, 0, 0, 0, 0, 0, 0, 0, 1, 42, 2),
		"6,4,0\n",
	)
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n13,2\n2,3\n6,4,0.004178074,0,2.5\n" {
		t.Fatalf("wire = %q, want STOP then fresh STATE then TRACKING_START", got)
	}
}

// Case 4: manual-only continuous motion — stop completely, no restore.
func TestAbortSlewManualOnly(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 2, 0, 1, 0, 0, 0, 0, 1, 0, 0), "13,2,0\n")
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n13,2\n" {
		t.Fatalf("wire = %q, want fresh STATE then STOP, no TRACKING_START", got)
	}
}

// Cases 5/6: finite slew (SLEW_TO or SLEW_AND_TRACK positioning) — stop completely.
func TestAbortSlewFiniteSlew(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 1, 0, 0, 0, 0, 0, 0, 1, 0, 0), "13,2,0\n")
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n13,2\n" {
		t.Fatalf("wire = %q, want fresh STATE then STOP, no TRACKING_START", got)
	}
}

// Case 7: REST and PARKED — remain in the current state, no command.
func TestAbortSlewRestAndParked(t *testing.T) {
	for _, state := range []int{0, 3} {
		t.Run(fmt.Sprintf("state-%d", state), func(t *testing.T) {
			m, p := newAbortMount(t, stateRespFlags(1, state, 0, 0, 0, 0, 0, 0, 1, 0, 0))
			if err := m.AbortSlew(); err != nil {
				t.Fatalf("AbortSlew: %v", err)
			}
			if got := p.sent(); got != "2,1\n" {
				t.Fatalf("wire = %q, want a single fresh STATE read", got)
			}
		})
	}
}

// Case 8: the abort decision reads a fresh STATE, not a stale cached snapshot.
func TestAbortSlewPrerequisiteFresh(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0), stateRespFlags(2, 2, 0, 0, 0, 0, 0, 0, 1, 0, 0), "13,3,0\n")
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n2,2\n13,3\n" {
		t.Fatalf("wire = %q, want cached STATE, fresh STATE, then STOP (no TRACKING_START)", got)
	}
}

// Cases 10/11: LIMIT and FAULT termination — never restore tracking.
func TestAbortSlewSafetyTermination(t *testing.T) {
	for _, term := range []int{3, 4} { // 3 = limit, 4 = fault
		t.Run(fmt.Sprintf("term-%d", term), func(t *testing.T) {
			m, p := newAbortMount(t,
				stateRespFlags(1, 2, 1, 0, 0, 1, 0, 0, 1, 42, 0),
				"13,2,0\n",
				stateRespFlags(3, 0, 0, 0, 0, 0, 0, 0, 1, 42, term),
			)
			if err := m.AbortSlew(); err != nil {
				t.Fatalf("AbortSlew: %v", err)
			}
			if got := p.sent(); got != "2,1\n13,2\n2,3\n" {
				t.Fatalf("wire = %q, want STOP then fresh STATE, no TRACKING_START after termination", got)
			}
		})
	}
}

// Case 12: position uncertainty after STOP — never restore tracking.
func TestAbortSlewPositionUncertain(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 1, 0, 0, 1, 42, 0),
		"13,2,0\n",
		stateRespFlags(3, 0, 0, 0, 0, 0, 0, 1, 1, 42, 2),
	)
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n13,2\n2,3\n" {
		t.Fatalf("wire = %q, want STOP then fresh STATE, no TRACKING_START when uncertain", got)
	}
}

// Case 15: TRACKING_START restoration failure is surfaced, not silent.
func TestAbortSlewFailedRestore(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 1, 0, 0, 1, 42, 0),
		"13,2,0\n",
		stateRespFlags(3, 0, 0, 0, 0, 0, 0, 0, 1, 42, 2),
		"6,4,11\n", // TRACKING_START → INVALID_STATE
	)
	if err := m.AbortSlew(); err == nil {
		t.Fatal("AbortSlew did not surface the TRACKING_START failure")
	}
	if got := p.sent(); got != "2,1\n13,2\n2,3\n6,4,0.004178074,0,2.5\n" {
		t.Fatalf("wire = %q", got)
	}
}

// Case 13: ambiguous STOP completion — surface the error, never restore tracking.
func TestAbortSlewAmbiguousStop(t *testing.T) {
	m, p := newAbortMount(t, stateRespFlags(1, 2, 1, 0, 0, 1, 0, 0, 1, 42, 0))
	if err := m.AbortSlew(); err == nil {
		t.Fatal("AbortSlew did not surface the ambiguous STOP failure")
	}
	if got := p.sent(); got != "2,1\n13,2\n" {
		t.Fatalf("wire = %q, want fresh STATE then STOP, no TRACKING_START", got)
	}
}

// Power loss before potential restoration — no TRACKING_START.
func TestAbortSlewPowerLoss(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 1, 0, 0, 1, 42, 0),
		"13,2,0\n",
		stateRespFlags(3, 0, 0, 0, 0, 0, 0, 0, 0, 42, 2), // power lost
	)
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n13,2\n2,3\n" {
		t.Fatalf("wire = %q, want no TRACKING_START (power loss)", got)
	}
}

// Principal lifecycle mismatch — an unrelated operation's termination is not
// evidence of safe restoration.
func TestAbortSlewLifecycleMismatch(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 1, 0, 0, 1, 42, 0),
		"13,2,0\n",
		stateRespFlags(3, 0, 0, 0, 0, 0, 0, 0, 1, 99, 2), // operation_id changed
	)
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n13,2\n2,3\n" {
		t.Fatalf("wire = %q, want no TRACKING_START (lifecycle mismatch)", got)
	}
}

// Partial manual cancellation: RA succeeds, DEC fails — STATE is invalidated and the
// error surfaced; the DEC command is not re-issued.
func TestAbortSlewPartialManualCancellation(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 1, 1, 0, 0, 0, 1, 42, 0), // both manual axes active
		"10,2,0\n", // RA cancel succeeds
		// DEC cancel (id 3) has no response → transport error
	)
	if err := m.AbortSlew(); err == nil {
		t.Fatal("AbortSlew did not surface the DEC cancellation failure")
	}
	if got := p.sent(); got != "2,1\n10,2,0,0\n10,3,1,0\n" {
		t.Fatalf("wire = %q, want RA then DEC MOVE_AXIS cancellation, no retry", got)
	}
}
