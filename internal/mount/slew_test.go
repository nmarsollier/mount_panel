package mount

import (
	"strconv"
	"strings"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// commandIDs extracts the command id of each request line in the recorded wire
// traffic, so a test can assert a command sequence without depending on the
// computed destination values.
func commandIDs(sent string) []uint32 {
	var ids []uint32
	for _, line := range strings.Split(sent, "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			continue
		}
		id, err := strconv.ParseUint(parts[0], 10, 32)
		if err != nil {
			continue
		}
		ids = append(ids, uint32(id))
	}
	return ids
}

// idsEqual reports whether got matches want in order.
func idsEqual(got, want []uint32) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// TestSlewToFromRestUsesSlewTo verifies a GOTO from REST is a single SLEW_TO with no
// preliminary TRACKING_STOP (close-first removed).
func TestSlewToFromRestUsesSlewTo(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 0, 0, 0, 0, 0, 0, 0, 1, 42, 0), // REST
		configResp(2, 3),
		"5,3,0\n", // SLEW_TO
	)
	if err := m.SlewTo(12.5, -35, 4); err != nil {
		t.Fatalf("SlewTo: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 3, 5}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE, CONFIG_GET, SLEW_TO — no TRACKING_STOP)", got, want)
	}
}

// TestSlewToFromMaintainedUsesSlewAndTrack verifies a GOTO from maintained tracking
// is a single SLEW_AND_TRACK with no preliminary TRACKING_STOP.
func TestSlewToFromMaintainedUsesSlewAndTrack(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0), // maintained tracking
		configResp(2, 3),
		"9,3,0\n", // SLEW_AND_TRACK
	)
	if err := m.SlewTo(12.5, -35, 4); err != nil {
		t.Fatalf("SlewTo: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 3, 9}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE, CONFIG_GET, SLEW_AND_TRACK — no TRACKING_STOP)", got, want)
	}
}

// TestSlewToDuringManualMovementUsesSlewTo verifies a GOTO during a manual-only
// correction (no maintained base) is a single SLEW_TO: no preliminary STOP or
// TRACKING_STOP, the manual session is terminated by the firmware, and the local
// manual authorization is cleared after successful admission.
func TestSlewToDuringManualMovementUsesSlewTo(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 0, 1, 0, 0, 0, 0, 1, 42, 0), // manual-only tracking, RA active
		configResp(2, 3),
		"5,3,0\n", // SLEW_TO
	)
	m.mu.Lock()
	m.authID[0] = 42 // active manual authorization
	m.mu.Unlock()
	if err := m.SlewTo(12.5, -35, 4); err != nil {
		t.Fatalf("SlewTo: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 3, 5}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE, CONFIG_GET, SLEW_TO — no STOP/TRACKING_STOP)", got, want)
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if ra != 0 || dec != 0 {
		t.Fatalf("SlewTo did not clear local authorization: %v %v, want 0 0", ra, dec)
	}
}

// TestSlewToDuringManualCorrectionUsesSlewAndTrack verifies a GOTO during a manual
// correction on a maintained base is a single SLEW_AND_TRACK that clears the local
// manual authorization after successful admission (the firmware cancels the manual
// component).
func TestSlewToDuringManualCorrectionUsesSlewAndTrack(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 1, 0, 0, 0, 0, 1, 42, 0), // maintained + RA manual
		configResp(2, 3),
		"9,3,0\n", // SLEW_AND_TRACK
	)
	m.mu.Lock()
	m.authID[0] = 42
	m.mu.Unlock()
	if err := m.SlewTo(12.5, -35, 4); err != nil {
		t.Fatalf("SlewTo: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 3, 9}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE, CONFIG_GET, SLEW_AND_TRACK — no STOP/TRACKING_STOP)", got, want)
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if ra != 0 || dec != 0 {
		t.Fatalf("SlewTo did not clear local authorization: %v %v, want 0 0", ra, dec)
	}
}

// TestSlewToDuringPulseGuideUsesSlewAndTrack verifies a GOTO during an active timed
// correction on a maintained base is a single SLEW_AND_TRACK: no preliminary
// stopping command; the maintained intent is preserved.
func TestSlewToDuringPulseGuideUsesSlewAndTrack(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 1, 0, 0, 1, 42, 0), // maintained + PulseGuide RA
		configResp(2, 3),
		"9,3,0\n", // SLEW_AND_TRACK
	)
	if err := m.SlewTo(12.5, -35, 4); err != nil {
		t.Fatalf("SlewTo: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 3, 9}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE, CONFIG_GET, SLEW_AND_TRACK — no STOP/TRACKING_STOP)", got, want)
	}
}

// TestSlewToUnreachableNoMotion verifies an unreachable GOTO issued from maintained
// tracking issues no motion command (the maintained session is left intact) and
// surfaces the rejection.
func TestSlewToUnreachableNoMotion(t *testing.T) {
	// Narrow RA limits make any non-trivial destination unreachable.
	narrowConfig := "3,2,0,3,-0.000001,0.000001,-150.000000,150.000000\n"
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0), // maintained tracking
		narrowConfig,
	)
	err := m.SlewTo(12.5, -35, 4)
	if err == nil {
		t.Fatal("unreachable GOTO accepted")
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 3}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE + CONFIG_GET only, no motion command)", got, want)
	}
}

// TestFindHomeSingleSlewTo verifies HOME is a single SLEW_TO(0,0) with no
// preliminary tracking termination and no implicit tracking restoration, and clears
// the local manual authorization after successful admission.
func TestFindHomeSingleSlewTo(t *testing.T) {
	m, p := newAbortMount(t, "5,1,0\n") // SLEW_TO
	m.mu.Lock()
	m.authID[0] = 42
	m.mu.Unlock()
	if err := m.FindHome(); err != nil {
		t.Fatalf("FindHome: %v", err)
	}
	if got := p.sent(); got != "5,1,0,0\n" {
		t.Fatalf("wire = %q, want a single SLEW_TO(0,0) with no TRACKING_STOP/TRACKING", got)
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if ra != 0 || dec != 0 {
		t.Fatalf("FindHome did not clear local authorization: %v %v, want 0 0", ra, dec)
	}
}

// TestFindHomeRejectionPreservesAuth verifies a rejected HOME (SLEW_TO rejected)
// preserves the local manual authorization — the firmware disturbs no motion.
func TestFindHomeRejectionPreservesAuth(t *testing.T) {
	m, _ := newAbortMount(t, "5,1,11\n") // SLEW_TO → INVALID_STATE
	m.mu.Lock()
	m.authID[0] = 42
	m.mu.Unlock()
	if err := m.FindHome(); err == nil {
		t.Fatal("FindHome accepted a rejected SLEW_TO")
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if ra != 42 || dec != 0 {
		t.Fatalf("rejected FindHome cleared authorization: %v %v, want 42 0", ra, dec)
	}
}

// TestMoveAxisByPreservesMaintainedTracking verifies relative RA positioning with
// maintained tracking is a single SLEW_AND_TRACK (preserving the maintained base),
// with no preliminary STOP/TRACKING_STOP/SLEW_TO, and clears the manual authorization.
func TestMoveAxisByPreservesMaintainedTracking(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0), // maintained tracking
		"9,2,0\n", // SLEW_AND_TRACK
	)
	m.mu.Lock()
	m.authID[0] = 42
	m.mu.Unlock()
	if err := m.MoveAxisBy("ra", 1.0, 2); err != nil {
		t.Fatalf("MoveAxisBy: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 9}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE, SLEW_AND_TRACK — no STOP/TRACKING_STOP/SLEW_TO)", got, want)
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if ra != 0 || dec != 0 {
		t.Fatalf("MoveAxisBy did not clear local authorization: %v %v, want 0 0", ra, dec)
	}
}

// TestMoveAxisByPreservesMaintainedTrackingDec verifies relative DEC positioning
// with maintained tracking is also a single SLEW_AND_TRACK.
func TestMoveAxisByPreservesMaintainedTrackingDec(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0), // maintained tracking
		"9,2,0\n",
	)
	if err := m.MoveAxisBy("dec", 1.0, 2); err != nil {
		t.Fatalf("MoveAxisBy: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 9}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE, SLEW_AND_TRACK)", got, want)
	}
}

// TestMoveAxisByWithoutTrackingStaysOff verifies relative positioning without
// maintained tracking is a single SLEW_TO (does not establish tracking).
func TestMoveAxisByWithoutTrackingStaysOff(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 0, 0, 0, 0, 0, 0, 0, 1, 42, 0), // REST
		"5,2,0\n", // SLEW_TO
	)
	if err := m.MoveAxisBy("ra", 1.0, 2); err != nil {
		t.Fatalf("MoveAxisBy: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 5}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE, SLEW_TO — no SLEW_AND_TRACK)", got, want)
	}
}

// TestMoveAxisByManualOnlyUsesSlewTo verifies a manual-only correction (mechanical
// TRACKING without a maintained base) does not imply maintained tracking, so the
// relative positioning is a single SLEW_TO.
func TestMoveAxisByManualOnlyUsesSlewTo(t *testing.T) {
	m, p := newAbortMount(t,
		stateRespFlags(1, 2, 0, 1, 0, 0, 0, 0, 1, 42, 0), // manual-only (maintained=false, RA active)
		"5,2,0\n", // SLEW_TO
	)
	if err := m.MoveAxisBy("ra", 1.0, 2); err != nil {
		t.Fatalf("MoveAxisBy: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{2, 5}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (STATE, SLEW_TO — manual-only does not imply maintained tracking)", got, want)
	}
}

// TestMoveAxisByPreservesTrackingRate verifies the SLEW_AND_TRACK carries the selected
// tracking rate (sidereal/lunar/solar) for relative positioning on a maintained base.
func TestMoveAxisByPreservesTrackingRate(t *testing.T) {
	for _, rate := range []int{0, 1, 2} {
		t.Run(strconv.Itoa(rate), func(t *testing.T) {
			var gotRate float64
			p := newCommandPort(func(cmd uint32, fields []string) (uint8, []string) {
				switch cmd {
				case mountproto.CmdState:
					return mountproto.ResultOK, stateFields(2, 1, 0, 0, 0, 0, 0, 1, 42, 0)
				case mountproto.CmdSlewAndTrack:
					gotRate, _ = strconv.ParseFloat(fields[2], 64)
					return mountproto.ResultOK, nil
				default:
					return mountproto.ResultOK, nil
				}
			})
			m := newMotionMountCommand(t, p)
			m.mu.Lock()
			m.selectedTrackingRate = rate
			m.mu.Unlock()
			if err := m.MoveAxisBy("ra", 1.0, 2); err != nil {
				t.Fatalf("MoveAxisBy: %v", err)
			}
			if want := trackingRaRateDps(rate); gotRate != want {
				t.Fatalf("SLEW_AND_TRACK rate = %v, want %v", gotRate, want)
			}
		})
	}
}

// TestMoveAxisByRejectionPreservesAuth verifies a rejected relative positioning
// (SLEW_AND_TRACK rejected) preserves the local manual authorization.
func TestMoveAxisByRejectionPreservesAuth(t *testing.T) {
	m, _ := newAbortMount(t,
		stateRespFlags(1, 2, 1, 0, 0, 0, 0, 0, 1, 42, 0), // maintained tracking
		"9,2,11\n", // SLEW_AND_TRACK → INVALID_STATE
	)
	m.mu.Lock()
	m.authID[0] = 42
	m.mu.Unlock()
	if err := m.MoveAxisBy("ra", 1.0, 2); err == nil {
		t.Fatal("MoveAxisBy accepted a rejected SLEW_AND_TRACK")
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if ra != 42 || dec != 0 {
		t.Fatalf("rejected MoveAxisBy cleared authorization: %v %v, want 42 0", ra, dec)
	}
}

// TestParkDuringMovementNoStop verifies PARK during active movement is a single PARK
// with no redundant STOP, and clears the manual authorization identities.
func TestParkDuringMovementNoStop(t *testing.T) {
	m, p := newAbortMount(t, "15,1,0\n") // PARK
	m.mu.Lock()
	m.authID[0], m.authID[1] = 42, 43 // active manual authorization
	m.mu.Unlock()
	if err := m.Park(); err != nil {
		t.Fatalf("Park: %v", err)
	}
	if got, want := commandIDs(p.sent()), []uint32{15}; !idsEqual(got, want) {
		t.Fatalf("command ids = %v, want %v (single PARK, no STOP)", got, want)
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if ra != 0 || dec != 0 {
		t.Fatalf("Park did not clear authorization: %v %v", ra, dec)
	}
}

// TestSlewingPredicate verifies the established public Slewing predicate (E534):
// finite positioning or an active manual MoveAxis component is slewing; maintained
// base tracking alone, PulseGuide alone, REST and PARKED are not.
func TestSlewingPredicate(t *testing.T) {
	cases := []struct {
		name string
		s    *mountproto.StateResponse
		want bool
	}{
		{"finite positioning", &mountproto.StateResponse{State: "slewing"}, true},
		{"manual RA active", &mountproto.StateResponse{State: "tracking", MoveAxisRaActive: true}, true},
		{"manual DEC active", &mountproto.StateResponse{State: "tracking", MoveAxisDecActive: true}, true},
		{"maintained tracking alone", &mountproto.StateResponse{State: "tracking", TrackingMaintained: true}, false},
		{"pulse guide without manual", &mountproto.StateResponse{State: "tracking", TrackingMaintained: true, PulseGuideRaActive: true}, false},
		{"rest", &mountproto.StateResponse{State: "ready"}, false},
		{"parked", &mountproto.StateResponse{State: "parked"}, false},
	}
	for _, c := range cases {
		if got := slewingState(c.s); got != c.want {
			t.Errorf("%s: slewingState = %v, want %v", c.name, got, c.want)
		}
	}
}
