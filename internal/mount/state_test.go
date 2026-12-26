package mount

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// stateWithDec builds a 29-field STATE (3 header + 26 payload) with the given
// dec_deg (sign selects the pier side) and position_uncertain. state is REST and
// tracking_maintained is false (consistent: no continuous session at rest).
func stateWithDec(id, decDeg, posUncertain int) string {
	return fmt.Sprintf("2,%d,0,0,12.500000,%d.000000,0,0,0,0,0,0,%d,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n",
		id, decDeg, posUncertain)
}

// germanCaps is a minimal German-equatorial caps (geometry=german, ref offset 90).
func germanCaps() *mountproto.CapabilitiesResponse {
	return &mountproto.CapabilitiesResponse{Caps: mountproto.MountCaps{
		Geometry:             "german",
		RaReferenceOffsetDeg: 90,
		HighVelocityDps:      6,
		AccelDps2:            2,
	}}
}

// TestSideOfPierGatesOnPositionUncertain verifies the pier-side safeguard directly:
// the DEC axis sign selects east/west, a fork is unknown, and an uncertain
// reference is unknown.
func TestSideOfPierGatesOnPositionUncertain(t *testing.T) {
	cases := []struct {
		name         string
		meridianFlip bool
		decDeg       float64
		uncertain    bool
		want         int
	}{
		{"fork is unknown", false, 45, false, pierUnknown},
		{"uncertain position is unknown", true, 45, true, pierUnknown},
		{"east when settled", true, 45, false, 0},
		{"west when settled", true, -45, false, 1},
	}
	for _, c := range cases {
		got := sideOfPier(&mountproto.StateResponse{
			DecDeg:            c.decDeg,
			PositionUncertain: c.uncertain,
		}, c.meridianFlip)
		if got != c.want {
			t.Errorf("%s: sideOfPier = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestDestinationSideOfPierForkDoesNotQuery(t *testing.T) {
	m := &Mount{meridianFlip: false}
	got, err := m.DestinationSideOfPier(12.5, -35.0)
	if err != nil {
		t.Fatalf("fork DestinationSideOfPier returned error: %v", err)
	}
	if got != pierUnknown {
		t.Errorf("fork DestinationSideOfPier = %d, want pierUnknown(-1)", got)
	}
}

// TestDeviceStateSideOfPierSafeguard verifies the Alpaca DeviceState endpoint
// derives SideOfPier through the same safeguard (E229).
func TestDeviceStateSideOfPierSafeguard(t *testing.T) {
	cases := []struct {
		name         string
		meridianFlip bool
		state        string
		want         int
	}{
		{"german east", true, stateWithDec(1, 45, 0), 0},
		{"german west", true, stateWithDec(1, -45, 0), 1},
		{"german uncertain", true, stateWithDec(1, 45, 1), pierUnknown},
		{"fork", false, stateWithDec(1, 45, 0), pierUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newMountClient(tc.state)
			defer c.Close()
			m := NewForTest(c, 9999, tc.meridianFlip, germanCaps())
			m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}

			ds, err := m.DeviceState()
			if err != nil {
				t.Fatalf("DeviceState: %v", err)
			}
			if ds.SideOfPier != tc.want {
				t.Errorf("DeviceState SideOfPier = %d, want %d", ds.SideOfPier, tc.want)
			}
		})
	}
}

// TestStatusPierSideSafeguard verifies the Web UI status snapshot derives its
// pier-side label through the same safeguard (E229).
func TestStatusPierSideSafeguard(t *testing.T) {
	cases := []struct {
		name         string
		meridianFlip bool
		state        string
		want         string
	}{
		{"german east", true, stateWithDec(1, 45, 0), "East"},
		{"german west", true, stateWithDec(1, -45, 0), "West"},
		{"german uncertain", true, stateWithDec(1, 45, 1), "Unknown"},
		{"fork", false, stateWithDec(1, 45, 0), "Unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newQueueMountClient(tc.state, configResp(2, 3))
			defer c.Close()
			m := NewForTest(c, 9999, tc.meridianFlip, germanCaps())
			m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}

			if got := m.Status().PierSide; got != tc.want {
				t.Errorf("Status PierSide = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestPositionUncertainRejectsCoordinates verifies the reconstructed coordinate
// operations refuse to publish authoritative values while the firmware reports an
// uncertain mechanical reference (CP5-R03/R04).
func TestPositionUncertainRejectsCoordinates(t *testing.T) {
	c, _ := newMountClient(stateWithDec(1, 45, 1)) // position_uncertain = 1
	defer c.Close()
	m := NewForTest(c, 9999, true, germanCaps())
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}

	for _, op := range []struct {
		name string
		fn   func() (float64, error)
	}{
		{"RightAscension", func() (float64, error) { return m.RightAscension() }},
		{"Declination", func() (float64, error) { return m.Declination() }},
		{"Altitude", func() (float64, error) { return m.Altitude() }},
		{"Azimuth", func() (float64, error) { return m.Azimuth() }},
	} {
		t.Run(op.name, func(t *testing.T) {
			if _, err := op.fn(); !errors.Is(err, ErrPositionUncertain) {
				t.Errorf("%s err = %v, want ErrPositionUncertain", op.name, err)
			}
		})
	}

	ds, err := m.DeviceState()
	if err != nil {
		t.Fatalf("DeviceState: %v", err)
	}
	if !ds.PositionUncertain {
		t.Error("DeviceState.PositionUncertain = false, want true")
	}
}

// TestPositionUncertainStatusPresentation verifies the UI snapshot carries the
// reference flag and leaves RA/DEC as their absent-value placeholder (CP5-R02).
func TestPositionUncertainStatusPresentation(t *testing.T) {
	c, _ := newQueueMountClient(stateWithDec(1, 45, 1), configResp(2, 3))
	defer c.Close()
	m := NewForTest(c, 9999, true, germanCaps())
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}

	st := m.Status()
	if !st.PositionUncertain {
		t.Error("Status.PositionUncertain = false, want true")
	}
	if st.Ra != "--:--:--" || st.Dec != "--:--:--" {
		t.Errorf("Status RA/DEC = %q/%q, want the absent-value placeholder", st.Ra, st.Dec)
	}
	// LST remains gateway-computed and present.
	if st.Lst == "--:--:--" {
		t.Error("Status.Lst should remain present regardless of the reference")
	}
}

// TestStatusReferenceValidityTransitions verifies the Status snapshot propagates
// the reference and power flags independently across the startup/recovery
// scenarios (CP5-R03-R01/R04): USB up with motor power down (power=false,
// uncertain), motor power restored while the reference stays uncertain, and the
// reference established by an explicit recovery (power=true, valid).
func TestStatusReferenceValidityTransitions(t *testing.T) {
	cases := []struct {
		name    string
		state   string
		wantPow bool
		wantUnc bool
		wantRA  bool // RA/DEC populated (valid reference + configured site)
	}{
		{
			"power down, uncertain",
			"2,1,0,0,12.500000,-33.000000,0,0,0,0,0,0,1,0,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n",
			false, true, false,
		},
		{
			"power restored, still uncertain",
			stateWithDec(1, -33, 1),
			true, true, false,
		},
		{
			"reference recovered, valid",
			stateWithDec(1, -33, 0),
			true, false, true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newQueueMountClient(tc.state, configResp(2, 3))
			defer c.Close()
			m := NewForTest(c, 9999, true, germanCaps())
			m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}

			st := m.Status()
			if st.Power != tc.wantPow {
				t.Errorf("Power = %v, want %v", st.Power, tc.wantPow)
			}
			if st.PositionUncertain != tc.wantUnc {
				t.Errorf("PositionUncertain = %v, want %v", st.PositionUncertain, tc.wantUnc)
			}
			if tc.wantRA != (st.Ra != "--:--:--" && st.Dec != "--:--:--") {
				t.Errorf("RA/DEC populated = %v (RA=%q DEC=%q), want %v", st.Ra != "--:--:--", st.Ra, st.Dec, tc.wantRA)
			}
		})
	}
}

// TestStatusPropagatesMotionFields verifies the UI snapshot carries the six MOUNT v6
// Fine/High telemetry fields: selected policy, active configuration, and the limited
// and executed velocities, distinct from the commanded reference velocity.
func TestStatusPropagatesMotionFields(t *testing.T) {
	state := "2,1,0,2,12.500000,-33.000000,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.004178074,0.000000000,1,0,0.004000000,0.000000000,0.003500000,0.000000000,0,0.000000000\n"
	c, _ := newQueueMountClient(state, configResp(2, 3))
	defer c.Close()
	m := NewForTest(c, 9999, true, germanCaps())
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}

	st := m.Status()
	if st.Motion.SelectedPolicy != "high" {
		t.Errorf("Motion.SelectedPolicy = %q, want high", st.Motion.SelectedPolicy)
	}
	if st.Motion.ActiveConfig != "fine" {
		t.Errorf("Motion.ActiveConfig = %q, want fine", st.Motion.ActiveConfig)
	}
	if st.Motion.RaLimitedDps != 0.004 {
		t.Errorf("Motion.RaLimitedDps = %v, want 0.004", st.Motion.RaLimitedDps)
	}
	if st.Motion.DecLimitedDps != 0 {
		t.Errorf("Motion.DecLimitedDps = %v, want 0", st.Motion.DecLimitedDps)
	}
	if st.Motion.RaExecDps != 0.0035 {
		t.Errorf("Motion.RaExecDps = %v, want 0.0035", st.Motion.RaExecDps)
	}
	if st.Motion.DecExecDps != 0 {
		t.Errorf("Motion.DecExecDps = %v, want 0", st.Motion.DecExecDps)
	}
	// The commanded reference velocity remains distinct from the limited/executed
	// velocities (existing field semantics are preserved).
	if st.Debug.RaSpeed != 0.004178074 {
		t.Errorf("Debug.RaSpeed = %v, want 0.004178074 (commanded reference)", st.Debug.RaSpeed)
	}
}

// TestStatusPropagatesOperationID (R04) verifies the UI status exposes the
// firmware operation_id, so the frontend UNSTOW admission can gate on it.
func TestStatusPropagatesOperationID(t *testing.T) {
	state := "2,1,0,0,12.500000,-33.000000,0,0,0,0,0,0,0,1,7,0,0,0,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n"
	c, _ := newQueueMountClient(state, configResp(2, 3))
	defer c.Close()
	m := NewForTest(c, 9999, true, germanCaps())
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}

	if got := m.Status().OperationID; got != 7 {
		t.Fatalf("Status.OperationID = %d, want 7", got)
	}
}
