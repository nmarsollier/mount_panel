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
// §4.7). PulseGuide correction effort is a proxy: it is neither measured guide-star
// RMS nor a cloud/star-loss detector, and missing commands are unavailable evidence,
// never proof of good guiding.
const (
	pecMonitorWindowSec     = 300.0 // baseline/monitor window (5 minutes)
	pecDegradationFactor    = 2.0   // trip when the monitor effort reaches 2× the baseline
	pecMinWindowPulses      = 10    // minimum pulses for a window to count as evidence
	pecMinCoverageFrac      = 0.5   // minimum elapsed-time coverage before "sustained" applies
	pecMaxSilenceSec        = 300.0 // prolonged no-evidence (5 minutes) withdraws
	pecRecoveryMinObs       = 100   // minimum observations before the recovery is attempted
	pecMaxRecoveryObs       = 10000 // bound the recovery buffer
	pecSuperviseInterval    = time.Second
	pecWithdrawRetryInterval = 5 * time.Second
)

// pecActState is the runtime activation state.
type pecActState uint8

const (
	pecActDisabled pecActState = iota
	pecActRecovering
	pecActValidated
	pecActActive
	pecActWithdrawing
	pecActFaulted
)

// defaultPecGain is the initial compensation gain before the operator selects one.
const defaultPecGain = 0.5

func (s pecActState) String() string {
	switch s {
	case pecActRecovering:
		return "recovering"
	case pecActValidated:
		return "validated"
	case pecActActive:
		return "active"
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

// pecRuntime is the activation state machine (guarded by mu).
type pecRuntime struct {
	state              pecActState
	gain               float64
	model              *pec.AcceptedModel // the selected accepted model (a copy)
	result             *pec.PhaseResult   // the last RecoverPhase result (nil until attempted)
	recovery           []pec.Observation
	lastRecoveryLen    int       // de-duplicates the recovery attempt
	monoStart          time.Time // recovery monotonic reference (ElapsedMs stamping)
	firmwareActive     *bool     // nil = unknown, true/false = confirmed from STATE
	baseline           float64   // circuit-breaker baseline effort (arcsec/s)
	monitor            []pecEffortSample
	lastPulseAt        time.Time // last pulse monotonic (silence + window)
	lastWithdrawAttempt time.Time // bounded withdrawal retry
	withdrawalReason   string
	deviceID           string
	pierSide           string
	bootID             uint32 // bound at recovery start
}

// PecRuntimeView is the Compensation and Safety UI snapshot.
type PecRuntimeView struct {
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

// StartPecRecovery begins collecting fresh RA observations for phase recovery. It
// binds the current connection, boot identity, device and pier side, selects the
// accepted model for that identity, and refuses when the admission prerequisites
// (PEC disabled, maintained sidereal Fine tracking, power, valid reference, no
// manual/finite motion) are not met. It never overwrites an active or unresolved
// runtime.
func (m *Mount) StartPecRecovery() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	el, err := m.pecEligibilityLocked()
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.pecRT.state == pecActActive || m.pecRT.state == pecActWithdrawing || m.pecRT.state == pecActFaulted {
		m.mu.Unlock()
		return invalidOperation("PEC recovery refused: activation unresolved")
	}
	m.pecRunSeq++
	m.pecRT = pecRuntime{
		state:     pecActRecovering,
		gain:      defaultPecGain,
		model:     el.model,
		deviceID:  el.deviceID,
		pierSide:  el.pierSide,
		bootID:    el.state.BootID,
		monoStart: time.Now(),
	}
	m.mu.Unlock()
	return nil
}

// EnablePec activates PEC after explicit operator authorization. It sends
// PEC_CONFIG with the recovered components and the exact gain RecoverPhase
// validated, then PEC_ENABLE 1, and confirms activation through STATE before
// entering active.
func (m *Mount) EnablePec() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	el, err := m.pecEligibilityLocked()
	if err != nil {
		return err
	}

	m.mu.RLock()
	state := m.pecRT.state
	result := m.pecRT.result
	model := m.pecRT.model
	deviceID := m.pecRT.deviceID
	pierSide := m.pecRT.pierSide
	bootID := m.pecRT.bootID
	m.mu.RUnlock()

	if state != pecActValidated || result == nil {
		return fmt.Errorf("PEC enable refused: no validated phase (state %s)", state)
	}
	if model == nil || el.deviceID != deviceID || el.pierSide != pierSide || el.state.BootID != bootID {
		return fmt.Errorf("PEC enable refused: validated phase is stale")
	}
	// Zero gain is explicit "disabled": nothing to activate.
	effectiveGain := result.Gain
	if effectiveGain <= 0 {
		return fmt.Errorf("PEC enable refused: zero gain disables compensation")
	}

	comps := make([]mountproto.PecComponent, len(result.Components))
	for i, c := range result.Components {
		comps[i] = mountproto.PecComponent{AmplitudeArcsec: c.AmplitudeArcsec, PeriodDeg: c.PeriodDeg, PhaseRad: c.PhaseRad}
	}

	if err := el.cap.PecConfig(effectiveGain, comps); err != nil {
		m.onSessionError(el.cap, err)
		m.pecFault("PEC_CONFIG failed")
		return err
	}
	m.invalidateState(el.cap)
	if err := el.cap.PecEnable(true); err != nil {
		m.onSessionError(el.cap, err)
		// Activation may have succeeded despite a lost ACK: attempt to confirm.
		if s, serr := m.loadStateLocked(el.cap); serr == nil && s.PecActive {
			m.pecActivate(effectiveGain, true)
			return nil
		}
		m.pecUnresolved("PEC_ENABLE 1 failed")
		return err
	}
	m.invalidateState(el.cap)

	s, err := m.loadStateLocked(el.cap)
	if err != nil || !s.PecActive {
		if err == nil {
			err = fmt.Errorf("PEC enable not confirmed by firmware STATE")
		}
		m.pecUnresolved("PEC enable not confirmed by firmware STATE")
		return err
	}
	m.pecActivate(effectiveGain, true)
	return nil
}

// DisablePec withdraws PEC deterministically. While recovering or validated it
// cancels without a firmware command (PEC was never activated); while active,
// withdrawing or faulted it sends PEC_ENABLE 0 and confirms. It propagates errors.
func (m *Mount) DisablePec() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	switch state {
	case pecActRecovering, pecActValidated:
		m.mu.Lock()
		m.markPecDisabledLocked("operator disabled")
		m.pecRunSeq++
		m.mu.Unlock()
		return nil
	case pecActActive, pecActWithdrawing, pecActFaulted:
		return m.pecWithdrawLocked("operator disabled")
	default:
		return nil
	}
}

// SetPecGain sets the operator's compensation gain, applied at the next enable. A
// gain change invalidates a validated result; zero gain explicitly disables
// compensation; a gain change is refused while compensation is active or withdrawal
// is unresolved. It is serialized under opMu with activation and withdrawal.
func (m *Mount) SetPecGain(g float64) error {
	if !isFinite(g) || g < 0 || g > 1 {
		return invalidValue("PEC gain out of range (0-1)")
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pecRT.state == pecActActive || m.pecRT.state == pecActWithdrawing || m.pecRT.state == pecActFaulted {
		return invalidOperation("PEC gain change refused: activation unresolved")
	}
	if g == m.pecRT.gain {
		return nil
	}
	m.pecRT.gain = g
	if g == 0 {
		m.markPecDisabledLocked("zero gain")
	} else if m.pecRT.state == pecActRecovering || m.pecRT.state == pecActValidated {
		// A gain change invalidates the in-flight or validated result, and resets the
		// de-duplication counter so a discarded calculation is retried at the new gain.
		m.pecRT.result = nil
		m.pecRT.state = pecActRecovering
		m.pecRT.lastRecoveryLen = 0
	}
	m.pecRunSeq++
	return nil
}

// PecRuntime returns the activation status for the UI. It is a read-only accessor;
// recovery completion and the circuit breaker are driven by the background
// supervisor, never by UI polling.
func (m *Mount) PecRuntime() PecRuntimeView {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pecRuntimeViewLocked()
}

// pecRuntimeViewLocked builds the UI view under the caller's lock.
func (m *Mount) pecRuntimeViewLocked() PecRuntimeView {
	rt := &m.pecRT
	v := PecRuntimeView{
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

// pecEligibilityLocked reads the admission prerequisites and a fresh STATE under
// opMu, rejecting an identity without an accepted model or an ineligible mount.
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

// pecActivate transitions to active, recording the applied gain and the confirmed
// firmware-active evidence, and (re)initializes the silence timer. The circuit-
// breaker baseline (from the PEC-disabled recovery) is preserved.
func (m *Mount) pecActivate(gain float64, firmwareActive bool) {
	m.mu.Lock()
	m.pecRT.state = pecActActive
	m.pecRT.gain = gain
	m.pecRT.monitor = nil
	m.pecRT.recovery = nil
	m.pecRT.withdrawalReason = ""
	m.pecRT.lastPulseAt = time.Now()
	fa := firmwareActive
	m.pecRT.firmwareActive = &fa
	m.pecRunSeq++
	m.mu.Unlock()
	log.Printf("Mount: PEC active (gain %.2f)", gain)
}

// pecUnresolved transitions to withdrawing with an unresolved outcome (a lost ACK or
// an unconfirmed STATE); the supervisor keeps reconciling until it is established.
func (m *Mount) pecUnresolved(reason string) {
	m.mu.Lock()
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
		m.maybeCompleteRecovery()
	case pecActActive:
		m.reconcileActive()
	case pecActWithdrawing, pecActFaulted:
		m.reconcileUnresolved()
	}
}

// maybeCompleteRecovery completes an in-progress recovery when new observations have
// accumulated, running RecoverPhase outside the mount lock. The result (including
// unsuccessful reasons) is stored only if the recovery is still current.
func (m *Mount) maybeCompleteRecovery() {
	m.mu.Lock()
	if m.pecRT.state != pecActRecovering || m.pecRT.model == nil ||
		len(m.pecRT.recovery) < pecRecoveryMinObs ||
		len(m.pecRT.recovery) <= m.pecRT.lastRecoveryLen {
		m.mu.Unlock()
		return
	}
	m.pecRT.lastRecoveryLen = len(m.pecRT.recovery)
	snapshot := append([]pec.Observation(nil), m.pecRT.recovery...)
	model := *m.pecRT.model
	deviceID := m.pecRT.deviceID
	gen := m.pecRunSeq // the authoritative runtime generation
	gain := m.pecRT.gain
	m.mu.Unlock()

	r := pec.RecoverPhase(model, snapshot, deviceID, pec.PhaseOptions{InitialGain: gain})

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pecRT.state != pecActRecovering || m.pecRunSeq != gen {
		return // superseded by a cancellation, restart, gain change or lifecycle change
	}
	m.pecRT.result = &r // publish reasons even when unsuccessful
	if r.Sufficient() {
		m.pecRT.state = pecActValidated
		m.pecRT.baseline = effortOf(snapshot)
		return
	}
	if len(snapshot) >= pecMaxRecoveryObs {
		// The buffer is exhausted without a successful recovery: an explicit
		// insufficient-evidence outcome rather than waiting indefinitely.
		m.pecRT.state = pecActFaulted
		m.pecRT.withdrawalReason = "recovery buffer exhausted: insufficient evidence"
		m.pecRT.firmwareActive = nil
	}
}

// reconcileActive supervises an active runtime under opMu: it detects prolonged
// silence and withdraws, and otherwise reconciles the firmware state from a fresh
// STATE read, clearing confirmed evidence when communication fails.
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
		m.pecRT.firmwareActive = nil // communication failed; clear evidence
		m.mu.Unlock()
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
	// Advance the retry timestamp even if the subsequent communication fails.
	m.mu.Lock()
	m.pecRT.lastWithdrawAttempt = time.Now()
	m.mu.Unlock()

	// pecWithdrawLocked re-reads fresh STATE and re-sends PEC_ENABLE 0; a failed or
	// still-active confirmation keeps the runtime unresolved for the next retry.
	_ = m.pecWithdrawLocked(reason)
}

// pecFeedRuntime feeds an accepted RA pulse to the runtime: it accumulates the
// recovery buffer while recovering, and updates the circuit-breaker window while
// active. firmwarePecActive is the pre-pulse STATE pec_active evidence, used to
// exclude compensated observations from recovery. It returns a non-empty reason
// when the circuit breaker must trip.
func (m *Mount) pecFeedRuntime(o pec.Observation, firmwarePecActive bool) string {
	if !o.Tracking || o.Uncertain {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rt := &m.pecRT
	switch rt.state {
	case pecActRecovering:
		if firmwarePecActive {
			return "" // compensated observation: never feed the recovery buffer
		}
		if len(rt.recovery) >= pecMaxRecoveryObs {
			return "" // bounded buffer; the recovery should have completed
		}
		o.ElapsedMs = time.Since(rt.monoStart).Milliseconds()
		rt.recovery = append(rt.recovery, o)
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

// pecTripReasonLocked detects a sustained degradation over the monitor window.
// Caller holds mu.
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

// pecFault transitions the runtime to faulted with a reason (a failed command).
func (m *Mount) pecFault(reason string) {
	m.mu.Lock()
	m.pecRT.state = pecActFaulted
	m.pecRT.withdrawalReason = reason
	m.pecRT.firmwareActive = nil
	m.pecRT.lastWithdrawAttempt = time.Now()
	m.mu.Unlock()
	log.Printf("WARN Mount: PEC fault: %s", reason)
}

// markPecDisabledLocked returns the runtime to disabled, clearing the transient
// state. Caller holds mu.
func (m *Mount) markPecDisabledLocked(reason string) {
	m.pecRT.state = pecActDisabled
	m.pecRT.result = nil
	m.pecRT.recovery = nil
	m.pecRT.monitor = nil
	m.pecRT.withdrawalReason = reason
}

// invalidatePecPhase marks the recovered phase stale; if PEC was active it withdraws
// (PEC_ENABLE 0) before returning to disabled. Caller holds opMu.
func (m *Mount) invalidatePecPhase(reason string) {
	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	switch state {
	case pecActActive, pecActWithdrawing, pecActFaulted:
		_ = m.pecWithdrawLocked(reason)
	default:
		m.mu.Lock()
		m.markPecDisabledLocked(reason)
		m.pecRT.firmwareActive = nil
		m.pecRunSeq++
		m.mu.Unlock()
	}
}

// pecCompensating reports whether the firmware may currently be applying PEC, so the
// learning capture can avoid collecting compensated observations: during active,
// withdrawing (unresolved) and faulted states, or when the firmware is confirmed
// active.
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
