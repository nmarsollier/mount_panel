# UI04 / UI04.1 — Tab consolidation and compact coordinate entry: CP0 design

**Status:** design checkpoint (CP0) for the UI04 + UI04.1 gateway increment. This document
incorporates the final owner design corrections (Actions, STOP, RESET removal, Slew-to-Coordinates
layout), the R02 separator/normalization grammar, and the final strict-separator correction.
**The implementation is complete and owner functionally accepted.** Authoritative owner decisions
below supersede any earlier draft Actions, STOP or coordinate-layout instruction.

**Scope.** Merge the Mount and Movement tabs into a single Mount tab; remove the RESET control from
the UI (UI-owned control only — the firmware command, protocol capability and backend operation are
untouched); replace the six separate coordinate fields with one RA and one DEC text field plus a
SLEW button. The final layout also folds in the **UI02** speed-label presentation (sidereal
multipliers) and the **UI03** compact identity/status presentation, both of which appear explicitly
in the final approved layout.

---

## 1. Final owner decisions (authoritative)

### 1.1 Actions

- The Actions card contains **exactly three visible action buttons**, in this order:
  `[HOME] [PARK] [STOP]`.
- **RESET is removed from the user interface.** This removes the UI-owned control and its frontend
  handler only; the underlying `Reset` backend operation (`internal/ui/app.go` `App.Reset`,
  `mount.Reset`) and the firmware/protocol capability are preserved.
- **STOP** stays in the Actions card, occupying the former RESET position in the compact
  arrangement (rightmost). It keeps its existing handler (`stop()`), destructive-action styling
  (`class="danger"`), enablement condition (`:disabled="isError"`) and interruption semantics. STOP
  is immediately accessible and **never requires confirmation**.
- There is **no** separate full-width STOP row.
- The PARK button retains its existing PARK ⇄ UNPARK toggle (exactly one of the two is visible at a
  time), so the UNPARK operation remains available while the card shows exactly three buttons.

### 1.2 Slew to Coordinates

- Single-row layout, in this order:

  ```
  RA [________] DEC [________] [SLEW]
  ```

- The RA and DEC labels sit **immediately to the left** of their inputs, vertically centered — not
  above the inputs.
- Both coordinate inputs get generous and **approximately equal** widths.
- The SLEW button keeps the existing purple (`primary`) style and uses only its necessary
  horizontal width (it is not stretched full-width).
- All previously approved coordinate parsing, validation and explicit-movement requirements are
  preserved (see §2 and §4).

### 1.3 Final layout

```
[Existing global header]
[Existing tab navigation]           (Mount / Settings / Focuser / Fan / Environment / Statistics)

[Mount profile name]             [Status / Error]

+----------------------+----------------------+
| Actions              | Tracking             |
| HOME  PARK  STOP     | [none       ] [Set]  |
+----------------------+----------------------+
| Move Axis            | Manual Slew          |
| hold to move         |                      |
| SPEED    [◀] RA  [▶] | DEGREES  [◀] RA  [▶] |
| [256×]   [◀] DEC [▶] | [5    ]  [◀] DEC [▶] |
+----------------------+----------------------+

Slew to Coordinates

RA [____________] DEC [____________] [SLEW]
```

Reuse existing styles and controls. The global header, tab navigation appearance, visual theme and
the Settings (Configuration) tab are unchanged.

---

## 1.4 Owner acceptance corrections (R01/R02)

**R01 — Manual Slew axis controls.** Root cause: the four Manual Slew movement buttons were always
present in the template (copied verbatim from the Movement tab, with no `x-show` hiding them), but
they were **clipped by the new layout**. When the Manual Slew card moved from the full-width Movement
tab into a half-width `panel-row` column, it kept its old `.slew-controls { flex: 1 }` structure:
the wide DEGREES input plus the fixed-width `.axis-grid` exceeded the half-card width, pushing the
`.axis-grid` past the card edge where `body { overflow: hidden }` clipped it. Fix: restructure Manual
Slew to mirror Move Axis exactly (`.joy-layout` with a stacked `label` + compact `input` in
`.joy-speed`), so the DEGREES control stays compact, the axis rows align across both cards, and all
controls fit. The finite `doSlew`/`MoveAxisBy` handlers are unchanged.

**R02 — Coordinate separators and normalization.** Adopted in full; see §2 (grammar) and §4 (ranges).
Notably this changes the DEC valid range from the earlier `±180` to the astronomically-correct
`[-90, +90]`, and adds on-blur normalization of valid sexagesimal input to colon notation.

## 2. Coordinate input grammar (finalized — R02)

Each of the two fields accepts **either decimal or sexagesimal**; surrounding whitespace is trimmed;
the parser is **strict** — malformed, empty or out-of-range input is rejected (never silently
normalized), SLEW is disabled while either field is invalid, and no movement is initiated on invalid
input.

**Separators.** Sexagesimal components are separated by a *single* colon (`:`), a *single* period
(`.`), or one or more whitespace characters, with optional whitespace around a single punctuation
separator (e.g. `05: 35 :17`); separators may mix between components (e.g. `05.35:17`). Repeated or
malformed punctuation (`05::35:17`, `05..35.17`, `05:.:35:17`) is rejected. A period is a *decimal
point* only where a fractional-seconds component is expected; elsewhere it is a component separator.
This keeps the grammar deterministic without "blindly replacing periods with colons":

- `5.5` is a single decimal number (5.5 hours / 5.5°), not `5h 5m`.
- `5.35.17` is three sexagesimal components (`5h 35m 17s`).
- `5.35.17.25` is three components plus fractional seconds (`17.25s`).

**RA** — hours:

- Decimal: `H[.fff]`, value in `[0, 24)`.
- Sexagesimal: `HH:MM[:SS[.fff]]` (2–3 components) with `HH ∈ [0, 24)`, `MM ∈ [0, 60)`,
  `SS ∈ [0, 60)`.

**DEC** — degrees, signed:

- Decimal: `[±]D[.fff]`, value in `[-90, +90]`.
- Sexagesimal: `[±]DD:MM[:SS[.fff]]` (2–3 components) with total magnitude `≤ 90`, `MM ∈ [0, 60)`,
  `SS ∈ [0, 60)`; the sign is carried on the whole part (e.g. `-60:30:00` → `-60.5°`). Because the
  total magnitude is bounded by 90°, minutes and seconds are necessarily zero at the declination
  poles (`90:30:00` and `90:00:01` are invalid).

**Normalization.** On field blur (and identically when SLEW is requested), a *valid* sexagesimal
field is normalized to colon notation with whole/minutes/seconds zero-padded to two digits and the
sign and fractional seconds preserved (`5  35  17` → `05:35:17`, `-00 23 28` → `-00:23:28`,
`05.35.17.25` → `05:35:17.25`). Valid decimal input is left as decimal; invalid input is left
untouched (never repaired). RA `24`/`24:00:00` is invalid (RA is not silently wrapped to `00`).
Conversion returns RA hours and DEC degrees, the exact inputs of the existing `SlewTo(raHours,
decDeg)` binding — a single coordinate-validation and movement path is reused.

## 3. Component changes

| File | Change |
|---|---|
| `frontend/src/app-logic.js` | Remove `parseSlewTarget`; add `coordParts` + `parseRA`/`parseDEC` (R02 grammar) and `normalizeRA`/`normalizeDEC` (colon canonicalization), exported on `AppLogic`. |
| `frontend/src/app.js` | Replace `slewTarget {ra:{h,m,s}, dec:{d,m,s}}` with `slewTarget {ra:'', dec:''}`; add `slewCoordValid()`, `normalizeSlewField()` and `speedLabel(i)`; rewrite `doSlewToCoordinates()` (normalizes then slews); remove `reset()`; drop `'movimiento'` from `normalizeTab()`; add the sidereal `speedMultipliers` list. |
| `frontend/src/index.html` | Remove the Movement tab entry and section; remove the RESET button; reorder Actions to HOME/PARK/STOP; add the compact identity/status row; lay out Actions+Tracking and Move Axis+Manual Slew in two `panel-row` columns; restructure Manual Slew to `.joy-layout` (R01); replace the six-field coordinate form with the single-row RA/DEC/SLEW form with `@blur` normalization (R02). |
| `frontend/src/style.css` | Add `.mount-summary`/`.mount-name`, `.coord-row` and `.joy-speed input` width; remove the dead `.slew-layout`/`.slew-controls`/`.slew-field`/`.slew-coords`/`.coord-fields`/`.coord-sep` rules. |
| `frontend/test/app-logic.test.js` | Replace `parseSlewTarget` tests with `parseRA`/`parseDEC`/`normalizeRA`/`normalizeDEC` tests (R02 formats + ranges); add `slewCoordValid`, `doSlewToCoordinates` and `normalizeSlewField` harness tests. |
| `frontend/dist/index.html` | Regenerated by `node build.js` (also exercised by `frontend/test/build.test.js`). |

No Go change is required: the `SlewTo`, `MoveAxisSpeeds` (deg/s) and `Reset` bindings are unchanged.
The sidereal labels are presentation-only — the speed ladder is the gateway-owned `2×/8×/32×/128×/256×`
sidereal preset (`internal/mount/capabilities.go` `moveAxisPresets`, filtered to `MaxManualDps`), so
the frontend maps ladder index → multiplier `[2, 8, 32, 128, 256]`; the actual deg/s rate sent to
`MoveAxisSpeed` is unchanged.

## 4. Preserved behavior and safety invariants

- STOP, HOME, PARK/UNPARK, Tracking Set, Move Axis (hold-to-move), Manual Slew (finite motion) and
  Slew-to-Coordinates keep their existing handlers, enablement (`:disabled="isError"`) and
  interruption semantics. Manual Slew remains finite `MoveAxisBy` movement, not continuous MoveAxis.
- STOP never requires confirmation; it was already confirmation-free and remains so.
- Slew-to-Coordinates keeps the existing `SlewTo(raHours, decDeg)` movement path; SLEW is disabled
  while `isError` or while either coordinate is invalid.
- `parseRA`/`parseDEC` enforce the R02 ranges: RA `[0,24)`, DEC `[-90,+90]` (total magnitude), minutes
  and seconds in `[0,60)`, zero minutes/seconds at the declination poles.
- Typing, pasting, normalizing (blur) or leaving a field never initiates movement; movement requires
  an explicit SLEW action. Invalid coordinates are never silently repaired.
- The firmware command, protocol capability and backend `Reset` operation are unchanged.

## 5. Validation

- `frontend`: `node --test` (app-logic unit tests + build test).
- Gateway Go: `go build ./...`, `go vet ./...`, `go test ./...` (no Go source changes, run for
  regression confirmation).
- Owner visual/functional review of the consolidated Mount tab against §1.3, followed by owner
  validation per `docs/WORKFLOW.md`.
