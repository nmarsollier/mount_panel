package pec

import "time"

// maxTotalObservations bounds the whole session so a runaway capture cannot exhaust
// memory. Reaching it stops collection explicitly, preserving the captured data.
const maxTotalObservations = 200000

// Session is the supervised capture state machine plus a bounded, interval-split
// observation buffer. It is not safe for concurrent use; the mount model serializes
// access under its own lock.
type Session struct {
	state        State
	current      []Observation
	intervals    [][]Observation
	monoStart    time.Time // monotonic start reference for ElapsedMs
	total        int
	lastBootID   uint32
	lastPierSide string
	firstEl      int64
	lastEl       int64
}

// NewSession returns an idle session.
func NewSession() *Session {
	return &Session{state: StateIdle}
}

// Start begins a fresh learning session. It refuses to destroy an active capture.
func (s *Session) Start() error {
	if s.state == StateLearning || s.state == StatePaused {
		return ErrActive
	}
	*s = Session{state: StateLearning, monoStart: time.Now()}
	return nil
}

// Pause stops collection; the open interval is closed so a later resume never
// bridges the excluded span.
func (s *Session) Pause() error {
	if s.state != StateLearning {
		return ErrInvalidTransition
	}
	s.closeCurrent()
	s.state = StatePaused
	return nil
}

// Resume continues collection in a new interval (the pause gap is not bridged).
func (s *Session) Resume() error {
	if s.state != StatePaused {
		return ErrInvalidTransition
	}
	s.state = StateLearning
	return nil
}

// Stop finalizes the session for inspection and export.
func (s *Session) Stop() error {
	if s.state != StateLearning && s.state != StatePaused {
		return ErrInvalidTransition
	}
	s.closeCurrent()
	s.state = StateStopped
	return nil
}

// Finalize preserves a captured session across a disconnect: it stops collection
// (if active) without discarding the data. A later Start discards it explicitly.
func (s *Session) Finalize() {
	if s.state == StateLearning || s.state == StatePaused {
		s.closeCurrent()
		s.state = StateStopped
	}
}

// Split closes the open interval and begins a new one, without leaving the learning
// state. It marks a lifecycle discontinuity detected by the mount model's transition
// paths or by the observation-level BootID/PierSide boundary.
func (s *Session) Split() {
	if s.state != StateLearning {
		return
	}
	s.closeCurrent()
}

// State returns the current lifecycle state.
func (s *Session) State() State {
	return s.state
}

// Observe appends an accepted RA request while learning, stamping the monotonic
// elapsed time, splitting on a BootID/PierSide boundary, and enforcing the total
// limit.
func (s *Session) Observe(o Observation) {
	if s.state != StateLearning {
		return
	}
	o.ElapsedMs = time.Since(s.monoStart).Milliseconds()
	if s.total == 0 {
		s.firstEl = o.ElapsedMs
	}
	if s.total > 0 && (o.BootID != s.lastBootID || o.PierSide != s.lastPierSide) {
		s.closeCurrent()
	}
	s.current = append(s.current, o)
	s.lastBootID = o.BootID
	s.lastPierSide = o.PierSide
	s.lastEl = o.ElapsedMs
	s.total++
	if s.total >= maxTotalObservations {
		s.closeCurrent()
		s.state = StateStopped
	}
}

func (s *Session) closeCurrent() {
	if len(s.current) == 0 {
		return
	}
	s.intervals = append(s.intervals, s.current)
	s.current = nil
}

// Snapshot returns the capture status.
func (s *Session) Snapshot() Snapshot {
	snap := Snapshot{
		State:        s.state.String(),
		Observations: s.total,
		Intervals:    len(s.intervals),
		SpanSec:      s.spanSec(),
		PierSide:     s.lastPierSide,
	}
	if len(s.current) > 0 {
		snap.Intervals++
	}
	return snap
}

func (s *Session) spanSec() int64 {
	if s.total == 0 {
		return 0
	}
	return (s.lastEl - s.firstEl) / 1000
}

// Intervals returns the captured intervals, including the current open one, for CSV
// export.
func (s *Session) Intervals() [][]Observation {
	out := make([][]Observation, 0, len(s.intervals)+1)
	out = append(out, s.intervals...)
	if len(s.current) > 0 {
		out = append(out, s.current)
	}
	return out
}
