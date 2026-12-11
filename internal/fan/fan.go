// Package fan models the primary-mirror fan controller that hangs off the BFT
// mount over its own USB CDC-ACM link. It is a singleton that keeps the CSV
// serial link up and translates high-level operations into fanproto calls. STATE
// reads go through a shared snapshot cache with a fixed 800 ms freshness (PERF01).
package fan

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/nmarsollier/mount_panel/internal/fanproto"
	"github.com/nmarsollier/mount_panel/internal/ports"
	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/statecache"
)

// errNotConnected is returned when an operation is requested but the serial
// link to the fan controller is down.
var errNotConnected = errors.New("fan controller not connected")

// fixedFreshness is the fixed maximum age of the FAN shared STATE snapshot. Every
// operational state consumer reads through it with this single value, never a
// consumer-configurable maxAge (PERF01).
const fixedFreshness = 800 * time.Millisecond

// Fan is the model of the fan controller: it manages the serial connection and
// exposes the fan and mirror-temperature operations to the UI.
type Fan struct {
	mu   sync.RWMutex
	opMu sync.Mutex // serialises complete FAN operations (request + parse + session check)

	conn       *fanproto.Client // nil = disconnected
	connecting bool

	connected bool // logical client link (Alpaca Connected)

	// boot identity, for restart detection (boot_id may legitimately be zero).
	bootID    uint32
	bootIDSet bool

	// Firmware-declared capabilities, cached at connect and cleared on
	// disconnect. The gateway derives the Alpaca Switch channel bounds from these
	// rather than hardcoding them (FAN spec D6).
	speedMin uint32
	speedMax uint32
	rpmMin   uint32
	rpmMax   uint32

	// state is the shared STATE snapshot cache. Every operational state consumer
	// reads through it with the fixed 800 ms freshness; it is invalidated on
	// session loss (disconnect), never by FAN operational commands (PERF01).
	state *statecache.Cache[*fanproto.StateResponse]
}

var (
	once sync.Once
	inst *Fan
)

// Get returns the singleton fan model. It is non-nil after Init.
func Get() *Fan {
	return inst
}

// SetInstance replaces the singleton with f. It is the minimum test seam for
// cross-package integration tests that inject a simulated session; production
// code uses Init. It cannot introduce invalid state beyond what a test
// explicitly provides.
func SetInstance(f *Fan) {
	inst = f
}

// NewForTest builds a connected Fan over the given client with the given
// firmware-declared limits and boot identity, for integration tests. All values
// are provided explicitly, so it cannot introduce invalid production state.
func NewForTest(conn *fanproto.Client, bootID, speedMin, speedMax, rpmMin, rpmMax uint32) *Fan {
	return &Fan{
		conn:      conn,
		bootID:    bootID,
		bootIDSet: true,
		speedMin:  speedMin,
		speedMax:  speedMax,
		rpmMin:    rpmMin,
		rpmMax:    rpmMax,
		state:     statecache.New[*fanproto.StateResponse](),
	}
}

// Init starts the fan model. It makes a single startup connection attempt;
// further attempts are manual, from the UI, via Connect.
func Init() {
	once.Do(func() {
		inst = &Fan{state: statecache.New[*fanproto.StateResponse]()}
		go inst.connectStartup()
	})
}

// Connect makes a single manual attempt to open and verify the fan controller. It
// is a no-op when the link is already up or a connection attempt is in flight,
// and returns the error when the attempt fails.
func (f *Fan) Connect() error {
	return f.connect("manual")
}

// connectStartup performs the automatic connection attempt made at Init.
func (f *Fan) connectStartup() {
	_ = f.connect("startup")
}

// connect makes a single attempt to open and verify the fan controller; source
// labels the trigger (startup vs manual) for the discovery diagnostics.
func (f *Fan) connect(source string) error {
	f.mu.Lock()
	if f.conn != nil || f.connecting {
		f.mu.Unlock()
		return nil
	}
	f.connecting = true
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.connecting = false
		f.mu.Unlock()
	}()

	log.Printf("[USB01] FAN: %s connection attempt", source)

	c, err := f.tryConnect()
	if err != nil {
		log.Printf("WARN FAN: connect failed: %v", err)
		return err
	}
	go f.watch(c)
	return nil
}

// Disconnect closes the serial link to the fan controller. It is a no-op when
// the link is already down.
func (f *Fan) Disconnect() {
	f.mu.RLock()
	c := f.conn
	f.mu.RUnlock()
	if c == nil {
		return
	}
	f.disconnect(c)
}

// watch tears the link down when the reader notices it has dropped. The link is
// not reconnected automatically: the user re-connects from the UI.
func (f *Fan) watch(c *fanproto.Client) {
	<-c.Done()
	reason := ""
	if err := c.Err(); err != nil {
		reason = ": " + err.Error()
	}
	log.Printf("WARN FAN: fan disconnected%s", reason)
	f.disconnect(c)
}

// tryConnect opens the serial link (handshake) and completes the session
// initialization (FAN05).
func (f *Fan) tryConnect() (*fanproto.Client, error) {
	preferred := ports.Remembered(ports.Fan)
	c, err := fanproto.Detect(preferred)
	if err != nil {
		return nil, err
	}

	if err := f.initSession(c); err != nil {
		c.Close()
		return nil, err
	}

	via := "discovery"
	if preferred != "" && c.PortName() == preferred {
		via = "remembered port"
	}
	log.Printf("[USB01] FAN: connected on %s boot=%s via %s", c.PortName(), proto.BootIDHex(c.Identity().BootID), via)
	ports.RememberConnected("FAN", ports.Fan, c.PortName(), preferred)
	return c, nil
}

// initSession completes the session initialization on an already-opened client:
// capabilities, configuration revision, and an initial state whose boot_id must
// agree with the handshake. A recoverable firmware ERROR_STATE is a functional
// condition, not a transport failure, so the session is still published — but no
// stale snapshot is published as current (FAN05). The client is not closed here;
// the caller owns the error path.
func (f *Fan) initSession(c *fanproto.Client) error {
	caps, err := c.Capabilities()
	if err != nil {
		return err
	}
	// Configuration revision is acquired to complete the session; no consumer
	// retains or compares it today, so it is not stored.
	if _, err := c.ConfigGet(); err != nil {
		return err
	}

	st, err := c.State()
	if err != nil {
		if !isErrorState(err) {
			return err
		}
	} else if st.BootID != caps.BootID {
		return errors.New("boot_id mismatch during initialization")
	}

	f.mu.Lock()
	f.conn = c
	f.bootID = caps.BootID
	f.bootIDSet = true
	f.speedMin = caps.SpeedMin
	f.speedMax = caps.SpeedMax
	f.rpmMin = caps.RpmMin
	f.rpmMax = caps.RpmMax
	f.mu.Unlock()
	return nil
}

// detachLocked clears the session state; the caller must hold f.mu. It reports
// whether c was actually the current session and was detached (an obsolete
// client is never detached, so it never clears a replacement session's state).
func (f *Fan) detachLocked(c *fanproto.Client) bool {
	if f.conn == c {
		f.conn = nil
		f.speedMin, f.speedMax, f.rpmMin, f.rpmMax = 0, 0, 0, 0
		return true
	}
	return false
}

// disconnect detaches the client atomically and closes the transport outside the
// model mutex. An obsolete client is only closed and never modifies the current
// session. When the current session is actually detached, the shared STATE cache
// is invalidated so a later consumer cannot reuse its snapshot (PERF01).
func (f *Fan) disconnect(c *fanproto.Client) {
	f.mu.Lock()
	if f.detachLocked(c) {
		f.state.Invalidate()
	}
	f.mu.Unlock()
	c.Close()
}

// getConn returns the current serial connection, or an error when disconnected.
func (f *Fan) getConn() (*fanproto.Client, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.conn == nil {
		return nil, errNotConnected
	}
	return f.conn, nil
}

// fetchState returns a STATE snapshot through the shared cache with the fixed
// 800 ms freshness. A stale or missing snapshot triggers one fresh acquisition;
// concurrent consumers coalesce on that acquisition (PERF01).
func (f *Fan) fetchState() (*fanproto.StateResponse, error) {
	snap, err := f.state.Get(context.Background(), fixedFreshness, f.loadState)
	if err != nil {
		return nil, err
	}
	return snap.Value, nil
}

// loadState performs a fresh STATE acquisition under opMu, including the session
// identity check (boot_id restart detection). It is the cache loader. The context
// is deliberately not forwarded to the wire read: fanproto.State uses its own
// timeout, so the loader relies on that rather than on the caller's cancellation.
func (f *Fan) loadState(_ context.Context) (*fanproto.StateResponse, error) {
	f.opMu.Lock()
	defer f.opMu.Unlock()

	c, err := f.getConn()
	if err != nil {
		return nil, err
	}
	s, err := c.State()
	if err != nil {
		f.onSessionError(c, err)
		return nil, err
	}

	f.mu.Lock()
	if f.conn != c {
		f.mu.Unlock()
		return nil, errNotConnected
	}
	restarted := f.bootIDSet && s.BootID != f.bootID
	f.mu.Unlock()

	if restarted {
		// A boot_id change is a session loss: invalidate the shared STATE cache
		// (via disconnect) so the old snapshot is never reused (PERF01).
		f.disconnect(c)
		return nil, errNotConnected
	}
	return s, nil
}

// onSessionError invalidates the session when err means the firmware no longer
// authorises it (HANDSHAKE_REQUIRED), so the next connect re-handshakes.
func (f *Fan) onSessionError(c *fanproto.Client, err error) {
	if isHandshakeRequired(err) {
		f.disconnect(c)
	}
}

// isHandshakeRequired reports whether err is the firmware's HANDSHAKE_REQUIRED
// result.
func isHandshakeRequired(err error) bool {
	var pe *fanproto.Error
	return errors.As(err, &pe) && pe.Code == fanproto.ResultHandshakeRequired
}

// isErrorState reports whether err is the firmware's recoverable ERROR_STATE
// result (a functional failure, distinct from a transport disconnection).
func isErrorState(err error) bool {
	var pe *fanproto.Error
	return errors.As(err, &pe) && pe.Code == fanproto.ResultErrorState
}

// SpeedMin / SpeedMax / RpmMin / RpmMax report the firmware-declared limits
// cached at connect (0 when disconnected). The Alpaca Switch channel bounds are
// derived from these rather than hardcoded.
func (f *Fan) SpeedMin() uint32 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.speedMin
}

func (f *Fan) SpeedMax() uint32 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.speedMax
}

func (f *Fan) RpmMin() uint32 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.rpmMin
}

func (f *Fan) RpmMax() uint32 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.rpmMax
}

// IsConnected reports whether the serial link to the fan controller is up.
func (f *Fan) IsConnected() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.conn != nil
}

// Connected reports the logical client link (Alpaca Connected).
func (f *Fan) Connected() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.connected
}

// SetConnected sets the logical client link. It never touches the fan.
func (f *Fan) SetConnected(connected bool) {
	f.mu.Lock()
	f.connected = connected
	f.mu.Unlock()
}
