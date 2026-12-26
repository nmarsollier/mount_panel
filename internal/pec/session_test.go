package pec

import "testing"

func TestLifecycleTransitions(t *testing.T) {
	s := NewSession()
	if s.Snapshot().State != "idle" {
		t.Fatalf("initial state = %q, want idle", s.Snapshot().State)
	}

	// Invalid transitions from idle are rejected.
	if err := s.Pause(); err == nil {
		t.Fatal("Pause from idle accepted")
	}
	if err := s.Resume(); err == nil {
		t.Fatal("Resume from idle accepted")
	}
	if err := s.Stop(); err == nil {
		t.Fatal("Stop from idle accepted")
	}

	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// A repeated Start must not silently destroy an active capture.
	if err := s.Start(); err == nil {
		t.Fatal("Start while learning accepted (active capture destroyed)")
	}

	if err := s.Pause(); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if err := s.Pause(); err == nil {
		t.Fatal("Pause while paused accepted")
	}

	if err := s.Resume(); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if err := s.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := s.Stop(); err == nil {
		t.Fatal("Stop while stopped accepted")
	}

	// Start from stopped is valid.
	if err := s.Start(); err != nil {
		t.Fatalf("Start from stopped: %v", err)
	}
}

func TestIntervalSplit(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	s.Observe(Observation{PierSide: "west", BootID: 1, Tracking: true, SendWallClockMs: 1})
	s.Split()
	s.Observe(Observation{PierSide: "west", BootID: 1, Tracking: true, SendWallClockMs: 2})
	if snap := s.Snapshot(); snap.Intervals != 2 || snap.Observations != 2 {
		t.Fatalf("split: intervals=%d observations=%d, want 2/2", snap.Intervals, snap.Observations)
	}
}

func TestTotalCapacityStops(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxTotalObservations; i++ {
		s.Observe(Observation{Tracking: true, SendWallClockMs: int64(i)})
	}
	if snap := s.Snapshot(); snap.State != "stopped" {
		t.Fatalf("state after capacity = %q, want stopped", snap.State)
	}
	// A further observation is not captured (collection stopped).
	s.Observe(Observation{Tracking: true, SendWallClockMs: int64(maxTotalObservations)})
	if snap := s.Snapshot(); snap.Observations != maxTotalObservations {
		t.Fatalf("observations = %d, want %d (data preserved, no overrun)",
			snap.Observations, maxTotalObservations)
	}
}

func TestFinalizePreserves(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	s.Observe(Observation{Tracking: true, SendWallClockMs: 1})
	s.Finalize()
	if snap := s.Snapshot(); snap.State != "stopped" || snap.Observations != 1 {
		t.Fatalf("finalize: state=%q observations=%d, want stopped/1",
			snap.State, snap.Observations)
	}
	// Finalize is idempotent and does not resume automatically.
	s.Finalize()
	if snap := s.Snapshot(); snap.State != "stopped" {
		t.Fatalf("second finalize: state = %q, want stopped", snap.State)
	}
}

func TestObserveStampsElapsed(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	s.Observe(Observation{Tracking: true, SendWallClockMs: 1000})
	if snap := s.Snapshot(); snap.Observations != 1 {
		t.Fatalf("observations = %d, want 1", snap.Observations)
	}
	iv := s.Intervals()
	if len(iv) != 1 || len(iv[0]) != 1 || iv[0][0].ElapsedMs < 0 {
		t.Fatalf("elapsed not stamped: %+v", iv)
	}
}

func TestBootIDBoundarySplit(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	s.Observe(Observation{BootID: 1, PierSide: "west", Tracking: true})
	s.Observe(Observation{BootID: 2, PierSide: "west", Tracking: true})
	if got := s.Snapshot().Intervals; got != 2 {
		t.Fatalf("intervals = %d, want 2 (boot-id boundary)", got)
	}
}

func TestPierSideBoundarySplit(t *testing.T) {
	s := NewSession()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	s.Observe(Observation{BootID: 1, PierSide: "west", Tracking: true})
	s.Observe(Observation{BootID: 1, PierSide: "east", Tracking: true})
	if got := s.Snapshot().Intervals; got != 2 {
		t.Fatalf("intervals = %d, want 2 (pier-side boundary)", got)
	}
}
