package mount

import (
	"fmt"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// stateWithDec builds a 21-field STATE (3 header + 18 payload) with the given
// dec_deg (sign selects the pier side) and position_uncertain. state is REST and
// tracking_maintained is false (consistent: no continuous session at rest).
func stateWithDec(id, decDeg, posUncertain int) string {
	return fmt.Sprintf("2,%d,0,0,12.500000,%d.000000,0,0,0,0,0,0,%d,1,0,0,0,3,9999,0.000000000,0.000000000\n",
		id, decDeg, posUncertain)
}

// germanCaps is a minimal German-equatorial caps (geometry=german, ref offset 90).
func germanCaps() *mountproto.CapabilitiesResponse {
	return &mountproto.CapabilitiesResponse{Caps: mountproto.MountCaps{
		Geometry:             "german",
		RaReferenceOffsetDeg: 90,
		MaxSlewDps:           6,
		MaxContinuousDps:     2.5,
		AccelDps2:            2,
		DecelDps2:            2,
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
