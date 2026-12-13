package mount

import "math"

// Geometry — the astronomical conversion between equatorial coordinates and the
// mount's mechanical axis space.
//
// Ported faithfully from the firmware geometry module (main/geometry/geometry_common.c,
// geometry_german.c, geometry_fork.c) so the gateway reproduces the validated sky↔axis
// behaviour. The mount profile's RA reference offset is supplied as an explicit
// parameter — the gateway reads it from capabilities and never duplicates profile
// constants (D31).
//
// Pure and deterministic: every function takes an explicit GeometryContext and reads
// no global state or wall clock. All angles are degrees; RA is decimal hours [0,24);
// a fractional unix instant (sub-second precision) is used throughout.
//
// This is the ASTRO01.6 astronomical geometry port: the time foundation, the German
// equatorial↔mechanical conversion (including pier-side selection and the goto plan),
// and the fork forward and reverse conversions (including minimum-travel solution
// selection and arrival compensation). Finite-slew duration is estimated in closed form
// from mechanical capabilities supplied by the caller; the gateway does not reproduce
// hardware quantization, microstepping or REF02 execution — firmware owns actual motion.

const (
	pierSideAuto = -1
	pierSideEast = 0
	pierSideWest = 1

	// GeometryKind, matching the firmware GeometryKind and the CAPS `geometry` enum.
	GeometryGerman = 0
	GeometryFork   = 1
)

// EquatorialCoordinates is a pointing on the sky.
type EquatorialCoordinates struct {
	RaHours float64 // right ascension, hours [0,24)
	DecDeg  float64 // declination, degrees [-90,90]
}

// AxisCoordinates is a pointing in the mount's mechanical axis space.
//
// PierSide is an output of solution selection (germanEquatorialToAxis), not an
// authoritative input: the current pier side is always derived from the sign of
// DecAxisDeg, matching the firmware convention, so an input PierSide value that
// contradicts DecAxisDeg is ignored. At the celestial pole (DecAxisDeg == 0) the
// side is degenerate and reads pierSideEast by that sign convention.
type AxisCoordinates struct {
	RaAxisDeg  float64 // RA axis angle from HOME, degrees
	DecAxisDeg float64 // DEC axis angle from HOME, degrees (sign encodes pier side)
	PierSide   int     // pierSideEast / pierSideWest (output of selection only)
}

// GeometryLimits are the mechanical travel limits a conversion must respect.
type GeometryLimits struct {
	RaMin, RaMax   float64
	DecMin, DecMax float64
}

// GeometryContext is the immutable input of one conversion: observer site, the
// fractional instant, a snapshot of the mechanical limits and, optionally, the
// single-point astronomical correction (nil = none).
type GeometryContext struct {
	LatDeg, LonDeg float64
	UnixSeconds    float64
	Limits         GeometryLimits
	Sync           *syncRotation
}

// normalizeDeg maps a circular angle to [-180, +180). +180 -> -180.
func normalizeDeg(d float64) float64 {
	d = math.Mod(d, 360.0)
	if d >= 180.0 {
		d -= 360.0
	}
	if d < -180.0 {
		d += 360.0
	}
	return d
}

// normalizeHours maps hours to [0, 24).
func normalizeHours(h float64) float64 {
	h = math.Mod(h, 24.0)
	if h < 0 {
		h += 24.0
	}
	return h
}

func degToRad(d float64) float64 { return d * math.Pi / 180.0 }
func radToDeg(r float64) float64 { return r * 180.0 / math.Pi }

// germanAxisToEquatorial converts a mechanical axis pointing back to the sky. The
// sign of DecAxisDeg encodes the pier side: non-negative is pierEast
// (HA = ra + offset, DEC = dec − 90); negative is pierWest
// (HA = ra − offset, DEC = −dec − 90). Ported from geometry_german.c.
func germanAxisToEquatorial(ctx GeometryContext, refOffsetDeg float64, axis AxisCoordinates) EquatorialCoordinates {
	var haDeg, decDeg float64
	if axis.DecAxisDeg >= 0 {
		haDeg = normalizeDeg(axis.RaAxisDeg + refOffsetDeg)
		decDeg = axis.DecAxisDeg - 90.0
	} else {
		haDeg = normalizeDeg(axis.RaAxisDeg - refOffsetDeg)
		decDeg = -axis.DecAxisDeg - 90.0
	}

	haH := haDeg / 15.0
	lst := lstHours(ctx.LonDeg, ctx.UnixSeconds)

	raHours := normalizeHours(lst - haH)
	if decDeg < -90.0 {
		decDeg = -90.0
	}
	if decDeg > 90.0 {
		decDeg = 90.0
	}
	return EquatorialCoordinates{RaHours: raHours, DecDeg: decDeg}
}

// germanEquatorialToAxis converts a sky target to the mechanical solution chosen by
// the pier-side policy, rejecting it when that side is unreachable. The German model
// ignores slew speed (arrival compensation happens by re-solving at the arrival
// instant in the goto plan). Ported from geometry_german.c.
func germanEquatorialToAxis(ctx GeometryContext, refOffsetDeg float64, eq EquatorialCoordinates, current AxisCoordinates, required int) (AxisCoordinates, bool) {
	if !validGeometryContext(ctx) {
		return AxisCoordinates{}, false
	}
	if !isFinite(eq.RaHours) || !isFinite(eq.DecDeg) || eq.DecDeg < -90.0 || eq.DecDeg > 90.0 {
		return AxisCoordinates{}, false
	}
	if !isFinite(current.RaAxisDeg) || !isFinite(current.DecAxisDeg) {
		return AxisCoordinates{}, false
	}
	if required < pierSideAuto || required > pierSideWest {
		return AxisCoordinates{}, false
	}

	raHours := normalizeHours(eq.RaHours)
	lst := lstHours(ctx.LonDeg, ctx.UnixSeconds)

	haH := math.Mod(lst-raHours, 24.0)
	if haH > 12.0 {
		haH -= 24.0
	}
	if haH < -12.0 {
		haH += 24.0
	}
	haDeg := haH * 15.0
	decDeg := eq.DecDeg
	if ctx.Sync != nil {
		haDeg, decDeg = rotateHADec(ctx.Sync, haDeg, decDeg, true)
	}
	decBase := decDeg + 90.0

	// pierEast: scope east of pier, pointing west (ra = HA − offset).
	// pierWest: scope west of pier, pointing east (ra = HA + offset).
	cand := [2]AxisCoordinates{
		{RaAxisDeg: normalizeDeg(haDeg - refOffsetDeg), DecAxisDeg: decBase, PierSide: pierSideEast},
		{RaAxisDeg: normalizeDeg(haDeg + refOffsetDeg), DecAxisDeg: -decBase, PierSide: pierSideWest},
	}

	// The current side is derived from the DEC axis sign via the shared convention,
	// not from any caller-supplied PierSide field.
	currentSide := pierSideFromDecAxis(GeometryGerman, current.DecAxisDeg)

	// Asymmetric AUTO policy: from EAST stick to EAST (fall back to WEST only when
	// EAST is out of limits); from WEST flip to EAST once HA >= 0 (no degrading back
	// to staying WEST); otherwise stay WEST (fall back to EAST if unreachable).
	var desired int
	var allowFallback bool
	if required == pierSideAuto {
		if currentSide == pierSideEast {
			desired, allowFallback = pierSideEast, true
		} else if haDeg >= 0 {
			desired, allowFallback = pierSideEast, false
		} else {
			desired, allowFallback = pierSideWest, true
		}
	} else {
		desired, allowFallback = required, false
	}

	inLimits := func(c AxisCoordinates) bool {
		return c.RaAxisDeg >= ctx.Limits.RaMin && c.RaAxisDeg <= ctx.Limits.RaMax &&
			c.DecAxisDeg >= ctx.Limits.DecMin && c.DecAxisDeg <= ctx.Limits.DecMax
	}

	if inLimits(cand[desired]) {
		return cand[desired], true
	}
	if allowFallback && inLimits(cand[1-desired]) {
		return cand[1-desired], true
	}
	return AxisCoordinates{}, false
}

// forkAxisToEquatorial converts a fork mount's mechanical axis pointing back to the
// sky for a polar-aligned fork in either hemisphere. At the celestial pole RA is
// indeterminate, so the current RA axis angle is kept (ra = lst − R/15). Ported from
// geometry_fork.c.
func forkAxisToEquatorial(ctx GeometryContext, axis AxisCoordinates) EquatorialCoordinates {
	p := 1.0
	if ctx.LatDeg <= 0 {
		p = -1.0
	}

	R := degToRad(axis.RaAxisDeg)
	D := degToRad(axis.DecAxisDeg)
	sD := math.Sin(D)
	x := sD * math.Cos(R)
	y := sD * math.Sin(R)
	z := p * math.Cos(D)

	decDeg := radToDeg(math.Atan2(z, math.Hypot(x, y)))
	lst := lstHours(ctx.LonDeg, ctx.UnixSeconds)

	var raHours float64
	if math.Abs(sD) < 1e-6 {
		// Celestial pole: finite, deterministic convention from the current position.
		raHours = lst - axis.RaAxisDeg/15.0
	} else {
		H := radToDeg(math.Atan2(y, x))
		raHours = lst - H/15.0
	}
	return EquatorialCoordinates{RaHours: normalizeHours(raHours), DecDeg: decDeg}
}

// SlewPlan carries the finite-slew planning inputs the gateway uses to estimate
// arrival time: the requested slew speed and the acceleration/deceleration
// capabilities. These are supplied by the firmware (capabilities); firmware owns the
// actual motion planning, microstepping and chopper selection — this is not a second
// motion planner.
type SlewPlan struct {
	SpeedDps  float64
	AccelDps2 float64
	DecelDps2 float64
}

// validSlewPlan reports whether the slew planning inputs are finite and physically
// meaningful: nonnegative speed and positive acceleration/deceleration. A zero speed
// with positive accel/decel is a valid "no arrival compensation" plan; zero accel or
// decel is physically impossible and rejected.
func validSlewPlan(p SlewPlan) bool {
	return isFinite(p.SpeedDps) && isFinite(p.AccelDps2) && isFinite(p.DecelDps2) &&
		p.SpeedDps >= 0 && p.AccelDps2 > 0 && p.DecelDps2 > 0
}

// validGeometryContext reports whether the observer coordinates, UTC instant and
// mechanical limits are finite and the limits are ordered. Planning must validate this
// before deriving periodic candidate bounds or using ordinary range comparisons.
func validGeometryContext(ctx GeometryContext) bool {
	return isFinite(ctx.LatDeg) && isFinite(ctx.LonDeg) && isFinite(ctx.UnixSeconds) &&
		isFinite(ctx.Limits.RaMin) && isFinite(ctx.Limits.RaMax) &&
		isFinite(ctx.Limits.DecMin) && isFinite(ctx.Limits.DecMax) &&
		ctx.Limits.RaMin <= ctx.Limits.RaMax && ctx.Limits.DecMin <= ctx.Limits.DecMax
}

// pierSideFromDecAxis returns the current pier side from the mechanical DEC axis sign
// (the authoritative German convention): dec >= 0 → east, dec < 0 → west. At the pole
// (dec == 0) the side is degenerate and reads east. A fork has no pier side and returns
// -1 (the same value as pierSideAuto).
func pierSideFromDecAxis(geometry int, decAxisDeg float64) int {
	if geometry == GeometryFork {
		return -1
	}
	if decAxisDeg < 0 {
		return pierSideWest
	}
	return pierSideEast
}

const (
	siderealDps = 0.004178074 // degrees/second, matches firmware GEOMETRY_SIDEREAL_DPS
	poleCosEps  = 1e-6        // |cos(dec)| < eps → celestial-pole target
	tieEpsDeg   = 1e-9        // sub-arcsecond tie-breaking tolerance (degrees)
)

// slewDuration returns the estimated duration (seconds) of a single-axis finite slew
// under the closed-form trapezoidal/triangular profile (constant acceleration, zero
// start and end velocity). It mirrors the continuous model the firmware's
// slew_ramp_duration estimates through its tick-quantized planner; the gateway uses it
// only to estimate arrival time, not to plan or execute motion.
func slewDuration(plan SlewPlan, distanceDeg float64) float64 {
	if !isFinite(distanceDeg) || !isFinite(plan.SpeedDps) ||
		!isFinite(plan.AccelDps2) || !isFinite(plan.DecelDps2) ||
		distanceDeg < 0 || plan.SpeedDps < 0 ||
		plan.AccelDps2 <= 0 || plan.DecelDps2 <= 0 {
		return math.NaN()
	}
	if distanceDeg == 0 || plan.SpeedDps == 0 {
		return 0
	}
	d := math.Abs(distanceDeg)
	v := plan.SpeedDps
	dAccel := v * v / (2 * plan.AccelDps2)
	dDecel := v * v / (2 * plan.DecelDps2)
	if d >= dAccel+dDecel {
		// Trapezoid: accelerate, cruise, decelerate.
		return v/plan.AccelDps2 + (d-dAccel-dDecel)/v + v/plan.DecelDps2
	}
	// Triangle: peak velocity below the requested speed.
	peak := math.Sqrt(2 * d * plan.AccelDps2 * plan.DecelDps2 / (plan.AccelDps2 + plan.DecelDps2))
	return peak/plan.AccelDps2 + peak/plan.DecelDps2
}

// forkEquatorialToAxis converts a sky target to the least-total-travel mechanical
// solution for a polar-aligned fork, advancing each candidate by the sidereal rate
// over its own travel time so a target that would drift past a limit remains reachable
// through the other solution. Ported from geometry_fork.c (reverse) without hardware
// quantization: the gateway returns the unquantized destination and the firmware
// performs quantization and representability admission at execution.
func forkEquatorialToAxis(ctx GeometryContext, eq EquatorialCoordinates, current AxisCoordinates, plan SlewPlan) (AxisCoordinates, bool) {
	if !validGeometryContext(ctx) {
		return AxisCoordinates{}, false
	}
	if !validSlewPlan(plan) {
		return AxisCoordinates{}, false
	}
	if !isFinite(eq.RaHours) || !isFinite(eq.DecDeg) ||
		!isFinite(current.RaAxisDeg) || !isFinite(current.DecAxisDeg) ||
		eq.DecDeg < -90 || eq.DecDeg > 90 {
		return AxisCoordinates{}, false
	}

	p := 1.0
	if ctx.LatDeg <= 0 {
		p = -1.0
	}
	decRaw := eq.DecDeg
	limits := ctx.Limits

	alpha := math.Mod(eq.RaHours, 24.0)
	if alpha < 0 {
		alpha += 24.0
	}
	lst := lstHours(ctx.LonDeg, ctx.UnixSeconds)
	HRaw := 15.0 * (lst - alpha) // degrees

	// Corrected direction at the request instant, used to enumerate the candidate
	// solution space. The arrival-compensated direction is re-corrected inside the
	// candidate loop (R13).
	H, dec := HRaw, decRaw
	if ctx.Sync != nil {
		H, dec = rotateHADec(ctx.Sync, H, dec, true)
	}

	// Celestial-pole target: RA is arbitrary, so keep the current R and pick the
	// representation of the requested pole with the least DEC travel.
	if math.Abs(math.Cos(degToRad(dec))) < poleCosEps {
		c := 90.0 - p*dec
		dBase := 0.0
		if c >= 90.0 {
			dBase = 180.0
		}
		mMin := int(math.Ceil((limits.DecMin - dBase) / 360.0))
		mMax := int(math.Floor((limits.DecMax - dBase) / 360.0))
		bestD := math.NaN()
		bestCost := math.Inf(1)
		for m := mMin; m <= mMax; m++ {
			D := dBase + 360.0*float64(m)
			cost := math.Abs(D - current.DecAxisDeg)
			if cost < bestCost {
				bestCost, bestD = cost, D
			}
		}
		if math.IsNaN(bestD) {
			return AxisCoordinates{}, false
		}
		// The exact mechanical pole is RA-degenerate: moving the RA axis while the DEC
		// axis stays at the pole does not change the represented pointing direction.
		// For a nontrivial correction the true target R(pole) is a fixed hour-angle
		// direction that cannot be "led" by an RA-only advance; the residual
		// arrival-time drift (sidereal × DEC-slew duration) is a documented, bounded
		// second-order approximation for this measure-zero target (R27). The RA axis
		// is therefore kept.
		if current.RaAxisDeg < limits.RaMin || current.RaAxisDeg > limits.RaMax {
			return AxisCoordinates{}, false
		}
		return AxisCoordinates{RaAxisDeg: current.RaAxisDeg, DecAxisDeg: bestD, PierSide: -1}, true
	}

	c := 90.0 - p*dec

	found := false
	bestCost, bestDr, bestDd := math.Inf(1), math.Inf(1), math.Inf(1)
	bestRa, bestDec := math.NaN(), math.NaN()

	for b := 0; b <= 1; b++ {
		r0 := H + 180.0*float64(b)
		d0 := c
		if b == 1 {
			d0 = -c
		}
		// The lower k bound is widened by one so a candidate just below ra_min at
		// request time, but inside once arrival-compensated, is still considered.
		kMin := int(math.Ceil((limits.RaMin-r0)/360.0)) - 1
		kMax := int(math.Floor((limits.RaMax - r0) / 360.0))
		mMin := int(math.Ceil((limits.DecMin - d0) / 360.0))
		mMax := int(math.Floor((limits.DecMax - d0) / 360.0))
		for k := kMin; k <= kMax; k++ {
			R := r0 + 360.0*float64(k)
			for m := mMin; m <= mMax; m++ {
				D := d0 + 360.0*float64(m)
				dr := math.Abs(R - current.RaAxisDeg)
				dd := math.Abs(D - current.DecAxisDeg)
				raDur := slewDuration(plan, dr)
				decDur := slewDuration(plan, dd)
				if !isFinite(raDur) || !isFinite(decDur) {
					continue
				}
				duration := math.Max(raDur, decDur)

				// Arrival compensation: evaluate the corrected direction at the
				// estimated arrival hour angle, accounting for both axes (R13). A nil
				// correction reduces exactly to the existing "advance RA by the
				// sidereal rate" (decArr == decRaw, so Darr == D).
				Harr, decArr := HRaw+siderealDps*duration, decRaw
				if ctx.Sync != nil {
					Harr, decArr = rotateHADec(ctx.Sync, Harr, decArr, true)
					// Preserve angular continuity: unwrap the arrival hour angle onto
					// the same branch as the request-instant corrected hour angle H, so
					// a candidate crossing the ±180° representation boundary advances
					// continuously instead of jumping by ±360° (R17).
					Harr = H + normalizeDeg(Harr-H)
				}
				cArr := 90.0 - p*decArr
				Rarr := Harr + 180.0*float64(b) + 360.0*float64(k)
				Darr := cArr + 360.0*float64(m)
				if b == 1 {
					Darr = -cArr + 360.0*float64(m)
				}
				if !isFinite(Rarr) || !isFinite(Darr) {
					continue
				}
				if Rarr < limits.RaMin || Rarr > limits.RaMax {
					continue
				}
				if Darr < limits.DecMin || Darr > limits.DecMax {
					continue
				}
				drArr := math.Abs(Rarr - current.RaAxisDeg)
				ddArr := math.Abs(Darr - current.DecAxisDeg)
				cost := drArr + ddArr
				// Minimum-travel selection with the firmware's three-level tie-break:
				// (1) least total displacement, (2) least RA displacement, (3) least DEC
				// displacement, (4) deterministic enumeration order when otherwise equal.
				// The tolerance is sub-arcsecond (tieEpsDeg): the firmware used one
				// canonical microstep, which the gateway cannot know without hardware
				// quantization (D31). For travel costs within that tolerance the gateway
				// and firmware may select different solutions, and those solutions can
				// represent substantially different mechanical positions — no exact
				// historical candidate-selection equivalence is claimed.
				better := false
				if math.Abs(cost-bestCost) > tieEpsDeg {
					better = cost < bestCost
				} else if math.Abs(drArr-bestDr) > tieEpsDeg {
					better = drArr < bestDr
				} else if math.Abs(ddArr-bestDd) > tieEpsDeg {
					better = ddArr < bestDd
				}
				if better {
					bestCost, bestDr, bestDd = cost, drArr, ddArr
					bestRa, bestDec = Rarr, Darr
					found = true
				}
			}
		}
	}
	if !found {
		return AxisCoordinates{}, false
	}
	return AxisCoordinates{RaAxisDeg: bestRa, DecAxisDeg: bestDec, PierSide: -1}, true
}

// germanPlanGoto plans a German goto: solve at the request instant, lock the chosen
// pier side, estimate the two-axis duration and re-solve at the arrival instant on the
// locked side. Ported from geometry_german.c geometry_plan_goto.
func germanPlanGoto(ctx GeometryContext, refOffsetDeg float64, eq EquatorialCoordinates, current AxisCoordinates, required int, plan SlewPlan) (AxisCoordinates, bool) {
	if !validGeometryContext(ctx) {
		return AxisCoordinates{}, false
	}
	if !validSlewPlan(plan) {
		return AxisCoordinates{}, false
	}
	axisNow, ok := germanEquatorialToAxis(ctx, refOffsetDeg, eq, current, required)
	if !ok {
		return AxisCoordinates{}, false
	}
	locked := axisNow.PierSide
	raDist := math.Abs(axisNow.RaAxisDeg - current.RaAxisDeg)
	decDist := math.Abs(axisNow.DecAxisDeg - current.DecAxisDeg)
	raDur := slewDuration(plan, raDist)
	decDur := slewDuration(plan, decDist)
	if !isFinite(raDur) || !isFinite(decDur) {
		return AxisCoordinates{}, false
	}
	duration := math.Max(raDur, decDur)

	arrival := ctx
	arrival.UnixSeconds = ctx.UnixSeconds + duration
	if !isFinite(arrival.UnixSeconds) {
		return AxisCoordinates{}, false
	}
	return germanEquatorialToAxis(arrival, refOffsetDeg, eq, current, locked)
}

// forkPlanGoto plans a fork goto; the fork reverse already advances each candidate by
// the sidereal rate over its travel time, so the plan is the reverse itself. Ported
// from geometry_fork.c geometry_plan_goto.
func forkPlanGoto(ctx GeometryContext, eq EquatorialCoordinates, current AxisCoordinates, plan SlewPlan) (AxisCoordinates, bool) {
	return forkEquatorialToAxis(ctx, eq, current, plan)
}
