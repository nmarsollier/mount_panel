package alpacatelescope

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// TestDeviceStateOmitsUncertainCoordinates verifies the Alpaca DeviceState omits
// the reconstructed coordinate properties while the mechanical reference is
// uncertain, and retains the non-coordinate operational properties (CP5-R04).
func TestDeviceStateOmitsUncertainCoordinates(t *testing.T) {
	const stateUncertain = "2,1,0,0,12.500000,-33.000000,0,0,0,0,0,0,1,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n"
	p := newScriptedSyncPort(stateUncertain)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	mount.SetInstance(mount.NewForTestConnected(c, 9999, true, syncCaps(), -32.5, -68.5))
	t.Cleanup(func() { mount.SetInstance(nil) })

	r := runHandler(t, getDeviceState, "")
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var entries []alpaca.StateEntry
	if err := json.Unmarshal(r.Value, &entries); err != nil {
		t.Fatalf("DeviceState not an array: %v", err)
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name] = true
	}
	for _, absent := range []string{"Altitude", "Azimuth", "Declination", "RightAscension"} {
		if names[absent] {
			t.Errorf("DeviceState should omit %s while the reference is uncertain", absent)
		}
	}
	for _, present := range []string{"AtHome", "AtPark", "Slewing", "Tracking", "SideOfPier"} {
		if !names[present] {
			t.Errorf("DeviceState should retain %s", present)
		}
	}
}

// TestDeviceStateIncludesValidCoordinates verifies the coordinates are present
// once the reference is valid.
func TestDeviceStateIncludesValidCoordinates(t *testing.T) {
	const stateValid = "2,1,0,0,12.500000,-33.000000,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n"
	p := newScriptedSyncPort(stateValid)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	mount.SetInstance(mount.NewForTestConnected(c, 9999, true, syncCaps(), -32.5, -68.5))
	t.Cleanup(func() { mount.SetInstance(nil) })

	r := runHandler(t, getDeviceState, "")
	if r.ErrorNumber != 0 {
		t.Fatalf("ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	var entries []alpaca.StateEntry
	if err := json.Unmarshal(r.Value, &entries); err != nil {
		t.Fatalf("DeviceState not an array: %v", err)
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name] = true
	}
	for _, present := range []string{"Altitude", "Azimuth", "Declination", "RightAscension"} {
		if !names[present] {
			t.Errorf("DeviceState should include %s with a valid reference", present)
		}
	}
}
