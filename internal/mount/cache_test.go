package mount

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// scriptedPort serves a fixed sequence of CSV responses in order, one per Write,
// and records every written request so a test can assert the exact wire traffic.
type scriptedPort struct {
	mu      sync.Mutex
	lines   []string
	idx     int
	written []byte
	respCh  chan struct{}
	closeCh chan struct{}
	once    sync.Once
}

func newScriptedPort(lines ...string) *scriptedPort {
	return &scriptedPort{lines: lines, respCh: make(chan struct{}, 1), closeCh: make(chan struct{})}
}

func (p *scriptedPort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idx >= len(p.lines) {
		return 0, errors.New("no more responses")
	}
	n := copy(buf, p.lines[p.idx])
	p.idx++
	return n, nil
}

func (p *scriptedPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.mu.Unlock()
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *scriptedPort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.written)
}

func (p *scriptedPort) Close() error {
	p.once.Do(func() { close(p.closeCh) })
	return nil
}
func (p *scriptedPort) SetMode(*serial.Mode) error          { return nil }
func (p *scriptedPort) Drain() error                        { return nil }
func (p *scriptedPort) ResetInputBuffer() error             { return nil }
func (p *scriptedPort) ResetOutputBuffer() error            { return nil }
func (p *scriptedPort) SetDTR(bool) error                   { return nil }
func (p *scriptedPort) SetRTS(bool) error                   { return nil }
func (p *scriptedPort) SetReadTimeout(time.Duration) error  { return nil }
func (p *scriptedPort) Break(time.Duration) error           { return nil }
func (p *scriptedPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}

func stateReads(p *scriptedPort) int {
	n := 0
	for _, line := range strings.Split(p.sent(), "\n") {
		if strings.HasPrefix(line, "2,") {
			n++
		}
	}
	return n
}

func configReads(p *scriptedPort) int {
	n := 0
	for _, line := range strings.Split(p.sent(), "\n") {
		if strings.HasPrefix(line, "3,") {
			n++
		}
	}
	return n
}

// stateResp builds a STATE response (27 fields) with the given request id, state,
// tracking and config_rev, boot 9999.
func stateResp(id, state, tracking, configRev int) string {
	return fmt.Sprintf("2,%d,0,%d,%d,9999,10,-20,12.5,45.0,1.5,-33.0,3.0,0,0.0,0.0,128,0,0,0,0,0,1,1,-100.0,100.0,-150.0,150.0,%d,1000\n",
		id, state, tracking, configRev)
}

// configResp builds a CONFIG_GET response (7 fields) with the given id and
// config_rev.
func configResp(id, configRev int) string {
	return fmt.Sprintf("3,%d,0,%d,-32.890000,-68.830000,750,0.500000,0.500000,2026-09-28T02:00:00Z\n", id, configRev)
}

func newCacheMount(t *testing.T, lines ...string) (*Mount, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(lines...)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	return NewForTest(c, 9999, true, nil), p
}

// TestStateSharedAcrossConsumers verifies several Alpaca STATE consumers share
// one 100 ms acquisition.
func TestStateSharedAcrossConsumers(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 1, 3))
	if ra, err := m.RightAscension(); err != nil || ra != 1.5 {
		t.Fatalf("RightAscension = %v, %v; want 1.5", ra, err)
	}
	if dec, err := m.Declination(); err != nil || dec != -33.0 {
		t.Fatalf("Declination = %v, %v; want -33.0", dec, err)
	}
	if slewing, err := m.Slewing(); err != nil || slewing {
		t.Fatalf("Slewing = %v, %v; want false", slewing, err)
	}
	if tracking, err := m.Tracking(); err != nil || !tracking {
		t.Fatalf("Tracking = %v, %v; want true", tracking, err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (shared snapshot)", got)
	}
}

// TestMixedStateFreshness verifies the 100 ms Alpaca window renews while the
// 800 ms UI window still reuses the snapshot.
func TestMixedStateFreshness(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 1, 3), stateResp(2, 0, 1, 3), configResp(3, 3))
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (within 100 ms)", got)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (expired 100 ms snapshot renewed)", got)
	}
	// The UI (800 ms) still reuses the just-renewed STATE snapshot, then reads CONFIG.
	if st := m.Status(); st.Status != "ready" {
		t.Fatalf("Status = %q, want ready", st.Status)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (UI reuses the snapshot)", got)
	}
	if got := configReads(p); got != 1 {
		t.Fatalf("CONFIG_GET reads = %d, want 1", got)
	}
}

// TestIsPulseGuidingFreshness verifies IsPulseGuiding uses the 50 ms freshness:
// it renews after 50 ms while a 100 ms consumer still reuses.
func TestIsPulseGuidingFreshness(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 1, 3), stateResp(2, 0, 1, 3))
	if guiding, err := m.IsPulseGuiding(); err != nil || guiding {
		t.Fatalf("IsPulseGuiding = %v, %v; want false", guiding, err)
	}
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (100 ms consumer reuses the 50 ms snapshot)", got)
	}
	time.Sleep(120 * time.Millisecond)
	if _, err := m.IsPulseGuiding(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (50 ms snapshot renewed)", got)
	}
}

// TestConfigSharedAcrossConsumers verifies the informational config getters share
// one 1000 ms CONFIG_GET acquisition.
func TestConfigSharedAcrossConsumers(t *testing.T) {
	m, p := newCacheMount(t, configResp(1, 3))
	if lat, err := m.SiteLatitude(); err != nil || lat != -32.89 {
		t.Fatalf("SiteLatitude = %v, %v; want -32.89", lat, err)
	}
	if lon, err := m.SiteLongitude(); err != nil || lon != -68.83 {
		t.Fatalf("SiteLongitude = %v, %v; want -68.83", lon, err)
	}
	if elev, err := m.SiteElevation(); err != nil || elev != 750 {
		t.Fatalf("SiteElevation = %v, %v; want 750", elev, err)
	}
	if got := configReads(p); got != 1 {
		t.Fatalf("CONFIG_GET reads = %d, want 1 (shared snapshot)", got)
	}
}

// TestUTCDateFresh verifies UTCDate always performs a fresh CONFIG_GET, never a
// cache hit.
func TestUTCDateFresh(t *testing.T) {
	m, p := newCacheMount(t, configResp(1, 3), configResp(2, 4))
	if utc, err := m.UTCDate(); err != nil || utc != "2026-09-28T02:00:00Z" {
		t.Fatalf("UTCDate = %q, %v", utc, err)
	}
	if utc, err := m.UTCDate(); err != nil || utc != "2026-09-28T02:00:00Z" {
		t.Fatalf("UTCDate = %q, %v", utc, err)
	}
	if got := configReads(p); got != 2 {
		t.Fatalf("CONFIG_GET reads = %d, want 2 (UTCDate is always fresh)", got)
	}
}

// TestConcurrentStateCoalescing verifies concurrent STATE consumers coalesce onto
// one acquisition with the correct returned values.
func TestConcurrentStateCoalescing(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 1, 3))
	const n = 8
	start := make(chan struct{})
	ras := make([]float64, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			ras[i], errs[i] = m.RightAscension()
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("consumer %d err = %v", i, errs[i])
		}
		if ras[i] != 1.5 {
			t.Fatalf("consumer %d ra = %v, want 1.5", i, ras[i])
		}
	}
	if got := stateReads(p); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (coalesced)", got)
	}
}

// TestCapsSessionReuse verifies capabilities are read once and reused for the
// session, with no repeated CAPABILITIES round trips.
func TestCapsSessionReuse(t *testing.T) {
	capsBase := "1,1,0,NRM-HA,0,300.0000,0.9000,256,1.000000,3.000000,4.500000,6.000000,0.008356,0.033425,0.133698,0.534793,1.069587,2.000000,2.0000,2.0000,8.0000,-180.0000,180.0000,-180.0000,180.0000,-100.0000,100.0000,-150.0000,150.0000,383\n"
	p := newScriptedPort(capsBase)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	parsed, err := c.Capabilities()
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	m := NewForTest(c, 9999, true, parsed)

	if got, err := m.MoveAxisMax(); err != nil || got != 2.0 {
		t.Fatalf("MoveAxisMax = %v, %v; want 2.0", got, err)
	}
	if got, err := m.MoveAxisMax(); err != nil || got != 2.0 {
		t.Fatalf("MoveAxisMax = %v, %v; want 2.0", got, err)
	}
	if got := p.sent(); got != "1,1\n" {
		t.Fatalf("wire = %q, want a single CAPABILITIES read", got)
	}
}

// TestStopInvalidatesStateOnly verifies a motion command (STOP) invalidates STATE
// but not CONFIG_GET.
func TestStopInvalidatesStateOnly(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 1, 3), configResp(2, 3), "10,3,0\n", stateResp(4, 0, 1, 3))
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SiteLatitude(); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SiteLatitude(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (STOP invalidated STATE)", got)
	}
	if got := configReads(p); got != 1 {
		t.Fatalf("CONFIG_GET reads = %d, want 1 (STOP preserved CONFIG_GET)", got)
	}
}

// TestSetUTCDateInvalidatesBoth verifies a real configuration mutation
// (SetUTCDate) invalidates both STATE and CONFIG_GET, and the read-modify-write
// reads config fresh despite the valid cached snapshot.
func TestSetUTCDateInvalidatesBoth(t *testing.T) {
	m, p := newCacheMount(t,
		stateResp(1, 0, 1, 3),
		configResp(2, 3),
		"6,3,0,2026-09-28T03:00:00Z\n",
		configResp(4, 4),
		configResp(5, 4),
		stateResp(6, 0, 1, 4),
	)
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SiteLatitude(); err != nil {
		t.Fatal(err)
	}
	if err := m.SetUTCDate("2026-09-28T03:00:00Z"); err != nil {
		t.Fatalf("SetUTCDate: %v", err)
	}
	if _, err := m.SiteLatitude(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(p); got != 2 {
		t.Fatalf("STATE reads = %d, want 2 (UTC write invalidated STATE)", got)
	}
	// CONFIG_GET: the initial read, the post-write read, and the fresh post-write read.
	if got := configReads(p); got != 3 {
		t.Fatalf("CONFIG_GET reads = %d, want 3", got)
	}
	if got := p.sent(); got != "2,1\n3,2\n6,3,2026-09-28T03:00:00Z\n3,4\n3,5\n2,6\n" {
		t.Fatalf("wire = %q", got)
	}
}

// TestSetSiteReadModifyWriteFresh verifies a site write's read-modify-write reads
// CONFIG_GET fresh despite a valid cached snapshot (the proto ConfigSet uses
// c.ConfigGet directly, never the mount's config cache).
func TestSetSiteReadModifyWriteFresh(t *testing.T) {
	m, p := newCacheMount(t,
		stateResp(1, 0, 1, 3),
		configResp(2, 3),
		configResp(3, 3), // read-modify-write read (fresh)
		"4,4,0,4\n",       // CONFIG_SITE
		configResp(5, 4),  // post-write CONFIG_GET
	)
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SiteLatitude(); err != nil {
		t.Fatal(err)
	}
	if err := m.SetSiteLatitude(-31.0); err != nil {
		t.Fatalf("SetSiteLatitude: %v", err)
	}
	// The read-modify-write read (id 3) is fresh, not a reuse of the cached id 2.
	if got := configReads(p); got != 3 {
		t.Fatalf("CONFIG_GET reads = %d, want 3 (read-modify-write is fresh)", got)
	}
}

// TestDeviceStateSingleSnapshot verifies DeviceState derives its STATE properties
// from one STATE acquisition (plus one CONFIG_GET for altitude/azimuth).
func TestDeviceStateSingleSnapshot(t *testing.T) {
	p := newScriptedPort(stateResp(1, 0, 1, 3), configResp(2, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	ds, err := m.DeviceState()
	if err != nil {
		t.Fatalf("DeviceState: %v", err)
	}
	if ds.RightAscension != 1.5 || ds.Declination != -33.0 || !ds.Tracking || ds.Slewing {
		t.Fatalf("bad DeviceState: %+v", ds)
	}
	if got := p.sent(); got != "2,1\n3,2\n" {
		t.Fatalf("wire = %q, want STATE then CONFIG_GET", got)
	}
}

// TestAbortSlewPrerequisiteFresh verifies AbortSlew reads tracking state fresh
// (bypassing the cache) before the STOP, and that the restoration decision depends
// on that fresh state: the cached snapshot says "sidereal" but the fresh read says
// "none", so tracking is not restored.
func TestAbortSlewPrerequisiteFresh(t *testing.T) {
	m, p := newCacheMount(t, stateResp(1, 0, 1, 3), stateResp(2, 0, 0, 3), "10,3,0\n")
	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if err := m.AbortSlew(); err != nil {
		t.Fatalf("AbortSlew: %v", err)
	}
	if got := p.sent(); got != "2,1\n2,2\n10,3,0\n" {
		t.Fatalf("wire = %q, want fresh STATE then STOP, no tracking restore", got)
	}
}

// TestQuerySideUncached verifies DestinationSideOfPier uses the uncached
// QUERY_SIDE command (never STATE or CONFIG_GET).
func TestQuerySideUncached(t *testing.T) {
	p := newScriptedPort("20,1,0,0\n")
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	side, err := m.DestinationSideOfPier(1.5, -33.0)
	if err != nil {
		t.Fatalf("DestinationSideOfPier: %v", err)
	}
	if side != 0 {
		t.Fatalf("side = %d, want 0 (east)", side)
	}
	if got := p.sent(); got != "20,1,1.5,-33\n" {
		t.Fatalf("wire = %q, want a single QUERY_SIDE", got)
	}
}

// TestMutationInvalidationNotDisconnected verifies a STATE acquisition invalidated
// by a normal command while the session stays valid surfaces as a local
// invalid-value error, never errNotConnected.
func TestMutationInvalidationNotDisconnected(t *testing.T) {
	p := newDelayedPort(stateResp(1, 0, 1, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	done := make(chan error, 1)
	go func() { _, err := m.RightAscension(); done <- err }()
	<-p.written // STATE request written; the acquisition is in flight

	m.invalidateState(c) // a command invalidates the snapshot, session stays valid

	close(p.release)
	if err := <-done; errors.Is(err, errNotConnected) {
		t.Fatal("mutation invalidation incorrectly reported not-connected")
	} else if !errors.Is(err, ErrSnapshotInvalidated) {
		t.Fatalf("mutation invalidation = %v, want ErrSnapshotInvalidated", err)
	}
	if !m.IsConnected() {
		t.Fatal("session disconnected by a mutation-only invalidation")
	}
}

// TestSessionLossInvalidatesBothCaches verifies a disconnect invalidates and
// replaces both session-owned caches, discards capabilities, and rejects a pending
// acquisition.
func TestSessionLossInvalidatesBothCaches(t *testing.T) {
	p := newDelayedPort(stateResp(1, 0, 1, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	done := make(chan error, 1)
	go func() { _, err := m.RightAscension(); done <- err }()
	<-p.written // STATE request written; the acquisition is in flight

	oldState, oldConfig := m.stateCache, m.configCache
	m.disconnect(c) // session loss invalidates and replaces both caches

	if err := <-done; !errors.Is(err, errNotConnected) {
		t.Fatalf("pending acquisition = %v, want errNotConnected", err)
	}
	if m.stateCache == oldState || m.configCache == oldConfig {
		t.Fatal("caches not replaced on detachment")
	}
	if m.caps != nil {
		t.Fatal("capabilities not discarded on detachment")
	}
}

// TestObsoleteInvalidateStateSkipsReplacement verifies an obsolete command bound to
// a detached client does not invalidate a replacement session's STATE cache.
func TestObsoleteInvalidateStateSkipsReplacement(t *testing.T) {
	cA := &mountproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	pB := newScriptedPort(stateResp(1, 0, 1, 3))
	cB := &mountproto.Client{CSVClient: proto.NewCSVClient(pB, "fake", time.Second)}
	t.Cleanup(func() { cB.Close() })
	m := NewForTest(cB, 9999, true, nil)

	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	m.invalidateState(cA) // obsolete client

	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if got := stateReads(pB); got != 1 {
		t.Fatalf("STATE reads = %d, want 1 (obsolete invalidation must not invalidate the replacement)", got)
	}
}

// TestTerminalClosureNotOperational verifies a terminally-closed transport does not
// serve cached STATE, CONFIG_GET or CAPS as operational.
func TestTerminalClosureNotOperational(t *testing.T) {
	p := newScriptedPort(stateResp(1, 0, 1, 3), configResp(2, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, &mountproto.CapabilitiesResponse{})

	if _, err := m.RightAscension(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SiteLatitude(); err != nil {
		t.Fatal(err)
	}
	c.Close() // terminally close without detaching the model

	if _, err := m.RightAscension(); !errors.Is(err, errNotConnected) {
		t.Fatalf("RightAscension on dead transport = %v, want errNotConnected", err)
	}
	if _, err := m.SiteLatitude(); !errors.Is(err, errNotConnected) {
		t.Fatalf("SiteLatitude on dead transport = %v, want errNotConnected", err)
	}
	if _, err := m.MoveAxisMax(); !errors.Is(err, errNotConnected) {
		t.Fatalf("MoveAxisMax on dead transport = %v, want errNotConnected", err)
	}
}

// TestResetInvalidatesSession verifies RESET tears down the whole session.
func TestResetInvalidatesSession(t *testing.T) {
	m, p := newCacheMount(t, "17,1,0\n")
	if err := m.Reset(); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if m.IsConnected() {
		t.Fatal("session still connected after RESET")
	}
	if _, err := m.RightAscension(); !errors.Is(err, errNotConnected) {
		t.Fatalf("RightAscension after RESET = %v, want errNotConnected", err)
	}
	if got := p.sent(); got != "17,1\n" {
		t.Fatalf("wire = %q, want a single RESET", got)
	}
}

// TestTerminalClosureDuringInvalidation (E286) verifies a snapshot invalidated by
// a command while the transport is also terminally closed is a session loss, not a
// mutation invalidation.
func TestTerminalClosureDuringInvalidation(t *testing.T) {
	p := newDelayedPort(stateResp(1, 0, 1, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	done := make(chan error, 1)
	go func() { _, err := m.RightAscension(); done <- err }()
	<-p.written // STATE request written; the acquisition is in flight

	m.invalidateState(c) // a command invalidates the snapshot
	c.Close()            // the transport then terminally closes (still attached)

	if err := <-done; !errors.Is(err, errNotConnected) {
		t.Fatalf("terminal closure during invalidation = %v, want errNotConnected", err)
	}
}

// TestObsoleteAggregateRejected (E287) verifies a composite aggregate whose session
// is replaced mid-acquisition is discarded as not-connected.
func TestObsoleteAggregateRejected(t *testing.T) {
	p := newDelayedPort(stateResp(1, 0, 1, 3))
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	done := make(chan error, 1)
	go func() { _, err := m.DeviceState(); done <- err }()
	<-p.written // STATE request written; the aggregate is in flight

	m.mu.Lock()
	m.conn = nil // replace the session mid-acquisition
	m.mu.Unlock()
	close(p.release)

	if err := <-done; !errors.Is(err, errNotConnected) {
		t.Fatalf("obsolete aggregate = %v, want errNotConnected", err)
	}
}

// TestMovementAppendIgnoresObsoleteSession (E287) verifies an obsolete aggregate
// never modifies the replacement session's movement history.
func TestMovementAppendIgnoresObsoleteSession(t *testing.T) {
	cA := &mountproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	cB := &mountproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cB.Close() })
	m := NewForTest(cB, 9999, true, nil)

	m.movementAppend(cA, MovementSample{TsMs: 1000, Moving: true})

	if h := m.MovementHistory(); len(h.Intervals) != 0 {
		t.Fatalf("obsolete aggregate modified replacement history: %+v", h.Intervals)
	}
}

// TestSideOfPierUsesCapturedFlip (E287) verifies SideOfPier interprets the snapshot
// with the session's meridian flip: a fork reports pierUnknown regardless of the
// snapshot's pier side.
func TestSideOfPierUsesCapturedFlip(t *testing.T) {
	p := newScriptedPort(stateResp(1, 0, 1, 3)) // pier side east in the snapshot
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, false, nil) // fork: meridianFlip=false

	side, err := m.SideOfPier()
	if err != nil {
		t.Fatalf("SideOfPier: %v", err)
	}
	if side != pierUnknown {
		t.Fatalf("fork SideOfPier = %d, want pierUnknown (-1)", side)
	}
}

// TestSetUTCDateHandshakeRequiredInvalidates (E285) verifies a HANDSHAKE_REQUIRED
// from the UTC write detaches the session.
func TestSetUTCDateHandshakeRequiredInvalidates(t *testing.T) {
	m, p := newCacheMount(t, "6,1,2\n")
	err := m.SetUTCDate("2026-09-28T03:00:00Z")
	var pe *mountproto.Error
	if !errors.As(err, &pe) || pe.Code != mountproto.ResultHandshakeRequired {
		t.Fatalf("want HANDSHAKE_REQUIRED, got %v", err)
	}
	if m.IsConnected() {
		t.Fatal("session still connected after HANDSHAKE_REQUIRED")
	}
	if got := p.sent(); got != "6,1,2026-09-28T03:00:00Z\n" {
		t.Fatalf("wire = %q", got)
	}
}

// TestStatusTerminalClosureDuringConfig (E289) verifies a successful STATE
// acquisition followed by a terminal transport closure during CONFIG_GET does not
// present the closed session as operational, and publishes no movement history.
func TestStatusTerminalClosureDuringConfig(t *testing.T) {
	p := newScriptedPort(stateResp(1, 0, 1, 3)) // STATE only; the CONFIG_GET read errors out
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := NewForTest(c, 9999, true, nil)

	st := m.Status()
	if st.Status != "disconnected" {
		t.Fatalf("Status = %q, want disconnected (terminal closure during CONFIG_GET)", st.Status)
	}
	if h := m.MovementHistory(); len(h.Intervals) != 0 {
		t.Fatalf("movement history published from an invalid aggregate: %+v", h.Intervals)
	}
}

// TestSetUTCDateObsoleteDoesNotSetManualUTC (E285) verifies an obsolete UTC
// command whose session is replaced during the write does not modify the
// replacement session's manualUTC.
func TestSetUTCDateObsoleteDoesNotSetManualUTC(t *testing.T) {
	p := newDelayedPort("6,1,0,2026-09-28T03:00:00Z\n")
	cA := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { cA.Close() })
	cB := &mountproto.Client{CSVClient: proto.NewCSVClient(newScriptedPort(), "fake", time.Second)}
	t.Cleanup(func() { cB.Close() })
	m := NewForTest(cA, 9999, true, nil)

	done := make(chan error, 1)
	go func() { done <- m.SetUTCDate("2026-09-28T03:00:00Z") }()
	<-p.written // CONFIG_UTC written; the UTC write is in flight

	// Replace the session while the UTC write is in flight.
	m.disconnect(cA)
	m.mu.Lock()
	m.conn = cB
	m.mu.Unlock()

	<-done
	m.mu.RLock()
	utc := m.manualUTC
	m.mu.RUnlock()
	if utc != nil {
		t.Fatalf("obsolete UTC command set manualUTC on the replacement: %q", *utc)
	}
}
