//go:build integration

// Package alpaca holds the integration tests for the mount_panel Alpaca bridge.
//
// These tests drive the running bridge over HTTP (like the original Python
// suite in the firmware repo) and require a live mount + `go run .`. Point
// them at a different host with the ALPACA_BASE env var (default
// http://localhost:11111). They are gated behind the `integration` build tag
// so a plain `go test ./...` does not attempt them.
//
// They are a faithful port of ../mount_firmware/test/alpaca (pytest), minus the cases
// that depend on the firmware's debug REST endpoints (/api/status, /api/limits,
// /api/slew-to-coordinates), UDP discovery, or the NRM_TEST_MODE snapshot
// header. Those are t.Skip'd with a reason; the Alpaca-level assertions are
// otherwise unchanged.
package alpaca

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ── profile (mirrors the firmware's profile.json) ────────────────

const (
	defaultBase       = "http://localhost:11111"
	deviceNumber      = 0
	interfaceVersion  = 4
	equatorialSystem  = 1
	reportedPosDeg    = 0.1 // budget: reported position tolerance (deg)
	pollInterval      = 250 * time.Millisecond
	operationDeadline = 90 * time.Second

	// homeDeadline is the FindHome wait bound (E231/E235). Under the MA05
	// exact-HOME contract, HOME refines MRES until the step quantum divides both
	// axis displacements (up to MOTORS_MAX_MICROSTEPS = 128), and that finer
	// resolution caps the speed to 0.9 × GEN_NORMAL_PULSE_HZ × full_step_deg /
	// (gear_ratio × m) (motors_motion_task.c). On BFT that is
	// 0.9 × 20000 × 1.8 / (500 × 128) = 0.50625 °/s, so the 135° worst-case DEC
	// return is ≈ 267 s; 300 s adds ramp + margin. It is a per-operation bound
	// for HOME only, not a raise of the shared operationDeadline.
	homeDeadline = 300 * time.Second
)

// ASCOM PierSide values.
const (
	pierEast    = 0
	pierWest    = 1
	pierUnknown = -1
)

// germanEquatorial reports whether the connected mount is a German equatorial
// that flips at the meridian (alignment mode algGermanPolar = 2), rather than a
// fork (algPolar = 1). The pier-side tests branch on this.
func germanEquatorial(t *testing.T, c *Client) bool {
	t.Helper()
	mode := mustInt(t, c, "alignmentmode")
	if mode != 1 && mode != 2 {
		t.Fatalf("alignmentmode = %d, want algPolar(1) or algGermanPolar(2)", mode)
	}
	return mode == 2
}

// requiredCapabilities are the ones the mount must advertise.
var requiredCapabilities = map[string]string{
	"slew":        "canslew",
	"slew_async":  "canslewasync",
	"tracking":    "cansettracking",
	"pulse_guide": "canpulseguide",
	"park":        "canpark",
	"unpark":      "canunpark",
	"find_home":   "canfindhome",
}

func baseURL() string {
	if v := strings.TrimRight(os.Getenv("ALPACA_BASE"), "/"); v != "" {
		return v
	}
	return defaultBase
}

// ── client (mirrors the firmware's client.py) ────────────────────

// DeviceError is a non-zero ErrorNumber answered by the device.
type DeviceError struct {
	Number  int
	Message string
	Raw     string
}

func (e *DeviceError) Error() string {
	return fmt.Sprintf("Alpaca ErrorNumber=%d: %s", e.Number, e.Message)
}

// Response carries the standard Alpaca fields plus the raw body.
type Response struct {
	Raw                 string
	Value               any
	ErrorNumber         int
	ErrorMessage        string
	ClientTransactionID uint32
	ServerTransactionID uint32
	HTTPStatus          int
}

// Client is a minimal ASCOM Alpaca Telescope client.
type Client struct {
	base     string
	clientID int
	txn      uint32
	http     *http.Client
}

func newClient() *Client {
	return &Client{
		base:     baseURL(),
		clientID: 1,
		http:     &http.Client{Timeout: 8 * time.Second},
	}
}

// newTestClient returns a connected client and registers cleanup so motion and
// tracking do not leak between tests (mirrors the ensure_connected + _quiet
// fixtures). The cleanup is registered before the first movement-capable setter,
// checks every command outcome, unpark only when actually parked, and verifies the
// final safe state — it never redefines HOME, changes limits, or bypasses the public
// setter.
func newTestClient(t *testing.T) *Client {
	t.Helper()
	c := newClient()

	t.Cleanup(func() {
		// Re-establish the logical connection so the cleanup motion commands are
		// admitted: a test may leave the mount logically disconnected (ALP20/R01),
		// and the physical transport must stay usable for the next test.
		if r, err := c.put("connected", url.Values{"Connected": {"true"}}, nil); err != nil {
			t.Errorf("cleanup connected=true failed: %v", err)
			return
		} else if r.ErrorNumber != 0 {
			t.Errorf("cleanup connected=true rejected: ErrorNumber=%d", r.ErrorNumber)
			return
		}
		// Abort any in-flight slew (idempotent from any state).
		if r, err := c.put("abortslew", nil, nil); err != nil {
			t.Errorf("cleanup abortslew failed: %v", err)
			return
		} else if r.ErrorNumber != 0 {
			t.Errorf("cleanup abortslew rejected: ErrorNumber=%d", r.ErrorNumber)
			return
		}
		// A STOP acknowledgment is not rest: wait for finite/manual motion to
		// actually terminate before disabling tracking, because TRACKING_STOP is
		// rejected while the mount is still slewing (INVALID_STATE). Poll Slewing
		// only (no celestial coordinates, so no site is required).
		waitSlewingFalse(t, c)
		// Disable tracking (idempotent via the public setter).
		if r, err := c.put("tracking", url.Values{"Tracking": {"false"}}, nil); err != nil {
			t.Errorf("cleanup tracking=false failed: %v", err)
			return
		} else if r.ErrorNumber != 0 {
			t.Errorf("cleanup tracking=false rejected: ErrorNumber=%d", r.ErrorNumber)
			return
		}
		// Confirm maintained tracking has actually turned off before verifying.
		waitTracking(t, c, false)
		// Unpark only when parked (UNPARK is admitted from PARKED only, D28).
		if parked, err := c.boolValue("atpark", nil); err != nil {
			t.Errorf("cleanup atpark read failed: %v", err)
			return
		} else if parked {
			if r, err := c.put("unpark", nil, nil); err != nil {
				t.Errorf("cleanup unpark failed: %v", err)
				return
			} else if r.ErrorNumber != 0 {
				t.Errorf("cleanup unpark rejected: ErrorNumber=%d", r.ErrorNumber)
				return
			}
		}
		// Verify the final safe state: no residual slew and no maintained tracking. The
		// `tracking` property is checked independently of `slewing` (E534: `slewing` does not
		// reflect manual MoveAxis, so a residual manual correction would not show as slewing).
		if slewing, err := c.boolValue("slewing", nil); err != nil {
			t.Errorf("cleanup slewing read failed: %v", err)
		} else if slewing {
			t.Errorf("cleanup left the mount slewing")
		}
		if tracking, err := c.boolValue("tracking", nil); err != nil {
			t.Errorf("cleanup tracking read failed: %v", err)
		} else if tracking {
			t.Errorf("cleanup left maintained tracking active")
		}
	})

	c.putOK(t, "connected", url.Values{"Connected": {"true"}}, nil)
	c.putOK(t, "tracking", url.Values{"Tracking": {"false"}}, nil)
	waitTracking(t, c, false)

	return c
}

func (c *Client) nextTxn() uint32 {
	c.txn++
	return c.txn
}

// std fills ClientID/ClientTransactionID only if not already provided.
func (c *Client) std(params url.Values) url.Values {
	p := url.Values{}
	for k, v := range params {
		p[k] = v
	}
	if p.Get("ClientID") == "" {
		p.Set("ClientID", strconv.Itoa(c.clientID))
	}
	if p.Get("ClientTransactionID") == "" {
		p.Set("ClientTransactionID", strconv.FormatUint(uint64(c.nextTxn()), 10))
	}
	return p
}

func (c *Client) telescopeURL(name string) string {
	return fmt.Sprintf("%s/api/v1/telescope/%d/%s", c.base, deviceNumber, name)
}

// get issues a GET and returns the parsed response.
func (c *Client) get(name string, params url.Values) (*Response, error) {
	u := c.telescopeURL(name)
	if q := c.std(params).Encode(); q != "" {
		u += "?" + q
	}
	return c.do("GET", u, nil, true)
}

// put issues a PUT with a URL-encoded form body.
func (c *Client) put(name string, form, params url.Values) (*Response, error) {
	u := c.telescopeURL(name)
	if q := c.std(params).Encode(); q != "" {
		u += "?" + q
	}
	var body io.Reader
	if len(form) > 0 {
		body = strings.NewReader(form.Encode())
	}
	return c.do("PUT", u, body, true)
}

// management issues a management GET (no ErrorNumber contract).
func (c *Client) management(name string) (*Response, error) {
	u := fmt.Sprintf("%s/management/%s", c.base, name)
	return c.do("GET", u, nil, false)
}

func (c *Client) do(method, u string, body io.Reader, checkAlpaca bool) (*Response, error) {
	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(raw, 200))
	}

	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("non-JSON response: %s", truncate(raw, 200))
	}

	r := &Response{Raw: string(raw), HTTPStatus: resp.StatusCode}
	r.Value = obj["Value"]

	if checkAlpaca {
		// Alpaca business responses always use HTTP 200; any other status is a
		// protocol violation (the intentionally tested raw-socket error paths
		// bypass this client).
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("unexpected HTTP status %d for Alpaca response", resp.StatusCode)
		}
		// Strict envelope validation: a missing or malformed field would
		// otherwise read back as 0 and mask a protocol defect as success.
		en, ok := strictInt(obj["ErrorNumber"])
		if !ok {
			return nil, fmt.Errorf("malformed ErrorNumber: %s", truncate(raw, 200))
		}
		r.ErrorNumber = en

		em, ok := obj["ErrorMessage"].(string)
		if !ok {
			return nil, fmt.Errorf("malformed ErrorMessage: %s", truncate(raw, 200))
		}
		r.ErrorMessage = em

		cid, ok := strictUint32(obj["ClientTransactionID"])
		if !ok {
			return nil, fmt.Errorf("malformed ClientTransactionID: %s", truncate(raw, 200))
		}
		r.ClientTransactionID = cid

		stx, ok := strictUint32(obj["ServerTransactionID"])
		if !ok {
			return nil, fmt.Errorf("malformed ServerTransactionID: %s", truncate(raw, 200))
		}
		r.ServerTransactionID = stx
	}
	return r, nil
}

// getValue returns the Value, erroring on a non-zero ErrorNumber.
func (c *Client) getValue(name string, params url.Values) (any, error) {
	r, err := c.get(name, params)
	if err != nil {
		return nil, err
	}
	if r.ErrorNumber != 0 {
		return nil, &DeviceError{r.ErrorNumber, r.ErrorMessage, r.Raw}
	}
	return r.Value, nil
}

// putOK is a PUT that expects success (ErrorNumber == 0).
func (c *Client) putOK(t *testing.T, name string, form, params url.Values) *Response {
	t.Helper()
	r, err := c.put(name, form, params)
	if err != nil {
		t.Fatalf("PUT %s: %v", name, err)
	}
	if r.ErrorNumber != 0 {
		t.Fatalf("PUT %s rejected: ErrorNumber=%d %s", name, r.ErrorNumber, r.ErrorMessage)
	}
	return r
}

// ── typed value getters ──────────────────────────────────────────

func (c *Client) boolValue(name string, params url.Values) (bool, error) {
	v, err := c.getValue(name, params)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s is not bool: %v", name, v)
	}
	return b, nil
}

func (c *Client) floatValue(name string, params url.Values) (float64, error) {
	v, err := c.getValue(name, params)
	if err != nil {
		return 0, err
	}
	switch n := v.(type) {
	case float64:
		return n, nil
	case int:
		return float64(n), nil
	default:
		return 0, fmt.Errorf("%s is not numeric: %v", name, v)
	}
}

func (c *Client) intValue(name string, params url.Values) (int, error) {
	v, err := c.getValue(name, params)
	if err != nil {
		return 0, err
	}
	switch n := v.(type) {
	case float64:
		return int(n), nil
	case int:
		return n, nil
	default:
		return 0, fmt.Errorf("%s is not int: %v", name, v)
	}
}

func (c *Client) stringValue(name string, params url.Values) (string, error) {
	v, err := c.getValue(name, params)
	if err != nil {
		return "", err
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s is not string: %v", name, v)
	}
	return s, nil
}

// must* wrappers fatal on error, matching the pytest client.get_value() usage.
func mustBool(t *testing.T, c *Client, name string) bool {
	t.Helper()
	v, err := c.boolValue(name, nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

func mustFloat(t *testing.T, c *Client, name string) float64 {
	t.Helper()
	v, err := c.floatValue(name, nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

func mustInt(t *testing.T, c *Client, name string) int {
	t.Helper()
	v, err := c.intValue(name, nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

func mustString(t *testing.T, c *Client, name string) string {
	t.Helper()
	v, err := c.stringValue(name, nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

// ── bounded polling helpers (mirrors conftest.wait_until) ────────

func waitUntil(t *testing.T, desc string, timeout time.Duration, getter func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		done, err := getter()
		if err == nil && done {
			return
		}
		lastErr = err
		time.Sleep(pollInterval)
	}
	t.Fatalf("timeout waiting for %s (last error: %v)", desc, lastErr)
}

// radec is a snapshot of the reported celestial position.
type radec struct {
	ra, dec    float64
	slewing    bool
	tracking   bool
	sideOfPier int
	atPark     bool
	atHome     bool
}

func readRADec(t *testing.T, c *Client) radec {
	t.Helper()
	return radec{
		ra:      mustFloat(t, c, "rightascension"),
		dec:     mustFloat(t, c, "declination"),
		slewing: mustBool(t, c, "slewing"),
	}
}

// currentRadec returns a full snapshot (mirrors conftest.current_radec).
func currentRadec(t *testing.T, c *Client) radec {
	t.Helper()
	return radec{
		ra:         mustFloat(t, c, "rightascension"),
		dec:        mustFloat(t, c, "declination"),
		slewing:    mustBool(t, c, "slewing"),
		tracking:   mustBool(t, c, "tracking"),
		sideOfPier: mustInt(t, c, "sideofpier"),
		atPark:     mustBool(t, c, "atpark"),
		atHome:     mustBool(t, c, "athome"),
	}
}

func waitNotSlewing(t *testing.T, c *Client, timeout ...time.Duration) radec {
	t.Helper()
	to := operationDeadline
	if len(timeout) > 0 {
		to = timeout[0]
	}
	var last radec
	waitUntil(t, "slewing=false", to, func() (bool, error) {
		ra, err := c.floatValue("rightascension", nil)
		if err != nil {
			return false, err
		}
		dec, err := c.floatValue("declination", nil)
		if err != nil {
			return false, err
		}
		slewing, err := c.boolValue("slewing", nil)
		if err != nil {
			return false, err
		}
		last = radec{ra: ra, dec: dec, slewing: slewing}
		return !slewing, nil
	})
	return last
}

func waitSlewing(t *testing.T, c *Client, timeout ...time.Duration) {
	t.Helper()
	to := 10 * time.Second
	if len(timeout) > 0 {
		to = timeout[0]
	}
	waitUntil(t, "slewing=true", to, func() (bool, error) {
		return c.boolValue("slewing", nil)
	})
}

// waitSlewingFalse polls the Slewing property only (no celestial coordinates), so it
// works without a configured site. It is the cleanup's termination wait: a STOP
// acknowledgment is not rest, and a still-decelerating mount keeps reporting
// Slewing=true.
func waitSlewingFalse(t *testing.T, c *Client, timeout ...time.Duration) {
	t.Helper()
	to := operationDeadline
	if len(timeout) > 0 {
		to = timeout[0]
	}
	waitUntil(t, "slewing=false", to, func() (bool, error) {
		slewing, err := c.boolValue("slewing", nil)
		if err != nil {
			return false, err
		}
		return !slewing, nil
	})
}

func waitTracking(t *testing.T, c *Client, value bool, timeout ...time.Duration) {
	t.Helper()
	to := 10 * time.Second
	if len(timeout) > 0 {
		to = timeout[0]
	}
	waitUntil(t, fmt.Sprintf("tracking=%v", value), to, func() (bool, error) {
		v, err := c.boolValue("tracking", nil)
		if err != nil {
			return false, err
		}
		return v == value, nil
	})
}

// ── site/time setup (GOTO requirement) ───────────────────────────

// setupUTC is the deterministic astronomical epoch used for site/time setup. It is
// a fixed past instant (never the host clock), so GOTO/meridian/pier-side assertions
// are reproducible. The trailing Z (UTC designator) is required by the ASCOM Alpaca
// UTCDate contract — a bare ISO 8601 timestamp without it is rejected (1025).
const setupUTC = "2026-09-28T02:00:00Z"

// setupUTCPlus4h advances the epoch four hours so a near-meridian target crosses the
// meridian in the meridian-crossing scenarios.
const setupUTCPlus4h = "2026-09-28T06:00:00Z"

func setupSiteTime(t *testing.T, c *Client) {
	t.Helper()
	c.putOK(t, "utcdate", url.Values{"UTCDate": {setupUTC}}, nil)
	c.putOK(t, "sitelatitude", url.Values{"SiteLatitude": {"-32.89"}}, nil)
	c.putOK(t, "sitelongitude", url.Values{"SiteLongitude": {"-68.83"}}, nil)
}

// ── celestial separation assertion (mirrors oracle.py) ───────────

func angularSeparationDeg(ra1h, dec1, ra2h, dec2 float64) float64 {
	ra1 := math.Mod(ra1h, 24.0) * 15.0 * math.Pi / 180.0
	ra2 := math.Mod(ra2h, 24.0) * 15.0 * math.Pi / 180.0
	d1 := dec1 * math.Pi / 180.0
	d2 := dec2 * math.Pi / 180.0

	x1 := math.Cos(d1) * math.Cos(ra1)
	y1 := math.Cos(d1) * math.Sin(ra1)
	z1 := math.Sin(d1)
	x2 := math.Cos(d2) * math.Cos(ra2)
	y2 := math.Cos(d2) * math.Sin(ra2)
	z2 := math.Sin(d2)

	dot := x1*x2 + y1*y2 + z1*z2
	dot = math.Max(-1, math.Min(1, dot))
	return math.Acos(dot) * 180.0 / math.Pi
}

func assertAngularClose(t *testing.T, ra1, dec1, ra2, dec2, tol float64, ctx string) {
	t.Helper()
	sep := angularSeparationDeg(ra1, dec1, ra2, dec2)
	if sep > tol {
		t.Errorf("%s separation %.4f° > tolerance %.4f°", ctx, sep, tol)
	}
}

// gotoArrival issues a goto and verifies arrival on the reported coordinates.
// (Replaces assert_goto_duration: the raw axis distance the timing model needs
// is not observable over Alpaca, so only arrival + slewing state are checked.)
func gotoArrival(t *testing.T, c *Client, ra, dec float64) radec {
	t.Helper()
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {fs(ra)}, "Declination": {fs(dec)}}, nil)
	final := waitNotSlewing(t, c)
	assertAngularClose(t, final.ra, final.dec, ra, dec, reportedPosDeg, "goto arrival")
	return final
}

// findHome issues FindHome, waits for the speed-capped HOME to complete and
// asserts AtHome. HOME is asynchronous and, at the exact-origin resolution, can
// exceed the 90 s operationDeadline (see homeDeadline), so every normal findhome
// wait uses the HOME-specific bound.
func findHome(t *testing.T, c *Client) {
	t.Helper()
	c.putOK(t, "findhome", nil, nil)
	waitNotSlewing(t, c, homeDeadline)
	if !mustBool(t, c, "athome") {
		t.Error("athome not true after findhome")
	}
}

// ── small helpers ─────────────────────────────────────────────────

func fs(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func uitoa(v uint32) string { return strconv.FormatUint(uint64(v), 10) }

// mathMod is Python-style modulo: the result is always non-negative.
func mathMod(x, m float64) float64 {
	r := math.Mod(x, m)
	if r < 0 {
		r += m
	}
	return r
}

// raSignedDiff returns the signed circular RA difference (a-b) in hours, normalized
// to [-12, 12): a positive value means a is ahead of b across the 0/24 wrap. It
// preserves the sign, unlike mathMod, so a small negative displacement does not
// wrap to nearly 24 hours.
func raSignedDiff(a, b float64) float64 {
	d := math.Mod(a-b, 24)
	if d >= 12 {
		d -= 24
	}
	if d < -12 {
		d += 24
	}
	return d
}

// stabilityWindow is the bounded observation interval over which a stability check
// samples two coordinates. It exceeds the PERF01 STATE cache default TTL (800 ms), so
// the two samples are distinct fresh acquisitions and cannot reuse the same cached
// mechanical snapshot; a single-sample jitter therefore cannot satisfy a "stable"
// assertion while the axis keeps moving. It also spans several MoveAxis authorization
// lifetimes (250 ms each).
const stabilityWindow = 1 * time.Second

// waitStable verifies a celestial coordinate is stable over the stabilityWindow: it
// samples at two instants and asserts the signed difference is within tol. For RA it
// uses the circular signed difference; for DEC a plain absolute difference.
func waitStable(t *testing.T, c *Client, name string, tol float64, isRA bool) {
	t.Helper()
	v0, err := c.floatValue(name, nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !finite(v0) {
		t.Fatalf("non-finite %s", name)
	}
	time.Sleep(stabilityWindow)
	v1, err := c.floatValue(name, nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !finite(v1) {
		t.Fatalf("non-finite %s", name)
	}
	var d float64
	if isRA {
		d = math.Abs(raSignedDiff(v1, v0))
	} else {
		d = math.Abs(v1 - v0)
	}
	if d > tol {
		t.Fatalf("%s not stable: changed %.4g over %v (tol %.4g)", name, d, stabilityWindow, tol)
	}
}

// waitDrift verifies a celestial coordinate has moved beyond tol from v0 within the
// deadline, and that the movement is **sustained** — after the first threshold it
// samples again across the stabilityWindow and asserts the coordinate continues to
// move by more than tol, rather than returning after a single displacement. It
// returns the final drifted value.
func waitDrift(t *testing.T, c *Client, name string, v0, tol float64, isRA bool, deadline time.Duration) float64 {
	t.Helper()
	waitUntil(t, name+" drift", deadline, func() (bool, error) {
		v, err := c.floatValue(name, nil)
		if err != nil {
			return false, err
		}
		if !finite(v) {
			return false, errors.New("non-finite " + name)
		}
		if isRA {
			return math.Abs(raSignedDiff(v, v0)) > tol, nil
		}
		return math.Abs(v-v0) > tol, nil
	})

	// Sustained movement: sample again across the stabilityWindow and assert the
	// coordinate kept moving (more than tol of additional displacement).
	v1, err := c.floatValue(name, nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !finite(v1) {
		t.Fatalf("non-finite %s", name)
	}
	time.Sleep(stabilityWindow)
	v2, err := c.floatValue(name, nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !finite(v2) {
		t.Fatalf("non-finite %s", name)
	}
	var extra float64
	if isRA {
		extra = math.Abs(raSignedDiff(v2, v1))
	} else {
		extra = math.Abs(v2 - v1)
	}
	if extra <= tol {
		t.Fatalf("%s did not sustain movement: only %.4g further drift over %v (tol %.4g)", name, extra, stabilityWindow, tol)
	}
	return v2
}

// finite reports whether v is a finite number.
func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// requireValidRADec asserts the reported celestial coordinates are finite and within
// range (RA [0,24), DEC [-90,90]) before a movement observation begins, so a missing or
// degenerate position (the unconfigured-site state of §19, or a pole singularity) fails
// explicitly rather than producing a bogus drift/stability assertion.
func requireValidRADec(t *testing.T, c *Client) {
	t.Helper()
	ra := mustFloat(t, c, "rightascension")
	dec := mustFloat(t, c, "declination")
	if !finite(ra) || !finite(dec) {
		t.Fatalf("non-finite reported position: RA=%v DEC=%v", ra, dec)
	}
	if ra < 0 || ra >= 24 {
		t.Fatalf("rightascension out of range: %v", ra)
	}
	if dec < -90 || dec > 90 {
		t.Fatalf("declination out of range: %v", dec)
	}
}

// manualStopRateDegPerS is the upper bound below which a manual RA correction is considered
// cancelled from REST: 5% of move_max (the ~1 °/s correction) and an order of magnitude above
// the natural sidereal residual (~0.004 °/s, i.e. one sidereal day per 360°), so a still-running
// manual correction fails while the sidereal drift is admitted. It asserts "manual removed", not
// "sidereal correct" — a frozen coordinate would also pass, which is acceptable because the
// sidereal-rate correctness is TestTrackingKeepsRAStable's concern.
const manualStopRateDegPerS = 0.05

// raDriftRateDegPerS measures the celestial-RA drift rate over window (seconds), in degrees
// per second. RA is reported in hours, so the signed circular difference (raSignedDiff) is
// scaled by 15. It is the REST-appropriate observation: a manual correction runs at the
// requested rate (~1 °/s) while a stopped mount evolves at the sidereal rate.
func raDriftRateDegPerS(t *testing.T, c *Client, window time.Duration) float64 {
	t.Helper()
	v0 := mustFloat(t, c, "rightascension")
	if !finite(v0) {
		t.Fatalf("non-finite rightascension before the rate window")
	}
	time.Sleep(window)
	v1 := mustFloat(t, c, "rightascension")
	if !finite(v1) {
		t.Fatalf("non-finite rightascension after the rate window")
	}
	return math.Abs(raSignedDiff(v1, v0)) * 15.0 / window.Seconds()
}

// discover performs ASCOM Alpaca Discovery (UDP 32227) against a host and
// returns the parsed JSON response.
func discover(t *testing.T, host string) map[string]any {
	t.Helper()
	conn, err := net.Dial("udp", net.JoinHostPort(host, "32227"))
	if err != nil {
		t.Fatalf("discover dial: %v", err)
	}
	defer conn.Close()

	if _, err := conn.Write([]byte("alpacadiscovery1")); err != nil {
		t.Fatalf("discover write: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))

	buf := make([]byte, 1024)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("discover read: %v", err)
	}
	var resp map[string]any
	if err := json.Unmarshal(buf[:n], &resp); err != nil {
		t.Fatalf("discover parse: %v", err)
	}
	return resp
}

func truncate(b []byte, n int) string {
	s := string(b)
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

func asUint32(v any) uint32 {
	switch n := v.(type) {
	case float64:
		return uint32(n)
	case int:
		return uint32(n)
	}
	return 0
}

// strictInt reports whether v is a well-formed JSON integer (the Alpaca envelope's
// ErrorNumber): a JSON number that is integral, finite and within int32 range, or
// a Go int in range. Anything else (string, null, bool, non-integral float,
// NaN/Inf, out-of-range) is malformed.
func strictInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || n < math.MinInt32 || n > math.MaxInt32 {
			return 0, false
		}
		return int(n), true
	case int:
		if n < math.MinInt32 || n > math.MaxInt32 {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

// strictUint32 reports whether v is a well-formed non-negative JSON integer (the
// Alpaca envelope's transaction identifiers).
func strictUint32(v any) (uint32, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n != math.Trunc(n) || n > math.MaxUint32 {
			return 0, false
		}
		return uint32(n), true
	case int:
		if n < 0 || int64(n) > math.MaxUint32 {
			return 0, false
		}
		return uint32(n), true
	default:
		return 0, false
	}
}
