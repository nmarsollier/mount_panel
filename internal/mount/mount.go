package mount

import (
	"context"
	"errors"
	"log"
	"math"
	"sync"
	"time"

	"github.com/nmarsollier/mount_panel/internal/deviceconn"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/pec"
	"github.com/nmarsollier/mount_panel/internal/statecache"
)

// errNotConnected is returned when an operation is requested but the serial link
// to the mount is down.
var errNotConnected = errors.New("mount not connected")

// ErrParked is returned by Sync when the mount is parked (Alpaca InvalidWhileParked).
var ErrParked = errors.New("mount is parked")

// ErrTargetNotSet is returned when SlewToTarget or SyncToTarget is requested before
// both target coordinates are configured (Alpaca ValueNotSet).
var ErrTargetNotSet = errors.New("target not set")

// Snapshot freshnesses (PERF01). STATE serves the UI at 800 ms, the Alpaca
// operational properties at 100 ms and IsPulseGuiding at 50 ms; CONFIG_GET serves
// informational consumers at 1000 ms.
const (
	uiFreshness     = 800 * time.Millisecond
	alpacaFreshness = 100 * time.Millisecond
	pulseFreshness  = 50 * time.Millisecond
	configFreshness = 1000 * time.Millisecond
)

// invalidValue reports a local validation rejection: the requested value is out of
// the documented range. It maps to the Alpaca invalid-value error rather than
// not-connected (E212).
func invalidValue(msg string) error {
	return &mountproto.Error{Code: mountproto.ResultInvalidRequest, Name: msg}
}

// invalidOperation reports a local operational rejection (moving, error, uncertain
// or an invalidated astronomical context). It maps to the Alpaca invalid-operation
// error (R19).
func invalidOperation(msg string) error {
	return &mountproto.Error{Code: mountproto.ResultInvalidState, Name: msg}
}

// ErrSnapshotInvalidated is returned when a cached STATE or CONFIG_GET snapshot is
// invalidated by an ordinary mutation while the session stays valid (E288).
var ErrSnapshotInvalidated = errors.New("mount snapshot invalidated")

// isFinite reports whether f is neither NaN nor ±Inf.
func isFinite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

// Default site (gateway-owned, D08): latitude/longitude are nullable pointers so a
// missing coordinate is distinguished from a valid zero. A configured site requires
// both coordinates; elevation alone or a single coordinate does not establish it.
type siteLocation struct {
	lat       *float64 // nil = not configured
	lon       *float64
	elevation float64
}

// Mount is the model of the telescope: it manages the serial connection and
// translates high-level operations into protocol calls. Astronomical state (site,
// time, guide rates) is gateway-owned (D08/D34); the firmware owns mechanical
// state, limits and motion.
type Mount struct {
	// opMu serializes every firmware round-trip (public commands, authorization
	// renewal, fresh STATE/CONFIG_GET acquisitions, and connect/disconnect) as one
	// logical device operation (GO-CP2). Valid cache hits never acquire it.
	opMu sync.Mutex
	mu   sync.RWMutex

	// configMu serializes the read-modify-write-and-persist of the gateway-owned
	// astronomical configuration as one logical operation (lock order configMu → mu),
	// so a slower concurrent setter cannot persist an older snapshot over a newer one.
	configMu sync.Mutex

	// configFile is the configuration path; the default is configPath(), overridable
	// in tests. It is a single path, not a cache or a config service.
	configFile string

	conn *mountproto.Client // nil = disconnected

	// App-owned state.
	site                 siteLocation
	guideRateRa          float64
	guideRateDec         float64
	targetRa             float64
	targetDec            float64
	targetRaSet          bool
	targetDecSet         bool
	sync                 *syncRotation // single-point astronomical correction (AST01); nil = none
	astroRev             uint64        // monotonic astronomical-context revision (R12)
	selectedTrackingRate int           // ASCOM DriveRates: 0 sidereal, 1 lunar, 2 solar
	connected            bool
	name                 string // mount identity name from the capabilities handshake
	meridianFlip         bool   // true = German equatorial (flips); false = fork
	bootID               uint32 // firmware boot identity, for restart detection
	bootIDSet            bool   // bootID is valid (boot_id may legitimately be zero)

	// stow holds the configured mechanical storage positions, keyed by the mount's
	// handshake device_id (STOW01). configLoadFailed records that the persisted
	// configuration could not be read at startup, so a stored position is known to
	// be unavailable rather than silently defaulted; only an explicit SET STOW
	// clears it.
	stow             map[string]StowAxisDeg
	configLoadFailed bool

	// stopEpoch is a monotonic counter bumped by every gateway-issued STOP. A
	// pending UNSTOW SET_HOME re-checks it, so a STOP that arrives after the slew
	// has completed but before SET_HOME cancels the reference establishment.
	stopEpoch uint64

	// manualUTCOffset is nonzero when the client set an explicit clock value: it is
	// the offset applied to the host clock for gateway-side astronomy, so the manual
	// time advances with the host clock instead of freezing (D08).
	manualUTCOffset time.Duration

	connecting bool

	// movement holds the rolling mount-movement window for the UI chart overlay.
	movement []MovementSample

	// Shared STATE and CONFIG_GET snapshot caches, session-owned (PERF01).
	stateCache  *statecache.Cache[*mountproto.StateResponse]
	configCache *statecache.Cache[*mountproto.ConfigResponse]

	// caps is the complete capabilities response, cached for the session lifetime.
	caps *mountproto.CapabilitiesResponse

	// authID holds the per-axis renewable MoveAxis authorization identity (D30),
	// published as a direct, session-bound write under opMu. renewal is the
	// session's background authorization-renewal worker. Both are session-scoped and
	// reset on disconnect.
	authID  [2]uint32 // guarded by mu; [0]=RA, [1]=DEC
	renewal *renewalWorker

	// pec is the session-scoped supervised PEC capture state (CP4.2.1), guarded by
	// mu and finalized on disconnect. Capture only; no fitting at this checkpoint.
	// It is a value (not a pointer) so a zero-value Mount is safe to use.
	pec pec.Session

	// pecAccepted is the persisted accepted PEC models, keyed by device_id then
	// pier side (D-PEC7), mirrored in memory from config.json. pecEval is the
	// in-memory candidate evaluation tagged with the capture generation (pecGen)
	// and capture identity it was evaluated against, so a stale result is never
	// accepted after a session or device change. pecCaptureID binds the active
	// capture to the mount identity it was started under and survives disconnect.
	pecAccepted  map[string]map[string]pec.AcceptedModel
	pecEval      *pecEval
	pecGen       uint64
	pecCaptureID pecCaptureID
	pecRT        pecRuntime // the runtime activation state machine (CP4.2.3b)
	pecRunSeq    uint64     // monotonic runtime generation (recovery/activation lifecycle)

	// limitsMu serializes the SetLimits-from-current read-modify-write (fresh STATE
	// + cached CONFIG → CONFIG_LIMITS) so two concurrent setters cannot each read a
	// stale limit set and overwrite the other's update.
	limitsMu sync.Mutex
}

var (
	once sync.Once
	inst *Mount
)

// Get returns the singleton mount. It is non-nil after Init.
func Get() *Mount {
	return inst
}

// SetInstance replaces the singleton with m (the minimum test seam).
func SetInstance(m *Mount) {
	inst = m
}

// Init starts the mount model with a single startup connection attempt. It loads
// the persisted astronomical configuration; a malformed file is reported and the
// established defaults are used (never a fabricated zero-valued site).
func Init() {
	once.Do(func() {
		path := configPath()
		cfg, err := loadConfigFrom(path)
		loadFailed := err != nil
		if loadFailed {
			log.Printf("WARN Mount: config load failed: %v", err)
			cfg = config{GuideRateRa: float64Ptr(defaultGuideRate), GuideRateDec: float64Ptr(defaultGuideRate)}
		}
		stow := cfg.Stow
		if stow == nil {
			stow = map[string]StowAxisDeg{}
		}
		pecAccepted := cfg.Pec
		if pecAccepted == nil {
			pecAccepted = map[string]map[string]pec.AcceptedModel{}
		}
		inst = &Mount{
			configFile:           path,
			selectedTrackingRate: 0,
			meridianFlip:         true,
			guideRateRa:          *cfg.GuideRateRa,
			guideRateDec:         *cfg.GuideRateDec,
			stow:                 stow,
			pecAccepted:          pecAccepted,
			configLoadFailed:     loadFailed,
			stateCache:           statecache.New[*mountproto.StateResponse](),
			configCache:          statecache.New[*mountproto.ConfigResponse](),
		}
		inst.site.lat = cfg.SiteLat
		inst.site.lon = cfg.SiteLon
		if cfg.SiteElevation != nil {
			inst.site.elevation = *cfg.SiteElevation
		}
		go inst.connectStartup()
		go inst.startPecSupervisor()
	})
}

// NewForTest builds a Mount over the given client for integration tests. A
// non-nil client is a physically-connected mount and is also treated as logically
// connected (ALP20), so a test that provides a transport gets an effectively
// connected model; a nil client is disconnected.
func NewForTest(conn *mountproto.Client, bootID uint32, meridianFlip bool, caps *mountproto.CapabilitiesResponse) *Mount {
	return &Mount{
		conn:         conn,
		connected:    conn != nil,
		bootID:       bootID,
		bootIDSet:    true,
		meridianFlip: meridianFlip,
		caps:         caps,
		guideRateRa:  defaultGuideRate,
		guideRateDec: defaultGuideRate,
		stow:         map[string]StowAxisDeg{},
		pecAccepted:  map[string]map[string]pec.AcceptedModel{},
		stateCache:   statecache.New[*mountproto.StateResponse](),
		configCache:  statecache.New[*mountproto.ConfigResponse](),
	}
}

// NewForTestConnected builds a Mount over the given client with caps and a confirmed
// astronomical site, for integration tests that drive the full synchronization path
// from the Alpaca layer (which cannot reach the unexported site field).
func NewForTestConnected(conn *mountproto.Client, bootID uint32, meridianFlip bool, caps *mountproto.CapabilitiesResponse, lat, lon float64) *Mount {
	m := NewForTest(conn, bootID, meridianFlip, caps)
	m.site = siteLocation{lat: &lat, lon: &lon, elevation: 750.0}
	return m
}

// Connect makes a single manual attempt to open and verify the mount. The whole
// attempt (handshake and capabilities) is one opMu-serialized operation boundary.
func (m *Mount) Connect() error {
	return m.connect("manual")
}

// connectStartup performs the automatic connection attempt made at Init.
func (m *Mount) connectStartup() {
	_ = m.connect("startup")
}

// connect makes a single attempt to open and verify the mount; source labels the
// trigger (startup vs manual) for the discovery diagnostics.
func (m *Mount) connect(source string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	if m.conn != nil || m.connecting {
		m.mu.Unlock()
		return nil
	}
	m.connecting = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.connecting = false
		m.mu.Unlock()
	}()

	log.Printf("[USB01] Mount: %s connection attempt", source)

	c, err := m.tryConnect()
	if err != nil {
		log.Printf("WARN Mount: connect failed: %v", err)
		return err
	}
	go m.watch(c)
	return nil
}

// Disconnect closes the serial link to the mount.
func (m *Mount) Disconnect() {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.RLock()
	c := m.conn
	m.mu.RUnlock()
	if c == nil {
		return
	}
	m.disconnectLocked(c)
}

// watch tears the link down when the reader notices it has dropped.
func (m *Mount) watch(c *mountproto.Client) {
	<-c.Done()
	reason := ""
	if err := c.Err(); err != nil {
		reason = ": " + err.Error()
	}
	log.Printf("WARN Mount: mount disconnected%s", reason)
	m.disconnect(c)
}

// tryConnect opens and verifies the mount.
func (m *Mount) tryConnect() (*mountproto.Client, error) {
	preferred := deviceconn.Remembered(deviceconn.Mount)
	c, err := mountproto.Detect(preferred)
	if err != nil {
		return nil, err
	}

	caps, err := c.Caps()
	if err != nil {
		c.Close()
		return nil, err
	}

	m.mu.Lock()
	m.conn = c
	m.name = caps.Name
	// German equatorial mounts flip at the meridian; forks do not.
	m.meridianFlip = caps.Caps.Geometry == "german"
	m.bootID = caps.BootID
	m.bootIDSet = true
	m.caps = caps
	m.mu.Unlock()

	via := "discovery"
	if preferred != "" && c.PortName() == preferred {
		via = "remembered port"
	}
	log.Printf("[USB01] Mount: connected on %s via %s", c.PortName(), via)
	deviceconn.RememberConnected("Mount", deviceconn.Mount, c.PortName(), preferred)
	return c, nil
}

// disconnect closes the client and clears the session-owned transient state when c
// is still the current session. It acquires opMu; used by the watch goroutine and
// by tests, which do not already hold it.
func (m *Mount) disconnect(c *mountproto.Client) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.disconnectLocked(c)
}

// disconnectLocked closes the client and, when it is still the current session,
// clears the connection and the session-owned transient state (E201): the per-axis
// authorization store, the renewal worker and the session-owned caches. Session
// replacement under opMu, together with the m.conn == c guard, isolates stale
// operations and workers. Caller holds opMu.
func (m *Mount) disconnectLocked(c *mountproto.Client) {
	c.Close()
	m.mu.Lock()
	if m.conn == c {
		m.conn = nil
		m.targetRa, m.targetDec = 0, 0
		m.targetRaSet, m.targetDecSet = false, false
		m.sync = nil
		m.astroRev++
		m.movement = nil
		m.caps = nil
		m.authID[0], m.authID[1] = 0, 0
		if m.renewal != nil {
			m.renewal.stop()
			m.renewal = nil
		}
		m.resetCaches()
		m.pec.Finalize()
		m.pecEval = nil
		m.pecGen++
		m.markPecDisabledLocked("disconnected")
		m.pecRT.firmwareActive = nil // do not carry activation evidence into a new connection
		m.pecRunSeq++
	}
	m.mu.Unlock()
}

// resetCaches invalidates the previous STATE and CONFIG_GET caches and replaces
// them with fresh empty instances for the next session (PERF01). Caller holds m.mu.
func (m *Mount) resetCaches() {
	m.stateCache.Invalidate()
	m.configCache.Invalidate()
	m.stateCache = statecache.New[*mountproto.StateResponse]()
	m.configCache = statecache.New[*mountproto.ConfigResponse]()
}

// current reports whether c is still the model's current session.
func (m *Mount) current(c *mountproto.Client) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.conn == c
}

// getConn returns the current serial connection, or an error when disconnected.
func (m *Mount) getConn() (*mountproto.Client, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.conn == nil {
		return nil, errNotConnected
	}
	return m.conn, nil
}

// invalidateState invalidates the STATE cache after a state-mutating command on
// client c, only when c is still the current session (PERF01).
func (m *Mount) invalidateState(c *mountproto.Client) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.conn == c {
		m.stateCache.Invalidate()
	}
}

// invalidateStateAndConfig invalidates both caches after a configuration write.
func (m *Mount) invalidateStateAndConfig(c *mountproto.Client) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.conn == c {
		m.stateCache.Invalidate()
		m.configCache.Invalidate()
	}
}

// onSessionError invalidates the session when err means the firmware no longer
// authorises it (HANDSHAKE_REQUIRED) (E201). It is invoked from within an
// opMu-held command or fresh acquisition, so the teardown assumes opMu is held.
func (m *Mount) onSessionError(c *mountproto.Client, err error) {
	if isHandshakeRequired(err) {
		m.disconnectLocked(c)
	}
}

// IsConnected reports whether the serial link to the mount is up.
func (m *Mount) IsConnected() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.conn != nil
}

// MeridianFlip reports whether the mount is a German equatorial that flips at the
// meridian (true) or a fork that does not (false).
func (m *Mount) MeridianFlip() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.meridianFlip
}

// invalidateSync clears the session-scoped single-point astronomical correction and
// bumps the astronomical-context revision (R11/R12). It acquires mu; callers that
// already hold mu clear m.sync and bump m.astroRev directly.
func (m *Mount) invalidateSync() {
	m.mu.Lock()
	m.sync = nil
	m.astroRev++
	m.mu.Unlock()
}

// fetchState returns a fresh state snapshot (bypassing the cache), for critical
// prerequisites. It is an opMu-serialized fresh acquisition.
func (m *Mount) fetchState() (*mountproto.StateResponse, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	c, err := m.getConn()
	if err != nil {
		return nil, err
	}
	return m.loadStateLocked(c)
}

// loadStateLocked performs a fresh STATE acquisition on the bound client, with
// restart detection (PERF01). Caller holds opMu.
func (m *Mount) loadStateLocked(c *mountproto.Client) (*mountproto.StateResponse, error) {
	if !m.current(c) {
		return nil, errNotConnected
	}
	s, err := c.State()
	if err != nil {
		m.onSessionError(c, err)
		return nil, err
	}
	m.mu.Lock()
	if m.conn != c {
		m.mu.Unlock()
		return nil, errNotConnected
	}
	restarted := m.bootIDSet && s.BootID != m.bootID
	if restarted {
		m.bootID = s.BootID
	}
	m.bootIDSet = true
	if s.PositionUncertain && m.sync != nil {
		m.sync = nil
		m.astroRev++
	}
	m.mu.Unlock()

	if restarted {
		m.disconnectLocked(c)
		return nil, errNotConnected
	}
	return s, nil
}

// sessionDead reports whether the client's transport has terminally closed.
func sessionDead(c *mountproto.Client) bool {
	select {
	case <-c.Done():
		return true
	default:
		return false
	}
}

// sessionCapture is a coherent snapshot of the current session.
type sessionCapture struct {
	c            *mountproto.Client
	caps         *mountproto.CapabilitiesResponse
	stateCache   *statecache.Cache[*mountproto.StateResponse]
	configCache  *statecache.Cache[*mountproto.ConfigResponse]
	meridianFlip bool
	name         string
}

// captureSession returns the current session's client, caps, caches and metadata,
// all read under one mu.RLock so the {c, cache} pair is never torn.
func (m *Mount) captureSession() sessionCapture {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return sessionCapture{
		c:            m.conn,
		caps:         m.caps,
		stateCache:   m.stateCache,
		configCache:  m.configCache,
		meridianFlip: m.meridianFlip,
		name:         m.name,
	}
}

// readState reads the STATE cache bound to client c (already captured). A valid
// cache hit never acquires opMu; a miss acquires opMu for the whole acquisition
// lifecycle — re-check, fresh round-trip and publication — so a command's
// invalidateState cannot interleave with the cache lifecycle (GO-CP0 §4.2).
func (m *Mount) readState(c *mountproto.Client, cache *statecache.Cache[*mountproto.StateResponse], maxAge time.Duration) (*mountproto.StateResponse, error) {
	if sessionDead(c) {
		return nil, errNotConnected
	}
	// Fast path: a valid cache hit, no opMu.
	if v, ok := cache.Peek(maxAge); ok {
		if m.current(c) && !sessionDead(c) {
			return v, nil
		}
		return nil, errNotConnected
	}
	// Slow path: acquire opMu for the whole lifecycle.
	m.opMu.Lock()
	defer m.opMu.Unlock()
	if !m.current(c) || sessionDead(c) {
		return nil, errNotConnected
	}
	// Double-check freshness under opMu: a concurrent holder may have refreshed.
	if v, ok := cache.Peek(maxAge); ok {
		return v, nil
	}
	// Fresh acquisition: loadStateLocked assumes opMu is held, and cache.Get
	// publishes before opMu is released.
	snap, err := cache.Get(context.Background(), maxAge, func(_ context.Context) (*mountproto.StateResponse, error) {
		return m.loadStateLocked(c)
	})
	if err != nil {
		if errors.Is(err, statecache.ErrInvalidated) {
			if m.current(c) && !sessionDead(c) {
				return nil, ErrSnapshotInvalidated
			}
			return nil, errNotConnected
		}
		return nil, err
	}
	if !m.current(c) || sessionDead(c) {
		return nil, errNotConnected
	}
	return snap.Value, nil
}

// state returns a STATE snapshot through the shared cache, bound to the current
// session, at the given freshness.
func (m *Mount) state(maxAge time.Duration) (*mountproto.StateResponse, error) {
	cap := m.captureSession()
	if cap.c == nil {
		return nil, errNotConnected
	}
	return m.readState(cap.c, cap.stateCache, maxAge)
}

// isHandshakeRequired reports whether err is the firmware's HANDSHAKE_REQUIRED
// result.
func isHandshakeRequired(err error) bool {
	var pe *mountproto.Error
	return errors.As(err, &pe) && pe.Code == mountproto.ResultHandshakeRequired
}

// loadConfigLocked performs a fresh CONFIG_GET acquisition on the bound client.
// Caller holds opMu.
func (m *Mount) loadConfigLocked(c *mountproto.Client) (*mountproto.ConfigResponse, error) {
	if !m.current(c) {
		return nil, errNotConnected
	}
	cfg, err := c.ConfigGet()
	if err != nil {
		m.onSessionError(c, err)
		return nil, err
	}
	if !m.current(c) {
		return nil, errNotConnected
	}
	return cfg, nil
}

// readConfig reads the CONFIG_GET cache bound to client c. A valid cache hit never
// acquires opMu; a miss acquires opMu for the whole acquisition lifecycle (GO-CP0
// §4.2), so a command's invalidation cannot interleave with it.
func (m *Mount) readConfig(c *mountproto.Client, cache *statecache.Cache[*mountproto.ConfigResponse], maxAge time.Duration) (*mountproto.ConfigResponse, error) {
	if sessionDead(c) {
		return nil, errNotConnected
	}
	// Fast path: a valid cache hit, no opMu.
	if v, ok := cache.Peek(maxAge); ok {
		if m.current(c) && !sessionDead(c) {
			return v, nil
		}
		return nil, errNotConnected
	}
	// Slow path: acquire opMu for the whole lifecycle.
	m.opMu.Lock()
	defer m.opMu.Unlock()
	if !m.current(c) || sessionDead(c) {
		return nil, errNotConnected
	}
	// Double-check freshness under opMu.
	if v, ok := cache.Peek(maxAge); ok {
		return v, nil
	}
	snap, err := cache.Get(context.Background(), maxAge, func(_ context.Context) (*mountproto.ConfigResponse, error) {
		return m.loadConfigLocked(c)
	})
	if err != nil {
		if errors.Is(err, statecache.ErrInvalidated) {
			if m.current(c) && !sessionDead(c) {
				return nil, ErrSnapshotInvalidated
			}
			return nil, errNotConnected
		}
		return nil, err
	}
	if !m.current(c) || sessionDead(c) {
		return nil, errNotConnected
	}
	return snap.Value, nil
}

// capsForRead returns the session-lifetime capabilities, or an error when
// disconnected (PERF01).
func (m *Mount) capsForRead() (*mountproto.CapabilitiesResponse, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.caps == nil {
		return nil, errNotConnected
	}
	if m.conn == nil || sessionDead(m.conn) {
		return nil, errNotConnected
	}
	return m.caps, nil
}

// IsError reports whether the mount is in the unrecoverable error state.
func (m *Mount) IsError() (bool, error) {
	s, err := m.state(alpacaFreshness)
	if err != nil {
		return false, err
	}
	return s.State == "error", nil
}

// Connected reports the effective Alpaca connection (ALP20): the logical client
// intent AND the physical mount communication being available. A physical loss
// reads as disconnected even though the logical intent is preserved.
func (m *Mount) Connected() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.connected && m.conn != nil
}

// SetConnected sets the logical connection intent. Connecting requires the
// physical provider to be available: a connect while the mount is not reachable
// returns NotConnected (the intent is still recorded, so the effective
// connection restores automatically when the provider recovers). Disconnecting
// clears the intent and never touches the physical link (ALP20).
func (m *Mount) SetConnected(connected bool) error {
	m.mu.Lock()
	m.connected = connected
	up := m.conn != nil
	m.mu.Unlock()
	if connected && !up {
		return errNotConnected
	}
	return nil
}
