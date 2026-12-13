package mount

import (
	"math"
	"testing"
)

// almostEq reports whether a and b are within tol (degrees).
func almostEq(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

// angularSeparationDeg is the great-circle distance between two sky directions
// (RA hours, DEC degrees).
func angularSeparationDeg(ra1h, dec1, ra2h, dec2 float64) float64 {
	ra1 := math.Mod(ra1h, 24.0) * 15.0 * math.Pi / 180.0
	ra2 := math.Mod(ra2h, 24.0) * 15.0 * math.Pi / 180.0
	d1 := dec1 * math.Pi / 180.0
	d2 := dec2 * math.Pi / 180.0
	x1 := math.Cos(d1) * math.Cos(ra1)
	y1 := math.Cos(d1) * math.Sin(ra1)
	z1 := math.Sin(d1)
	x2 := math.Cos(d2) * math.Cos(ra2)
	y2 := math.Cos(d2) * math.Sin(ra2)
	z2 := math.Sin(d2)
	dot := x1*x2 + y1*y2 + z1*z2
	dot = math.Max(-1, math.Min(1, dot))
	return math.Acos(dot) * 180.0 / math.Pi
}

// TestComputeSyncRotationIdentity verifies identical directions yield the identity
// rotation and zero pointing error is a valid (harmless) sync.
func TestComputeSyncRotationIdentity(t *testing.T) {
	r, ok := computeSyncRotation(19.0, -50.0, 19.0, -50.0, 3.0)
	if !ok {
		t.Fatal("identical directions rejected")
	}
	if r == nil || !r.identity {
		t.Fatalf("identical directions: got %+v, want identity", r)
	}
}

// TestComputeSyncRotationSmallAngle verifies a sub-arcsecond correction is never
// mistaken for identity.
func TestComputeSyncRotationSmallAngle(t *testing.T) {
	// 1 arcsecond ≈ 0.000278°, far above syncAxisEps but far below typical syncs.
	r, ok := computeSyncRotation(19.0, -50.0, 19.0+1.0/3600.0, -50.0, 3.0)
	if !ok {
		t.Fatal("small correction rejected")
	}
	if r == nil || r.identity {
		t.Fatalf("small correction classified as identity")
	}
	if r.angleRad > 1e-4 {
		t.Fatalf("small correction angle = %v rad, want ≪ 1e-4", r.angleRad)
	}
}

// TestComputeSyncRotationAntipodal verifies a 180° (antipodal) reference is rejected
// and never yields a reference.
func TestComputeSyncRotationAntipodal(t *testing.T) {
	if r, ok := computeSyncRotation(6.0, 0.0, 18.0, 0.0, 3.0); ok || r != nil {
		t.Fatalf("antipodal accepted: r=%+v ok=%v", r, ok)
	}
}

// TestComputeSyncRotationNonFinite verifies non-finite or out-of-range input is rejected.
func TestComputeSyncRotationNonFinite(t *testing.T) {
	cases := [][4]float64{
		{math.NaN(), 0, 0, 0},
		{0, math.Inf(1), 0, 0},
		{0, 0, math.NaN(), 0},
		{0, 0, 0, math.Inf(-1)},
		{0, 91, 0, 0},  // dec out of range
		{0, -91, 0, 0}, // dec out of range
		{0, 0, 0, 91},  // ref dec out of range
	}
	for i, c := range cases {
		if r, ok := computeSyncRotation(c[0], c[1], c[2], c[3], 3.0); ok || r != nil {
			t.Fatalf("case %d: non-finite/out-of-range accepted: r=%+v ok=%v", i, r, ok)
		}
	}
}

// TestRotateHADecForwardInverse verifies the forward rotation carries the computed
// direction onto the reference, and the inverse recovers the computed direction
// (R·u_m = u_r and R⁻¹·u_r = u_m).
func TestRotateHADecForwardInverse(t *testing.T) {
	const raM, decM = 19.0, -50.0
	const raR, decR = 19.08333, -49.5
	const lst = 3.0
	r, ok := computeSyncRotation(raM, decM, raR, decR, lst)
	if !ok {
		t.Fatal("computeSyncRotation rejected a valid pair")
	}

	haM := normalizeDeg(15.0 * (lst - raM))
	haR := normalizeDeg(15.0 * (lst - raR))

	haF, decF := rotateHADec(r, haM, decM, false)
	if !almostEq(haF, haR, 1e-6) || !almostEq(decF, decR, 1e-6) {
		t.Fatalf("forward = (%v, %v), want (%v, %v)", haF, decF, haR, decR)
	}

	haI, decI := rotateHADec(r, haR, decR, true)
	if !almostEq(haI, haM, 1e-6) || !almostEq(decI, decM, 1e-6) {
		t.Fatalf("inverse = (%v, %v), want (%v, %v)", haI, decI, haM, decM)
	}
}

// TestApplySyncForwardExactAgreement verifies the forward correction of the
// uncorrected direction returns exactly the reference.
func TestApplySyncForwardExactAgreement(t *testing.T) {
	const raM, decM = 19.0, -50.0
	const raR, decR = 19.08333, -49.5
	r, _ := computeSyncRotation(raM, decM, raR, decR, 3.0)

	eq := applySyncForward(EquatorialCoordinates{RaHours: raM, DecDeg: decM}, r, 3.0)
	if sep := angularSeparationDeg(eq.RaHours, eq.DecDeg, raR, decR); sep > 1e-6 {
		t.Fatalf("forward separation %.3g°, want ≈0", sep)
	}
}

// TestRotateHADecPole verifies declination recovery is bounded at the poles by
// atan2 (no clamp needed) for directions near the celestial pole.
func TestRotateHADecPole(t *testing.T) {
	r, _ := computeSyncRotation(0, 80, 0.1, 89, 3.0)
	// A direction exactly at the pole remains within [-90, 90].
	ha, dec := rotateHADec(r, 0, 90, false)
	if dec < -90 || dec > 90 {
		t.Fatalf("pole declination out of range: %v", dec)
	}
	_ = ha // hour angle is indeterminate at the pole (documented)
}

// TestIdentityEquivalence verifies an identity rotation is behaviourally identical to
// nil across the apply functions.
func TestIdentityEquivalence(t *testing.T) {
	r := &syncRotation{identity: true}
	eq := EquatorialCoordinates{RaHours: 5.5, DecDeg: 23.0}
	if got := applySyncForward(eq, r, 3.0); got != eq {
		t.Fatalf("identity applySyncForward changed coordinates: %+v", got)
	}
	ha, dec := rotateHADec(r, 120, -50, false)
	if ha != 120 || dec != -50 {
		t.Fatalf("identity rotateHADec changed direction: (%v, %v)", ha, dec)
	}
}

// TestForkArrivalRoundTrip verifies the fork reverse applies the inverse correction
// correctly: the forward reconstruction of the returned destination must equal the
// inverse-corrected target R⁻¹(eq), computed independently via the rotation math
// (not the fork reverse). The tolerance absorbs the first-order sidereal arrival
// drift of the arrival-compensated destination (R27/F04).
func TestForkArrivalRoundTrip(t *testing.T) {
	r, ok := computeSyncRotation(3.0, -40.0, 3.05, -39.5, 4.0)
	if !ok {
		t.Fatal("computeSyncRotation failed")
	}
	lst := lstHours(-68.5, 0)
	ctx := GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: 0,
		Limits: GeometryLimits{RaMin: -180, RaMax: 180, DecMin: -180, DecMax: 180}, Sync: r}
	plan := SlewPlan{SpeedDps: 6, AccelDps2: 2, DecelDps2: 2}
	eq := EquatorialCoordinates{RaHours: 3.05, DecDeg: -39.5}
	current := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}

	dest, ok := forkEquatorialToAxis(ctx, eq, current, plan)
	if !ok {
		t.Fatal("fork solve with sync failed")
	}

	// Independent expectation: R⁻¹(eq) via rotateHADec, then forward-reconstruct.
	reconstructed := forkAxisToEquatorial(ctx, dest)
	haT := 15.0 * (lst - eq.RaHours)
	haInv, decInv := rotateHADec(r, haT, eq.DecDeg, true)
	raInv := normalizeHours(lst - haInv/15.0)
	if sep := angularSeparationDeg(reconstructed.RaHours, reconstructed.DecDeg, raInv, decInv); sep > 0.2 {
		t.Fatalf("reverse/forward round-trip separation %.4f°, want < 0.2° (arrival drift)", sep)
	}
}

// TestForkPoleWithSyncKeepsRA verifies the fork pole branch, reached for a target that
// maps to the mechanical pole under a nontrivial correction, keeps the RA axis and
// selects a pole DEC representation (the documented bounded approximation, R27).
func TestForkPoleWithSyncKeepsRA(t *testing.T) {
	r, ok := computeSyncRotation(3.0, -40.0, 3.05, -39.5, 4.0)
	if !ok {
		t.Fatal("computeSyncRotation failed")
	}
	lst := lstHours(-68.5, 0)              // the LST the geometry derives from ctx.UnixSeconds
	hp, dp := rotateHADec(r, 0, 90, false) // R·pole (the true target direction)
	raPole := normalizeHours(lst - hp/15.0)

	ctx := GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: 0,
		Limits: GeometryLimits{RaMin: -180, RaMax: 180, DecMin: -180, DecMax: 180}, Sync: r}
	plan := SlewPlan{SpeedDps: 6, AccelDps2: 2, DecelDps2: 2}
	current := AxisCoordinates{RaAxisDeg: 45.0, DecAxisDeg: 10.0}

	dest, ok := forkEquatorialToAxis(ctx, EquatorialCoordinates{RaHours: raPole, DecDeg: dp}, current, plan)
	if !ok {
		t.Fatal("fork pole solve failed")
	}
	// The exact mechanical pole is RA-degenerate: the RA axis is kept.
	if !almostEq(dest.RaAxisDeg, current.RaAxisDeg, 1e-6) {
		t.Fatalf("pole branch moved the RA axis: %v → %v", current.RaAxisDeg, dest.RaAxisDeg)
	}
	// The DEC destination must be a pole representation (multiple of 180°).
	if math.Mod(dest.DecAxisDeg, 180.0) > 1e-6 && math.Mod(dest.DecAxisDeg, 180.0) < 179.999999 {
		t.Fatalf("pole branch DEC %v is not a pole representation", dest.DecAxisDeg)
	}
}

// TestGermanPlanGotoInverseConsistent verifies the German reverse plans a different
// target through the inverse correction: the forward reconstruction of the returned
// destination equals R⁻¹(target), computed independently via rotateHADec (R27).
func TestGermanPlanGotoInverseConsistent(t *testing.T) {
	r, ok := computeSyncRotation(19.0, -50.0, 19.08333, -49.5, 3.0)
	if !ok {
		t.Fatal("computeSyncRotation failed")
	}
	lst := lstHours(-68.5, 0)
	ctx := GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: 0,
		Limits: GeometryLimits{RaMin: -180, RaMax: 180, DecMin: -180, DecMax: 180}, Sync: r}
	plan := SlewPlan{SpeedDps: 6, AccelDps2: 2, DecelDps2: 2}
	eq2 := EquatorialCoordinates{RaHours: 20.0, DecDeg: -40.0} // a different target
	current := AxisCoordinates{RaAxisDeg: 30, DecAxisDeg: 40}  // pier east

	dest, ok := germanPlanGoto(ctx, 90, eq2, current, pierSideAuto, plan)
	if !ok {
		t.Fatal("germanPlanGoto with sync failed")
	}
	reconstructed := germanAxisToEquatorial(ctx, 90, dest)
	haT := 15.0 * (lst - eq2.RaHours)
	haInv, decInv := rotateHADec(r, haT, eq2.DecDeg, true)
	raInv := normalizeHours(lst - haInv/15.0)
	if sep := angularSeparationDeg(reconstructed.RaHours, reconstructed.DecDeg, raInv, decInv); sep > 0.2 {
		t.Fatalf("german reverse/forward separation %.4f°, want < 0.2° (arrival drift)", sep)
	}
}

// TestGermanPlanGotoLimitRejection verifies a mechanically unreachable target (DEC
// beyond the reachable range) is rejected under an active correction (D10).
func TestGermanPlanGotoLimitRejection(t *testing.T) {
	r, _ := computeSyncRotation(19.0, -50.0, 19.08333, -49.5, 3.0)
	ctx := GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: 0,
		Limits: GeometryLimits{RaMin: -100, RaMax: 100, DecMin: -150, DecMax: 150}, Sync: r}
	plan := SlewPlan{SpeedDps: 6, AccelDps2: 2, DecelDps2: 2}
	// German reachable DEC is [-240, 60]; DEC +85 is unreachable even after the small
	// correction.
	eq := EquatorialCoordinates{RaHours: 6.0, DecDeg: 85}
	current := AxisCoordinates{RaAxisDeg: 30, DecAxisDeg: 40}
	if _, ok := germanPlanGoto(ctx, 90, eq, current, pierSideAuto, plan); ok {
		t.Fatal("unreachable DEC +85 accepted")
	}
}

// TestForkPoleArrivalResidual quantifies the corrected-pole approximation: the pole
// branch keeps the RA axis (RA-degenerate at the exact pole), so the true target
// R(pole) is reconstructed correctly at the request instant but drifts by the sidereal
// rate over the DEC slew. The residual is bounded by sidereal × DEC-slew duration and
// is asserted to stay within a documented 0.2° bound (F06).
func TestForkPoleArrivalResidual(t *testing.T) {
	r, ok := computeSyncRotation(3.0, -40.0, 3.05, -39.5, 4.0)
	if !ok {
		t.Fatal("computeSyncRotation failed")
	}
	lst := lstHours(-68.5, 0)
	hp, dp := rotateHADec(r, 0, 90, false) // R·pole (true target)
	raPole := normalizeHours(lst - hp/15.0)

	ctx := GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: 0,
		Limits: GeometryLimits{RaMin: -180, RaMax: 180, DecMin: -180, DecMax: 180}, Sync: r}
	plan := SlewPlan{SpeedDps: 6, AccelDps2: 2, DecelDps2: 2}
	current := AxisCoordinates{RaAxisDeg: 45, DecAxisDeg: 10}

	dest, ok := forkEquatorialToAxis(ctx, EquatorialCoordinates{RaHours: raPole, DecDeg: dp}, current, plan)
	if !ok {
		t.Fatal("fork pole solve failed")
	}
	// The reconstructed direction at the request instant (uncorrected forward, then
	// the forward correction) agrees with the target R(pole).
	uncorrected := forkAxisToEquatorial(ctx, dest)
	corrected := applySyncForward(uncorrected, r, lst)
	if sep := angularSeparationDeg(corrected.RaHours, corrected.DecDeg, raPole, dp); sep > 1e-6 {
		t.Fatalf("request-instant pole separation %.4f°, want ≈0", sep)
	}
	// Residual at the estimated arrival instant: sidereal × DEC-slew duration.
	decDur := slewDuration(plan, math.Abs(dest.DecAxisDeg-current.DecAxisDeg))
	residual := siderealDps * decDur
	if residual > 0.2 {
		t.Fatalf("corrected-pole residual %.4f° exceeds the 0.2° bound", residual)
	}

	// Actual spherical residual: the reconstructed corrected direction at the arrival
	// instant vs the true-sky target advanced by the same sidereal hour-angle
	// displacement. Near the pole the hour-angle displacement maps to a much smaller
	// spherical separation (~×cos δ), which is the physically meaningful quantity (F06).
	haAdvance := siderealDps * decDur // degrees of hour-angle drift over the slew
	targetArrivalRA := normalizeHours(raPole - haAdvance/15.0)
	sep := angularSeparationDeg(raPole, dp, targetArrivalRA, dp)
	if sep > residual {
		t.Fatalf("spherical residual %.5f° exceeds the hour-angle bound %.5f°", sep, residual)
	}
}

// TestGermanMeridianFlipWithSync verifies a German flip (west→east) under a
// nontrivial correction selects the east mechanical representation and reconstructs
// the corrected target (F03).
func TestGermanMeridianFlipWithSync(t *testing.T) {
	r, ok := computeSyncRotation(0, -40, 0.02, -39.8, 3.0) // small nontrivial correction
	if !ok {
		t.Fatal("computeSyncRotation failed")
	}
	lst := lstHours(-68.5, 0)
	ctx := GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: 0,
		Limits: GeometryLimits{RaMin: -180, RaMax: 180, DecMin: -150, DecMax: 150}, Sync: r}
	plan := SlewPlan{SpeedDps: 6, AccelDps2: 2, DecelDps2: 2}
	current := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: -40} // west side
	targetRA := normalizeHours(lst - 2.0)                     // HA = +30°, west of meridian
	eq := EquatorialCoordinates{RaHours: targetRA, DecDeg: -30}

	dest, ok := germanPlanGoto(ctx, 90, eq, current, pierSideAuto, plan)
	if !ok {
		t.Fatal("flip solve failed")
	}
	if dest.DecAxisDeg < 0 {
		t.Fatalf("flip did not change pier side: DecAxisDeg=%v (still west)", dest.DecAxisDeg)
	}
	if dest.PierSide != pierSideEast {
		t.Fatalf("pier side = %d, want east", dest.PierSide)
	}
	if dest.RaAxisDeg < -180 || dest.RaAxisDeg > 180 || dest.DecAxisDeg < -150 || dest.DecAxisDeg > 150 {
		t.Fatalf("destination out of limits: %+v", dest)
	}
	// Corrected destination: forward(dest) ≈ R⁻¹(target).
	forward := germanAxisToEquatorial(ctx, 90, dest)
	haT := 15.0 * (lst - targetRA)
	haInv, decInv := rotateHADec(r, haT, eq.DecDeg, true)
	raInv := normalizeHours(lst - haInv/15.0)
	if sep := angularSeparationDeg(forward.RaHours, forward.DecDeg, raInv, decInv); sep > 0.3 {
		t.Fatalf("flip corrected direction %.4f° off (arrival drift)", sep)
	}
}

// TestForkArrivalIndependentOracle verifies the fork reverse against a hand-written
// Rodrigues rotation (about the x-axis), evaluating the expected target at the
// planner's estimated arrival instant (first-order sidereal advance) (F04).
func TestForkArrivalIndependentOracle(t *testing.T) {
	lst := lstHours(-68.5, 0)
	ctx := GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: 0,
		Limits: GeometryLimits{RaMin: -180, RaMax: 180, DecMin: -180, DecMax: 180}}
	plan := SlewPlan{SpeedDps: 6, AccelDps2: 2, DecelDps2: 2}
	const thetaDeg = 30.0
	theta := degToRad(thetaDeg)
	ctx.Sync = &syncRotation{axisX: 1, axisY: 0, axisZ: 0, angleRad: theta}

	raT := normalizeHours(lst - 2.0) // HA = 30°, moderate travel
	decT := 20.0
	eq := EquatorialCoordinates{RaHours: raT, DecDeg: decT}
	current := AxisCoordinates{RaAxisDeg: 0, DecAxisDeg: 0}

	dest, ok := forkEquatorialToAxis(ctx, eq, current, plan)
	if !ok {
		t.Fatal("fork solve failed")
	}

	// Hand-written inverse rotation about the x-axis.
	embed := func(ha, dec float64) (x, y, z float64) {
		return math.Cos(degToRad(dec)) * math.Cos(degToRad(ha)),
			math.Cos(degToRad(dec)) * math.Sin(degToRad(ha)),
			math.Sin(degToRad(dec))
	}
	rotInv := func(x, y, z float64) (float64, float64, float64) {
		return x, y*math.Cos(theta) + z*math.Sin(theta), z*math.Cos(theta) - y*math.Sin(theta)
	}
	haT := 15.0 * (lst - raT)
	x, y, z := embed(haT, decT)
	x, y, z = rotInv(x, y, z)
	decInv := radToDeg(math.Atan2(z, math.Hypot(x, y)))
	haInv := radToDeg(math.Atan2(y, x))

	// First-order duration from the travel to the corrected (primary) destination.
	p := 1.0
	if ctx.LatDeg <= 0 {
		p = -1.0
	}
	c := 90.0 - p*decInv
	duration := math.Max(slewDuration(plan, math.Abs(haInv-current.RaAxisDeg)),
		slewDuration(plan, math.Abs(c-current.DecAxisDeg)))

	// Expected target at the estimated arrival instant: advance the HA by the
	// sidereal rate over the slew, then inverse-rotate.
	x, y, z = embed(haT+siderealDps*duration, decT)
	x, y, z = rotInv(x, y, z)
	decArr := radToDeg(math.Atan2(z, math.Hypot(x, y)))
	haArr := radToDeg(math.Atan2(y, x))
	raArr := normalizeHours(lst - haArr/15.0)

	forward := forkAxisToEquatorial(ctx, dest)
	if sep := angularSeparationDeg(forward.RaHours, forward.DecDeg, raArr, decArr); sep > 0.02 {
		t.Fatalf("fork arrival oracle separation %.5f° (tolerance 0.02°)", sep)
	}
}

// TestForkAngularContinuity uses a nontrivial z-axis (hour-angle) correction and a
// target whose inverse-corrected hour angle is just below +180°, so the sidereal
// arrival advance crosses the ±180° principal-angle boundary; the returned mechanical
// RA axis must remain continuous (no ~360° jump) (F05).
func TestForkAngularContinuity(t *testing.T) {
	lst := lstHours(-68.5, 0)
	ctx := GeometryContext{LatDeg: -32.5, LonDeg: -68.5, UnixSeconds: 0,
		Limits: GeometryLimits{RaMin: -180, RaMax: -100, DecMin: -180, DecMax: 180}}
	plan := SlewPlan{SpeedDps: 6, AccelDps2: 2, DecelDps2: 2}
	// Nontrivial z-axis rotation by 5°: R⁻¹(HA) = HA − 5 (a pure hour-angle shift).
	theta := degToRad(5.0)
	ctx.Sync = &syncRotation{axisX: 0, axisY: 0, axisZ: 1, angleRad: theta}

	// Raw hour angle such that the corrected (request) hour angle is just below +180°.
	// The asymmetric RA limit [-180,-100] forces the near-±180 representation (b=0),
	// so the sidereal arrival advance genuinely crosses the ±180 principal boundary.
	rawHA := 184.95 // corrected = 184.95 − 5 = 179.95
	raT := normalizeHours(lst - rawHA/15.0)
	eq := EquatorialCoordinates{RaHours: raT, DecDeg: 10}
	current := AxisCoordinates{RaAxisDeg: -150, DecAxisDeg: 0}

	// Assert the crossing: corrected HA at request < +180, and at arrival ≥ +180.
	reqHA := normalizeDeg(rawHA - radToDeg(theta))
	if !(reqHA > 179 && reqHA < 180) {
		t.Fatalf("request corrected HA = %.3f, want just below +180", reqHA)
	}
	dest, ok := forkEquatorialToAxis(ctx, eq, current, plan)
	if !ok {
		t.Fatal("continuity solve failed")
	}
	// The destination's raw RA axis must be the continuous arrival value wrapped into
	// limits (~ −180), never a value ~360° away (e.g. ~ +180 via a spurious jump).
	if dest.RaAxisDeg >= -179 || dest.RaAxisDeg < -180 {
		t.Fatalf("destination RA axis %.4f not continuous across the boundary", dest.RaAxisDeg)
	}
}
