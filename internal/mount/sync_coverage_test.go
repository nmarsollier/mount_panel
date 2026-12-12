package mount

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// These tests complete the acceptance scenarios that establish a nontrivial
// reference and then verify preservation or invalidation across operations (C12,
// D04–D17, E02–E04, E09, E11–E13).

// newCoverageMount builds a German Mount with caps, site and a writable config file.
func newCoverageMount(t *testing.T, lines ...string) (*Mount, *scriptedPort) {
	t.Helper()
	m, p := newSyncMount(t, lines...)
	m.configFile = filepath.Join(t.TempDir(), "config.json")
	return m, p
}

// assertSynced asserts a reference is active and reports the sync direction.
func assertSynced(t *testing.T, m *Mount, ra, dec float64) {
	t.Helper()
	if m.sync == nil || m.sync.identity {
		t.Fatal("reference not established")
	}
	gotRA, err := m.RightAscension()
	if err != nil {
		t.Fatal(err)
	}
	gotDec, err := m.Declination()
	if err != nil {
		t.Fatal(err)
	}
	if sep := angularSeparationDeg(gotRA, gotDec, ra, dec); sep > 0.05 {
		t.Fatalf("corrected reporting %.4f° from reference", sep)
	}
}

// TestSyncAfterUnpark verifies a successful sync after Unpark (C12).
func TestSyncAfterUnpark(t *testing.T) {
	m, _ := newCoverageMount(t, "16,1,0\n", stateResp(2, 0, 0, 3))
	if err := m.Unpark(); err != nil {
		t.Fatal(err)
	}
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if m.sync == nil {
		t.Fatal("no reference after sync following Unpark")
	}
}

// TestAbortSlewPreservesSync verifies AbortSlew keeps an active reference (D11).
func TestAbortSlewPreservesSync(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3), stateResp(3, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.AbortSlew(); err != nil {
		t.Fatal(err)
	}
	assertSynced(t, m, 6.0, -50.0)
}

// TestFindHomePreservesSync verifies FindHome keeps an active reference (D12).
func TestFindHomePreservesSync(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3), "5,2,0\n", stateResp(3, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.FindHome(); err != nil {
		t.Fatal(err)
	}
	assertSynced(t, m, 6.0, -50.0)
}

// TestParkUnparkPreserveSync verifies Park/Unpark keep an active reference (D13).
func TestParkUnparkPreserveSync(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3), "15,2,0\n", "16,3,0\n", stateResp(4, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.Park(); err != nil {
		t.Fatal(err)
	}
	if err := m.Unpark(); err != nil {
		t.Fatal(err)
	}
	assertSynced(t, m, 6.0, -50.0)
}

// TestMoveAxisPreservesSync verifies a nonzero manual MoveAxis keeps the active
// reference and subsequent reporting, with cleanup (D14).
func TestMoveAxisPreservesSync(t *testing.T) {
	m, p := newCoverageMount(t, stateResp(1, 0, 0, 3), "10,2,0\n", "10,3,0\n", stateResp(4, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.MoveAxis(0, 1.0); err != nil { // nonzero manual rate
		t.Fatal(err)
	}
	// Stop the renewal worker and cancel the axis deterministically before reading.
	m.mu.Lock()
	if m.renewal != nil {
		m.renewal.stop()
		m.renewal = nil
	}
	m.authID[0] = 0
	m.mu.Unlock()
	_ = m.MoveAxis(0, 0) // cancel (no renewal: auth cleared)
	_ = p
	assertSynced(t, m, 6.0, -50.0)
}

// TestPulseGuidePreservesSync verifies PulseGuide keeps an active reference (D15).
func TestPulseGuidePreservesSync(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3), "12,3,0\n", stateResp(4, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.PulseGuide(0, 100); err != nil {
		t.Fatal(err)
	}
	assertSynced(t, m, 6.0, -50.0)
}

// TestDeviceStateWithSync verifies DeviceState reports corrected coordinates (D16).
func TestDeviceStateWithSync(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	ds, err := m.DeviceState()
	if err != nil {
		t.Fatal(err)
	}
	if sep := angularSeparationDeg(ds.RightAscension, ds.Declination, 6.0, -50.0); sep > 0.05 {
		t.Fatalf("DeviceState corrected coords %.4f° from reference", sep)
	}
}

// TestAltitudeAzimuthWithSync verifies Alt/Az agree with corrected RA/DEC (D17).
func TestAltitudeAzimuthWithSync(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	ra, _ := m.RightAscension()
	dec, _ := m.Declination()
	alt, err := m.Altitude()
	if err != nil {
		t.Fatal(err)
	}
	az, err := m.Azimuth()
	if err != nil {
		t.Fatal(err)
	}
	astro := m.captureAstro()
	lst := lstHours(astro.site.lon, astro.site.unixSec)
	wantAlt, wantAz := horizontal(ra, dec, astro.site.lat, lst)
	if !almostEq(alt, wantAlt, 0.01) || !almostEq(az, wantAz, 0.01) {
		t.Fatalf("Alt/Az (%v,%v) inconsistent with horizontal (%v,%v)", alt, az, wantAlt, wantAz)
	}
}

// TestDestinationSideOfPierWithSync verifies DestinationSideOfPier returns the side
// selected by the corrected planner: the AUTO policy from the current (west) side
// flips to east exactly when the corrected hour angle is >= 0 (D05).
func TestDestinationSideOfPierWithSync(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3), "3,3,0,3,-100.000000,100.000000,-150.000000,150.000000\n")
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	side, err := m.DestinationSideOfPier(6.05, -49.5)
	if err != nil {
		t.Fatal(err)
	}
	lst := lstHours(-68.5, m.unixSeconds())
	haCorr, _ := rotateHADec(m.sync, 15.0*(lst-6.05), -49.5, true)
	want := pierSideWest
	if haCorr >= 0 {
		want = pierSideEast
	}
	if side != want {
		t.Fatalf("DestinationSideOfPier = %d, want %d (corrected HA %.2f°)", side, want, haCorr)
	}
}

// TestSlewToTargetWithSync verifies a successful SlewToTarget with an active reference
// issues the corrected mechanical destination (D04).
func TestSlewToTargetWithSync(t *testing.T) {
	m, p := newCoverageMount(t,
		stateResp(1, 0, 0, 3), // sync STATE
		stateResp(2, 0, 0, 3), // SlewToTarget STATE
		fmt.Sprintf("3,%d,0,3,-100.000000,100.000000,-150.000000,150.000000\n", 3), // CONFIG
		"5,4,0\n", // SLEW_TO response
	)
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.SetTargetRA(6.05); err != nil {
		t.Fatal(err)
	}
	if err := m.SetTargetDec(-49.5); err != nil {
		t.Fatal(err)
	}
	if err := m.SlewToTarget(); err != nil {
		t.Fatal(err)
	}
	assertSlewDestination(t, p, m, 6.05, -49.5)
}

// assertSlewDestination parses the recorded SLEW_TO and verifies both mechanical
// coordinates reconstruct to the inverse-corrected target R⁻¹(ra,dec).
func assertSlewDestination(t *testing.T, p *scriptedPort, m *Mount, ra, dec float64) {
	t.Helper()
	dest := ""
	for _, line := range strings.Split(p.sent(), "\n") {
		if strings.HasPrefix(line, "5,") {
			dest = line
		}
	}
	if dest == "" {
		t.Fatal("no SLEW_TO issued")
	}
	f := strings.Split(dest, ",")
	if len(f) != 4 {
		t.Fatalf("SLEW_TO arity %d: %q", len(f), dest)
	}
	raDest, err := strconv.ParseFloat(f[2], 64)
	if err != nil {
		t.Fatalf("ra_dest parse: %v", err)
	}
	decDest, err := strconv.ParseFloat(f[3], 64)
	if err != nil {
		t.Fatalf("dec_dest parse: %v", err)
	}
	lst := lstHours(-68.5, m.unixSeconds())
	forward := germanAxisToEquatorial(GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: m.unixSeconds()}, 90,
		AxisCoordinates{RaAxisDeg: raDest, DecAxisDeg: decDest})
	haT := 15.0 * (lst - ra)
	haInv, decInv := rotateHADec(m.sync, haT, dec, true)
	raInv := normalizeHours(lst - haInv/15.0)
	if sep := angularSeparationDeg(forward.RaHours, forward.DecDeg, raInv, decInv); sep > 0.3 {
		t.Fatalf("SlewToTarget destination %.4f° from corrected target (arrival drift)", sep)
	}
}

// TestGotoDistinctTarget verifies a GOTO to a distinct target produces the corrected
// destination (D07).
func TestGotoDistinctTarget(t *testing.T) {
	m, p := newCoverageMount(t,
		stateResp(1, 0, 0, 3), // sync STATE
		stateResp(2, 0, 0, 3), // goto STATE
		fmt.Sprintf("3,%d,0,3,-100.000000,100.000000,-150.000000,150.000000\n", 3), // goto CONFIG
		"5,4,0\n", // goto SLEW_TO response
	)
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.SlewTo(6.5, -40.0); err != nil { // a distinct target
		t.Fatal(err)
	}
	assertSlewDestination(t, p, m, 6.5, -40.0)
}

// TestReplacementSessionClearsReference verifies reconnecting to the same device
// (same caps) does not retain the prior reference (E02). It reuses the existing
// replaceSession helper (which installs a same-caps replacement session).
func TestReplacementSessionClearsReference(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	old := m.conn
	replaceSession(t, m, old)
	if m.sync != nil {
		t.Fatal("same-device replacement retained the prior reference")
	}
}

// TestDifferentDeviceNoReference verifies connecting to a different device (different
// geometry/identity) does not inherit the prior reference (E03). A physical device
// replacement is exercised at the model level with distinct caps.
func TestDifferentDeviceNoReference(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	m.disconnect(m.conn)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "bft", time.Second)}
	other := germanCaps()
	other.Caps.Geometry = "fork"
	other.Caps.RaReferenceOffsetDeg = 0
	other.Name = "BFT"
	m.mu.Lock()
	m.conn = c
	m.caps = other
	m.meridianFlip = false
	m.mu.Unlock()
	t.Cleanup(func() { m.disconnect(c) })
	if m.sync != nil {
		t.Fatal("different-device replacement inherited the prior reference")
	}
}

// TestGatewayRestartDoesNotRestoreReference verifies the reference is in-memory only
// (E04).
func TestGatewayRestartDoesNotRestoreReference(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	fresh := NewForTest(nil, 9999, true, germanCaps())
	if fresh.sync != nil {
		t.Fatal("a fresh Mount retained an in-memory reference")
	}
}

// TestLongitudeChangeInvalidates verifies a longitude change clears the reference (E09).
func TestLongitudeChangeInvalidates(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.SetSiteLongitude(10); err != nil {
		t.Fatal(err)
	}
	if m.sync != nil {
		t.Fatal("reference not invalidated on longitude change")
	}
}

// TestAdvancingTimePreserves verifies normal time advance keeps the reference (E11).
func TestAdvancingTimePreserves(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3), stateResp(2, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	// A subsequent read (advancing the clock by the read latency) keeps the reference.
	assertSynced(t, m, 6.0, -50.0)
}

// TestPositionUncertainInvalidates verifies an existing reference is cleared when a
// fresh STATE reports PositionUncertain (E12).
func TestPositionUncertainInvalidates(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3), syncStateResp(2, 0, 0, 0, 0, 0, 0, 1))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if m.sync == nil {
		t.Fatal("no reference")
	}
	// AbortSlew's fresh STATE reports PositionUncertain, which invalidates the reference.
	_ = m.AbortSlew()
	if m.sync != nil {
		t.Fatal("reference not invalidated on PositionUncertain")
	}
}

// TestConfigNoChangePreserves verifies a guide-rate change (no astronomical-context
// change) keeps the reference (E13).
func TestConfigNoChangePreserves(t *testing.T) {
	m, _ := newCoverageMount(t, stateResp(1, 0, 0, 3))
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.SetGuideRateRA(0.5); err != nil {
		t.Fatal(err)
	}
	if m.sync == nil {
		t.Fatal("reference not preserved on guide-rate change")
	}
}
