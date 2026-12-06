package mount

import (
	"testing"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/statecache"
)

func TestPierSideStateTranslation(t *testing.T) {
	cases := map[string]int{
		"east":       0,
		"west":       1,
		"":           0, // unknown falls back to east (ASCOM pierEast)
		"unexpected": 0,
	}
	for side, want := range cases {
		got := pierSideState(&mountproto.StateResponse{PierSide: side})
		if got != want {
			t.Errorf("pierSideState(%q) = %d, want %d", side, got, want)
		}
	}
}

func TestSideOfPierGatesOnPositionUncertain(t *testing.T) {
	cases := []struct {
		name         string
		meridianFlip bool
		uncertain    bool
		pierSide     string
		want         int
	}{
		{"fork is unknown", false, false, "east", pierUnknown},
		{"uncertain position is unknown", true, true, "east", pierUnknown},
		{"east when settled", true, false, "east", 0},
		{"west when settled", true, false, "west", 1},
	}
	for _, c := range cases {
		got := sideOfPier(&mountproto.StateResponse{
			PierSide:          c.pierSide,
			PositionUncertain: c.uncertain,
		}, c.meridianFlip)
		if got != c.want {
			t.Errorf("%s: sideOfPier = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestDestinationSideFromResponseRejectsUnknown(t *testing.T) {
	cases := map[string]int{
		"east": 0,
		"west": 1,
	}
	for side, want := range cases {
		got, err := destinationSideFromResponse(side)
		if err != nil {
			t.Errorf("destinationSideFromResponse(%q) error: %v", side, err)
			continue
		}
		if got != want {
			t.Errorf("destinationSideFromResponse(%q) = %d, want %d", side, got, want)
		}
	}
	for _, side := range []string{"", "unknown", "invalid", "north"} {
		got, err := destinationSideFromResponse(side)
		if err == nil {
			t.Errorf("destinationSideFromResponse(%q) = %d, want an error", side, got)
		}
	}
}

func TestDestinationSideOfPierForkDoesNotQuery(t *testing.T) {
	// A fork (bft) reports meridian_flip=false and has no side of pier. The
	// gateway must return pierUnknown without sending the destination_side_of_pier
	// query — the connection is nil here, so any query would fail with
	// "mount not connected".
	m := &Mount{meridianFlip: false}
	got, err := m.DestinationSideOfPier(12.5, -35.0)
	if err != nil {
		t.Fatalf("fork DestinationSideOfPier returned error: %v", err)
	}
	if got != pierUnknown {
		t.Errorf("fork DestinationSideOfPier = %d, want pierUnknown(-1)", got)
	}
}

// STATE responses (id 1) and a CONFIG response (id 2) for the pier-side
// consistency tests. Only pier_side and position_uncertain vary across cases.
const (
	stateEast      = "2,1,0,2,1,9999,10,-20,12.5,45.0,1.5,-33.0,3.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	stateWest      = "2,1,0,2,1,9999,10,-20,12.5,45.0,1.5,-33.0,3.0,1,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	stateUncertain = "2,1,0,2,1,9999,10,-20,12.5,45.0,1.5,-33.0,3.0,0,0.0,0.0,128,0,0,0,0,1,1,1,-100.0,100.0,-150.0,150.0,3,1000\n"
	configRead     = "3,2,0,3,-32.890000,-68.830000,750,0.500000,0.500000,2026-09-28T02:00:00Z\n"
)

// TestDeviceStateSideOfPierSafeguard verifies the Alpaca DeviceState endpoint
// derives SideOfPier through the same position-uncertainty safeguard as the
// SideOfPier property (E229).
func TestDeviceStateSideOfPierSafeguard(t *testing.T) {
	cases := []struct {
		name         string
		meridianFlip bool
		state        string
		want         int
	}{
		{"german east", true, stateEast, 0},
		{"german west", true, stateWest, 1},
		{"german uncertain", true, stateUncertain, pierUnknown},
		{"fork", false, stateEast, pierUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newQueueMountClient(tc.state, configRead)
			defer c.Close()
			m := &Mount{conn: c, meridianFlip: tc.meridianFlip,
				stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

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
		{"german east", true, stateEast, "East"},
		{"german west", true, stateWest, "West"},
		{"german uncertain", true, stateUncertain, "Unknown"},
		{"fork", false, stateEast, "Unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newQueueMountClient(tc.state, configRead)
			defer c.Close()
			m := &Mount{conn: c, meridianFlip: tc.meridianFlip,
				stateCache: statecache.New[*mountproto.StateResponse](), configCache: statecache.New[*mountproto.ConfigResponse]()}

			if got := m.Status().PierSide; got != tc.want {
				t.Errorf("Status PierSide = %q, want %q", got, tc.want)
			}
		})
	}
}
