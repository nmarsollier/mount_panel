package mount

import (
	"fmt"
	"log"
	"math"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/pec"
)

// Circuit-breaker and recovery thresholds (documented and justified in the design
// §4.7/§8). PulseGuide correction effort is a proxy: it is neither measured guide-star
// RMS nor a cloud/star-loss detector, and missing commands are unavailable evidence,
// never proof of good guiding.
const (
	pecMonitorWindowSec      = 300.0 // baseline/monitor window (5 minutes)
	pecDegradationFactor     = 2.0   // trip when the monitor effort reaches 2× the baseline
	pecMinWindowPulses       = 10    // minimum pulses for a window to count as evidence
	pecMinCoverageFrac       = 0.5   // minimum elapsed-time coverage before "sustained" applies
	pecMaxSilenceSec         = 300.0 // prolonged no-evidence (5 minutes) withdraws
	pecRecoveryMinObs        = 100   // minimum observations before the recovery is attempted
	pecMaxRecoveryObs        = 10000 // bound the rolling recovery buffer
	pecSuperviseInterval     = time.Second
	pecWithdrawRetryInterval = 5 * time.Second
)

// pecActState is the firmware-compensation state. Session authorization is the separate
// `authorized` field on pecRuntime; `recovering`/`active`/`suspended` are authorized,
// `disabled`/`withdrawing`/`faulted` are not.
type pecActState uint8

const (
	pecActDisabled pecActState = iota
	pecActRecovering
	pecActActive
	pecActSuspended
	pecActWithdrawing
	pecActFaulted
)

// defaultPecGain is the initial compensation gain before the operator selects one.
const defaultPecGain = 0.5

func (s pecActState) String() string {
	switch s {
	case pecActRecovering:
		return "recovering"
	case pecActActive:
		return "active"
	case pecActSuspended:
		return "suspended"
	case pecActWithdrawing:
		return "withdrawing"
	case pecActFaulted:
		return "faulted"
	default:
		return "disabled"
	}
}

// pecEffortSample is one pulse's contribution to the circuit-breaker window, on the
// monotonic clock.
type pecEffortSample struct {
	at      time.Time
	absDisp float64
}

// pecRuntime is the activation state machine (guarded by mu). authorized is the
// operator's session-level intent; state is what the gateway is doing to the firmware.
type pecRuntime struct {
	authorized bool
	state      pecActState
	gain       float64
	model      *pec.AcceptedModel // the selected accepted model for the current side (a copy)
	result     *pec.PhaseResult   // the last RecoverPhase result (nil until attempted)
	recovery   []pec.Observation  // bounded rolling recovery window (ordered, continuous)
	// recoveryCount is the total observations appended since the current recovery span
	// began; lastRecoveryCount is the value at the last RecoverPhase attempt. Together
	// they trigger a bounded number of attempts, each on new evidence, without relying
	// on the window length (which stays fixed once full).
	recoveryCount     uint64
	lastRecoveryCount uint64
	monoStart         time.Time // recovery monotonic reference (ElapsedMs stamping)
	firmwareActive    *bool     // nil = unknown, true/false = confirmed from STATE
	baseline          float64   // circuit-breaker baseline effort (arcsec/s)
	monitor           []pecEffortSample
	lastPulseAt       time.Time // last pulse monotonic (silence + window)
	lastWithdrawAttempt time.Time
	withdrawalReason  string
	deviceID          string
	pierSide          string
	bootID            uint32 // bound at recovery start
	opID              uint32 // the slew operation_id captured at suspension (D33 completion)
	awaitingSlew      bool   // true = suspended awaiting a finite positioning; false = tracking pause
}

// PecRuntimeView is the Compensation and Safety UI snapshot.
type PecRuntimeView struct {
	Authorized       bool    `json:"authorized"`
	State            string  `json:"state"`
	Gain             float64 `json:"gain"`
	PhaseConfidence  float64 `json:"phase_confidence"`
	Improvement      float64 `json:"improvement"`
	FirmwareActive   string  `json:"firmware_active"` // "active" / "inactive" / "unknown"
	WithdrawalReason string  `json:"withdrawal_reason"`
	RecoveryObs      int     `json:"recovery_obs"`
	RecoverySpanSec  float64 `json:"recovery_span_sec"`
	Error            string  `json:"error"`
}

// pecEligible captures the admission prerequisites plus a fresh STATE.
type pecEligible struct {
	cap      *mountproto.Client
	deviceID string
	pierSide string
	model    *pec.AcceptedModel
	state    *mountproto.StateResponse
}

// EnablePec authorizes PEC for the whole observing session. Early authorization
// requires only a connection, a known device identity, basic safety (not in error,
// power), and an accepted model for the device (any pier side); the full activation
// eligibility (§7) is checked later, at automatic activation. It refuses while a
// supervised learning session is unfinished, and never overwrites an unresolved runtime.
func (m *Mount) EnablePec() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.RLock()
	learning := m.pec.State() == pec.StateLearning || m.pec.State() == pec.StatePaused
	m.mu.RUnlock()
	if learning {
		return invalidOperation("PEC enable refused: a supervised learning session is in progress")
	}
	el, err := m.pecEarlyAdmissionLocked()
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.pecRT.state == pecActWithdrawing || m.pecRT.state == pecActFaulted {
		m.mu.Unlock()
		return invalidOperation("PEC enable refused: activation unresolved")
	}
	if m.pecRT.authorized {
		// Idempotent: a repeated Enable never overwrites an existing authorized runtime
		// (which may be recovering, suspended or active with in-flight evidence).
		m.mu.Unlock()
		return nil
	}
	// Preserve the operator-selected session gain across (re)authorization.
	gain := m.pecRT.gain
	if gain <= 0 {
		gain = defaultPecGain
	}
	m.pecRunSeq++
	m.pecRT = pecRuntime{
		authorized: true,
		state:      pecActRecovering,
		gain:       gain,
		deviceID:   el.deviceID,
		bootID:     el.state.BootID,
		monoStart:  time.Now(),
	}
	m.mu.Unlock()
	return nil
}

// DisablePec revokes session authorization and withdraws the firmware using confirmed
// evidence, never assuming recovering/suspended implies the firmware is inactive. It is
// operable in every state, including withdrawing/faulted. It propagates errors.
func (m *Mount) DisablePec() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.revokePecLocal("operator disabled")
	return m.revokePecFirmware("operator disabled")
}

// SetPecGain sets the operator's compensation gain, applied at the next activation. A
// gain change invalidates a recovered result; zero gain explicitly disables
// compensation; a gain change is refused while compensation is active or withdrawal is
// unresolved. It is serialized under opMu with activation and withdrawal.
func (m *Mount) SetPecGain(g float64) error {
	if !isFinite(g) || g < 0 || g > 1 {
		return invalidValue("PEC gain out of range (0-1)")
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state == pecActActive || state == pecActWithdrawing || state == pecActFaulted {
		return invalidOperation("PEC gain change refused: activation unresolved")
	}
	if g == 0 {
		// Zero gain is explicit "disabled": store the zero gain under mu, then revoke
		// with a confirmed firmware withdrawal (never mark disabled on unconfirmed
		// firmware evidence).
		m.mu.Lock()
		m.pecRT.gain = 0
		m.mu.Unlock()
		m.revokePecLocal("zero gain")
		return m.revokePecFirmware("zero gain")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if g == m.pecRT.gain {
		return nil
	}
	m.pecRT.gain = g
	if m.pecRT.state == pecActRecovering {
		// A gain change invalidates the in-flight result and resets the de-duplication
		// counters so a discarded calculation is retried at the new gain.
		m.pecRT.result = nil
		m.pecRT.recovery = nil
		m.pecRT.recoveryCount = 0
		m.pecRT.lastRecoveryCount = 0
	}
	// A gain change during `suspended` does not change the state: the suspension's
	// finite-positioning completion check is preserved, only the gain is recorded.
	m.pecRunSeq++
	return nil
}

// PecRuntime returns the activation status for the UI. It is a read-only accessor;
// recovery completion and the circuit breaker are driven by the background supervisor,
// never by UI polling.
func (m *Mount) PecRuntime() PecRuntimeView {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pecRuntimeViewLocked()
}

// pecRuntimeViewLocked builds the UI view under the caller's lock.
func (m *Mount) pecRuntimeViewLocked() PecRuntimeView {
	rt := &m.pecRT
	v := PecRuntimeView{
		Authorized:       rt.authorized,
		State:            rt.state.String(),
		Gain:             rt.gain,
		WithdrawalReason: rt.withdrawalReason,
		RecoveryObs:      len(rt.recovery),
		FirmwareActive:   "unknown",
	}
	if rt.firmwareActive != nil {
		if *rt.firmwareActive {
			v.FirmwareActive = "active"
		} else {
			v.FirmwareActive = "inactive"
		}
	}
	if len(rt.recovery) >= 2 {
		v.RecoverySpanSec = float64(rt.recovery[len(rt.recovery)-1].ElapsedMs-rt.recovery[0].ElapsedMs) / 1000.0
	}
	if rt.result != nil {
		v.PhaseConfidence = rt.result.Confidence
		v.Improvement = rt.result.Improvement
		for _, r := range rt.result.Reasons {
			if v.Error == "" {
				v.Error = r
			}
		}
	}
	return v
}

// pecEarlyAdmissionLocked checks the early-authorization prerequisites (a connection, a
// known identity, basic safety, and an accepted model for the device) and returns a
// fresh STATE. The full eligibility is checked separately, at activation.
func (m *Mount) pecEarlyAdmissionLocked() (pecEligible, error) {
	cap := m.captureSession()
	if cap.c == nil {
		return pecEligible{}, errNotConnected
	}
	if cap.caps == nil || cap.caps.DeviceID == "" {
		return pecEligible{}, invalidOperation("PEC refused: mount identity unavailable")
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return pecEligible{}, err
	}
	if s.State == "error" {
		return pecEligible{}, invalidOperation("PEC refused: mount is in error state")
	}
	if !s.Power {
		return pecEligible{}, invalidOperation("PEC refused: power lost")
	}
	m.mu.RLock()
	bySide := m.pecAccepted[cap.caps.DeviceID]
	m.mu.RUnlock()
	if len(bySide) == 0 {
		return pecEligible{}, invalidOperation("PEC refused: no accepted model for device " + cap.caps.DeviceID)
	}
	return pecEligible{cap: cap.c, deviceID: cap.caps.DeviceID, state: s}, nil
}

// pecEligibilityLocked reads the full activation admission prerequisites and a fresh
// STATE under opMu, rejecting an identity without an accepted model for the current
// pier side or an ineligible mount. Compensation is never applied until this passes.
func (m *Mount) pecEligibilityLocked() (pecEligible, error) {
	cap := m.captureSession()
	if cap.c == nil {
		return pecEligible{}, errNotConnected
	}
	if cap.caps == nil || cap.caps.DeviceID == "" {
		return pecEligible{}, invalidOperation("PEC refused: mount identity unavailable")
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		return pecEligible{}, err
	}
	if s.PecActive {
		return pecEligible{}, invalidOperation("PEC refused: firmware PEC already active")
	}
	pier := pierSideLabel(sideOfPier(s, cap.meridianFlip))
	if pier != "east" && pier != "west" {
		return pecEligible{}, invalidOperation("PEC refused: pier side unknown")
	}

	m.mu.RLock()
	bySide := m.pecAccepted[cap.caps.DeviceID]
	var model *pec.AcceptedModel
	if bySide != nil {
		if a, ok := bySide[pier]; ok {
			cp := a
			model = &cp
		}
	}
	m.mu.RUnlock()
	if model == nil {
		return pecEligible{}, invalidOperation("PEC refused: no accepted model for device " + cap.caps.DeviceID + " pier " + pier)
	}

	if s.State == "error" {
		return pecEligible{}, invalidOperation("PEC refused: mount is in error state")
	}
	if !s.Power {
		return pecEligible{}, invalidOperation("PEC refused: power lost")
	}
	if s.PositionUncertain {
		return pecEligible{}, invalidOperation("PEC refused: position uncertain")
	}
	if !s.TrackingMaintained {
		return pecEligible{}, invalidOperation("PEC refused: tracking not maintained")
	}
	if s.ActiveConfig != "fine" || s.SelectedPolicy != "fine" {
		return pecEligible{}, invalidOperation("PEC refused: not in Fine tracking")
	}
	m.mu.RLock()
	sidereal := m.selectedTrackingRate == 0
	m.mu.RUnlock()
	if !sidereal {
		return pecEligible{}, invalidOperation("PEC refused: not sidereal tracking")
	}
	if slewingState(s) {
		return pecEligible{}, invalidOperation("PEC refused: mount is moving")
	}
	if s.PulseGuideRaActive || s.PulseGuideDecActive {
		return pecEligible{}, invalidOperation("PEC refused: guide pulse in progress")
	}
	return pecEligible{cap: cap.c, deviceID: cap.caps.DeviceID, pierSide: pier, model: model, state: s}, nil
}

// selectPecModel binds the accepted model for the current pier side (nil when none).
func (m *Mount) selectPecModel(deviceID, pierSide string) *pec.AcceptedModel {
	m.mu.RLock()
	defer m.mu.RUnlock()
	bySide := m.pecAccepted[deviceID]
	if bySide == nil {
		return nil
	}
	if a, ok := bySide[pierSide]; ok {
		cp := a
		return &cp
	}
	return nil
}

// pecActivate transitions to active, recording the applied gain and the confirmed
// firmware-active evidence, and (re)initializes the silence timer. The circuit-breaker
// baseline (from the PEC-disabled recovery) is preserved.
func (m *Mount) pecActivate(gain float64, firmwareActive bool) {
	m.mu.Lock()
	m.pecRT.state = pecActActive
	m.pecRT.gain = gain
	m.pecRT.monitor = nil
	m.pecRT.recovery = nil
	m.pecRT.recoveryCount = 0
	m.pecRT.lastRecoveryCount = 0
	// result is retained so the validated phase confidence/improvement stay visible
	// in the UI while compensation is active.
	m.pecRT.withdrawalReason = ""
	m.pecRT.lastPulseAt = time.Now()
	fa := firmwareActive
	m.pecRT.firmwareActive = &fa
	m.pecRunSeq++
	m.mu.Unlock()
	log.Printf("Mount: PEC active (gain %.2f)", gain)
}

// pecUnresolved transitions to withdrawing with an unresolved outcome (a lost ACK or an
// unconfirmed STATE); the supervisor keeps reconciling until it is established.
func (m *Mount) pecUnresolved(reason string) {
	m.mu.Lock()
	m.pecRT.authorized = false
	m.pecRT.state = pecActWithdrawing
	m.pecRT.withdrawalReason = reason
	m.pecRT.firmwareActive = nil
	m.pecRT.lastWithdrawAttempt = time.Now()
	m.mu.Unlock()
}

// startPecSupervisor starts the bounded gateway-owned background supervisor. It is
// independent of UI polling.
func (m *Mount) startPecSupervisor() {
	go func() {
		t := time.NewTicker(pecSuperviseInterval)
		defer t.Stop()
		for range t.C {
			m.pecSupervise()
		}
	}()
}

// pecSupervise is one supervisor tick.
func (m *Mount) pecSupervise() {
	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	switch state {
	case pecActRecovering:
		m.reconcileAuthorized()
		m.bindPecModel()
		m.maybeCompleteRecovery()
	case pecActSuspended:
		m.reconcileAuthorized()
		m.maybeResumeSuspended()
	case pecActActive:
		m.reconcileActive()
	case pecActWithdrawing, pecActFaulted:
		m.reconcileUnresolved()
	}
}

// reconcileAuthorized supervises an authorized-but-not-active runtime (recovering or
// suspended) for safety and firmware-compensation failures: a communication failure, a
// reboot, an ERROR state, power loss, or an unexpected firmware PEC activation revokes
// authorization. Temporary lack of tracking, a missing pier-side model and insufficient
// observations remain recoverable and are not revoked. Reuses the same opMu/fresh-STATE
// mechanism as reconcileActive; it is not a new task.
func (m *Mount) reconcileAuthorized() {
	m.mu.RLock()
	if m.pecRT.state != pecActRecovering && m.pecRT.state != pecActSuspended {
		m.mu.RUnlock()
		return
	}
	bootID := m.pecRT.bootID
	gen := m.pecRunSeq
	m.mu.RUnlock()

	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.RLock()
	if m.pecRT.state != pecActRecovering && m.pecRT.state != pecActSuspended {
		m.mu.RUnlock()
		return
	}
	if m.pecRT.bootID != bootID || m.pecRunSeq != gen {
		m.mu.RUnlock()
		return // superseded
	}
	m.mu.RUnlock()

	cap := m.captureSession()
	if cap.c == nil {
		return
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		// A communication failure invalidates any previously stored evidence.
		m.mu.Lock()
		m.pecRT.firmwareActive = nil
		m.mu.Unlock()
		m.revokePec("communication failure during supervision")
		return
	}
	if s.BootID != bootID {
		m.revokePec("firmware restarted")
		return
	}
	if s.State == "error" {
		m.revokePec("firmware fault")
		return
	}
	if !s.Power {
		m.revokePec("power lost")
		return
	}
	if s.PositionUncertain {
		m.revokePec("position uncertain")
		return
	}
	if s.PecActive {
		// Update the stored evidence from the fresh STATE before revoking, so the
		// withdrawal is never skipped on stale inactive evidence.
		m.mu.Lock()
		fa := true
		m.pecRT.firmwareActive = &fa
		m.mu.Unlock()
		m.revokePec("firmware PEC active unexpectedly")
		return
	}
}

// maybeCompleteRecovery completes an in-progress recovery when new observations have
// accumulated, running RecoverPhase outside the mount lock. A sufficient result is
// auto-activated (re-checking authorization and generation under opMu); an
// insufficient result keeps waiting (never activates). The result is stored only if the
// recovery is still current.
func (m *Mount) maybeCompleteRecovery() {
	m.mu.Lock()
	if m.pecRT.state != pecActRecovering || m.pecRT.model == nil ||
		m.pecRT.recoveryCount <= m.pecRT.lastRecoveryCount ||
		len(m.pecRT.recovery) < pecRecoveryMinObs {
		m.mu.Unlock()
		return
	}
	m.pecRT.lastRecoveryCount = m.pecRT.recoveryCount
	snapshot := append([]pec.Observation(nil), m.pecRT.recovery...)
	model := *m.pecRT.model
	deviceID := m.pecRT.deviceID
	gen := m.pecRunSeq // the authoritative runtime generation
	gain := m.pecRT.gain
	m.mu.Unlock()

	r := pec.RecoverPhase(model, snapshot, deviceID, pec.PhaseOptions{InitialGain: gain})

	m.mu.Lock()
	if m.pecRT.state != pecActRecovering || m.pecRunSeq != gen {
		m.mu.Unlock()
		return // superseded by a cancellation, restart, gain change or lifecycle change
	}
	m.pecRT.result = &r // publish reasons even when unsuccessful
	if r.Sufficient() {
		m.pecRT.baseline = effortOf(snapshot)
	}
	m.mu.Unlock()

	if r.Sufficient() {
		m.activatePec()
	}
}

// activatePec auto-activates from a sufficient recovered phase, re-checking
// authorization, generation, identity, model, gain and full eligibility under opMu
// immediately before PEC_CONFIG/PEC_ENABLE. A command failure faults (never auto-rearms).
func (m *Mount) activatePec() {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	el, err := m.pecEligibilityLocked()
	if err != nil {
		return // not yet eligible: keep waiting (recovering)
	}

	m.mu.RLock()
	authorized := m.pecRT.authorized
	state := m.pecRT.state
	result := m.pecRT.result
	deviceID := m.pecRT.deviceID
	pierSide := m.pecRT.pierSide
	bootID := m.pecRT.bootID
	m.mu.RUnlock()

	if !authorized || state != pecActRecovering || result == nil || !result.Sufficient() {
		return
	}
	if el.deviceID != deviceID || el.pierSide != pierSide || el.state.BootID != bootID {
		return // stale: side or boot changed
	}
	effectiveGain := result.Gain
	if effectiveGain <= 0 {
		return // zero gain disables compensation
	}

	comps := make([]mountproto.PecComponent, len(result.Components))
	for i, c := range result.Components {
		comps[i] = mountproto.PecComponent{AmplitudeArcsec: c.AmplitudeArcsec, PeriodDeg: c.PeriodDeg, PhaseRad: c.PhaseRad}
	}

	if err := el.cap.PecConfig(effectiveGain, comps); err != nil {
		m.onSessionError(el.cap, err)
		m.pecFault("PEC_CONFIG failed")
		return
	}
	m.invalidateState(el.cap)
	if err := el.cap.PecEnable(true); err != nil {
		m.onSessionError(el.cap, err)
		if s, serr := m.loadStateLocked(el.cap); serr == nil && s.PecActive {
			m.pecActivate(effectiveGain, true)
			return
		}
		m.pecUnresolved("PEC_ENABLE 1 failed")
		return
	}
	m.invalidateState(el.cap)

	s, err := m.loadStateLocked(el.cap)
	if err != nil || !s.PecActive {
		m.pecUnresolved("PEC enable not confirmed by firmware STATE")
		return
	}
	m.pecActivate(effectiveGain, true)
}

// maybeResumeSuspended re-enters recovery from a suspension once the suspension's
// finite positioning completed cleanly (D33) and the mount is eligible again. It never
// resumes after a limit/fault/stopped termination, a firmware restart, a superseded or
// missing operation identity, and it re-selects the accepted model for the current side.
func (m *Mount) maybeResumeSuspended() {
	m.mu.RLock()
	if m.pecRT.state != pecActSuspended || !m.pecRT.authorized {
		m.mu.RUnlock()
		return
	}
	m.mu.RUnlock()

	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.RLock()
	if m.pecRT.state != pecActSuspended || !m.pecRT.authorized {
		m.mu.RUnlock()
		return
	}
	bootID := m.pecRT.bootID
	deviceID := m.pecRT.deviceID
	opID := m.pecRT.opID
	awaitingSlew := m.pecRT.awaitingSlew
	gen := m.pecRunSeq
	m.mu.RUnlock()

	// An ordinary tracking-pause suspension (not awaiting a slew) resumes only via the
	// clean tracking-on hook, never here. A missing/zero slew operation id is never a
	// completion and is never mistaken for an ordinary tracking pause.
	if !awaitingSlew || opID == 0 {
		return
	}

	cap := m.captureSession()
	if cap.c == nil {
		return
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		m.mu.Lock()
		m.pecRT.firmwareActive = nil // communication failed; clear evidence
		m.mu.Unlock()
		return
	}

	// D33 contract: never resume after an abnormal termination or a firmware restart.
	if s.BootID != bootID {
		m.revokePec("firmware restarted during suspension")
		return
	}
	switch s.TerminationReason {
	case "stopped", "limit", "fault":
		m.revokePec("slew terminated: " + s.TerminationReason)
		return
	}
	// Match the admitted principal operation identity; a superseded (or missing)
	// operation is never a completion, and a missing/zero id is never a success.
	if s.OperationID != opID {
		return
	}
	// The finite positioning must actually have completed. A clean completion leaves
	// termination NONE for SLEW_AND_TRACK (tracking established) or COMPLETED for
	// SLEW_TO (at REST); both are non-abnormal and are gated on maintained tracking
	// below, so a completed SLEW_TO waits for the subsequent TRACKING.
	if !s.PositioningCompleted {
		return
	}
	if !s.TrackingMaintained {
		return // SLEW_TO completed to REST: wait for the tracking-on hook
	}

	pier := pierSideLabel(sideOfPier(s, cap.meridianFlip))
	model := m.selectPecModel(deviceID, pier)
	if model == nil {
		// Remain uncompensated and expose the reason; never use the opposite side.
		m.mu.Lock()
		if m.pecRT.state == pecActSuspended && m.pecRunSeq == gen {
			m.pecRT.withdrawalReason = "no accepted model for pier side " + pier
		}
		m.mu.Unlock()
		return
	}

	m.mu.Lock()
	if m.pecRT.state != pecActSuspended || m.pecRunSeq != gen {
		m.mu.Unlock()
		return
	}
	m.pecRT.state = pecActRecovering
	m.pecRT.model = model
	m.pecRT.pierSide = pier
	m.pecRT.deviceID = deviceID
	m.pecRT.recovery = nil
	m.pecRT.recoveryCount = 0
	m.pecRT.lastRecoveryCount = 0
	m.pecRT.result = nil
	m.pecRT.opID = 0
	m.pecRT.withdrawalReason = ""
	m.mu.Unlock()
}

// suspendPecSlew suspends compensation for an admitted slew, capturing the slew's
// operation_id for D33 completion tracking. It clears the phase and recovery evidence.
// Caller holds opMu. bootID is the bound device boot (re-checked on resume).
func (m *Mount) suspendPecSlew(reason string, opID uint32) {
	m.mu.Lock()
	if m.pecRT.state != pecActRecovering && m.pecRT.state != pecActActive && m.pecRT.state != pecActSuspended {
		m.mu.Unlock()
		return
	}
	m.pecRT.state = pecActSuspended
	m.pecRT.result = nil
	m.pecRT.recovery = nil
	m.pecRT.recoveryCount = 0
	m.pecRT.lastRecoveryCount = 0
	m.pecRT.opID = opID
	m.pecRT.awaitingSlew = true
	m.pecRT.withdrawalReason = reason
	// The slew's motion admission may have withdrawn PEC: keep the confirmed-inactive
	// evidence only if it is already known; otherwise the firmware state is unknown.
	if m.pecRT.firmwareActive == nil || *m.pecRT.firmwareActive {
		m.pecRT.firmwareActive = nil
	}
	m.pecRunSeq++
	m.mu.Unlock()
}

// suspendPec suspends compensation for a recoverable reason other than a slew (an
// ordinary tracking pause). It clears phase and recovery evidence and keeps the
// authorization. Caller holds opMu.
func (m *Mount) suspendPec(reason string) {
	m.mu.Lock()
	if m.pecRT.state != pecActRecovering && m.pecRT.state != pecActActive && m.pecRT.state != pecActSuspended {
		m.mu.Unlock()
		return
	}
	m.pecRT.state = pecActSuspended
	m.pecRT.result = nil
	m.pecRT.recovery = nil
	m.pecRT.recoveryCount = 0
	m.pecRT.lastRecoveryCount = 0
	m.pecRT.opID = 0
	m.pecRT.awaitingSlew = false
	m.pecRT.withdrawalReason = reason
	if m.pecRT.firmwareActive == nil || *m.pecRT.firmwareActive {
		m.pecRT.firmwareActive = nil
	}
	m.pecRunSeq++
	m.mu.Unlock()
}

// revokePecLocal clears authorization and invalidates the recovery generation without
// any firmware communication (safe before an emergency STOP). It always keeps the
// compensation state unresolved (withdrawing): only a fresh STATE (in revokePecFirmware)
// can confirm inactivity — cached firmwareActive evidence may be stale and must never
// skip the withdrawal. Caller holds opMu.
func (m *Mount) revokePecLocal(reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.pecRT.authorized && m.pecRT.state == pecActDisabled {
		return // already revoked
	}
	m.pecRT.authorized = false
	m.pecRT.result = nil
	m.pecRT.recovery = nil
	m.pecRT.recoveryCount = 0
	m.pecRT.lastRecoveryCount = 0
	m.pecRT.monitor = nil
	m.pecRT.opID = 0
	m.pecRT.awaitingSlew = false
	m.pecRT.withdrawalReason = reason
	m.pecRT.state = pecActWithdrawing
	m.pecRT.firmwareActive = nil
	m.pecRT.lastWithdrawAttempt = time.Now()
	m.pecRunSeq++
}

// revokePecFirmware performs the firmware withdrawal after the motion command, using a
// fresh STATE for confirmed evidence. Caller holds opMu. A communication failure keeps
// the withdrawal unresolved for reconciliation (never a confirmed-idle transition).
func (m *Mount) revokePecFirmware(reason string) error {
	m.mu.RLock()
	if m.pecRT.state == pecActDisabled {
		m.mu.RUnlock()
		return nil // already confirmed disabled
	}
	m.mu.RUnlock()
	cap := m.captureSession()
	if cap.c == nil {
		m.mu.Lock()
		m.markPecDisabledLocked(reason)
		m.pecRT.firmwareActive = nil
		m.mu.Unlock()
		return nil
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		m.mu.Lock()
		m.pecRT.authorized = false
		m.pecRT.state = pecActWithdrawing
		m.pecRT.withdrawalReason = reason
		m.pecRT.lastWithdrawAttempt = time.Now()
		m.pecRT.firmwareActive = nil
		m.mu.Unlock()
		return err
	}
	if s.PecActive {
		return m.pecWithdrawLocked(reason)
	}
	m.mu.Lock()
	m.markPecDisabledLocked(reason)
	fa := false
	m.pecRT.firmwareActive = &fa
	m.pecRunSeq++
	m.mu.Unlock()
	return nil
}

// revokePec revokes session authorization for a safety or fault reason: it clears the
// local authorization immediately, then withdraws the firmware using confirmed evidence.
// Caller holds opMu.
func (m *Mount) revokePec(reason string) {
	m.revokePecLocal(reason)
	_ = m.revokePecFirmware(reason)
}

// pecWithdrawBeforeMotionLocked best-effort withdraws PEC (PEC_ENABLE 0) before an
// ordinary slew is admitted. Caller holds opMu. If the withdrawal cannot be confirmed it
// marks firmware compensation unknown (never confirmed inactive) and lets the firmware's
// motion admission terminate PEC; the supervisor reconciles the outcome later.
func (m *Mount) pecWithdrawBeforeMotionLocked() {
	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActActive {
		return // not compensating; nothing to withdraw
	}
	cap := m.captureSession()
	if cap.c == nil {
		return
	}
	if err := cap.c.PecEnable(false); err != nil {
		m.onSessionError(cap.c, err)
		return
	}
	m.invalidateState(cap.c)
	if s, serr := m.loadStateLocked(cap.c); serr == nil && !s.PecActive {
		fa := false
		m.mu.Lock()
		m.pecRT.firmwareActive = &fa
		m.mu.Unlock()
	} else {
		m.mu.Lock()
		m.pecRT.firmwareActive = nil
		m.mu.Unlock()
	}
}

// resumePecFromTrackingLocked re-enters recovery when a clean TRACKING (re)establishment
// occurs while suspended. preTracking is the fresh STATE read before the TRACKING command
// was admitted, so the suspended slew's completion evidence (operation_id,
// positioning_completed, termination_reason) is verified before TRACKING replaces the
// principal operation identity. An ordinary tracking-pause suspension (not awaiting a
// slew) resumes directly; a slew suspension resumes only on verified clean completion. It
// re-selects the current-side model and never uses the opposite side. Caller holds opMu.
func (m *Mount) resumePecFromTrackingLocked(preTracking *mountproto.StateResponse) {
	m.mu.RLock()
	if m.pecRT.state != pecActSuspended || !m.pecRT.authorized {
		m.mu.RUnlock()
		return
	}
	deviceID := m.pecRT.deviceID
	bootID := m.pecRT.bootID
	opID := m.pecRT.opID
	awaitingSlew := m.pecRT.awaitingSlew
	m.mu.RUnlock()

	if preTracking.BootID != bootID {
		m.revokePec("firmware restarted during suspension")
		return
	}
	if awaitingSlew {
		// Verify the suspended slew's completion from the pre-TRACKING evidence before
		// TRACKING replaces it. An abnormal termination revokes; a superseded or missing
		// operation identity, or an incomplete positioning, never resumes.
		switch preTracking.TerminationReason {
		case "stopped", "limit", "fault":
			m.revokePec("slew terminated: " + preTracking.TerminationReason)
			return
		}
		if opID == 0 || preTracking.OperationID != opID || !preTracking.PositioningCompleted {
			return
		}
	}
	// A missing/zero slew operation id is never interpreted as an ordinary tracking
	// pause; it is handled above (a slew suspension with an unobserved operation never
	// resumes).

	cap := m.captureSession()
	if cap.c == nil {
		return
	}
	pier := pierSideLabel(sideOfPier(preTracking, cap.meridianFlip))
	model := m.selectPecModel(deviceID, pier)

	m.mu.Lock()
	if m.pecRT.state != pecActSuspended {
		m.mu.Unlock()
		return
	}
	m.pecRT.state = pecActRecovering
	m.pecRT.pierSide = pier
	if model == nil {
		m.pecRT.model = nil
		m.pecRT.withdrawalReason = "no accepted model for pier side " + pier
	} else {
		m.pecRT.model = model
		m.pecRT.withdrawalReason = ""
		m.pecRT.monoStart = time.Now()
	}
	m.pecRT.recovery = nil
	m.pecRT.recoveryCount = 0
	m.pecRT.lastRecoveryCount = 0
	m.pecRT.result = nil
	m.pecRT.opID = 0
	m.pecRT.awaitingSlew = false
	m.mu.Unlock()
}

// bindPecModel binds the accepted model for the current pier side at the start of a
// recovery, when early authorization left it unbound. It is idempotent and never uses
// the opposite side.
func (m *Mount) bindPecModel() {
	m.mu.RLock()
	if m.pecRT.state != pecActRecovering || m.pecRT.model != nil {
		m.mu.RUnlock()
		return
	}
	deviceID := m.pecRT.deviceID
	bootID := m.pecRT.bootID
	gen := m.pecRunSeq
	m.mu.RUnlock()

	m.opMu.Lock()
	defer m.opMu.Unlock()
	// Re-check state, boot identity and generation immediately after acquiring opMu,
	// before any communication or revocation, so a stale bind cannot act on a
	// superseded runtime.
	m.mu.RLock()
	if m.pecRT.state != pecActRecovering || m.pecRT.model != nil ||
		m.pecRT.bootID != bootID || m.pecRunSeq != gen {
		m.mu.RUnlock()
		return
	}
	m.mu.RUnlock()

	cap := m.captureSession()
	if cap.c == nil {
		return
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		m.mu.Lock()
		m.pecRT.firmwareActive = nil
		m.mu.Unlock()
		return
	}
	if s.BootID != bootID {
		m.revokePec("firmware restarted")
		return
	}
	if s.PecActive {
		// The firmware is unexpectedly compensating before activation: revoke.
		m.revokePec("firmware PEC active during recovery")
		return
	}
	pier := pierSideLabel(sideOfPier(s, cap.meridianFlip))
	model := m.selectPecModel(deviceID, pier)

	m.mu.Lock()
	// Re-check the generation so a stale bind cannot commit after a cancellation or a
	// new authorization.
	if m.pecRT.state != pecActRecovering || m.pecRT.model != nil || m.pecRunSeq != gen {
		m.mu.Unlock()
		return
	}
	m.pecRT.pierSide = pier
	if model == nil {
		m.pecRT.withdrawalReason = "no accepted model for pier side " + pier
	} else {
		m.pecRT.model = model
		m.pecRT.withdrawalReason = ""
		m.pecRT.monoStart = time.Now()
	}
	m.mu.Unlock()
}

// reconcileActive supervises an active runtime under opMu: it detects prolonged silence
// and withdraws, and otherwise reconciles the firmware state from a fresh STATE read,
// revoking on safety failures (communication fault, reboot, ERROR, power loss, loss of
// reference) and clearing confirmed evidence when communication fails.
func (m *Mount) reconcileActive() {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	if m.pecRT.state != pecActActive {
		m.mu.RUnlock()
		return
	}
	silent := !m.pecRT.lastPulseAt.IsZero() &&
		time.Since(m.pecRT.lastPulseAt).Seconds() > pecMaxSilenceSec
	bootID := m.pecRT.bootID
	m.mu.RUnlock()

	if silent {
		m.pecWithdrawLocked("prolonged absence of guiding evidence")
		return
	}

	cap := m.captureSession()
	if cap.c == nil {
		m.mu.Lock()
		m.pecRT.firmwareActive = nil // communication failed; clear evidence
		m.mu.Unlock()
		return
	}
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		m.mu.Lock()
		m.pecRT.firmwareActive = nil // communication failed; invalidate previous evidence
		m.mu.Unlock()
		m.revokePec("communication failure during supervision")
		return
	}

	// Safety checks that revoke (revokePec takes mu, so these run without holding mu).
	if s.BootID != bootID {
		m.revokePec("firmware restarted")
		return
	}
	if s.State == "error" {
		m.revokePec("firmware fault")
		return
	}
	if !s.Power {
		m.revokePec("power lost")
		return
	}
	if s.PositionUncertain {
		m.revokePec("position uncertain")
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pecRT.state != pecActActive {
		return
	}
	if !s.PecActive {
		fa := false
		m.pecRT.firmwareActive = &fa
		m.markPecDisabledLocked("firmware deactivated PEC")
		log.Printf("WARN Mount: PEC firmware deactivated unexpectedly")
		return
	}
	fa := true
	m.pecRT.firmwareActive = &fa
}

// reconcileUnresolved retries an unresolved withdrawal (withdrawing/faulted) at a
// bounded interval, under opMu and with a fresh STATE read (never cached). If the
// connection remains usable but STATE cannot be read, it still attempts PEC_ENABLE 0.
// The retry timestamp advances even when communication fails, and a stale result is
// never applied to a newer runtime.
func (m *Mount) reconcileUnresolved() {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	state := m.pecRT.state
	due := time.Since(m.pecRT.lastWithdrawAttempt) >= pecWithdrawRetryInterval
	reason := m.pecRT.withdrawalReason
	m.mu.RUnlock()

	if state != pecActWithdrawing && state != pecActFaulted {
		return
	}
	if !due {
		return
	}
	m.mu.Lock()
	m.pecRT.lastWithdrawAttempt = time.Now()
	m.mu.Unlock()

	// pecWithdrawLocked re-reads fresh STATE and re-sends PEC_ENABLE 0; a failed or
	// still-active confirmation keeps the runtime unresolved for the next retry.
	_ = m.pecWithdrawLocked(reason)
}

// pecFeedRuntime feeds an accepted RA pulse to the runtime: it accumulates the rolling
// recovery window while recovering, and updates the circuit-breaker window while
// active. firmwarePecActive is the pre-pulse STATE pec_active evidence, used to exclude
// compensated observations from recovery. It returns a non-empty reason when the
// circuit breaker must trip.
func (m *Mount) pecFeedRuntime(o pec.Observation, firmwarePecActive bool) string {
	if !o.Tracking || o.Uncertain {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rt := &m.pecRT
	switch rt.state {
	case pecActRecovering:
		if firmwarePecActive || rt.model == nil {
			return "" // compensated, or not yet bound: never feed the recovery buffer
		}
		o.ElapsedMs = time.Since(rt.monoStart).Milliseconds()
		rt.recovery = append(rt.recovery, o)
		if len(rt.recovery) > pecMaxRecoveryObs {
			// Bounded rolling window: drop the oldest half, preserving order and
			// continuity, so new evidence still triggers a fresh attempt.
			drop := len(rt.recovery) - pecMaxRecoveryObs
			if drop < len(rt.recovery) {
				rt.recovery = append([]pec.Observation(nil), rt.recovery[drop:]...)
			}
		}
		rt.recoveryCount++
		return ""
	case pecActActive:
		disp := math.Abs(o.VelocityDps) * float64(o.DurationMs) / 1000.0 * 3600.0
		rt.monitor = append(rt.monitor, pecEffortSample{at: time.Now(), absDisp: disp})
		rt.lastPulseAt = time.Now()
		return m.pecTripReasonLocked()
	default:
		return ""
	}
}

// pecTripReasonLocked detects a sustained degradation over the monitor window. Caller
// holds mu.
func (m *Mount) pecTripReasonLocked() string {
	rt := &m.pecRT
	cutoff := rt.lastPulseAt.Add(-pecMonitorWindowSec * time.Second)
	start := 0
	for start < len(rt.monitor) && rt.monitor[start].at.Before(cutoff) {
		start++
	}
	rt.monitor = rt.monitor[start:]
	if len(rt.monitor) < pecMinWindowPulses || rt.baseline <= 0 {
		return ""
	}
	span := rt.lastPulseAt.Sub(rt.monitor[0].at).Seconds()
	if span <= 0 || span < pecMonitorWindowSec*pecMinCoverageFrac {
		return ""
	}
	var total float64
	for _, s := range rt.monitor {
		total += s.absDisp
	}
	effort := total / span
	if effort >= pecDegradationFactor*rt.baseline {
		return fmt.Sprintf("correction effort %.2f″/s ≥ %.0f× baseline %.2f″/s", effort, pecDegradationFactor, rt.baseline)
	}
	return ""
}

// pecWithdrawLocked issues PEC_ENABLE 0, confirms deactivation through STATE, and
// records the reason. Caller holds opMu. It is a no-op when PEC is not active,
// withdrawing or faulted; it propagates the outcome as an error.
func (m *Mount) pecWithdrawLocked(reason string) error {
	m.mu.Lock()
	if m.pecRT.state != pecActActive && m.pecRT.state != pecActWithdrawing && m.pecRT.state != pecActFaulted {
		m.mu.Unlock()
		return nil
	}
	m.pecRT.authorized = false
	m.pecRT.state = pecActWithdrawing
	m.pecRT.withdrawalReason = reason
	m.pecRT.lastWithdrawAttempt = time.Now()
	m.mu.Unlock()

	cap := m.captureSession()
	if cap.c == nil {
		m.mu.Lock()
		m.markPecDisabledLocked(reason)
		m.pecRT.firmwareActive = nil
		m.mu.Unlock()
		return nil
	}
	if err := cap.c.PecEnable(false); err != nil {
		m.onSessionError(cap.c, err)
		m.pecFault("PEC_ENABLE 0 failed")
		return err
	}
	m.invalidateState(cap.c)
	s, err := m.loadStateLocked(cap.c)
	if err != nil {
		// Withdrawal confirmation failed: the outcome is unknown, never a confirmed
		// disable. Keep supervision; the next reconciliation establishes it.
		m.mu.Lock()
		m.pecRT.state = pecActWithdrawing
		m.pecRT.firmwareActive = nil
		m.mu.Unlock()
		return err
	}
	if s.PecActive {
		m.pecFault("PEC disable not confirmed by firmware STATE")
		return fmt.Errorf("PEC disable not confirmed by firmware STATE")
	}
	m.mu.Lock()
	m.markPecDisabledLocked(reason)
	fa := false
	m.pecRT.firmwareActive = &fa
	m.pecRunSeq++
	m.mu.Unlock()
	log.Printf("WARN Mount: PEC withdrawn: %s", reason)
	return nil
}

// pecFault transitions the runtime to faulted with a reason (a failed command). It
// revokes authorization and never auto-rearms.
func (m *Mount) pecFault(reason string) {
	m.mu.Lock()
	m.pecRT.authorized = false
	m.pecRT.state = pecActFaulted
	m.pecRT.withdrawalReason = reason
	m.pecRT.firmwareActive = nil
	m.pecRT.lastWithdrawAttempt = time.Now()
	m.mu.Unlock()
	log.Printf("WARN Mount: PEC fault: %s", reason)
}

// markPecDisabledLocked returns the runtime to disabled (not authorized), clearing the
// transient state. Caller holds mu.
func (m *Mount) markPecDisabledLocked(reason string) {
	m.pecRT.authorized = false
	m.pecRT.state = pecActDisabled
	m.pecRT.result = nil
	m.pecRT.recovery = nil
	m.pecRT.recoveryCount = 0
	m.pecRT.lastRecoveryCount = 0
	m.pecRT.monitor = nil
	m.pecRT.opID = 0
	m.pecRT.awaitingSlew = false
	m.pecRT.withdrawalReason = reason
}

// pecCompensating reports whether the firmware may currently be applying PEC, so the
// learning capture can avoid collecting compensated observations: during active,
// withdrawing (unresolved) and faulted states, or when the firmware is confirmed active.
func (m *Mount) pecCompensating() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rt := &m.pecRT
	switch rt.state {
	case pecActActive, pecActWithdrawing, pecActFaulted:
		return true
	}
	return rt.firmwareActive != nil && *rt.firmwareActive
}

// pecAuthorized reports whether the session authorization is currently held. It is used
// for the mutual exclusion with supervised learning.
func (m *Mount) pecAuthorized() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pecRT.authorized
}

// effortOf computes the absolute correction effort (arcsec/s) of a pulse run.
func effortOf(obs []pec.Observation) float64 {
	if len(obs) < 2 {
		return 0
	}
	var total float64
	for _, o := range obs {
		total += math.Abs(o.VelocityDps) * float64(o.DurationMs) / 1000.0 * 3600.0
	}
	span := float64(obs[len(obs)-1].ElapsedMs-obs[0].ElapsedMs) / 1000.0
	if span <= 0 {
		return 0
	}
	return total / span
}
