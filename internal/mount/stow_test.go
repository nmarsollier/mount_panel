package mount

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// stowCaps is a minimal German-equatorial caps with the given mount identity.
func stowCaps(deviceID string) *mountproto.CapabilitiesResponse {
	c := germanCaps()
	c.DeviceID = deviceID
	c.Name = deviceID
	return c
}

// stowState builds a 26-field STATE response with the given request id, state
// enum, mechanical position and the movement/uncertainty flags the STOW admission
// tests need.
func stowState(id, state int, raDeg, decDeg float64, tracked, moveRA, moveDec, pulseRA, pulseDec, uncertain int) string {
	return fmt.Sprintf("2,%d,0,%d,%.6f,%.6f,%d,%d,%d,%d,%d,0,%d,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n",
		id, state, raDeg, decDeg, tracked, moveRA, moveDec, pulseRA, pulseDec, uncertain)
}

// newStowMount builds a connected Mount over a scripted port with the given
// identity and a disposable config file.
func newStowMount(t *testing.T, p *scriptedPort, deviceID string) *Mount {
	t.Helper()
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, stowCaps(deviceID))
	m.configFile = filepath.Join(t.TempDir(), "config.json")
	return m
}

// preStore installs a stored position for deviceID directly in memory, for tests
// that exercise GO TO STOW without going through SET STOW.
func preStore(m *Mount, deviceID string, ra, dec float64) {
	m.mu.Lock()
	m.stow[deviceID] = StowAxisDeg{RaDeg: float64Ptr(ra), DecDeg: float64Ptr(dec)}
	m.mu.Unlock()
}

// TestSetStowPersistsAndGoToStow verifies SET STOW captures the mechanical position
// with only a STATE read (no motion), and GO TO STOW later issues a single SLEW_TO
// to the captured position.
func TestSetStowPersistsAndGoToStow(t *testing.T) {
	p := newScriptedPort(
		stowState(1, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0), // SetStow STATE (ready)
		stowState(2, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0), // GoToStow STATE (ready)
		"5,3,0\n", // SLEW_TO
	)
	m := newStowMount(t, p, "H300")

	if err := m.SetStow(); err != nil {
		t.Fatalf("SetStow: %v", err)
	}
	if err := m.GoToStow(); err != nil {
		t.Fatalf("GoToStow: %v", err)
	}
	if got, want := p.sent(), "2,1\n2,2\n5,3,12.5,-33\n"; got != want {
		t.Fatalf("wire = %q, want %q (SET STOW reads STATE only, GO TO STOW slews to it)", got, want)
	}
}

// TestSetStowOverwrites verifies a second SET STOW overwrites the stored position.
func TestSetStowOverwrites(t *testing.T) {
	p := newScriptedPort(
		stowState(1, 0, 10.0, 20.0, 0, 0, 0, 0, 0, 0), // first capture
		stowState(2, 0, 30.0, 40.0, 0, 0, 0, 0, 0, 0), // second capture overwrites
		stowState(3, 0, 30.0, 40.0, 0, 0, 0, 0, 0, 0), // GoToStow STATE
		"5,4,0\n", // SLEW_TO
	)
	m := newStowMount(t, p, "H300")

	if err := m.SetStow(); err != nil {
		t.Fatalf("first SetStow: %v", err)
	}
	if err := m.SetStow(); err != nil {
		t.Fatalf("second SetStow: %v", err)
	}
	if err := m.GoToStow(); err != nil {
		t.Fatalf("GoToStow: %v", err)
	}
	if got, want := p.sent(), "2,1\n2,2\n2,3\n5,4,30,40\n"; got != want {
		t.Fatalf("wire = %q, want %q (SLEW_TO targets the overwritten position)", got, want)
	}
}

// TestSetStowRejectsNonRest verifies SET STOW follows SET HOME admission: rest only.
func TestSetStowRejectsNonRest(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state int
	}{
		{"parked", 3},
		{"slewing", 1},
		{"tracking", 2},
		{"error", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newScriptedPort(stowState(1, tc.state, 0, 0, 0, 0, 0, 0, 0, 0))
			m := newStowMount(t, p, "H300")
			if err := m.SetStow(); err == nil {
				t.Error("SetStow should reject when not at rest")
			}
			if got := p.sent(); got != "2,1\n" {
				t.Errorf("wire = %q, want only the STATE read", got)
			}
		})
	}
}

// TestSetStowRejectsEmptyIdentity verifies an empty mount identity is rejected
// before any wire activity.
func TestSetStowRejectsEmptyIdentity(t *testing.T) {
	p := newScriptedPort(stowState(1, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0))
	m := newStowMount(t, p, "")
	if err := m.SetStow(); err == nil {
		t.Error("SetStow should reject an empty mount identity")
	}
	if got := p.sent(); got != "" {
		t.Errorf("wire = %q, want no command", got)
	}
}

// TestGoToStowFromParked verifies UNPARK precedes the SLEW_TO.
func TestGoToStowFromParked(t *testing.T) {
	p := newScriptedPort(
		stowState(1, 3, 0, 0, 0, 0, 0, 0, 0, 0), // parked
		"16,2,0\n",                              // UNPARK
		"5,3,0\n",                               // SLEW_TO
	)
	m := newStowMount(t, p, "H300")
	preStore(m, "H300", 10.0, 20.0)

	if err := m.GoToStow(); err != nil {
		t.Fatalf("GoToStow: %v", err)
	}
	if got, want := p.sent(), "2,1\n16,2\n5,3,10,20\n"; got != want {
		t.Fatalf("wire = %q, want %q (STATE, UNPARK, SLEW_TO)", got, want)
	}
}

// TestGoToStowFromTracking verifies TRACKING_STOP precedes the SLEW_TO.
func TestGoToStowFromTracking(t *testing.T) {
	p := newScriptedPort(
		stowState(1, 2, 0, 0, 1, 0, 0, 0, 0, 0), // maintained tracking
		"8,2,0\n",                               // TRACKING_STOP
		"5,3,0\n",                               // SLEW_TO
	)
	m := newStowMount(t, p, "H300")
	preStore(m, "H300", 5.0, -5.0)

	if err := m.GoToStow(); err != nil {
		t.Fatalf("GoToStow: %v", err)
	}
	if got, want := p.sent(), "2,1\n8,2\n5,3,5,-5\n"; got != want {
		t.Fatalf("wire = %q, want %q (STATE, TRACKING_STOP, SLEW_TO)", got, want)
	}
}

// TestGoToStowRejectsMotion verifies admission rejects active motion, a fault and
// uncertainty with no motion command.
func TestGoToStowRejectsMotion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state string
	}{
		{"slewing", stowState(1, 1, 0, 0, 0, 0, 0, 0, 0, 0)},
		{"manual", stowState(1, 2, 0, 0, 0, 1, 0, 0, 0, 0)},
		{"pulse", stowState(1, 2, 0, 0, 1, 0, 0, 1, 0, 0)},
		{"uncertain", stowState(1, 0, 0, 0, 0, 0, 0, 0, 0, 1)},
		{"error", stowState(1, 4, 0, 0, 0, 0, 0, 0, 0, 0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newScriptedPort(tc.state)
			m := newStowMount(t, p, "H300")
			preStore(m, "H300", 1.0, 1.0)
			if err := m.GoToStow(); err == nil {
				t.Error("GoToStow should reject this state")
			}
			if got := p.sent(); got != "2,1\n" {
				t.Errorf("wire = %q, want only the STATE read", got)
			}
		})
	}
}

// TestGoToStowDefault verifies an absent stored position defaults to (0,0).
func TestGoToStowDefault(t *testing.T) {
	p := newScriptedPort(
		stowState(1, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0), // ready
		"5,2,0\n", // SLEW_TO
	)
	m := newStowMount(t, p, "H300")

	if err := m.GoToStow(); err != nil {
		t.Fatalf("GoToStow: %v", err)
	}
	if got, want := p.sent(), "2,1\n5,2,0,0\n"; got != want {
		t.Fatalf("wire = %q, want %q (SLEW_TO to the default (0,0))", got, want)
	}
}

// TestGoToStowConfigLoadFailed verifies a failed config load is reported, never
// silently defaulted, with no command issued.
func TestGoToStowConfigLoadFailed(t *testing.T) {
	p := newScriptedPort(stowState(1, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0))
	m := newStowMount(t, p, "H300")
	m.configLoadFailed = true
	if err := m.GoToStow(); err == nil {
		t.Error("GoToStow should reject when the configuration failed to load")
	}
	if got := p.sent(); got != "" {
		t.Errorf("wire = %q, want no command", got)
	}
}

// TestGoToStowRejectsEmptyIdentity verifies GO TO STOW rejects an empty identity
// before any wire activity.
func TestGoToStowRejectsEmptyIdentity(t *testing.T) {
	p := newScriptedPort(stowState(1, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0))
	m := newStowMount(t, p, "")
	if err := m.GoToStow(); err == nil {
		t.Error("GoToStow should reject an empty mount identity")
	}
	if got := p.sent(); got != "" {
		t.Errorf("wire = %q, want no command", got)
	}
}

// TestGoToStowNotConnected verifies GO TO STOW rejects a disconnected mount.
func TestGoToStowNotConnected(t *testing.T) {
	m := NewForTest(nil, 0, true, stowCaps("H300"))
	if err := m.GoToStow(); err == nil {
		t.Error("GoToStow should reject when disconnected")
	}
}

// TestStowPersistenceRoundTrip verifies SET STOW actually persists to disk by
// reloading the file, not just checking the in-memory map.
func TestStowPersistenceRoundTrip(t *testing.T) {
	p := newScriptedPort(stowState(1, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0))
	m := newStowMount(t, p, "H300")
	if err := m.SetStow(); err != nil {
		t.Fatalf("SetStow: %v", err)
	}

	cfg, err := loadConfigFrom(m.configFile)
	if err != nil {
		t.Fatalf("reload persisted config: %v", err)
	}
	pos, ok := cfg.Stow["H300"]
	if !ok || pos.RaDeg == nil || *pos.RaDeg != 12.5 || pos.DecDeg == nil || *pos.DecDeg != -33.0 {
		t.Fatalf("persisted stow = %+v, want H300 -> (12.5, -33.0)", cfg.Stow)
	}
}

// TestStowPerDeviceIsolation verifies positions are keyed by DeviceID.
func TestStowPerDeviceIsolation(t *testing.T) {
	m := NewForTest(nil, 0, true, stowCaps("H300"))
	preStore(m, "H300", 1.0, 2.0)
	preStore(m, "bft", 3.0, 4.0)

	if ra, _, err := m.stowPositionLocked("H300"); err != nil || ra != 1.0 {
		t.Errorf("H300 ra = %v (err %v), want 1.0", ra, err)
	}
	if _, dec, err := m.stowPositionLocked("bft"); err != nil || dec != 4.0 {
		t.Errorf("bft dec = %v (err %v), want 4.0", dec, err)
	}
	// A missing entry is the unconfigured default (0,0), not an error.
	if ra, dec, err := m.stowPositionLocked("monturita"); err != nil || ra != 0 || dec != 0 {
		t.Errorf("missing entry = (%v, %v, %v), want (0, 0, nil)", ra, dec, err)
	}
}

// TestStowIncompleteEntryRejected verifies a stored entry missing a coordinate is an
// error, never a silent default.
func TestStowIncompleteEntryRejected(t *testing.T) {
	m := NewForTest(nil, 0, true, stowCaps("H300"))
	m.mu.Lock()
	m.stow["H300"] = StowAxisDeg{RaDeg: float64Ptr(1.0), DecDeg: nil}
	m.mu.Unlock()
	if _, _, err := m.stowPositionLocked("H300"); err == nil {
		t.Error("incomplete stored entry should error")
	}
}

// TestInvalidStowEntryPreservesSiteAndValidEntries verifies an invalid STOW entry
// neither fails the whole config load (discarding site/guide-rate) nor discards
// valid entries, and is rejected at access time rather than silently defaulted.
func TestInvalidStowEntryPreservesSiteAndValidEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data := `{"site_lat": -32.5, "site_lon": -68.5, "site_elevation": 750, "stow": {"H300": {"ra_deg": null, "dec_deg": 12.5}, "bft": {"ra_deg": 1, "dec_deg": 2}}}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatalf("invalid stow entry must not fail the load: %v", err)
	}
	if cfg.SiteLat == nil || *cfg.SiteLat != -32.5 || cfg.SiteLon == nil || *cfg.SiteLon != -68.5 || *cfg.SiteElevation != 750 {
		t.Fatalf("site lost on invalid stow entry: lat=%v lon=%v elev=%v", cfg.SiteLat, cfg.SiteLon, cfg.SiteElevation)
	}

	m := NewForTest(nil, 0, true, stowCaps("H300"))
	m.stow = cfg.Stow
	// The invalid entry is retained and rejected, never defaulted.
	if _, _, err := m.stowPositionLocked("H300"); err == nil {
		t.Error("invalid stow entry must not silently default")
	}
	// The valid entry survives.
	if ra, dec, err := m.stowPositionLocked("bft"); err != nil || ra != 1 || dec != 2 {
		t.Errorf("valid stow entry not preserved: (%v, %v, %v), want (1, 2, nil)", ra, dec, err)
	}
}

// TestConfigLoadFailedNotRecoveredByUnrelatedUpdate verifies an unrelated site or
// guide-rate update does not clear the config-load-failed flag, so GO TO STOW still
// rejects rather than silently defaulting to (0,0).
func TestConfigLoadFailedNotRecoveredByUnrelatedUpdate(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *Mount) error
	}{
		{"site", func(m *Mount) error { return m.SetSite(-32.5, -68.5, 750) }},
		{"guide_rate", func(m *Mount) error { return m.SetGuideRateRA(0.5) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewForTest(nil, 0, true, stowCaps("H300"))
			m.configFile = filepath.Join(t.TempDir(), "config.json")
			m.configLoadFailed = true
			if err := tc.do(m); err != nil {
				t.Fatal(err)
			}
			if _, _, err := m.stowPositionLocked("H300"); err == nil {
				t.Error("unrelated update must not recover the unavailable stored position")
			}
		})
	}
}

// TestPersistenceFailureDoesNotPublishStow verifies a failed persist leaves the
// published entry unchanged (no premature publication).
func TestPersistenceFailureDoesNotPublishStow(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := newScriptedPort(stowState(1, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, stowCaps("H300"))
	m.configFile = filepath.Join(blocker, "config.json") // save will fail
	preStore(m, "H300", 10.0, 20.0)

	if err := m.SetStow(); err == nil {
		t.Fatal("SetStow should fail when persistence fails")
	}
	m.mu.RLock()
	pos := m.stow["H300"]
	m.mu.RUnlock()
	if pos.RaDeg == nil || *pos.RaDeg != 10.0 || pos.DecDeg == nil || *pos.DecDeg != 20.0 {
		t.Fatalf("failed SetStow modified the published entry: %+v", pos)
	}
}

// TestSetHomeDoesNotDisturbStow verifies SET HOME leaves stored STOW coordinates
// untouched.
func TestSetHomeDoesNotDisturbStow(t *testing.T) {
	p := newScriptedPort("14,1,0\n") // SET_HOME
	m := newStowMount(t, p, "H300")
	preStore(m, "H300", 10.0, 20.0)

	if err := m.SetLimits("set_home"); err != nil {
		t.Fatalf("SetLimits(set_home): %v", err)
	}
	m.mu.RLock()
	pos, ok := m.stow["H300"]
	m.mu.RUnlock()
	if !ok || pos.RaDeg == nil || *pos.RaDeg != 10.0 || pos.DecDeg == nil || *pos.DecDeg != 20.0 {
		t.Fatalf("SET HOME disturbed stow: %+v", pos)
	}
}

// TestSiteUpdatePreservesStow verifies updating the site preserves stored STOW
// entries on disk.
func TestSiteUpdatePreservesStow(t *testing.T) {
	m := NewForTest(nil, 0, true, stowCaps("H300"))
	m.configFile = filepath.Join(t.TempDir(), "config.json")
	preStore(m, "H300", 10.0, 20.0)

	if err := m.SetSite(-32.5, -68.5, 750); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(m.configFile)
	if err != nil {
		t.Fatal(err)
	}
	pos, ok := cfg.Stow["H300"]
	if !ok || pos.RaDeg == nil || *pos.RaDeg != 10.0 || pos.DecDeg == nil || *pos.DecDeg != 20.0 {
		t.Fatalf("site update lost stow: %+v", cfg.Stow)
	}
}

// TestGoToStowUnparkThenSlewFailure verifies an intermediate UNPARK that succeeds is
// not rolled back when the later SLEW_TO fails.
func TestGoToStowUnparkThenSlewFailure(t *testing.T) {
	p := newScriptedPort(
		stowState(1, 3, 0, 0, 0, 0, 0, 0, 0, 0), // parked
		"16,2,0\n",                              // UNPARK succeeds
		"5,3,11\n",                              // SLEW_TO → INVALID_STATE
	)
	m := newStowMount(t, p, "H300")
	preStore(m, "H300", 10.0, 20.0)

	if err := m.GoToStow(); err == nil {
		t.Fatal("GoToStow should surface the SLEW_TO rejection")
	}
	if got, want := p.sent(), "2,1\n16,2\n5,3,10,20\n"; got != want {
		t.Fatalf("wire = %q, want %q (UNPARK not rolled back after the rejected SLEW_TO)", got, want)
	}
}

// TestGoToStowTrackingStopThenSlewFailure verifies an intermediate TRACKING_STOP
// that succeeds preserves its side effect (authorization cleared) when the later
// SLEW_TO fails.
func TestGoToStowTrackingStopThenSlewFailure(t *testing.T) {
	p := newScriptedPort(
		stowState(1, 2, 0, 0, 1, 0, 0, 0, 0, 0), // maintained tracking
		"8,2,0\n",                               // TRACKING_STOP succeeds
		"5,3,11\n",                              // SLEW_TO → INVALID_STATE
	)
	m := newStowMount(t, p, "H300")
	preStore(m, "H300", 10.0, 20.0)
	m.mu.Lock()
	m.authID[0], m.authID[1] = 42, 43
	m.mu.Unlock()

	if err := m.GoToStow(); err == nil {
		t.Fatal("GoToStow should surface the SLEW_TO rejection")
	}
	if got, want := p.sent(), "2,1\n8,2\n5,3,10,20\n"; got != want {
		t.Fatalf("wire = %q, want %q", got, want)
	}
	ra, dec := m.currentAuthIDs(m.conn)
	if ra != 0 || dec != 0 {
		t.Fatalf("TRACKING_STOP side effect lost: authID = %v %v, want 0 0", ra, dec)
	}
}

// TestConfigLoadFailedRecoversAfterSetStow verifies a successful explicit SET STOW
// clears the config-load-failed flag, so the stored position becomes available
// without a restart.
func TestConfigLoadFailedRecoversAfterSetStow(t *testing.T) {
	p := newScriptedPort(
		stowState(1, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0), // SetStow STATE
		stowState(2, 0, 12.5, -33.0, 0, 0, 0, 0, 0, 0), // GoToStow STATE
		"5,3,0\n", // SLEW_TO
	)
	m := newStowMount(t, p, "H300")
	m.configLoadFailed = true

	if err := m.SetStow(); err != nil {
		t.Fatalf("SetStow: %v", err)
	}
	if err := m.GoToStow(); err != nil {
		t.Fatalf("GoToStow after recovery: %v", err)
	}
	if got, want := p.sent(), "2,1\n2,2\n5,3,12.5,-33\n"; got != want {
		t.Fatalf("wire = %q, want %q", got, want)
	}
}
