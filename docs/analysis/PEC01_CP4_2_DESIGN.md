# PEC01-CP4.2 — Gateway PEC Service and Operator Control UI (design)

**Status:** CP4.2 — design checkpoint. **No production implementation, UI change, firmware change,
build, test, Git or hardware operation is authorized by this document.** Design only.
**Initiative:** PEC01. CP4.0 (supervised learning design) is accepted; CP4.1 (isolated offline
prototype) validated the **direct unguided PE prediction** (the clean Guiding Assistant intervals) and
the **synthetic command-only recovery** (periods ≈ injected, amplitudes within tolerance,
shared-time-shift phase recovery ≈ ground truth). CP4.2.1 (**supervised observation capture**) is
field-validated; CP4.2.2a (**isolated learning engine**) is implemented in `internal/pec`
(`fit.go`/`learn.go`) and is pending independent review and owner validation. CP4.2.2b (model
management/persistence) and CP4.2.3 (activation + safety) remain deferred.
**Owner of this work:** `mount_panel` (gateway).
**Date:** 2026-12-27.

---

## 1. Objective and scope

Design the **gateway-owned PEC service** that wires the CP4.1 learning algorithm into the running
gateway, under the supervised, operator-controlled workflow of CP4.0 §0. It provides:

- supervised **Start / Pause / Resume / Stop** learning;
- **observation capture** from accepted RA PulseGuide commands (in-process, event-driven);
- **model evaluation, acceptance and rejection**;
- **accepted-model persistence per device** in `config.json` (D-PEC7);
- **phase recovery and validation** against current observations;
- explicit **PEC enable/disable** and a **configurable partial gain**;
- a mandatory **automatic circuit breaker**;
- **phase invalidation and revalidation after a meridian flip**;
- clear **diagnostic status** in the existing Tools tab.

The CP4.1 algorithm (joint harmonic family with a discovered shared fundamental + integer harmonics,
shared-time-shift phase recovery, identical-detrending periodic RMS, leakage-free validation) is the
reference. The design follows the existing Go and AlpineJS architecture and applies KISS/YAGNI.

---

## 2. Architecture

```
PHD2 → Alpaca → alpacatelescope → mount.PulseGuide ──► mount.PecService (capture hook)
                                                          │  Observe(RA pulse)
                                                          ▼
                                                 internal/pec (algorithm)
                                                   Fit / Phase / Validate
                                                          │
mount.PecService ── PecConfig/PecEnable ──► mountproto (wire) ──► firmware
        │
        └── accepted model ──► config.json (per device_id)

frontend Tools tab ──► ui.App.* bindings ──► mount.PecService
```

**Package split (no circular dependency).** `internal/pec` is a **pure** algorithm package (types +
functions, no serial I/O, no session); `internal/mount` holds the **service** (the supervised session
state, the PulseGuide capture hook, the wire commands, the circuit breaker, and phase invalidation),
consistent with how `mount` already owns stow, policy and tracking.

- `mount` → `pec` (imports the algorithm types/functions).
- `mount` → `mountproto` (existing; `PecConfig`/`PecEnable` added in CP3).
- `ui` → `mount` (existing) and nothing new.

---

## 3. `internal/pec` — capture (CP4.2.1) and learning engine (CP4.2.2a)

One file per use case; package-level functions; structs only where there is real state (the capture
session).

- **`model.go`** — `Observation` (the capture record): **both** a wall-clock timestamp (PHD2
  correlation) and a monotonic elapsed time (numerical analysis), mechanical position (`ra_deg`),
  signed velocity, the **requested** duration (ms), and the pre-pulse session identity (pier side,
  boot id, tracking state, position uncertainty). An accepted request is **not** proof of executed
  displacement. `Component`/`Model` (gain + ≤8 components + pier-side metadata) is the accepted-model
  shape; `Snapshot` is the capture status.
- **`session.go`** — `Session` (the supervised capture state machine + a bounded, interval-split
  observation buffer): `Start` / `Pause` / `Resume` / `Stop` / `Observe` / `Split` / `Finalize` /
  `Snapshot`. Lifecycle transitions return errors (a repeated Start never destroys an active capture);
  a **total observation limit stops collection explicitly**; `Observe` stamps the monotonic elapsed
  time; O(1) append; no fitting in the capture path.
- **`fit.go`** — the CP4.2.2a learning-engine primitives: causal displacement reconstruction, the
  joint harmonic-family least-squares fit, fundamental discovery, and the shared Gaussian-elimination
  least-squares solver.
- **`learn.go`** — `Fit`: input validation, fundamental discovery, component selection, refit on
  training data, firmware-envelope verification, and held-out validation.

**Deferred.** `phase.go` (shared-time-shift phase recovery) and `validate.go` (activation-time
validation) — CP4.2.3.

### 3.1 CP4.2.2a learning engine (implemented)

The `Fit` engine implements the CP4.1 joint harmonic-family pipeline over one continuous interval
(one pier side; East and West fitted independently, discontinuous intervals are never concatenated):

- **Causal reconstruction.** The correction from a pulse is applied after its pre-pulse position is
  captured, so the disturbance estimate at an observation is the negated cumulative correction of the
  pulses **before** it (one-frame delay). Each pulse's effective duration is bounded by the
  inter-observation gap (D19 replacement). The training reconstruction is computed from training
  observations only, never held-out ones. A gap with no pulse is **no evidence**, never a measured
  zero disturbance: the cumulative correction simply stays flat across the gap.
- **Input validation and coverage.** `Fit` rejects (never repairs) intervals that are non-finite,
  have invalid tracking or an uncertain reference, carry an **unknown or inconsistent pier side** or
  boot identity, or show non-chronological / non-monotonic timing and angle (equal or backward elapsed
  time, or an angle reversal). The held-out window must span **at least one full fundamental cycle**
  of angular coverage, otherwise validation coverage is insufficient.
- **Fundamental discovery.** A logarithmic grid search over candidate axis-degree fundamentals is
  followed by **independent refinement of each competing coarse local minimum** around its own fixed
  origin. Each refined candidate's retained harmonic family is then **canonicalized** by the common
  divisor of its retained harmonic indices, so a doubled/tripled fundamental whose extra harmonics are
  unused collapses onto its shorter equivalent (preserving the physical component periods, amplitudes
  and phases). Competing families are compared by residual quality penalized by component count
  (BIC), preferring the shortest statistically supported fundamental; a genuinely longer fundamental
  whose additional harmonics are all supported is preserved. The minimum-cycle and period bounds are
  enforced throughout, held-out data is never involved, and no device-specific period is assumed.
- **Component selection.** Harmonic components are ranked by amplitude and retained greedily to
  minimize the **Bayesian information criterion** — a criterion that rewards residual improvement and
  charges the two parameters each harmonic adds. The comparison baseline is the **offset-plus-linear-
  drift (no-harmonic)** model, so the first harmonic is accepted only if it improves on drift alone,
  and an empty retained set is a valid outcome. A harmonic is considered only when it clears both the
  absolute amplitude floor and a **noise-relative floor** (amplitude ≥ the full-fit residual RMS), so
  sub-noise components — including drift-leakage artifacts — never define the model or the fundamental.
- **Refit + metrics.** The retained set is refitted on **training data only**; `TrainingRMS` is the
  residual of the retained model. Held-out validation follows CP4.1: linear offset/drift is projected
  out independently from the uncorrected and corrected validation signals, with no periodic parameters
  fitted on validation data; the extrapolated mean-drift error is reported separately
  (`DriftErrorRMS`).
- **Numerical validity.** Before success is reported, every retained component and every metric is
  checked for finiteness and range; a NaN improvement (or any non-finite metric) yields an explicit
  insufficient-evidence reason, so `Sufficient()` can never report an empty or invalid model as usable.
- **Firmware compatibility and gain.** The retained model is verified against MOUNT v7 (`count ≤ 8`,
  amplitude `≥ 0` arc-sec, period `≥ 0.01` axis degrees, finite phase). The aggregate derivative
  envelope `Σ(A_k/3600)·(2π/P_k)` and the maximum admissible gain under the `0.10` envelope are
  reported. The `Model` carries the **full-gain** model (Gain = 1.0); `HeldOutRMS`/`Improvement` are
  full-gain figures only — the achievable compensation at a reduced gain (`MaxGain < 1`) may differ in
  either direction (full-gain improvement is not an upper bound on it), and is resolved by the deferred
  gain-selection and activation checkpoints. An envelope over the limit degrades the admissible gain;
  it never rejects an otherwise valid model.
- **Metrics caveat.** Every metric (`TrainingRMS`, `HeldOutRMS`, `Improvement`, …) describes the
  **reconstructed correction demand**, a proxy for the mechanical disturbance — never measured guiding
  performance.
- **Performance.** The design matrix is allocated once and reused across the 280 fundamental
  candidates, and residuals are derived from it rather than re-evaluated, but the dominant cost is the
  normal-equations arithmetic (`O(n·m²)` per candidate, `m = 2 + 2·maxHarmonics`). At the 200,000-
  observation capture limit this is roughly `280 · 2·10⁵ · 18² ≈ 1.8·10¹⁰` multiply-adds for discovery
  alone; representative ~3,000-observation captures fit in about a second (`BenchmarkFit`).

---

## 4. `internal/mount` — the PEC service

### 4.1 Supervised session state

The mount model holds a session-scoped capture state (guarded by `mu`). CP4.2.1 implements capture
only:

```
idle → learning → paused → stopped
```

- **Start** (`StartPecLearning`) — begins a fresh session; **refuses** while learning/paused (an active
  capture is never silently destroyed).
- **Pause** / **Resume** — mark an excluded span; the accumulator never bridges it.
- **Stop** (`StopPecLearning`) — finalizes the session for inspection and export.
- **Transitions are validated** and return errors (surfaced in the UI); a **total observation limit**
  stops collection explicitly, preserving the data.
- **Disconnect finalizes, never resumes** — on disconnect the session is finalized and preserved for
  export; it is never resumed automatically on reconnect (only an explicit Start discards it).

Evaluate / Accept / Discard (fit + model management) are CP4.2.2; enable/disable + circuit breaker are
CP4.2.3.

### 4.2 Observation capture hook

`mount.PulseGuide` (`guide.go`) already reads the pre-pulse STATE (`ra_deg`) and computes the signed
axis `velocity_dps`. After an **accepted RA** pulse (`axis == 0`) and only while the session is
`learning`, it notifies the service with the capture record: **request-send and acceptance wall-clock
timestamps** plus a **monotonic elapsed** time, mechanical position (`ra_deg`), signed velocity, the
**requested** duration (ms), and the pre-pulse session identity. **An accepted request is not proof of
executed displacement** (a pulse may be replaced or interrupted); the recorded duration is the
request, not the execution.

**Invalid observations are excluded and split the interval.** A pulse without maintained tracking or
with an uncertain reference is discarded; discarding it splits the stream so the next valid
observation begins a new interval.

**No automatic quality exclusion.** The gateway cannot detect clouds, settling or star loss from
PulseGuide commands alone; the operator's **Pause/Resume is the quality gate**.

**Bounded and lightweight; interval splitting.** The buffer is bounded by a total limit and the
append is O(1); no fitting runs in the PulseGuide path. The stream is **split — never bridged —** both
by the mount model's **transition paths** (a slew, and a tracking stop) and by the observation-level
**BootID/PierSide boundary** detection, plus reboot and connection change (finalize). A stopped
session is preserved in memory for inspection and **CSV export** (allowed only when stopped), for
offline validation against PHD2 GuideLogs.

### 4.3 Enable / disable and gain

- `PecEnable()` — eligibility (accepted model with `count > 0`, valid reference, maintained sidereal
  tracking, no manual/stop/transition), then `pec.RecoverPhase` from a short current prefix, validate
  agreement, and issue `PecConfig(model, gain)` then `PecEnable(true)`.
- `PecDisable()` — `PecEnable(false)` (deterministic withdrawal, CP2 Q3).
- `SetPecGain(g)` — persist the operator's partial gain (`g ∈ [0,1]`); applied at the next enable.

### 4.4 Circuit breaker (CP4 §0.5)

While PEC is active, the service monitors **PulseGuide correction effort** (a rolling window of the
accepted RA correction magnitude/rate, from the same hook). A **sustained** degradation (the residual
correction effort rising, not a transient outlier) trips the breaker: issue `PecDisable`, preserve the
model, record the withdrawal reason (audit event + status), and require revalidation before
re-enable. No tracking or guiding is stopped.

### 4.5 Phase invalidation and pier-side scope

A pier-side change (observed via STATE) invalidates the recovered phase (phase is not durable, CP4
§8). **The learning pier side is recorded as model metadata**, and cross-pier model compatibility is
**never assumed** (CP4.1 showed cross-pier phase recovery failing). Before fitting, **training and
validation windows are reserved disjoint** (CP4 §11): the model is fitted on training only and
validated on the held-out window of the same side. PEC is withdrawn (or left disabled) until a fresh
prefix re-recovers phase and revalidates agreement on the current side.

---

## 5. Model persistence (`config.json`)

The accepted model is stored in the existing gateway `config` (`mount/config_file.go`) as a new field
keyed by the handshake `device_id` (profile-level isolation, the STOW pattern, D-PEC7):

```go
type config struct {
    // ... existing site / guide-rate / stow ...
    Pec map[string]pec.Model `json:"pec"`
}
```

Only the **accepted** model is persisted; it is never overwritten automatically, and a failed or
cancelled training preserves it. A missing or corrupt audit database never invalidates it (CP4 §11).

---

## 6. Operator control UI (dedicated PEC tab)

PEC has its **own top-level tab**, positioned **between Mount and Settings**, following the existing
tab architecture (dedicated `pec.html` + `pec.js`, registered in `app.js`, `navigation.html`,
`index.html` and `build.js`; not duplicated in Tools). The tab is organised into three functional
sections:

- **Learning** (CP4.2.1) — Start / Pause / Resume / Stop, a status line (state, observation count,
  intervals, span, pier side), CSV export, and surfaced action errors.
- **Learned Model** (CP4.2.2) — placeholder; Evaluate / Accept / Discard and the model summary arrive
  with model management.
- **Compensation and Safety** (CP4.2.3) — placeholder; Enable / Disable + gain, the circuit-breaker
  state, and phase validity arrive with activation.

CP4.2.1 `ui.App` bindings: `PecStatus`, `StartPecLearning`, `PausePecLearning`, `ResumePecLearning`,
`StopPecLearning`, `ExportPecSession`.

---

## 7. Affected files

- `internal/pec/*.go` *(new)* — `model.go` (types), `session.go` (capture state machine),
  `fit.go`/`learn.go` (the CP4.2.2a `Fit` engine). `phase.go`/`validate.go` are deferred to CP4.2.3.
- `internal/pec/session_test.go` *(new)* — lifecycle, interval split, total capacity, disconnect
  finalize, elapsed stamping.
- `internal/pec/learn_test.go` *(new)* — causal reconstruction, harmonic 1/2/4 and weak-fundamental
  recovery, invalid/non-finite/discontinuous rejection, flat/degrading rejection, minimum-cycle
  constraints, training isolation, retained-component metrics, firmware-envelope verification, and
  real West/East CSV recovery with header/parsing/interval validation.
- `internal/mount/pec.go` *(new)* — the service (lifecycle, capture hook, CSV export, transition split).
- `internal/mount/pec_test.go` *(new)* — invalid-observation exclusion, split, CSV export.
- `internal/mount/guide.go` — the RA-pulse capture hook.
- `internal/mount/slew.go` + `tracking.go` — the transition-path splits (slew, tracking stop).
- `internal/mount/mount.go` — session-scoped capture state; disconnect **finalizes** (preserves) it.
- `internal/ui/app.go` — the PEC bindings.
- `frontend/src/tabs/pec.html` + `pec.js` *(new)* — the dedicated PEC tab.
- `frontend/src/app.js`, `components/navigation.html`, `index.html`, `build.js` — tab registration.
- (no firmware, no `mountproto`, no `database`-schema change — the wire and audit are already v7.)

---

## 8. Implementation checkpoints

Split so **supervised capture is field-testable before fitting or activation exists**:

- **CP4.2.1 — Supervised capture — field-validated (closed).** `internal/pec` capture (Observation +
  bounded, interval-split Session), the PulseGuide hook, the Start/Pause/Resume/Stop lifecycle, the
  dedicated PEC tab, and CSV export of a stopped session. Field-validated on H300 (reduction 303:1):
  6095 captured PulseGuide commands matched their PHD2 guide-log corrections in direction and
  duration, demonstrating **command-only reconstruction feasibility** with real observations (not
  compensated guiding performance).
- **CP4.2.2a — Isolated learning engine (implemented — pending review).** The pure `internal/pec`
  mathematical engine (`Fit`): causal reconstruction of cumulative signed correction displacement,
  fundamental discovery in axis degrees (joint harmonic family, minimum-cycle bounds, shortest-
  fundamental tie-break), linear least-squares fit (offset + drift + harmonics), BIC component
  selection, refit on training data only, and strictly disjoint held-out validation. No UI,
  persistence, activation or adaptation.
- **CP4.2.2b — Model management + persistence.** Evaluate / Accept / Discard and the `config.json`
  `pec` field (per `device_id`, pier-side metadata).
- **CP4.2.3 — Activation + safety.** Phase recovery + validation, enable/disable + gain, the circuit
  breaker, and meridian-flip phase invalidation.

### CP4.2.1 field-validation evidence

Owner-executed on H300 (reduction 303:1), captures in `docs/analysis/` (`pec_session_west.csv`,
`pec_session_east.csv`, with `PHD2_GuideLog_2026-12-26_223614.txt` and its DebugLog):

| Metric | West pier | East pier |
|---|---:|---:|
| Observations | 2871 | 3224 |
| Capture duration | 7245 s | 7495 s |
| Fundamental period | 855.49 s | 855.06 s |
| Guided RA RMS | 0.876 ″ | 1.012 ″ |
| Guided DEC RMS | 0.443 ″ | 0.444 ″ |
| Held-out reconstructed periodic RMS (before) | 14.86 ″ | 17.74 ″ |
| Held-out reconstructed periodic RMS (after) | 6.69 ″ | 5.26 ″ |

All 6095 captured commands matched their corresponding PHD2 guide-log corrections in direction and
duration. These results establish **command-only reconstruction feasibility with real observations**;
they do **not** demonstrate compensated guiding performance.

---

## 9. Acceptance criteria (CP4.2.1)

- Start/Pause/Resume/Stop transitions are validated (invalid transitions and a repeated Start return
  an error); Pause/Resume never bridges a gap; the total limit stops collection explicitly.
- Only **accepted RA** pulses with maintained tracking and a valid reference are captured; invalid
  observations are excluded.
- The capture record carries **both** wall-clock and monotonic timestamps plus position, signed
  velocity, requested duration, and session identity.
- A slew and a tracking stop split the stream via the transition paths; reboot/connection change
  finalize it.
- Disconnect finalizes and **preserves** the session for export; it is never auto-resumed.
- CSV export of a stopped session works and serializes outside the mount mutex.
- The dedicated PEC tab (between Mount and Settings) surfaces the session state and action errors.

(Later checkpoints add the fit/accept/enable/circuit-breaker criteria.)

---

## 10. Test strategy

- `internal/pec/session_test.go` — lifecycle validation, interval split, total capacity, disconnect
  finalize, and monotonic-elapsed stamping.
- `internal/pec/learn_test.go` — causal reconstruction (sign and one-frame timing), harmonic 1/2/4 and
  weak-fundamental recovery, recovered phase against a causal fixture, invalid/non-finite/unknown-pier/
  discontinuity rejection, held-out coverage rejection, flat/degrading rejection, the minimum-cycle
  invariant asserted after refinement, training isolation (components identical even when a corrupted
  held-out makes the second fit unusable), retained-component metric accuracy, firmware-envelope
  verification (including an over-limit envelope that degrades gain without rejecting), and real
  West/East CSV recovery with header/parsing/interval validation, reporting periods, amplitudes, RMS
  metrics, improvement and maximum gain. `BenchmarkFit` measures the ~3,000-observation capture scale.
- `internal/mount/pec_test.go` — invalid-observation exclusion, the transition split, and CSV export.
- (Later checkpoints add the phase/validate fixtures, the enable/circuit-breaker scripted-port tests,
  and the config round-trip.)
- Frontend `node --test` — the PEC tab's control gating and binding wiring.
- Hardware-free `go build ./...`, `go vet`, `go test ./...`, `go test -race ./...`, and
  `go test -bench=BenchmarkFit -benchmem -run=^$ ./internal/pec/`; accessory regression unchanged. No
  physical/CDC validation at this checkpoint.

---

## 11. Non-goals and deferred

- No firmware, `mountproto`, or `database`-schema change (already v7).
- No automatic learning, no automatic activation, no residual-aware adaptation (CP4 §10).
- No DEC PEC, no non-sidereal/non-tracking modes.
- No new production dependency; no swagger/coverage.
- Physical/CDC validation and the final activation thresholds are deferred to later checkpoints.

---

## 12. Authorization status

- **Authorized now:** this design document only.
- **Not authorized:** production code, UI, firmware, protocol, database-schema, config-file, build,
  test, SQL, Git or hardware changes; the assistant executes none.
- **Next action:** independent review, then owner approval to begin CP4.2.1 (supervised capture).
