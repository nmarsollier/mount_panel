package pec

import (
	"math"
	"sort"
)

// minFundamentalDeg is the discovery search floor for the fundamental period, well
// above the firmware's 0.01° component floor.
const minFundamentalDeg = 0.2

// reconstruct rebuilds the command-only disturbance estimate from one continuous
// observation interval, causally: a pulse's correction displacement is applied after
// its pre-pulse mechanical position was captured, so the disturbance estimate at an
// observation is the negated cumulative correction from the pulses BEFORE it
// (one-frame delay, CP4.1). The current pulse contributes to the next observation,
// never to its own.
//
// The effective duration of each pulse is bounded by the inter-observation gap to the
// next pulse (D19 replacement); a pulse whose requested duration is truncated is
// counted as duration-bounded. The last pulse of the interval is not bounded (its
// effective duration is unknown) and keeps its requested duration, so the training
// reconstruction never reads a held-out observation.
//
// A gap with no pulse is "no evidence", never a measured zero disturbance: the
// cumulative correction — and therefore the disturbance estimate — simply stays flat
// across the gap, rather than being reset or interpolated.
//
// startCum is the cumulative correction already applied before the first observation
// (non-zero when continuing across a train/held-out boundary). It returns the
// mechanical angle (theta, degrees), the disturbance estimate (d = -C_before, axis
// arc-seconds), the number of duration-bounded pulses, and the final cumulative
// correction.
func reconstruct(interval []Observation, startCum float64) (theta, d []float64, bounded int, finalCum float64) {
	n := len(interval)
	theta = make([]float64, n)
	d = make([]float64, n)
	cum := startCum
	for i, o := range interval {
		theta[i] = o.PhaseDeg
		d[i] = -cum // corrections applied BEFORE this observation (causal)
		dur := float64(o.DurationMs)
		if i+1 < n {
			gap := float64(interval[i+1].ElapsedMs - o.ElapsedMs)
			if gap > 0 && gap < dur {
				dur = gap
				bounded++
			}
		}
		cum += o.VelocityDps * dur / 1000.0 * 3600.0
	}
	return theta, d, bounded, cum
}

// fitComponents fits offset + drift*theta + Σ_{k in harmonics} A_k sin(2π k theta/fund
// + ψ_k) to d by linear least squares. It returns the offset, drift, per-harmonic
// amplitude and phase, the residual RMS, and whether the solve was well-conditioned.
func fitComponents(theta, d []float64, fund float64, harmonics []int) (offset, drift float64, amps, phases []float64, rms float64, ok bool) {
	m := 2 + 2*len(harmonics)
	A := make([][]float64, len(theta))
	for i := range theta {
		row := make([]float64, m)
		row[0] = 1
		row[1] = theta[i]
		for j, k := range harmonics {
			w := 2 * math.Pi * float64(k) / fund
			row[2+2*j] = math.Sin(w * theta[i])
			row[3+2*j] = math.Cos(w * theta[i])
		}
		A[i] = row
	}
	coef, ok := solveLinearLeastSquares(A, d)
	if !ok {
		return 0, 0, nil, nil, 0, false
	}
	amps = make([]float64, len(harmonics))
	phases = make([]float64, len(harmonics))
	for j := range harmonics {
		s := coef[2+2*j]
		c := coef[3+2*j]
		amps[j] = math.Hypot(s, c)
		phases[j] = math.Atan2(c, s)
	}
	return coef[0], coef[1], amps, phases, residualRMS(A, coef, d), true
}

// residualRMS computes sqrt(mean((A·coef − d)²)) from the already-built design matrix,
// avoiding re-evaluating the trigonometric basis columns.
func residualRMS(A [][]float64, coef, d []float64) float64 {
	sum := 0.0
	for i := range A {
		p := 0.0
		for j, c := range coef {
			p += c * A[i][j]
		}
		e := d[i] - p
		sum += e * e
	}
	return math.Sqrt(sum / float64(len(d)))
}

// candidate is one fundamental period and its joint harmonic-family residual.
type candidate struct {
	fund float64
	rms  float64
}

// discoverFundamental finds the canonical fundamental period (axis degrees) by a
// coarse logarithmic grid search, independent refinement of each competing coarse
// local minimum around a fixed origin, and canonicalization of each retained harmonic
// family by its common divisor so a doubled/tripled fundamental whose extra harmonics
// are unused never wins over the shorter equivalent. Competing families are compared
// by BIC (residual quality penalized by component count). Held-out data is never
// involved and no device-specific period is assumed.
func discoverFundamental(theta, d []float64, spanDeg float64, opts FitOptions) (float64, bool) {
	opts = opts.defaulted()
	minFund := minFundamentalDeg
	maxPeriod := spanDeg / opts.MinCycles
	if maxPeriod <= minFund {
		return 0, false
	}

	// One design matrix (constant + linear columns filled once) is reused across all
	// candidates so no per-candidate allocation is made.
	m := 2 + 2*opts.MaxComponents
	A := make([][]float64, len(theta))
	for i := range theta {
		row := make([]float64, m)
		row[0] = 1
		row[1] = theta[i]
		A[i] = row
	}
	rms := func(fund float64) (float64, bool) {
		for i := range theta {
			for k := 1; k <= opts.MaxComponents; k++ {
				w := 2 * math.Pi * float64(k) / fund
				A[i][2+2*(k-1)] = math.Sin(w * theta[i])
				A[i][3+2*(k-1)] = math.Cos(w * theta[i])
			}
		}
		coef, ok := solveLinearLeastSquares(A, d)
		if !ok {
			return 0, false
		}
		return residualRMS(A, coef, d), true
	}
	refine := func(origin float64) (float64, bool) {
		best, bestR := origin, math.Inf(1)
		for i := 0; i < 80; i++ {
			f := origin * (1 + (float64(i)-40)/40.0*0.05)
			if f < minFund || f > maxPeriod {
				continue
			}
			if r, ok := rms(f); ok && r < bestR {
				best, bestR = f, r
			}
		}
		return best, !math.IsInf(bestR, 0)
	}

	// Coarse logarithmic grid.
	const coarseN = 200
	coarse := make([]candidate, 0, coarseN)
	for i := 0; i < coarseN; i++ {
		f := minFund * math.Pow(maxPeriod/minFund, float64(i)/float64(coarseN-1))
		if r, ok := rms(f); ok {
			coarse = append(coarse, candidate{f, r})
		}
	}
	if len(coarse) == 0 {
		return 0, false
	}

	// Competing coarse seeds: the global best plus interior local minima, each refined
	// independently around its own fixed origin.
	seeds := seedFundamentals(coarse, 6)
	refined := make([]candidate, 0, len(seeds))
	for _, s := range seeds {
		if f, ok := refine(s); ok {
			refined = append(refined, candidate{f, 0})
		}
	}

	// Canonicalize each refined candidate by the common divisor of its retained
	// harmonic indices and keep the family with the lowest BIC (shorter on an exact tie).
	bestFund := 0.0
	bestBIC := math.Inf(1)
	for _, c := range refined {
		canonical, bic, ok := canonicalFamily(theta, d, c.fund, opts)
		if !ok {
			continue
		}
		if bic < bestBIC || (bic == bestBIC && canonical < bestFund) {
			bestFund, bestBIC = canonical, bic
		}
	}
	return bestFund, bestFund > 0
}

// seedFundamentals returns up to cap competing coarse seeds ordered by residual: the
// global best first, then interior local minima (points no higher than either
// neighbor), with exact duplicates removed.
func seedFundamentals(coarse []candidate, cap int) []float64 {
	best := coarse[0]
	for _, c := range coarse {
		if c.rms < best.rms {
			best = c
		}
	}
	seeds := []candidate{best}
	for i := 1; i < len(coarse)-1; i++ {
		if coarse[i].rms <= coarse[i-1].rms && coarse[i].rms <= coarse[i+1].rms {
			seeds = append(seeds, coarse[i])
		}
	}
	sort.Slice(seeds, func(a, b int) bool { return seeds[a].rms < seeds[b].rms })
	out := make([]float64, 0, cap)
	for _, s := range seeds {
		if containsFund(out, s.fund) {
			continue
		}
		out = append(out, s.fund)
		if len(out) >= cap {
			break
		}
	}
	return out
}

func containsFund(funds []float64, f float64) bool {
	for _, x := range funds {
		if x == f {
			return true
		}
	}
	return false
}

// canonicalFamily returns the canonical fundamental for a candidate at f: it selects
// the retained harmonics, divides out their common divisor (collapsing a doubled or
// tripled representation onto its shortest equivalent — the integer submultiple), then
// refits the canonical family and returns its BIC. It is not ok when the candidate has
// no retained harmonic or the canonical fundamental falls below the search floor.
func canonicalFamily(theta, d []float64, f float64, opts FitOptions) (canonical, bic float64, ok bool) {
	all := make([]int, opts.MaxComponents)
	for i := range all {
		all[i] = i + 1
	}
	_, _, fullAmps, _, fullRms, ok := fitComponents(theta, d, f, all)
	if !ok {
		return 0, 0, false
	}
	retained := selectComponents(theta, d, f, fullAmps, fullRms, opts)
	if len(retained) == 0 {
		return 0, 0, false
	}
	g := 0
	for _, k := range retained {
		g = gcdInt(g, k)
	}
	canonical = f / float64(g)
	if canonical < minFundamentalDeg {
		return 0, 0, false
	}
	canonHarm := make([]int, len(retained))
	for i, k := range retained {
		canonHarm[i] = k / g
	}
	_, _, _, _, rms, ok := fitComponents(theta, d, canonical, canonHarm)
	if !ok {
		return 0, 0, false
	}
	return canonical, bicScore(len(theta), 2+2*len(canonHarm), rms), true
}

func gcdInt(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// linearFit fits y ≈ offset + drift*theta by least squares.
func linearFit(theta, y []float64) (offset, drift float64, ok bool) {
	A := make([][]float64, len(theta))
	for i := range theta {
		A[i] = []float64{1, theta[i]}
	}
	coef, ok := solveLinearLeastSquares(A, y)
	if !ok {
		return 0, 0, false
	}
	return coef[0], coef[1], true
}

// detrendRMS projects out a linear offset/drift from y over the given window and
// returns the residual RMS.
func detrendRMS(theta, y []float64) float64 {
	off, dr, ok := linearFit(theta, y)
	if !ok {
		return math.Inf(1)
	}
	sum := 0.0
	for i := range theta {
		e := y[i] - (off + dr*theta[i])
		sum += e * e
	}
	return math.Sqrt(sum / float64(len(theta)))
}

// solveLinearLeastSquares solves min ||Ax - b||² via the normal equations and
// Gaussian elimination. It returns ok=false when the system is singular or
// non-finite (a failed solve must never silently become an all-zero success).
func solveLinearLeastSquares(A [][]float64, b []float64) ([]float64, bool) {
	m := len(A[0])
	atA := make([][]float64, m)
	atB := make([]float64, m)
	for i := 0; i < m; i++ {
		atA[i] = make([]float64, m)
		for j := 0; j < m; j++ {
			sum := 0.0
			for k := range A {
				sum += A[k][i] * A[k][j]
			}
			atA[i][j] = sum
		}
		for k := range A {
			atB[i] += A[k][i] * b[k]
		}
	}
	return solveLinear(atA, atB)
}

// solveLinear solves Ax = b for a square non-singular A via Gaussian elimination
// with partial pivoting.
func solveLinear(A [][]float64, b []float64) ([]float64, bool) {
	n := len(b)
	m := make([][]float64, n)
	for i := range m {
		m[i] = make([]float64, n+1)
		copy(m[i], A[i])
		m[i][n] = b[i]
	}
	for col := 0; col < n; col++ {
		piv := col
		for r := col + 1; r < n; r++ {
			if math.Abs(m[r][col]) > math.Abs(m[piv][col]) {
				piv = r
			}
		}
		m[col], m[piv] = m[piv], m[col]
		if math.IsNaN(m[col][col]) || math.IsInf(m[col][col], 0) || math.Abs(m[col][col]) < 1e-12 {
			return nil, false
		}
		for r := col + 1; r < n; r++ {
			f := m[r][col] / m[col][col]
			for c := col; c <= n; c++ {
				m[r][c] -= f * m[col][c]
			}
		}
	}
	x := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		sum := m[i][n]
		for j := i + 1; j < n; j++ {
			sum -= m[i][j] * x[j]
		}
		x[i] = sum / m[i][i]
		if math.IsNaN(x[i]) || math.IsInf(x[i], 0) {
			return nil, false
		}
	}
	return x, true
}
