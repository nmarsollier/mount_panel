# PEC01-CP4.2.4a — harmonic-family discovery fix + offline model tool

**Status:** CP4.2.4a — **closed — owner-validated** (2026-12-28).
**Initiative:** PEC01.
**Owner of this work:** `mount_panel` (gateway).
**Date:** 2026-12-28.

### Owner validation results

- `go build ./...`, `go vet ./...`, `go test ./... -count=1`, `go test -race ./...` — all passed.
- Real H300 offline results (the 2026-12-28 captures), with the fundamental retained:
  - **East:** 854.1 s fundamental, 3 components, **62.9 %** held-out improvement.
  - **West:** 856.7 s fundamental, 3 components, **55.3 %** held-out improvement.

---

## 1. Objective and scope

Two concerns, both motivated by the 2026-12-27/28 H300 field validation:

1. **Fix a harmonic-family discovery defect** that let the learning engine select a fundamental of
   **≈1.7833°** (the 427 s harmonic) instead of the true **≈3.5666°** (854 s) family, dropping the
   supported 854 s fundamental.
2. **Add a small offline PEC model generation tool** that imports exported capture CSVs, reuses the
   `internal/pec` engine, reports the fitted components and validation metrics, and — only on an
   explicit `--accept` — persists an accepted model into `config.json`. It never activates PEC or
   communicates with hardware.

Both are generic: no mount-specific period or expected harmonic index is hardcoded, and all model
selection uses training observations exclusively (held-out observations remain independent validation
evidence).

---

## 2. Field validation (H300, 2026-12-27/28)

East PEC activation confirmed by the owner at 03:11:

| Metric | Before | After |
|---|---:|---:|
| Guided RA RMS | 1.035 ″ | 0.759 ″ |
| RA guiding effort | — | −30.9 % |
| 427 s harmonic amplitude | 13.01 ″ | 7.61 ″ |
| 213 s harmonic amplitude | 16.40 ″ | 7.69 ″ |
| 854 s fundamental | — | ≈ unchanged (uncompensated) |

The activated model compensated the 427 s and 213 s harmonics but **not** the 854 s fundamental.
Independent review of the field captures (full eight-harmonic fit, training window):

| Metric | East | West |
|---|---:|---:|
| Fundamental (k=1) amplitude | 8.44 ″ | 8.11 ″ |
| Full-fit residual RMS (the floor) | 10.24 ″ | 8.11 ″ |
| 2-component held-out RMS (un-fixed) | 10.14 ″ | — |
| 3-component held-out RMS (with fundamental) | 6.45 ″ | — |

The East fundamental sits **below** the full-fit floor (8.44 < 10.24), so the full noise-relative
floor dropped it; the West fundamental sits **exactly at** its floor (8.11 ≈ 8.11). Both are genuine.

---

## 3. Root cause

`internal/pec/selectComponents` applied a noise-relative floor (`noiseFloorRatio · fullRms`, ratio
1.0) uniformly to **every** harmonic, including the fundamental (k=1). When the fundamental's
amplitude is modest relative to the full-fit residual — East 8.44 ″ under a 10.24 ″ floor, West 8.11 ″
under an 8.11 ″ floor — the fundamental is dropped. `canonicalFamily` then takes the gcd of the
remaining (all-even) harmonics and **collapses the fundamental f → f/2**, discarding a supported
fundamental and reinterpreting its strong harmonics (k=2, k=4) as a shorter family.

The complementary risk is over-correction: exempting the fundamental entirely (an absolute floor
alone) admits a **spurious longer fundamental** — on the West capture, the doubled 3.5666°·2 ≈ 7.15°
candidate's k=1 is sub-harmonic leakage (≈3.29 ″ under a 7.91 ″ floor, ratio 0.42), which must not
justify a 1712 s fundamental.

---

## 4. The fix

In `selectComponents` (`internal/pec/learn.go`), the fundamental harmonic (k=1) clears a **lower
noise-relative floor** (`fundamentalNoiseFloorRatio · fullRms`, ratio 0.5) while higher harmonics
(k≥2) keep the full floor (ratio 1.0); every harmonic still clears the absolute floor
(`MinAmplitude`). The rationale: the fundamental has the fewest independent cycles (the largest
relative amplitude uncertainty), so a genuine fundamental can sit below the full-fit residual yet
still be supported by its strong harmonics; but it is never exempt from the noise floor, so a
sub-harmonic leaked by a doubled representation (typically ratio ≲ 0.4) never defines the model.

Verified against the field captures: East → 3.5684° (854.1 s) with harmonics {2,4,1}; West → 3.5795°
(856.7 s) with {2,4,1}; the West doubled 7.15° candidate is rejected. No period or harmonic index is
hardcoded; selection remains training-data-only.

---

## 5. Offline model tool (`cmd/pecgen`)

```
pecgen --device <id> [--firmware <ver>] [--pier east|west] [--accept --config <path>] [--train <frac>] <csv>...
```

- `--device` **required** — the explicit, **case-sensitive** mount identity (e.g. `H300`), the
  `device_id` config key. A case-insensitive collision with an existing key is rejected, never a
  duplicate model.
- `--config <path>` **required with `--accept`** — the `config.json` to modify. It must be an
  existing, valid JSON configuration; a missing, empty, malformed or null-root file is rejected. The
  tool never silently creates a config at another path.
- `--pier` optional — restrict processing to one pier side; otherwise all detected sides are fitted.
- `--train` optional — training fraction, default 0.6.
- **Default read-only:** parses the CSVs (grouped into intervals by the `interval` column), fits each
  interval with `pec.Fit`, keeps the best candidate per pier side (suitable over unsuitable, then
  held-out improvement, then observation count — the `mount.EvaluatePec` ranking), and prints the
  fundamental, components (amplitude, period in °/s, phase), coverage, training/held-out RMS,
  improvement, mean drift, envelope and maximum gain.
- **`--accept`:** persists each **suitable** candidate into `config.json` (via `internal/pecstore`),
  keyed by device then pier side. If no suitable model exists it fails explicitly **without modifying
  the configuration**; a non-sufficient side is reported and skipped.

The tool imports only `internal/pec` and `internal/pecstore` — never `mount`, the serial stack or the
SQLite database — so it cannot activate PEC or communicate with hardware.

**Acceptance safety.** `--accept` writes the gateway `config.json` directly. It must therefore be run
**while Mount Panel is stopped**, or against a **copy** of the configuration (then reviewed and
restored). A running Mount Panel holds the configuration in memory and would overwrite the tool's
edit on its next save — or the tool's edit would be lost on the next in-memory update — so the two
must never write the same file concurrently.

### 5.1 `internal/pecstore` — offline persistence

`pecstore` edits only the target device/pier-side entry of the `pec` key in `config.json`, decoding
one level at a time (`pec` → device → pier) so every other device, pier side, unrelated setting and
unknown field stays a raw JSON value and is preserved. It writes atomically (temp file + rename) and
requires an existing, valid JSON configuration. Identity is case-sensitive; a case-insensitive
collision with an existing device key is rejected. Values are preserved verbatim, but the JSON
formatting (key order/indentation) is rewritten — it is **not** claimed byte-for-byte.

### 5.2 Exported CSV parsing

`pec.ParseCSV` (`internal/pec/load.go`) parses the capture-CSV export into its continuous intervals,
grouped by the `interval` column, validating the header and every field. It replaces the test-only
`loadCSV` parser (which now delegates to it), removing the duplication.

---

## 6. Regression strategy

- `TestWeakFundamentalNotCollapsed` — a weak fundamental (8.78 ″) with strong harmonics (13.01 ″/
  16.40 ″) under noise must not collapse to a sub-multiple.
- `TestNoisyEvenHarmonicsNotLengthened` — a genuine even-only family (harmonics 1/2 of 1.7833°, i.e.
  2/4 of 3.5666°) under noise must not be given a spurious longer fundamental by the exemption.
- `TestRealEvidence` — the 2026-12-28 H300 field captures (`docs/analysis/pec_session_20261228_west.csv`,
  `docs/analysis/pec_session_20261228_east.csv`, required) must recover the ≈854 s fundamental and its
  2nd and 4th harmonics on each side (East ≈3.57°, West ≈3.58°); the 2026-12-27 captures
  (`pec_session_20261227_west.csv`, `pec_session_20261227_east.csv`) are optional and skipped until
  restored.
- `internal/pecstore` tests — unrelated-setting and unknown-field preservation, model isolation by
  device/pier, missing/empty/null-root/malformed rejection, `int64` round-trip, and case-collision
  rejection.
- `cmd/pecgen` tests — flag validation, `--accept` requires `--config`, invalid config rejection,
  no-suitable-model leaves the config unchanged, and a read-only end-to-end fit on a synthetic CSV.

---

## 7. Non-goals

- No firmware, protocol, database or runtime-activation change.
- No change to the owner's actual `config.json` (acceptance is always explicit and per-device/
  per-pier-side).
- No UI at this checkpoint (CLI only).
- No build/test/Git/hardware execution by the author.

---

## 8. Owner-executable validation

```sh
cd ~/Dev/mount_panel
go build ./...
go vet ./...
go test ./internal/pec/ ./internal/pecstore/ ./cmd/pecgen/ -count=1
go test -race ./internal/pec/ ./internal/pecstore/ -count=1

# Read-only report (no config change):
go run ./cmd/pecgen --device H300 docs/analysis/pec_session_20261228_east.csv
go run ./cmd/pecgen --device H300 docs/analysis/pec_session_20261228_west.csv

# Explicit accept into an existing valid config (Mount Panel stopped, or a config copy):
go run ./cmd/pecgen --device H300 --accept --config <path-to-config.json> docs/analysis/pec_session_20261228_east.csv

go test -bench=BenchmarkFit -benchmem -run=^$ ./internal/pec/
```

Restore the previous (2026-12-27) field captures from Git if they are wanted under date-specific
names (the current working-tree files were replaced with the 12-28 captures):

```sh
cd ~/Dev/mount_panel
git show HEAD:docs/analysis/pec_session_east.csv > docs/analysis/pec_session_20261227_east.csv
git show HEAD:docs/analysis/pec_session_west.csv > docs/analysis/pec_session_20261227_west.csv
```
