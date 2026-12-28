package pec

import (
	"math"
	"testing"
)

// phaseTestModel builds an accepted model from harmonic amplitudes/phases for the
// synthetic phase-recovery tests (amps[k] / phases[k] is harmonic k+1).
func phaseTestModel(fund float64, amps, phases []float64, side string) AcceptedModel {
	var comps []Component
	for k, A := range amps {
		if A == 0 {
			continue
		}
		comps = append(comps, Component{AmplitudeArcsec: A, PeriodDeg: fund / float64(k+1), PhaseRad: phases[k]})
	}
	return AcceptedModel{
		Model:          Model{Gain: 1.0, Components: comps, PierSide: side},
		FundamentalDeg: fund,
		MaxGain:        1.0,
		DeviceID:       "H300",
	}
}

// synthPhaseDecreasing is synthInterval with a monotonically decreasing mechanical
// angle, exercising the negative-progression path of validateInterval.
func synthPhaseDecreasing(fund float64, amps, phases []float64, drift float64, n int) []Observation {
	const spanDeg = 30.0
	obs := make([]Observation, n)
	prev := 0.0
	for i := range obs {
		th := -spanDeg * float64(i) / float64(n-1)
		d := drift * th
		for k, A := range amps {
			if A == 0 {
				continue
			}
			d += A * math.Sin(2*math.Pi*th/(fund/float64(k+1)) + phases[k])
		}
		delta := -(d - prev)
		prev = d
		obs[i] = Observation{
			PhaseDeg: th, VelocityDps: delta / (0.1 * 3600.0), DurationMs: 100,
			ElapsedMs: int64(i) * 1000, PierSide: "west", BootID: 1, Tracking: true,
		}
	}
	return obs
}

func TestPhaseRecoveryKnownShift(t *testing.T) {
	fund := 3.574
	amps := []float64{16, 8, 0, 4} // harmonics 1/2/4
	phases := []float64{0.3, 1.1, 0, 2.0}
	const shift = 0.8 // known shared shift (rad)

	model := phaseTestModel(fund, amps, phases, "west")

	// Fresh observations shifted by `shift`: harmonic k+1's phase moves by (k+1)·shift.
	shifted := make([]float64, len(phases))
	for k := range phases {
		shifted[k] = phases[k] + float64(k+1)*shift
	}
	obs := synthInterval(fund, amps, shifted, 5.0, 3000, 0, 1)

	r := RecoverPhase(model, obs, "H300", PhaseOptions{})
	if !r.Sufficient() {
		t.Fatalf("recovery insufficient: %v", r.Reasons)
	}
	if d := wrapAngle(r.PhaseRad, shift); d > 0.1 {
		t.Fatalf("shift = %.4f, want ≈%.4f (diff %.4f)", r.PhaseRad, shift, d)
	}
	if r.Improvement <= 0.5 {
		t.Fatalf("improvement = %.3f, want > 0.5", r.Improvement)
	}
	if len(r.Components) != len(model.Model.Components) {
		t.Fatalf("components = %d, want %d", len(r.Components), len(model.Model.Components))
	}
	// Amplitudes and periods are preserved; only the absolute phases shift.
	for i := range r.Components {
		if r.Components[i].AmplitudeArcsec != model.Model.Components[i].AmplitudeArcsec ||
			r.Components[i].PeriodDeg != model.Model.Components[i].PeriodDeg {
			t.Fatalf("component %d amplitude/period not preserved: %+v", i, r.Components[i])
		}
	}
}

func TestPhaseRecoveryValidFamilyWithoutFundamental(t *testing.T) {
	// Harmonics 2 and 3 (no k=1): a valid family whose shared shift is still unique
	// (gcd 1), so the recovery must succeed without requiring a k=1 component.
	fund := 3.574
	amps := []float64{0, 8, 4}     // harmonics 2, 3
	phases := []float64{0, 1.1, 0.5} // harmonic 1 unused
	model := phaseTestModel(fund, amps, phases, "west")
	obs := synthInterval(fund, amps, phases, 5.0, 3000, 0, 1)

	r := RecoverPhase(model, obs, "H300", PhaseOptions{})
	if !r.Sufficient() {
		t.Fatalf("recovery insufficient: %v", r.Reasons)
	}
	if r.Confidence < minPhaseConfidence {
		t.Fatalf("confidence = %.3f, want ≥ %.2f (unique shift)", r.Confidence, minPhaseConfidence)
	}
	if r.Improvement <= 0.5 {
		t.Fatalf("improvement = %.3f, want > 0.5", r.Improvement)
	}
}

func TestPhaseRecoveryRejectsAmbiguous(t *testing.T) {
	// Even-only harmonics (2, 4): the shared shift is π-ambiguous (shift and shift+π
	// give the same waveform), so the recovery must reject as unresolved.
	fund := 3.574
	amps := []float64{0, 8, 0, 4} // harmonics 2, 4
	phases := []float64{0, 1.1, 0, 2.0}
	model := phaseTestModel(fund, amps, phases, "west")
	obs := synthInterval(fund, amps, phases, 5.0, 3000, 0, 1)

	r := RecoverPhase(model, obs, "H300", PhaseOptions{})
	if r.Sufficient() {
		t.Fatalf("ambiguous phase reported sufficient: %+v", r)
	}
	if len(r.Reasons) == 0 || r.Reasons[0] != "ambiguous phase recovery" {
		t.Fatalf("reasons = %v, want ambiguous phase recovery", r.Reasons)
	}
}

func TestPhaseRecoveryReducedGain(t *testing.T) {
	// The model amplitude is 2× the observed amplitude: full gain over-corrects (≈0
	// improvement), but the intended 50% gain cancels the disturbance (≈1). A useful
	// reduced-gain correction must not be rejected by full-gain degradation.
	fund := 3.574
	model := phaseTestModel(fund, []float64{32}, []float64{0.3}, "west")
	obs := synthInterval(fund, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 1)

	r := RecoverPhase(model, obs, "H300", PhaseOptions{})
	if !r.Sufficient() {
		t.Fatalf("recovery insufficient: %v", r.Reasons)
	}
	if r.Gain != 0.5 {
		t.Fatalf("intended gain = %v, want 0.5", r.Gain)
	}
	if r.Improvement <= 0.5 {
		t.Fatalf("reduced-gain improvement = %.3f, want > 0.5", r.Improvement)
	}
	if r.FullGainImprovement > 0.2 {
		t.Fatalf("full-gain improvement = %.3f, want ≈0 (over-correction)", r.FullGainImprovement)
	}
}

func TestPhaseRecoveryNegativeProgression(t *testing.T) {
	fund := 3.574
	model := phaseTestModel(fund, []float64{16}, []float64{0.3}, "west")
	obs := synthPhaseDecreasing(fund, []float64{16}, []float64{0.3}, 5.0, 3000)
	r := RecoverPhase(model, obs, "H300", PhaseOptions{})
	if !r.Sufficient() {
		t.Fatalf("negative progression rejected: %v", r.Reasons)
	}
	if r.Improvement <= 0.5 {
		t.Fatalf("improvement = %.3f, want > 0.5", r.Improvement)
	}
}

func TestPhaseRecoveryRejectsInconsistentModel(t *testing.T) {
	model := phaseTestModel(3.574, []float64{16}, []float64{0.3}, "west")
	model.Model.Components[0].PeriodDeg = 1.9 // not an integer harmonic of the fundamental
	obs := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 1)
	if r := RecoverPhase(model, obs, "H300", PhaseOptions{}); r.Sufficient() {
		t.Fatal("inconsistent model reported sufficient")
	}
}

func TestPhaseRecoveryRejectsDuplicateHarmonic(t *testing.T) {
	model := phaseTestModel(3.574, []float64{16}, []float64{0.3}, "west")
	model.Model.Components = append(model.Model.Components, model.Model.Components[0]) // duplicate
	obs := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 1)
	if r := RecoverPhase(model, obs, "H300", PhaseOptions{}); r.Sufficient() {
		t.Fatal("duplicate harmonic reported sufficient")
	}
}

func TestPhaseRecoveryRejectsWrongDevice(t *testing.T) {
	model := phaseTestModel(3.574, []float64{16}, []float64{0.3}, "west")
	obs := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 1)
	if r := RecoverPhase(model, obs, "bft", PhaseOptions{}); r.Sufficient() {
		t.Fatal("wrong device identity reported sufficient")
	}
}

func TestPhaseRecoveryRejectsWrongPierSide(t *testing.T) {
	model := phaseTestModel(3.574, []float64{16}, []float64{0.3}, "west")
	obs := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 1)
	obs[0].PierSide = "east"
	if r := RecoverPhase(model, obs, "H300", PhaseOptions{}); r.Sufficient() {
		t.Fatal("wrong pier side reported sufficient")
	}
}

func TestPhaseRecoveryRejectsNonFinite(t *testing.T) {
	model := phaseTestModel(3.574, []float64{16}, []float64{0.3}, "west")
	obs := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 1)
	if r := RecoverPhase(model, obs, "H300", PhaseOptions{MinCycles: math.NaN()}); r.Sufficient() {
		t.Fatal("NaN option reported sufficient")
	}
	obs[0].PhaseDeg = math.Inf(1)
	if r := RecoverPhase(model, obs, "H300", PhaseOptions{}); r.Sufficient() {
		t.Fatal("non-finite observation reported sufficient")
	}
}

func TestPhaseRecoveryRejectsInsufficientCoverage(t *testing.T) {
	model := phaseTestModel(3.574, []float64{16}, []float64{0.3}, "west")
	obs := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 1)
	if r := RecoverPhase(model, obs, "H300", PhaseOptions{MinCycles: 20}); r.Sufficient() {
		t.Fatal("insufficient recovery coverage reported sufficient")
	}
}

func TestPhaseRecoveryRejectsDegradingValidation(t *testing.T) {
	model := phaseTestModel(3.574, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, "west")
	obs := synthInterval(6.0, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 1)
	if r := RecoverPhase(model, obs, "H300", PhaseOptions{}); r.Sufficient() {
		t.Fatalf("degrading validation reported sufficient: %+v", r)
	}
}

func TestPhaseRecoveryRealEvidence(t *testing.T) {
	cases := []struct {
		file string
		side string
	}{
		{"../../docs/analysis/pec_session_20261228_west.csv", "west"},
		{"../../docs/analysis/pec_session_20261228_east.csv", "east"},
	}
	for _, tc := range cases {
		obs, err := loadCSV(tc.file)
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		// Learn a model on the first half, recover phase on the disjoint second half.
		mid := len(obs) / 2
		fit := Fit(obs[:mid], FitOptions{})
		if !fit.Sufficient() {
			t.Fatalf("%s: fit insufficient: %v", tc.file, fit.Reasons)
		}
		model := AcceptedFrom(fit, "H300", "0.1.0", 1, 12345)

		r := RecoverPhase(model, obs[mid:], "H300", PhaseOptions{})
		// Report diagnostics before the assertions so a failure still exposes them.
		t.Logf("%s: sufficient=%v shift=%.3f rad confidence=%.2f gain=%.2f maxGain=%.2f "+
			"base=%.2f″ val=%.2f″ improvement=%.1f%% gain50=%.1f%% earliest=%.0fs reasons=%v",
			tc.file, r.Sufficient(), r.PhaseRad, r.Confidence, r.Gain, r.MaxGain,
			r.BaseRMS, r.ValidationRMS, r.Improvement*100, r.Gain50*100, r.EarliestRecoverySec, r.Reasons)
		if !r.Sufficient() {
			t.Fatalf("%s: recovery insufficient: %v", tc.file, r.Reasons)
		}
		if r.Improvement <= 0.1 {
			t.Fatalf("%s: improvement = %.3f, want > 0.1", tc.file, r.Improvement)
		}
	}
}
