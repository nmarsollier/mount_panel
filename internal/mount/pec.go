package mount

import (
	"bytes"
	"encoding/csv"
	"strconv"

	"github.com/nmarsollier/mount_panel/internal/pec"
)

// StartPecLearning begins a supervised PEC learning session (capture only). It
// refuses to destroy an active capture, refuses to start without a known mount
// identity (the handshake device_id), and binds the capture to that identity so it
// can never be evaluated or accepted as a different profile. Starting supersedes any
// prior candidate evaluation.
func (m *Mount) StartPecLearning() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	// Supervised learning and authorized PEC are mutually exclusive: never start a
	// capture while PEC is authorized or its compensation state is unresolved.
	if m.pecRT.authorized || m.pecRT.state == pecActWithdrawing || m.pecRT.state == pecActFaulted {
		return invalidOperation("PEC learning refused: PEC authorization active or unresolved")
	}
	id := m.captureIdentityLocked()
	if id.deviceID == "" {
		return errPecNoIdentity
	}
	if err := m.pec.Start(); err != nil {
		return err
	}
	m.pecCaptureID = id
	m.pecEval = nil
	m.pecGen++
	return nil
}

// PausePecLearning excludes an unsuitable span: collection stops and the open
// interval is closed so a later resume never bridges the gap.
func (m *Mount) PausePecLearning() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pec.Pause()
}

// ResumePecLearning resumes collection in a new interval (the pause gap is not
// bridged). It is serialized with EnablePec under opMu so a resume never races a PEC
// authorization, preserving the mutual exclusion.
func (m *Mount) ResumePecLearning() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pecRT.authorized || m.pecRT.state == pecActWithdrawing || m.pecRT.state == pecActFaulted {
		return invalidOperation("PEC learning refused: PEC authorization active or unresolved")
	}
	return m.pec.Resume()
}

// StopPecLearning finalizes the session for inspection and export. The stopped
// session is preserved until the next Start or a disconnect.
func (m *Mount) StopPecLearning() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pec.Stop()
}

// PecStatus returns the supervised capture status for the UI.
func (m *Mount) PecStatus() pec.Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pec.Snapshot()
}

// ExportPecSession returns the captured observations as CSV (header + one row per
// observation, grouped by interval), for offline validation against PHD2 GuideLogs.
// It is allowed only from a stopped capture; the intervals are snapshotted under the
// lock and serialized outside it.
func (m *Mount) ExportPecSession() (string, error) {
	m.mu.RLock()
	if m.pec.State() != pec.StateStopped {
		m.mu.RUnlock()
		return "", pec.ErrNotStopped
	}
	intervals := m.pec.Intervals()
	m.mu.RUnlock()

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{
		"interval", "send_wall_clock_ms", "accept_wall_clock_ms", "elapsed_ms",
		"phase_deg", "velocity_dps", "duration_ms", "pier_side", "boot_id",
		"tracking", "uncertain",
	}); err != nil {
		return "", err
	}
	for i, iv := range intervals {
		for _, o := range iv {
			if err := w.Write([]string{
				strconv.Itoa(i + 1),
				strconv.FormatInt(o.SendWallClockMs, 10),
				strconv.FormatInt(o.AcceptWallClockMs, 10),
				strconv.FormatInt(o.ElapsedMs, 10),
				strconv.FormatFloat(o.PhaseDeg, 'f', 6, 64),
				strconv.FormatFloat(o.VelocityDps, 'f', 9, 64),
				strconv.FormatUint(uint64(o.DurationMs), 10),
				o.PierSide,
				strconv.FormatUint(uint64(o.BootID), 10),
				strconv.FormatBool(o.Tracking),
				strconv.FormatBool(o.Uncertain),
			}); err != nil {
				return "", err
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// pecObserve records an accepted RA pulse. It is called from PulseGuide under opMu;
// it acquires mu only to update the in-memory session (opMu → mu is the existing
// lock order). It never performs fitting or other expensive work. An observation
// taken without maintained tracking or a valid reference is discarded and splits the
// interval, so the next valid observation begins a new interval.
func (m *Mount) pecObserve(o pec.Observation) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !o.Tracking || o.Uncertain {
		m.pec.Split()
		return
	}
	m.pec.Observe(o)
}

// pecSplit marks a lifecycle discontinuity (slew, flip, tracking change, reference
// change) in the active capture, so observations are never bridged across it.
func (m *Mount) pecSplit() {
	m.mu.Lock()
	m.pec.Split()
	m.mu.Unlock()
}

// pierSideLabel maps the ASCOM PierSide (-1 unknown, 0 east, 1 west) to the capture
// vocabulary.
func pierSideLabel(side int) string {
	switch side {
	case 0:
		return "east"
	case 1:
		return "west"
	default:
		return "unknown"
	}
}
