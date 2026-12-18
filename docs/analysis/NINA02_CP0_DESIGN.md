# NINA02 — Dual Scope Alignment: CP0 design

**Status:** CP0 **approved**; **implementation and automated validation complete** (CP1, CP1.1, the
independent-review passes §11.1–§11.5, the offline OpenNGC catalog §11.4, and the final source-level
validation §11.6). The mathematical transformation (§5) is preserved. **Physical validation is explicitly
pending** (CP2, owner-performed); no physical acceptance is claimed. Nothing has been committed. This
record is maintained incrementally (WORKFLOW §13.1) and resumes from a fresh session.

**Initiative ID:** `NINA02` (owner-assigned). Follows `NINA01` and reuses its `internal/nina`
discovery/client machinery.

---

## 1. Objective and scope

Long-focal-length telescopes often cannot plate-solve reliably because their field of view contains too
few stars. NINA02 uses a wide-field guidescope as a **calibrated astrometric reference** for the main
telescope, without requiring perfect mechanical alignment between the two optical axes.

The feature is a new panel inside the existing **Tools** tab, named **"Dual Scope Alignment"**. It:

1. Selects two distinct local N.I.N.A. Advanced API V2 instances (Main Telescope, Guidescope).
2. Calibrates the **relative optical displacement** between the two optical axes from two simultaneous
   plate-solves (one per instrument), never issuing mount SYNC / slew / reslew / reference changes.
3. Computes, in Go, a mathematically correct single-point spherical/vector transform between the axes
   (§5).
4. Persists named calibration profiles under the existing gateway config conventions.
5. Resolves an astronomical object by name/catalog designation to J2000 coordinates.
6. Computes the **adjusted guidescope coordinates** (where the guidescope must point so the main
   telescope is centred on the object) and sends them — J2000, coordinates only — to the selected
   guidescope instance's Framing Assistant, reusing `nina.SetCoordinates`.
7. Adds the panel to Tools without disturbing the existing Slew-to-Coordinates / bright-star / NINA-send
   functionality.

**Explicitly out of scope:** firmware changes, Alpaca contract changes, a new plate-solving engine,
automatic telescope movement, guiding/imaging pipeline, dependency on our own physical mounts, and
multi-point flexure models. KISS/YAGNI/DRY apply throughout.

---

## 2. Existing implementation findings (verified source)

### 2.1 Reusable NINA discovery and client (`internal/nina`)

- `internal/nina/instance.go` — `Instance{Endpoint, CameraName, ProfileName, Connected}`; the common
  PascalCase envelope (`Response`/`Error`/`StatusCode`/`Success`/`Type`), `cameraInfo`, `profileInfo`.
  **CP1 adds `ProfileID`** (the stable profile `Id`, §7.3).
- `internal/nina/client.go` — package-level `getJSON(ctx, url, dst)` decodes the envelope and checks
  `Type == "API"` and `Success`; redirects refused; `Error` type for a `Success=false` envelope.
- `internal/nina/discover.go` — `Discover(ctx)` probes ports `1888..1895` (`defaultPort`, `probeCount`),
  validates `/v2/api/version`, enriches with camera (`/equipment/camera/info`, name only when `Connected`)
  and active profile (`/profile/show?active=true`); deterministic port order.
- `internal/nina/set_coordinates.go` — `SetCoordinates(ctx, endpoint, raDeg, decDeg)` →
  `/v2/api/framing/set-coordinates?RAangle=…&DECangle=…&rotation=0`; `validateEndpoint` restricts to
  loopback + the discovery port range; `framingURL` validates RA∈[0,360) / DEC∈[-90,90].

All of this is **reused unchanged** for NINA02. The only additions are a plate-solve request/response
and the result types (§7.1).

### 2.2 UI bindings and frontend

- `internal/ui/app.go:41-49` — `App.NinaDiscover()` and `App.NinaSendFraming(endpoint, raDeg, decDeg)`.
- `frontend/src/tabs/tools.js` / `tools.html` — the Slew-to-Coordinates panel, the bright-star selector,
  and the NINA framing send (state `nina`, `fetchNina`, `sendToNina`, `ninaTarget`/`ninaInstanceLabel`).
- `frontend/src/app.js:27-34` — `tabMixin('tools')` → `createToolsTab()`; Tools is always visible
  (`normalizeTab` pushes `'tools'` unconditionally), so the new panel is reachable even with no mount or
  accessory connected — exactly the "independent of any mount_panel-managed mount" requirement.
- `frontend/src/app-logic.js` — pure helpers `parseRA`/`parseDEC`/`normalizeRA`/`normalizeDEC`
  (sexagesimal + decimal), `ninaTarget`/`ninaInstanceLabel`, `fmt`. The Dual Scope panel adds pure
  display/validation helpers here, not in `app.js`.

### 2.3 Configuration persistence convention

- `internal/mount/config_file.go` — `configPath()` = `os.UserConfigDir()/mount_panel/config.json`;
  `saveConfigTo` writes atomically (temp file + rename); nullable fields distinguish "missing" from a
  valid zero. The `config` struct is **mount-owned** (site/guide-rate/stow) and must not absorb
  NINA-specific state. NINA02 follows the same *convention* (JSON in the user config dir, atomic write)
  in a **separate file** owned by the new dual-scope package (§7.3).

### 2.4 The gap

- There is **no plate-solve request** in `internal/nina` today (only `/version`, camera, profile, framing
  set-coordinates).
- There is **no dual-scope calibration domain** (transform, profiles, object resolution) anywhere.

---

## 3. Verified external contract — N.I.N.A. Advanced API V2 plate solving

Authoritative upstream: `https://github.com/christian-photo/ninaAPI` (plugin, MPL-2.0), shallow-cloned
and read at HEAD for this analysis. The generated spec `ninaAPI/api_spec.yaml` (version **2.2.15**) was
read alongside the C# source. Findings below are **source-verified**, not inferred.

### 3.1 There is no dedicated plate-solve controller

The `WebService/V2/` tree has no `PlateSolve.cs`; plate solving is implemented inside two existing
partials:

- `ninaAPI/WebService/V2/Equipment/Camera.cs` — capture + optional solve (`/equipment/camera/capture`).
- `ninaAPI/WebService/V2/Application/Image.cs` — solve of an existing image
  (`/image/{index}/solve`, `/prepared-image/solve`).

### 3.2 Capture + solve in one call (the calibration primitive — approved R04)

`GET /v2/api/equipment/camera/capture` (`Camera.cs:549`, handler `CameraCapture`). The approved
calibration call is:

```
GET /v2/api/equipment/camera/capture?solve=true&waitForResult=true&omitImage=true&save=false&duration=-1
```

Relevant query parameters (verbatim from `api_spec.yaml:973+`):

| Param | Meaning |
|---|---|
| `solve` | Whether to solve the image. |
| `duration` | Exposure seconds; spec says "If omitted the exposure time for plate solving will be used". |
| `waitForResult` | Await capture (+solve) completion and return the result. |
| `omitImage` | Return only the plate-solve result, not the base64 image. |
| `save` | Save the image to disk (needs to be set when capturing). |
| `getResult` | Return the result of an already-running/in-progress capture. |

Flow when `solve=true` (`Camera.cs:644-724`): a `Task` captures via
`AdvancedAPI.Controls.Imaging.CaptureImage(...)`, prepares the image, and — when `solve` — builds a
`CaptureSolverParameter` and calls `captureSolver.Solve(renderedImage.RawImageData, solverParameter, …)`,
storing the result in the static `plateSolveResult` field (`Camera.cs:162`). With `waitForResult=true`
the handler awaits the task and re-enters the `getResult` branch, returning
`CaptureResponse { Image, PlateSolveResult }` (`Camera.cs:646,650`); `omitImage=true` gives `Image=null`.

**The solve is inert with respect to the mount.** The only mount interaction is reading
`AdvancedAPI.Controls.Mount.GetCurrentPosition()` (`Camera.cs:569`, `Image.cs:567`) as the **search
hint** (`Coordinates` in `CaptureSolverParameter`). There is **no** `Sync`, `Slew`, `SlewTo`, `SyncTo`,
`SlewToCoordinates` or mount-reference call in the solve path. `plateSolveResult` is set only by
`captureSolver.Solve(...)`. The framing `slew` endpoint (`Framing.cs`, `/framing/slew`) is separate and
is never called.

### 3.3 Solve of an already-captured image

- `GET /v2/api/image/{index}/solve` (`Image.cs:524`, `SolveImage`) — solves history image `index`,
  returns the same `PlateSolveResult`; `imageType` optional.
- `GET /v2/api/prepared-image/solve` (`Image.cs:513`, `SolvePreparedImage`) — solves the cached
  `ImageWatcher.PreparedImage`, 404 if none.

Both use the same solver + `CaptureSolverParameter` (hint = mount current position) and return
`plateSolveResult`. These are the fallback when the operator prefers to capture manually.

### 3.4 `PlateSolveResult` schema (exactly what we decode)

The native N.I.N.A. type `NINA.Platesolving.PlateSolveResult` (read from
`bitbucket.org/Isbeorn/nina`, `NINA.Platesolving/PlateSolveResult.cs`) declares, and the plugin
serializes directly into the envelope `Response`:

- `Coordinates` — `NINA.Astrometry.Coordinates`; **the setter transforms the value to `Epoch.J2000`**
  (`set => coordinates = value?.Transform(Epoch.J2000)`), so solved coordinates are **always J2000**.
  The JSON shape (from `api_spec.yaml:1116-1128`) is `RA` (hours), `RADegrees`, `Dec`, `DECDegrees`,
  `Epoch` (int).
- `PositionAngle` — `double` (degrees); the solved field orientation. This is the field we use to
  anchor the instrument frame (§5.2).
- `Pixscale` — `double` (arcsec/pixel). **The native property is `Pixscale`; the `api_spec.yaml` spells
  it `PixelScale` (line ~1127) — a spec-vs-source discrepancy to confirm against a live instance in CP1.**
- `Radius` — `double` (degrees; half-diagonal field radius).
- `Flipped` — `bool` (handedness/mirror flag).
- `Success` — `bool`.
- `Orientation` — `double`, marked `[Obsolete("Use PositionAngle instead")]`, computed as `360 −
  PositionAngle`.
- Derived diagnostics `RaErrorString`/`RaPixError`/`DecPixError`/`DecErrorString`.

For the calibration we need: `Coordinates.RADegrees`, `Coordinates.DECDegrees`, `PositionAngle`
(instrument frame anchor), and `Success` (guard). These decoded fields are `*float64` so a
missing/omitted value is distinguished from a legitimate zero; `PlateSolveResult.Solved()` rejects a
failed solve and any absent, non-finite or out-of-range field (CP1 R04). `Pixscale`/`Radius`/`Flipped`
are decoded as diagnostics only.

### 3.5 The two endpoints + result, per instance, is sufficient

For each selected N.I.N.A. instance the gateway issues one `capture?solve=true&waitForResult=true&
omitImage=true&save=false&duration=-1` and decodes `PlateSolveResult`, giving the solved J2000 centre
and position angle **without motion or SYNC**. This satisfies requirement 2 and the no-SYNC/no-slew
constraint.

### 3.6 Mount geometry and side of pier (for automatic pier-side recording)

`GET /v2/api/equipment/mount/info` (`Mount.cs:98`) returns a `MountInfo` (a `TelescopeInfo` subclass
with a `TrackingMode` field). The serialized shape (api_spec.yaml `MountInfo` schema) includes:

- **`SideOfPier`** — `"pierEast" | "pierWest" | "pierUnknown"`: the mount's **current** side of pier.
- **`AlignmentMode`** — `"AltAz" | "Polar" | "GermanPolar"`: the mount geometry. `Polar` is an
  equatorial fork (no meridian flip, DOM-003); `GermanPolar` is a German equatorial (meridian flips).
- `TimeToMeridianFlip`, `CanSetPierSide`, `Slewing`, `AtHome`, `AtPark`, etc.

**API limitation (verified):** the Advanced API V2 does **not** expose a destination side of pier
(ASCOM's `DestinationSideOfPier` is a method, not a `TelescopeInfo` property, and no endpoint predicts
the side an arbitrary target will slew to). Therefore the destination side for a German-equatorial slew
cannot be reliably determined from the API, and — per the owner's instruction not to infer it from hour
angle alone — the correction is **not** auto-flipped. The calibration records `SideOfPier` +
`AlignmentMode` as metadata (fork `Polar` mounts need no flip rotation); the German-equatorial
destination-side determination remains a documented limitation (§8).

---

## 4. Object name resolution — embedded OpenNGC catalog

Object search resolves a name or catalog designation (M42, NGC 253, IC 434, …) to J2000 coordinates from
a **fully offline** catalog, replacing the earlier CDS Sesame online resolver (see §11.4).

- **Dataset:** the official OpenNGC `database_files/NGC.csv` and `database_files/addendum.csv`
  (`github.com/mattiaverga/OpenNGC`, **CC BY-SA 4.0**). `NGC.csv` is 32 semicolon-separated columns
  (properly quoted); `Name` (0), `Type` (1), `RA` (2, `HH:MM:SS.SS` hours), `Dec` (3, `±DD:MM:SS.S`),
  `M` (23), `NGC` (24), `IC` (25), `Identifiers` (27), `Common names` (28).
- **Reduced catalog (`catalog_gen.go` → `catalog.csv`):** one line per object with valid J2000
  coordinates — `<ra_deg>;<dec_deg>;<primary>|<alias>|…` — carrying the primary identifier, the Messier
  and alternate NGC/IC cross-references, the other-catalog `Identifiers`, and the `Common names`. Rows
  with empty/invalid coordinates and `Type=NonEx` are excluded; duplicate entries (the `Dup` type and
  their masters share coordinates) are de-duplicated by position. The generator is reproducible from the
  pinned OpenNGC source.
- **Embedding/indexing:** `catalog.go` embeds `catalog.csv` with `go:embed`, loads it once (`sync.Once`)
  into a `map[normalized][]entry`. Identifiers are normalized — uppercase, whitespace removed, leading
  zeros stripped after a letter prefix — so `M42`/`M 42`/`NGC1976`/`NGC 1976` all match.
- **Semantics:** `Resolve(name)` is case-insensitive, returns the single J2000 position, and reports an
  error for an unknown or **ambiguous** name (a normalized key mapping to more than one distinct
  position); coordinates are never invented. Manual RA/DEC entry remains available for objects not in the
  catalog.

No HTTP client, endpoint, fallback, network dependency, timeout, compression, SQLite or online update is
used; no additional UI configuration is introduced. Solar-system objects are out of scope.

---

## 5. Calibration mathematics (final — exact instrument-frame vector)

### 5.1 Why a fixed celestial rotation is wrong

The physical displacement between the two optical axes is fixed in the **instrument** frame (the two
tubes are rigidly co-mounted), not in the celestial frame. A rotation **R** computed once in RA/DEC
("celestial frame") does not transport correctly to another pointing: the instrument's orientation
relative to the celestial sphere — and the local tangent basis itself — changes with pointing and pier
side. The corrected model **stores the guide direction in the main telescope's local optical frame** and
**reconstructs the guide pointing in the target's local frame** using the main telescope's solved
position angle.

### 5.2 Reference frames

Pointing vector and local tangent basis at (α, δ) (α = RA in radians, δ = Dec):

- **r̂**(α,δ) = (cos δ cos α, cos δ sin α, sin δ) — pointing unit vector.
- **ê**(α) = (−sin α, cos α, 0) — local **east** (increasing RA).
- **n̂**(α,δ) = (−sin δ cos α, −sin δ sin α, cos δ) — local **north** (toward the pole).

The main camera frame at roll θ (θ = position angle, the angle east-of-north of the camera +Y "up"
axis) is the tangent basis rotated by θ:

- **ŷ**(θ) = cos θ·**n̂** + sin θ·**ê** — camera "up".
- **x̂**(θ) = −sin θ·**n̂** + cos θ·**ê** — camera "right".

{x̂, ŷ, r̂} is an orthonormal, right-handed frame with r̂ the optical axis.

### 5.3 Calibration — express the guide axis in the instrument frame (exact)

Solve main → **m** = **r̂**(α_m, δ_m) and position angle θ_m. Solve guide → **g** = **r̂**(α_g, δ_g).

Express **g** as the coordinates of the calibration instrument basis {x̂(θ_m), ŷ(θ_m), **m**}:

```
dx = g · x̂(θ_m)
dy = g · ŷ(θ_m)
dz = g · m
```

Store the exact direction vector (dx, dy, dz) together with the reference roll θ_m and the instrument
identities (§7.3). **No small-angle approximation is used:** (dx, dy, dz) is the full direction of the
guide axis in the main instrument frame, and dz = cos(offset angle) ≈ 1 for small offsets. The guide
camera's own roll θ_g is a **diagnostic only** and does not enter the transform (only the guide *axis*
matters).

### 5.4 Adjustment — reconstruct the guide direction (exact)

For a target **t** = **r̂**(α_t, δ_t) and a destination main roll θ_t, rebuild the destination instrument
basis {x̂(θ_t), ŷ(θ_t), **t**} and reconstruct the guide direction:

```
gTarget = dx · x̂(θ_t) + dy · ŷ(θ_t) + dz · t
```

Normalize `gTarget` (it is a unit vector up to floating-point, since (dx,dy,dz) is unit in the
orthonormal calibration basis and the destination basis is orthonormal) and convert back to (α_g′, δ_g′):
δ = asin(z), α = atan2(y, x) wrapped to [0, 2π).

At θ_t = θ_m and **t** = **m**, the destination basis equals the calibration basis, so `gTarget = g`
**exactly** — the identity check holds with no approximation, which guarantees reconstruction of the
original guide vector at the calibration pointing.

### 5.5 Destination roll θ_t and pier side (R02)

θ_t must be the main instrument's roll at the destination. Under **fixed-camera equatorial** operation
(the supported assumption):

- The field does not rotate between pointings (zero parallactic angle), and the camera is fixed (no
  rotator), so θ is constant per pier side.
- θ_t = θ_m on the **same** side; θ_t = θ_m + 180° across a **meridian flip** (German geometry).

The destination side is **not inferred from hour angle**. It is determined as follows (see §7.5 and
`ui.dualScopeFlip`):

- **Fork (`AlignmentMode == "Polar"`)** — no meridian flip, so θ_t = θ_m (reliable, no limitation).
- **German equatorial (`AlignmentMode == "GermanPolar"`)** — the destination side is predicted by our
  mount's `DestinationSideOfPierJ2000` (the same planner as SlewTo, precessing the J2000 target to
  mean-of-date) **only when the calibration's recorded N.I.N.A. telescope identity verifiably matches the
  mount this gateway controls** (`ninaControlsOurMount`); it is never assumed merely because the mount is
  connected. If the calibration side and the destination side differ, θ_t = θ_m + 180°.
- **Unavailable** (mount disconnected, site unconfigured, target unreachable, identity unverified, or an
  unknown/other geometry) — the correction assumes the calibration side (`θ_t = θ_m`) and the UI displays
  a clear limitation; it is never silently assumed as correct.

### 5.6 Supported assumptions (to verify before CP1)

1. Equatorial mount, well polar-aligned (no field rotation between pointings).
2. Fixed camera on the main OTA (no rotator) → roll constant per pier side.
3. Both instruments rigidly co-mounted (offset fixed in the instrument frame).
4. Same pier side between calibration and target (no rotation is applied; a German-equatorial flip
   requires recalibration — §5.5, §8).

### 5.7 Numerical examples (also the regression oracles)

Setup for all examples: θ_m = 0 (north-up), guide axis 0.1° to camera "right" (east at θ=0) of the main
axis, calibration main centre (α_m = 0h, δ_m = 0°). The stored exact direction is
(dx, dy, dz) = (sin 0.1°, 0, cos 0.1°) = (0.0017453, 0, 0.9999985).

| Case | Target (α_t, δ_t) | θ_t | Expected guide (α_g′, δ_g′) | Notes |
|---|---|---|---|---|
| Zero offset | any | any | = target | (dx,dy,dz) = (0,0,1) ⇒ gTarget = t |
| Identity | (0h, 0°) | 0° | (0h 0m 24s, 0°) | reconstructs **g** exactly at the calibration pointing |
| Different RA | (2h, 0°) | 0° | (2h 0m 24s, 0°) | 0.1° east = 24 s RA at δ = 0 |
| Different DEC | (2h, 60°) | 0° | (2h 0m 48s, 60°) | 0.1° along east ⇒ Δα = 0.1°/cos 60° = 0.2° |
| RA wraparound | (23h 59m 50s, 0°) | 0° | (0h 0m 14s, 0°) | wraps 24h → 0h |
| High DEC | (2h, 89°) | 0° | (≈ 2h 22m 55s, 89°) | Δα = 0.1°/cos 89° ≈ 5.73° |
| Meridian flip | (2h, 0°) | 180° | (1h 59m 36s, 0°) | x̂(180°) = −ê ⇒ 0.1° west |

These are the exact outputs the `internal/dual_scope` tests assert; the vector construction produces
them directly with no special-casing, so they act as independent oracles for RA wraparound, the `cos(δ)`
scaling, high-declination behaviour, zero offset and the flip.

### 5.8 Epoch consistency

Both plate-solve centres and the resolver are J2000; `nina.SetCoordinates` sends J2000. No
precession/nutation is applied in the transform — the calibration and the target are both J2000 and the
correction is a *relative* optical alignment, not an absolute pointing model.

---

## 6. Proposed functional behavior

1. **Instance selection** — a compact three-column layout: Main Telescope `<select>` (left), Calibrate and
   Save icon buttons (centre), Guidescope `<select>` (right), populated by `NinaDiscover` and labelled by
   `ninaInstanceLabel`. The two selections must be **distinct**. Available with or without a mount
   connection.
2. **Calibrate (icon button)** — for each selected instance, one approved
   `capture?solve=true&waitForResult=true&omitImage=true&save=false&duration=-1` call (§3.2), decode
   `PlateSolveResult`, and record the main instance's `SideOfPier` + `AlignmentMode` (§3.6). On success,
   compute the transform (§5) and show the measured angular offset, the reference roll θ_m, and the
   recorded side of pier. A failed solve surfaces that instrument's error and changes nothing.
3. **Save Configuration (icon button)** — persists the **single** calibration, overwriting any existing
   one. The calibration is restored when the application starts. No named profiles, profile selection,
   Save-As or Delete.
4. **Object search** — a text input + Search; resolves via the embedded OpenNGC catalog to J2000 RA/DEC
   and **populates the editable Original RA/DEC inputs** (clear error, no invented coordinates). Manual
   coordinates are also accepted without a search.
5. **Original / Adjusted coordinates** — two columns side by side. **Original RA/DEC are editable** inputs
   (sexagesimal, J2000, reusing `parseRA`/`parseDEC`/`normalizeRA`/`normalizeDEC`); **Adjusted RA/DEC are
   read-only**. The adjusted coordinates are recomputed on every valid change (token-invalidated, stale
   async results discarded).
6. **Send to Guidescope** — send the **adjusted J2000** coordinates to the selected **guidescope** via a
   single identity-verified Go operation (`dual_scope.SendAdjusted`, §7.2). Coordinates only — the
   operator then runs Slew and Center in N.I.N.A.
7. **No auto-motion anywhere** — Calibrate captures/solves (inert w.r.t. the mount), Send sets framing
   coordinates only. No meridian-flip rotation is applied (§5.5).

---

## 7. Proposed architecture and affected files

Follows CLAUDE.md: isolated packages, package-level functions, no DI, no interfaces for testing, no new
third-party dependencies, stdlib `net/http`.

### 7.1 `internal/nina` (additive)

- `platesolve.go` — `PlateSolveResult`/`Coordinates` result types (PascalCase JSON tags matching §3.4;
  `Pixscale` not `PixelScale`; the solved fields are `*float64` so a missing value is distinguished from
  a legitimate zero) and `CaptureSolve` + `PlateSolveResult.Solved()` (presence/range validation). Issues
  the approved `/equipment/camera/capture` GET (`duration=-1`) and decodes the `CaptureResponse` wrapper.
- `mount_info.go` — `MountInfo` + `GetMountInfo(ctx, endpoint)` decoding `SideOfPier` and `AlignmentMode`
  from `/equipment/mount/info` (§3.6).

### 7.2 `internal/dual_scope` (new, pure domain)

- `transform.go` — `Offset{Dx,Dy,Dz}` and pure functions `Transform(mainRA, mainDec, mainPA, guideRA,
  guideDec) → Offset` and `Adjust(offset, targetRA, targetDec, thetaDest) → (ra, dec)` implementing
  §5.2–§5.4 (exact basis + reconstruction). Pure, no I/O, fully unit-testable.
- `catalog.go` — `Resolve(name string) (Object, error)` against the embedded OpenNGC catalog
  (`go:embed catalog.csv`, indexed once into a normalized map); plus `normalizeIdentifier`.
- `catalog_gen.go` — the reproducible generator (`//go:build ignore`) that produces `catalog.csv` from the
  official OpenNGC `NGC.csv`/`addendum.csv`.
- `config.go` — `Load() (Calibration, bool, error)` / `Save(cal Calibration)` for the **single**
  persisted calibration (`dual_scope.json`, atomic write). `Load` validates the calibration and rejects an
  incomplete one (missing instrument identity or a zero-length/non-finite offset) rather than silently
  accepting it.
- `calibrate.go` — `Calibrate(ctx, main, guide nina.Instance) (Calibration, error)` calling
  `nina.CaptureSolve` on each, `transform.Transform`, and recording `SideOfPier`/`AlignmentMode` (§3.6).
- `adjust.go` — `AdjustTarget(cal Calibration, raDeg, decDeg, flipped bool) (Adjustment, error)`; `flipped`
  applies the 180° flip rotation.
- `send.go` — `SendAdjusted(ctx, cal Calibration, guideEndpoint, raDeg, decDeg, flipped bool) error`, which
  re-discovers the guidescope, verifies its instrument identity against the calibration (`identityMatches`,
  which requires the camera **and** the profile identity to match), then transforms and sends via
  `nina.SetCoordinates` (CP1 R02 + review finding 4).

### 7.3 Instrument identity and persistence (R03)

A N.I.N.A. port is transient (NINA01 §2.2). The single calibration identifies each instrument by its
**stable N.I.N.A. profile ID** (`/profile/show?active=true` → `Id`), preferred because it is stable
across sessions; it also records `ProfileName` and `CameraName` for display and fallback. `Instance`
gains a `ProfileID` field. The endpoint is resolved *fresh* at calibration/send time from `Discover` (as
NINA01 re-verifies before send) and is never persisted as identity. The camera is the physical optical
configuration and must match too — a matching profile ID alone never authorizes a different camera
(review finding 4). The calibration is restored on startup and overwritten on Save.

### 7.4 Independence from the mount package

The feature must work with no mount/accessory connection, so `internal/dual_scope` **does not import
`internal/mount`**. The transform is pure; the destination-side determination (which needs the mount) is
done in the `ui` layer (`ui.dualScopeFlip`), which reuses `mount.DestinationSideOfPierJ2000` only when the
mount is available. The pier side and mount geometry are otherwise read from the N.I.N.A. instance's own
`/equipment/mount/info`.

### 7.5 `internal/ui/app.go` (additive bindings)

- `DualScopeCalibrate(mainEndpoint, guideEndpoint string) (dual_scope.Calibration, error)`
- `DualScopeConfig() (*dual_scope.Calibration, error)` — the single saved calibration, or (nil, nil) when
  none is saved, or (nil, err) when the saved configuration is invalid.
- `DualScopeSaveConfig(cal dual_scope.Calibration) error`
- `ResolveObject(query string) (dual_scope.Object, error)`
- `DualScopeAdjust(cal dual_scope.Calibration, raDeg, decDeg float64) (dual_scope.Adjustment, error)`
- `DualScopeSendAdjusted(cal dual_scope.Calibration, guideEndpoint string, raDeg, decDeg float64) error`

`nina.SetCoordinates` is reused inside `SendAdjusted`; the send is a single identity-verified operation.

### 7.6 Frontend

- `tabs/tools.html` — the compact **Dual Scope Alignment** panel: three columns (Main selector · Calibrate
  + Save icon buttons with accessible tooltips · Guidescope selector), the calibration status line, the
  object search, and the two-column Original (editable) / Adjusted (read-only) coordinates.
- `tabs/tools.js` — `dualScope` state and handlers (`calibrateDualScope`, `saveDualScopeConfig`,
  `searchDualScopeObject`, `parseDualScopeOriginal`, `normalizeDualScopeField`,
  `computeDualScopeAdjustment` with a stale-discarding token, `sendAdjustedToGuidescope`,
  `fetchDualScopeConfig`), reusing `fetchNina`/`ninaInstanceLabel`.
- `app-logic.js` — pure helpers: `formatRADegrees`/`formatDecDegrees` (J2000 degrees → sexagesimal),
  `distinctInstances(main, guide)`; reuses `parseRA`/`parseDEC`/`normalizeRA`/`normalizeDEC`. No new
  components/deps.

### 7.7 Not introduced

No new third-party deps, no WebSocket, no DI, no interfaces for testing, no firmware/protocol/Alpaca
change, no new plate-solve engine, no automatic motion, no background polling (discovery stays on-demand).
No destination-side-of-pier inference.

---

## 8. Risks, limitations, unresolved questions

1. **`duration` default ambiguity** — the spec says "omitted → plate-solve exposure", but the source
   `duration < 0 ? settings.ExposureTime : duration` (`Camera.cs:655`) makes an omitted `duration` (0)
   a 0 s exposure. The approved call passes `duration=-1`; confirm the exact behaviour against a live
   instance in CP1.
2. **`Pixscale` vs `PixelScale`** — native type is `Pixscale`; `api_spec.yaml` says `PixelScale`. Decode
   using `Pixscale` and confirm live.
3. **Position-angle convention** — NINA's `PositionAngle` vs the derived `Orientation = 360 − PositionAngle`
   must be confirmed against a live solve so the instrument-frame anchor (§5.2) uses the right sign. The
   relative math is convention-independent as long as θ_m and θ_t use the same convention and the flip is
   the +180° rotation; this is a CP1 verification item.
4. **Framing Assistant initialization** — `set-coordinates` requires the Framing tab opened once
   (NINA01 §2.6); the Send-to-Guidescope step inherits this known limitation.
5. **Meridian-flip destination side (API limitation)** — the Advanced API V2 exposes the current
   `SideOfPier` and the mount `AlignmentMode` but not a destination side of pier (§3.6). The destination
   side is determined via our mount's `DestinationSideOfPierJ2000` when it is available (connected, site
   configured, target reachable); otherwise the UI shows a clear limitation and the correction assumes the
   calibration side. Fork (`Polar`) mounts never flip.
6. **Offline catalog coverage** — the embedded OpenNGC catalog is limited to NGC/IC/Messier and their
   cross-catalog aliases; an unknown or ambiguous name is an error, and manual RA/DEC entry remains
   available for anything not in the catalog.
7. **Capture timing** — main and guidescope captures are sequential (~seconds apart); the operator must
   keep the mount tracking/stationary at one field during calibration.
8. **Plate-solve failure** — a sparse-field or wrong-exposure solve returns `Success=false`; surfaced
   per instrument, no state change.

---

## 9. Proposed regression tests

- `internal/nina` (extend, `httptest`): `CaptureSolve` URL construction (`solve=true&waitForResult=true&
  omitImage=true&save=false&duration=-1`), `CaptureResponse` + `PlateSolveResult` decode,
  `PlateSolveResult.Solved()` (failed solve, missing coordinates, missing position angle, explicit zeros,
  out-of-range), `GetMountInfo` decode, loopback/range endpoint validation reuse.
- `internal/dual_scope` (`transform_test.go`): the §5.7 table as exact assertions — different RA,
  different DEC, RA wraparound, high DEC, zero offset, meridian flip — plus the **identity check**
  (θ_t = θ_m and t = m ⇒ gTarget = g exactly), and the `cos(δ)` scaling.
- `internal/dual_scope` (`config_test.go`): single-config save/load round-trip, overwrite, missing,
  malformed.
- `internal/dual_scope` (`calibrate_test.go`): calibrate success/failure/out-of-range, and pier-side +
  alignment-mode recording.
- `internal/dual_scope` (`send_test.go`): identity match (profile ID / name+camera fallback), verified
  send, and identity-mismatch rejection.
- `internal/dual_scope` (`catalog_test.go`): `normalizeIdentifier` (case/whitespace/leading-zeros),
  `Resolve` of known objects and aliases/common names (M42, NGC 253, IC 434, M31, "Andromeda Galaxy"),
  unknown → error, empty → error, ambiguous → error.
- `frontend` (`app-logic.test.js` + harness): `formatRADegrees`/`formatDecDegrees`, `distinctInstances`,
  `parseDualScopeOriginal` (hours→degrees), the adjusted-coordinate flow invoking
  `DualScopeAdjust`/`DualScopeSendAdjusted` without motion, stale-async discard, and config restore.

---

## 10. Implementation checkpoint breakdown

- **CP0 (this record):** source analysis, external API verification, mathematical design, proposal;
  final exact-vector model approved. No production code changes.
- **CP1 (complete, then simplified — CP1.1, then the final review pass and the offline catalog):**
  `nina.CaptureSolve` + `Solved()`, `ProfileID` on `Instance`, `nina.GetMountInfo`; `internal/dual_scope`
  (`transform.go` exact instrument-frame vector, `catalog.go` embedded OpenNGC resolver + `catalog_gen.go`
  generator, `config.go` single-config persistence, `calibrate.go` with pier-side recording, `adjust.go`,
  `send.go` identity-verified send, `types.go`); six additive `ui.App` bindings (`DualScopeCalibrate`,
  `DualScopeConfig`, `DualScopeSaveConfig`, `ResolveObject`,
  `DualScopeAdjust`, `DualScopeSendAdjusted`); the compact Tools-tab panel (three columns, icon buttons,
  manual + search coordinates, read-only adjusted) + `app-logic.js` helpers + `node --test` coverage.
  `go build`/`go vet`/`go test`/`go test -race` and `node --test` all pass.
- **CP2 (pending):** independent code review, owner physical validation (live N.I.N.A.
  single/multi-instance, capture/solve, send-to-guidescope, calibration round-trip, pier-side recording),
  corrections and closure; consolidate into the normative docs and the roadmap.

---

## 11. Owner review outcome and decisions

CP0 is **approved** subject to the final corrections below (all incorporated).

| # | Decision | Disposition |
|---|---|---|
| 1 | Calibration trigger — gateway-driven capture+solve per instance | **Approved** (R04) |
| 2 | Mathematical model — exact instrument-frame direction vector (§5) | **Approved** (final correction 1) |
| 3 | Meridian-flip / orientation policy | **Approved** (R02 + final correction 2: explicit same/flipped selection) |
| 4 | Persistence location + identity | **Approved** (R03 + final correction 3: prefer stable profile ID) |
| 5 | Object resolver — CDS Sesame V1, OpenNGC deferred | **Approved** (R05) |
| 6 | Scope guard — capture in-scope; "no auto plate-solve" applies only to Send | **Approved** (R04) |

**Final correction 1 (exact instrument-frame direction vector).** Store
`dx = g·x̂_cal`, `dy = g·ŷ_cal`, `dz = g·m` and reconstruct `gTarget = dx·x̂_t + dy·ŷ_t + dz·t`. This
eliminates the small-angle approximation and guarantees exact reconstruction at the calibration pointing.
(§5.3–§5.4.)

**Final correction 2 (side selection).** Explicit same-side/flipped selection is approved for V1, under
the documented fixed-camera equatorial assumptions. (§5.5.)

**Final correction 3 (identity).** Prefer the stable N.I.N.A. profile ID where available; if multiple
instances share indistinguishable identities, require explicit selection rather than guessing. (§7.3.)

**Final correction 4 (preserve).** All other approved CP0 decisions are preserved unchanged.

## 11.1 CP1 independent review — findings and resolutions

CP1 was independently reviewed. Four findings were corrected (no change to the mathematical
transformation, no firmware/Alpaca changes):

- **R01 — Sesame resolver failure.** The primary CDS endpoint
  (`https://cds.unistra.fr/cgi-bin/nph-sesame/`) now 302-redirects to a mirror; the redirect refusal
  broke lookups ("sesame redirect refused"). Resolution: a **two fixed endpoint fallback** — primary
  CDS, then `https://vizier.idia.ac.za/viz-bin/nph-sesame/` — reusing the same request construction,
  parser and coordinate validation, with a bounded total timeout (20 s). Redirects remain refused (a
  refusal is a failure that falls through to the next endpoint). The N.I.N.A. loopback client's redirect
  policy is unchanged. (§4.)
- **R02 — calibration identity.** Before sending, the destination is re-discovered and its instrument
  identity verified against the stored calibration (stable N.I.N.A. profile ID preferred, else profile
  name + camera name); an unverifiable match is never treated as a match. The send is a single Go
  operation `dual_scope.SendAdjusted` (identity check → transform → `nina.SetCoordinates`), so a
  calibration correction is never silently sent to another optical configuration. (§7.2, §7.5.)
- **R03 — stale asynchronous adjustments.** The frontend invalidates the previous adjustment and
  discards out-of-date asynchronous responses (a monotonic token) whenever the object, profile or
  meridian-side selection changes; Send is enabled only when a valid adjustment for the current
  selection exists. (§7.6.)
- **R04 — plate-solve decoding.** `nina.PlateSolveResult` decodes `Coordinates.RADegrees`,
  `Coordinates.DECDegrees` and `PositionAngle` as `*float64` (present vs. missing), and
  `PlateSolveResult.Solved()` requires `Success` plus explicitly present, finite, in-range fields. A
  missing/omitted field is an error, never silently zero. (§3.4, §7.1.)

Focused regression tests were added for each finding (§9).

## 11.2 CP1.1 simplification — owner-directed

The panel was simplified on owner direction (no new initiative or checkpoint hierarchy; the transformation
and the Sesame fallback are preserved):

- **Compact layout** — three columns: Main Telescope selector, Calibrate + Save Configuration icon
  buttons (accessible `title`/`aria-label` tooltips), Guidescope selector. (§6.)
- **Single configuration** — named profiles, profile selection, Save-As and Delete are removed; one
  persisted optical calibration, overwritten on Save and restored on startup. Backend persistence and
  bindings simplified (`config.go` `Load`/`Save`; `DualScopeConfig`/`DualScopeSaveConfig`); the
  identity-validated send is preserved.
- **Automatic pier side** — the Flipped checkbox is removed. Calibration records the mount's current
  `SideOfPier` and `AlignmentMode` (§3.6). Because the Advanced API V2 exposes no destination side of
  pier, no flip rotation is applied (correct for fork `Polar` and same-side German equatorial); the
  German-equatorial destination-side determination is a documented limitation (§5.5, §8) — reported
  rather than inferred from hour angle. No mount_panel-managed hardware is required.
- **Manual coordinates** — Original RA/DEC are editable inputs (J2000, sexagesimal, reusing
  `parseRA`/`parseDEC`/`normalizeRA`/`normalizeDEC`); object search populates the same inputs; manual
  entry needs no search. Adjusted coordinates are recomputed on valid changes with stale-async discard.
- **Coordinate layout** — Original and Adjusted side by side (two columns); Original editable, Adjusted
  read-only.

## 11.3 Final independent-review correction pass — findings and resolutions

A final independent review addressed five findings (all incorporated; the compact UI, single
configuration, manual coordinates, exact vector transformation and Sesame fallback are preserved):

- **1 — Meridian flip.** `SideOfPier`/`AlignmentMode` were stored but unused. Resolution: the
  destination side is now determined automatically via `mount.DestinationSideOfPierJ2000` (new method on
  `Mount`, reusing the SlewTo planner and `precessJ2000ToDate` for the J2000→mean-of-date epoch and the
  hours/degrees units). A fork (`Polar`) never flips; a German equatorial flips only when the planner
  determines the destination side differs from the calibration side. When the determination is unavailable
  (disconnected mount, unconfigured site, unreachable target, unknown geometry), the UI shows a clear
  limitation instead of silently assuming the calibration side. The checkbox is not restored. (§3.6,
  §5.5, §7.5.)
- **2 — Configuration restoration.** On startup/discovery, the main and guidescope instances are
  re-selected by their saved instrument identities when a unique match is found; an ambiguous or absent
  match is never chosen. Endpoints/ports are never persisted. (§7.6.)
- **3 — Coordinate formatting.** `formatRADegrees`/`formatDecDegrees` now use integer centisecond carry so
  they never emit `60.00` seconds or invalid RA hours; boundary and formatter/parser round-trip tests
  were added. (§7.6.)
- **4 — Instrument identity.** A matching profile ID alone no longer authorizes a calibration when the
  camera differs: `identityMatches` requires the camera (physical configuration) *and* the profile
  identity to match. (§7.3.)
- **5 — Configuration validation.** `Load` rejects an incomplete calibration (missing instrument identity,
  non-finite or zero-length offset) and reports the error; the UI surfaces a load failure. (§7.2, §7.5.)

## 11.4 Offline OpenNGC catalog (replaces CDS Sesame)

On owner direction, the online CDS Sesame resolver was replaced with a fully offline OpenNGC catalog:

- `catalog_gen.go` (`//go:build ignore`, reproducible) reads the official OpenNGC `NGC.csv` +
  `addendum.csv` (CC BY-SA 4.0) and emits a reduced `catalog.csv` of `ra_deg;dec_deg;primary|aliases…`
  (primary identifier, Messier and alternate NGC/IC cross-references, other-catalog `Identifiers`, and
  `Common names`; J2000 decimal degrees). Rows without valid coordinates and `Type=NonEx` are excluded;
  duplicate `Dup` entries are de-duplicated by position.
- `catalog.csv` is embedded with `go:embed` and indexed once into a `map[normalized][]entry`.
  `Resolve(name)` is case-insensitive and normalizes identifiers (M42 / M 42 / NGC1976 / NGC 1976);
  unknown and ambiguous names are errors, and coordinates are never invented.
- Sesame is removed entirely (HTTP client, endpoints, fallback, `parseSesameJ`, and its tests). The
  `ResolveObject` binding and the frontend object-search flow are unchanged; manual RA/DEC entry remains
  for objects not in the catalog.

The embedded catalog holds **14024 objects** and `catalog.csv` is **1 306 359 bytes (~1.3 MB)**.

## 11.5 Final localized corrections

Three localized corrections were applied (no architectural changes):

- **NGC/IC cross-reference splitting.** The generator now splits the `M`, `NGC` and `IC` columns on
  commas and adds each cross-reference individually (e.g. `IC=5029,5039,5046` → `IC5029|IC5039|IC5046`),
  preserving the position-based ambiguity detection.
- **Verify the N.I.N.A. telescope controls our mount.** The calibration records the controlled telescope
  identity (`MountName`/`MountDisplayName`/`MountDeviceId` from `/equipment/mount/info`). The
  destination-side planner is used only when that recorded identity verifiably matches the gateway's
  **logical Alpaca telescope identity** (`NRM TELESCOPE` / `nrm-telescope` — §11.6) — `ninaControlsOurMount`
  — never merely because the mount is connected.
- **Sent coordinates match the displayed Adjusted coordinates.** The send uses the displayed adjustment's
  flip decision (`flipped`/`flip_known`), and refuses to send when the flip is unknown rather than
  silently discarding it; the Send button is also disabled in that case.

## 11.6 Final source-level validation (before physical testing)

A final source-level validation was performed. The concrete identity-contract defect found was corrected;
the remaining pipeline was verified by source inspection and the representative mocked responses (§9).

- **Mount identity contract (corrected).** The gateway's Alpaca telescope exposes a **logical identity**
  independent of the physical mount profile: `alpacatelescope` `deviceName` = `"NRM TELESCOPE"` and
  `uniqueID` = `"nrm-telescope"` (`constants.go`, `device.go`). The N.I.N.A. Advanced API
  `/equipment/mount/info` `MountInfo` (a `TelescopeInfo` subclass, `Mount.cs`) reports `Name`/`DisplayName`/
  `DeviceId`; for a N.I.N.A. instance controlling this gateway, those are `"NRM TELESCOPE"` and
  `"nrm-telescope"` — **not** the firmware profile identity (`DeviceID`/`Name`, e.g. `H300`). The
  `ninaControlsOurMount` comparison was therefore corrected from the firmware identity to the logical
  Alpaca identity (`TelescopeName()`/`TelescopeUniqueID()`); the unused firmware `DeviceID()`/`Name()`
  getters were removed.
- **Plate-solve JSON contract** — `PlateSolveResult.Coordinates` (J2000, `RADegrees`/`DECDegrees` in
  degrees) and `PositionAngle` decode the native `NINA.Platesolving` shape (`Pixscale`, not the
  api_spec's `PixelScale`); `Solved()` requires `Success` plus present, finite, in-range fields. Verified
  against `ninaAPI` `Camera.cs`/`Image.cs` and the `PlateSolveResult.cs` source.
- **Units / epoch / destination side / framing** — the transform is in J2000 degrees; the flip
  determination precesses J2000→mean-of-date (`DestinationSideOfPierJ2000` → `precessJ2000ToDate`) and
  uses the SlewTo planner (`planDestination` → `germanEquatorialToAxis`); the final framing call is
  `nina.SetCoordinates` (`/framing/set-coordinates?RAangle=…&DECangle=…&rotation=0`, J2000). No
  discrepancy found.

**Implementation and automated validation are complete; physical validation is explicitly pending** and
is the owner's to perform (CP2). No physical acceptance is claimed.

---

## 12. Proposed roadmap entry (not yet normative)

> **NINA02 — Dual Scope Alignment** — calibrate the relative optical displacement between a main
> telescope and a wide-field guidescope from two simultaneous plate-solves on two local N.I.N.A.
> Advanced API V2 instances, and send adjusted J2000 guidescope coordinates so the main telescope
> centres a chosen object. Single-point exact instrument-frame transform (main PositionAngle + local
> tangent basis) with automatic destination-side determination reusing the mount planner; a single
> persisted calibration keyed by stable N.I.N.A. profile + camera identity; object resolution via the
> embedded OpenNGC catalog (offline). Gateway only (`internal/nina` + `internal/dual_scope` + UI bindings
> + frontend Tools panel); no firmware, protocol or Alpaca change; never mount SYNC/slew/reference change.
> Status: CP0 approved; CP1 complete; CP2 pending — see `analysis/NINA02_CP0_DESIGN.md`.
