# NINA01 — NINA Framing send + AST06 polar focusing-target prioritization: CP0 design

**Status:** CP0 **approved** (both streams). CP1 implemented; owner **functional validation
successful**; CP2 (final validation and closure) in progress. NINA01 is **not yet formally closed** —
final closure is marked only after the owner reports the complete test results. This record is
maintained incrementally throughout the task (WORKFLOW §13.1) and resumes from a fresh session.

**Initiative ID:** `NINA01` (owner-assigned). Distinct from AST01's deferred "NINA interoperability"
and from ALP01's NINA interoperability confirmation.

**Two independent sub-scopes** (either may be approved and landed separately):

- **A — NINA framing send.** Send the selected AST06 bright star from the Slew-to-Coordinates area to
  the Framing Assistant of a chosen local N.I.N.A. instance (Advanced API V2). Coordinates only —
  never motion, sync, plate solve, camera acquisition or sequence execution.
- **B — AST06 polar prioritization.** Revise the AST06 recommendation *ordering* so a polar-alignment
  workflow (Three Point Polar Alignment → star focusing → imaging) surfaces polar-proximate stars
  first, without changing eligibility/visibility filters.

---

## 1. Existing implementation findings (verified source)

### 1.1 AST06 catalog stores J2000 ICRS coordinates internally

- `internal/mount/catalog.go:12-19` — `catalogStar` (unexported) holds `name`, `raJ2000` (decimal
  **hours**), `decJ2000` (decimal **degrees**), `mag`, `pmRA`, `pmDec`.
- `internal/mount/catalog.go:22-64` — `brightStarCatalog`: the 38 stars (20 southern / 18 northern).
- `internal/mount/brightstars_test.go:12-44` — `TestBrightStarCatalogIntegrity` pins the 38-star
  count and the 20/18 hemisphere split.

### 1.2 The UI-facing type exposes only mean-of-date strings

- `internal/mount/brightstars.go:9-16` — `BrightStar` exposes `Name`, `Ra`/`Dec` (mean-of-date
  **strings** `"HH:MM:SS.ss"` / `"±DD:MM:SS.ss"`), `Mag`, `Alt`, `Side`. **It does not expose the
  J2000 catalog coordinates.**
- `internal/mount/brightstars.go:115-166` — `recommendBrightStars` computes the mean-of-date RA/DEC
  via `precessJ2000ToDate` and formats them to strings (`formatHours`/`formatDec`,
  `internal/mount/status.go:225-246`); the J2000 values (`st.raJ2000`, `st.decJ2000`) are used
  **only** as the input to precession and are then discarded from the returned view.
- `internal/mount/brightstars.go:105-111` — `(*Mount).BrightStars()` requires a configured site
  (`ErrSiteNotConfigured` otherwise) and derives from the gateway-owned site/time authority
  (`captureAstro`, `internal/mount/state.go:76-101`).

### 1.3 Current recommendation ordering (AST06, owner-accepted and closed)

- `internal/mount/brightstars.go:118-159` — the sort is: ① preference group
  (`preferenceGroup` of `decPref`/`meridianPref`), ② magnitude ascending, ③ altitude descending, ④
  catalog order (stable).
- `internal/mount/brightstars.go:68-97` — `starPreferences` (same-hemisphere `decPref`; preferred
  meridian side `meridianPref`) and `preferenceGroup`. Latitude 0 returns both-neutral (`true,true`).
- `internal/mount/brightstars.go:57-66` — `signedHourAngle` (drives the `Side` "E"/"W" label, used
  independently of `starPreferences`).
- `AST06_DESIGN.md` §3 documents this order as the contract.

### 1.4 Selection and manual coordinate editing

- `internal/ui/app.go:31-35` — `App.BrightStars()` is the Wails binding.
- `frontend/src/app.js:66-67` — `brightStars` and `selectedStar` state; `selectedStar` is the star
  **name**.
- `frontend/src/app.js:302-308` — `selectStar()` fills `slewTarget.ra/dec` from the selected star's
  mean-of-date strings; **never moves** (motion stays with SLEW).
- `frontend/src/app.js:390-396` — `fetchBrightStars()` refreshes the list and never overwrites
  `slewTarget`/`selectedStar`, so manual coordinates are preserved.
- `frontend/src/index.html:200-209` — the `Star` `<select>` (fills coordinates; SLEW button separate).
- `frontend/test/app-logic.test.js:611-644` — AST06 regression (select fills without motion; refresh
  preserves manual coordinates). These are **unchanged** by NINA01.

### 1.5 The gaps

- **NINA send:** N.I.N.A.'s Framing Assistant consumes **J2000 coordinates in degrees** (§2.6). The
  gateway already has the J2000 values in the catalog, but only the mean-of-date strings reach the UI.
  The **minimum change** that preserves access to the catalog coordinates without touching the
  existing mean-of-date path is to add two additive fields to `BrightStar` carrying the J2000 catalog
  coordinates in degrees (`raJ2000*15`, `decJ2000`), populated in `recommendBrightStars` alongside the
  existing `Ra`/`Dec` strings.
- **Polar prioritization:** the current primary sort key (hemisphere/meridian preference) must yield
  to polar proximity for the polar-alignment workflow; see §10.

---

## 2. Verified external contract — N.I.N.A. Advanced API V2

Authoritative upstream: `https://github.com/christian-photo/ninaAPI` (plugin source, MPL-2.0) and the
generated OpenAPI spec `ninaAPI/api_spec.yaml` (version **2.2.15**). Findings below are from the
plugin source, not inferred.

### 2.1 Addressing, base path, port

- The server binds **all interfaces**: `WithUrlPrefix("http://*:{Port}")`
  (`ninaAPI/WebService/API.cs`). The API is mounted under **`/v2/api`**:
  `.WithWebApi("/v2/api", …)`. WebSocket is `/v2/socket` (out of scope).
- **Default port 1888** (`ninaAPI/Properties/Settings.settings` `<Setting Name="Port">1888</Setting>`).
- Enabled by default: `APIEnabled=True`, `StartV2=True`, `ProfileDependentPort=False`
  (`ninaAPI/Properties/Settings.settings`).

### 2.2 Port allocation with multiple instances

- On start, the plugin binds `CachedPort = CoreUtility.GetNearestAvailablePort(Port)`
  (`ninaAPI/AdvancedAPI.cs:140-144`). `GetNearestAvailablePort` increments from the configured port
  while the port is occupied (`ninaAPI/Utility/CoreUtility.cs`, `IsPortAvailable` +
  `GetNearestAvailablePort`).
- Consequence: **the first instance takes 1888; each additional instance takes the nearest free port
  (1889, 1890, …)**. There is no fixed "port per instance" and no negotiation — it is a
  first-come, nearest-free allocation. A port change is surfaced only as a NINA notification
  (`ShowNotificationIfPortChanged`).

### 2.3 Instance discovery

- **There is no discovery mechanism in the plugin** — no mDNS, UDP broadcast, registry or shared
  lock. The plugin only renders the resolved addresses in its options UI (`LocalAdress` /
  `LocalNetworkAdress` / `HostAdress`, `ninaAPI/AdvancedAPI.cs:339-341`).
- Discovery must therefore be **active probing** by the client. The `/v2/api/version` endpoint is
  the natural liveness/identification probe (see §2.4).

### 2.4 Identification / version endpoints

- `GET /v2/api/version` → envelope `Response` = plugin version string (e.g. `2.2.15.0`).
- `GET /v2/api/version/nina?friendly=` → N.I.N.A. version.
- `GET /v2/api/profile/show?active=true` → envelope `Response` = profile object with `Name`, `Id`,
  `Description`, … (`ninaAPI/WebService/V2/Application/Profile.cs`).
- `GET /v2/api/equipment/camera/info` → envelope `Response` = camera info (see §2.5).

### 2.5 Camera information and connection status

- `GET /v2/api/equipment/camera/info` → `Response` is a `CameraInfoResponse` carrying, among many
  fields, `Connected` (bool), `Name`, `DisplayName`, `DeviceId`, `Temperature`, `CameraState`
  (`ninaAPI/WebService/V2/Equipment/Camera.cs`, `CameraInfoResponse.FromCam`). `DisplayName` is the
  human-readable camera name; `Name` is the driver device name; `Connected` is the camera connection
  status. If no camera is selected/connected, `Name`/`DisplayName` may be empty and `Connected` false.
- `GET /v2/api/equipment/info` returns all equipment (`Camera`, `Mount`, `Focuser`, …) in one
  envelope `Response` map (`ninaAPI/WebService/V2/Equipment/Connection.cs`).

### 2.6 Framing Assistant coordinate endpoint (the only endpoint we call)

- `GET /v2/api/framing/set-coordinates?RAangle=<deg>&DECangle=<deg>&rotation=<deg>`
  (`ninaAPI/WebService/V2/Application/Framing.cs:120-141`).
  - **RA and DEC are in decimal degrees**, not hours. `RAangle` is RA in degrees, `DECangle` is DEC
    in degrees.
  - **Epoch J2000**: the plugin constructs `new Coordinates(Angle.ByDegree(RAangle),
    Angle.ByDegree(DECangle), Epoch.J2000)` and calls `framing.SetCoordinates(dso)`.
  - `rotation` is optional (default `0`), in degrees, stored as `dso.RotationPositionAngle`.
  - **Target name cannot be assigned**: the `DeepSkyObject` is constructed with `string.Empty` as its
    name; there is no name parameter.
  - **Preview update**: `framing.SetCoordinates(dso)` updates the Framing Assistant target, which
    drives the preview. It **requires the Framing Assistant to have been initialized** (the Framing
    tab opened at least once); otherwise it throws → `UNKNOWN_ERROR` (500). The spec note under
    `/framing/set-coordinates` states this explicitly.
  - **No motion**: this endpoint only sets coordinates. Telescope motion is a *separate* endpoint
    (`/framing/slew`), which we must **never** call.

### 2.7 Query-parameter casing discrepancy (to verify in CP1)

- The C# handler declares `[QueryField] double RAangle, [QueryField] double DECangle, [QueryField]
  double rotation` → the source query keys are `RAangle`, `DECangle`, `rotation`.
- The OpenAPI spec documents the second parameter as `DecAngle`. The source is authoritative
  (`DECangle`); the implementation must verify the exact casing against a live instance in CP1 and
  record the confirmed name.

### 2.8 Response envelope and error semantics

- Every endpoint returns HTTP **200** (the HTTP status-setting block in `WriteToResponse` is
  commented out, `ninaAPI/Utility/CoreUtility.cs`). Errors travel in the body envelope.
- Envelope (JSON, **PascalCase** keys): `{ "Response": <payload|string>, "Error": "", "StatusCode":
  200, "Success": true, "Type": "API" }`. On error: `CreateErrorTable` yields `{ "Response": "",
  "Error": "<message>", "StatusCode": 400|500, "Success": false, "Type": "API" }`.
- The `/v2/api/version` "liveness" check therefore validates the envelope shape (`Type == "API"`,
  `Success == true`, non-empty `Response` version) to avoid false positives from other localhost
  services.

---

## 3. Proposed functional behavior — NINA framing send (Stream A)

1. **Discover** local N.I.N.A. instances with Advanced API V2 enabled by probing a small fixed port
   range around the default (1888) and validating the `/v2/api/version` envelope. Results are
   returned in deterministic order (by port, ascending).
2. **Identify** each instance by its **connected** camera name (`DisplayName`, falling back to
   `Name`) **only when the camera is connected**; otherwise use `profile name @ endpoint`, then the
   bare `endpoint`.
3. **Multiple instances** sharing the same physical mount are independent destinations (each has its
   own Framing Assistant); no deduplication by mount is needed.
4. A single **"Send to NINA"** action in the bright-star selector area:
   - **0 instances** → disabled;
   - **1 instance** → send directly;
   - **>1 instances** → the operator picks the destination camera/instance, then sends.
   Discovery stays **manually triggerable** regardless of instance count: the refresh affordance
   remains active even while the Send action is disabled, so a later-started N.I.N.A. is discoverable
   on demand (no background poll).
5. **Send only the selected star** to `/framing/set-coordinates`, restricted to **loopback endpoints
   within the discovery port range** (see §4.1), and only after validating the RA/DEC are **finite
   and in range** (RA in `[0°, 360°)`, DEC in `[-90°, 90°]`). `rotation` omitted/0. Never call
   `/framing/slew` or any capture/sync/plate-solve/sequence endpoint.
6. **Never move, sync, plate-solve, acquire or sequence** — the gateway issues exactly one outbound
   GET to a validated loopback target.
7. **N.I.N.A. absent / unavailable** → discovery returns no instances (action disabled) and Mount
   Panel operates normally; a failed send surfaces an error without affecting mount operation.

---

## 4. Proposed architecture and affected files (Stream A)

Follows CLAUDE.md rules: isolated package, stdlib HTTP client, package-level functions, no new
dependencies, no DI, no interfaces for testing.

### 4.1 New package `internal/nina`

- `instance.go` — `Instance` struct (`Endpoint`, `CameraName`, `ProfileName`, `Connected`) and the
  envelope / camera / profile response types (`json.RawMessage` for the polymorphic `Response`).
- `client.go` — shared `*http.Client` with a short timeout and a `getJSON(ctx, url, out)` helper that
  decodes the envelope and checks `Success`/`Type`.
- `discover.go` — `Discover(ctx) ([]Instance, error)`: bounded **concurrent** probe of the fixed
  port range, `/version` liveness validation, then `/equipment/camera/info` and
  `/profile/show?active=true` enrichment per reachable instance; results sorted deterministically by
  port.
- `set_coordinates.go` — `SetCoordinates(ctx, endpoint, raDeg, decDeg) error`: validates the
  endpoint is loopback and within the approved port range and the RA/DEC are finite and in range,
  then builds the `/framing/set-coordinates` GET and returns a typed error on a non-success envelope.

Discovery details (proposed):
- Port range `1888..1895` (8 ports), a fixed default, no runtime configuration.
- Per-probe timeout ≈ 400 ms; the whole `Discover` bounded to ≈ 1 s via a parent context deadline.
- Bounded concurrency is appropriate here: sequential probing of 8 ports would take ~3 s; parallel
  probing completes in ~1 round-trip. The range and timeout are small, so concurrency is safe and
  self-limiting.
- Validate `/version` (`Type == "API"`, `Success == true`, non-empty `Response`) before enrichment,
  so an unrelated localhost service is not mistaken for N.I.N.A.
- Deterministic ordering: sort discovered instances by port ascending before returning.
- Outbound safety: `SetCoordinates` accepts only a loopback endpoint (`127.0.0.1`/`localhost`) whose
  port is within `1888..1895`; anything else is rejected before any request is issued.

### 4.2 `internal/ui/app.go` (two additive bindings)

- `App.NinaDiscover() []nina.Instance` → `nina.Discover(ctx)` (discovery is best-effort; an empty
  list is the "no instance" signal, not an error).
- `App.NinaSendFraming(endpoint string, raDeg, decDeg float64) error` →
  `nina.SetCoordinates(ctx, endpoint, raDeg, decDeg)`.

### 4.3 `internal/mount/brightstars.go` + `catalog.go` (additive only)

- Add `RaJ2000Deg float64 \`json:"ra_j2000_deg"\`` and `DecJ2000Deg float64
  \`json:"dec_j2000_deg"\`` to `BrightStar` (degrees, J2000). Populate in `recommendBrightStars`
  from `st.raJ2000*15.0` and `st.decJ2000`. No change to the mean-of-date computation, the `Ra`/`Dec`
  strings, the ordering, or the catalog data.

### 4.4 Frontend

- `app.js`: add `nina` state (`instances`, `selected`, `busy`, `lastError`); capture the selected
  star's J2000 degrees in `selectStar()` (stable regardless of list refresh); `fetchNina()` (Wails
  `NinaDiscover`); `sendToNina()` (resolve target, call `NinaSendFraming`). A manual refresh trigger
  calls `fetchNina()` even when the Send action is disabled.
- `app-logic.js`: a pure helper for target resolution (`ninaTarget(instances, selectedStarSet,
  selectedInstance) → {mode: disabled|direct|select, endpoint}`) so it is unit-testable.
- `index.html`: a "Send to NINA" control in the star-row area — a single button when one instance,
  a compact instance `<select>` + button when several, disabled when none or when no star is selected.

### 4.5 Discovery refresh (simplest suitable)

On-demand, **no background polling, no timer**: refresh once at init and on an explicit refresh
trigger (mirroring `fetchBrightStars`'s `@click`). The refresh trigger stays available even when no
instances are discovered and the Send action is disabled. This satisfies "preserve normal operation
when N.I.N.A. is absent" and keeps the integration inert until the operator interacts.

### 4.6 Not introduced

No new third-party dependencies, no WebSocket, no DI, no interfaces for testing, no changes to
firmware, serial protocol, mount domain authority or Alpaca contracts. No `main.go` change (the
package is a stateless, on-demand outbound client).

---

## 5. Risks, limitations, unresolved questions (Stream A)

1. **Port range limitation.** Discovery only probes `1888..1895`. A N.I.N.A. instance configured
   with a custom port outside that range is **not** discovered. A configurable base port is a
   possible future owner decision (conflicts with the current "fixed defaults" rule).
2. **Query-parameter casing** (`DECangle` vs `DecAngle` in the spec) must be verified against a live
   instance in CP1.
3. **Framing Assistant must be initialized** (Framing tab opened at least once). The first send can
   return `UNKNOWN_ERROR` otherwise; the UI must surface this (and can hint "open the Framing tab
   once in N.I.N.A.").
4. **Rotation reset.** `set-coordinates` always applies the `rotation` parameter (default 0), so
   sending a star resets any current framing rotation. There is no "keep current rotation" option in
   the endpoint. Proposed default: 0 (north-up); documented limitation.
5. **No target name.** The endpoint cannot set a name; the Framing Assistant will show a
   coordinate-only target. Acceptable for a focusing target.
6. **Duplicate camera names.** Two instances can report the same camera `DisplayName`. The UI must
   disambiguate (append endpoint when names collide). Always carrying the endpoint in `Instance`
   makes this trivial.
7. **Instance disappearance** between discovery and send → the send fails with a connection error;
   surface the error and re-discover. No retry loop.
8. **Non-NINA localhost services** on probed ports → filtered by the `/version` envelope validation.
9. **Multiple physical mounts** — out of scope; the integration does not model which mount a N.I.N.A.
   instance is connected to. Each instance is an independent framing destination.

---

## 6. Proposed regression tests

### Stream A (NINA framing send)

- `internal/nina` (new, `httptest` — stdlib, no new deps):
  - envelope decode: success and error (`Success=false`, `StatusCode`, `Error`).
  - `SetCoordinates` URL construction (path, `RAangle`/`DECangle` in degrees, `rotation`) and
    non-success handling.
  - `SetCoordinates` rejects a non-finite or out-of-range RA/DEC (`RA ∈ [0,360)`, `DEC ∈ [-90,90]`)
    and a non-loopback or out-of-range endpoint before any request is issued.
  - `Discover`: liveness validation rejects a non-`/version`-shaped responder; camera name used as
    the primary label **only when connected** (else `profile @ endpoint` / bare endpoint); profile
    fallback; instance with a disconnected camera; results ordered deterministically by port.
  - timeouts / unreachable port (no instance, no error).
- `internal/mount` (extend `brightstars_test.go`, additive): the new `ra_j2000_deg`/`dec_j2000_deg`
  fields are populated correctly (e.g. Sirius `6.75247778 h → 101.2871667°`, `-16.71611°`).
- `frontend` (`app-logic.test.js` + `mountApp` harness): `ninaTarget` resolution
  (disabled/direct/select), `selectStar` captures J2000 degrees without motion, and `sendToNina`
  invokes the `NinaSendFraming` binding with the resolved endpoint and degrees.

### Stream B (AST06 polar prioritization)

- `internal/mount` (update/extend `brightstars_test.go`):
  - New `TestPolarDistanceDeg` — table test of `polarDistanceDeg` (north/south/latitude-0; range
    [0,180]; pole at 0, opposite pole at 180).
  - New `TestRecommendBrightStarsPolarOrdering` — a polar-proximate star outranks a brighter
    far-from-pole star; the full sort is polar-distance → magnitude → altitude.
  - Rewrite `TestRecommendBrightStarsOrderingAtEquator` for the new ordering (its current "pure
    brightness order at latitude 0" assertion no longer holds).
  - Remove `TestStarPreferences` (Option A removes `starPreferences`/`preferenceGroup`).
  - Unchanged: `TestBrightStarCatalogIntegrity`, the precession tests, `TestSignedHourAngle`,
    `TestRecommendBrightStarsAltitudeThreshold`, `TestRecommendBrightStarsDeterministic`,
    `TestRecommendBrightStarsMonthlyCoverage`, `TestBrightStarsUnconfiguredSite`.

---

## 7. Implementation checkpoint breakdown

CP0 is approved for both streams. The remaining work is consolidated into two checkpoints.

- **CP1 — complete implementation and regression tests** (implemented, awaiting owner review):
  - **Stream B:** `recommendBrightStars` polar ordering + `polarDistanceDeg` (removed
    `starPreferences`/`preferenceGroup`); `BrightStar` J2000 fields; updated/added mount tests.
  - **Stream A:** the `internal/nina` package (types, client with redirect refusal, `Discover`,
    `SetCoordinates` with loopback+range and finite/range validation) and its `httptest` tests; the
    two `ui.App` bindings (`NinaDiscover`, `NinaSendFraming`); and the frontend (state,
    `fetchNina`/`sendToNina`, `ninaTarget`, `ninaInstanceLabel`, the Send-to-NINA control) with
    `node --test` coverage.
  - The live `RAangle`/`DECangle` query-parameter casing and the response envelope are verified
    against a real N.I.N.A. instance in CP2.
- **CP2 — owner validation, final corrections, documentation and closure:**
  - Owner runs the full validation (`go build`/`vet`/`test`/`test -race`, `npm test`, `npm run build`).
  - Owner confirms live N.I.N.A. single- and multi-instance scenarios, absence/unavailability, no
    motion/sync/side effects, and the exact `DECangle` parameter contract.
  - Final corrections, then consolidate the approved decisions into the normative documentation
    (`AST06_DESIGN.md` §3 ordering and the roadmap entry).

---

## 8. Decisions requiring explicit owner approval

**Resolved:** all decisions below were approved by the owner at CP0 acceptance. Stream B resolved
**Option A** (remove `starPreferences`/`preferenceGroup`) and the latitude-0 convention as **nearest
celestial pole**; the port range `1888..1895`, on-demand discovery, `rotation=0`, and the loopback
endpoint restriction are the approved Stream A contract.

### Stream A (NINA framing send)

1. Approve the functional contract in §3 (single "Send to NINA" action; direct when one instance,
   selection when several; disabled when none).
2. Approve the discovery mechanism: **active bounded-concurrent probing of a fixed port range
   1888..1895**, on-demand refresh (no background polling), no runtime configuration.
3. Approve sending **J2000 coordinates in degrees** (RA = `raJ2000*15`, DEC = `decJ2000`) and the
   `rotation=0` default (with the documented rotation-reset limitation).
4. Approve the new `internal/nina` package boundary and the two additive `ui.App` bindings (no
   `main.go` change, no new dependencies).
5. Approve the additive `BrightStar` J2000 fields (preserving AST06's existing behavior unchanged).
6. Any decision to add a **configurable NINA base port** (deferred; conflicts with the fixed-defaults
   rule) is out of scope for CP0.

### Stream B (AST06 polar prioritization)

7. Approve the **ordering revision** (primary = polar angular distance, secondary = magnitude,
   tertiary = altitude) and confirm it is a deliberate contract change to the **closed** AST06
   (`AST06_DESIGN.md` §3 to be updated at closure).
8. Choose the disposition of the existing hemisphere/meridian preference: **Option A** — remove
   `starPreferences`/`preferenceGroup` from the sort (recommended; `Side` display preserved), or
   **Option B** — keep it as a tie-break below altitude.
9. Approve the **polar-distance definition** (mean-of-date `δ`; `90° − δ` north / `90° + δ` south)
   and the **latitude-0** convention (treat as northern, or nearest-pole `90° − |δ|`).

---

## 9. Proposed roadmap entry (not yet normative)

> **NINA01 — NINA Framing Assistant integration** — send the selected AST06 bright star (J2000
> RA/DEC) to the Framing Assistant of a chosen local N.I.N.A. instance with Advanced API V2 enabled.
> Discover instances by bounded localhost port probing around the default port 1888; identify by
> camera name (profile/endpoint fallback); direct send when one instance, camera selection when
> several, disabled when none. Coordinates only — never telescope motion, sync, plate solving,
> acquisition or sequencing. Gateway-only (`internal/nina` + UI bindings + frontend); no firmware,
> protocol or Alpaca change. Includes the AST06 ordering revision (§10): prioritize the
> polar-alignment focusing workflow by polar angular distance, then magnitude, then altitude.
> Status: CP0 proposed (see `analysis/NINA01_CP0_DESIGN.md`).

---

## 10. Polar focusing-target prioritization (Stream B, AST06 ordering revision)

Workflow motivation: **Three Point Polar Alignment → star focusing → imaging.** During polar
alignment the operator wants a focusing star near the celestial pole (small field drift, minimal
mount motion), so the recommendation should surface polar-proximate stars first.

### 10.1 Proposed ordering

Replace the current primary key — the hemisphere/meridian `preferenceGroup` — with the **angular
distance to the celestial pole of the observer's hemisphere**, then magnitude, then altitude:

1. **Polar angular distance** (ascending: nearest to the pole first).
2. **Apparent magnitude** (ascending: brightest first).
3. **Altitude** (descending: highest first).
4. Catalog order (stable tie-break).

Eligibility and visibility filters are **unchanged**: altitude ≥ 30° (`brightStarsMinAltitude`), the
full eligible list returned, no new magnitude/polar-distance thresholds, and no result-count limit.

### 10.2 Polar distance definition (reuses the mean-of-date declination)

The mean-of-date declination `δ` is already computed per star by `precessJ2000ToDate` inside
`recommendBrightStars` (`internal/mount/brightstars.go:127`). Define a pure helper:

```go
// polarDistanceDeg is the angular distance (degrees) from a mean-of-date
// declination to the celestial pole of the observer's hemisphere.
func polarDistanceDeg(latDeg, decDeg float64) float64 {
    if latDeg >= 0 {
        return 90.0 - decDeg // north celestial pole
    }
    return 90.0 + decDeg // south celestial pole
}
```

Range `[0°, 180°]`; `0` is exactly at the observer's pole, `180` at the opposite pole. This reuses
the existing mean-of-date `δ` and introduces no new astronomical calculation (no precession/nutation
change, no new configuration).

**Latitude-0 edge case** (test-only; the operational site is southern, Mendoza): the `>= 0` branch
treats the equator as northern. The alternative is nearest-pole distance `90° − |δ|`. Owner decision
(§8.9).

### 10.3 Disposition of the existing hemisphere/meridian preference

- Today `preferenceGroup`/`starPreferences` (`internal/mount/brightstars.go:68-97`) is the primary
  key and, at a polar-alignment workflow, can rank a bright meridian-preferred star *above* a
  polar-proximate one. It must be demoted or removed so it cannot override polar proximity.
- **Recommended (Option A): remove both from the sort.** Polar distance already subsumes the
  same-hemisphere preference (a star near the observer's pole is inherently on the observer's
  hemisphere side), and the meridian-side preference is irrelevant to polar alignment. The `Side`
  ("E"/"W") display label is preserved via `signedHourAngle` (`brightstars.go:57-66`), which is
  independent of `starPreferences`.
- **Alternative (Option B):** keep the preference group as a tie-break *below* altitude (order: polar
  distance → magnitude → altitude → preference group → catalog order). Preserves historical fidelity
  but adds a fourth sort key not listed among the stated criteria.

### 10.4 Affected contracts and regression tests

- **Contract:** `AST06_DESIGN.md` §3 "Filtering and ordering" documents the current order (①
  preference group, ② brightness, ③ altitude). This revision changes that order. AST06 is
  owner-accepted and **closed**, so this is a deliberate contract revision requiring owner approval
  (WORKFLOW §6); the design doc is updated at closure.
- **Tests** (`internal/mount/brightstars_test.go`):
  - `TestStarPreferences` (lines 106-129) — removed under Option A (function removed); under Option B
    it remains but no longer drives primary ordering.
  - `TestRecommendBrightStarsOrderingAtEquator` (lines 144-157) — rewritten: its "pure brightness
    order at latitude 0" assertion no longer holds once polar distance is primary.
  - New `TestPolarDistanceDeg` and `TestRecommendBrightStarsPolarOrdering` (see §6).
  - Unchanged: catalog integrity, precession, `TestSignedHourAngle`,
    `TestRecommendBrightStarsAltitudeThreshold`, `TestRecommendBrightStarsDeterministic`,
    `TestRecommendBrightStarsMonthlyCoverage`, `TestBrightStarsUnconfiguredSite`.
- **Frontend:** no change — the `Star` select renders the returned list in order; no frontend logic
  depends on the recommendation order, and `selectStar`/SLEW behavior is untouched.

### 10.5 Independence from the NINA REST integration

The ordering change touches only `recommendBrightStars` and its helpers/tests in
`internal/mount/brightstars.go`. It shares nothing with `internal/nina`, the `ui.App` bindings, or
the frontend, and it does not require the new `BrightStar` J2000 fields. The two streams may be
authorized, implemented and validated independently.
