package pec

import (
	"fmt"
	"math"
	"sort"
)

// maxEnvFactor is the firmware's aggregate derivative-envelope bound
// (MOTORS_PEC_MAX_ENV_FACTOR): gain·Σ(A_k/3600)·(2π/P_k) ≤ 0.10.
const maxEnvFactor = 0.10

// minPeriodDeg is the firmware's minimum component period
// (MOTORS_PEC_MIN_PERIOD_DEG): a shorter period is rejected.
const minPeriodDeg = 0.01

// noiseFloorRatio is the minimum component amplitude, relative to the full-harmonic
// residual RMS (the noise floor), for a non-fundamental harmonic to be considered
// "supported". A component smaller than the residual noise is treated as not
// supported, so a longer fundamental cannot be justified by sub-noise harmonics that
// leak in from imperfect drift separation or numerical noise.
const noiseFloorRatio = 1.0

// fundamentalNoiseFloorRatio is the noise-relative floor for the fundamental harmonic
// (k=1) only. It is lower than noiseFloorRatio because the fundamental has the fewest
// independent cycles (the largest relative amplitude uncertainty), so a genuine
// fundamental can sit below the full-fit residual RMS yet still be supported by its
// strong harmonics (e.g. an 8.4″ fundamental under a 10.2″ floor). It is not zero: a
// sub-harmonic leaked by a doubled representation (typically well below the floor,
// e.g. 3.3″ under 7.9″) must never justify a spurious longer fundamental.
const fundamentalNoiseFloorRatio = 0.5

// FitOptions configures the supervised model fit. Zero values select the defaults.
type FitOptions struct {
	MinCycles       float64
	MinObservations int
	MaxComponents   int
	MinAmplitude    float64
	TrainFraction   float64
}

func (o FitOptions) defaulted() FitOptions {
	if o.MinCycles <= 0 {
		o.MinCycles = 2
	}
	if o.MinObservations <= 0 {
		o.MinObservations = 100
	}
	if o.MaxComponents <= 0 || o.MaxComponents > 8 {
		o.MaxComponents = 8
	}
	if o.MinAmplitude <= 0 {
		o.MinAmplitude = 0.5
	}
	if o.TrainFraction <= 0 || o.TrainFraction >= 1 {
		o.TrainFraction = 0.6
	}
	return o
}

// validateOptions rejects non-finite options (NaN/infinite), which defaulted() would
// otherwise pass through because NaN fails the `<= 0` comparison.
func validateOptions(o FitOptions) []string {
	var reasons []string
	if !finite(o.MinCycles) || !finite(o.MinAmplitude) || !finite(o.TrainFraction) {
		reasons = append(reasons, "non-finite fit options")
	}
	return reasons
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// Coverage describes the observation coverage used for the fit.
type Coverage struct {
	Observations int     `json:"observations"`
	SpanDeg      float64 `json:"span_deg"`
	SpanSec      float64 `json:"span_sec"`
	Cycles       float64 `json:"cycles"`
	PierSide     string  `json:"pier_side"`
	Bounded      int     `json:"bounded"`
}

// FitResult is the outcome of a supervised model fit. An empty Reasons slice AND a
// non-empty Model mean the fit produced a usable model. Every metric describes the
// reconstructed correction demand (the negated cumulative correction), a proxy for the
// mechanical disturbance — never measured guiding performance.
//
// Model carries the full-gain (Gain = 1.0) mathematical model; HeldOutRMS and
// Improvement describe the correction at full gain. The achievable compensation at a
// reduced gain (MaxGain < 1) may differ in either direction — full-gain improvement is
// not an upper bound on it — and is resolved only by the deferred gain-selection and
// activation checkpoints.
type FitResult struct {
	Model           Model    `json:"model"`
	FundamentalDeg  float64  `json:"fundamental_deg"`
	Coverage        Coverage `json:"coverage"`
	MeanDriftPerDeg float64  `json:"mean_drift_per_deg"` // mean-rate drift (arcsec per axis degree), separate from PEC
	Envelope        float64  `json:"envelope"`           // derivative envelope at full gain (Σ (A/3600)·(2π/P))
	MaxGain         float64  `json:"max_gain"`           // maximum firmware-admissible gain under the 0.10 envelope (≤ 1)
	TrainingRMS     float64  `json:"training_rms"`       // residual RMS of the retained full-gain model (arcsec)
	HeldOutRMS      float64  `json:"held_out_rms"`       // held-out corrected periodic RMS at full gain (arcsec)
	HeldOutBaseRMS  float64  `json:"held_out_base_rms"`  // held-out uncorrected periodic RMS (arcsec)
	DriftErrorRMS   float64  `json:"drift_error_rms"`    // extrapolated mean-drift error (arcsec)
	Improvement     float64  `json:"improvement"`        // full-gain held-out improvement 1 - HeldOutRMS/HeldOutBaseRMS
	Reasons         []string `json:"reasons,omitempty"`
}

// Sufficient reports whether the fit produced a usable model: no reasons AND a
// non-empty retained component set. A zero-value FitResult (no components, no reasons)
// is therefore not sufficient.
func (r FitResult) Sufficient() bool { return len(r.Reasons) == 0 && len(r.Model.Components) > 0 }

// Fit fits the harmonic-family model to one continuous observation interval (one
// pier side). It reconstructs the cumulative signed correction displacement causally,
// keeps the mean-rate drift separate, discovers the fundamental in axis degrees, fits
// and selects the harmonic components on the training window only, refits the
// retained set on training data, and validates on a strictly disjoint held-out window.
//
// Discontinuous intervals must be passed separately and are never concatenated; East
// and West are fitted independently. The model describes the reconstructed correction
// demand (a proxy), never the measured guide-star error.
func Fit(interval []Observation, opts FitOptions) FitResult {
	res := FitResult{}
	res.Coverage.Observations = len(interval)
	if len(interval) == 0 {
		res.Reasons = append(res.Reasons, "no observations")
		return res
	}
	if r := validateOptions(opts); len(r) > 0 {
		res.Reasons = append(res.Reasons, r...)
		return res
	}
	opts = opts.defaulted()
	res.Coverage.PierSide = interval[0].PierSide
	res.Coverage.SpanSec = float64(interval[len(interval)-1].ElapsedMs-interval[0].ElapsedMs) / 1000.0
	res.Coverage.SpanDeg = math.Abs(interval[len(interval)-1].PhaseDeg - interval[0].PhaseDeg)

	// Input validation: reject (never repair) invalid intervals.
	if r := validateInterval(interval); len(r) > 0 {
		res.Reasons = append(res.Reasons, r...)
		return res
	}
	if len(interval) < opts.MinObservations {
		res.Reasons = append(res.Reasons,
			fmt.Sprintf("insufficient observations: %d < %d", len(interval), opts.MinObservations))
		return res
	}

	trainN := int(float64(len(interval)) * opts.TrainFraction)
	if trainN < opts.MinObservations || len(interval)-trainN < opts.MinObservations/2 {
		res.Reasons = append(res.Reasons, "insufficient observations for a disjoint train/held-out split")
		return res
	}

	// Causal reconstruction: train and held-out reconstructed separately so the
	// training reconstruction never depends on held-out observations.
	trainTheta, trainD, trainBounded, trainFinalCum := reconstruct(interval[:trainN], 0)
	heldTheta, heldD, heldBounded, _ := reconstruct(interval[trainN:], trainFinalCum)
	res.Coverage.Bounded = trainBounded + heldBounded

	if detrendRMS(trainTheta, trainD) < 0.01 {
		res.Reasons = append(res.Reasons, "flat signal (no periodic evidence)")
		return res
	}

	spanTrain := math.Abs(trainTheta[len(trainTheta)-1] - trainTheta[0])
	fund, ok := discoverFundamental(trainTheta, trainD, spanTrain, opts)
	if !ok {
		res.Reasons = append(res.Reasons, "insufficient span for the minimum cycle count")
		return res
	}
	res.FundamentalDeg = fund
	res.Coverage.Cycles = spanTrain / fund

	// The held-out window must span at least one full fundamental cycle so the periodic
	// components are actually exercised in validation; a fraction of a cycle cannot
	// evidence improvement. (Missing PulseGuide commands are "no evidence" — the
	// reconstruction leaves the cumulative flat across a gap — never measured zero
	// disturbance.)
	heldSpan := math.Abs(heldTheta[len(heldTheta)-1] - heldTheta[0])
	if heldSpan < fund {
		res.Reasons = append(res.Reasons, "insufficient held-out angular coverage")
		return res
	}

	// Full harmonic fit (all harmonics) for component significance ordering.
	all := make([]int, opts.MaxComponents)
	for i := range all {
		all[i] = i + 1
	}
	_, _, fullAmps, _, fullRms, ok := fitComponents(trainTheta, trainD, fund, all)
	if !ok {
		res.Reasons = append(res.Reasons, "singular fit")
		return res
	}

	// Select the retained harmonics (improvement-vs-complexity, training data only).
	retained := selectComponents(trainTheta, trainD, fund, fullAmps, fullRms, opts)
	if len(retained) == 0 {
		res.Reasons = append(res.Reasons, "no significant harmonic component")
		return res
	}

	// Refit the retained set on training data only.
	refitOff, refitDrift, refitAmps, refitPhases, refitRms, ok := fitComponents(trainTheta, trainD, fund, retained)
	if !ok {
		res.Reasons = append(res.Reasons, "singular fit")
		return res
	}
	res.MeanDriftPerDeg = refitDrift
	res.TrainingRMS = refitRms

	comps := make([]Component, len(retained))
	for i, k := range retained {
		comps[i] = Component{
			AmplitudeArcsec: refitAmps[i],
			PeriodDeg:       fund / float64(k),
			PhaseRad:        refitPhases[i],
		}
	}
	res.Model = Model{Gain: 1.0, Components: comps, PierSide: res.Coverage.PierSide}

	// Firmware derivative envelope (MOTORS_PEC_MAX_ENV_FACTOR) and the maximum gain
	// that keeps the envelope admissible. An envelope over the limit degrades the
	// admissible gain only; it never rejects an otherwise valid model.
	env := 0.0
	for _, c := range comps {
		env += (c.AmplitudeArcsec / 3600.0) * (2 * math.Pi / c.PeriodDeg)
	}
	res.Envelope = env
	res.MaxGain = 1.0
	if env > maxEnvFactor {
		res.MaxGain = maxEnvFactor / env
	}

	// Held-out validation (CP4.1 methodology): independently project out linear
	// offset/drift from the uncorrected and corrected validation signals, without
	// fitting periodic parameters on validation data.
	periodic := make([]float64, len(heldTheta))
	for i, th := range heldTheta {
		for _, c := range comps {
			periodic[i] += c.AmplitudeArcsec * math.Sin(2*math.Pi*th/c.PeriodDeg+c.PhaseRad)
		}
	}
	corrected := make([]float64, len(heldTheta))
	for i := range heldTheta {
		corrected[i] = heldD[i] - periodic[i]
	}
	res.HeldOutBaseRMS = detrendRMS(heldTheta, heldD)
	res.HeldOutRMS = detrendRMS(heldTheta, corrected)

	// Extrapolated mean-drift error (training drift vs validation-window drift),
	// reported separately from the periodic correction.
	vOff, vDrift, _ := linearFit(heldTheta, heldD)
	extrap := make([]float64, len(heldTheta))
	valDrift := make([]float64, len(heldTheta))
	for i, th := range heldTheta {
		extrap[i] = refitOff + refitDrift*th
		valDrift[i] = vOff + vDrift*th
	}
	res.DriftErrorRMS = rmsDiff(extrap, valDrift)

	if res.HeldOutBaseRMS > 1e-9 {
		res.Improvement = 1 - res.HeldOutRMS/res.HeldOutBaseRMS
	}

	// Final numerical validation: every reported metric and retained component must be
	// finite and within the firmware representation before success is reported (a NaN
	// improvement must not slip past the sign check below).
	if r := validateFitResult(res); len(r) > 0 {
		res.Reasons = append(res.Reasons, r...)
		return res
	}
	if !finite(res.Improvement) || res.Improvement <= 0 {
		res.Reasons = append(res.Reasons, "held-out prediction not improved")
	}

	return res
}

// validateFitResult reports explicit reasons when the result is not a usable model:
// an empty or non-finite component set, a non-finite fundamental, or any non-finite
// metric. It is the last gate before Sufficient() may return true.
func validateFitResult(r FitResult) []string {
	var reasons []string
	if len(r.Model.Components) == 0 {
		reasons = append(reasons, "empty model")
		return reasons
	}
	if !finite(r.FundamentalDeg) || r.FundamentalDeg <= 0 {
		reasons = append(reasons, "non-finite fundamental period")
	}
	for _, c := range r.Model.Components {
		if !finite(c.AmplitudeArcsec) || c.AmplitudeArcsec < 0 ||
			!finite(c.PeriodDeg) || c.PeriodDeg < minPeriodDeg ||
			!finite(c.PhaseRad) {
			reasons = append(reasons, "component outside the firmware representation")
			break
		}
	}
	if !finite(r.Envelope) || r.Envelope < 0 ||
		!finite(r.MaxGain) || r.MaxGain <= 0 || r.MaxGain > 1 ||
		!finite(r.TrainingRMS) || r.TrainingRMS < 0 ||
		!finite(r.HeldOutRMS) || r.HeldOutRMS < 0 ||
		!finite(r.HeldOutBaseRMS) || r.HeldOutBaseRMS < 0 ||
		!finite(r.DriftErrorRMS) || r.DriftErrorRMS < 0 ||
		!finite(r.MeanDriftPerDeg) {
		reasons = append(reasons, "non-finite fit metric")
	}
	return reasons
}

// selectComponents ranks the full-fit harmonics by amplitude (descending) and
// greedily retains the prefix whose training fit minimizes the Bayesian information
// criterion (BIC). BIC rewards residual improvement and charges the two parameters
// each harmonic adds, so a component is retained only when it improves the fit by
// more than its complexity cost; the comparison is against the offset-plus-linear-drift
// (no-harmonic) baseline. A harmonic is considered only when it clears the absolute
// amplitude floor; a non-fundamental harmonic (k > 1) must additionally clear the full
// noise-relative floor (amplitude ≥ fullRms · noiseFloorRatio), while the fundamental
// (k = 1) clears a lower floor (fundamentalNoiseFloorRatio), so sub-noise components
// never define the model. An empty retained set is a valid result.
func selectComponents(theta, d []float64, fund float64, fullAmps []float64, fullRms float64, opts FitOptions) []int {
	n := len(theta)
	order := make([]int, len(fullAmps))
	for i := range order {
		order[i] = i + 1
	}
	sort.Slice(order, func(i, j int) bool { return fullAmps[order[i]-1] > fullAmps[order[j]-1] })

	// Baseline BIC is the offset-plus-linear-drift model (no harmonics): a harmonic is
	// retained only if it improves the fit beyond that drift-only model. An empty
	// retained set is a valid outcome (the caller reports "no significant component").
	bestBIC := bicScore(n, 2, detrendRMS(theta, d))
	var bestSet []int
	cur := make([]int, 0, len(fullAmps))
	for _, k := range order {
		if fullAmps[k-1] < opts.MinAmplitude {
			continue
		}
		// The fundamental harmonic anchors the family: it is retained on a lower
		// noise-relative floor because its fewest cycles give it the largest amplitude
		// uncertainty, but it is never exempt from the noise floor entirely (see
		// fundamentalNoiseFloorRatio).
		ratio := noiseFloorRatio
		if k == 1 {
			ratio = fundamentalNoiseFloorRatio
		}
		if fullAmps[k-1] < ratio*fullRms {
			continue
		}
		cur = append(cur, k)
		_, _, _, _, rms, ok := fitComponents(theta, d, fund, cur)
		if !ok {
			break
		}
		if bic := bicScore(n, 2+2*len(cur), rms); bic < bestBIC {
			bestBIC = bic
			bestSet = append([]int(nil), cur...)
		}
	}
	return bestSet
}

// bicScore is the Bayesian information criterion for a model with k free parameters
// and residual RMS over n observations: BIC = 2n·ln(rms) + k·ln(n) (up to a constant).
func bicScore(n, k int, rms float64) float64 {
	return 2*float64(n)*math.Log(rms) + float64(k)*math.Log(float64(n))
}

// validateInterval checks the capture invariants, returning explicit reasons. It
// never repairs or reorders the interval.
func validateInterval(interval []Observation) []string {
	var reasons []string
	var pier string
	var boot uint32
	prevElapsed := int64(-1)
	prevPhase := 0.0
	dir := 0
	for i, o := range interval {
		if math.IsNaN(o.PhaseDeg) || math.IsInf(o.PhaseDeg, 0) ||
			math.IsNaN(o.VelocityDps) || math.IsInf(o.VelocityDps, 0) {
			reasons = append(reasons, "non-finite observation")
			return reasons
		}
		if !o.Tracking || o.Uncertain {
			reasons = append(reasons, "invalid tracking/reference observation")
			return reasons
		}
		if i == 0 {
			if o.PierSide != "east" && o.PierSide != "west" {
				reasons = append(reasons, "unknown pier side")
				return reasons
			}
			pier, boot = o.PierSide, o.BootID
		} else if o.PierSide != pier || o.BootID != boot {
			reasons = append(reasons, "inconsistent pier side or boot identity")
			return reasons
		}
		// Timing must be strictly increasing: an equal or backward elapsed time is a
		// discontinuity, never repaired.
		if prevElapsed >= 0 && o.ElapsedMs <= prevElapsed {
			reasons = append(reasons, "non-chronological observations")
			return reasons
		}
		prevElapsed = o.ElapsedMs
		if i > 0 {
			diff := o.PhaseDeg - prevPhase
			if diff > 0 {
				if dir < 0 {
					reasons = append(reasons, "non-monotonic mechanical angle")
					return reasons
				}
				dir = 1
			} else if diff < 0 {
				if dir > 0 {
					reasons = append(reasons, "non-monotonic mechanical angle")
					return reasons
				}
				dir = -1
			}
		}
		prevPhase = o.PhaseDeg
	}
	return reasons
}

func rmsDiff(a, b []float64) float64 {
	if len(a) == 0 {
		return 0
	}
	sum := 0.0
	for i := range a {
		e := a[i] - b[i]
		sum += e * e
	}
	return math.Sqrt(sum / float64(len(a)))
}
