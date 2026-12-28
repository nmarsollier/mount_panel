package mount

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nmarsollier/mount_panel/internal/pec"
)

// errStaleEvaluation reports a candidate evaluation that can no longer be accepted
// because the capture session or the mount identity changed since it was evaluated.
var errStaleEvaluation = errors.New("evaluation is stale: a new session or device change superseded it")

// errPecNoIdentity reports that a learning capture cannot be started or evaluated
// because the mount identity (the handshake device_id) is unavailable.
var errPecNoIdentity = errors.New("PEC learning requires a known mount identity")

// pecCaptureID is the mount identity the active capture was started under. It is
// bound at capture start and preserved across disconnect, so a stopped H300 capture
// can never be evaluated or accepted as a BFT capture after reconnecting.
type pecCaptureID struct {
	deviceID string
	firmware string
	bootID   uint32
}

// pecEval is the in-memory candidate evaluation (not persisted). It records the
// capture generation and the capture identity it was evaluated against, so a stale
// result is never accepted after a session or device change.
type pecEval struct {
	candidate map[string]pec.FitResult // pier side → best candidate fit
	gen       uint64
	captureID pecCaptureID
}

// PecModels is the Learned Model UI view: the candidate evaluations (the best
// continuous interval per pier side) and the accepted persisted models for the
// current mount identity.
type PecModels struct {
	DeviceID  string                       `json:"device_id"`
	Candidate map[string]pec.FitResult     `json:"candidate"`
	Accepted  map[string]pec.AcceptedModel `json:"accepted"`
}

// EvaluatePec fits each continuous interval of the stopped capture independently
// (never concatenating discontinuous intervals) and stores the best candidate per
// pier side. The fit runs outside the mount locks; the immutable snapshot, the
// capture-provenance check and the generation re-check below discard a result that a
// concurrent session or device change made stale.
func (m *Mount) EvaluatePec() (PecModels, error) {
	m.mu.RLock()
	if m.pec.State() != pec.StateStopped {
		m.mu.RUnlock()
		return PecModels{}, pec.ErrNotStopped
	}
	captureID := m.pecCaptureID
	current := m.captureIdentityLocked()
	intervals := m.pec.Intervals()
	gen := m.pecGen
	m.mu.RUnlock()

	// A capture is bound to the device it was started on: evaluate only when the
	// mount is disconnected or connected to that same profile, never a different one.
	if captureID.deviceID == "" {
		return PecModels{}, errPecNoIdentity
	}
	if current.deviceID != "" && current.deviceID != captureID.deviceID {
		return PecModels{}, fmt.Errorf("capture belongs to device %q, not %q", captureID.deviceID, current.deviceID)
	}

	// Immutable snapshot: the stopped intervals are already frozen, but a deep copy
	// makes the boundary explicit and independent of any future session mutation.
	snapshot := cloneIntervals(intervals)

	best := map[string]pec.FitResult{}
	for _, iv := range snapshot {
		if len(iv) == 0 {
			continue
		}
		side := iv[0].PierSide
		r := pec.Fit(iv, pec.FitOptions{})
		if cur, ok := best[side]; !ok || betterCandidate(r, cur) {
			best[side] = r
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	// The fit ran outside the lock: re-check the capture generation AND the capture
	// provenance so a result computed against a superseded session or a different
	// device is never stored (and never exposed) as the current candidate.
	if m.pecGen != gen {
		return PecModels{}, errStaleEvaluation
	}
	if cur := m.captureIdentityLocked(); cur.deviceID != "" && cur.deviceID != captureID.deviceID {
		return PecModels{}, fmt.Errorf("capture belongs to device %q, not %q", captureID.deviceID, cur.deviceID)
	}
	m.pecEval = &pecEval{candidate: best, gen: gen, captureID: captureID}
	return m.pecModelsLocked(), nil
}

// betterCandidate reports whether r is a better candidate than cur for one pier side:
// a suitable result always beats an unsuitable one; among suitable results the higher
// held-out improvement wins (adequate coverage is already a suitability requirement),
// then more observations; among unsuitable results the one with more observations is
// kept so its insufficient-evidence reasons remain available for diagnostics.
func betterCandidate(r, cur pec.FitResult) bool {
	rs, cs := r.Sufficient(), cur.Sufficient()
	if rs != cs {
		return rs
	}
	if rs {
		if r.Improvement != cur.Improvement {
			return r.Improvement > cur.Improvement
		}
		return r.Coverage.Observations > cur.Coverage.Observations
	}
	return r.Coverage.Observations > cur.Coverage.Observations
}

// AcceptPec persists the evaluated candidate for pierSide as the accepted model for
// the capture's mount identity, keyed independently by device_id and pier side. It
// refuses a stale, absent or unsuitable candidate, and preserves the existing
// accepted model until the replacement is successfully persisted.
func (m *Mount) AcceptPec(pierSide string) error {
	// opMu serializes model replacement with EnablePec/DisablePec, so a
	// replacement can never race with firmware activation. Lock order is
	// opMu → configMu → mu; no numerical fitting happens under the lock.
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.configMu.Lock()
	defer m.configMu.Unlock()

	// Hold the exclusive lock across validation, the copy-on-write, the file write
	// and the publish, so a concurrent Start/Discard/disconnect (which take mu.Lock)
	// cannot supersede the candidate between the check and the commit.
	m.mu.Lock()
	defer m.mu.Unlock()

	eval := m.pecEval
	gen := m.pecGen
	current := m.captureIdentityLocked()

	if eval == nil {
		return errors.New("no evaluation to accept")
	}
	if eval.gen != gen {
		return errStaleEvaluation
	}
	if eval.captureID.deviceID == "" || current.deviceID != eval.captureID.deviceID {
		return errStaleEvaluation
	}
	cand, ok := eval.candidate[pierSide]
	if !ok {
		return fmt.Errorf("no candidate for pier side %q", pierSide)
	}
	if !cand.Sufficient() {
		return fmt.Errorf("candidate unsuitable: %s", strings.Join(cand.Reasons, "; "))
	}

	accepted := pec.AcceptedFrom(cand, eval.captureID.deviceID, eval.captureID.firmware, eval.captureID.bootID, time.Now().UnixMilli())

	// Copy-on-write the accepted models for this device so a failed persist leaves
	// the in-memory accepted model unchanged (the stow pattern).
	deviceID := eval.captureID.deviceID
	next := m.currentConfigLocked()
	inner := make(map[string]pec.AcceptedModel)
	if existing, ok := next.Pec[deviceID]; ok {
		for k, v := range existing {
			inner[k] = v
		}
	}
	inner[pierSide] = accepted

	pecMap := make(map[string]map[string]pec.AcceptedModel, len(next.Pec)+1)
	for k, v := range next.Pec {
		pecMap[k] = v // other devices share their inner map (never mutated)
	}
	pecMap[deviceID] = inner
	next.Pec = pecMap

	// Persist then publish, still under mu, so validation and commitment are one
	// atomic step with respect to the capture lifecycle.
	if err := saveConfigTo(next, m.configFile); err != nil {
		return err
	}
	m.publishConfigLocked(next)
	// A replaced accepted model revokes any session authorization. Ordinary acceptance
	// while PEC is disabled is a no-op; while authorized (recovering/suspended/active),
	// the runtime always goes to withdrawing so only a fresh STATE can confirm
	// inactivity — stale firmwareActive evidence never bypasses the withdrawal.
	// Caller holds mu.
	if m.pecRT.authorized || m.pecRT.state != pecActDisabled {
		m.pecRT.authorized = false
		m.pecRT.result = nil
		m.pecRT.recovery = nil
		m.pecRT.recoveryCount = 0
		m.pecRT.lastRecoveryCount = 0
		m.pecRT.monitor = nil
		m.pecRT.opID = 0
		m.pecRT.awaitingSlew = false
		m.pecRT.withdrawalReason = "model replaced"
		m.pecRT.state = pecActWithdrawing
		m.pecRT.firmwareActive = nil
		m.pecRT.lastWithdrawAttempt = time.Now()
		m.pecRunSeq++
	}
	return nil
}

// DiscardPec clears the in-memory candidate without touching the accepted model.
// It bumps the capture generation so an in-flight evaluation that was snapshotted
// before the discard cannot reappear as the candidate.
func (m *Mount) DiscardPec() {
	m.mu.Lock()
	m.pecEval = nil
	m.pecGen++
	m.mu.Unlock()
}

// PecModels returns the current Learned Model view (candidate + accepted models).
func (m *Mount) PecModels() PecModels {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pecModelsLocked()
}

// pecModelsLocked builds the view under the caller's lock.
func (m *Mount) pecModelsLocked() PecModels {
	view := PecModels{}
	view.DeviceID = m.captureIdentityLocked().deviceID
	// Only expose a candidate bound to the current device; a candidate evaluated for
	// a different profile is never surfaced as this device's model.
	if m.pecEval != nil && m.pecEval.captureID.deviceID == view.DeviceID {
		view.Candidate = m.pecEval.candidate
	}
	if view.DeviceID != "" {
		view.Accepted = m.pecAccepted[view.DeviceID]
	}
	return view
}

// captureIdentityLocked returns the current mount identity from the session-lifetime
// capabilities. Caller holds mu (read or write).
func (m *Mount) captureIdentityLocked() pecCaptureID {
	if m.caps == nil {
		return pecCaptureID{}
	}
	return pecCaptureID{deviceID: m.caps.DeviceID, firmware: m.caps.FirmwareVersion, bootID: m.caps.BootID}
}

// cloneIntervals deep-copies the captured intervals into an immutable snapshot.
func cloneIntervals(intervals [][]pec.Observation) [][]pec.Observation {
	out := make([][]pec.Observation, 0, len(intervals))
	for _, iv := range intervals {
		out = append(out, append([]pec.Observation(nil), iv...))
	}
	return out
}
