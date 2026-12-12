# AST01-CP0 — Single-Point Astronomical Synchronization: architecture and mathematical design

**Status:** **CP4/CP5 delivered** (revision 7) — the shortest-arc rotation model (R01–R07) and the
R08–R23 corrections are incorporated; CP1–CP3 (rotation + forward/inverse, Sync establishment, Alpaca
surface) and CP4/CP5 (mathematical, model-level and Alpaca handler integration tests) are implemented,
and the full host regression (`go build`/`go vet`/`go test`/`go test -race`) passes. The coverage
matrix is [`AST01_VALIDATION_MATRIX.md`](AST01_VALIDATION_MATRIX.md). Pending owner-executed
live-hardware campaigns, then NINA interoperability (CP6) and closure (CP7). No firmware, frontend,
wire-protocol, hardware or Git change has been made.

**Scope.** AST01 (Sync and astronomical reference) is the next astronomical initiative after the
closed ASTRO01. This document inspects the actual gateway implementation and proposes the
architectural and mathematical design for **single-point astronomical synchronization**, entirely
within `mount_panel`. MA09 is developed independently in another workstream and is unaffected.

**Authority boundaries preserved** (ASTRO01): firmware C is the sole mechanical execution and
safety authority; the gateway Go is the sole astronomical authority; the canonical executed
mechanical position is the position authority; the MOUNT v5 CSV contract is unchanged. AST01 adds a
gateway-owned astronomical reference and never touches canonical mechanical position, firmware HOME,
mechanical calibration, motor configuration or mechanical limits. **The firmware remains unaware of
the synchronization model** — no new or changed wire command.

**Reviewer corrections incorporated:** R01 (reversible model — shortest-arc rotation), R02 (physical
interpretation), R03 (ASCOM contract), R04 (reject Sync during PulseGuide/parked), R05 (UTC-offset
invalidation), R06 (publication re-validation), R07 (regression scope), R08 (no global calibration
claim; declination/roundoff correctness), R09 (arrival-time-consistent inverse placement), R10
(official Alpaca error codes; target validity), R11 (session-scoped reference; MA09 independence),
R12 (context-revision publication guard), R13 (fork arrival-time consistency, both axes), R14
(coherent astronomical-context snapshot), R15 (forward-transform cleanup), R16 (session-bound
astronomical context + GOTO admission consistency), R17 (fork angular continuity + pole case), R18
(independent target validity), R19 (official error mapping for Sync), R20 (atomic GOTO admission via
`opMu`-serialized site/UTC setters), R21 (fork pole-case arrival compensation), R22
(session-consistent target capture), R23 (final contract consistency check).

---

## 1. Existing astronomical architecture inventory

All paths below are verified against the source in this repository. There is exactly one forward
(mechanical → sky) transform and one reverse (sky → mechanical) planner; no parallel astronomical
path exists. All angles are degrees except RA (decimal hours, `[0,24)`); a fractional Unix instant is
used throughout for sub-second LST precision.

### 1.1 Transform pair (canonical)

| Direction | Entry point | Pure transform | Geometry |
|---|---|---|---|
| Mechanical → sky | `equatorial()` — `internal/mount/state.go:98` | `germanAxisToEquatorial` `geometry.go:96` / `forkAxisToEquatorial` `geometry.go:196` | selected from `caps.Caps.Geometry` (`"german"` / `"fork"`) |
| Sky → mechanical | `planDestination()` — `internal/mount/slew.go:15` | `germanPlanGoto` `geometry.go:434` / `forkPlanGoto` `geometry.go:466` | same selection |

`equatorial(caps, site, state)` reconstructs the current sky pointing from the mechanical
`STATE.RaDeg` / `STATE.DecDeg`. `planDestination(caps, state, cfg, site, ra, dec)` resolves a sky
target to a mechanical destination (pier-side selection, limits, arrival compensation). Both are
pure: no `Mount` state, no wall clock (the instant is passed in), no global reads.

### 1.2 Mechanical axis references and geometry

- `AxisCoordinates{RaAxisDeg, DecAxisDeg, PierSide}` — `geometry.go:41`. The **DEC axis sign encodes
  the pier side** for German mounts (`DecAxisDeg ≥ 0` = east, `< 0` = west); `PierSide` is an output
  of solution selection, never an authoritative input (`geometry.go:42-52`).
- `pierSideFromDecAxis` `geometry.go:257` — the shared side convention (`dec < 0` → west, else east;
  fork returns `-1`). The pole (`dec_axis == 0`) is degenerate and reads east.
- `ra_reference_offset_deg` is read from CAPS (`mountproto/capabilities.go:67`) — the gateway never
  duplicates profile constants (D31). Values: H300 `90°`, BFT `0°`, Monturita `90°`.
- HOME = the mechanical origin `(0,0)` (SlewTo to `(0,0)`); SET HOME redefines that origin
  (`limits.go`, `park.go:44`).

### 1.3 German forward / reverse (the equations AST01 corrects)

Forward (`germanAxisToEquatorial`):

```
east (dec_axis ≥ 0):  HA = ra_axis + refOffset ;  Dec = dec_axis − 90
west (dec_axis < 0):  HA = ra_axis − refOffset ;  Dec = −dec_axis − 90
RA = wrap24(LST − HA/15)          (HA in degrees, /15 → hours)
```

Reverse (`germanEquatorialToAxis`): `decBase = Dec + 90`; candidates
`east {ra_axis = HA − refOffset, dec_axis = +decBase}` and
`west {ra_axis = HA + refOffset, dec_axis = −decBase}`, with the asymmetric AUTO pier-side policy and
limit admission. `germanPlanGoto` locks the side and re-solves at the estimated arrival instant.

### 1.4 Fork forward / reverse

`forkAxisToEquatorial` / `forkEquatorialToAxis` (`geometry.go:196/307`) implement the polar-aligned
fork in either hemisphere (sign `p` from `LatDeg ≤ 0`), with minimum-travel solution selection and
sidereal arrival compensation. At the celestial pole RA is indeterminate and the current RA axis
angle is kept (`RA = LST − R/15`).

### 1.5 Time, site, sidereal and horizontal

- **Astronomical time authority** (gateway-owned, D08): `internal/mount/time.go` — `SetUTCDate` stores
  a manual offset; `nowUTC`/`unixSeconds` advance the host clock by that offset.
- **Site authority** (gateway-owned, D08): `internal/mount/site.go` + `config_file.go` — latitude /
  longitude / elevation, persisted as JSON; a confirmed site requires both lat and lon.
- **Sidereal time**: `astronomy.go` — `julianDate`, `gmstHours` (USNO), `lstHours` (single shared
  LST). `horizontal()` computes altitude/azimuth.
- **Frame/epoch convention**: the transform pair is **mean-of-date** (see §2 for the
  `EquatorialSystem` verification). There is no precession/nutation in the general coordinate path;
  only the AST06 catalog applies J2000 → mean-of-date precession (`brightstars.go:27`).

### 1.6 Consumers of the transform pair (the correction must reach all of these)

Forward (`equatorial()` callers) — current RA/DEC/alt-az reporting:
`RightAscension`/`Declination` `state.go:121/133`; `Altitude`/`Azimuth` `astronomy.go:62/77`;
`SiderealTime` `astronomy.go:94` (no correction — pure time); `DeviceState` `device_state.go:21`;
`Status` `status.go:57`.

Reverse (`planDestination()` callers) — GOTO planning:
`SlewTo` `slew.go:45`; `DestinationSideOfPier` `state.go:157`. `SlewToCoordinates`
(`slew.go:8`) and `SlewToTarget` (`slew.go:99`) funnel through `SlewTo`.

### 1.7 Other astronomical operations (unaffected by the correction)

Tracking (`tracking.go`, `tracking_rates.go` — sidereal/lunar/solar RA rate); PulseGuide (`guide.go`,
`guide_direction.go` — direction→axis/sign); MoveAxis / MoveAxisSpeed (`move_axis.go`), MoveAxisBy
(`move_relative.go`); FindHome / Park / Unpark (`park.go`); Stop (`stop.go`); Reset (`reset.go`);
limits (`limits.go`). None of these consumes the transform pair; they operate on mechanical axes or
fixed astronomical rates, so a sync correction must not alter them (and the proposed design does not).

---

## 2. Existing synchronization-related Alpaca capabilities

Inspected in `internal/mountaplaca/` (registration in `router.go`).

| Alpaca member | Current status | Source |
|---|---|---|
| `CanSync` | **false** (always) | `capabilities.go:84` |
| `CanSyncAltAz` | **false** (always) | `capabilities.go:89` |
| `SyncToCoordinates` | **1024 Not Implemented** | `methods.go:79` |
| `SyncToTarget` | **1024 Not Implemented** | `methods.go:101` |
| `SyncToAltAz` | **1024 Not Implemented** | `methods.go:85` |
| `TargetRightAscension` / `TargetDeclination` | implemented (validated setters) | `setters.go:117/133` |
| `EquatorialSystem` | `1` | `properties.go:87` |
| `AlignmentMode` | `1` (polar) / `2` (german polar) | `properties.go:11` |
| `DoesRefraction` | `false` | `properties.go:258` |
| `RightAscension` / `Declination` / `SideOfPier` / `SiderealTime` / `Tracking` / `Slewing` / `AtPark` / `AtHome` / `DestinationSideOfPier` | implemented | `properties.go`, `state.go` |

**EquatorialSystem verification (R03).** The ASCOM `EquatorialCoordinateType` enum is: `equOther = 0`,
`equLocalTopocentric`/`equTopocentric = 1`, `equJ2000 = 2`, `equJ2050 = 3`, `equB1950 = 4`,
`equICRS = 5`. The gateway reports `1` — "topocentric / mean-of-date" — which is the closest standard
value to the gateway's actual **mean-of-date** model (J2000-precessed, nutation omitted, no
refraction, matching `DoesRefraction = false` and the AST06 of-date convention). This is a
**pre-existing** approximation (nutation/aberration are sub-arcminute), not something AST01 changes:
Sync operates in the same mean-of-date frame as the existing reporting and GOTO, so the reference
frame is preserved and not silently redefined. A change to a different `EquatorialSystem` value is
out of AST01 scope (it would be a separate, owner-approved decision).

**ASCOM error mapping (R10/R19, official `ASCOM.ErrorCodes` registry).** The official Alpaca error
numbers are: `NotImplemented = 1024` (0x400), `InvalidValue = 1025` (0x401), `ValueNotSet = 1026`
(0x402), **`NotConnected = 1031` (0x407)**, **`InvalidWhileParked = 1032` (0x408)**,
`InvalidOperation = 1035` (0x40B). **R19 correction applied:** the gateway's previously erroneous
`ErrNotConnected = 1027` is corrected to **1031** (`internal/alpaca/constants.go`); `ErrValueNotSet`
(1026) and `ErrInvalidWhileParked` (1032) are added. All consumers reference the constant, so the
correction propagates; the stale `1027` prose comments in the accessory Alpaca packages are left as
documentation-only and are out of AST01 scope. Sync rejects map as: invalid coordinate → 1025,
unset target → 1026, not-connected → 1031, parked → 1032, moving/uncertain/error/context-changed →
1035.

**Minimum supported surface (unchanged by the review):** `CanSync` + `SyncToCoordinates` +
`SyncToTarget`; `CanSyncAltAz` stays false and `SyncToAltAz` stays Not Implemented. No
vendor-specific command.

---

## 3. Candidate mathematical models and tradeoffs

A **single** reference observation is the pair (mechanical axis angles, reference sky RA/DEC). It
determines **exactly two quantities**: the 2D angular discrepancy between computed and true pointing
at that instant. It cannot separate polar-axis misalignment (2 angles), RA/DEC index errors, cone
error, or flexure — those need multiple points (AST02). Any model with more than two free parameters
is underdetermined by one point.

### 3.1 Candidate A — constant equatorial offset (ΔRA, ΔDec) — **rejected**

Additive in (RA, Dec), applied as `RA = RA_m + ΔRA`, `Dec = Dec_m + ΔDec` (forward) and
`RA_unc = RA_t − ΔRA`, `Dec_unc = Dec_t − ΔDec` (inverse).

- **Not a sphere isometry.** Declination is a latitude; adding a constant is a cylindrical map that is
  degenerate at the poles. To keep `Dec` within `[−90, 90]` the forward must *saturate, wrap or
  reflect* declination, and none of those has a demonstrated inverse: `Dec_m = 88, 89, 90` all map to
  `90` for `ΔDec = +2`, so the map is non-injective and the inverse is undefined near the pole.
- Exact at the sync point and forward/inverse-consistent **away from the poles** only, where it is
  the first-order (small-angle) limit of the rotation model.
- **Rejected** because it is not a mathematically coherent map on the celestial sphere and requires
  ad-hoc pole handling that breaks reversibility.

### 3.2 Candidate B — minimal-angle (shortest-arc) spherical rotation — **recommended**

A rigid rotation `R` of the celestial sphere, expressed in the **hour-angle / Earth-fixed frame**,
that carries the computed direction onto the reference direction along the shortest great-circle arc.
Represented by a unit rotation axis `w` and angle `θ` (Rodrigues).

- **Determinacy.** The single point pair determines `R` uniquely up to a rotation *about* the computed
  direction (the "roll"), which a single point cannot observe. The shortest-arc convention pins that
  roll to zero — an explicit, well-defined convention, not an arbitrary free parameter. `R` therefore
  has exactly the two observational degrees of freedom, plus one convention.
- **Bijective and invertible.** A rotation is an isometry of the sphere: `R⁻¹ = Rᵀ`, defined
  everywhere, no saturation/wrap/reflection. Poles are ordinary points; identity and antipodal cases
  are handled explicitly (§4).
- **Time consistency.** The mechanical misalignment (polar-axis tilt, axis non-orthogonality) is fixed
  in the Earth frame, so a correction that remains valid while the mount tracks across hour angles
  must also be fixed in the Earth (hour-angle) frame. A correction fixed in the inertial RA frame
  would rotate relative to the Earth and drift out of validity during tracking. Hence the hour-angle
  frame, exactly as the reviewer directs.
- **Small-angle limit.** For small `θ` the rotation reduces, to first order, to the candidate-A
  offsets — which is why A was the natural first attempt — but the rotation is the correct
  higher-order generalization.
- **Tracking behavior.** For pure polar-axis misalignment (a genuine fixed Earth-frame rotation) the
  model extrapolates correctly in time. For pure RA-index error it also reduces to a rotation about
  the pole (a constant hour-angle offset). Both dominant error families are captured.
- **Complexity.** One rotation (axis + angle), Rodrigues application, and two trivial conversions
  `RA ↔ HA`. It is the minimal representation of a coherent correction; it introduces no solver, no
  least-squares, no model framework — a single fixed rotation is not "a generalized model."

### 3.3 Candidate C — rigid rotation with unrestricted 3 dof — **rejected**

A full 3-parameter rotation (cone + two index / three Euler angles) is underdetermined by one point
and would require an arbitrary third constraint. This is AST02 territory. The shortest-arc rotation
(B) is the one *specific* rotation that is fully determined; it must not be dismissed as "an
underdetermined general rotation" (reviewer R01).

### 3.4 Comparison summary

| Property | A: constant offset | B: shortest-arc rotation (recommended) |
|---|---|---|
| Parameters | 2 | 2 observed + 1 convention (zero roll) |
| Sphere isometry / bijective | no (cylindrical) | yes |
| Reversible near poles | no | yes |
| Identity / antipodal | trivial / trivial | explicit (§4) |
| Forward/inverse consistency | away from poles only | exact (R⁻¹ = Rᵀ) |
| Tracking time-evolution | constant (wrong for polar error) | fixed Earth-frame rotation (correct for polar error) |
| RA wrap | manual normalization | handled by circular embedding |
| Dec boundary | needs ad-hoc clamp | automatic (`asin z'`) |
| Complexity | 2 floats | axis + angle, Rodrigues |

**Recommendation: B.**

### 3.5 What a single reference determines — and what it does not

- Determined: the two-component pointing offset at the sync instant, encoded as the shortest-arc
  rotation (equivalently its small-angle `(ΔRA, ΔDec)`).
- Not determined: polar-axis azimuth/elevation, RA index, DEC index, cone error, non-orthogonality,
  flexure — individually. Only their combined 2D projection at one point is observable.

---

## 4. Recommended mathematical model — explicit equations

### 4.1 State

One nullable, gateway-owned reference `R = (w, θ)` plus the session identity it was established
against (`boot_id`, `geometry`, `ra_reference_offset_deg`) for invalidation (§6). When no reference
exists (`R = nil`), the gateway reports and plans exactly as today (uncorrected). `R` is a fixed
rotation **in the hour-angle frame**; `w` is a unit axis, `θ ∈ [0, π]`.

### 4.2 Sphere embedding (hour-angle frame)

Embed a sky direction with hour angle `H` (degrees) and declination `δ` (degrees) into ℝ³:

```
x = cos δ · cos H      y = cos δ · sin H      z = sin δ        (H, δ in radians)
```

Recovery:

```
δ' = asin(z')                              H' = atan2(y', x')
```

### 4.3 Establishment (Sync)

Given the current mechanical position (a fresh, coherent STATE), the site/time, and the supplied
reference `(RA_ref, Dec_ref)`:

```
RA_c, Dec_c = equatorial(caps, site, state)          # existing uncorrected forward transform
H_c  = 15 · (LST − RA_c)                             # degrees
H_r  = 15 · (LST − RA_ref)
u_c  = embed(H_c, Dec_c)
u_r  = embed(H_r, Dec_ref)
cross = u_c × u_r ;  s = |cross| ;  dot = u_c · u_r
if s < ε:
    if dot > 0:  R = identity                        # zero pointing error (valid no-op)
    else:        reject (antipodal — operator synced the opposite sky)
else:
    w = cross / s ;  θ = atan2(s, dot)               # θ ∈ (0, π)
```

The correction is `R(w, θ)` (Rodrigues), satisfying `R · u_c = u_r` exactly. Note
`H_r − H_c = 15 · (RA_c − RA_ref)` — the *angular separation* and the small-angle `(ΔRA, ΔDec)` are
clock-independent; only the absolute orientation of `w` in ℝ³ depends on the clock (§5/§6).

### 4.4 Forward (reporting) — apply the rotation

```
RA_m, Dec_m = equatorial(caps, site, state)          # uncorrected
H_m  = 15 · (LST − RA_m)
u    = embed(H_m, Dec_m)
u'   = R · u                                         # Rodrigues: u cosθ + (w×u) sinθ + w (w·u)(1−cosθ)
(H', Dec') = recover(u')
RA_reported  = wrap24(LST − H'/15)                   # hours
Dec_reported = Dec'                                  # automatically ∈ [−90, 90], no clamp
```

At the sync point `R · u_c = u_r`, so `(RA_reported, Dec_reported) = (RA_ref, Dec_ref)` exactly. No
saturation: `Dec'` is bounded by the embedding, so the map is everywhere invertible.

### 4.5 Inverse (GOTO planning) — apply R⁻¹

For a true-sky target `(RA_t, Dec_t)` at the plan instant `LST`:

```
H_t   = 15 · (LST − RA_t)
u_t   = embed(H_t, Dec_t)
u_unc = R⁻¹ · u_t  = Rodrigues(w, −θ) · u_t
(H_unc, Dec_unc) = recover(u_unc)
RA_unc  = wrap24(LST − H_unc/15)
mech_dest = planDestination(caps, state, cfg, site, RA_unc, Dec_unc)   # existing planner
```

`R⁻¹ = Rᵀ` (Rodrigues with `−θ`), so the inverse is exact. A valid sphere rotation maps directions
onto directions, so `Dec_unc` is always within `[−90, 90]` (no saturation, no out-of-range); a
target that is mechanically unreachable is rejected by the planner's existing limit admission, never
by a declination range check (R08).

### 4.6 Representative numerical examples

**Setup.** German H300, `refOffset = 90°`, `LST = 3h` (= 45°), pier east, `ra_axis = 30°`,
`dec_axis = 40°`. Uncorrected: `HA = 30 + 90 = 120°`; `RA_c = wrap24(3 − 8) = 19h`; `Dec_c = −50°`.

**Exact agreement at the sync point.** Operator plate-solves `RA_ref = 19h05m = 19.08333h`,
`Dec_ref = −49.5°`. Small-angle observables: `ΔRA = +0.08333h (= +1.25°)`, `ΔDec = +0.5°`. The
rotation: `H_c = 120°`, `H_r = 15·(3 − 19.08333) = 118.75°`, so `θ ≈ 0.95°` about an axis ≈ the
local east–west/south–north direction. By construction `R·u_c = u_r`, so forward returns
`(19.08333h, −49.5°)` exactly.

**Forward/inverse mathematical identity.** GOTO to `(19.08333h, −49.5°)` at the same instant:
`u_t = u_r`, `R⁻¹·u_r = u_c`, `(RA_unc, Dec_unc) = (19h, −50°)`, and the planner solves to the current
*unconstrained* mechanical solution `(30°, 40°)`.

**RA wrapping.** Handled implicitly: `H = 15·(LST − RA)` is `2π`-periodic in the embedding, so a
target near `0h/24h` wraps without explicit normalization of the correction.

**Tracking time-evolution.** `R` is fixed in the hour-angle frame. During maintained tracking `RA_m`
is constant (the mount holds the star), so `H_m = 15(LST − RA_m)` advances at the sidereal rate and
`u_m` rotates about the pole; `R·u_m` carries the correction forward consistently. For pure
polar-axis misalignment this is exactly correct; for other error families it is the local
approximation documented in §3.5 (no global accuracy is claimed — see R02).

**German pier-side (DEC-index) residual.** A DEC-index error (`dec_axis_true = dec_axis − ε`) appears
as `ΔDec = −ε` east and `ΔDec = +ε` west. A single fixed rotation cannot reproduce a pier-side
sign-flip, so this residual is not corrected across a flip — it is the documented single-point limit,
deferred to AST02.

### 4.7 Poles, identity, antipodal, roundoff (R08)

- **Identity** (`s < ε`, `dot > 0`): zero pointing error; `R` is the identity (a valid, harmless sync).
- **Antipodal** (`s < ε`, `dot < 0`): 180° pointing error; the shortest-arc axis is undefined. Reject
  as an invalid value (an operator error, not a mount state).
- **Celestial pole**: a regular point under rotation — the *direction* `(x,y,z)` maps exactly, and
  `Dec' = asin(z')` is exact. The **RA coordinate** is indeterminate at the exact pole (the recovered
  hour angle is `atan2(0,0)`), which is the pre-existing convention and is distinct from the exact
  directional agreement the rotation provides. A rotation does not introduce declination
  out-of-range.
- **Floating-point roundoff**: `vecToHaDec` clamps `z` to `[−1, 1]` **only** to absorb `|z|`
  marginally above 1 from roundoff; this is a numerical guard, not a physical saturation — a valid
  rotation never produces a non-unit vector beyond roundoff, and no physical coordinate is ever
  saturated, wrapped or reflected.

---

## 5. Canonical forward and inverse correction placement

The correction is applied **exactly once**, as a spherical rotation of the sky direction in the
hour-angle frame, on the two faces of the transform pair:

- **Forward** — after `equatorial()` produces the uncorrected sky coordinate: `(RA, Dec) →
  (H, Dec) → R· → (H', Dec') → (RA', Dec')`. This is a single-instant reconstruction, so a post-step
  rotation at the observation instant is exact. Every reporting consumer (`RightAscension`,
  `Declination`, `Altitude`, `Azimuth`, `DeviceState`, `Status`) then reports corrected coordinates
  automatically.
- **Inverse** — **inside the reverse geometry, at each mechanical target resolution** (R09/R13). The
  rotation is carried in `GeometryContext.Sync` (nil = uncorrected) and applied to the
  hour-angle/declination direction immediately after the planner derives `H` from the target's RA.
  - **German** — `germanPlanGoto` resolves at the request instant **and** re-solves at the estimated
    arrival instant; both resolutions read the same `ctx.Sync`, so the correction is evaluated at the
    *same* astronomical instant as each mechanical solve.
  - **Fork** — the reverse (`forkEquatorialToAxis`) does arrival compensation per candidate. The
    corrected direction is enumerated at the request instant, and **re-corrected at the estimated
    arrival hour angle** (`H + sidereal·duration`) inside the candidate loop, so both the mechanical
    RA and DEC destinations reflect the correction at the arrival instant (R13); the arrival hour
    angle is unwrapped onto the request-instant branch so a candidate crossing the ±180° boundary
    advances continuously (R17). The pole branch, entered only within `poleCosEps` of the pole, keeps
    the RA axis: at the exact mechanical pole the RA axis is degenerate, so an RA-only advance does
    not change the represented pointing direction. For a nontrivial correction the true target
    `R(pole)` is a fixed hour-angle direction whose arrival-time sidereal drift cannot be "led" by a
    mechanical-RA move while the DEC axis stays at the pole; that residual (sidereal × DEC-slew
    duration) is a **documented, bounded second-order approximation** for this measure-zero target
    (R27), not a corrected trajectory. This is a single first-order arrival estimate, not an exact
    trajectory solution; for a nil correction it reduces byte-for-byte to the existing "advance RA by
    the sidereal rate" behaviour.
  No second planning engine is introduced: the existing pier-side policy, arrival compensation, limits
  and deterministic tie-breaking are unchanged, and a nil `Sync` reproduces the ASTRO01 behaviour
  exactly.

Because `H = 15·(LST − RA)`, the forward face is a pure post-rotation on the existing `(RA, Dec)`;
the inverse face threads the rotation through the existing planner, so the correction is
geometry-agnostic (the same `syncRotation` serves German and fork).

**Coordinate taxonomy (no double correction).** Two distinct kinds of RA/DEC are kept separate:

1. **True sky coordinates** (never corrected in place): the AST06 catalog positions
   (post-precession), operator-entered coordinates, and the Alpaca
   `TargetRightAscension`/`TargetDeclination`/Sync reference. These flow untouched into the inverse
   path, which applies the correction once.
2. **Uncorrected astronomical coordinates** derived from mechanical position: the raw output of
   `equatorial()`. Only these are corrected in the forward path.

A bright-star (AST06) target is a true-sky input to the inverse path and is corrected once — never
pre-corrected in the catalog, never corrected twice.

**Mechanical limits** continue to be evaluated on actual mechanical positions and destinations. The
planner's limit admission runs on the mechanical destination `mech_dest`, not on the sky target, so
the correction cannot widen or bypass limits. The forward correction never feeds a mechanical limit.

**Mathematical inversion ≠ mechanical GOTO (R02).** The inverse correction is *mathematically* exact
— `R⁻¹·R = I` — so the inverse-corrected target always recovers the original uncorrected coordinate.
This does **not** guarantee that a GOTO to the synced coordinate issues no motion: the existing
planner may select a different pier side (its asymmetric AUTO policy), apply arrival-time
compensation (advancing the RA axis by the sidereal rate over the estimated duration), or see a
mechanical position that has since drifted under tracking. Sync followed by GOTO to the same
coordinate may therefore still command a (small) move; the "no motion" outcome is only asserted for
the *astronomical* target, not for the mechanical execution, unless the planner itself demonstrates
it. The design makes no no-motion guarantee.

---

## 6. Reference lifetime and invalidation matrix

The reference is a **gateway-owned, in-memory, session-scoped** value (R11). It lives only for the
current connection session; it is never persisted and never recovered across sessions. Persistent
storage is **not** introduced in AST01: a sync is an explicit per-session operator act, cheap to
re-establish, and persisting a stale correction across an uncontrolled physical change would be
unsafe.

Invalidation is **event-driven** and, because the reference is session-scoped, the session teardown
(`disconnectLocked`) clears it on any disconnect or session replacement. Within a session, the
following events additionally invalidate it:

| Event | Invalidates? | Rationale |
|---|---|---|
| Application restart | **Yes** (in-memory) | no persistence in AST01 |
| **Session disconnection or replacement** (any reason) | **Yes** | session-scoped (R11) |
| Firmware reboot / `Reset()` / profile change / different mount | **Yes** | all terminate or replace the session |
| `SetHome` / `set_home` (SET_HOME command) | **Yes** | redefines the mechanical zero point |
| `position_uncertain` latched (motor power loss) | **Yes** | mechanical position no longer trustworthy (SAFE-002) |
| Site latitude/longitude change | **Yes** | ambiguous — may mean the mount was physically moved / re-aligned; conservative invalidation |
| **Manual UTC offset change** (`SetUTCDate`) | **Yes** (R05) | see below |
| `FindHome` (SlewTo to `(0,0)`) | **No** | ordinary movement to the origin; the zero point is unchanged |
| `Park` / `Unpark` | **No** | ordinary movement; mechanical reference unchanged |
| Maintained tracking / ordinary motion (Slew, MoveAxis, PulseGuide) | **No** | does not change the mechanical reference |
| Normal advancing astronomical time | **No** | the rotation is applied at the current instant |
| **MA09 microstep-resolution change** (alone) | **No** (R11) | does not change canonical mechanical position or the mechanical reference |

**Why a manual UTC change invalidates the correction (R05).** The rotation axis `w` is expressed in
the hour-angle frame, whose origin is the current LST. A clock error `δ` rotates *both* the computed
and the reference direction about the pole, so the estimated `R` is `Q(δ) R Q(δ)⁻¹` — the correction
*absorbs* the clock error. A subsequent manual clock correction therefore invalidates `R`. Natural
time advance does **not** invalidate it: `R` is fixed and is applied to the direction reconstructed at
the current instant. Recommendation: invalidate on any `SetUTCDate` (an effective manual UTC
reference change).

**Session scoping (R11).** Scoping the reference to the session removes the need for any
`boot_id`/geometry comparison and, crucially, avoids retaining a correction across an uncontrolled
**out-of-band** mechanical reference change that could occur while disconnected (e.g. a SET_HOME
issued outside the gateway's own API). A new session therefore always starts uncorrected; the
operator re-syncs. MA09 microstep changes do not invalidate the reference on their own, because they
do not change the canonical mechanical position or reference.

---

## 7. Operational preconditions and rejection behavior

`SyncToCoordinates(RA, Dec)` is a **read-only** operation with respect to the firmware (it issues a
fresh STATE, no motion, no tracking interruption). It rejects — preserving any prior valid reference —
unless all of the following hold; each rejection maps to a specific Alpaca error:

1. **Connected** — a captured, current session, else `NotConnected` (1031).
2. **Valid inputs** — `RA ∈ [0, 24)` hours, `Dec ∈ [−90, 90]` degrees, both finite, else
   `InvalidValue` (1025); an antipodal reference is also `InvalidValue`.
3. **Not parked** — else **`InvalidWhileParked` (1032)**, per the ASCOM contract (R03/R10/R19).
4. **Valid position** — `PositionUncertain == false`, else `InvalidOperation` (1035).
5. **Not in error** — `state != "error"`, else `InvalidOperation`.
6. **Not moving** — reject finite slewing (`state == "slewing"`), active manual MoveAxis
   (`MoveAxisRaActive || MoveAxisDecActive`), **and active PulseGuide**
   (`PulseGuideRaActive || PulseGuideDecActive`) — R04. All three map to `InvalidOperation` (1035).
7. **Astronomical context** — confirmed site (both lat and lon), else `InvalidOperation` (1035) for
   Sync (R23); the shared `errSiteNotConfigured` used by `SlewTo` and the reads still maps to
   not-connected (1031). A context *revision* change mid-Sync (site/time invalidation, R16) also maps
   to `InvalidOperation` (1035).

**Maintained astronomical tracking is permitted.** Plate-solving is performed while the mount tracks
sidereally; the mechanical position is captured from a fresh, coherent STATE read under `opMu`, and
the correction is a fixed rotation applied at the current instant (§4.4), so a Sync during maintained
tracking is well-defined and safe. It is explicitly distinguished from finite motion (slewing),
manual motion (MoveAxis) and guide pulses, which are rejected. During maintained tracking the axes
continue to advance normally; "no motion" means Sync itself introduces no additional movement — it
does not freeze the mount.

**Target publication (R03/R18).** A successful `SyncToCoordinates(RA, Dec)` sets
`TargetRightAscension = RA` and `TargetDeclination = Dec` **and establishes both independent validity
flags** (`targetRaSet`, `targetDecSet`), published under `mu` atomically with the reference. Target
validity is represented independently per coordinate: `SetTargetRA`/`SetTargetDec` set their own flag;
zero is a valid value; session reset clears both.

**`SyncToTarget()`** reads the target and both validity flags under the same `opMu` hold as the
establishment (so it cannot apply one session's target to a replacement session), requires **both**
coordinates configured (else `ValueNotSet`, 1026), and delegates to the same establishment path.

**Semantics.** A successful Sync replaces the previous reference (never accumulates); a rejected Sync
leaves the previous reference intact; Sync issues no motion command and does not interrupt tracking;
Sync never modifies canonical position, HOME, calibration, motor config or limits. A rejected Sync
has no side effects: no cache invalidation, no command, no reference change.

---

## 8. Concurrency and state consistency

Lock order `opMu → reqMu → mu` is preserved; no new lock is introduced. `reqMu` is the proto client's
internal one-outstanding-request serialization, acquired inside `loadStateLocked` round-trips.

**Coherent mechanical position.** Sync acquires `opMu`, then a fresh `loadStateLocked(c)`
(session-bound, restart-detecting), so the mechanical axes, `PositionUncertain` and state are one
coherent firmware observation. **A fresh STATE request during Sync is legitimate** — STATE is
read-only; Sync issues no mutation command and no tracking change (R06).

**Atomic publication with a context revision (R12/R20).** Sync holds `opMu` for its whole
capture–compute–publish span, which serializes it against motion operations, other Syncs and session
replacement (`disconnectLocked` also takes `opMu`). The site setters (`SetSite`, `SetSiteLatitude`,
`SetSiteLongitude`) and the UTC setter (`SetUTCDate`) — the only reference-invalidating paths that
previously ran outside `opMu` — now **also acquire `opMu` first** (R20), so every astronomical
reference mutation is serialized under the existing lock and the GOTO/Sync context cannot change
between planning and admission. `opMu → reqMu → mu` (with `opMu → configMu → mu` for the site
setters) is preserved; `mu` is never held across serial communication. A monotonic `astroRev uint64`
(guarded by `mu`) remains as a defensive invariant:

1. `astroRev` is incremented on every reference-invalidating context change (site lat/lon set,
   UTC-offset set, `SetHome`, `Reset`, session disconnect, and a latched `position_uncertain`).
2. Sync captures `astroRev` together with its session/site/time snapshot, computes `R` (pure, no
   locks), then under one `m.mu.Lock()` re-asserts `astroRev` unchanged and `m.conn == c` before
   publishing the reference and the target coordinates.

The revision guard catches A → B → A and the publish is atomic with respect to the `mu`-guarded
mutations; no new lock or lock hierarchy is introduced.

**Serialization with GOTO (R20/R22).** `SlewTo` and `Sync` run their whole plan + admission under
`opMu`; `SlewToTarget` reads the target under the same `opMu` hold (via `slewToLocked`), so an
old-session target cannot reach a replacement session. `DestinationSideOfPier` and the reporting
reads may hit the cache without `opMu`; they read the reference under `mu` and can only observe the
old or the new value — safe because Sync does not change mechanical state.

**`position_uncertain` invalidation (R06).** Invalidation is wired into `loadStateLocked` (the single
fresh-STATE acquisition path): whenever a fresh STATE reports `PositionUncertain == true`, the
reference is cleared under `mu`. Sync itself also rejects an uncertain position (precondition 4).

**No resurrection (R12).** The reference is written in exactly one place — the guarded Sync
publication — and cleared under `mu`. A Sync that began before an invalidation fails its `astroRev`
re-check and aborts, so it cannot republish a stale reference over a concurrent invalidation.

**No duplicate state cache, no canonical-position rewrite.** Sync adds a single gateway-owned field; it
does not touch `m.conn`, the session-owned STATE/CONFIG caches, or any mechanical value. The existing
STATE cache remains valid (the mechanical state did not change).

---

## 9. Production file scope

**CP1 — implemented.**

| File | Change |
|---|---|
| `internal/mount/sync_rotation.go` (new) | `syncRotation` type + pure math: `computeSyncRotation` (shortest-arc establishment, identity/antipodal/non-finite handling), `hadecToVec`/`vecToHaDec` (embedding/recovery with `atan2` declination), `rotateHADec`/`rotateVec` (Rodrigues), `applySyncForward` |
| `internal/mount/geometry.go` | `GeometryContext.Sync` field; inverse rotation in `germanEquatorialToAxis` (each resolution) and `forkEquatorialToAxis` (at the arrival instant, both axes — R13) |
| `internal/mount/state.go` | `equatorial(..., sync)` forward post-rotation; `astroContext` + `captureAstro()` coherent capture (R14); `observation.sync`; consumers thread it |
| `internal/mount/slew.go` | `planDestination(..., sync)` sets `ctx.Sync`; `SlewTo` passes it; `SlewToTarget`/`SetTarget*` use an explicit `targetSet` flag |
| `internal/mount/mount.go` | `sync` + `astroRev` + `targetRaSet`/`targetDecSet` fields; `ErrParked`/`ErrTargetNotSet`/`invalidOperation`; `invalidateSync()`; `disconnectLocked`/`loadStateLocked` invalidate on session teardown and `position_uncertain` |
| `internal/mount/sync.go` (new) | `SyncToCoordinates`/`SyncToTarget`/`syncToCoordinatesLocked`: §7 preconditions, fresh STATE, `astroRev`-guarded publication (§8), independent target publication (R18) |
| `internal/mount/config_file.go`, `time.go`, `limits.go` | invalidate on site lat/lon change, `SetUTCDate`, `set_home` |
| `internal/mount/astronomy.go`, `device_state.go`, `status.go`, `brightstars.go` | forward/reporting consumers use `captureAstro()` (session-bound, R16) |

**CP3 — implemented.**

| File | Change |
|---|---|
| `internal/alpaca/constants.go` | `ErrNotConnected` → 1031, add `ErrValueNotSet` (1026), `ErrInvalidWhileParked` (1032) — R19 |
| `internal/mountaplaca/errors.go` | map `mount.ErrParked` → 1032, `mount.ErrTargetNotSet` → 1026 |
| `internal/mountaplaca/methods.go` | `putSyncToCoordinates`, `putSyncToTarget` (delegate to the mount operation) |
| `internal/mountaplaca/capabilities.go` | `getCanSync` → `notError()`; `getCanSyncAltAz` stays false |

`SyncToAltAz` stays Not Implemented (equatorial mount); no new Alpaca member; no vendor command.

---

## 10. Implementation checkpoint plan

1. **CP1 — model + forward/inverse — done.** Rotation type and math, forward post-rotation, inverse
   rotation at the planner's resolution instants; uncorrected behaviour preserved exactly (nil sync).
2. **CP2 — Sync establishment — done.** `SyncToCoordinates` (establishment, preconditions, atomic
   publication, target publication), session-scoped invalidation, coherent `captureAstro()` snapshot,
   fork arrival-time correction.
3. **CP3 — Alpaca surface — done.** `CanSync`, `SyncToCoordinates`, `SyncToTarget`, official error
   registry (R19), independent target validity (R18), session-bound context (R16), fork angular
   continuity (R17).
4. **CP4 — regression + owner functional acceptance:** the focused regression cases (§11) plus the
   owner Alpaca/NINA acceptance (§12); final regression campaign after functional acceptance.

Per the iteration policy (§14 of the task): focused compilation and functional validation happen per
checkpoint; comprehensive new test coverage and the full automated regression campaign belong to
final functional acceptance, not every intermediate checkpoint. Existing tests are never weakened.

---

## 11. Final regression plan

**Mathematical correctness (unit, host, no hardware).** Exact agreement at the sync point; forward↔
inverse identity (`R⁻¹R = I` on the sphere); identity sync (zero error → no-op); antipodal rejection;
RA wrapping across `0/24h`; pole-adjacent behavior (Dec bounded by construction, HA indeterminate at
the exact pole per the pre-existing convention); tracking time-evolution (a pure polar-misalignment
error stays corrected over hour-angle advance); German east/west and fork north/south; pier-side
selection unchanged; a target beyond the pole after inverse-correction maps to unreachable.

**Functional/interoperability (integration tag, no hardware).** `CanSync`/`CanSyncAltAz`;
`SyncToCoordinates`/`SyncToTarget` HTTP 200 envelope with correct `ErrorNumber`; invalid value (1025),
**parked (1032)**, not-connected (1027 — the pre-existing gateway value; official is 1031, §2) and
invalid-operation (1035) mapping; **successful Sync updates `TargetRightAscension`/
`TargetDeclination`**; repeated Sync replaces; rejected Sync preserves;
no firmware command issued during Sync (protocol-level assertion — STATE read only).

**State/lifecycle.** Reference invalidated on boot change, SetHome, Reset, site change, UTC change,
`position_uncertain`; preserved across same-`boot_id` reconnect; mechanical limits still enforced with
an active correction; session isolation (a stale session's Sync cannot publish into a replacement
session).

**Concurrency.** `-race` pass on concurrent Sync + RA/DEC reads + GOTO + site/UTC setters; lock-order
preservation (`opMu → reqMu → mu`); no new lock; publication atomic with respect to site/time setters
(validate-then-commit); an invalidated reference cannot be resurrected.

**Absence of physical movement / firmware reference change during Sync** — asserted at the protocol
layer (Sync sends only STATE, a read) and in the integration fixture (mechanical STATE unchanged
before/after).

---

## 12. NINA hardware acceptance plan (owner-executed; hardware-dependent — not run in CP0)

Separate **mathematical correctness** (regression above), **functional interoperability** (NINA talks
to the driver), and **measured physical pointing accuracy** (the real test).

1. Connect mount in NINA; confirm `CanSync` true, `EquatorialSystem` mean-of-date, RA/DEC/SideOfPier/
   SiderealTime report.
2. Slew to a known bright star (AST06 target or manual), center it, then **plate-solve** in NINA.
3. Confirm NINA's Sync path (`SyncToCoordinates`/`SyncToTarget`) succeeds, that reported RA/DEC now
   equal the plate-solve solution, and that `TargetRightAscension`/`TargetDeclination` reflect the
   synced coordinates.
4. **Parked check:** park, attempt Sync, confirm NINA receives the parked error (1032).
5. **No-motion check:** record mechanical axis angles immediately before and after Sync — unchanged by
   Sync itself (tracking may legitimately continue).
6. **Re-Sync replaces:** solve again, sync again, confirm the new reference (no accumulation, no drift).
7. **GOTO after Sync:** slew to a second target far from the sync point; confirm the pointing error is
   dominated by the residual model (it will not be zero — the single-point correction is local and
   degrades with distance and across a flip; record the residual as the AST02 input).
8. **Meridian flip:** after a flip, re-solve; confirm the DEC residual may flip sign (the documented
   DEC-index limit) and record it.
9. **Invalidation:** `Reset`, power-cycle, `SetHome`, or a site/UTC change, then confirm the reference
   is gone (uncorrected reporting resumes) and NINA does not silently reuse it.

Measured physical accuracy is informational; it does not certify the mathematical model (which is
validated host-side) and it does not pass or fail AST01's functional acceptance by itself.

---

## 13. Decisions requiring owner approval

1. **Adopt the shortest-arc rotation model (R01)** — confirm the recommendation over the rejected
   constant-offset model.
2. **In-memory, session-scoped reference only** (no persistence, invalidated on session
   disconnection/replacement — R11) — confirm.
3. **Manual UTC change invalidates the reference** (R05) — confirm the recommendation.
4. **Sync rejects parked (1032), active PulseGuide, slewing, manual, uncertain** (R03/R04) — confirm
   the stricter precondition set.
5. **Minimum Alpaca set = `CanSync` + `SyncToCoordinates` + `SyncToTarget`**, with `SyncToAltAz`/
   `CanSyncAltAz` remaining Not Implemented, and **successful Sync updates the target coordinates**
   (R03) — confirm.
6. **Site lat/lon change invalidates the reference** (conservative) — confirm.
7. **`ErrNotConnected` corrected to 1031** (R19) — a gateway-wide standards correction applied in AST01;
   the stale `1027` prose in accessory-package comments is left for a separate doc pass.
8. **Independent per-coordinate target validity** (`targetRaSet`/`targetDecSet`, R18) — replaces the
   single flag and the old `(0,0)` sentinel; confirm the semantics (a setter sets its own flag; zero
   is valid; both required for SlewToTarget/SyncToTarget).
9. **MA09 microstep changes do not invalidate the reference** (R11) — confirm.
10. The documented **German pier-side DEC-index limitation** (single-point cannot correct it) — confirm
    acceptance and deferral to AST02.
11. **`EquatorialSystem` remains `1`** (topocentric/mean-of-date); the nutation/aberration omission is
    a documented pre-existing approximation, out of AST01 scope (R03) — acknowledge.

---

## 14. Non-goals (KISS / YAGNI / DRY)

No alignment solver, no least-squares, no multi-point history, no generalized rotation/model
framework, no persistence/schema change, no new wire command, no vendor Alpaca command, no duplicate
mechanical cache, no canonical-position rewrite. The single shortest-arc rotation is the minimal
representation of the required correction, not an AST02 model. AST02 remains future work and is not
blocked by this design.
