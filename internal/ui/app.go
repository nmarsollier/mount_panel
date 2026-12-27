// Package ui exposes the mount to the Wails frontend. Every exported method on
// App is callable from JavaScript as window.go.main.App.<Method>().
package ui

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/nmarsollier/mount_panel/internal/amb"
	"github.com/nmarsollier/mount_panel/internal/dual_scope"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/fan"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/nina"
	"github.com/nmarsollier/mount_panel/internal/pec"
)

// App is the Wails binding between the Alpine.js frontend and the mount.
type App struct {
	mu          sync.Mutex
	temperature []TemperatureSample
}

// NewApp builds the binding struct handed to wails.Run.
func NewApp() *App {
	return &App{}
}

// Status returns the full mount snapshot for the UI.
func (a *App) Status() mount.Status {
	return mount.Get().Status()
}

// BrightStars returns the AST06 bright-star catalog filtered and ordered for the
// configured observation site, for the focusing target selector.
func (a *App) BrightStars() ([]mount.BrightStar, error) {
	return mount.Get().BrightStars()
}

// NinaDiscover returns the local N.I.N.A. Advanced API V2 instances reachable on
// the default localhost port range, for the Send-to-NINA framing action.
func (a *App) NinaDiscover() []nina.Instance {
	return nina.Discover(context.Background())
}

// NinaSendFraming sends the selected star's J2000 coordinates (RA/DEC in decimal
// degrees) to the Framing Assistant of the instance at endpoint.
func (a *App) NinaSendFraming(endpoint string, raDeg, decDeg float64) error {
	return nina.SetCoordinates(context.Background(), endpoint, raDeg, decDeg)
}

// DualScopeCalibrate captures and plate-solves the two selected N.I.N.A. instances
// and returns the optical alignment. It re-verifies the endpoints against a fresh
// discovery and never issues mount motion or sync.
func (a *App) DualScopeCalibrate(mainEndpoint, guideEndpoint string) (dual_scope.Calibration, error) {
	instances := nina.Discover(context.Background())
	main, ok := findNina(instances, mainEndpoint)
	if !ok {
		return dual_scope.Calibration{}, fmt.Errorf("main telescope instance not found")
	}
	guide, ok := findNina(instances, guideEndpoint)
	if !ok {
		return dual_scope.Calibration{}, fmt.Errorf("guidescope instance not found")
	}
	if main.Endpoint == guide.Endpoint {
		return dual_scope.Calibration{}, fmt.Errorf("main and guidescope must be distinct instances")
	}
	return dual_scope.Calibrate(context.Background(), main, guide)
}

// DualScopeConfig returns the single saved dual-scope calibration. It returns
// (nil, nil) when none is saved yet, and (nil, err) when the saved configuration
// is incomplete or invalid (the error is surfaced to the operator).
func (a *App) DualScopeConfig() (*dual_scope.Calibration, error) {
	cal, ok, err := dual_scope.Load()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return &cal, nil
}

// DualScopeSaveConfig persists the single dual-scope calibration, overwriting any
// existing configuration.
func (a *App) DualScopeSaveConfig(cal dual_scope.Calibration) error {
	return dual_scope.Save(cal)
}

// ResolveObject resolves an object name to J2000 coordinates from the embedded
// OpenNGC catalog.
func (a *App) ResolveObject(query string) (dual_scope.Object, error) {
	return dual_scope.Resolve(query)
}

// DualScopeAdjust computes the adjusted guidescope coordinates for a target using
// the calibration and the destination-side flip determination.
func (a *App) DualScopeAdjust(cal dual_scope.Calibration, raDeg, decDeg float64) (dual_scope.Adjustment, error) {
	flipped, known := dualScopeFlip(cal, raDeg, decDeg)
	adj, err := dual_scope.AdjustTarget(cal, raDeg, decDeg, flipped)
	if err != nil {
		return dual_scope.Adjustment{}, err
	}
	adj.FlipKnown = known
	return adj, nil
}

// DualScopeSendAdjusted verifies the guidescope identity against the calibration
// and sends the adjusted J2000 coordinates to its Framing Assistant. It uses the
// caller's flip decision (matching the displayed adjustment) and refuses to send
// when that determination is unknown, so it never silently discards an unknown
// flip.
func (a *App) DualScopeSendAdjusted(cal dual_scope.Calibration, guideEndpoint string, raDeg, decDeg float64, flipped bool, flipKnown bool) error {
	if !flipKnown {
		return fmt.Errorf("meridian side unknown — connect the mount to determine it before sending")
	}
	return dual_scope.SendAdjusted(context.Background(), cal, guideEndpoint, raDeg, decDeg, flipped)
}

// findNina returns the instance with the given endpoint, or not-found.
func findNina(instances []nina.Instance, endpoint string) (nina.Instance, bool) {
	for _, i := range instances {
		if i.Endpoint == endpoint {
			return i, true
		}
	}
	return nina.Instance{}, false
}

// ConnectMount makes a single manual connection attempt to the mount.
func (a *App) ConnectMount() error {
	return mount.Get().Connect()
}

// ConnectEAF makes a single manual connection attempt to the focuser.
func (a *App) ConnectEAF() error {
	return eaf.Get().Connect()
}

// ConnectFan makes a single manual connection attempt to the fan controller.
func (a *App) ConnectFan() error {
	return fan.Get().Connect()
}

// ConnectAmb makes a single manual connection attempt to the amb module.
func (a *App) ConnectAmb() error {
	return amb.Get().Connect()
}

// DisconnectMount closes the serial link to the mount.
func (a *App) DisconnectMount() {
	mount.Get().Disconnect()
}

// DisconnectEAF closes the serial link to the focuser.
func (a *App) DisconnectEAF() {
	eaf.Get().Disconnect()
}

// DisconnectFan closes the serial link to the fan controller.
func (a *App) DisconnectFan() {
	fan.Get().Disconnect()
}

// DisconnectAmb closes the serial link to the amb module.
func (a *App) DisconnectAmb() {
	amb.Get().Disconnect()
}

// Stop halts everything (slew, tracking and manual motion).
func (a *App) Stop() error {
	return mount.Get().Stop()
}

// Home starts the home-finding sequence.
func (a *App) Home() error {
	return mount.Get().FindHome()
}

// SetStow captures the current mechanical position as the storage position.
func (a *App) SetStow() error {
	return mount.Get().SetStow()
}

// GoToStow moves the mount to the configured storage position.
func (a *App) GoToStow() error {
	return mount.Get().GoToStow()
}

// Unstow recovers HOME after the mount was powered on physically at its stored
// storage position (the firmware then initialises its counters to (0,0)).
func (a *App) Unstow() error {
	return mount.Get().Unstow()
}

// Park moves the mount to the park position.
func (a *App) Park() error {
	return mount.Get().Park()
}

// Unpark takes the mount out of the parked state.
func (a *App) Unpark() error {
	return mount.Get().Unpark()
}

// Reset reboots the ESP.
func (a *App) Reset() error {
	return mount.Get().Reset()
}

// SetTracking sets the tracking mode: "none", "sidereal", "lunar" or "solar".
func (a *App) SetTracking(mode string) error {
	m := mount.Get()
	switch mode {
	case "sidereal":
		if err := m.SetTrackingRate(0); err != nil {
			return err
		}
		return m.SetTracking(true)
	case "lunar":
		if err := m.SetTrackingRate(1); err != nil {
			return err
		}
		return m.SetTracking(true)
	case "solar":
		if err := m.SetTrackingRate(2); err != nil {
			return err
		}
		return m.SetTracking(true)
	default:
		return m.SetTracking(false)
	}
}

// SetLimit fixes home or an axis limit from the current position, or clears.
func (a *App) SetLimit(action string) error {
	return mount.Get().SetLimits(action)
}

// MoveAxisSpeed sets both axes' manual rates at once (deg/s), for the joystick.
func (a *App) MoveAxisSpeed(raRate, decRate float64) error {
	return mount.Get().MoveAxisSpeed(raRate, decRate)
}

// MoveAxisSpeeds returns the discrete MoveAxis speed ladder (deg/s) from the
// mount capabilities, for the joystick speed selector.
func (a *App) MoveAxisSpeeds() ([]float64, error) {
	return mount.Get().MoveAxisSpeeds()
}

// SelectPolicy sets the continuous-motion startup policy (0 = Fine, 1 = High).
// It changes only the selected policy; it never reconfigures an active session.
func (a *App) SelectPolicy(policy uint8) error {
	return mount.Get().SelectPolicy(policy)
}

// MoveAxisBy moves one axis a relative number of degrees (manual slew).
func (a *App) MoveAxisBy(axis string, degrees float64) error {
	return mount.Get().MoveAxisBy(axis, degrees)
}

// SlewTo slews to equatorial coordinates (RA hours, DEC degrees).
func (a *App) SlewTo(ra, dec float64) error {
	return mount.Get().SlewTo(ra, dec)
}

// SetLocation updates the site latitude, longitude and elevation in one write.
func (a *App) SetLocation(lat, lon, elevation float64) error {
	return mount.Get().SetSite(lat, lon, elevation)
}

// SetGuideRates updates the RA and DEC guide rates from their sidereal fractions
// (1.0 = the sidereal rate); the mount persists them as deg/s.
func (a *App) SetGuideRates(ra, dec float64) error {
	return mount.Get().SetGuideRates(ra, dec)
}

// PecStatus returns the supervised PEC capture status (CP4.2.1).
func (a *App) PecStatus() pec.Snapshot {
	return mount.Get().PecStatus()
}

// StartPecLearning begins a supervised PEC learning session (capture only).
func (a *App) StartPecLearning() error {
	return mount.Get().StartPecLearning()
}

// PausePecLearning excludes an unsuitable span from the active learning session.
func (a *App) PausePecLearning() error {
	return mount.Get().PausePecLearning()
}

// ResumePecLearning resumes collection in a new interval.
func (a *App) ResumePecLearning() error {
	return mount.Get().ResumePecLearning()
}

// StopPecLearning finalizes the session for inspection and export.
func (a *App) StopPecLearning() error {
	return mount.Get().StopPecLearning()
}

// ExportPecSession returns the captured observations as CSV for offline validation
// against PHD2 GuideLogs.
func (a *App) ExportPecSession() (string, error) {
	return mount.Get().ExportPecSession()
}

// EvaluatePec fits the stopped capture into per-pier-side candidate models (CP4.2.2b).
func (a *App) EvaluatePec() (mount.PecModels, error) {
	return mount.Get().EvaluatePec()
}

// AcceptPec persists the evaluated candidate for a pier side as the accepted model.
func (a *App) AcceptPec(pierSide string) error {
	return mount.Get().AcceptPec(pierSide)
}

// DiscardPec clears the candidate without touching the accepted model.
func (a *App) DiscardPec() {
	mount.Get().DiscardPec()
}

// PecModels returns the Learned Model view (candidate + accepted models).
func (a *App) PecModels() mount.PecModels {
	return mount.Get().PecModels()
}

// StartPecRecovery begins collecting fresh observations for runtime phase recovery
// (CP4.2.3b).
func (a *App) StartPecRecovery() error {
	return mount.Get().StartPecRecovery()
}

// EnablePec activates PEC after explicit operator authorization (CP4.2.3b).
func (a *App) EnablePec() error {
	return mount.Get().EnablePec()
}

// DisablePec withdraws PEC (CP4.2.3b).
func (a *App) DisablePec() error {
	return mount.Get().DisablePec()
}

// SetPecGain sets the operator's compensation gain (CP4.2.3b).
func (a *App) SetPecGain(g float64) error {
	return mount.Get().SetPecGain(g)
}

// PecRuntime returns the activation state machine status (CP4.2.3b).
func (a *App) PecRuntime() mount.PecRuntimeView {
	return mount.Get().PecRuntime()
}

// FocusMove moves the focuser a relative number of steps.
func (a *App) FocusMove(delta int64) error {
	return eaf.Get().MoveBy(delta)
}

// FocusStop stops the focuser.
func (a *App) FocusStop() error {
	return eaf.Get().Stop()
}

// FocusSetEnabled enables or disables the focuser driver.
func (a *App) FocusSetEnabled(enabled bool) error {
	return eaf.Get().SetEnabled(enabled)
}

// FanSetMode sets the fan mode: "off", "auto" or "manual".
func (a *App) FanSetMode(mode string) error {
	return fan.Get().SetFanMode(mode)
}

// FanSetSpeed sets the manual fan speed (1..100).
func (a *App) FanSetSpeed(pct int) error {
	return fan.Get().SetFanSpeed(pct)
}

// eafStatus is the aggregate accessory snapshot returned to the frontend: the
// focuser comes from the eaf, the fan and mirror from the fan controller, and
// the ambient/vibration readings from the amb module.
type eafStatus struct {
	Detected     bool            `json:"detected"`
	BootID       string          `json:"boot_id"`
	Power        bool            `json:"power"`
	Health       string          `json:"health"`
	SensorHealth string          `json:"sensor_health"`
	FanDetected  bool            `json:"fan_detected"`
	AmbDetected  bool            `json:"amb_detected"`
	Focuser      eaf.FocuserView `json:"focuser"`
	Fan          fan.FanView     `json:"fan"`
	Mirror       fan.MirrorView  `json:"mirror"`
	Environment  environmentView `json:"environment"`
	Vibration    vibrationView   `json:"vibration"`
	Orientation  orientationView `json:"orientation"`
}

// environmentView is the ambient environment subset shown in the UI. It comes
// entirely from the amb module; the mirror reading lives in Mirror.
type environmentView struct {
	Error       *string  `json:"error"`
	AmbientC    *float64 `json:"ambient_c"`
	HumidityPct *float64 `json:"humidity_pct"`
	DewPointC   *float64 `json:"dew_point_c"`
}

// vibrationView is the vibration subset shown in the UI: acceleration RMS/peak
// (milli-g) and velocity RMS/peak (mm/s) plus the ISO 10816 zone. A field is
// nil when the accelerometer is absent; the frontend renders it as "—".
type vibrationView struct {
	Error          *string  `json:"error"`
	RmsTotal       *float64 `json:"rms_total"`
	AccelPeakTotal *float64 `json:"accel_peak_total"`
	VelRmsTotal    *float64 `json:"vel_rms_total"`
	VelPeakTotal   *float64 `json:"vel_peak_total"`
	IsoZone        *string  `json:"iso_zone"`
}

// orientationView is the tilt subset shown in the UI: pitch/roll angles
// (degrees) and the gravity vector (g).
type orientationView struct {
	Error    *string  `json:"error"`
	PitchDeg *float64 `json:"pitch_deg"`
	RollDeg  *float64 `json:"roll_deg"`
	AxG      *float64 `json:"ax_g"`
	AyG      *float64 `json:"ay_g"`
	AzG      *float64 `json:"az_g"`
}

// EAFStatus returns the aggregate accessory snapshot for the UI, merging the
// three accessory controllers into the single shape the frontend renders.
func (a *App) EAFStatus() eafStatus {
	st := eafStatus{Health: "unknown", SensorHealth: "unknown"}

	fs := eaf.Get().Status()
	st.Detected = fs.Detected
	st.BootID = fs.BootID
	st.Power = fs.Power
	st.Health = fs.Health
	st.Focuser = fs.Focuser

	fst := fan.Get().Status()
	st.FanDetected = fst.Detected
	st.Fan = fst.Fan
	st.Mirror = fst.Mirror
	if !fst.Detected {
		st.Mirror.Error = strptr("fan not connected")
	}

	ast := amb.Get().Status()
	st.AmbDetected = ast.Detected
	st.SensorHealth = ast.SensorHealth
	ambientErr := ast.Environment.Error
	if !ast.Detected {
		ambientErr = strptr("amb not connected")
	}
	st.Vibration = vibrationView{
		Error:          ast.Vibration.Error,
		RmsTotal:       ast.Vibration.RmsTotal,
		AccelPeakTotal: ast.Vibration.AccelPeakTotal,
		VelRmsTotal:    ast.Vibration.VelRmsTotal,
		VelPeakTotal:   ast.Vibration.VelPeakTotal,
		IsoZone:        ast.Vibration.IsoZone,
	}
	st.Orientation = orientationView{
		Error:    ast.Orientation.Error,
		PitchDeg: ast.Orientation.PitchDeg,
		RollDeg:  ast.Orientation.RollDeg,
		AxG:      ast.Orientation.AxG,
		AyG:      ast.Orientation.AyG,
		AzG:      ast.Orientation.AzG,
	}
	if !ast.Detected && st.Vibration.Error == nil {
		st.Vibration.Error = strptr("amb not connected")
	}

	st.Environment = environmentView{
		Error:       ambientErr,
		AmbientC:    ast.Environment.AmbientC,
		HumidityPct: ast.Environment.HumidityPct,
		DewPointC:   ast.Environment.DewPointC,
	}

	a.temperatureAppend(TemperatureSample{
		TsMs:    time.Now().UnixMilli(),
		Ambient: st.Environment.AmbientC,
		Mirror:  st.Mirror.MirrorC,
		EAFC:    st.Focuser.TempC,
	})

	return st
}

// VibrationHistory returns the rolling 2-minute vibration window plus its
// summary statistics, for the chart and stats panel in the UI.
func (a *App) VibrationHistory() amb.VibrationHistory {
	return amb.Get().VibrationHistory()
}

// MovementHistory returns the rolling 2-minute mount-movement intervals, for
// the chart overlay in the UI.
func (a *App) MovementHistory() mount.MovementHistory {
	return mount.Get().MovementHistory()
}

func strptr(s string) *string { return &s }
