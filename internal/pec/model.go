// Package pec implements the gateway-owned PEC supervised capture and, in later
// checkpoints, the learning algorithm. CP4.2.1 provides capture only: the joint
// harmonic-family fit, phase recovery and validation are ported later.
package pec

import "errors"

// ErrActive is returned when Start is requested while a session is already
// learning or paused (an active capture must never be silently destroyed).
var ErrActive = errors.New("pec session already active")

// ErrInvalidTransition is returned for a lifecycle transition that is invalid in
// the current state (e.g. Pause while idle, Resume while learning).
var ErrInvalidTransition = errors.New("pec invalid lifecycle transition")

// ErrNotStopped is returned when export is requested before the session is stopped.
var ErrNotStopped = errors.New("pec session not stopped")

// State is the supervised learning-session state.
type State uint8

const (
	StateIdle State = iota
	StateLearning
	StatePaused
	StateStopped
)

func (s State) String() string {
	switch s {
	case StateLearning:
		return "learning"
	case StatePaused:
		return "paused"
	case StateStopped:
		return "stopped"
	default:
		return "idle"
	}
}

// Observation is one captured accepted RA PulseGuide request. An accepted request is
// not proof of executed displacement: a pulse may be replaced or interrupted, so the
// recorded duration is the request, not the execution. SendWallClockMs and
// AcceptWallClockMs record the request-send and acceptance wall-clock times (PHD2
// correlation); ElapsedMs is a monotonic elapsed time for numerical analysis.
type Observation struct {
	SendWallClockMs   int64   `json:"send_wall_clock_ms"`   // wall-clock Unix ms at request send
	AcceptWallClockMs int64   `json:"accept_wall_clock_ms"` // wall-clock Unix ms at acceptance
	ElapsedMs         int64   `json:"elapsed_ms"`           // monotonic elapsed ms (numerical analysis)
	PhaseDeg          float64 `json:"phase_deg"`            // mechanical RA (ra_deg) at the pulse
	VelocityDps       float64 `json:"velocity_dps"`         // signed axis velocity (deg/s), requested
	DurationMs        uint32  `json:"duration_ms"`          // requested duration (ms)
	PierSide          string  `json:"pier_side"`            // "east" / "west" / "unknown"
	BootID            uint32  `json:"boot_id"`              // firmware boot identity
	Tracking          bool    `json:"tracking"`             // tracking_maintained at the pulse
	Uncertain         bool    `json:"uncertain"`            // position_uncertain at the pulse
}

// Component mirrors the wire PEC component (amplitude arc-sec, period axis-degrees,
// phase rad). It is the accepted-model shape, populated by the fitting checkpoint.
type Component struct {
	AmplitudeArcsec float64 `json:"amplitude_arcsec"`
	PeriodDeg       float64 `json:"period_deg"`
	PhaseRad        float64 `json:"phase_rad"`
}

// Model is the accepted PEC model. Gain and components are learned; PierSide records
// the learning pier side as metadata (cross-pier compatibility is never assumed).
type Model struct {
	Gain       float64     `json:"gain"`
	Components []Component `json:"components"`
	PierSide   string      `json:"pier_side,omitempty"`
}

// Snapshot is the capture status shown in the UI.
type Snapshot struct {
	State        string `json:"state"`
	Observations int    `json:"observations"`
	Intervals    int    `json:"intervals"`
	SpanSec      int64  `json:"span_sec"`
	PierSide     string `json:"pier_side"`
}
