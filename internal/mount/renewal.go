package mount

import (
	"time"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// renewalCadence is the nominal interval between admitted renewals (D24). The
// schedule is relative to completion, so round-trip and transport-wait time
// increase the effective interval; 100 ms is not a wire-cadence guarantee.
const renewalCadence = 100 * time.Millisecond

// renewalWorker renews the per-axis MoveAxis authorizations for one session. It is
// a single synchronous goroutine: one combined MOVE_AXIS_RENEW is in flight at a
// time, so no additional in-flight flag is needed. The schedule is re-anchored to
// "now + cadence" after each completion, so a blocking round-trip delays the next
// renewal rather than producing a catch-up burst.
type renewalWorker struct {
	c      *mountproto.Client
	stopCh chan struct{}
	kickCh chan struct{}
}

// ensureRenewal starts (or replaces) the renewal worker for the given client when
// none is running for it, only while that client is still the current session. An
// obsolete session's completion cannot start or replace a replacement session's
// worker. Called after a successful nonzero MOVE_AXIS, outside the transport.
func (m *Mount) ensureRenewal(c *mountproto.Client) {
	m.mu.Lock()
	if m.conn != c {
		m.mu.Unlock()
		return
	}
	if m.renewal == nil || m.renewal.c != c {
		if m.renewal != nil {
			m.renewal.stop()
		}
		w := &renewalWorker{c: c, stopCh: make(chan struct{}), kickCh: make(chan struct{}, 1)}
		m.renewal = w
		go w.run(m)
	}
	m.mu.Unlock()
}

// kickRenewal signals the worker to renew promptly (first-renewal latency). It is
// non-blocking and session-bound: an obsolete session's kick cannot signal a
// replacement session's worker.
func (m *Mount) kickRenewal(c *mountproto.Client) {
	m.mu.RLock()
	w := m.renewal
	ok := m.conn == c && w != nil && w.c == c
	m.mu.RUnlock()
	if !ok {
		return
	}
	select {
	case w.kickCh <- struct{}{}:
	default:
	}
}

// stop signals the worker to exit. Idempotent and non-blocking: it never waits for
// the worker, so disconnect/reconnect never blocks on an obsolete worker.
func (w *renewalWorker) stop() {
	select {
	case <-w.stopCh:
	default:
		close(w.stopCh)
	}
}

func (w *renewalWorker) run(m *Mount) {
	timer := time.NewTimer(renewalCadence)
	defer timer.Stop()

	for {
		select {
		case <-w.stopCh:
			return
		case <-w.kickCh:
			w.renew(m)
			resetTimer(timer, renewalCadence)
		case <-timer.C:
			w.renew(m)
			resetTimer(timer, renewalCadence)
		}
	}
}

// renew issues one combined renewal when any authorization is active and no global
// STOP is pending. The per-axis compare-and-apply outcome is applied inside the
// transport's serialized boundary (the post-response hook), bound to the sent
// authorization identities and the originating session. It skips rather than
// errors when there is nothing to renew or while a STOP is pending.
func (w *renewalWorker) renew(m *Mount) {
	if sessionDead(w.c) || !m.current(w.c) || m.stopPending() {
		return
	}
	ra, dec := m.currentAuthIDs(w.c)
	if ra == 0 && dec == 0 {
		return
	}
	_, _, err := w.c.MoveAxisRenew(ra, dec, mountproto.RequestHooks{
		Admit: func() error {
			if sessionDead(w.c) || !m.current(w.c) || m.stopPending() {
				return errIntentInvalidated
			}
			return nil
		},
		OnResponse: func(resp *proto.CSVResponse) {
			m.applyRenewalOutcome(w.c, ra, dec, resp)
		},
	})
	if err != nil {
		// A local admission veto (errIntentInvalidated/errNotConnected) is not a
		// session failure; handshake_required invalidates the logical session via the
		// established handler; a terminal/ambiguous transport failure tears the
		// session down through c.fail()/watch; a command-level rejection or malformed
		// response leaves the session intact and is retried next tick. No movement is
		// ever reissued here.
		m.onSessionError(w.c, err)
	}
}

// resetTimer re-arms a timer for the full cadence, draining a fired-but-unconsumed
// tick (which can be left behind when a renewal blocks past the timer's deadline,
// e.g. after a kick) so it does not become a catch-up request.
func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}
