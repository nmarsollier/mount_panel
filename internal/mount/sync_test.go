package mount

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// newSyncMount builds a German Mount over the scripted transport with caps and a
// configured site, so SyncToCoordinates can establish a reference.
func newSyncMount(t *testing.T, lines ...string) (*Mount, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(lines...)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, germanCaps())
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}
	return m, p
}

// syncStateResp builds an 24-field STATE response with explicit state and flags
// (position_uncertain and power are configurable; boot 9999, config_rev 3).
func syncStateResp(id, state, maintained, moveRa, moveDec, pulseRa, pulseDec, uncertain int) string {
	return fmt.Sprintf("2,%d,0,%d,12.500000,-33.000000,%d,%d,%d,%d,%d,0,%d,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n",
		id, state, maintained, moveRa, moveDec, pulseRa, pulseDec, uncertain)
}

// assertOnlyStateCommands asserts the recorded wire traffic is exactly the expected
// number of fresh STATE reads (the allowlist): Sync must issue no other command, and
// must never mutate the canonical mechanical reference (R26).
func assertOnlyStateCommands(t *testing.T, p *scriptedPort, wantState int) {
	t.Helper()
	statePrefix := fmt.Sprint(mountproto.CmdState) + ","
	stateCount := 0
	for _, line := range strings.Split(p.sent(), "\n") {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, statePrefix) {
			t.Fatalf("sync issued an unexpected command: %s", line)
		}
		stateCount++
	}
	if stateCount != wantState {
		t.Fatalf("sync issued %d STATE commands, want %d", stateCount, wantState)
	}
}

// TestSyncToCoordinatesEstablishes verifies a successful sync establishes the
// reference and publishes the target coordinates and validity flags.
func TestSyncToCoordinatesEstablishes(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3))

	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatalf("SyncToCoordinates: %v", err)
	}
	if m.sync == nil || m.sync.identity {
		t.Fatal("reference not established")
	}
	if m.targetRa != 6.0 || m.targetDec != -50.0 {
		t.Fatalf("target = (%v, %v), want (6, -50)", m.targetRa, m.targetDec)
	}
	if !m.targetRaSet || !m.targetDecSet {
		t.Fatal("target validity flags not set")
	}
}

// TestSyncForwardReportsReference verifies the reconstructed coordinates agree with
// the synchronization direction (forward correction).
func TestSyncForwardReportsReference(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3))

	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatalf("SyncToCoordinates: %v", err)
	}
	ra, err := m.RightAscension()
	if err != nil {
		t.Fatal(err)
	}
	dec, err := m.Declination()
	if err != nil {
		t.Fatal(err)
	}
	if sep := angularSeparationDeg(ra, dec, 6.0, -50.0); sep > 0.01 {
		t.Fatalf("reported separation %.4f° from reference, want < 0.01°", sep)
	}
}

// TestSyncReplacesReference verifies a second sync replaces (never accumulates) the
// first reference.
func TestSyncReplacesReference(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3), stateResp(3, 0, 0, 3))

	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.SyncToCoordinates(12.0, 20.0); err != nil {
		t.Fatal(err)
	}
	ra, err := m.RightAscension()
	if err != nil {
		t.Fatal(err)
	}
	dec, err := m.Declination()
	if err != nil {
		t.Fatal(err)
	}
	if sep := angularSeparationDeg(ra, dec, 12.0, 20.0); sep > 0.01 {
		t.Fatalf("second sync not applied: separation %.4f° from (12, 20)", sep)
	}
}

// TestSyncRejectedPreserves verifies a rejected sync preserves the previous reference.
func TestSyncRejectedPreserves(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3), stateResp(2, 3, 0, 3)) // ready then parked

	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	ref := m.sync
	if err := m.SyncToCoordinates(12.0, 20.0); err == nil {
		t.Fatal("parked sync accepted")
	}
	if m.sync != ref {
		t.Fatal("rejected sync changed the reference")
	}
}

// TestSyncRejectsOperationalStates verifies Sync rejects parked, error, uncertain,
// slewing, manual and pulse-guide states (C04–C11).
func TestSyncRejectsOperationalStates(t *testing.T) {
	cases := []struct {
		name string
		resp string
	}{
		{"parked", stateResp(1, 3, 0, 3)},
		{"error", stateResp(1, 4, 0, 3)},
		{"slewing", stateResp(1, 1, 0, 3)},
		{"manual_ra", syncStateResp(1, 2, 1, 1, 0, 0, 0, 0)},
		{"manual_dec", syncStateResp(1, 2, 1, 0, 1, 0, 0, 0)},
		{"pulse_ra", syncStateResp(1, 2, 1, 0, 0, 1, 0, 0)},
		{"pulse_dec", syncStateResp(1, 2, 1, 0, 0, 0, 1, 0)},
		{"uncertain", syncStateResp(1, 0, 0, 0, 0, 0, 0, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := newSyncMount(t, tc.resp)
			if err := m.SyncToCoordinates(6.0, -50.0); err == nil {
				t.Fatal("sync accepted in a rejected state")
			}
			if m.sync != nil {
				t.Fatal("rejected sync established a reference")
			}
		})
	}
}

// TestSyncTrackingPermitted verifies maintained tracking is not a rejection and the
// sync issues no motion command.
func TestSyncTrackingPermitted(t *testing.T) {
	m, p := newSyncMount(t, stateResp(1, 2, 1, 3)) // tracking, maintained

	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatalf("sync during maintained tracking rejected: %v", err)
	}
	if m.sync == nil {
		t.Fatal("reference not established")
	}
	assertOnlyStateCommands(t, p, 1)
}

// TestSyncNoSiteRejected verifies a missing site is an operational rejection.
func TestSyncNoSiteRejected(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3))
	m.site = siteLocation{}

	err := m.SyncToCoordinates(6.0, -50.0)
	if err == nil {
		t.Fatal("sync accepted without a site")
	}
	if m.sync != nil {
		t.Fatal("no-site sync established a reference")
	}
}

// TestSyncInvalidCoordinates verifies out-of-range and non-finite coordinates are
// rejected without a reference.
func TestSyncInvalidCoordinates(t *testing.T) {
	cases := [][2]float64{{-1, 0}, {24, 0}, {0, -91}, {0, 91}}
	for _, c := range cases {
		m, _ := newSyncMount(t) // no STATE needed: rejected before the round-trip
		if err := m.SyncToCoordinates(c[0], c[1]); err == nil {
			t.Fatalf("invalid coordinates (%v, %v) accepted", c[0], c[1])
		}
	}
}

// TestSyncNoFirmwareCommand verifies a successful sync issues only a STATE read and
// never a motion or firmware-mutation command (B11).
func TestSyncNoFirmwareCommand(t *testing.T) {
	m, p := newSyncMount(t, stateResp(1, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	assertOnlyStateCommands(t, p, 1)
}

// TestSyncInvalidatedOnUTCAndDisconnect verifies UTC change and session
// disconnection clear the reference (E01, E10).
func TestSyncInvalidatedOnUTCAndDisconnect(t *testing.T) {
	t.Run("utc", func(t *testing.T) {
		m, _ := newSyncMount(t, stateResp(1, 0, 0, 3))
		if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
			t.Fatal(err)
		}
		if err := m.SetUTCDate("2026-09-28T02:00:00Z"); err != nil {
			t.Fatal(err)
		}
		if m.sync != nil {
			t.Fatal("reference not invalidated on UTC change")
		}
	})
	t.Run("disconnect", func(t *testing.T) {
		m, _ := newSyncMount(t, stateResp(1, 0, 0, 3))
		if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
			t.Fatal(err)
		}
		m.Disconnect()
		if m.sync != nil {
			t.Fatal("reference not invalidated on disconnect")
		}
	})
}

// TestSyncToTargetRequiresBothCoords verifies SyncToTarget needs a complete target.
func TestSyncToTargetRequiresBothCoords(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3))
	m.mu.Lock()
	m.targetRa, m.targetRaSet = 6.0, true // only RA set
	m.mu.Unlock()

	if err := m.SyncToTarget(); err != ErrTargetNotSet {
		t.Fatalf("SyncToTarget error = %v, want ErrTargetNotSet", err)
	}
}

// TestSyncTargetZeroAccepted verifies RA=0, DEC=0 is a valid configured target.
func TestSyncTargetZeroAccepted(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3))
	m.mu.Lock()
	m.targetRa, m.targetDec = 0, 0
	m.targetRaSet, m.targetDecSet = true, true
	m.mu.Unlock()

	if err := m.SyncToTarget(); err != nil {
		t.Fatalf("SyncToTarget(0, 0) rejected: %v", err)
	}
	if m.sync == nil {
		t.Fatal("zero target sync did not establish a reference")
	}
}

// syncStateRespDec builds a ready STATE with the given mechanical DEC position, so
// German east (dec≥0) and west (dec<0) pier sides can be exercised.
func syncStateRespDec(id int, decDeg float64) string {
	return fmt.Sprintf("2,%d,0,0,12.500000,%.6f,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n", id, decDeg)
}

// TestGermanSyncEastWest verifies synchronization establishes and reports correctly
// on both German pier-side configurations (F01/F02).
func TestGermanSyncEastWest(t *testing.T) {
	for _, tc := range []struct {
		name string
		dec  float64
	}{{"east", 33.0}, {"west", -33.0}} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := newSyncMount(t, syncStateRespDec(1, tc.dec), syncStateRespDec(2, tc.dec))
			if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
				t.Fatalf("sync on %s side: %v", tc.name, err)
			}
			ra, _ := m.RightAscension()
			dec, _ := m.Declination()
			if sep := angularSeparationDeg(ra, dec, 6.0, -50.0); sep > 0.01 {
				t.Fatalf("%s side separation %.4f°, want < 0.01°", tc.name, sep)
			}
		})
	}
}

// TestSyncInvalidCoordinatesNonFinite verifies NaN and ±Inf coordinates are rejected
// without a reference (R28).
func TestSyncInvalidCoordinatesNonFinite(t *testing.T) {
	cases := [][2]float64{
		{math.NaN(), 0}, {0, math.NaN()},
		{math.Inf(1), 0}, {0, math.Inf(1)},
		{math.Inf(-1), 0}, {0, math.Inf(-1)},
	}
	for _, c := range cases {
		m, _ := newSyncMount(t)
		if err := m.SyncToCoordinates(c[0], c[1]); err == nil {
			t.Fatalf("non-finite coordinates (%v, %v) accepted", c[0], c[1])
		}
		if m.sync != nil {
			t.Fatalf("non-finite coordinates established a reference")
		}
	}
}

// TestTargetIndependentValidity verifies the per-coordinate validity flags are set
// independently by their setters (R28).
func TestTargetIndependentValidity(t *testing.T) {
	m, _ := newSyncMount(t)
	if err := m.SetTargetRA(6.0); err != nil {
		t.Fatal(err)
	}
	if !m.targetRaSet || m.targetDecSet {
		t.Fatalf("after SetTargetRA: raSet=%v decSet=%v, want true/false", m.targetRaSet, m.targetDecSet)
	}
	if err := m.SetTargetDec(-50.0); err != nil {
		t.Fatal(err)
	}
	if !m.targetRaSet || !m.targetDecSet {
		t.Fatal("after both setters: want both flags true")
	}
}

// TestTargetGettersUnset verifies unset target getters return an InvalidOperation
// error (ASCOM: reading before set), never a fabricated zero (CP5.4).
func TestTargetGettersUnset(t *testing.T) {
	m, _ := newSyncMount(t)
	if _, err := m.TargetRA(); err == nil {
		t.Fatal("unset TargetRA returned no error")
	}
	if _, err := m.TargetDec(); err == nil {
		t.Fatal("unset TargetDec returned no error")
	}
}
