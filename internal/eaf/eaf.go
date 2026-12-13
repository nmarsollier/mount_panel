// Package eaf models the electronic focuser that hangs off the BFT mount over
// its own USB CDC-ACM link. It is a singleton that keeps the CSV serial link up
// and translates high-level operations into eafproto calls. The position comes
// from the firmware STATE through a shared snapshot cache (never optimistically
// assigned from a MOVE acceptance), and the movement limits come from the
// firmware CAPABILITIES.
package eaf

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/nmarsollier/mount_panel/internal/deviceconn"
	"github.com/nmarsollier/mount_panel/internal/eafproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/statecache"
)

// ErrNotConnected is returned when an operation is requested but the serial
// link to the focuser is down. It is exported so the Alpaca layer maps it to the
// NotConnected error number (1031).
var ErrNotConnected = errors.New("focuser controller not connected")

// uiFreshness is the UI Status snapshot freshness.
const uiFreshness = 800 * time.Millisecond

// alpacaFreshness is the Alpaca operational (Position/IsMoving/PositionValid)
// snapshot freshness.
const alpacaFreshness = 100 * time.Millisecond

// EAF is the model of the focuser controller: it manages the serial connection
// and exposes the focuser operations to the UI and Alpaca.
type EAF struct {
	mu   sync.RWMutex
	opMu sync.Mutex // serialises complete EAF operations (request + parse + session check)

	conn       *eafproto.Client // nil = disconnected
	connecting bool

	connected bool // logical client link (Alpaca Connected)

	// boot identity, for restart detection (boot_id may legitimately be zero).
	bootID    uint32
	bootIDSet bool

	// Firmware-declared movement limits, cached at connect and cleared on
	// disconnect. The gateway derives Alpaca MaxStep/MaxIncrement from these
	// rather than hardcoding them (EAF-G05).
	minCounter int64
	maxCounter int64

	// stateCache is the session-owned STATE snapshot cache. Position, IsMoving
	// and Status read through it; movement prerequisites bypass it (PERF01).
	stateCache *statecache.Cache[*eafproto.StateResponse]
}

var (
	once sync.Once
	inst *EAF
)

// Get returns the singleton focuser model. It is non-nil after Init.
func Get() *EAF {
	return inst
}

// SetInstance replaces the singleton with e. It is the minimum test seam for
// cross-package integration tests that inject a simulated session; production
// code uses Init. It cannot introduce invalid state beyond what a test
// explicitly provides.
func SetInstance(e *EAF) {
	inst = e
}

// NewForTest builds an EAF over the given client with the given firmware-declared
// limits and boot identity, for integration tests. A non-nil client is a
// physically-connected focuser and is also treated as logically connected (ALP20),
// so a test that provides a transport gets an effectively connected model; a nil
// client is disconnected. All values are provided explicitly, so it cannot
// introduce invalid production state. The STATE cache starts empty; a connected
// read populates it lazily from STATE.
func NewForTest(conn *eafproto.Client, bootID uint32, minCounter, maxCounter int64) *EAF {
	return &EAF{
		conn:       conn,
		connected:  conn != nil,
		bootID:     bootID,
		bootIDSet:  true,
		minCounter: minCounter,
		maxCounter: maxCounter,
		stateCache: statecache.New[*eafproto.StateResponse](),
	}
}

// Init starts the focuser model. It makes a single startup connection attempt;
// further attempts are manual, from the UI, via Connect.
func Init() {
	once.Do(func() {
		inst = &EAF{stateCache: statecache.New[*eafproto.StateResponse]()}
		go inst.connectStartup()
	})
}

// Connect makes a single manual attempt to open and verify the focuser controller.
// It is a no-op when the link is already up or a connection attempt is in flight,
// and returns the error when the attempt fails.
func (e *EAF) Connect() error {
	return e.connect("manual")
}

// connectStartup performs the automatic connection attempt made at Init.
func (e *EAF) connectStartup() {
	_ = e.connect("startup")
}

// connect makes a single attempt to open and verify the focuser controller; source
// labels the trigger (startup vs manual) for the discovery diagnostics.
func (e *EAF) connect(source string) error {
	e.mu.Lock()
	if e.conn != nil || e.connecting {
		e.mu.Unlock()
		return nil
	}
	e.connecting = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.connecting = false
		e.mu.Unlock()
	}()

	log.Printf("[USB01] EAF: %s connection attempt", source)

	c, err := e.tryConnect()
	if err != nil {
		log.Printf("WARN EAF: connect failed: %v", err)
		return err
	}
	go e.watch(c)
	return nil
}

// Disconnect closes the serial link to the focuser controller. It is a no-op
// when the link is already down.
func (e *EAF) Disconnect() {
	e.mu.RLock()
	c := e.conn
	e.mu.RUnlock()
	if c == nil {
		return
	}
	e.disconnect(c)
}

// watch tears the link down when the reader notices it has dropped. The link is
// not reconnected automatically: the user re-connects from the UI.
func (e *EAF) watch(c *eafproto.Client) {
	<-c.Done()
	reason := ""
	if err := c.Err(); err != nil {
		reason = ": " + err.Error()
	}
	log.Printf("WARN EAF: focuser disconnected%s", reason)
	e.disconnect(c)
}

// tryConnect opens the serial link (handshake) and completes the session
// initialization (capabilities + state + boot identity).
func (e *EAF) tryConnect() (*eafproto.Client, error) {
	preferred := deviceconn.Remembered(deviceconn.EAF)
	c, err := eafproto.Detect(preferred)
	if err != nil {
		return nil, err
	}

	if err := e.initSession(c); err != nil {
		c.Close()
		return nil, err
	}

	via := "discovery"
	if preferred != "" && c.PortName() == preferred {
		via = "remembered port"
	}
	log.Printf("[USB01] EAF: connected on %s boot=%s via %s", c.PortName(), proto.BootIDHex(c.Identity().BootID), via)
	deviceconn.RememberConnected("EAF", deviceconn.EAF, c.PortName(), preferred)
	return c, nil
}

// initSession completes the session initialization on an already-opened client:
// capabilities, then an initial STATE whose boot_id must agree with the
// handshake, publishing the session atomically only when complete and
// consistent. The client is not closed here; the caller owns the error path.
func (e *EAF) initSession(c *eafproto.Client) error {
	caps, err := c.Capabilities()
	if err != nil {
		return err
	}
	st, err := c.State()
	if err != nil {
		return err
	}
	if st.BootID != caps.BootID {
		return errors.New("boot_id mismatch during initialization")
	}
	// Compatibility-validation policy (EAF-G05-B): the external Alpaca interface
	// represents Position/MaxStep/MaxIncrement as int32. A firmware that reports
	// limits the gateway cannot represent is refused here rather than silently
	// saturated.
	if !limitsRepresentable(caps.MinCounter, caps.MaxCounter) {
		return errors.New("firmware limits exceed the int32 representation")
	}
	// A transport that terminally closed during initialization must not be
	// published as an operational session (EAF-G08-C).
	if sessionDead(c) {
		return errors.New("transport terminated during initialization")
	}

	e.mu.Lock()
	e.conn = c
	e.bootID = caps.BootID
	e.bootIDSet = true
	e.minCounter = caps.MinCounter
	e.maxCounter = caps.MaxCounter
	e.mu.Unlock()
	return nil
}

// detachLocked clears the session state; the caller must hold e.mu. It only
// clears state when c is still the current client, so an obsolete client can
// never clear a replacement session (EAF-G07). It reports whether c was actually
// the current session and was detached.
func (e *EAF) detachLocked(c *eafproto.Client) bool {
	if e.conn == c {
		e.conn = nil
		e.minCounter, e.maxCounter = 0, 0
		e.resetCache()
		return true
	}
	return false
}

// resetCache invalidates the previous STATE cache (so any pending acquisition is
// discarded) and replaces it with a fresh instance for the next session
// (E268/E269). The caller must hold e.mu.
func (e *EAF) resetCache() {
	e.stateCache.Invalidate()
	e.stateCache = statecache.New[*eafproto.StateResponse]()
}

// disconnect detaches the client atomically and closes the transport outside the
// model mutex. An obsolete client is only closed and never modifies the current
// session. When the current session is actually detached, its STATE cache is
// invalidated and replaced, so a later consumer cannot reuse its snapshot and an
// obsolete consumer is isolated from the replacement session (PERF01).
func (e *EAF) disconnect(c *eafproto.Client) {
	e.mu.Lock()
	e.detachLocked(c)
	e.mu.Unlock()
	c.Close()
}

// getConn returns the current serial connection, or an error when disconnected.
func (e *EAF) getConn() (*eafproto.Client, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.conn == nil {
		return nil, ErrNotConnected
	}
	return e.conn, nil
}

// getSession returns the current connection and the firmware-declared limits
// coherently (same lock), or an error when disconnected.
func (e *EAF) getSession() (*eafproto.Client, int64, int64, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.conn == nil {
		return nil, 0, 0, ErrNotConnected
	}
	return e.conn, e.minCounter, e.maxCounter, nil
}

// stateLocked fetches STATE and re-validates the session identity under an
// already-held opMu (the caller holds opMu). A changed boot_id or a known
// terminal transport closure detaches the session atomically and closes the
// transport; otherwise the validated snapshot is returned (EAF-G02/G08/G08-C).
// The caller must hold opMu. It bypasses the STATE cache — movement prerequisites
// require fresh state.
func (e *EAF) stateLocked(c *eafproto.Client) (*eafproto.StateResponse, error) {
	s, err := c.State()
	if err != nil {
		e.onSessionError(c, err)
		return nil, err
	}

	e.mu.Lock()
	dead := sessionDead(c)
	if e.conn != c {
		e.mu.Unlock()
		return nil, ErrNotConnected
	}
	restarted := e.bootIDSet && s.BootID != e.bootID
	if restarted || dead {
		// A changed boot_id or a known terminal transport closure must not
		// publish a valid snapshot (EAF-G08-C).
		e.detachLocked(c)
	}
	e.mu.Unlock()

	if restarted || dead {
		c.Close()
		return nil, ErrNotConnected
	}
	return s, nil
}

// current reports whether c is still the model's current session.
func (e *EAF) current(c *eafproto.Client) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.conn == c
}

// loadState is the STATE cache loader: it acquires opMu and performs the fresh
// STATE acquisition on the bound client, checking the session identity before
// transmitting (E266).
func (e *EAF) loadState(c *eafproto.Client) (*eafproto.StateResponse, error) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if !e.current(c) {
		return nil, ErrNotConnected
	}
	return e.stateLocked(c)
}

// state returns a STATE snapshot through the shared cache, bound to the current
// session (captured together with its cache instance), at the given freshness. A
// terminally closed transport is not operational and reads as not-connected even
// on a cache hit (EAF-G08-C).
func (e *EAF) state(maxAge time.Duration) (*eafproto.StateResponse, error) {
	e.mu.RLock()
	c := e.conn
	cache := e.stateCache
	e.mu.RUnlock()
	if c == nil || sessionDead(c) {
		return nil, ErrNotConnected
	}
	snap, err := cache.Get(context.Background(), maxAge, func(_ context.Context) (*eafproto.StateResponse, error) {
		return e.loadState(c)
	})
	if err != nil {
		if errors.Is(err, statecache.ErrInvalidated) {
			// Distinguish a normal mutation (MOVE/STOP/ENABLE invalidating the
			// snapshot while the session stays valid) from an actual session loss.
			// Only a session loss is a disconnection (E274). ErrCounterChanged is the
			// closest existing operational error: readErrorNumber maps it to 1025
			// (invalid value), not 1031, and — being a plain error, not the firmware's
			// *eafproto.Error{ResultCounterChanged} — it never triggers COUNTER_CHANGED
			// recovery (isCounterChanged).
			if e.current(c) && !sessionDead(c) {
				return nil, ErrCounterChanged
			}
			return nil, ErrNotConnected
		}
		return nil, err
	}
	if !e.current(c) || sessionDead(c) { // a cached result must belong to the current, live session
		return nil, ErrNotConnected
	}
	return snap.Value, nil
}

// invalidateState invalidates the STATE cache after a state-mutating command on
// client c, so a subsequent state request cannot reuse a pre-command snapshot.
// It invalidates only when c is still the current session, so an obsolete
// operation whose session has since been detached can never invalidate a
// replacement session's cache (E273). The caller holds opMu.
func (e *EAF) invalidateState(c *eafproto.Client) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.conn == c {
		e.stateCache.Invalidate()
	}
}

// onSessionError invalidates the session when err means the firmware no longer
// authorises it (HANDSHAKE_REQUIRED) or the transport has terminally closed, so
// the next connect re-handshakes. A recoverable command failure (a domain result
// code), a protocol error, or a functional motor fault leaves the transport open
// and the session current, so it never disconnects on those (EAF-G08-B).
func (e *EAF) onSessionError(c *eafproto.Client, err error) {
	if isHandshakeRequired(err) || sessionDead(c) {
		e.disconnect(c)
	}
}

// sessionDead reports whether the client's transport has terminally closed: the
// reader exited and Done is closed (a read error, timeout, short write, or an
// explicit close). It distinguishes terminal closure from a recoverable command
// failure or protocol error, which leave Done open.
func sessionDead(c *eafproto.Client) bool {
	select {
	case <-c.Done():
		return true
	default:
		return false
	}
}

// isHandshakeRequired reports whether err is the firmware's HANDSHAKE_REQUIRED
// result.
func isHandshakeRequired(err error) bool {
	var pe *eafproto.Error
	return errors.As(err, &pe) && pe.Code == eafproto.ResultHandshakeRequired
}

// isCounterChanged reports whether the firmware rejected a move because the
// counter moved since it was read (COUNTER_CHANGED, result 31).
func isCounterChanged(err error) bool {
	var pe *eafproto.Error
	return errors.As(err, &pe) && pe.Code == eafproto.ResultCounterChanged
}

// IsConnected reports whether the serial link to the focuser controller is up.
// A transport that has terminally closed is not operational even before the
// asynchronous watcher detaches it (EAF-G08-C).
func (e *EAF) IsConnected() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.conn != nil && !sessionDead(e.conn)
}
