// Package eaf models the electronic focuser that hangs off the BFT mount over
// its own USB CDC-ACM link. It is a singleton that keeps the CSV serial link up
// and translates high-level operations into eafproto calls. The position is
// cached from the firmware STATE (never optimistically assigned), and the
// movement limits come from the firmware CAPABILITIES.
package eaf

import (
	"context"
	"errors"
	"sync"

	"github.com/nmarsollier/mount_panel/internal/eafproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/tools/logx"
)

// ErrNotConnected is returned when an operation is requested but the serial
// link to the focuser is down. It is exported so the Alpaca layer maps it to the
// NotConnected error number (1027).
var ErrNotConnected = errors.New("focuser controller not connected")

// EAF is the model of the focuser controller: it manages the serial connection
// and exposes the focuser operations to the UI and Alpaca.
type EAF struct {
	mu   sync.RWMutex
	opMu sync.Mutex // serialises complete EAF operations (request + parse + session check)

	conn       *eafproto.Client // nil = disconnected
	serialPort string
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

	// Position cache, refreshed exclusively from validated firmware STATE reads.
	// It is never updated from a MOVE acceptance (EAF-G02). Cleared on disconnect.
	position      int64
	positionValid bool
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

// NewForTest builds a connected EAF over the given client with the given
// firmware-declared limits and boot identity, for integration tests. All values
// are provided explicitly, so it cannot introduce invalid production state. The
// position cache is seeded at maxCounter (a valid in-range counter) so a
// connected Alpaca read has a defined value; production seeds it from STATE.
func NewForTest(conn *eafproto.Client, bootID uint32, minCounter, maxCounter int64) *EAF {
	return &EAF{
		conn:          conn,
		bootID:        bootID,
		bootIDSet:     true,
		minCounter:    minCounter,
		maxCounter:    maxCounter,
		position:      maxCounter,
		positionValid: true,
	}
}

// Init starts the focuser model. It makes a single startup connection attempt;
// further attempts are manual, from the UI, via Connect.
func Init(serialPort string) {
	once.Do(func() {
		inst = &EAF{serialPort: serialPort}
		go inst.Connect()
	})
}

// Connect makes a single attempt to open and verify the focuser controller. It
// is a no-op when the link is already up or a connection attempt is in flight,
// and returns the error when the attempt fails.
func (e *EAF) Connect() error {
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

	c, err := e.tryConnect()
	if err != nil {
		logx.Warn(eafCtx(), "connect failed: "+err.Error())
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
	logx.Warn(eafCtx(), "focuser disconnected"+reason)
	e.disconnect(c)
}

// tryConnect opens the serial link (handshake) and completes the session
// initialization (capabilities + state + boot identity).
func (e *EAF) tryConnect() (*eafproto.Client, error) {
	var (
		c   *eafproto.Client
		err error
	)
	if e.serialPort != "" {
		c, err = eafproto.Open(e.serialPort)
	} else {
		c, err = eafproto.Detect()
	}
	if err != nil {
		return nil, err
	}

	if err := e.initSession(c); err != nil {
		c.Close()
		return nil, err
	}

	logx.Info(eafCtx(), "connected on "+c.PortName()+" boot="+proto.BootIDHex(c.Identity().BootID))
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
	e.position = st.CounterSteps
	e.positionValid = st.CounterValid
	e.mu.Unlock()
	return nil
}

// detachLocked clears the session state; the caller must hold e.mu. It only
// clears state when c is still the current client, so an obsolete client can
// never clear a replacement session (EAF-G07).
func (e *EAF) detachLocked(c *eafproto.Client) {
	if e.conn == c {
		e.conn = nil
		e.minCounter, e.maxCounter = 0, 0
		e.position = 0
		e.positionValid = false
	}
}

// disconnect detaches the client atomically and closes the transport outside the
// model mutex. An obsolete client is only closed and never modifies the current
// session.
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
// transport; otherwise the position cache is refreshed from the validated STATE
// (EAF-G02/G08/G08-C). The caller must hold opMu.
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
	} else {
		e.position = s.CounterSteps
		e.positionValid = s.CounterValid
	}
	e.mu.Unlock()

	if restarted || dead {
		c.Close()
		return nil, ErrNotConnected
	}
	return s, nil
}

// fetchState returns a fresh STATE snapshot and detects a firmware restart (a
// changed boot_id). The whole operation — request, parse, session-identity check
// and invalidation — is serialised by opMu, so a subsequent EAF operation cannot
// transmit before this operation's session validity has been established.
func (e *EAF) fetchState() (*eafproto.StateResponse, error) {
	e.opMu.Lock()
	defer e.opMu.Unlock()

	c, err := e.getConn()
	if err != nil {
		return nil, err
	}
	return e.stateLocked(c)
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

func eafCtx() context.Context {
	return logx.CtxWithFields(context.Background(),
		logx.NewFields().Add(logx.CONTROLLER, "EAF"))
}
