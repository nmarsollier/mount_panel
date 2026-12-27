package mount

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/pec"
)

// pecTestCaps builds a minimal mount identity for the PEC capture tests.
func pecTestCaps() *mountproto.CapabilitiesResponse {
	return &mountproto.CapabilitiesResponse{DeviceID: "H300", FirmwareVersion: "0.1.0", BootID: 1}
}

// newPecTestMount builds a Mount with a known mount identity (H300) and an isolated
// config file, for the PEC model-management tests.
func newPecTestMount(t *testing.T) *Mount {
	return &Mount{
		configFile:  filepath.Join(t.TempDir(), "config.json"),
		caps:        pecTestCaps(),
		stow:        map[string]StowAxisDeg{},
		pecAccepted: map[string]map[string]pec.AcceptedModel{},
	}
}

// pecSuitableResult builds a sufficient fit result for a pier side.
func pecSuitableResult(side string) pec.FitResult {
	return pec.FitResult{
		Model: pec.Model{Gain: 1.0, PierSide: side, Components: []pec.Component{
			{AmplitudeArcsec: 10, PeriodDeg: 3.5, PhaseRad: 0.5},
		}},
		FundamentalDeg:  3.5,
		Coverage:        pec.Coverage{Observations: 120, SpanDeg: 30, Cycles: 8, PierSide: side},
		MeanDriftPerDeg: 1.0,
		Envelope:        0.02,
		MaxGain:         1.0,
		TrainingRMS:     1.0,
		HeldOutBaseRMS:  10,
		HeldOutRMS:      5,
		Improvement:     0.5,
	}
}

// setPecEval injects a candidate evaluation directly (bypassing the fit).
func setPecEval(m *Mount, gen uint64, deviceID string, cand map[string]pec.FitResult) {
	m.mu.Lock()
	m.pecEval = &pecEval{
		candidate: cand,
		gen:       gen,
		captureID: pecCaptureID{deviceID: deviceID, firmware: "0.1.0", bootID: 1},
	}
	m.mu.Unlock()
}

func TestStartPecLearningRequiresIdentity(t *testing.T) {
	m := NewForTest(nil, 0, true, nil) // no caps → no device identity
	if err := m.StartPecLearning(); err == nil {
		t.Fatal("start without a mount identity accepted")
	}
}

func TestEvaluateRequiresStopped(t *testing.T) {
	m := newPecTestMount(t)
	if _, err := m.EvaluatePec(); err != pec.ErrNotStopped {
		t.Fatalf("evaluate on idle session = %v, want ErrNotStopped", err)
	}
}

func TestEvaluateStoresCandidate(t *testing.T) {
	m := newPecTestMount(t)
	if err := m.StartPecLearning(); err != nil {
		t.Fatal(err)
	}
	m.pecObserve(pec.Observation{Tracking: true, Uncertain: false, PierSide: "west", PhaseDeg: 0})
	if err := m.StopPecLearning(); err != nil {
		t.Fatal(err)
	}
	view, err := m.EvaluatePec()
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	cand, ok := view.Candidate["west"]
	if !ok {
		t.Fatalf("no west candidate in view: %+v", view)
	}
	// One observation is below the minimum: the candidate is present but unsuitable,
	// carrying explicit insufficient-evidence reasons.
	if cand.Sufficient() || len(cand.Reasons) == 0 {
		t.Fatalf("candidate = %+v, want unsuitable with reasons", cand)
	}
}

func TestEvaluateRejectsCrossDeviceCapture(t *testing.T) {
	m := newPecTestMount(t) // capture bound to H300
	if err := m.StartPecLearning(); err != nil {
		t.Fatal(err)
	}
	m.pecObserve(pec.Observation{Tracking: true, Uncertain: false, PierSide: "west", PhaseDeg: 0})
	if err := m.StopPecLearning(); err != nil {
		t.Fatal(err)
	}
	// Reconnect to a different profile: the stopped H300 capture must not be
	// evaluated as a BFT capture.
	m.mu.Lock()
	m.caps = &mountproto.CapabilitiesResponse{DeviceID: "bft", FirmwareVersion: "0.1.0", BootID: 2}
	m.mu.Unlock()
	if _, err := m.EvaluatePec(); err == nil || !strings.Contains(err.Error(), "belongs to device") {
		t.Fatalf("cross-device evaluate = %v, want mismatch error", err)
	}
}

func TestAcceptRejectsNoEvaluation(t *testing.T) {
	m := newPecTestMount(t)
	if err := m.AcceptPec("west"); err == nil {
		t.Fatal("accept without evaluation succeeded")
	}
}

func TestAcceptRejectsStaleGeneration(t *testing.T) {
	m := newPecTestMount(t)
	// A candidate tagged with a stale generation (the session changed since) is
	// never accepted.
	setPecEval(m, m.pecGen+1, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	if err := m.AcceptPec("west"); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale-generation accept = %v, want stale error", err)
	}
}

func TestAcceptRejectsStaleDevice(t *testing.T) {
	m := newPecTestMount(t)
	// A candidate evaluated for a different mount profile is never accepted.
	setPecEval(m, m.pecGen, "bft", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	if err := m.AcceptPec("west"); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale-device accept = %v, want stale error", err)
	}
}

func TestAcceptRejectsUnsuitable(t *testing.T) {
	m := newPecTestMount(t)
	unsuitable := pec.FitResult{Model: pec.Model{}, Reasons: []string{"insufficient observations"}}
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": unsuitable})
	if err := m.AcceptPec("west"); err == nil || !strings.Contains(err.Error(), "unsuitable") {
		t.Fatalf("unsuitable accept = %v, want unsuitable error", err)
	}
}

func TestAcceptRejectsUnknownPierSide(t *testing.T) {
	m := newPecTestMount(t)
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	if err := m.AcceptPec("east"); err == nil {
		t.Fatal("accept for a pier side with no candidate succeeded")
	}
}

func TestAcceptPersistsIndependentPierSide(t *testing.T) {
	m := newPecTestMount(t)
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{
		"east": pecSuitableResult("east"),
		"west": pecSuitableResult("west"),
	})
	if err := m.AcceptPec("east"); err != nil {
		t.Fatalf("accept east: %v", err)
	}
	if err := m.AcceptPec("west"); err != nil {
		t.Fatalf("accept west: %v", err)
	}

	cfg, err := loadConfigFrom(m.configFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Pec["H300"]; got == nil || len(got) != 2 {
		t.Fatalf("persisted PEC models = %+v, want two pier sides", cfg.Pec)
	}
	if cfg.Pec["H300"]["east"].Model.PierSide != "east" || cfg.Pec["H300"]["west"].Model.PierSide != "west" {
		t.Fatalf("pier sides not keyed independently: %+v", cfg.Pec["H300"])
	}
}

func TestAcceptPreservesOtherDevice(t *testing.T) {
	m := newPecTestMount(t)
	m.pecAccepted["bft"] = map[string]pec.AcceptedModel{
		"west": pec.AcceptedFrom(pecSuitableResult("west"), "bft", "0.1.0", 1, 1),
	}
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	if err := m.AcceptPec("west"); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(m.configFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Pec["bft"] == nil || cfg.Pec["bft"]["west"].DeviceID != "bft" {
		t.Fatalf("other device's model lost: %+v", cfg.Pec)
	}
	if cfg.Pec["H300"] == nil || cfg.Pec["H300"]["west"].DeviceID != "H300" {
		t.Fatalf("new device's model not persisted: %+v", cfg.Pec)
	}
}

func TestDiscardClearsCandidateOnly(t *testing.T) {
	m := newPecTestMount(t)
	m.pecAccepted["H300"] = map[string]pec.AcceptedModel{
		"west": pec.AcceptedFrom(pecSuitableResult("west"), "H300", "0.1.0", 1, 1),
	}
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})

	m.DiscardPec()
	if m.pecEval != nil {
		t.Fatal("candidate not cleared")
	}
	if m.pecAccepted["H300"]["west"].DeviceID != "H300" {
		t.Fatal("accepted model modified by discard")
	}
	if err := m.AcceptPec("west"); err == nil {
		t.Fatal("accept after discard succeeded")
	}
}

func TestDiscardBumpsGeneration(t *testing.T) {
	m := newPecTestMount(t)
	before := m.pecGen
	m.DiscardPec()
	if m.pecGen != before+1 {
		t.Fatalf("discard did not bump the generation: %d → %d", before, m.pecGen)
	}
}

func TestPecConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config{
		Pec: map[string]map[string]pec.AcceptedModel{
			"H300": {"west": pec.AcceptedFrom(pecSuitableResult("west"), "H300", "0.1.0", 1, 12345)},
		},
	}
	if err := saveConfigTo(cfg, path); err != nil {
		t.Fatal(err)
	}
	got, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pec == nil || got.Pec["H300"]["west"].LearnedAtMs != 12345 ||
		got.Pec["H300"]["west"].Model.Components[0].AmplitudeArcsec != 10 {
		t.Fatalf("PEC round-trip mismatch: %+v", got.Pec)
	}
}

func TestPecAcceptFailurePreservesAccepted(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := &Mount{
		configFile:  filepath.Join(blocker, "config.json"),
		caps:        &mountproto.CapabilitiesResponse{DeviceID: "H300"},
		stow:        map[string]StowAxisDeg{},
		pecAccepted: map[string]map[string]pec.AcceptedModel{},
	}
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	if err := m.AcceptPec("west"); err == nil {
		t.Fatal("expected persistence failure")
	}
	if len(m.pecAccepted) != 0 {
		t.Fatalf("accepted model changed after failed persist: %+v", m.pecAccepted)
	}
}

func TestAcceptFailurePreservesExistingAccepted(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := &Mount{
		configFile: filepath.Join(blocker, "config.json"),
		caps:       &mountproto.CapabilitiesResponse{DeviceID: "H300"},
		stow:       map[string]StowAxisDeg{},
		pecAccepted: map[string]map[string]pec.AcceptedModel{
			"H300": {"west": pec.AcceptedFrom(pecSuitableResult("west"), "H300", "0.1.0", 1, 1000)},
		},
	}
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	if err := m.AcceptPec("west"); err == nil {
		t.Fatal("expected persistence failure")
	}
	if m.pecAccepted["H300"]["west"].LearnedAtMs != 1000 {
		t.Fatalf("pre-existing accepted model lost after failed replace: %+v", m.pecAccepted)
	}
}

func TestPecModelsViewFilteredByDevice(t *testing.T) {
	m := newPecTestMount(t)
	m.pecAccepted["H300"] = map[string]pec.AcceptedModel{
		"west": pec.AcceptedFrom(pecSuitableResult("west"), "H300", "0.1.0", 1, 1),
	}
	m.pecAccepted["bft"] = map[string]pec.AcceptedModel{
		"east": pec.AcceptedFrom(pecSuitableResult("east"), "bft", "0.1.0", 1, 1),
	}
	view := m.PecModels()
	if view.DeviceID != "H300" {
		t.Fatalf("device id = %q, want H300", view.DeviceID)
	}
	if len(view.Accepted) != 1 || view.Accepted["west"].DeviceID != "H300" {
		t.Fatalf("view accepted = %+v, want only H300 west", view.Accepted)
	}
}

func TestStartPecLearningSupersedesCandidate(t *testing.T) {
	m := newPecTestMount(t)
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	if err := m.StartPecLearning(); err != nil {
		t.Fatal(err)
	}
	if err := m.AcceptPec("west"); err == nil {
		t.Fatal("accept after a new learning session succeeded")
	}
}

func TestBetterCandidatePrefersSuitable(t *testing.T) {
	suitable := pecSuitableResult("west") // Improvement 0.5, 120 observations
	unsuitable := pec.FitResult{Model: pec.Model{}, Reasons: []string{"insufficient observations"}}

	// A suitable result always beats an unsuitable one, regardless of size.
	if !betterCandidate(suitable, unsuitable) {
		t.Fatal("suitable did not beat unsuitable")
	}
	if betterCandidate(unsuitable, suitable) {
		t.Fatal("unsuitable beat suitable")
	}

	// Among suitable results, higher held-out improvement wins.
	low := pecSuitableResult("west")
	low.Improvement = 0.1
	high := pecSuitableResult("west")
	high.Improvement = 0.9
	if !betterCandidate(high, low) {
		t.Fatal("higher improvement did not win")
	}
	if betterCandidate(low, high) {
		t.Fatal("lower improvement won")
	}

	// Among unsuitable results, the one with more observations is kept for diagnostics.
	small := pec.FitResult{Model: pec.Model{}, Reasons: []string{"x"}, Coverage: pec.Coverage{Observations: 10}}
	large := pec.FitResult{Model: pec.Model{}, Reasons: []string{"x"}, Coverage: pec.Coverage{Observations: 50}}
	if !betterCandidate(large, small) {
		t.Fatal("larger unsuitable did not win (diagnostics kept)")
	}
}

func TestPersistedRelativeWaveformPhase(t *testing.T) {
	m := newPecTestMount(t)
	cand := pecSuitableResult("west")
	cand.Model.Components[0].PhaseRad = 1.234 // the relative waveform shape
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": cand})
	if err := m.AcceptPec("west"); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(m.configFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Pec["H300"]["west"].Model.Components[0].PhaseRad; got != 1.234 {
		t.Fatalf("persisted phase = %v, want 1.234 (relative waveform shape preserved)", got)
	}
}

func TestPecModelsHidesCrossDeviceCandidate(t *testing.T) {
	m := newPecTestMount(t) // caps H300
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})
	// Reconnect to a different profile (the synthetic eval survives the change).
	m.mu.Lock()
	m.caps = &mountproto.CapabilitiesResponse{DeviceID: "bft", FirmwareVersion: "0.1.0", BootID: 2}
	m.mu.Unlock()

	view := m.PecModels()
	if view.DeviceID != "bft" {
		t.Fatalf("device id = %q, want bft", view.DeviceID)
	}
	if len(view.Candidate) != 0 {
		t.Fatalf("cross-device candidate exposed as the current device's model: %+v", view.Candidate)
	}
}

func TestAcceptAtomicWithDiscard(t *testing.T) {
	m := newPecTestMount(t)
	setPecEval(m, m.pecGen, "H300", map[string]pec.FitResult{"west": pecSuitableResult("west")})

	var wg sync.WaitGroup
	wg.Add(2)
	errCh := make(chan error, 1)
	go func() { defer wg.Done(); errCh <- m.AcceptPec("west") }()
	go func() { defer wg.Done(); m.DiscardPec() }()
	wg.Wait()
	acceptErr := <-errCh

	// Accept and Discard are serialized by mu, so either the accept committed (and
	// the model persisted) or the discard superseded it (and no model persisted);
	// a torn state must never be observed.
	m.mu.RLock()
	hasModel := len(m.pecAccepted["H300"]) > 0
	m.mu.RUnlock()
	if acceptErr == nil && !hasModel {
		t.Fatal("accept succeeded but no model persisted")
	}
	if acceptErr != nil && hasModel {
		t.Fatal("accept was superseded but a model persisted")
	}
}
