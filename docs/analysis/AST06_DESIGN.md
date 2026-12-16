# AST06 — Bright-star catalog for focusing: design and implementation record

**Status:** implemented; **owner-accepted and closed.** The owner confirmed functional validation
("works correctly") and the independent architectural reviewer approved the implementation. **The
ordering contract in §3 was revised by NINA01** (polar proximity replaces the hemisphere/meridian
preference); see [`NINA01_CP0_DESIGN.md`](NINA01_CP0_DESIGN.md).

**Scope.** A fixed 38-star catalog that fills the existing Slew-to-Coordinates RA/DEC inputs for
focusing-target selection. Selecting a star never initiates movement (movement stays with the SLEW
button). Implemented independently of MA09, AST01 and AST02; no Sync, alignment, autofocus, catalog
editor, online service, new Alpaca command, firmware, wire-protocol or motion-engine change.

---

## 1. Catalog provenance and coordinate conventions

- **Source.** SIMBAD (J2000.0 ICRS), cross-referenced with the Yale Bright Star Catalogue /
  Hipparcos. Magnitudes are apparent V.
- **Frame and epoch.** Stored coordinates are ICRS J2000.0 at epoch J2000.0. Each star carries RA
  (hours), DEC (degrees), V magnitude, and proper motion (μ_α·cos δ, μ_δ in mas/yr).
- **Proper motion.** Applied for the nearby high-proper-motion stars where it is material — Sirius,
  Procyon, Arcturus, Rigil Kentaurus, Vega, Altair and Fomalhaut; the remaining stars have PM below
  a few hundred mas/yr and are treated as fixed (a sub-arcminute effect over the catalogue's
  lifetime).
- **Precession.** J2000 → mean-of-date using the IAU 1976 approximation (Meeus, *Astronomical
  Algorithms* ch. 21); the resulting mean-of-date RA/DEC are consistent with the gateway's existing
  mean-sidereal-time authority (`lstHours`) and its of-date GOTO coordinate convention (`SlewTo`).
  Nutation is omitted (≈±17″, negligible for target selection).

## 2. Observation context

`BrightStars` captures one coherent site/time snapshot via `captureSiteTime` (latitude, longitude and
the advancing manual-time offset in a single read) and uses that single instant for sidereal time,
proper motion and precession across every star. An unconfigured site returns an error (the frontend
shows an empty selector); a configured site with no star above the threshold returns an empty list.

## 3. Filtering and ordering

- Filter: geometric altitude ≥ 30° (`horizontal` with the mean-of-date position and LMST).
- Hour angle normalized to `[-12, 12)` hours (`signedHourAngle`); negative = east, positive = west
  (drives the `Side` "E"/"W" label only).
- **Ordering (revised by NINA01):** polar angular distance to the observer's hemisphere celestial
  pole (`polarDistanceDeg`: `90° − δ` north / `90° + δ` south / `90° − |δ|` at the equator), ascending;
  then apparent magnitude ascending (brighter first); then altitude descending (higher first); then
  stable catalog order (`sort.SliceStable`). The previous hemisphere/meridian preference
  (`starPreferences`/`preferenceGroup`) was removed — polar proximity is the primary key for the
  Three Point Polar Alignment → focusing → imaging workflow.

## 4. Frontend

A `Star` `<select>` below the Slew-to-Coordinates inputs lists `Name — Alt N° — E/W`. Selecting
populates the RA/DEC inputs with the mean-of-date sexagesimal strings (reusing the existing
`parseRA`/`parseDEC` validation and the SLEW button). `fetchBrightStars` runs on init and on the
selector's `click` (so reopening refreshes even while it retains focus); refreshing only updates the
list and never overwrites manually entered coordinates or auto-selects a star.

## 5. Limitations

- **Mechanical reachability is not pre-evaluated.** The selector filters on geometric altitude only;
  individual reachability needs the mount's capabilities/config/state, which are unavailable in a
  pure site/time read, and duplicating the mechanical geometry is out of scope. The existing GOTO
  validation (`SlewTo` → `planDestination` limit check) still rejects an unreachable target at SLEW
  time.
- **Astronomical approximations** (accepted for target selection): nutation omitted; IAU 1976
  precession (~1″ accuracy); proper motion only for the high-PM stars; GMST is the USNO approximation.
- **No universal coverage claim** — availability depends on site latitude, season and time; the
  catalog provides choices at typical mid-latitude sites throughout the year (verified by test).

## 6. Files

- `internal/mount/catalog.go` — catalog data.
- `internal/mount/brightstars.go` — precession/PM, `signedHourAngle`, `starPreferences`,
  `recommendBrightStars` (pure), `BrightStars`.
- `internal/mount/brightstars_test.go` — regression tests.
- `internal/ui/app.go` — `BrightStars` binding.
- `frontend/src/{app.js,index.html,style.css}` + `frontend/test/app-logic.test.js` — selector + tests.

## 7. Validation

`go build ./...`, `go vet ./...`, `go test ./...`, `go test -race ./...` pass; frontend `node --test`
43/43. Regression coverage: catalog integrity, precession (ecliptic-pole fixed-point reference),
proper motion, hour-angle normalization/boundaries, altitude threshold, hemisphere preferences,
equatorial site and zero declination, deterministic ordering, unconfigured site, monthly coverage at
mid-latitudes, and the two frontend behaviors (select fills without moving; refresh preserves
coordinates).
