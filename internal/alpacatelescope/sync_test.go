package alpacatelescope

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// setDisconnectedMount installs a disconnected singleton mount so Alpaca sync
// operations exercise the connection/contract error paths deterministically.
func setDisconnectedMount() {
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
}

// setConnectedMount installs a physically- and logically-connected singleton mount
// (no scripted responses) so the model's validation/error paths are exercised past
// the connection precondition.
func setConnectedMount(t *testing.T) {
	t.Helper()
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(newBlockPort(), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	mount.SetInstance(mount.NewForTest(c, 0, true, nil))
}

// TestSyncCapabilities verifies CanSync is advertised and CanSyncAltAz stays false.
func TestSyncCapabilities(t *testing.T) {
	setDisconnectedMount()

	r := runHandler(t, getCanSync, "")
	if r.ErrorNumber != 0 || string(r.Value) != "true" {
		t.Fatalf("cansync = (ErrorNumber=%d, Value=%s), want (0, true)", r.ErrorNumber, r.Value)
	}
	r = runHandler(t, getCanSyncAltAz, "")
	if string(r.Value) != "false" {
		t.Fatalf("cansyncaltaz Value=%s, want false", r.Value)
	}
}

// TestSyncToAltAzNotImplemented verifies SyncToAltAz remains NotImplemented.
func TestSyncToAltAzNotImplemented(t *testing.T) {
	setDisconnectedMount()
	r := runHandler(t, putSyncToAltAz, "")
	if r.ErrorNumber != alpaca.ErrNotImplemented {
		t.Fatalf("synctoaltaz ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotImplemented)
	}
}

// TestSyncToCoordinatesDisconnected verifies a disconnected sync returns NotConnected (1031).
func TestSyncToCoordinatesDisconnected(t *testing.T) {
	setDisconnectedMount()
	r := runHandler(t, putSyncToCoordinates, "RightAscension=6&Declination=-50")
	if r.ErrorNumber != alpaca.ErrNotConnected {
		t.Fatalf("disconnected sync ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
}

// TestSyncToCoordinatesInvalidValue verifies an out-of-range coordinate returns InvalidValue (1025).
func TestSyncToCoordinatesInvalidValue(t *testing.T) {
	setConnectedMount(t)
	r := runHandler(t, putSyncToCoordinates, "RightAscension=25&Declination=-50")
	if r.ErrorNumber != alpaca.ErrInvalidValue {
		t.Fatalf("invalid RA ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidValue)
	}
}

// TestSyncToTargetUnsetTarget verifies an unset target returns ValueNotSet (1026).
func TestSyncToTargetUnsetTarget(t *testing.T) {
	setConnectedMount(t)
	r := runHandler(t, putSyncToTarget, "")
	if r.ErrorNumber != alpaca.ErrValueNotSet {
		t.Fatalf("unset target ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrValueNotSet)
	}
}

// TestMountErrorNumberSyncSpecific verifies the Sync-specific error mappings.
func TestMountErrorNumberSyncSpecific(t *testing.T) {
	if got := mountErrorNumber(mount.ErrParked); got != alpaca.ErrInvalidWhileParked {
		t.Errorf("ErrParked → %d, want %d", got, alpaca.ErrInvalidWhileParked)
	}
	if got := mountErrorNumber(mount.ErrTargetNotSet); got != alpaca.ErrValueNotSet {
		t.Errorf("ErrTargetNotSet → %d, want %d", got, alpaca.ErrValueNotSet)
	}
	if got := mountErrorNumber(&mountproto.Error{Code: mountproto.ResultInvalidState, Name: "moving"}); got != alpaca.ErrInvalidOperation {
		t.Errorf("invalidOperation → %d, want %d", got, alpaca.ErrInvalidOperation)
	}
}

// scriptedSyncPort serves a fixed sequence of CSV responses and records every write,
// for driving the full Alpaca handler → mount model → transport path.
type scriptedSyncPort struct {
	mu      sync.Mutex
	lines   []string
	idx     int
	written []byte
	trigger chan struct{}
	closed  chan struct{}
	once    sync.Once
}

func newScriptedSyncPort(lines ...string) *scriptedSyncPort {
	return &scriptedSyncPort{lines: lines, trigger: make(chan struct{}, 1), closed: make(chan struct{})}
}

func (p *scriptedSyncPort) Read(b []byte) (int, error) {
	select {
	case <-p.trigger:
	case <-p.closed:
		return 0, errors.New("closed")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idx >= len(p.lines) {
		return 0, errors.New("no more responses")
	}
	n := copy(b, p.lines[p.idx])
	p.idx++
	return n, nil
}

func (p *scriptedSyncPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.mu.Unlock()
	select {
	case p.trigger <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *scriptedSyncPort) Close() error                       { p.once.Do(func() { close(p.closed) }); return nil }
func (p *scriptedSyncPort) SetMode(*serial.Mode) error         { return nil }
func (p *scriptedSyncPort) Drain() error                       { return nil }
func (p *scriptedSyncPort) ResetInputBuffer() error            { return nil }
func (p *scriptedSyncPort) ResetOutputBuffer() error           { return nil }
func (p *scriptedSyncPort) SetDTR(bool) error                  { return nil }
func (p *scriptedSyncPort) SetRTS(bool) error                  { return nil }
func (p *scriptedSyncPort) SetReadTimeout(time.Duration) error { return nil }
func (p *scriptedSyncPort) Break(time.Duration) error          { return nil }
func (p *scriptedSyncPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

// syncCaps builds a German capabilities fixture for the end-to-end sync test.
func syncCaps() *mountproto.CapabilitiesResponse {
	return &mountproto.CapabilitiesResponse{Caps: mountproto.MountCaps{
		Geometry: "german", RaReferenceOffsetDeg: 90, HighVelocityDps: 6, AccelDps2: 2,
	}}
}

// TestSyncEndToEndSimulated drives the full path — handler → model → scripted STATE →
// establishment → corrected reporting — verifying a successful sync and corrected
// coordinates (R24, simulated).
func TestSyncEndToEndSimulated(t *testing.T) {
	const state = "2,%d,0,0,12.500000,-33.000000,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n"
	p := newScriptedSyncPort(
		fmt.Sprintf(state, 1), // SyncToCoordinates fresh STATE
		fmt.Sprintf(state, 2), // RightAscension cache-miss STATE
	)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	mount.SetInstance(mount.NewForTestConnected(c, 9999, true, syncCaps(), -32.5, -68.5))

	r := runHandler(t, putSyncToCoordinates, "RightAscension=6&Declination=-50")
	if r.ErrorNumber != 0 {
		t.Fatalf("sync ErrorNumber=%d, want 0 (%s)", r.ErrorNumber, r.ErrorMessage)
	}

	r = runHandler(t, getRightAscension, "")
	if r.ErrorNumber != 0 {
		t.Fatalf("rightascension ErrorNumber=%d", r.ErrorNumber)
	}
	ra, err := strconv.ParseFloat(string(r.Value), 64)
	if err != nil {
		t.Fatalf("rightascension value %q: %v", r.Value, err)
	}
	if sep := func() float64 {
		d := math.Mod(ra-6.0, 24.0)
		if d > 12 {
			d -= 24
		}
		return math.Abs(d) * 15
	}(); sep > 0.1 {
		t.Fatalf("corrected RA %.4fh separation %.3f°, want < 0.1°", ra, sep)
	}
}

// sent returns the recorded wire traffic (request side).
func (p *scriptedSyncPort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.written)
}

// TestSyncCorrectedGotoSimulated verifies the full corrected-GOTO path: sync to a
// reference, corrected RA and DEC reporting, published target, then a GOTO to the
// synced coordinates whose recorded mechanical destination is the current position
// (the inverse correction cancels — no motion) (R24, Priority 1).
func TestSyncCorrectedGotoSimulated(t *testing.T) {
	const state = "2,%d,0,0,12.500000,-33.000000,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n"
	const config = "3,%d,0,3,-100.000000,100.000000,-150.000000,150.000000\n"
	p := newScriptedSyncPort(
		fmt.Sprintf(state, 1),  // sync STATE
		fmt.Sprintf(state, 2),  // declination read STATE
		fmt.Sprintf(state, 3),  // GOTO STATE
		fmt.Sprintf(config, 4), // GOTO CONFIG_GET
		"5,5,0\n",              // GOTO SLEW_TO response
	)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	mount.SetInstance(mount.NewForTestConnected(c, 9999, true, syncCaps(), -32.5, -68.5))

	// Successful SyncToCoordinates.
	if r := runHandler(t, putSyncToCoordinates, "RightAscension=6&Declination=-50"); r.ErrorNumber != 0 {
		t.Fatalf("sync ErrorNumber=%d (%s)", r.ErrorNumber, r.ErrorMessage)
	}
	// Corrected DEC.
	if r := runHandler(t, getDeclination, ""); r.ErrorNumber != 0 {
		t.Fatalf("declination ErrorNumber=%d", r.ErrorNumber)
	}
	if dec, err := strconv.ParseFloat(string(runHandler(t, getDeclination, "").Value), 64); err != nil || math.Abs(dec+50.0) > 0.1 {
		t.Fatalf("corrected DEC %.4f, want ≈ -50", dec)
	}
	// Published target.
	if r := runHandler(t, getTargetRightAscension, ""); string(r.Value) != "6.000000" {
		t.Fatalf("target RA = %s, want 6.000000", r.Value)
	}
	if r := runHandler(t, getTargetDeclination, ""); string(r.Value) != "-50.000000" {
		t.Fatalf("target DEC = %s, want -50.000000", r.Value)
	}
	// GOTO to the synced coordinates: the inverse correction maps back to the current
	// mechanical position (12.5, -33.0), so the recorded SLEW_TO destination equals it.
	if r := runHandler(t, putSlewToCoordinatesAsync, "RightAscension=6&Declination=-50"); r.ErrorNumber != 0 {
		t.Fatalf("goto ErrorNumber=%d (%s)", r.ErrorNumber, r.ErrorMessage)
	}
	sent := p.sent()
	if !strings.Contains(sent, "5,") {
		t.Fatalf("no SLEW_TO issued; traffic=%q", sent)
	}
	for _, line := range strings.Split(sent, "\n") {
		if strings.HasPrefix(line, "5,") {
			f := strings.Split(line, ",")
			if len(f) != 4 {
				t.Fatalf("malformed SLEW_TO: %q", line)
			}
			raDest, _ := strconv.ParseFloat(f[2], 64)
			decDest, _ := strconv.ParseFloat(f[3], 64)
			if math.Abs(raDest-12.5) > 0.01 || math.Abs(decDest+33.0) > 0.01 {
				t.Fatalf("SLEW_TO destination (%v, %v), want ≈ (12.5, -33)", raDest, decDest)
			}
		}
	}
}

// TestSyncToTargetSimulated verifies a successful SyncToTarget through the handlers
// and that both corrected RA and DEC match the requested reference (R32).
func TestSyncToTargetSimulated(t *testing.T) {
	const state = "2,%d,0,0,12.500000,-33.000000,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n"
	p := newScriptedSyncPort(fmt.Sprintf(state, 1), fmt.Sprintf(state, 2))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	mount.SetInstance(mount.NewForTestConnected(c, 9999, true, syncCaps(), -32.5, -68.5))

	if r := runHandler(t, putTargetRightAscension, "TargetRightAscension=6"); r.ErrorNumber != 0 {
		t.Fatalf("target RA ErrorNumber=%d", r.ErrorNumber)
	}
	if r := runHandler(t, putTargetDeclination, "TargetDeclination=-50"); r.ErrorNumber != 0 {
		t.Fatalf("target DEC ErrorNumber=%d", r.ErrorNumber)
	}
	if r := runHandler(t, putSyncToTarget, ""); r.ErrorNumber != 0 {
		t.Fatalf("synctotarget ErrorNumber=%d (%s)", r.ErrorNumber, r.ErrorMessage)
	}

	ra, err := strconv.ParseFloat(string(runHandler(t, getRightAscension, "").Value), 64)
	if err != nil {
		t.Fatalf("rightascension value: %v", err)
	}
	dec, err := strconv.ParseFloat(string(runHandler(t, getDeclination, "").Value), 64)
	if err != nil {
		t.Fatalf("declination value: %v", err)
	}
	if math.Abs(math.Mod(ra-6.0+12.0, 24.0)-12.0)*15 > 0.1 {
		t.Fatalf("corrected RA %.4fh, want ≈ 6h", ra)
	}
	if math.Abs(dec+50.0) > 0.1 {
		t.Fatalf("corrected DEC %.4f, want ≈ -50", dec)
	}
}

// TestSyncGotoDifferentTargetSimulated verifies a GOTO to a different target issues a
// well-formed SLEW_TO (correct command id, arity and parseable destination) whose
// mechanical destination differs from the current position; the independent
// destination correctness is asserted by TestGermanPlanGotoInverseConsistent (R31).
func TestSyncGotoDifferentTargetSimulated(t *testing.T) {
	const state = "2,%d,0,0,12.500000,-33.000000,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n"
	const config = "3,%d,0,3,-100.000000,100.000000,-150.000000,150.000000\n"
	p := newScriptedSyncPort(
		fmt.Sprintf(state, 1),  // sync STATE
		fmt.Sprintf(state, 2),  // GOTO STATE
		fmt.Sprintf(config, 3), // GOTO CONFIG_GET
		"5,4,0\n",              // GOTO SLEW_TO response
	)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	mount.SetInstance(mount.NewForTestConnected(c, 9999, true, syncCaps(), -32.5, -68.5))

	if r := runHandler(t, putSyncToCoordinates, "RightAscension=6&Declination=-50"); r.ErrorNumber != 0 {
		t.Fatalf("sync ErrorNumber=%d", r.ErrorNumber)
	}
	if r := runHandler(t, putSlewToCoordinatesAsync, "RightAscension=6.05&Declination=-49.5"); r.ErrorNumber != 0 {
		t.Fatalf("goto ErrorNumber=%d (%s)", r.ErrorNumber, r.ErrorMessage)
	}
	cmdPrefix := fmt.Sprint(mountproto.CmdSlewTo) + ","
	var dest string
	for _, line := range strings.Split(p.sent(), "\n") {
		if strings.HasPrefix(line, cmdPrefix) {
			dest = line
		}
	}
	if dest == "" {
		t.Fatal("no SLEW_TO issued")
	}
	f := strings.Split(dest, ",")
	if len(f) != 4 {
		t.Fatalf("SLEW_TO arity %d, want 4: %q", len(f), dest)
	}
	raDest, err := strconv.ParseFloat(f[2], 64)
	if err != nil {
		t.Fatalf("SLEW_TO ra_dest parse: %v (%q)", err, dest)
	}
	decDest, err := strconv.ParseFloat(f[3], 64)
	if err != nil {
		t.Fatalf("SLEW_TO dec_dest parse: %v (%q)", err, dest)
	}
	if math.Abs(raDest-12.5) < 0.01 && math.Abs(decDest+33.0) < 0.01 {
		t.Fatalf("GOTO to a different target produced the current position (%v, %v)", raDest, decDest)
	}
}

// TestTargetGetterUnsetHTTP verifies reading an unset target coordinate returns
// InvalidOperation (1035) per the ASCOM contract (CP5.4).
func TestTargetGetterUnsetHTTP(t *testing.T) {
	setDisconnectedMount()
	if r := runHandler(t, getTargetRightAscension, ""); r.ErrorNumber != alpaca.ErrInvalidOperation {
		t.Fatalf("unset target RA ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidOperation)
	}
	if r := runHandler(t, getTargetDeclination, ""); r.ErrorNumber != alpaca.ErrInvalidOperation {
		t.Fatalf("unset target DEC ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrInvalidOperation)
	}
}

// TestEquatorialSystemUnchanged verifies EquatorialSystem retains its advertised value
// (1 = topocentric/mean-of-date) (A04).
func TestEquatorialSystemUnchanged(t *testing.T) {
	setDisconnectedMount()
	r := runHandler(t, getEquatorialSystem, "")
	if r.ErrorNumber != 0 || string(r.Value) != "1" {
		t.Fatalf("equatorialsystem = (ErrorNumber=%d, Value=%s), want (0, 1)", r.ErrorNumber, r.Value)
	}
}

// TestSlewToTargetAsyncWithSync exercises the Alpaca SlewToTargetAsync handler with an
// active synchronization reference: set target → sync → SlewToTargetAsync, verifying
// admission and a recorded corrected SLEW_TO (D04 at the HTTP boundary).
func TestSlewToTargetAsyncWithSync(t *testing.T) {
	const state = "2,%d,0,0,12.500000,-33.000000,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n"
	const config = "3,%d,0,3,-100.000000,100.000000,-150.000000,150.000000\n"
	p := newScriptedSyncPort(
		fmt.Sprintf(state, 1),  // sync STATE
		fmt.Sprintf(state, 2),  // SlewToTarget STATE
		fmt.Sprintf(config, 3), // SlewToTarget CONFIG
		"5,4,0\n",              // SLEW_TO response
	)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	mount.SetInstance(mount.NewForTestConnected(c, 9999, true, syncCaps(), -32.5, -68.5))

	if r := runHandler(t, putTargetRightAscension, "TargetRightAscension=6.05"); r.ErrorNumber != 0 {
		t.Fatalf("target RA ErrorNumber=%d", r.ErrorNumber)
	}
	if r := runHandler(t, putTargetDeclination, "TargetDeclination=-49.5"); r.ErrorNumber != 0 {
		t.Fatalf("target DEC ErrorNumber=%d", r.ErrorNumber)
	}
	if r := runHandler(t, putSyncToCoordinates, "RightAscension=6&Declination=-50"); r.ErrorNumber != 0 {
		t.Fatalf("sync ErrorNumber=%d", r.ErrorNumber)
	}
	if r := runHandler(t, putSlewToTargetAsync, ""); r.ErrorNumber != 0 {
		t.Fatalf("SlewToTargetAsync ErrorNumber=%d (%s)", r.ErrorNumber, r.ErrorMessage)
	}
	cmdPrefix := fmt.Sprint(mountproto.CmdSlewTo) + ","
	var dest string
	for _, line := range strings.Split(p.sent(), "\n") {
		if strings.HasPrefix(line, cmdPrefix) {
			dest = line
		}
	}
	if dest == "" {
		t.Fatal("SlewToTargetAsync issued no SLEW_TO")
	}
	f := strings.Split(dest, ",")
	if len(f) != 4 {
		t.Fatalf("SLEW_TO arity %d: %q", len(f), dest)
	}
	if _, err := strconv.ParseFloat(f[2], 64); err != nil {
		t.Fatalf("ra_dest parse: %v", err)
	}
	if _, err := strconv.ParseFloat(f[3], 64); err != nil {
		t.Fatalf("dec_dest parse: %v", err)
	}
}
