package mount

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/pec"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// newPecActivateMount builds a connected German-equatorial H300 mount over a
// scripted transport, with an isolated config file.
func newPecActivateMount(t *testing.T, lines ...string) (*Mount, *scriptedPort) {
	t.Helper()
	p := newScriptedPort(lines...)
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	caps := &mountproto.CapabilitiesResponse{
		DeviceID: "H300", FirmwareVersion: "0.1.0", BootID: 1,
		Caps: mountproto.MountCaps{Geometry: "german", RaReferenceOffsetDeg: 90, HighVelocityDps: 6, AccelDps2: 2},
	}
	m := NewForTest(c, 1, true, caps)
	m.configFile = "config.json"
	m.pecAccepted = map[string]map[string]pec.AcceptedModel{}
	return m, p
}

// pecSeedAccepted seeds an accepted model for device H300 / pier west.
func pecSeedAccepted(m *Mount) {
	m.pecAccepted["H300"] = map[string]pec.AcceptedModel{
		"west": pec.AcceptedFrom(pecSuitableResult("west"), "H300", "0.1.0", 1, 1),
	}
}

// stateRespPec builds a 26-field STATE response with a chosen pec_active flag.
// dec_deg -33 → west side for a German equatorial; boot_id 1; Fine policy/config.
func stateRespPec(id, state, maintained, configRev, pecActive int) string {
	return "2," + itoa(id) + ",0," + itoa(state) + ",12.500000,-33.000000," + itoa(maintained) +
		",0,0,0,0,0,0,1,0,0,0," + itoa(configRev) + ",1,0.000000000,0.000000000,0,0," +
		"0.000000000,0.000000000,0.000000000,0.000000000," + itoa(pecActive) + ",0.000000000\n"
}

// stateRespPecD33 builds a STATE with an explicit D33 operation tuple (operation_id,
// positioning_completed, termination_reason) and boot id, for the slew-completion tests.
func stateRespPecD33(id, state, maintained, power, opID, posCompleted, termReason, bootID, pecActive int) string {
	return "2," + itoa(id) + ",0," + itoa(state) + ",12.500000,-33.000000," + itoa(maintained) +
		",0,0,0,0,0,0," + itoa(power) + "," + itoa(opID) + "," + itoa(posCompleted) + "," + itoa(termReason) +
		",0," + itoa(bootID) + ",0.000000000,0.000000000,0,0," +
		"0.000000000,0.000000000,0.000000000,0.000000000," + itoa(pecActive) + ",0.000000000\n"
}

// pecRecoveredResult is a sufficient PhaseResult fixture for the auto-activation tests.
func pecRecoveredResult() *pec.PhaseResult {
	return &pec.PhaseResult{
		Components: []pec.Component{{AmplitudeArcsec: 10, PeriodDeg: 3.5, PhaseRad: 0.5}},
		MaxGain:    1.0,
		Gain:       0.5,
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	digits := []byte{}
	for v > 0 {
		digits = append([]byte{byte('0' + v%10)}, digits...)
		v /= 10
	}
	return string(digits)
}

func TestPecEffortOf(t *testing.T) {
	obs := []pec.Observation{
		{VelocityDps: 0.01, DurationMs: 100, ElapsedMs: 0},      // +3.6″
		{VelocityDps: -0.02, DurationMs: 100, ElapsedMs: 10000}, // −7.2″
		{VelocityDps: 0.01, DurationMs: 100, ElapsedMs: 20000},  // +3.6″
	}
	// total = 14.4″ over 20 s → 0.72 ″/s.
	if got := effortOf(obs); math.Abs(got-0.72) > 1e-9 {
		t.Fatalf("effort = %v, want 0.72", got)
	}
}

func TestPecTripReason(t *testing.T) {
	base := time.Now()
	var m Mount
	m.pecRT.baseline = 1.0
	for i := 0; i < 10; i++ {
		m.pecRT.monitor = append(m.pecRT.monitor, pecEffortSample{at: base.Add(time.Duration(i) * 20 * time.Second), absDisp: 40})
	}
	m.pecRT.lastPulseAt = m.pecRT.monitor[len(m.pecRT.monitor)-1].at
	if m.pecTripReasonLocked() == "" {
		t.Fatal("sustained degradation not detected")
	}

	var m2 Mount
	m2.pecRT.baseline = 10.0
	for i := 0; i < 10; i++ {
		m2.pecRT.monitor = append(m2.pecRT.monitor, pecEffortSample{at: base.Add(time.Duration(i) * 20 * time.Second), absDisp: 40})
	}
	m2.pecRT.lastPulseAt = m2.pecRT.monitor[len(m2.pecRT.monitor)-1].at
	if m2.pecTripReasonLocked() != "" {
		t.Fatal("sub-threshold effort tripped the breaker")
	}

	var m3 Mount
	m3.pecRT.baseline = 1.0
	m3.pecRT.monitor = []pecEffortSample{{at: base, absDisp: 999}}
	m3.pecRT.lastPulseAt = base
	if m3.pecTripReasonLocked() != "" {
		t.Fatal("sparse window tripped the breaker")
	}

	var m4 Mount
	m4.pecRT.baseline = 1.0
	for i := 0; i < 10; i++ {
		m4.pecRT.monitor = append(m4.pecRT.monitor, pecEffortSample{at: base.Add(time.Duration(i) * 5 * time.Second), absDisp: 40})
	}
	m4.pecRT.lastPulseAt = m4.pecRT.monitor[len(m4.pecRT.monitor)-1].at
	if m4.pecTripReasonLocked() != "" {
		t.Fatal("short burst tripped the breaker (insufficient coverage)")
	}
}

func TestPecSetGainValidation(t *testing.T) {
	m := newPecTestMount(t)
	if err := m.SetPecGain(0.5); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPecGain(-0.1); err == nil {
		t.Fatal("negative gain accepted")
	}
	if err := m.SetPecGain(1.5); err == nil {
		t.Fatal("gain above 1 accepted")
	}
	if err := m.SetPecGain(math.NaN()); err == nil {
		t.Fatal("NaN gain accepted")
	}
}

func TestPecEnableEarlyAuthorization(t *testing.T) {
	// Early authorization: Enable requires only a connection, identity, basic safety
	// and an accepted model for the device — not tracking/guiding/eligibility.
	m, _ := newPecActivateMount(t, stateRespPec(1, 2, 1, 0, 0))
	pecSeedAccepted(m)
	if err := m.EnablePec(); err != nil {
		t.Fatalf("EnablePec: %v", err)
	}
	m.mu.RLock()
	authorized, state := m.pecRT.authorized, m.pecRT.state
	m.mu.RUnlock()
	if !authorized || state != pecActRecovering {
		t.Fatalf("authorized=%v state=%v, want authorized recovering", authorized, state)
	}
}

func TestPecEnableRefusedWithoutModel(t *testing.T) {
	m, _ := newPecActivateMount(t, stateRespPec(1, 2, 1, 0, 0))
	if err := m.EnablePec(); err == nil || !strings.Contains(err.Error(), "no accepted model") {
		t.Fatalf("EnablePec = %v, want no accepted model", err)
	}
}

func TestPecEnableRefusedWithoutConnection(t *testing.T) {
	m := newPecTestMount(t)
	if err := m.EnablePec(); err == nil {
		t.Fatal("enable without connection accepted")
	}
}

func TestPecEnableRefusedDuringLearning(t *testing.T) {
	m, _ := newPecActivateMount(t, stateRespPec(1, 2, 1, 0, 0))
	pecSeedAccepted(m)
	if err := m.StartPecLearning(); err != nil {
		t.Fatalf("StartPecLearning: %v", err)
	}
	if err := m.EnablePec(); err == nil || !strings.Contains(err.Error(), "learning") {
		t.Fatalf("EnablePec during learning = %v, want learning refusal", err)
	}
}

func TestPecStartLearningRefusedWhileAuthorized(t *testing.T) {
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActRecovering}
	m.mu.Unlock()
	if err := m.StartPecLearning(); err == nil || !strings.Contains(err.Error(), "authorization") {
		t.Fatalf("StartPecLearning while authorized = %v, want refusal", err)
	}
}

func TestPecFeedRecoveryAccumulates(t *testing.T) {
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{
		state: pecActRecovering, authorized: true, monoStart: time.Now(),
		model: &pec.AcceptedModel{Model: pec.Model{Gain: 1, PierSide: "west", Components: []pec.Component{{AmplitudeArcsec: 10, PeriodDeg: 3.5, PhaseRad: 0.5}}}, FundamentalDeg: 3.5, MaxGain: 1.0},
	}
	m.mu.Unlock()
	for i := 0; i < 3; i++ {
		m.pecFeedRuntime(pec.Observation{Tracking: true, Uncertain: false, PierSide: "west", ElapsedMs: int64(i) * 1000, VelocityDps: 0.01, DurationMs: 100}, false)
	}
	if len(m.pecRT.recovery) != 3 {
		t.Fatalf("recovery buffer = %d, want 3", len(m.pecRT.recovery))
	}
	if m.pecRT.recoveryCount != 3 {
		t.Fatalf("recoveryCount = %d, want 3", m.pecRT.recoveryCount)
	}
	// An invalid pulse (no tracking) is not accumulated.
	m.pecFeedRuntime(pec.Observation{Tracking: false, PierSide: "west", ElapsedMs: 4000}, false)
	if len(m.pecRT.recovery) != 3 {
		t.Fatalf("invalid pulse accumulated: %d", len(m.pecRT.recovery))
	}
	// A compensated pulse (firmware PEC active) is not accumulated.
	m.pecFeedRuntime(pec.Observation{Tracking: true, Uncertain: false, PierSide: "west", ElapsedMs: 5000, VelocityDps: 0.01, DurationMs: 100}, true)
	if len(m.pecRT.recovery) != 3 {
		t.Fatalf("compensated pulse accumulated: %d", len(m.pecRT.recovery))
	}
}

func TestPecRollingBufferBounded(t *testing.T) {
	// A full rolling buffer stays bounded while new evidence still triggers fresh
	// recovery attempts (the count advances, the length does not grow unbounded).
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{
		state: pecActRecovering, authorized: true, monoStart: time.Now(),
		model: &pec.AcceptedModel{Model: pec.Model{Gain: 1, PierSide: "west", Components: []pec.Component{{AmplitudeArcsec: 10, PeriodDeg: 3.5, PhaseRad: 0.5}}}, FundamentalDeg: 3.5, MaxGain: 1.0},
	}
	m.mu.Unlock()
	for i := 0; i < pecMaxRecoveryObs+50; i++ {
		m.pecFeedRuntime(pec.Observation{Tracking: true, Uncertain: false, PierSide: "west", ElapsedMs: int64(i) * 1000, VelocityDps: 0.01, DurationMs: 100}, false)
	}
	if len(m.pecRT.recovery) > pecMaxRecoveryObs {
		t.Fatalf("recovery buffer = %d, want ≤ %d", len(m.pecRT.recovery), pecMaxRecoveryObs)
	}
	if m.pecRT.recoveryCount != pecMaxRecoveryObs+50 {
		t.Fatalf("recoveryCount = %d, want %d", m.pecRT.recoveryCount, pecMaxRecoveryObs+50)
	}
}

func TestPecAutoActivationScripted(t *testing.T) {
	m, p := newPecActivateMount(t,
		stateRespPec(1, 2, 1, 0, 0),  // eligibility STATE (tracking, west, inactive)
		"19,2,0\n",                    // PEC_CONFIG ack
		"20,3,0\n",                    // PEC_ENABLE ack
		stateRespPec(4, 2, 1, 0, 1), // confirmation STATE (pec_active=1)
	)
	pecSeedAccepted(m)
	m.mu.Lock()
	m.pecRT = pecRuntime{
		authorized: true,
		state:      pecActRecovering,
		gain:       0.5,
		deviceID:   "H300",
		pierSide:   "west",
		bootID:     1,
		model:      &pec.AcceptedModel{Model: pec.Model{Gain: 1, Components: []pec.Component{{AmplitudeArcsec: 10, PeriodDeg: 3.5, PhaseRad: 0.5}}, PierSide: "west"}, FundamentalDeg: 3.5, MaxGain: 1.0},
		result:     pecRecoveredResult(),
	}
	m.mu.Unlock()

	m.activatePec()

	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActActive {
		t.Fatalf("state = %v, want active", state)
	}
	wire := p.sent()
	if !strings.Contains(wire, "19,2,") || !strings.Contains(wire, "20,3,") {
		t.Fatalf("wire = %q, want PEC_CONFIG then PEC_ENABLE", wire)
	}
}

func TestPecAutoActivationRejectsNonSidereal(t *testing.T) {
	// Activation (not Enable) enforces the full eligibility; non-sidereal waits.
	m, _ := newPecActivateMount(t, stateRespPec(1, 2, 1, 0, 0))
	pecSeedAccepted(m)
	m.mu.Lock()
	m.selectedTrackingRate = 1 // lunar
	m.pecRT = pecRuntime{
		authorized: true, state: pecActRecovering, gain: 0.5,
		deviceID: "H300", pierSide: "west", bootID: 1,
		model:  &pec.AcceptedModel{Model: pec.Model{Gain: 1, Components: []pec.Component{{AmplitudeArcsec: 10, PeriodDeg: 3.5, PhaseRad: 0.5}}, PierSide: "west"}, FundamentalDeg: 3.5, MaxGain: 1.0},
		result: pecRecoveredResult(),
	}
	m.mu.Unlock()

	m.activatePec()

	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActRecovering {
		t.Fatalf("state = %v, want recovering (non-sidereal activation rejected)", state)
	}
}

func TestPecSuspendSlewAndTrackCompletes(t *testing.T) {
	// SLEW_AND_TRACK: positioning_completed=true with termination_reason NONE and
	// maintained tracking. This is the authoritative clean-completion signature.
	m, _ := newPecActivateMount(t, stateRespPecD33(1, 2, 1, 1, 7, 1, 0, 1, 0))
	pecSeedAccepted(m)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, deviceID: "H300", pierSide: "west", bootID: 1, opID: 7, awaitingSlew: true}
	m.mu.Unlock()

	m.maybeResumeSuspended()

	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActRecovering {
		t.Fatalf("state = %v, want recovering (SLEW_AND_TRACK completion)", state)
	}
}

func TestPecSuspendSlewToCompletedWaitsForTracking(t *testing.T) {
	// SLEW_TO: positioning_completed=true, termination_reason COMPLETED, but READY (no
	// maintained tracking). The runtime must stay suspended until the tracking-on hook.
	m, _ := newPecActivateMount(t, stateRespPecD33(1, 0, 0, 1, 7, 1, 1, 1, 0))
	pecSeedAccepted(m)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, deviceID: "H300", pierSide: "west", bootID: 1, opID: 7, awaitingSlew: true}
	m.mu.Unlock()

	m.maybeResumeSuspended()

	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActSuspended {
		t.Fatalf("state = %v, want suspended (SLEW_TO completed but not yet tracking)", state)
	}
}

func TestPecSuspendMismatchedOpID(t *testing.T) {
	// A superseded operation identity is never a completion.
	m, _ := newPecActivateMount(t, stateRespPecD33(1, 2, 1, 1, 9, 1, 0, 1, 0))
	pecSeedAccepted(m)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, deviceID: "H300", pierSide: "west", bootID: 1, opID: 7, awaitingSlew: true}
	m.mu.Unlock()

	m.maybeResumeSuspended()

	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActSuspended {
		t.Fatalf("state = %v, want suspended (mismatched operation identity)", state)
	}
}

func TestPecSuspendZeroOpIDNeverCompletes(t *testing.T) {
	// A slew suspension whose operation id was not observed (zero) is never a
	// completion, and is never mistaken for an ordinary tracking pause.
	m, _ := newPecActivateMount(t, stateRespPecD33(1, 2, 1, 1, 0, 1, 1, 1, 0))
	pecSeedAccepted(m)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, deviceID: "H300", pierSide: "west", bootID: 1, awaitingSlew: true}
	m.mu.Unlock()

	m.maybeResumeSuspended()

	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActSuspended {
		t.Fatalf("state = %v, want suspended (zero operation id)", state)
	}
}

func TestPecSuspendRevokesOnLimitFault(t *testing.T) {
	// A LIMIT/FAULT/STOPPED termination must never auto-resume.
	for _, term := range []int{2, 3, 4} { // stopped, limit, fault
		m, _ := newPecActivateMount(t,
			stateRespPecD33(1, 2, 1, 1, 7, 1, term, 1, 0), // suspension STATE: abnormal
			stateRespPec(2, 2, 1, 0, 0),                   // withdrawal-confirm STATE: inactive
		)
		pecSeedAccepted(m)
		m.mu.Lock()
		m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, deviceID: "H300", pierSide: "west", bootID: 1, opID: 7, awaitingSlew: true}
		m.mu.Unlock()

		m.maybeResumeSuspended()

		m.mu.RLock()
		state, authorized := m.pecRT.state, m.pecRT.authorized
		m.mu.RUnlock()
		if authorized || state != pecActDisabled {
			t.Fatalf("term=%d: state=%v authorized=%v, want disabled/unauthorized", term, state, authorized)
		}
	}
}

func TestPecSuspendNoModelStaysUncompensated(t *testing.T) {
	// A clean completion on a side with no accepted model remains suspended and
	// uncompensated, exposing the reason; the opposite side is never used.
	m, _ := newPecActivateMount(t, stateRespPecD33(1, 2, 1, 1, 7, 1, 0, 1, 0))
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, deviceID: "H300", pierSide: "west", bootID: 1, opID: 7, awaitingSlew: true}
	m.mu.Unlock()

	m.maybeResumeSuspended()

	m.mu.RLock()
	state, model, reason := m.pecRT.state, m.pecRT.model, m.pecRT.withdrawalReason
	m.mu.RUnlock()
	if state != pecActSuspended {
		t.Fatalf("state = %v, want suspended", state)
	}
	if model != nil {
		t.Fatalf("model = %v, want nil (no accepted model)", model)
	}
	if !strings.Contains(reason, "no accepted model") {
		t.Fatalf("reason = %q, want no accepted model", reason)
	}
}

func TestPecGainChangeDuringSuspension(t *testing.T) {
	// A gain change while suspended must not bypass the finite-positioning completion
	// check: the state stays suspended, only the gain is recorded.
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, gain: 0.5, opID: 7, awaitingSlew: true}
	m.mu.Unlock()

	if err := m.SetPecGain(0.8); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	state, gain, opID := m.pecRT.state, m.pecRT.gain, m.pecRT.opID
	m.mu.RUnlock()
	if state != pecActSuspended || gain != 0.8 || opID != 7 {
		t.Fatalf("state=%v gain=%v opID=%v, want suspended/0.8/7 (completion check preserved)", state, gain, opID)
	}
}

func TestPecStopFailureRevokes(t *testing.T) {
	// Revocation must happen even when the STOP command itself fails: the local
	// authorization is cleared before the STOP, independent of its result.
	m, p := newPecActivateMount(t, "13,1,2\n") // STOP rejected (INVALID_STATE)
	pecSeedAccepted(m)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActActive, gain: 0.5}
	m.mu.Unlock()

	_ = m.Stop()

	m.mu.RLock()
	authorized := m.pecRT.authorized
	m.mu.RUnlock()
	if authorized {
		t.Fatal("authorization retained after a failed STOP")
	}
	if !strings.Contains(p.sent(), "13,1") {
		t.Fatalf("wire = %q, want the STOP command", p.sent())
	}
}

func TestPecSlewToThenTrackingResumes(t *testing.T) {
	// SLEW_TO completed (READY, positioning_completed, COMPLETED) followed by a clean
	// TRACKING: the resume verifies the pre-TRACKING completion evidence.
	m, _ := newPecActivateMount(t,
		stateRespPecD33(1, 0, 0, 1, 7, 1, 1, 1, 0), // pre-TRACKING STATE: READY, completed, opID=7
		"6,2,0\n", // TRACKING ack
	)
	pecSeedAccepted(m)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, deviceID: "H300", pierSide: "west", bootID: 1, opID: 7, awaitingSlew: true}
	m.mu.Unlock()

	if err := m.SetTracking(true); err != nil {
		t.Fatalf("SetTracking: %v", err)
	}
	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActRecovering {
		t.Fatalf("state = %v, want recovering (SLEW_TO + TRACKING)", state)
	}
}

func TestPecAbnormalSlewToThenTrackingRevokes(t *testing.T) {
	// An abnormally terminated SLEW_TO followed by TRACKING must not auto-resume: the
	// LIMIT termination revokes authorization.
	m, _ := newPecActivateMount(t,
		stateRespPecD33(1, 0, 0, 1, 7, 1, 3, 1, 0), // pre-TRACKING STATE: LIMIT
		"6,2,0\n", // TRACKING ack
		stateRespPec(3, 2, 1, 0, 0), // withdrawal-confirm STATE: inactive
	)
	pecSeedAccepted(m)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, deviceID: "H300", pierSide: "west", bootID: 1, opID: 7, awaitingSlew: true}
	m.mu.Unlock()

	_ = m.SetTracking(true)

	m.mu.RLock()
	authorized := m.pecRT.authorized
	m.mu.RUnlock()
	if authorized {
		t.Fatal("authorization retained after an abnormal slew + TRACKING")
	}
}

func TestPecRepeatedEnableIdempotent(t *testing.T) {
	// A repeated Enable never overwrites an existing authorized runtime.
	m, _ := newPecActivateMount(t,
		stateRespPec(1, 2, 1, 0, 0),
		stateRespPec(2, 2, 1, 0, 0),
	)
	pecSeedAccepted(m)
	if err := m.EnablePec(); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	gen := m.pecRunSeq
	m.mu.RUnlock()
	if err := m.EnablePec(); err != nil {
		t.Fatalf("repeated Enable: %v", err)
	}
	m.mu.RLock()
	gen2, authorized, state := m.pecRunSeq, m.pecRT.authorized, m.pecRT.state
	m.mu.RUnlock()
	if gen2 != gen || !authorized || state != pecActRecovering {
		t.Fatalf("gen=%d→%d authorized=%v state=%v, want unchanged authorized recovering", gen, gen2, authorized, state)
	}
}

func TestPecZeroGainDuringSuspensionRevokes(t *testing.T) {
	// Zero gain during a suspension revokes with a confirmed withdrawal (no connection
	// here marks disabled; a connected mount would confirm via a fresh STATE).
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, gain: 0.5}
	m.mu.Unlock()
	if err := m.SetPecGain(0); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	state, authorized := m.pecRT.state, m.pecRT.authorized
	m.mu.RUnlock()
	if state != pecActDisabled || authorized {
		t.Fatalf("state=%v authorized=%v, want disabled/unauthorized", state, authorized)
	}
}

func TestPecSafetyDuringBoundRecovery(t *testing.T) {
	// A firmware fault during a model-bound recovery revokes authorization.
	m, _ := newPecActivateMount(t,
		stateRespPec(1, 4, 0, 0, 0), // STATE: error
		stateRespPec(2, 2, 1, 0, 0), // withdrawal-confirm STATE: inactive
	)
	pecSeedAccepted(m)
	m.mu.Lock()
	m.pecRT = pecRuntime{
		authorized: true, state: pecActRecovering, deviceID: "H300", bootID: 1,
		model: &pec.AcceptedModel{Model: pec.Model{Gain: 1, PierSide: "west", Components: []pec.Component{{AmplitudeArcsec: 10, PeriodDeg: 3.5, PhaseRad: 0.5}}}, FundamentalDeg: 3.5, MaxGain: 1.0},
	}
	m.mu.Unlock()

	m.reconcileAuthorized()

	m.mu.RLock()
	authorized := m.pecRT.authorized
	m.mu.RUnlock()
	if authorized {
		t.Fatal("authorization retained after a firmware fault during recovery")
	}
}

func TestPecStaleInactiveEvidenceContradicted(t *testing.T) {
	// A fresh STATE showing PecActive=true must supersede stale firmwareActive=false
	// evidence, so the withdrawal is attempted (PEC_ENABLE 0) and inactivity confirmed.
	m, p := newPecActivateMount(t,
		stateRespPec(1, 2, 1, 0, 1), // reconcileAuthorized STATE: pec_active=1
		stateRespPec(2, 2, 1, 0, 1), // revokePecFirmware STATE: still pec_active=1
		"20,3,0\n",                  // PEC_ENABLE 0 ack
		stateRespPec(4, 2, 1, 0, 0), // confirm STATE: pec_active=0
	)
	pecSeedAccepted(m)
	fa := false // stale inactive evidence
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended, deviceID: "H300", pierSide: "west", bootID: 1, opID: 7, awaitingSlew: true, firmwareActive: &fa}
	m.mu.Unlock()

	m.reconcileAuthorized()

	m.mu.RLock()
	state, authorized := m.pecRT.state, m.pecRT.authorized
	m.mu.RUnlock()
	if state != pecActDisabled || authorized {
		t.Fatalf("state=%v authorized=%v, want disabled/unauthorized", state, authorized)
	}
	if !strings.Contains(p.sent(), "20,3,") {
		t.Fatalf("wire = %q, want PEC_ENABLE 0", p.sent())
	}
}

func TestPecDisableScripted(t *testing.T) {
	// Disable on an active runtime: confirm the firmware is active via a fresh STATE,
	// then PEC_ENABLE 0 and confirm inactive.
	m, p := newPecActivateMount(t,
		stateRespPec(1, 2, 1, 0, 1),  // fresh STATE: pec_active=1 (confirmed active)
		"20,2,0\n",                   // PEC_ENABLE 0 ack
		stateRespPec(3, 2, 1, 0, 0), // confirmation STATE (pec_active=0)
	)
	m.mu.Lock()
	m.pecRT = pecRuntime{state: pecActActive, gain: 0.5, authorized: true}
	m.mu.Unlock()
	if err := m.DisablePec(); err != nil {
		t.Fatalf("DisablePec: %v", err)
	}
	m.mu.RLock()
	state, authorized := m.pecRT.state, m.pecRT.authorized
	m.mu.RUnlock()
	if state != pecActDisabled || authorized {
		t.Fatalf("state=%v authorized=%v, want disabled/unauthorized", state, authorized)
	}
	if !strings.Contains(p.sent(), "20,2,") {
		t.Fatalf("wire = %q, want PEC_ENABLE 0", p.sent())
	}
}

func TestPecDisableWhileSuspended(t *testing.T) {
	// Disable remains available while authorized (suspended), without a firmware command.
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActSuspended}
	m.mu.Unlock()
	if err := m.DisablePec(); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	state, authorized := m.pecRT.state, m.pecRT.authorized
	m.mu.RUnlock()
	if state != pecActDisabled || authorized {
		t.Fatalf("state=%v authorized=%v, want disabled/unauthorized", state, authorized)
	}
}

func TestPecWithdrawalUnderOpMu(t *testing.T) {
	m, p := newPecActivateMount(t,
		"20,1,0\n",                  // PEC_ENABLE 0 ack
		stateRespPec(2, 2, 1, 0, 0), // confirmation STATE (pec_active=0)
	)
	m.mu.Lock()
	m.pecRT = pecRuntime{state: pecActActive}
	m.mu.Unlock()

	m.opMu.Lock()
	m.pecWithdrawLocked("test trip") // must not deadlock
	m.opMu.Unlock()

	if !strings.Contains(p.sent(), "20,1,") {
		t.Fatalf("wire = %q, want PEC_ENABLE 0", p.sent())
	}
	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActDisabled {
		t.Fatalf("state = %v, want disabled", state)
	}
}

func TestPecSilenceWithdrawal(t *testing.T) {
	m, p := newPecActivateMount(t,
		"20,1,0\n",
		stateRespPec(2, 2, 1, 0, 0),
	)
	m.mu.Lock()
	m.pecRT = pecRuntime{state: pecActActive, lastPulseAt: time.Now().Add(-400 * time.Second)}
	m.mu.Unlock()

	m.reconcileActive()
	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActDisabled {
		t.Fatalf("state = %v, want disabled (silence)", state)
	}
	if !strings.Contains(p.sent(), "20,1,") {
		t.Fatalf("wire = %q, want PEC_ENABLE 0", p.sent())
	}
}

func TestPecUnexpectedFirmwareDeactivation(t *testing.T) {
	m, _ := newPecActivateMount(t, stateRespPec(1, 2, 1, 0, 0)) // pec_active=0, boot_id=1
	m.mu.Lock()
	fa := true
	m.pecRT = pecRuntime{state: pecActActive, authorized: true, bootID: 1, firmwareActive: &fa}
	m.mu.Unlock()

	m.reconcileActive()

	m.mu.RLock()
	state, authorized := m.pecRT.state, m.pecRT.authorized
	m.mu.RUnlock()
	if state != pecActDisabled || authorized {
		t.Fatalf("state=%v authorized=%v, want disabled/unauthorized (firmware deactivated)", state, authorized)
	}
}

func TestPecSetGainInvalidates(t *testing.T) {
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActRecovering, gain: 0.5, result: pecRecoveredResult()}
	m.mu.Unlock()

	if err := m.SetPecGain(0.8); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	state, result := m.pecRT.state, m.pecRT.result
	m.mu.RUnlock()
	if state != pecActRecovering || result != nil {
		t.Fatalf("state=%v result=%v, want recovering with a nil result", state, result)
	}
}

func TestPecNoCompensatedLearningContamination(t *testing.T) {
	m := newPecTestMount(t)
	for _, st := range []pecActState{pecActActive, pecActWithdrawing, pecActFaulted} {
		m.mu.Lock()
		m.pecRT = pecRuntime{state: st}
		m.mu.Unlock()
		if !m.pecCompensating() {
			t.Fatalf("state %v should exclude compensated learning", st)
		}
	}
	m.mu.Lock()
	m.pecRT = pecRuntime{state: pecActDisabled}
	m.mu.Unlock()
	if m.pecCompensating() {
		t.Fatal("disabled state should not exclude learning")
	}
}

func TestPecDisableDuringRecovery(t *testing.T) {
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActRecovering, recovery: []pec.Observation{{}}}
	m.mu.Unlock()

	if err := m.DisablePec(); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActDisabled {
		t.Fatalf("state = %v, want disabled", state)
	}
}

func TestPecZeroGainDisables(t *testing.T) {
	m := newPecTestMount(t)
	if err := m.SetPecGain(0.5); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPecGain(0); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	state, gain := m.pecRT.state, m.pecRT.gain
	m.mu.RUnlock()
	if state != pecActDisabled || gain != 0 {
		t.Fatalf("state=%v gain=%v, want disabled/0", state, gain)
	}
}

func TestPecReconcileUnresolvedRetry(t *testing.T) {
	m, p := newPecActivateMount(t,
		"20,1,0\n",                   // PEC_ENABLE 0 retry ack (id 1)
		stateRespPec(2, 2, 1, 0, 0), // STATE: now inactive (id 2)
	)
	m.mu.Lock()
	m.pecRT = pecRuntime{state: pecActWithdrawing, withdrawalReason: "test", lastWithdrawAttempt: time.Now().Add(-10 * time.Second)}
	m.mu.Unlock()

	m.reconcileUnresolved()

	m.mu.RLock()
	state := m.pecRT.state
	m.mu.RUnlock()
	if state != pecActDisabled {
		t.Fatalf("state = %v, want disabled", state)
	}
	if !strings.Contains(p.sent(), "20,1,") {
		t.Fatalf("wire = %q, want PEC_ENABLE 0 retry", p.sent())
	}
}

func TestPecRevokePecClearsPhase(t *testing.T) {
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActRecovering, result: pecRecoveredResult(), recovery: []pec.Observation{{}}}
	m.mu.Unlock()

	m.revokePec("test")

	m.mu.RLock()
	state, authorized, result, recovery := m.pecRT.state, m.pecRT.authorized, m.pecRT.result, m.pecRT.recovery
	m.mu.RUnlock()
	if state != pecActDisabled || authorized || result != nil || recovery != nil {
		t.Fatalf("state=%v authorized=%v result=%v recovery=%v, want cleared", state, authorized, result, recovery)
	}
}

func TestPecGainChangeDuringRecovery(t *testing.T) {
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActRecovering, gain: 0.5}
	m.mu.Unlock()
	before := m.pecRunSeq
	if err := m.SetPecGain(0.8); err != nil {
		t.Fatal(err)
	}
	if m.pecRunSeq != before+1 {
		t.Fatalf("pecRunSeq = %d, want %d (gain change bumped the generation)", m.pecRunSeq, before+1)
	}
}

func TestPecModelReplacementRevokes(t *testing.T) {
	// Replacing a model during an authorized PEC session revokes authorization and keeps
	// the withdrawal unresolved (withdrawing), regardless of any cached firmwareActive
	// evidence (which may be stale and must never bypass the withdrawal).
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActRecovering, result: pecRecoveredResult()}
	m.mu.Unlock()
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	if err := m.AcceptPec("west"); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	state, authorized := m.pecRT.state, m.pecRT.authorized
	m.mu.RUnlock()
	if state != pecActWithdrawing || authorized {
		t.Fatalf("state=%v authorized=%v, want withdrawing/unauthorized", state, authorized)
	}
}

func TestPecModelReplacementDisabledNoOp(t *testing.T) {
	// Ordinary model acceptance while PEC is disabled is a no-op: no authorization is
	// revoked and no withdrawal is attempted.
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: false, state: pecActDisabled}
	before := m.pecRunSeq
	m.mu.Unlock()
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	if err := m.AcceptPec("west"); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	state, authorized, runSeq := m.pecRT.state, m.pecRT.authorized, m.pecRunSeq
	m.mu.RUnlock()
	if state != pecActDisabled || authorized || runSeq != before {
		t.Fatalf("state=%v authorized=%v runSeq=%d, want disabled/unauthorized/unchanged", state, authorized, runSeq)
	}
}

func TestPecReconcileUnresolvedUpdatesTimestamp(t *testing.T) {
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{state: pecActWithdrawing, withdrawalReason: "test", lastWithdrawAttempt: time.Now().Add(-10 * time.Second)}
	m.mu.Unlock()
	before := m.pecRT.lastWithdrawAttempt
	m.reconcileUnresolved()
	m.mu.RLock()
	after := m.pecRT.lastWithdrawAttempt
	m.mu.RUnlock()
	if after.Equal(before) {
		t.Fatal("retry timestamp not advanced")
	}
}

func TestPecGainChangeResetsRecoveryCounters(t *testing.T) {
	m := newPecTestMount(t)
	m.mu.Lock()
	m.pecRT = pecRuntime{authorized: true, state: pecActRecovering, gain: 0.5, recoveryCount: 500, lastRecoveryCount: 400}
	m.mu.Unlock()
	if err := m.SetPecGain(0.8); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	rc, lrc := m.pecRT.recoveryCount, m.pecRT.lastRecoveryCount
	m.mu.RUnlock()
	if rc != 0 || lrc != 0 {
		t.Fatalf("recoveryCount=%d lastRecoveryCount=%d, want 0/0 (reset on gain change)", rc, lrc)
	}
}

func TestPecDisconnectClearsFirmwareEvidence(t *testing.T) {
	m, _ := newPecActivateMount(t)
	m.mu.Lock()
	fa := true
	m.pecRT = pecRuntime{authorized: true, state: pecActActive, firmwareActive: &fa}
	before := m.pecRunSeq
	m.mu.Unlock()

	m.Disconnect()

	m.mu.RLock()
	faAfter := m.pecRT.firmwareActive
	runSeq := m.pecRunSeq
	m.mu.RUnlock()
	if faAfter != nil {
		t.Fatal("firmwareActive not cleared on disconnect")
	}
	if runSeq != before+1 {
		t.Fatalf("pecRunSeq = %d, want %d (bumped on disconnect)", runSeq, before+1)
	}
}
