package pec

import (
	"fmt"
	"math"
	"os"
	"testing"
)

// synthInterval builds n observations whose cumulative signed correction
// displacement reconstructs (causally) to the disturbance
//   D(theta) = drift*theta + Σ_k A_k sin(2π theta/(fund/k) + ψ_k),
// where amps[k-1] is harmonic k's amplitude (0 = unused). The correction opposes the
// disturbance change; VelocityDps is chosen so that
// velocity_dps * duration_ms/1000 * 3600 = the per-step displacement.
func synthInterval(fundDeg float64, amps, phases []float64, drift float64, n int, noise float64, seed int64) []Observation {
	rng := newTestRand(seed)
	const spanDeg = 30.0
	obs := make([]Observation, n)
	prev := 0.0
	for i := range obs {
		th := spanDeg * float64(i) / float64(n-1)
		d := drift * th
		for k, A := range amps {
			if A == 0 {
				continue
			}
			d += A * math.Sin(2*math.Pi*th/(fundDeg/float64(k+1)) + phases[k])
		}
		delta := -(d - prev)
		prev = d
		v := delta / (0.1 * 3600.0)
		if noise > 0 {
			v += rng() * noise
		}
		obs[i] = Observation{
			PhaseDeg:    th,
			VelocityDps: v,
			DurationMs:  100,
			ElapsedMs:   int64(i) * 1000,
			PierSide:    "west",
			BootID:      1,
			Tracking:    true,
			Uncertain:   false,
		}
	}
	return obs
}

func newTestRand(seed int64) func() float64 {
	var s uint64 = uint64(seed) + 0x9e3779b97f4a7c15
	return func() float64 {
		s ^= s << 13
		s ^= s >> 7
		s ^= s << 17
		return (float64(s%100000)/100000.0 - 0.5) * 2.0
	}
}

// synthDisturbance builds a disturbance signal d over theta with the given harmonic
// amplitudes (amps[k-1] is harmonic k), a linear drift, and white noise added directly
// to the disturbance estimate (the realistic "noise floor" a weak fundamental must
// survive). It exercises discovery against a weak fundamental that sits below the
// full-fit residual floor, unlike synthInterval whose velocity noise integrates away.
func synthDisturbance(fundDeg float64, amps, phases []float64, drift, noise float64, n int, seed int64) (theta, d []float64) {
	rng := newTestRand(seed)
	const spanDeg = 30.0
	theta = make([]float64, n)
	d = make([]float64, n)
	for i := range d {
		th := spanDeg * float64(i) / float64(n-1)
		theta[i] = th
		d[i] = drift * th
		for k, A := range amps {
			if A != 0 {
				d[i] += A * math.Sin(2*math.Pi*th/(fundDeg/float64(k+1)) + phases[k])
			}
		}
		if noise > 0 {
			d[i] += rng() * noise
		}
	}
	return theta, d
}

func near(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestCausalReconstruction(t *testing.T) {
	// Three pulses 1 s apart, each requested 100 ms. Displacements:
	//   pulse 0: +0.1 dps · 0.1 s · 3600 = +36", pulse 1: −72", pulse 2: +36".
	// Causal reconstruction applies a pulse's displacement to the NEXT observation.
	obs := []Observation{
		{PhaseDeg: 0, VelocityDps: 0.1, DurationMs: 100, ElapsedMs: 0, PierSide: "west", BootID: 1, Tracking: true},
		{PhaseDeg: 1, VelocityDps: -0.2, DurationMs: 100, ElapsedMs: 1000, PierSide: "west", BootID: 1, Tracking: true},
		{PhaseDeg: 2, VelocityDps: 0.1, DurationMs: 100, ElapsedMs: 2000, PierSide: "west", BootID: 1, Tracking: true},
	}
	_, d, _, _ := reconstruct(obs, 0)
	if d[0] != 0 {
		t.Fatalf("d[0] = %v, want 0 (a correction never applies to its own position)", d[0])
	}
	if !near(d[1], -36, 1e-9) {
		t.Fatalf("d[1] = %v, want -36 (one-frame causal delay, opposed sign)", d[1])
	}
	if !near(d[2], 36, 1e-9) {
		t.Fatalf("d[2] = %v, want 36 (cumulative of the two preceding corrections)", d[2])
	}
}

func TestSyntheticHarmonicRecovery(t *testing.T) {
	fund := 3.574
	amps := []float64{16, 8, 0, 4} // harmonics 1/2/4
	phases := []float64{0.3, 1.1, 0, 2.0}
	obs := synthInterval(fund, amps, phases, 5.0, 3000, 0, 1)

	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	if !near(r.FundamentalDeg, fund, 0.01*fund) {
		t.Fatalf("fundamental = %.4f, want %.4f", r.FundamentalDeg, fund)
	}
	if len(r.Model.Components) != 3 {
		t.Fatalf("components = %d, want 3 (harmonics 1/2/4)", len(r.Model.Components))
	}
	wantAmps := []float64{16, 8, 4}
	for i, c := range r.Model.Components {
		if !near(c.AmplitudeArcsec, wantAmps[i], 0.1*wantAmps[i]) {
			t.Fatalf("component %d amplitude = %.2f, want %.1f", i, c.AmplitudeArcsec, wantAmps[i])
		}
	}
	if r.Improvement < 0.9 {
		t.Fatalf("improvement = %.3f, want > 0.9", r.Improvement)
	}
}

func TestWeakFundamentalStrongHarmonics(t *testing.T) {
	fund := 3.574
	amps := []float64{2, 10, 0, 8}
	phases := []float64{0.3, 1.1, 0, 2.0}
	obs := synthInterval(fund, amps, phases, 5.0, 3000, 0, 2)

	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	if !near(r.FundamentalDeg, fund, 0.02*fund) {
		t.Fatalf("fundamental = %.4f, want %.4f (weak fundamental rejected)", r.FundamentalDeg, fund)
	}
}

func TestMeanDriftSeparation(t *testing.T) {
	fund := 3.574
	drift := 5.0
	obs := synthInterval(fund, []float64{16, 8}, []float64{0.3, 1.1}, drift, 3000, 0, 3)

	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	if !near(r.MeanDriftPerDeg, drift, 0.05*drift) {
		t.Fatalf("mean drift = %.3f, want %.1f", r.MeanDriftPerDeg, drift)
	}
	for _, c := range r.Model.Components {
		if c.PeriodDeg > r.FundamentalDeg {
			t.Fatalf("unexpected long-period component (drift leaked into PEC): %+v", c)
		}
	}
}

func TestNoiseRobustness(t *testing.T) {
	fund := 3.574
	amps := []float64{16, 8, 0, 4}
	obs := synthInterval(fund, amps, []float64{0.3, 1.1, 0, 2.0}, 5.0, 3000, 0.0002, 4)

	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	for i, c := range r.Model.Components {
		if !near(c.AmplitudeArcsec, []float64{16, 8, 4}[i], 0.2*[]float64{16, 8, 4}[i]) {
			t.Fatalf("component %d amplitude = %.2f (noise)", i, c.AmplitudeArcsec)
		}
	}
}

func TestInsufficientObservations(t *testing.T) {
	obs := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 20, 0, 5)
	if r := Fit(obs, FitOptions{}); r.Sufficient() {
		t.Fatal("insufficient observations reported sufficient")
	}
}

func TestMinimumCycleInvariant(t *testing.T) {
	fund := 3.574
	obs := synthInterval(fund, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 6)
	trainTheta, trainD, _, _ := reconstruct(obs[:1800], 0)
	span := math.Abs(trainTheta[len(trainTheta)-1] - trainTheta[0])

	// The invariant is that the discovered fundamental spans at least the requested
	// cycle count over the window, and stays within the search bounds — asserted
	// directly after refinement rather than assumed from an impossible request.
	for _, mc := range []float64{1, 2, 5} {
		got, ok := discoverFundamental(trainTheta, trainD, span, FitOptions{MinCycles: mc})
		if !ok {
			t.Fatalf("MinCycles=%v: discovery failed", mc)
		}
		if got < 0.2 || got > span/mc {
			t.Fatalf("MinCycles=%v: fundamental %.4f outside bounds [0.2, %.2f]", mc, got, span/mc)
		}
		if span/got < mc*(1-1e-9) {
			t.Fatalf("MinCycles=%v: fundamental %.4f yields %.3f cycles, want ≥ %.0f", mc, got, span/got, mc)
		}
	}

	// A min-cycle count beyond what the span can resolve yields no fundamental.
	if _, ok := discoverFundamental(trainTheta, trainD, span, FitOptions{MinCycles: 1000}); ok {
		t.Fatal("MinCycles=1000: discovery unexpectedly succeeded")
	}
}

func TestFundamentalAmbiguityCanonicalized(t *testing.T) {
	// Harmonics 1/2/4 of 3.574° are also representable as harmonics 2/4/8 of the
	// doubled 7.148°; discovery must canonicalize the doubled representation back to
	// the shorter, statistically supported fundamental.
	fund := 3.574
	obs := synthInterval(fund, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 5.0, 3000, 0, 17)
	trainTheta, trainD, _, _ := reconstruct(obs[:1800], 0)
	span := math.Abs(trainTheta[len(trainTheta)-1] - trainTheta[0])
	got, ok := discoverFundamental(trainTheta, trainD, span, FitOptions{})
	if !ok {
		t.Fatal("discovery failed")
	}
	if !near(got, fund, 0.02*fund) {
		t.Fatalf("fundamental = %.4f, want ≈%.4f (doubled representation not canonicalized)", got, fund)
	}
}

func TestGenuineLongFundamentalPreserved(t *testing.T) {
	// A fundamental of 7.0° with several supported harmonics (gcd 1) must not be
	// collapsed to a shorter submultiple, which would miss the 7.0° component.
	fund := 7.0
	amps := []float64{16, 12, 8, 5, 3} // harmonics 1..5, gcd 1
	phases := []float64{0.3, 1.1, 2.0, 0.5, 1.5}
	obs := synthInterval(fund, amps, phases, 5.0, 3000, 0, 18)

	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	if !near(r.FundamentalDeg, fund, 0.02*fund) {
		t.Fatalf("fundamental = %.4f, want ≈%.4f (genuine long fundamental collapsed)", r.FundamentalDeg, fund)
	}
}

func TestWeakFundamentalNotCollapsed(t *testing.T) {
	// A weak fundamental (8.78″) with strong harmonics (13.01″/16.40″) under enough
	// white noise that the fundamental sits below the full-fit residual floor. Before
	// CP4.2.4a the full noise-relative floor dropped the fundamental harmonic and
	// canonicalFamily collapsed the fundamental to its sub-multiple (discarding the
	// supported long-period component); now the fundamental clears a lower
	// noise-relative floor and is retained.
	fund := 3.5666
	theta, d := synthDisturbance(fund, []float64{8.78, 13.01, 0, 16.40}, []float64{0.3, 1.1, 0, 2.0}, 5.0, 18.0, 3000, 20)
	span := math.Abs(theta[len(theta)-1] - theta[0])

	got, ok := discoverFundamental(theta, d, span, FitOptions{})
	if !ok {
		t.Fatal("discovery failed")
	}
	if !near(got, fund, 0.02*fund) {
		t.Fatalf("fundamental = %.4f, want ≈%.4f (weak fundamental collapsed to a sub-multiple)", got, fund)
	}
}

func TestNoisyEvenHarmonicsNotLengthened(t *testing.T) {
	// A genuinely even-only family — harmonics 1/2 of 1.7833° (i.e. 2/4 of 3.5666°)
	// under noise — must not be given a spurious longer fundamental by the fundamental
	// exemption. The doubled 3.5666° candidate's k=1 is sub-harmonic leakage and must
	// stay below the (lower) fundamental floor.
	fund := 1.7833
	theta, d := synthDisturbance(fund, []float64{13.01, 16.40}, []float64{0.3, 1.1}, 5.0, 4.0, 3000, 30)
	span := math.Abs(theta[len(theta)-1] - theta[0])

	got, ok := discoverFundamental(theta, d, span, FitOptions{})
	if !ok {
		t.Fatal("discovery failed")
	}
	if !near(got, fund, 0.05*fund) {
		t.Fatalf("fundamental = %.4f, want ≈%.4f (unsupported longer fundamental introduced)", got, fund)
	}
}

func TestRejectsInvalidObservations(t *testing.T) {
	base := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 300, 0, 7)
	cases := []struct {
		name string
		mut  func([]Observation)
	}{
		{"uncertain reference", func(o []Observation) { o[10].Uncertain = true }},
		{"no tracking", func(o []Observation) { o[10].Tracking = false }},
		{"pier change", func(o []Observation) { o[10].PierSide = "east" }},
		{"unknown pier side", func(o []Observation) { o[0].PierSide = "unknown" }},
		{"boot change", func(o []Observation) { o[10].BootID = 2 }},
		{"non-chronological", func(o []Observation) { o[10], o[9] = o[9], o[10] }},
		{"equal elapsed", func(o []Observation) { o[10].ElapsedMs = o[9].ElapsedMs }},
		{"phase reversal", func(o []Observation) { o[10].PhaseDeg = o[9].PhaseDeg - 5 }},
	}
	for _, tc := range cases {
		o := append([]Observation(nil), base...)
		tc.mut(o)
		if r := Fit(o, FitOptions{}); r.Sufficient() {
			t.Fatalf("%s: invalid observations reported sufficient", tc.name)
		}
	}
}

func TestRejectsNonFiniteObservations(t *testing.T) {
	base := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 300, 0, 8)
	cases := []struct {
		name string
		mut  func([]Observation)
	}{
		{"NaN phase", func(o []Observation) { o[10].PhaseDeg = math.NaN() }},
		{"Inf velocity", func(o []Observation) { o[10].VelocityDps = math.Inf(1) }},
	}
	for _, tc := range cases {
		o := append([]Observation(nil), base...)
		tc.mut(o)
		if r := Fit(o, FitOptions{}); r.Sufficient() {
			t.Fatalf("%s: non-finite observation reported sufficient", tc.name)
		}
	}
}

func TestRejectsNonFiniteOptions(t *testing.T) {
	obs := synthInterval(3.574, []float64{16}, []float64{0.3}, 5.0, 300, 0, 9)
	if r := Fit(obs, FitOptions{MinCycles: math.NaN()}); r.Sufficient() {
		t.Fatal("NaN MinCycles reported sufficient")
	}
	if r := Fit(obs, FitOptions{TrainFraction: math.Inf(1)}); r.Sufficient() {
		t.Fatal("Inf TrainFraction reported sufficient")
	}
}

func TestRejectsFlatSignal(t *testing.T) {
	obs := make([]Observation, 300)
	for i := range obs {
		obs[i] = Observation{PhaseDeg: float64(i) * 0.1, VelocityDps: 0, DurationMs: 0,
			ElapsedMs: int64(i) * 1000, PierSide: "west", BootID: 1, Tracking: true}
	}
	if r := Fit(obs, FitOptions{}); r.Sufficient() {
		t.Fatal("flat signal reported sufficient")
	}
}

func TestRejectsDegradingModel(t *testing.T) {
	// The training half carries a clean harmonic at the 3.574° fundamental; the held-out
	// half carries an unrelated harmonic at a non-harmonic period, so the learned model
	// mispredicts the held-out and the held-out prediction degrades (improvement ≤ 0).
	const fund = 3.574
	obs := synthInterval(fund, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 10)
	// Overwrite the held-out displacement with a different-period sinusoid: the per-step
	// displacement is velocity_dps · 0.1 · 3600, so set the held-out velocity to the
	// (negated) change of A·sin(2π θ/P) over each step.
	const (
		otherPeriod = 2.5
		otherAmp    = 16.0
	)
	for i := 1800; i < len(obs); i++ {
		th := obs[i].PhaseDeg
		pth := obs[i-1].PhaseDeg
		delta := -otherAmp * (math.Sin(2*math.Pi*th/otherPeriod) - math.Sin(2*math.Pi*pth/otherPeriod))
		obs[i].VelocityDps = delta / (0.1 * 3600.0)
	}
	if r := Fit(obs, FitOptions{}); r.Sufficient() {
		t.Fatalf("degrading model reported sufficient: %+v", r)
	}
}

func TestRejectsInsufficientHeldOutCoverage(t *testing.T) {
	fund := 3.574
	obs := synthInterval(fund, []float64{16}, []float64{0.3}, 5.0, 3000, 0, 14)
	// TrainFraction 0.95 leaves a held-out window spanning only ~1.5° < one fundamental
	// cycle, so the validation coverage is insufficient (a fraction of a cycle cannot
	// evidence improvement).
	if r := Fit(obs, FitOptions{TrainFraction: 0.95}); r.Sufficient() {
		t.Fatalf("insufficient held-out coverage reported sufficient: %+v", r)
	}
}

func TestTrainingIsolation(t *testing.T) {
	fund := 3.574
	base := synthInterval(fund, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 5.0, 3000, 0, 11)
	modified := append([]Observation(nil), base...)
	// Corrupt the held-out displacement with an unrelated periodic signal, enough that
	// the second fit is rejected (held-out prediction not improved) — the learned model
	// must nevertheless be identical, because it is fit on training data only.
	const (
		otherPeriod = 2.5
		otherAmp    = 16.0
	)
	for i := 1800; i < len(modified); i++ {
		th := modified[i].PhaseDeg
		pth := modified[i-1].PhaseDeg
		delta := -otherAmp * (math.Sin(2*math.Pi*th/otherPeriod) - math.Sin(2*math.Pi*pth/otherPeriod))
		modified[i].VelocityDps = delta / (0.1 * 3600.0)
	}

	a := Fit(base, FitOptions{})
	b := Fit(modified, FitOptions{})
	if !a.Sufficient() {
		t.Fatalf("clean fit insufficient: %v", a.Reasons)
	}
	if b.Sufficient() {
		t.Fatalf("corrupted fit unexpectedly sufficient: %+v", b)
	}
	// The learned model (fundamental + retained components) is isolated from held-out
	// data, so it must be identical even though the corrupted held-out makes b unusable.
	if !near(a.FundamentalDeg, b.FundamentalDeg, 1e-9) {
		t.Fatalf("fundamental changed with held-out: %v vs %v", a.FundamentalDeg, b.FundamentalDeg)
	}
	if len(a.Model.Components) != len(b.Model.Components) {
		t.Fatalf("component count changed with held-out: %d vs %d",
			len(a.Model.Components), len(b.Model.Components))
	}
	for i := range a.Model.Components {
		ca, cb := a.Model.Components[i], b.Model.Components[i]
		if !near(ca.AmplitudeArcsec, cb.AmplitudeArcsec, 1e-6) ||
			!near(ca.PeriodDeg, cb.PeriodDeg, 1e-6) ||
			!near(ca.PhaseRad, cb.PhaseRad, 1e-6) {
			t.Fatalf("held-out modification changed learned component %d: %+v vs %+v", i, ca, cb)
		}
	}
}

func TestSignConvention(t *testing.T) {
	obs := synthInterval(3.574, []float64{10}, []float64{1.0}, 0, 3000, 0, 12)
	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	if c := r.Model.Components[0]; c.AmplitudeArcsec < 0 {
		t.Fatalf("amplitude = %.2f, want positive", c.AmplitudeArcsec)
	}
}

func TestRecoveredPhaseCausal(t *testing.T) {
	// A genuinely causal fixture (synthInterval sets velocity so the reconstruction is
	// one frame delayed) must recover the injected phase to within the small one-sample
	// lag, not an arbitrary phase.
	fund := 3.574
	const injected = 1.2 // radians
	obs := synthInterval(fund, []float64{16}, []float64{injected}, 0, 3000, 0, 13)

	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	if len(r.Model.Components) != 1 {
		t.Fatalf("components = %d, want 1", len(r.Model.Components))
	}
	got := r.Model.Components[0].PhaseRad
	// Angular difference wrapped to [0, π]; the one-frame lag is ≈ 2π·Δθ/fund ≈ 0.018 rad.
	d := math.Abs(math.Mod(got-injected, 2*math.Pi))
	if d > math.Pi {
		d = 2*math.Pi - d
	}
	if d > 0.1 {
		t.Fatalf("recovered phase = %.4f, want ≈%.4f (wrapped diff %.4f)", got, injected, d)
	}
}

func TestComponentRepresentation(t *testing.T) {
	obs := synthInterval(3.574, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 5.0, 3000, 0, 13)
	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	for _, c := range r.Model.Components {
		if c.AmplitudeArcsec < 0 || c.PeriodDeg < minPeriodDeg || math.IsNaN(c.PhaseRad) || math.IsInf(c.PhaseRad, 0) {
			t.Fatalf("invalid component: %+v", c)
		}
	}
	if r.Envelope <= 0 {
		t.Fatalf("envelope = %v, want > 0", r.Envelope)
	}
	if r.MaxGain <= 0 || r.MaxGain > 1 {
		t.Fatalf("max gain = %v, want in (0,1]", r.MaxGain)
	}
}

func TestAccurateMetrics(t *testing.T) {
	fund := 3.574
	obs := synthInterval(fund, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 5.0, 3000, 0, 14)

	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	if r.TrainingRMS > 0.5 {
		t.Fatalf("training RMS = %.3f, want ≈0 for a clean fit", r.TrainingRMS)
	}
	if r.HeldOutRMS >= r.HeldOutBaseRMS {
		t.Fatalf("held-out RMS %.3f not below base %.3f", r.HeldOutRMS, r.HeldOutBaseRMS)
	}
	// The envelope equals the retained components' aggregate derivative at full gain.
	var env float64
	for _, c := range r.Model.Components {
		env += (c.AmplitudeArcsec / 3600.0) * (2 * math.Pi / c.PeriodDeg)
	}
	if !near(env, r.Envelope, 1e-9) {
		t.Fatalf("envelope = %v, want %v (retained components)", r.Envelope, env)
	}
	if r.MaxGain*r.Envelope > maxEnvFactor*(1+1e-9) {
		t.Fatalf("max gain %v × envelope %v exceeds %v", r.MaxGain, r.Envelope, maxEnvFactor)
	}
}

func TestEnvelopeOverLimitNotRejected(t *testing.T) {
	// Large amplitudes push the full-gain envelope over 0.10; the model must still be
	// reported usable, with a reduced maximum admissible gain (model quality is
	// distinct from admissible compensation gain).
	obs := synthInterval(3.574, []float64{100, 50, 0, 40}, []float64{0.3, 1.1, 0, 2.0}, 0, 3000, 0, 15)

	r := Fit(obs, FitOptions{})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient despite admissible reduced gain: %v", r.Reasons)
	}
	if r.Envelope <= maxEnvFactor {
		t.Fatalf("envelope = %v, want > %v for this test", r.Envelope, maxEnvFactor)
	}
	if r.MaxGain >= 1.0 {
		t.Fatalf("max gain = %v, want < 1", r.MaxGain)
	}
	if r.MaxGain*r.Envelope > maxEnvFactor*(1+1e-9) {
		t.Fatalf("max gain %v × envelope %v exceeds %v", r.MaxGain, r.Envelope, maxEnvFactor)
	}
}

func TestHeldOutNoLeakage(t *testing.T) {
	obs := synthInterval(3.574, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 5.0, 3000, 0, 16)
	r := Fit(obs, FitOptions{TrainFraction: 0.5})
	if !r.Sufficient() {
		t.Fatalf("fit insufficient: %v", r.Reasons)
	}
	if r.HeldOutRMS <= 0 || r.HeldOutBaseRMS <= 0 {
		t.Fatalf("held-out RMS not computed: %+v", r)
	}
}

func TestRealEvidence(t *testing.T) {
	// The 2026-12-28 H300 field captures are the CP4.2.4a regression evidence: each side
	// must recover the ≈854 s fundamental and its 2nd and 4th harmonics, not collapse to
	// the 427 s sub-harmonic. The 2026-12-27 captures are optional (skipped until the
	// owner restores them under date-specific names).
	required := []struct {
		file     string
		wantFund float64
	}{
		{"../../docs/analysis/pec_session_20261228_west.csv", 3.58},
		{"../../docs/analysis/pec_session_20261228_east.csv", 3.57},
	}
	optional := []struct {
		file     string
		wantFund float64
	}{
		{"../../docs/analysis/pec_session_20261227_west.csv", 3.574},
		{"../../docs/analysis/pec_session_20261227_east.csv", 3.572},
	}
	for _, tc := range required {
		checkRealEvidence(t, tc.file, tc.wantFund, true)
	}
	for _, tc := range optional {
		checkRealEvidence(t, tc.file, tc.wantFund, false)
	}
}

// checkRealEvidence fits one evidence CSV and asserts the fundamental and its 2nd and
// 4th harmonics. A missing required fixture fails; a missing optional fixture is
// skipped (the previous-night captures may not yet be restored).
func checkRealEvidence(t *testing.T, file string, wantFund float64, required bool) {
	t.Helper()
	obs, err := loadCSV(file)
	if err != nil {
		if os.IsNotExist(err) {
			if required {
				t.Fatalf("%s: %v (required evidence missing)", file, err)
			}
			t.Skipf("%s: previous-night evidence not present", file)
		}
		t.Fatalf("%s: %v (malformed evidence)", file, err)
	}
	r := Fit(obs, FitOptions{})
	// Report the recovered model and metrics BEFORE the assertions so a failed case
	// still exposes the learned components.
	t.Logf("%s: sufficient=%v fundamental=%.4f° cycles=%.1f obs=%d components=%d pier=%s reasons=%v",
		file, r.Sufficient(), r.FundamentalDeg, r.Coverage.Cycles, r.Coverage.Observations,
		len(r.Model.Components), r.Coverage.PierSide, r.Reasons)
	for i, c := range r.Model.Components {
		t.Logf("  component %d: A=%.3f″ P=%.4f° φ=%.4f rad", i,
			c.AmplitudeArcsec, c.PeriodDeg, c.PhaseRad)
	}
	t.Logf("  trainRMS=%.3f baseRMS=%.3f heldRMS=%.3f improvement=%.3f maxGain=%.3f envelope=%.4f drift=%.4f",
		r.TrainingRMS, r.HeldOutBaseRMS, r.HeldOutRMS, r.Improvement, r.MaxGain,
		r.Envelope, r.MeanDriftPerDeg)

	if !r.Sufficient() {
		t.Fatalf("%s: fit insufficient: %v", file, r.Reasons)
	}
	if !near(r.FundamentalDeg, wantFund, 0.05*wantFund) {
		t.Fatalf("%s: fundamental = %.4f, want ≈%.4f", file, r.FundamentalDeg, wantFund)
	}
	if r.Improvement <= 0 {
		t.Fatalf("%s: improvement = %.3f, want > 0", file, r.Improvement)
	}
	// The model must retain the fundamental and its 2nd and 4th harmonics.
	for _, period := range []float64{r.FundamentalDeg, r.FundamentalDeg / 2, r.FundamentalDeg / 4} {
		if !hasComponentPeriod(r.Model.Components, period, 0.02) {
			t.Fatalf("%s: missing component at period ≈%.4f° in %+v", file, period, r.Model.Components)
		}
	}
}

// hasComponentPeriod reports whether any component's period is within tol (relative) of
// period.
func hasComponentPeriod(comps []Component, period, tol float64) bool {
	for _, c := range comps {
		if math.Abs(c.PeriodDeg-period) <= tol*period {
			return true
		}
	}
	return false
}

// loadCSV parses a capture CSV via ParseCSV and requires it to be a single continuous
// interval (the West/East evidence CSVs are). It returns an error on any malformed
// evidence; only a genuinely absent file yields os.ErrNotExist (the caller decides
// whether it is optional).
func loadCSV(path string) ([]Observation, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	intervals, err := ParseCSV(f)
	if err != nil {
		return nil, err
	}
	if len(intervals) != 1 {
		return nil, fmt.Errorf("capture CSV %s: expected one interval, got %d", path, len(intervals))
	}
	return intervals[0], nil
}

// BenchmarkFit measures the Fit engine on a representative ~3,000-observation capture
// (the West/East session scale). Run with:
//
//	go test -bench=BenchmarkFit -benchmem -run=^$ ./internal/pec/
//
// The dominant cost is the normal-equations arithmetic in the fundamental search
// (200 coarse + 80 refinement candidates, O(n·m²) each with m = 2+2·maxHarmonics),
// not the design-matrix allocations (which are reused).
func BenchmarkFit(b *testing.B) {
	obs := synthInterval(3.574, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 5.0, 3000, 0.0002, 1)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Fit(obs, FitOptions{})
	}
}
