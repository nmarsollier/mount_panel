// Package amb models the ambient temperature/humidity and vibration module that
// hangs off the BFT mount over its own USB CDC-ACM link. It mirrors the fan
// package: a singleton that keeps the CSV serial link up and translates
// high-level operations into ambproto calls. STATE reads go through four shared
// snapshot caches with a fixed 800 ms freshness (PERF01); the vibration history
// is a rolling window for the UI chart (history.go).
package amb

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/nmarsollier/mount_panel/internal/ambproto"
	"github.com/nmarsollier/mount_panel/internal/deviceconn"
	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/statecache"
)

// errNotConnected is returned when an operation is requested but the serial
// link to the ambient module is down.
var errNotConnected = errors.New("ambient module not connected")

// fixedFreshness is the fixed maximum age of every AMB STATE snapshot. All
// operational consumers read through it with this single value, never a
// consumer-configurable maxAge (PERF01).
const fixedFreshness = 800 * time.Millisecond

// Amb is the model of the ambient/vibration module: it manages the serial
// connection and exposes the ambient and vibration readings to the UI.
type Amb struct {
	mu   sync.RWMutex
	opMu sync.Mutex // serialises complete AMB operations (request + parse + session check)

	conn       *ambproto.Client // nil = disconnected
	connecting bool

	// history holds the rolling vibration window for the UI chart (history.go).
	history []VibrationSample

	connected bool // logical client link (Alpaca Connected)

	// boot identity, for restart detection (boot_id may legitimately be zero).
	bootID    uint32
	bootIDSet bool

	// Shared STATE snapshot caches, each with the fixed 800 ms freshness. They are
	// invalidated on session loss, never by operational commands (PERF01).
	stateDevice      *statecache.Cache[*ambproto.DeviceResponse]
	stateEnvironment *statecache.Cache[*ambproto.EnvironmentResponse]
	stateVibration   *statecache.Cache[*ambproto.VibrationResponse]
	stateOrientation *statecache.Cache[*ambproto.OrientationResponse]
}

var (
	once sync.Once
	inst *Amb
)

// Get returns the singleton ambient model. It is non-nil after Init.
func Get() *Amb {
	return inst
}

// SetInstance replaces the singleton with a. It is the minimum test seam for
// cross-package integration tests that inject a simulated session; production
// code uses Init. It cannot introduce invalid state beyond what a test
// explicitly provides.
func SetInstance(a *Amb) {
	inst = a
}

// NewForTest builds an Amb over the given client with the given boot identity, for
// integration tests. A non-nil client is a physically-connected module and is also
// treated as logically connected (ALP20), so a test that provides a transport gets
// an effectively connected model; a nil client is disconnected. All values are
// provided explicitly, so it cannot introduce invalid production state.
func NewForTest(conn *ambproto.Client, bootID uint32) *Amb {
	return &Amb{
		conn:             conn,
		connected:        conn != nil,
		bootID:           bootID,
		bootIDSet:        true,
		stateDevice:      statecache.New[*ambproto.DeviceResponse](),
		stateEnvironment: statecache.New[*ambproto.EnvironmentResponse](),
		stateVibration:   statecache.New[*ambproto.VibrationResponse](),
		stateOrientation: statecache.New[*ambproto.OrientationResponse](),
	}
}

// Init starts the ambient model. It makes a single startup connection
// attempt; further attempts are manual, from the UI, via Connect.
func Init() {
	once.Do(func() {
		inst = &Amb{
			stateDevice:      statecache.New[*ambproto.DeviceResponse](),
			stateEnvironment: statecache.New[*ambproto.EnvironmentResponse](),
			stateVibration:   statecache.New[*ambproto.VibrationResponse](),
			stateOrientation: statecache.New[*ambproto.OrientationResponse](),
		}
		go inst.connectStartup()
	})
}

// Connect makes a single manual attempt to open and verify the ambient module. It
// is a no-op when the link is already up or a connection attempt is in flight,
// and returns the error when the attempt fails.
func (t *Amb) Connect() error {
	return t.connect("manual")
}

// connectStartup performs the automatic connection attempt made at Init.
func (t *Amb) connectStartup() {
	_ = t.connect("startup")
}

// connect makes a single attempt to open and verify the ambient module; source
// labels the trigger (startup vs manual) for the discovery diagnostics.
func (t *Amb) connect(source string) error {
	t.mu.Lock()
	if t.conn != nil || t.connecting {
		t.mu.Unlock()
		return nil
	}
	t.connecting = true
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.connecting = false
		t.mu.Unlock()
	}()

	log.Printf("[USB01] AMB: %s connection attempt", source)

	c, err := t.tryConnect()
	if err != nil {
		log.Printf("WARN AMB: connect failed: %v", err)
		return err
	}
	go t.watch(c)
	return nil
}

// Disconnect closes the serial link to the ambient module. It is a no-op
// when the link is already down.
func (t *Amb) Disconnect() {
	t.mu.RLock()
	c := t.conn
	t.mu.RUnlock()
	if c == nil {
		return
	}
	t.disconnect(c)
}

// watch tears the link down when the reader notices it has dropped. The link is
// not reconnected automatically: the user re-connects from the UI.
func (t *Amb) watch(c *ambproto.Client) {
	<-c.Done()
	reason := ""
	if err := c.Err(); err != nil {
		reason = ": " + err.Error()
	}
	log.Printf("WARN AMB: ambient module disconnected%s", reason)
	t.disconnect(c)
}

// tryConnect opens the serial link (handshake) and completes the session
// initialization (a non-destructive STATE_DEVICE read that confirms the boot
// identity).
func (t *Amb) tryConnect() (*ambproto.Client, error) {
	preferred := deviceconn.Remembered(deviceconn.Amb)
	c, err := ambproto.Detect(preferred)
	if err != nil {
		return nil, err
	}

	if err := t.initSession(c); err != nil {
		c.Close()
		return nil, err
	}

	via := "discovery"
	if preferred != "" && c.PortName() == preferred {
		via = "remembered port"
	}
	log.Printf("[USB01] AMB: connected on %s boot=%s via %s", c.PortName(), proto.BootIDHex(c.Identity().BootID), via)
	deviceconn.RememberConnected("AMB", deviceconn.Amb, c.PortName(), preferred)
	return c, nil
}

// initSession completes the session initialization on an already-opened client:
// a non-destructive STATE_DEVICE read whose boot_id must agree with the
// handshake. STATE_VIBRATION is deliberately not read here — it is a
// read-and-reset command and would consume an accumulation window. The client
// is not closed here; the caller owns the error path.
func (t *Amb) initSession(c *ambproto.Client) error {
	dev, err := c.StateDevice()
	if err != nil {
		return err
	}
	if dev.BootID != c.Identity().BootID {
		return errors.New("boot_id mismatch during initialization")
	}

	t.mu.Lock()
	t.conn = c
	t.bootID = c.Identity().BootID
	t.bootIDSet = true
	t.mu.Unlock()
	return nil
}

// detachLocked clears the session state; the caller must hold t.mu. It reports
// whether c was actually the current session and was detached (an obsolete client
// is never detached). The vibration history is cleared on this path too (a
// boot_id change is caused exclusively by a reboot, which necessarily drops the
// USB link; clearing the history preserves the existing disconnect behaviour —
// AMB spec §13.5).
func (t *Amb) detachLocked(c *ambproto.Client) bool {
	if t.conn == c {
		t.conn = nil
		t.history = nil
		t.resetCaches()
		return true
	}
	return false
}

// resetCaches invalidates the four previous STATE caches (so any pending
// acquisition in them is discarded) and then replaces them with fresh empty
// instances for the next session (E268/E269). The caller must hold t.mu.
func (t *Amb) resetCaches() {
	t.stateDevice.Invalidate()
	t.stateEnvironment.Invalidate()
	t.stateVibration.Invalidate()
	t.stateOrientation.Invalidate()
	t.stateDevice = statecache.New[*ambproto.DeviceResponse]()
	t.stateEnvironment = statecache.New[*ambproto.EnvironmentResponse]()
	t.stateVibration = statecache.New[*ambproto.VibrationResponse]()
	t.stateOrientation = statecache.New[*ambproto.OrientationResponse]()
}

// disconnect detaches the client atomically and closes the transport outside the
// model mutex. An obsolete client is only closed and never modifies the current
// session. When the current session is actually detached, its STATE cache
// instances are replaced, so a later consumer cannot reuse their snapshots and an
// obsolete consumer is isolated from the replacement session (PERF01, E268).
func (t *Amb) disconnect(c *ambproto.Client) {
	t.mu.Lock()
	t.detachLocked(c)
	t.mu.Unlock()
	c.Close()
}

// current reports whether c is still the model's current session.
func (t *Amb) current(c *ambproto.Client) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.conn == c
}

// fetchEnvironment returns an environment snapshot (value + acquisition time)
// through the shared cache at the given freshness. It never reads vibration, so
// the Alpaca environment handlers cannot consume an accumulation window (AUD04,
// PERF01). maxAge <= 0 forces a fresh acquisition (the Refresh trigger).
func (t *Amb) fetchEnvironment(maxAge time.Duration) (statecache.Snapshot[*ambproto.EnvironmentResponse], error) {
	// Capture the session and its cache instance together under t.mu, so an
	// obsolete consumer is isolated from a replacement session (E266/E268).
	t.mu.RLock()
	c := t.conn
	cache := t.stateEnvironment
	t.mu.RUnlock()
	if c == nil {
		return statecache.Snapshot[*ambproto.EnvironmentResponse]{}, errNotConnected
	}
	snap, err := cache.Get(context.Background(), maxAge, func(_ context.Context) (*ambproto.EnvironmentResponse, error) {
		return t.loadEnvironment(c)
	})
	if err != nil {
		// A session-loss invalidation at the cache is the device-level "not
		// connected" condition (E270).
		if errors.Is(err, statecache.ErrInvalidated) {
			return statecache.Snapshot[*ambproto.EnvironmentResponse]{}, errNotConnected
		}
		return statecache.Snapshot[*ambproto.EnvironmentResponse]{}, err
	}
	if !t.current(c) { // a cached result must also belong to the captured session (E266)
		return statecache.Snapshot[*ambproto.EnvironmentResponse]{}, errNotConnected
	}
	return snap, nil
}

// EnvironmentAge is the elapsed time since the shared environment snapshot was
// last acquired, plus the validity of each ambient reading it carries. The three
// readings share one STATE_ENVIRONMENT acquisition; the firmware exposes no finer
// per-sensor timestamp, so the gateway's acquisition time is the best available
// "last update" proxy (ALP32).
type EnvironmentAge struct {
	Age              time.Duration
	TemperatureValid bool
	HumidityValid    bool
	DewPointValid    bool
}

// EnvironmentAge returns the age of the shared environment snapshot and the
// per-reading validity flags, or an error when disconnected / no snapshot has
// ever been acquired.
func (t *Amb) EnvironmentAge() (EnvironmentAge, error) {
	snap, err := t.fetchEnvironment(fixedFreshness)
	if err != nil {
		return EnvironmentAge{}, err
	}
	valid := snap.Value.Error == nil
	return EnvironmentAge{
		Age:              time.Since(snap.AcquiredAt),
		TemperatureValid: valid,
		HumidityValid:    valid,
		DewPointValid:    snap.Value.DewValid,
	}, nil
}

// loadDevice performs a fresh STATE_DEVICE acquisition under opMu, including the
// boot_id restart detection. It is the STATE_DEVICE cache loader.
func (t *Amb) loadDevice(c *ambproto.Client) (*ambproto.DeviceResponse, error) {
	t.opMu.Lock()
	defer t.opMu.Unlock()

	// The session captured before Cache.Get must still be current (E266).
	if !t.current(c) {
		return nil, errNotConnected
	}

	dev, err := c.StateDevice()
	if err != nil {
		t.onSessionError(c, err)
		log.Printf("WARN AMB: state/device: %v", err)
		return nil, err
	}

	t.mu.Lock()
	if t.conn != c {
		t.mu.Unlock()
		return nil, errNotConnected
	}
	restarted := t.bootIDSet && dev.BootID != t.bootID
	t.mu.Unlock()

	if restarted {
		// A boot_id change is a session loss: invalidate the shared caches (via
		// disconnect) so the old snapshots are never reused (PERF01).
		t.disconnect(c)
		return nil, errNotConnected
	}
	return dev, nil
}

// loadEnvironment performs a fresh STATE_ENVIRONMENT acquisition under opMu. It
// is the STATE_ENVIRONMENT cache loader.
func (t *Amb) loadEnvironment(c *ambproto.Client) (*ambproto.EnvironmentResponse, error) {
	t.opMu.Lock()
	defer t.opMu.Unlock()

	if !t.current(c) { // the session captured before Cache.Get must still be current (E266)
		return nil, errNotConnected
	}

	env, err := c.StateEnvironment()
	if err != nil {
		t.onSessionError(c, err)
		log.Printf("WARN AMB: state/environment: %v", err)
		return nil, err
	}
	if !t.current(c) {
		return nil, errNotConnected
	}
	return env, nil
}

// loadVibration performs a fresh STATE_VIBRATION acquisition under opMu. It is
// the STATE_VIBRATION cache loader and owns the exactly-once history publication:
// the read-and-reset already consumed the firmware window, so a valid reading
// appends exactly one sample when the session is still current (E247, E250).
func (t *Amb) loadVibration(c *ambproto.Client) (*ambproto.VibrationResponse, error) {
	t.opMu.Lock()
	defer t.opMu.Unlock()

	if !t.current(c) { // the session captured before Cache.Get must still be current (E266)
		return nil, errNotConnected
	}

	vib, err := c.StateVibration()
	if err != nil {
		t.onSessionError(c, err)
		log.Printf("WARN AMB: state/vibration: %v", err)
		return nil, err
	}

	t.mu.Lock()
	if t.conn != c {
		t.mu.Unlock()
		return nil, errNotConnected
	}
	if vib.VelRmsTotal != nil {
		t.history = appendSample(t.history, VibrationSample{
			TsMs:   time.Now().UnixMilli(),
			VelRms: *vib.VelRmsTotal / 1000.0, // µm/s → mm/s (ISO 10816 velocity)
		})
	}
	t.mu.Unlock()
	return vib, nil
}

// loadOrientation performs a fresh STATE_ORIENTATION acquisition under opMu. It
// is the STATE_ORIENTATION cache loader.
func (t *Amb) loadOrientation(c *ambproto.Client) (*ambproto.OrientationResponse, error) {
	t.opMu.Lock()
	defer t.opMu.Unlock()

	if !t.current(c) { // the session captured before Cache.Get must still be current (E266)
		return nil, errNotConnected
	}

	ori, err := c.StateOrientation()
	if err != nil {
		t.onSessionError(c, err)
		log.Printf("WARN AMB: state/orientation: %v", err)
		return nil, err
	}
	if !t.current(c) {
		return nil, errNotConnected
	}
	return ori, nil
}

// onSessionError invalidates the session when err means the firmware no longer
// authorises it (HANDSHAKE_REQUIRED) or the transport has terminally closed, so
// the next connect re-handshakes. A recoverable command failure (a domain result
// code) or a protocol error leaves the transport open and the session current,
// so it never disconnects on those.
func (t *Amb) onSessionError(c *ambproto.Client, err error) {
	if isHandshakeRequired(err) || sessionDead(c) {
		t.disconnect(c)
	}
}

// sessionDead reports whether the client's transport has terminally closed: the
// reader exited and Done is closed (a read error, timeout, short write, or an
// explicit close). It distinguishes terminal closure from a recoverable command
// failure or protocol error, which leave Done open.
func sessionDead(c *ambproto.Client) bool {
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
	var pe *ambproto.Error
	return errors.As(err, &pe) && pe.Code == ambproto.ResultHandshakeRequired
}

// sessionError reports whether err is a session loss (disconnected, or the cache
// invalidated by a disconnect/restart), as opposed to a recoverable per-stage
// error. Used by Status to decide between a discarded snapshot and a partial one.
func sessionError(err error) bool {
	return errors.Is(err, errNotConnected) || errors.Is(err, statecache.ErrInvalidated)
}

// IsConnected reports whether the serial link to the ambient module is up.
func (t *Amb) IsConnected() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.conn != nil
}

// Connected reports the effective Alpaca connection (ALP20): the logical client
// intent AND the physical ambient-module communication being available. A physical
// loss reads as disconnected even though the logical intent is preserved.
func (t *Amb) Connected() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.connected && t.conn != nil
}

// SetConnected sets the logical connection intent. Connecting requires the
// physical provider to be available: a connect while the module is not reachable
// returns NotConnected (the intent is still recorded, so the effective connection
// restores automatically when the provider recovers). Disconnecting clears the
// intent and never touches the physical link (ALP20).
func (t *Amb) SetConnected(connected bool) error {
	t.mu.Lock()
	t.connected = connected
	up := t.conn != nil
	t.mu.Unlock()
	if connected && !up {
		return errNotConnected
	}
	return nil
}
