package mount

import (
	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// MoveAxis authorization publication (D30). Under GO-CP2 the optimistic-veto
// machinery (intentEpoch, stopPendingCount, admission hooks) is removed: opMu
// serialization already prevents interleaving, so the authorization publication is
// a direct, session-bound write under opMu, not a transport response hook. The
// m.conn == c guard remains the obsolete-outcome check: a stale operation bound to
// a superseded session can neither overwrite a later replacement nor touch a
// replacement session.

// storeAuth publishes a MOVE_AXIS outcome as the per-axis authorization identity
// (D30): a nonzero velocity stores the wire id as the renewable authorization; a
// zero velocity cancels that axis's authorization. Caller holds opMu.
func (m *Mount) storeAuth(c *mountproto.Client, axis uint8, velocity float64, authID uint32) {
	m.mu.Lock()
	if m.conn != c {
		m.mu.Unlock()
		return
	}
	if velocity == 0 {
		m.authID[axis] = 0
	} else {
		m.authID[axis] = authID
	}
	m.mu.Unlock()
}

// clearAuth clears both per-axis authorization identities after a command that
// terminates the continuous session (STOP, TRACKING_STOP, PARK; firmware
// termination matrix C.5). Caller holds opMu.
func (m *Mount) clearAuth(c *mountproto.Client) {
	m.mu.Lock()
	if m.conn != c {
		m.mu.Unlock()
		return
	}
	m.authID[0], m.authID[1] = 0, 0
	m.mu.Unlock()
}

// currentAuthIDs returns the current per-axis authorization identities for the
// given client, or 0/0 when it is no longer the current session. Caller holds opMu.
func (m *Mount) currentAuthIDs(c *mountproto.Client) (ra, dec uint32) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.conn != c {
		return 0, 0
	}
	return m.authID[0], m.authID[1]
}

// applyRenewalOutcome applies a MOVE_AXIS_RENEW outcome under opMu. The outcomes
// have already been structurally validated by MoveAxisRenew (each is 0 or 13). It
// applies per-axis compare-and-apply bound to the originating session: an
// INVALID_AUTHORIZATION clears the axis only if the stored identity still equals
// the one that was sent, so a stale outcome can neither erase a newer authorization
// nor resurrect a terminated one, and cannot touch a replacement session. A rejected
// obsolete axis never prevents renewal of the still-valid axis.
func (m *Mount) applyRenewalOutcome(c *mountproto.Client, raSent, decSent uint32, raOut, decOut uint8) {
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
