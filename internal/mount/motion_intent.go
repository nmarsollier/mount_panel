package mount

import (
	"errors"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// errIntentInvalidated is returned when a motion command is rejected because the
// application intent it belongs to was invalidated (an invalidator advanced the
// epoch) or a global STOP is pending. It is a local admission veto, not a session
// failure: onSessionError only disconnects on HANDSHAKE_REQUIRED, so this error
// never tears a valid session down.
var errIntentInvalidated = errors.New("motion intent invalidated")

// captureMotionIntent captures a coherent {client, epoch} intent context for a
// motion operation, rejecting the operation up front when disconnected or when a
// global STOP is pending. The pending condition is checked here at capture AND
// again at transport admission (admissionHook), so a request begun during STOP
// cannot slip through by waiting for reqMu and passing after STOP completes.
// Reads (STATE/CONFIG) use captureSession, which does not gate on the pending STOP.
func (m *Mount) captureMotionIntent() (sessionCapture, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.conn == nil {
		return sessionCapture{}, errNotConnected
	}
	if m.stopPendingCount > 0 {
		return sessionCapture{}, errIntentInvalidated
	}
	return sessionCapture{
		c:            m.conn,
		epoch:        m.intentEpoch.Load(),
		caps:         m.caps,
		stateCache:   m.stateCache,
		configCache:  m.configCache,
		meridianFlip: m.meridianFlip,
		name:         m.name,
	}, nil
}

// admissionHook returns the transport admission predicate for a motion command
// issued by an operation that captured the given intent context. It runs under
// reqMu before the write and vetoes a command whose session is no longer current
// or whose intent generation has been superseded (epoch changed or STOP pending).
func (m *Mount) admissionHook(c *mountproto.Client, epoch uint64) func() error {
	return func() error {
		if sessionDead(c) || !m.current(c) {
			return errNotConnected
		}
		if m.intentEpoch.Load() != epoch || m.stopPending() {
			return errIntentInvalidated
		}
		return nil
	}
}

// motionHooks builds the admission-only RequestHooks for a motion command with no
// authorization-outcome side effect (SLEW_TO, SLEW_AND_TRACK, TRACKING_START,
// TRACKING_UPDATE, PULSE_GUIDE).
func (m *Mount) motionHooks(c *mountproto.Client, epoch uint64) mountproto.RequestHooks {
	return mountproto.RequestHooks{Admit: m.admissionHook(c, epoch)}
}

// stopPending reports whether a global STOP is pending (requested but not yet
// successfully terminated).
func (m *Mount) stopPending() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.stopPendingCount > 0
}

// beginInvalidation advances the motion-intent generation, atomically with a
// session-identity check so an obsolete session cannot advance a replacement
// session's generation. Called by SetTracking(false), Park and Reset at entry.
// Reports false (and does nothing) when the client is no longer current.
func (m *Mount) beginInvalidation(c *mountproto.Client) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn != c {
		return false
	}
	m.intentEpoch.Add(1)
	return true
}

// beginStop registers a global STOP: it advances the intent generation and
// increments the pending gate, atomically with a session-identity check so a STOP
// racing a session replacement cannot leak an increment. It reports false when the
// client is no longer current (no increment). A counter, not a boolean, so
// overlapping STOPs do not let the first completion clear a still-pending STOP.
func (m *Mount) beginStop(c *mountproto.Client) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn != c {
		return false
	}
	m.intentEpoch.Add(1)
	m.stopPendingCount++
	return true
}

// finishStop decrements the pending-STOP gate when a STOP request completes on its
// originating session (success or explicit rejection): the request is no longer
// pending. It is session-bound so an obsolete session's STOP completion cannot
// decrement a replacement session's counter. It is not a "termination confirmed"
// flag: a rejected STOP still returns its error, and the firmware's own
// admission-closed (NOT_READY → invalid_state) or ERROR (HARDWARE_ERROR →
// internal) state independently refuses new motion. An ambiguous STOP tears the
// session down, which resets the counter on disconnect instead.
func (m *Mount) finishStop(c *mountproto.Client) {
	m.mu.Lock()
	if m.conn == c && m.stopPendingCount > 0 {
		m.stopPendingCount--
	}
	m.mu.Unlock()
}

// storeAuth applies a MOVE_AXIS outcome inside the transport's serialized
// boundary (the post-response hook). A structurally valid success (result ok, not
// malformed, zero success fields) on the originating session publishes the wire id
// as the authorization identity (D30) for a nonzero velocity, or cancels that
// axis's authorization for zero velocity. Serialized by reqMu and bound to the
// originating client, so a delayed or obsolete-session outcome cannot overwrite a
// later replacement or a replacement session's authorization.
func (m *Mount) storeAuth(c *mountproto.Client, axis uint8, velocity float64) func(*proto.CSVResponse) {
	return func(resp *proto.CSVResponse) {
		if resp == nil || resp.Malformed || resp.Result != mountproto.ResultOK || len(resp.Fields) != 0 {
			return
		}
		m.mu.Lock()
		if m.conn != c {
			m.mu.Unlock()
			return
		}
		if velocity == 0 {
			m.authID[axis] = 0
		} else {
			m.authID[axis] = resp.ID
		}
		m.mu.Unlock()
	}
}

// clearAuth is the post-response hook for a command that terminates the continuous
// session (STOP, TRACKING_STOP, PARK): on a structurally valid success on the
// originating session it clears both per-axis authorization identities (firmware
// termination matrix C.5). Bound to the originating client so an obsolete session
// cannot clear a replacement session's authorizations.
func (m *Mount) clearAuth(c *mountproto.Client) func(*proto.CSVResponse) {
	return func(resp *proto.CSVResponse) {
		if resp == nil || resp.Malformed || resp.Result != mountproto.ResultOK || len(resp.Fields) != 0 {
			return
		}
		m.mu.Lock()
		if m.conn != c {
			m.mu.Unlock()
			return
		}
		m.authID[0], m.authID[1] = 0, 0
		m.mu.Unlock()
	}
}

// currentAuthIDs returns the current per-axis authorization identities for the
// given client, or 0/0 when it is no longer the current session.
func (m *Mount) currentAuthIDs(c *mountproto.Client) (ra, dec uint32) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.conn != c {
		return 0, 0
	}
	return m.authID[0], m.authID[1]
}

// applyRenewalOutcome applies a MOVE_AXIS_RENEW outcome inside the transport's
// serialized boundary (the post-response hook). It validates the response
// structurally (result ok, not malformed, two valid outcome fields) and applies
// per-axis compare-and-apply bound to the originating session: an
// INVALID_AUTHORIZATION clears the axis only if the stored identity still equals
// the one that was sent, so a stale outcome can neither erase a newer
// authorization nor resurrect a terminated one, and cannot touch a replacement
// session. A rejected obsolete axis never prevents renewal of the still-valid axis.
func (m *Mount) applyRenewalOutcome(c *mountproto.Client, raSent, decSent uint32, resp *proto.CSVResponse) {
	if resp == nil || resp.Malformed || resp.Result != mountproto.ResultOK || len(resp.Fields) != 2 {
		return
	}
	raOut, decOut, ok := mountproto.RenewOutcomes(resp.Fields)
	if !ok {
		return
	}
	m.mu.Lock()
	if m.conn != c {
		m.mu.Unlock()
		return
	}
	if raOut == mountproto.ResultInvalidAuthorization && m.authID[0] == raSent {
		m.authID[0] = 0
	}
	if decOut == mountproto.ResultInvalidAuthorization && m.authID[1] == decSent {
		m.authID[1] = 0
	}
	m.mu.Unlock()
}
