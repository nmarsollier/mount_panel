package pec

import (
	"math"
	"sort"
)

// defaultInitialGain is the intended partial-compensation gain when the operator
// has not selected one; it is bounded by the recomputed firmware envelope.
const defaultInitialGain = 0.5

// minPhaseConfidence is the floor below which a recovered phase is rejected as
// ambiguous: the best minimum is not clearly better than a distinct alternative.
const minPhaseConfidence = 0.2

// PhaseOptions configures the shared-phase recovery and its pre-activation
// validation. Zero values select the defaults, which are deliberately short so a
// recovery succeeds as soon as sufficient evidence exists (no fixed two-hour
// window). Both the recovery and the independent validation coverage are
// configurable.
type PhaseOptions struct {
	TrainFraction       float64 // fraction of the interval used as the recovery prefix (0 = default 0.5)
	MinObservations     int     // minimum observations in the recovery prefix
	MinCycles           float64 // minimum fundamental cycles in the recovery prefix
	MinValidationCycles float64 // minimum fundamental cycles in the validation window
	InitialGain         float64 // intended initial gain (default 0.5, bounded by the envelope)
}

func (o PhaseOptions) defaulted() PhaseOptions {
	if o.TrainFraction <= 0 || o.TrainFraction >= 1 {
		o.TrainFraction = 0.5
	}
	if o.MinObservations <= 0 {
		o.MinObservations = 100
	}
	if o.MinCycles <= 0 {
		o.MinCycles = 0.5
	}
	if o.MinValidationCycles <= 0 {
		o.MinValidationCycles = 0.5
	}
	if o.InitialGain <= 0 || o.InitialGain > 1 {
		o.InitialGain = defaultInitialGain
	}
	return o
}

// validatePhaseOptions rejects non-finite options, which defaulted() would otherwise
// pass through because NaN fails the `<= 0` comparison.
func validatePhaseOptions(o PhaseOptions) []string {
	var reasons []string
	if !finite(o.TrainFraction) || !finite(o.MinCycles) || !finite(o.MinValidationCycles) || !finite(o.InitialGain) {
		reasons = append(reasons, "non-finite phase options")
	}
	return reasons
}

// PhaseCoverage describes the coverage of the recovery prefix and the disjoint
// validation window.
type PhaseCoverage struct {
	Observations     int     `json:"observations"`
	SpanSec          float64 `json:"span_sec"`          // total interval span
	PrefixSpanSec    float64 `json:"prefix_span_sec"`   // recovery prefix span
	PrefixCycles     float64 `json:"prefix_cycles"`
	ValidationCycles float64 `json:"validation_cycles"`
	PierSide         string  `json:"pier_side"`
}

// PhaseResult is the outcome of shared-phase recovery and pre-activation
// validation. Every metric describes the reconstructed correction demand (the
// negated cumulative correction), never measured guiding performance.
type PhaseResult struct {
	PhaseRad            float64       `json:"phase_rad"`             // recovered shared shift (rad, [0, 2π))
	Components          []Component   `json:"components"`           // model with shifted phases ψ_k + k·shift
	Coverage            PhaseCoverage `json:"coverage"`
	Envelope            float64       `json:"envelope"`             // recomputed firmware derivative envelope
	MaxGain             float64       `json:"max_gain"`             // recomputed admissible maximum gain
	Gain                float64       `json:"gain"`                 // intended initial gain (≤ MaxGain)
	BaseRMS             float64       `json:"base_rms"`             // validation uncorrected periodic RMS (arcsec)
	ValidationRMS       float64       `json:"validation_rms"`       // validation corrected periodic RMS at Gain (arcsec)
	Improvement         float64       `json:"improvement"`          // held-out improvement at Gain
	Gain50              float64       `json:"gain_50"`              // held-out improvement at 50% gain
	FullGainImprovement float64       `json:"full_gain_improvement"` // held-out improvement at full gain
	Confidence          float64       `json:"confidence"`           // 1 = unique minimum, 0 = fully ambiguous
	EarliestRecoverySec float64       `json:"earliest_recovery_sec"` // shortest supported prefix (seconds)
	Reasons             []string      `json:"reasons,omitempty"`
}

// Sufficient reports whether the recovered phase is usable: no rejection reasons
// and a non-empty recovered component set (a zero-value PhaseResult is not usable).
func (r PhaseResult) Sufficient() bool { return len(r.Reasons) == 0 && len(r.Components) > 0 }

// phaseComponent is one frozen harmonic of the accepted model.
type phaseComponent struct {
	harmonic  int
	amplitude float64
	periodDeg float64
	phase     float64 // stored absolute phase ψ_k
}

// phaseMin is one local minimum of the residual-vs-shift curve.
type phaseMin struct {
	phi float64
	rms float64
}

// RecoverPhase recovers the single shared mechanical-angle shift that best aligns an
// accepted model's periodic prediction with a fresh, continuous RA PulseGuide
// interval collected while PEC is disabled, and validates it on a strictly disjoint
// window. It freezes the learned periods, amplitudes and phases and recovers only the
// shift s: each harmonic's phase becomes ψ_k + k·s. Offset and mean-rate drift are
// nuisance parameters, never part of the periodic correction. The recovered phase is
// transient — a persisted phase reference is never treated as currently valid.
//
// deviceID is the current mount profile identity; the model's learning identity must
// match it, and the interval's pier side must match the model's. The model is never
// mutated.
func RecoverPhase(model AcceptedModel, interval []Observation, deviceID string, opts PhaseOptions) PhaseResult {
	opts = opts.defaulted()
	if r := validatePhaseOptions(opts); len(r) > 0 {
		return PhaseResult{Reasons: r}
	}

	comps, ok := phaseComponents(model.Model, model.FundamentalDeg)
	if !ok {
		return PhaseResult{Reasons: []string{"inconsistent model"}}
	}
	if deviceID == "" || deviceID != model.DeviceID {
		return PhaseResult{Reasons: []string{"device identity mismatch"}}
	}
	if len(interval) == 0 {
		return PhaseResult{Reasons: []string{"no observations"}}
	}
	if interval[0].PierSide != model.Model.PierSide {
		return PhaseResult{Reasons: []string{"pier side mismatch"}}
	}
	if r := validateInterval(interval); len(r) > 0 {
		return PhaseResult{Reasons: r}
	}

	// Recomputed firmware envelope and maximum gain from the frozen components,
	// never trusting the persisted MaxGain alone.
	env := 0.0
	for _, c := range comps {
		env += (c.amplitude / 3600.0) * (2 * math.Pi / c.periodDeg)
	}
	maxGain := 1.0
	if env > maxEnvFactor {
		maxGain = maxEnvFactor / env
	}
	gain := math.Min(opts.InitialGain, maxGain)

	// Causal reconstruction, the same signed mechanical-axis convention as Fit.
	theta, d, _, _ := reconstruct(interval, 0)

	trainN := int(float64(len(interval)) * opts.TrainFraction)
	if trainN < opts.MinObservations || len(interval)-trainN < opts.MinObservations/2 {
		return PhaseResult{Reasons: []string{"insufficient observations for a disjoint recovery/validation split"}}
	}

	res := recoverSplit(comps, model.FundamentalDeg, interval, theta, d, trainN, opts, gain)
	res.Envelope = env
	res.MaxGain = maxGain
	res.Gain = gain
	res.Coverage.Observations = len(interval)
	res.Coverage.PierSide = interval[0].PierSide
	res.Coverage.SpanSec = float64(interval[len(interval)-1].ElapsedMs-interval[0].ElapsedMs) / 1000.0

	// Report the shortest prefix that still yields a successful recovery.
	if res.Sufficient() {
		res.EarliestRecoverySec = earliestRecovery(comps, model.FundamentalDeg, interval, theta, d, opts, gain, trainN)
	}

	// Final numerical validity gate.
	if r := validatePhaseResult(res); len(r) > 0 {
		res.Reasons = append(res.Reasons, r...)
	}
	return res
}

// phaseComponents validates the model's components against the fundamental and
// extracts their harmonic indices. It does not require a k=1 component, but rejects
// non-finite values, non-integer-harmonic periods and duplicate harmonics.
func phaseComponents(model Model, fund float64) ([]phaseComponent, bool) {
	if len(model.Components) == 0 || !finite(fund) || fund <= 0 {
		return nil, false
	}
	comps := make([]phaseComponent, 0, len(model.Components))
	seen := make(map[int]bool)
	for _, c := range model.Components {
		if !finite(c.AmplitudeArcsec) || c.AmplitudeArcsec < 0 ||
			!finite(c.PeriodDeg) || c.PeriodDeg < minPeriodDeg ||
			!finite(c.PhaseRad) {
			return nil, false
		}
		k := int(math.Round(fund / c.PeriodDeg))
		if k < 1 || k > 8 || math.Abs(fund/c.PeriodDeg-float64(k)) > 1e-6 {
			return nil, false
		}
		if seen[k] {
			return nil, false // duplicate harmonic
		}
		seen[k] = true
		comps = append(comps, phaseComponent{
			harmonic: k, amplitude: c.AmplitudeArcsec, periodDeg: c.PeriodDeg, phase: c.PhaseRad,
		})
	}
	return comps, true
}

// recoverSplit recovers the shift from the given prefix and validates it on the
// disjoint validation window. It returns the coverage, phase, confidence and
// validation metrics; envelope/max-gain/gain are set by the caller.
func recoverSplit(comps []phaseComponent, fund float64, interval []Observation, theta, d []float64, prefixN int, opts PhaseOptions, gain float64) PhaseResult {
	res := PhaseResult{}
	prefixTheta, prefixD := theta[:prefixN], d[:prefixN]
	valTheta, valD := theta[prefixN:], d[prefixN:]

	prefixSpan := math.Abs(prefixTheta[len(prefixTheta)-1] - prefixTheta[0])
	valSpan := math.Abs(valTheta[len(valTheta)-1] - valTheta[0])
	res.Coverage.PrefixCycles = prefixSpan / fund
	res.Coverage.ValidationCycles = valSpan / fund
	res.Coverage.PrefixSpanSec = float64(interval[prefixN-1].ElapsedMs-interval[0].ElapsedMs) / 1000.0
	if res.Coverage.PrefixCycles < opts.MinCycles {
		res.Reasons = append(res.Reasons, "insufficient recovery coverage")
		return res
	}
	if res.Coverage.ValidationCycles < opts.MinValidationCycles {
		res.Reasons = append(res.Reasons, "insufficient validation coverage")
		return res
	}

	shift, confidence, _, ok := recoverSharedShift(prefixTheta, prefixD, comps)
	if !ok {
		res.Reasons = append(res.Reasons, "phase recovery failed")
		return res
	}
	res.PhaseRad = shift
	res.Confidence = confidence
	if confidence < minPhaseConfidence {
		res.Reasons = append(res.Reasons, "ambiguous phase recovery")
		return res
	}

	// Shifted absolute phases ψ_k' = ψ_k + k·shift; amplitudes and periods frozen.
	res.Components = make([]Component, len(comps))
	for i, c := range comps {
		res.Components[i] = Component{
			AmplitudeArcsec: c.amplitude,
			PeriodDeg:       c.periodDeg,
			PhaseRad:        c.phase + float64(c.harmonic)*shift,
		}
	}

	// Independent disjoint validation at the intended gain, plus 50% and full gain.
	periodic := predictPeriodic(valTheta, comps, shift)
	res.BaseRMS = detrendRMS(valTheta, valD)
	res.ValidationRMS = detrendRMS(valTheta, correctedSignal(valD, periodic, gain))
	res.Improvement = improvementAt(valTheta, valD, periodic, gain)
	res.Gain50 = improvementAt(valTheta, valD, periodic, 0.5)
	res.FullGainImprovement = improvementAt(valTheta, valD, periodic, 1.0)
	if !finite(res.Improvement) || res.Improvement <= 0 {
		res.Reasons = append(res.Reasons, "no held-out improvement at the intended gain")
	}
	return res
}

// earliestRecovery scans progressively shorter prefixes and returns the shortest
// recovery-prefix duration (seconds) that still yields a successful recovery. It
// reports the earliest supported duration; it never forces a short window to succeed.
func earliestRecovery(comps []phaseComponent, fund float64, interval []Observation, theta, d []float64, opts PhaseOptions, gain float64, trainN int) float64 {
	for _, f := range []float64{0.25, 0.5, 0.75} {
		n := int(float64(trainN) * f)
		if n < opts.MinObservations || len(interval)-n < opts.MinObservations/2 {
			continue
		}
		if r := recoverSplit(comps, fund, interval, theta, d, n, opts, gain); r.Sufficient() {
			return r.Coverage.PrefixSpanSec
		}
	}
	return recoverSplit(comps, fund, interval, theta, d, trainN, opts, gain).Coverage.PrefixSpanSec
}

// recoverSharedShift finds the shared shift s over one full cycle by a coarse grid
// search, then refines each distinct local minimum around its FIXED origin. It
// reports the best shift and a confidence score that reflects how clearly the best
// minimum dominates a distinct alternative (a low score marks an ambiguous phase).
// Offset and linear drift are fitted as nuisance parameters per candidate.
func recoverSharedShift(theta, d []float64, comps []phaseComponent) (shift, confidence, rms float64, ok bool) {
	n := len(theta)
	A := make([][]float64, n)
	for i := range theta {
		A[i] = []float64{1, theta[i]}
	}
	res := make([]float64, n)
	rmsAt := func(s float64) (float64, bool) {
		for i := range theta {
			p := 0.0
			for _, c := range comps {
				p += c.amplitude * math.Sin(2*math.Pi*theta[i]/c.periodDeg + c.phase + float64(c.harmonic)*s)
			}
			res[i] = d[i] - p
		}
		return fitDetrend(A, res)
	}

	// Coarse grid over one full shift cycle.
	const gridN = 720
	gridRms := make([]float64, gridN)
	for i := 0; i < gridN; i++ {
		s := 2 * math.Pi * float64(i) / float64(gridN)
		r, rok := rmsAt(s)
		if !rok {
			return 0, 0, 0, false
		}
		gridRms[i] = r
	}

	// Distinct local minima.
	var mins []phaseMin
	for i := 0; i < gridN; i++ {
		prev := gridRms[(i+gridN-1)%gridN]
		next := gridRms[(i+1)%gridN]
		if gridRms[i] <= prev && gridRms[i] <= next {
			mins = append(mins, phaseMin{2 * math.Pi * float64(i) / float64(gridN), gridRms[i]})
		}
	}
	if len(mins) == 0 {
		return 0, 0, 0, false
	}

	// Refine each local minimum around its FIXED origin (the origin never mutates).
	const refineN = 40
	const step = 2 * math.Pi / gridN
	for i := range mins {
		origin := mins[i].phi
		for j := 0; j < refineN; j++ {
			s := origin + (float64(j)-refineN/2)/refineN*2*step
			if r, rok := rmsAt(s); rok && r < mins[i].rms {
				mins[i] = phaseMin{s, r}
			}
		}
	}

	sort.Slice(mins, func(a, b int) bool { return mins[a].rms < mins[b].rms })

	best := mins[0]
	confidence = 1.0
	for _, m := range mins[1:] {
		if wrapAngle(m.phi, best.phi) > math.Pi/8 {
			// A materially distinct alternative; confidence is its relative margin.
			confidence = 1 - best.rms/m.rms
			if confidence < 0 {
				confidence = 0
			}
			break
		}
	}

	best.phi = math.Mod(best.phi, 2*math.Pi)
	if best.phi < 0 {
		best.phi += 2 * math.Pi
	}
	return best.phi, confidence, best.rms, true
}

// wrapAngle returns the wrapped angular distance between a and b in [0, π].
func wrapAngle(a, b float64) float64 {
	d := math.Abs(math.Mod(a-b, 2*math.Pi))
	if d > math.Pi {
		d = 2*math.Pi - d
	}
	return d
}

// fitDetrend fits offset + linear drift to y using the reused design matrix A and
// returns the residual RMS.
func fitDetrend(A [][]float64, y []float64) (float64, bool) {
	coef, ok := solveLinearLeastSquares(A, y)
	if !ok {
		return 0, false
	}
	return residualRMS(A, coef, y), true
}

// predictPeriodic computes Σ_k A_k·sin(2π θ/P_k + ψ_k + k·shift) at each θ.
func predictPeriodic(theta []float64, comps []phaseComponent, shift float64) []float64 {
	out := make([]float64, len(theta))
	for i, th := range theta {
		for _, c := range comps {
			out[i] += c.amplitude * math.Sin(2*math.Pi*th/c.periodDeg + c.phase + float64(c.harmonic)*shift)
		}
	}
	return out
}

// correctedSignal returns d − gain·periodic.
func correctedSignal(d, periodic []float64, gain float64) []float64 {
	out := make([]float64, len(d))
	for i := range d {
		out[i] = d[i] - gain*periodic[i]
	}
	return out
}

// improvementAt reports the detrended held-out improvement at a given gain.
func improvementAt(theta, d, periodic []float64, gain float64) float64 {
	base := detrendRMS(theta, d)
	if base <= 1e-9 {
		return 0
	}
	return 1 - detrendRMS(theta, correctedSignal(d, periodic, gain))/base
}

// validatePhaseResult is the last gate before Sufficient(): every reported metric and
// recovered component must be finite and in range.
func validatePhaseResult(r PhaseResult) []string {
	var reasons []string
	if len(r.Components) == 0 {
		reasons = append(reasons, "no recovered components")
		return reasons
	}
	if !finite(r.PhaseRad) {
		reasons = append(reasons, "non-finite phase")
	}
	for _, c := range r.Components {
		if !finite(c.AmplitudeArcsec) || c.AmplitudeArcsec < 0 ||
			!finite(c.PeriodDeg) || c.PeriodDeg < minPeriodDeg ||
			!finite(c.PhaseRad) {
			reasons = append(reasons, "non-finite recovered component")
			break
		}
	}
	if !finite(r.Envelope) || r.Envelope < 0 ||
		!finite(r.MaxGain) || r.MaxGain <= 0 || r.MaxGain > 1 ||
		!finite(r.Gain) || r.Gain <= 0 || r.Gain > 1 ||
		!finite(r.BaseRMS) || r.BaseRMS < 0 ||
		!finite(r.ValidationRMS) || r.ValidationRMS < 0 ||
		!finite(r.Improvement) ||
		!finite(r.Gain50) ||
		!finite(r.FullGainImprovement) ||
		!finite(r.Confidence) || r.Confidence < 0 || r.Confidence > 1 {
		reasons = append(reasons, "non-finite phase metric")
	}
	return reasons
}
