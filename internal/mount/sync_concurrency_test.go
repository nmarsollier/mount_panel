package mount

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// gatedPort is a test-only scripted serial port that can gate (block) the response to
// the first request matching gateCmd, and signals every issued request so a test can
// assert operation ordering without sleeps.
type gatedPort struct {
	mu          sync.Mutex
	lines       []string
	idx         int
	written     []string
	gateCmd     string // request prefix to gate ("" = never)
	gateCount   int    // gate the Nth matching request (1-based; 0 → first)
	gateSeen    int
	gatePending bool
	release     chan struct{} // close once to release the blocked response
	reqSignal   chan struct{} // Write signals; Read waits (one per request)
	reqCh       chan string   // one element per issued request (buffered)
	closed      chan struct{}
	once        sync.Once
}

func newGatedPort(lines ...string) *gatedPort {
	return &gatedPort{
		lines:     lines,
		release:   make(chan struct{}),
		reqSignal: make(chan struct{}, 1),
		reqCh:     make(chan string, 64),
		closed:    make(chan struct{}),
	}
}

func (p *gatedPort) Read(b []byte) (int, error) {
	select {
	case <-p.reqSignal:
	case <-p.closed:
		return 0, errors.New("closed")
	}
	p.mu.Lock()
	gate := p.gatePending
	if gate {
		p.gatePending = false
	}
	if p.idx >= len(p.lines) {
		p.mu.Unlock()
		return 0, errors.New("no more responses")
	}
	line := p.lines[p.idx]
	p.idx++
	p.mu.Unlock()
	if gate {
		select {
		case <-p.release:
		case <-p.closed:
			return 0, errors.New("closed")
		}
	}
	return copy(b, line), nil
}

func (p *gatedPort) Write(b []byte) (int, error) {
	s := string(b)
	p.mu.Lock()
	p.written = append(p.written, s)
	if p.gateCmd != "" && !p.gatePending && strings.HasPrefix(s, p.gateCmd) {
		p.gateSeen++
		if p.gateSeen >= p.gateCount || p.gateCount == 0 {
			p.gatePending = true
		}
	}
	p.mu.Unlock()
	select {
	case p.reqSignal <- struct{}{}:
	default:
	}
	select {
	case p.reqCh <- s:
	default:
	}
	return len(b), nil
}

func (p *gatedPort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.written, "\n")
}

func (p *gatedPort) Close() error                       { p.once.Do(func() { close(p.closed) }); return nil }
func (p *gatedPort) SetMode(*serial.Mode) error         { return nil }
func (p *gatedPort) Drain() error                       { return nil }
func (p *gatedPort) ResetInputBuffer() error            { return nil }
func (p *gatedPort) ResetOutputBuffer() error           { return nil }
func (p *gatedPort) SetDTR(bool) error                  { return nil }
func (p *gatedPort) SetRTS(bool) error                  { return nil }
func (p *gatedPort) SetReadTimeout(time.Duration) error { return nil }
func (p *gatedPort) Break(time.Duration) error          { return nil }
func (p *gatedPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

// newGatedMount builds a Mount over a gated transport with caps and a site, gating
// the first request matching gateCmd.
func newGatedMount(t *testing.T, gateCmd string, lines ...string) (*Mount, *gatedPort) {
	t.Helper()
	p := newGatedPort(lines...)
	p.gateCmd = gateCmd
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, germanCaps())
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}
	return m, p
}

const gatedState = "2,%d,0,0,12.500000,-33.000000,0,0,0,0,0,0,0,1,0,0,0,3,9999,0.000000000,0.000000000,0,2,0.000000000,0.000000000,0.000000000,0.000000000,0,0.000000000\n"
const gatedConfig = "3,%d,0,3,-100.000000,100.000000,-150.000000,150.000000\n"

// waitRequest waits for the next issued request matching prefix (bounded).
func waitRequest(t *testing.T, p *gatedPort, prefix string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case r := <-p.reqCh:
			if strings.HasPrefix(r, prefix) {
				return
			}
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatalf("request %q not issued", prefix)
}

// notDone asserts the operation (done channel) has not completed within a short bound.
func notDone(t *testing.T, done <-chan error, desc string) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("%s completed before release: %v", desc, err)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestG01SyncConcurrentRead gates the Sync STATE, runs a cached read while the Sync
// holds opMu, and asserts the read observes the coherent (old) reference, then the
// released Sync publishes the new reference atomically.
func TestG01SyncConcurrentRead(t *testing.T) {
	m, p := newGatedMount(t, "2,", fmt.Sprintf(gatedState, 1), fmt.Sprintf(gatedState, 2))
	p.gateCount = 2 // gate the sync's STATE (the 2nd "2," request)
	// Populate the STATE cache so the concurrent read is a cache hit (no opMu).
	uncorrectedRA, err := m.RightAscension()
	if err != nil {
		t.Fatal(err)
	}
	_ = uncorrectedRA

	// Drain the queued cache-population request so waitRequest below observes the
	// Sync's STATE, not the earlier read.
drain:
	for {
		select {
		case <-p.reqCh:
		default:
			break drain
		}
	}

	done := make(chan error, 1)
	go func() { done <- m.SyncToCoordinates(6.0, -50.0) }()
	waitRequest(t, p, "2,") // Sync issued its (gated) STATE; it holds opMu

	// Concurrent read: cache hit, observes the old (nil) reference (up to the tiny
	// sidereal drift between the two reads).
	ra, err := m.RightAscension()
	if err != nil {
		t.Fatal(err)
	}
	if ra < uncorrectedRA-1e-3 || ra > uncorrectedRA+1e-3 {
		t.Fatalf("concurrent read observed %.4f, want uncorrected %.4f (coherent snapshot)", ra, uncorrectedRA)
	}

	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if m.sync == nil {
		t.Fatal("reference not published after release")
	}
	// A read after release observes the corrected reference (the sync direction).
	ra2, err := m.RightAscension()
	if err != nil {
		t.Fatal(err)
	}
	if sep := angularSeparationDeg(ra2, mustDec(t, m), 6.0, -50.0); sep > 0.05 {
		t.Fatalf("post-sync read separation %.4f° from reference", sep)
	}
}

// mustDec is a tiny helper returning the current Declination.
func mustDec(t *testing.T, m *Mount) float64 {
	t.Helper()
	d, err := m.Declination()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestG02SyncConcurrentGoto verifies a GOTO serializes behind an in-flight Sync.
func TestG02SyncConcurrentGoto(t *testing.T) {
	m, p := newGatedMount(t, "2,",
		fmt.Sprintf(gatedState, 1),  // sync STATE
		fmt.Sprintf(gatedState, 2),  // goto STATE
		fmt.Sprintf(gatedConfig, 3), // goto CONFIG
		"5,4,0\n",                   // goto SLEW_TO response
	)
	done := make(chan error, 1)
	go func() { done <- m.SyncToCoordinates(6.0, -50.0) }()
	waitRequest(t, p, "2,")

	gotoDone := make(chan error, 1)
	go func() { gotoDone <- m.SlewTo(6.05, -49.5) }()
	notDone(t, gotoDone, "GOTO") // blocked on opMu held by Sync

	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-gotoDone; err != nil {
		t.Fatal(err)
	}
	// Recorded order: sync STATE before GOTO SLEW_TO.
	s := p.sent()
	if i, j := strings.Index(s, "2,"), strings.Index(s, "5,"); i < 0 || j < 0 || i > j {
		t.Fatalf("command order wrong: %q", s)
	}
	// Verify the recorded destination corresponds to the new reference: the forward
	// reconstruction of the destination must equal the inverse-corrected target
	// R⁻¹(6.05, −49.5) (G02).
	var slews []string
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "5,") {
			slews = append(slews, line)
		}
	}
	if len(slews) != 1 {
		t.Fatalf("expected one SLEW_TO, got %d", len(slews))
	}
	f := strings.Split(slews[0], ",")
	if len(f) != 4 {
		t.Fatalf("SLEW_TO arity %d: %q", len(f), slews[0])
	}
	raDest, err := strconv.ParseFloat(f[2], 64)
	if err != nil {
		t.Fatalf("ra_dest parse: %v", err)
	}
	decDest, err := strconv.ParseFloat(f[3], 64)
	if err != nil {
		t.Fatalf("dec_dest parse: %v", err)
	}
	r := m.sync
	if r == nil {
		t.Fatal("reference not established")
	}
	lst := lstHours(-68.5, m.unixSeconds())
	dest := AxisCoordinates{RaAxisDeg: raDest, DecAxisDeg: decDest}
	forward := germanAxisToEquatorial(GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: m.unixSeconds()}, 90, dest)
	haT := 15.0 * (lst - 6.05)
	haInv, decInv := rotateHADec(r, haT, -49.5, true)
	raInv := normalizeHours(lst - haInv/15.0)
	if sep := angularSeparationDeg(forward.RaHours, forward.DecDeg, raInv, decInv); sep > 0.3 {
		t.Fatalf("GOTO destination forward %.4f° from corrected target (arrival drift)", sep)
	}
}

// TestG03SyncConcurrentSiteMutation verifies a concurrent site mutation serializes
// behind Sync and invalidates the published reference (G03).
func TestG03SyncConcurrentSiteMutation(t *testing.T) {
	m, p := newGatedMount(t, "2,", fmt.Sprintf(gatedState, 1))
	m.configFile = filepath.Join(t.TempDir(), "config.json")

	done := make(chan error, 1)
	go func() { done <- m.SyncToCoordinates(6.0, -50.0) }()
	waitRequest(t, p, "2,")

	siteDone := make(chan error, 1)
	go func() { siteDone <- m.SetSiteLatitude(10) }()
	notDone(t, siteDone, "site mutation")

	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-siteDone; err != nil {
		t.Fatal(err)
	}
	if m.sync != nil {
		t.Fatal("reference not invalidated after concurrent site mutation")
	}
}

// TestG04SyncConcurrentUTCMutation verifies a concurrent UTC mutation serializes
// behind Sync and invalidates the reference (G04).
func TestG04SyncConcurrentUTCMutation(t *testing.T) {
	m, p := newGatedMount(t, "2,", fmt.Sprintf(gatedState, 1))

	done := make(chan error, 1)
	go func() { done <- m.SyncToCoordinates(6.0, -50.0) }()
	waitRequest(t, p, "2,")

	utcDone := make(chan error, 1)
	go func() { utcDone <- m.SetUTCDate("2026-09-28T02:00:00Z") }()
	notDone(t, utcDone, "UTC mutation")

	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-utcDone; err != nil {
		t.Fatal(err)
	}
	if m.sync != nil {
		t.Fatal("reference not invalidated after concurrent UTC mutation")
	}
}

// TestG05SyncConcurrentDisconnect verifies a concurrent disconnect serializes behind
// Sync and the reference cannot survive into a replacement session (G05).
func TestG05SyncConcurrentDisconnect(t *testing.T) {
	m, p := newGatedMount(t, "2,", fmt.Sprintf(gatedState, 1))

	done := make(chan error, 1)
	go func() { done <- m.SyncToCoordinates(6.0, -50.0) }()
	waitRequest(t, p, "2,")

	discDone := make(chan struct{})
	go func() { m.Disconnect(); close(discDone) }()
	select {
	case <-discDone:
		t.Fatal("disconnect completed before release")
	case <-time.After(50 * time.Millisecond):
	}

	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-discDone
	if m.sync != nil {
		t.Fatal("reference survived session disconnect")
	}
}

// TestG06GotoAdmissionContextMutation establishes a nontrivial reference, then verifies
// a concurrent site mutation cannot interleave with GOTO planning/admission (opMu
// serialization) and invalidates the reference afterward (G06).
func TestG06GotoAdmissionContextMutation(t *testing.T) {
	m, p := newGatedMount(t, "2,",
		fmt.Sprintf(gatedState, 1),  // sync STATE
		fmt.Sprintf(gatedState, 2),  // goto STATE (gated)
		fmt.Sprintf(gatedConfig, 3), // goto CONFIG
		"5,4,0\n",                   // goto SLEW_TO response
	)
	p.gateCount = 2 // gate the GOTO's STATE (2nd "2," request)
	m.configFile = filepath.Join(t.TempDir(), "config.json")

	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if m.sync == nil {
		t.Fatal("reference not active before GOTO")
	}
drain:
	for {
		select {
		case <-p.reqCh:
		default:
			break drain
		}
	}

	gotoDone := make(chan error, 1)
	go func() { gotoDone <- m.SlewTo(6.05, -49.5) }()
	waitRequest(t, p, "2,")

	siteDone := make(chan error, 1)
	go func() { siteDone <- m.SetSiteLatitude(10) }()
	notDone(t, siteDone, "site mutation during GOTO admission")

	close(p.release)
	if err := <-gotoDone; err != nil {
		t.Fatal(err)
	}
	if err := <-siteDone; err != nil {
		t.Fatal(err)
	}
	if m.sync != nil {
		t.Fatal("reference not invalidated after GOTO + site mutation")
	}
}

// TestG07SyncConcurrentABAMutation verifies an A→B→A site mutation serializes behind
// Sync and does not resurrect the reference (G07).
func TestG07SyncConcurrentABAMutation(t *testing.T) {
	m, p := newGatedMount(t, "2,", fmt.Sprintf(gatedState, 1))
	m.configFile = filepath.Join(t.TempDir(), "config.json")

	done := make(chan error, 1)
	go func() { done <- m.SyncToCoordinates(6.0, -50.0) }()
	waitRequest(t, p, "2,")

	abaDone := make(chan error, 1)
	go func() {
		if err := m.SetSiteLatitude(10); err != nil {
			abaDone <- err
			return
		}
		abaDone <- m.SetSiteLatitude(-32.5)
	}()
	notDone(t, abaDone, "A→B→A mutation")

	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-abaDone; err != nil {
		t.Fatal(err)
	}
	if m.sync != nil {
		t.Fatal("reference resurrected after concurrent A→B→A")
	}
}

// TestG08SlewToTargetSessionReplacement verifies a concurrent session replacement
// serializes behind SlewToTarget and the old-session target is not admitted after the
// replacement (G08).
func TestG08SlewToTargetSessionReplacement(t *testing.T) {
	m, p := newGatedMount(t, "2,",
		fmt.Sprintf(gatedState, 1),  // SlewToTarget STATE (gated)
		fmt.Sprintf(gatedConfig, 2), // SlewToTarget CONFIG
		"5,3,0\n",                   // SLEW_TO response
	)
	if err := m.SetTargetRA(6.0); err != nil {
		t.Fatal(err)
	}
	if err := m.SetTargetDec(-50.0); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- m.SlewToTarget() }()
	waitRequest(t, p, "2,")

	discDone := make(chan struct{})
	go func() { m.Disconnect(); close(discDone) }()
	select {
	case <-discDone:
		t.Fatal("disconnect completed before release")
	case <-time.After(50 * time.Millisecond):
	}

	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-discDone

	// Establish a replacement session over a second transport and verify the old
	// target is cleared and no old-session movement reaches it (G08).
	p2 := newGatedPort()
	c2 := &mountproto.Client{CSVClient: proto.NewCSVClient(p2, "fake", time.Second)}
	t.Cleanup(func() { c2.Close() })
	m.mu.Lock()
	m.conn = c2
	m.caps = germanCaps()
	m.bootID = 9999
	m.bootIDSet = true
	m.mu.Unlock()

	if err := m.SlewToTarget(); err != ErrTargetNotSet {
		t.Fatalf("SlewToTarget on replacement session = %v, want ErrTargetNotSet", err)
	}
	if strings.Contains(p2.sent(), "5,") {
		t.Fatalf("old-session SLEW_TO reached the replacement transport: %q", p2.sent())
	}
}

// Sequential lifecycle invariants (preserved from the earlier checkpoint — not
// classified as concurrency coverage, but useful as deterministic regressions).

// TestSyncInvalidatedOnSiteChangeSeq verifies a latitude change clears the reference.
func TestSyncInvalidatedOnSiteChangeSeq(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3))
	m.configFile = filepath.Join(t.TempDir(), "config.json")
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.SetSiteLatitude(10); err != nil {
		t.Fatal(err)
	}
	if m.sync != nil {
		t.Fatal("reference not cleared on latitude change")
	}
}

// TestSyncContextABANotResurrectedSeq verifies an A→B→A change does not resurrect.
func TestSyncContextABANotResurrectedSeq(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3))
	m.configFile = filepath.Join(t.TempDir(), "config.json")
	if err := m.SyncToCoordinates(6.0, -50.0); err != nil {
		t.Fatal(err)
	}
	if err := m.SetSiteLatitude(10); err != nil {
		t.Fatal(err)
	}
	if err := m.SetSiteLatitude(-32.5); err != nil {
		t.Fatal(err)
	}
	if m.sync != nil {
		t.Fatal("reference resurrected on A→B→A")
	}
}

// TestSlewToTargetSessionConsistencySeq verifies the old-session target is cleared.
func TestSlewToTargetSessionConsistencySeq(t *testing.T) {
	m, _ := newSyncMount(t, stateResp(1, 0, 0, 3))
	if err := m.SetTargetRA(6.0); err != nil {
		t.Fatal(err)
	}
	if err := m.SetTargetDec(-50.0); err != nil {
		t.Fatal(err)
	}
	m.Disconnect()
	if err := m.SlewToTarget(); err != ErrTargetNotSet {
		t.Fatalf("SlewToTarget after disconnect = %v, want ErrTargetNotSet", err)
	}
}
