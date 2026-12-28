# PEC01-CP4.2 — Gateway PEC Service and Operator Control UI (design)

**Status:** CP4.2 — design checkpoint. **No production implementation, UI change, firmware change,
build, test, Git or hardware operation is authorized by this document.** Design only.
**Initiative:** PEC01. CP4.0 (supervised learning design) is accepted; CP4.1 (isolated offline
prototype) validated the **direct unguided PE prediction** and the **synthetic command-only recovery**.
CP4.2.1 (**supervised observation capture**) is field-validated. CP4.2.2a (**isolated learning engine**)
is **closed — owner-validated**. CP4.2.2b (**model management + persistence**) is **closed —
owner-validated** (all owner-executed tests passed). CP4.2.3a (**isolated phase recovery + pre-activation
validation**) is **closed — owner-validated**. CP4.2.3b (**runtime phase recovery, PEC activation and
safety**) is implemented in `internal/mount/pec_activate.go` and the PEC tab, and is pending
independent review and owner validation. CP4.2.4a (**harmonic-family discovery fix + offline model
tool**) is **closed — owner-validated** (real H300 offline: East 854.1 s, 3 components, 62.9 %
held-out improvement; West 856.7 s, 3 components, 55.3 %) — see
[`PEC01_CP4_2_4A_DESIGN.md`](PEC01_CP4_2_4A_DESIGN.md). CP4.2.4b (**single-action session
authorization with automatic flip recovery**) is **implemented and pending review** — see
[`PEC01_CP4_2_4B_DESIGN.md`](PEC01_CP4_2_4B_DESIGN.md).
**Owner of this work:** `mount_panel` (gateway).
**Date:** 2026-12-28.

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
- **`accepted.go`** — `AcceptedModel` (the persisted accepted-model record: the full-gain model plus
  fit metadata, learning timestamp and mount identity) and `AcceptedFrom` (builds it from a
  sufficient `FitResult`). Phase is intentionally not persisted.
- **`phase.go`** — the CP4.2.3a shared-phase recovery engine: `RecoverPhase` recovers the single
  shared mechanical-angle shift of an accepted model from a fresh interval and validates it on a
  disjoint window.

**Deferred.** `validate.go` (activation-time validation) — CP4.2.3.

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

### 3.2 CP4.2.3a phase recovery engine (implemented)

`RecoverPhase(model, interval, deviceID, opts)` recovers the single shared mechanical-angle shift of an
accepted model and validates it before any activation is considered. It is a pure `internal/pec`
function — no serial I/O, no session, no activation:

- **Shared shift.** The learned periods, amplitudes and phases are frozen; only a single shared shift s
  over one full cycle is recovered, so each harmonic's phase becomes ψ_k + k·s. No k=1 component is
  required — the shift is defined relative to the stored phases, and a valid retained family without a
  fundamental harmonic still recovers. A coarse grid search finds the distinct local minima, each
  refined around its **fixed** origin, with offset and mean-rate drift as nuisance parameters.
- **Confidence and ambiguity.** Competing distinct minima are compared; the result reports a confidence
  score (1 = unique, 0 = fully ambiguous), and an unresolved alternative that produces a materially
  different waveform is rejected as ambiguous.
- **Causal, signed, angle-space.** The interval is reconstructed with the same causal, signed
  mechanical-axis convention as `Fit` (positive or negative angle progression); the model and the
  reconstruction are both the disturbance (arc-sec vs axis degrees), so the sign is preserved.
- **Disjoint validation.** A recovery prefix is separated from a strictly disjoint validation window
  (both coverages configurable); the recovered phase is scored only on the validation window by
  independently projecting out linear offset/drift from the uncorrected and corrected signals. A
  non-positive improvement at the intended gain rejects the recovery.
- **Gain.** The firmware derivative envelope and maximum gain are **recomputed** from the components
  (never trusted from the persisted record); the intended initial gain defaults to 0.5 and is bounded
  by the admissible maximum. Validation is at the gain that would actually be applied, and full-gain
  degradation does not reject a useful reduced-gain correction.
- **Early recovery.** Recovery and validation coverage are configurable, and the result reports the
  **earliest supported recovery duration** (the shortest prefix that still succeeds), so a short window
  is reported rather than forced.
- **Rejections.** Inconsistent model (a non-integer-harmonic period or a duplicate harmonic),
  device-identity mismatch, pier-side mismatch, inadequate coverage, ambiguous phase, degrading
  validation, non-finite options/inputs, and non-finite result metrics all yield explicit reasons.
- **Transience.** The persisted model's phase is a relative waveform shape, never a valid runtime
  reference; the recovered shift is ephemeral and must be re-recovered after reboot, HOME, a slew or a
  meridian flip.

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

### 4.6 Model management (CP4.2.2b, implemented)

- **Capture provenance.** `StartPecLearning` binds the capture to the mount identity available at
  start (device_id, firmware version, boot identity) and **refuses** to start without a known device
  identity. The binding is preserved across disconnect (so a finalized capture remains exportable), and
  `EvaluatePec`/`AcceptPec` compare the current identity against it — a stopped H300 capture is never
  evaluated or accepted as a BFT capture after reconnecting.
- **`EvaluatePec`** — fits **each continuous interval** of the stopped capture independently (never
  concatenating), runs the fit **outside** the mount locks and the PulseGuide path, and snapshots the
  stopped intervals immutably. Per pier side it prefers a **suitable** candidate over an unsuitable
  one; among suitable candidates it ranks by held-out improvement (then observation count); among
  unsuitable ones it keeps the most-representative interval so its insufficient-evidence reasons
  remain available. Before storing it re-checks the capture generation **and** the capture provenance
  under the lock, so a result computed against a superseded session or a different device is discarded.
- **`AcceptPec(pierSide)`** — persists the candidate as the accepted model for the capture's mount
  identity, keyed by device_id then pier side. It refuses a stale, absent or unsuitable candidate, and
  **holds the exclusive lock across validation, the copy-on-write, the file write and the publish**, so
  acceptance and persistence are atomic with respect to `StartPecLearning`, `DiscardPec` and the
  connection lifecycle (configMu → mu ordering; no numerical fitting under the lock). A failed persist
  preserves the existing accepted model.
- **`DiscardPec`** — clears the candidate and **bumps the generation**, so an in-flight evaluation
  snapshotted before the discard cannot reappear as the candidate; it never touches the accepted model.
- **`PecModels`** — the UI view: the candidates and the accepted models for the current device; a
  candidate bound to a different profile is never exposed as the current device's model.
- **Generation semantics** — a monotonic capture generation (`pecGen`) is bumped on
  `StartPecLearning`, `DiscardPec` and disconnect, and re-checked at evaluation completion and
  acceptance, so Start, Discard, disconnect, evaluation completion and acceptance share one consistent
  staleness signal.

### 4.7 Activation state machine and safety boundaries (CP4.2.3b, implemented)

The activation checkpoint wires `RecoverPhase` into the mount service and adds the firmware
`PEC_CONFIG`/`PEC_ENABLE` commands. States and transitions:

```
disabled ──StartRecovery──▶ recovering ──auto (RecoverPhase sufficient)──▶ validated
    ▲                          │  ▲                                          │
    │                          │  │                                          │ EnablePec (explicit)
    │  invalidation            └──┘                                          ▼
    │◀── DisablePec / breaker ── withdrawing ◀── DisablePec / breaker ── active
faulted ◀── failed config/enable/withdraw ── (any state)
```

- **Recovering.** `StartPecRecovery` binds the current connection, boot identity, device and pier side,
  selects the accepted model for that identity, and begins collecting fresh RA observations while PEC
  is disabled. A **gateway-owned background supervisor** (independent of UI polling) completes the
  recovery when `RecoverPhase` yields a sufficient (unambiguous, positive-validation) result — no fixed
  window, only the configured coverage floors. `PecRuntime` is a read-only status accessor.
- **Validated.** The recovered shift, confidence, predicted improvement and intended gain are shown;
  nothing is loaded until the operator authorizes it.
- **Enable (explicit).** `EnablePec` re-checks eligibility (accepted model, PEC disabled, maintained
  sidereal **Fine** tracking by both `SelectedPolicy` and `ActiveConfig`, power, valid reference, no
  manual/finite motion, current pier side, device and boot identity unchanged), sends
  `PEC_CONFIG(gain, recovered components)` then `PEC_ENABLE 1`, and confirms `pec_active` through STATE
  before entering active. The gain sent is exactly the gain `RecoverPhase` validated; a gain change
  invalidates the validated result for revalidation, and **zero gain is explicit "disabled"** (never a
  silent non-zero substitution).
- **Withdraw.** `DisablePec` and the circuit breaker both issue `PEC_ENABLE 0` (a deterministic ramp,
  never a tracking/guiding stop), confirm `pec_active == false` through STATE, and record the reason.
  `DisablePec` cancels a recovering/validated runtime without a firmware command, and propagates errors.
  A lost ACK or an unconfirmed STATE is never reported as a confirmed disable; the supervisor keeps
  supervising **withdrawing and faulted** states, retrying the withdrawal at a bounded interval until
  fresh STATE establishes the outcome.
- **Faulted.** A failed config/enable/withdraw. Only explicit operator action (a fresh recovery or
  disable) leaves it; there is never automatic re-activation.

**Firmware state.** The runtime records the firmware's actual `pec_active` as **confirmed active /
confirmed inactive / unknown** (nil) from STATE evidence; an unexpected firmware-side deactivation
while the gateway still believes active is reconciled by the supervisor. The UI firmware-active status
is populated from that evidence, distinguishing unknown from confirmed inactive.

**Phase invalidation.** Any of — meridian flip, HOME, STOP, reboot, disconnect, slew, manual movement,
tracking interruption, a tracking-rate or policy change, position uncertainty, a relevant configuration
change, or model replacement — invalidates the recovered phase (and withdraws if active). A pier-side
change is observed via STATE; cross-pier model compatibility is never assumed.

**Circuit breaker (implemented before activation).** While active, the supervisor monitors RA correction
effort (absolute signed displacement per elapsed time) from the PulseGuide hook on the monotonic clock.
A baseline is established from the PEC-disabled recovery observations. The breaker trips on
**sustained degradation** (effort ≥ 2× the baseline, over a comparable 5-minute window with adequate
≥ 2.5-minute elapsed-time coverage and ≥ 10 pulses) or **prolonged missing evidence** (no accepted
pulses for 5 minutes — absence of commands is never proof of good guiding), withdraws PEC, preserves
the model, and records the reason. Thresholds: window 300 s, degradation factor 2.0, minimum coverage
150 s, minimum 10 pulses, silence 300 s — documented, justified as a proxy (PulseGuide effort is neither
measured guide-star RMS nor a cloud/star-loss detector).

---

## 5. Model persistence (`config.json`)

The accepted model is stored in the existing gateway `config` (`mount/config_file.go`) as a new field
keyed by the handshake `device_id` (profile-level isolation, the STOW pattern, D-PEC7), then by pier
side so East and West models are independent:

```go
type config struct {
    // ... existing site / guide-rate / stow ...
    Pec map[string]map[string]pec.AcceptedModel `json:"pec"` // device_id → pier side → model
}
```

`pec.AcceptedModel` is the persisted record: the full-gain `pec.Model` plus the learning timestamp
(`learned_at_ms`), the fit metrics (fundamental, drift, training/held-out RMS, improvement, envelope,
max gain) and the learning identity (`device_id`, `firmware_version`, `boot_id`). The component phases
are persisted as the **relative waveform shape** (each harmonic's phase relative to the shared
fundamental at the reference angle); what is never persisted or restored is the **runtime mechanical
phase reference** — the mapping of that waveform onto the current axis angle, which is re-recovered
before activation (CP4.2.3) and does not survive reboot, HOME, a slew or a meridian flip. The recorded
identity is informational audit context: it does not, on its own, detect a mechanical modification to
the mount. Only the **accepted** model is persisted; it is never overwritten automatically, a failed
or cancelled evaluation preserves it, and a missing or corrupt audit database never invalidates it
(CP4 §11). The persisted record is restored at `Init` and mirrored in memory.

---

## 6. Operator control UI (dedicated PEC tab)

PEC has its **own top-level tab**, positioned **between Mount and Settings**, following the existing
tab architecture (dedicated `pec.html` + `pec.js`, registered in `app.js`, `navigation.html`,
`index.html` and `build.js`; not duplicated in Tools). The tab is organised into three functional
sections:

- **Learning** (CP4.2.1) — Start / Pause / Resume / Stop, a status line (state, observation count,
  intervals, span, pier side), CSV export, and surfaced action errors.
- **Learned Model** (CP4.2.2b) — Evaluate / Accept / Discard, an evaluation-in-progress and error
  surface, and per-pier-side cards showing pier side, observation count, span and cycle coverage, the
  fundamental and retained harmonic components, training/held-out RMS and predicted improvement, the
  mean drift and maximum admissible gain, and an inline-SVG graph of the learned periodic curve whose
  angular (axis-phase) scale and arcsecond peak-to-peak scale (exactly the plotted Y-axis bounds, not
  the sum of harmonic amplitudes) are labeled. A **candidate** card (with an Accept button and
  insufficient-evidence reasons when unsuitable) is clearly distinguished from an **accepted** stored
  card (with its learning date). Conflicting actions are disabled while an operation is in flight, and
  a stale asynchronous response — operation or background poll — is dropped rather than replacing a
  newer candidate view. The panel header labels all metrics as reconstructed periodic-error estimates,
  not measured guiding performance.
- **Compensation and Safety** (CP4.2.3b) — Start recovery, recovery/validation progress, recovered-phase
  confidence and predicted improvement, a gain control, Enable / Disable, the actual firmware
  activation status, and the circuit-breaker state and withdrawal reason.

CP4.2.1 `ui.App` bindings: `PecStatus`, `StartPecLearning`, `PausePecLearning`, `ResumePecLearning`,
`StopPecLearning`, `ExportPecSession`. CP4.2.2b bindings: `EvaluatePec`, `AcceptPec`, `DiscardPec`,
`PecModels`. CP4.2.3b bindings: `StartPecRecovery`, `EnablePec`, `DisablePec`, `SetPecGain`,
`PecRuntime`.

---

## 7. Affected files

- `internal/pec/*.go` *(new)* — `model.go` (types), `session.go` (capture state machine),
  `fit.go`/`learn.go` (the CP4.2.2a `Fit` engine), `accepted.go` (`AcceptedModel`),
  `phase.go` (the CP4.2.3a `RecoverPhase` engine). `validate.go` (activation-time validation) is
  deferred to CP4.2.3.
- `internal/pec/session_test.go` *(new)* — lifecycle, interval split, total capacity, disconnect
  finalize, elapsed stamping.
- `internal/pec/learn_test.go` *(new)* — causal reconstruction, harmonic 1/2/4 and weak-fundamental
  recovery, invalid/non-finite/discontinuous rejection, flat/degrading rejection, minimum-cycle
  constraints, training isolation, retained-component metrics, firmware-envelope verification, and
  real West/East CSV recovery with header/parsing/interval validation.
- `internal/pec/phase_test.go` *(new)* — known-shift recovery against a synthetic fixture, and
  rejection of inconsistent models, wrong device/pier side, insufficient coverage and degrading
  validation; real West/East evidence (learn on one half, recover on the disjoint half).
- `internal/mount/pec.go` *(new)* — the service (lifecycle, capture hook, CSV export, transition split).
- `internal/mount/pec_model.go` *(new)* — the model-management service (`EvaluatePec`/`AcceptPec`/
  `DiscardPec`/`PecModels`), the `PecModels` UI view, and the stale-result protection.
- `internal/mount/pec_activate.go` *(new)* — the runtime activation state machine (`StartPecRecovery`/
  `EnablePec`/`DisablePec`/`SetPecGain`/`PecRuntime`), the circuit breaker and phase invalidation.
- `internal/mount/pec_test.go` *(new)* — invalid-observation exclusion, split, CSV export.
- `internal/mount/pec_model_test.go` *(new)* — evaluation requires a stopped session, candidate
  lifecycle, stale-generation/device/unsuitable rejection, independent pier-side persistence,
  config round-trip, failed-persist preservation, and device-filtered views.
- `internal/mount/guide.go` — the RA-pulse capture hook.
- `internal/mount/slew.go` + `tracking.go` — the transition-path splits (slew, tracking stop).
- `internal/mount/mount.go` — session-scoped capture state; disconnect **finalizes** (preserves) it;
  the accepted-model mirror, candidate and capture generation.
- `internal/mount/config_file.go` — the `Pec` config field.
- `internal/ui/app.go` — the PEC bindings.
- `frontend/src/tabs/pec.html` + `pec.js` *(new)* — the dedicated PEC tab (Learning + Learned Model).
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
- **CP4.2.2a — Isolated learning engine (closed — owner-validated).** The pure `internal/pec`
  mathematical engine (`Fit`): causal reconstruction of cumulative signed correction displacement,
  fundamental discovery in axis degrees (joint harmonic family, minimum-cycle bounds, shortest-
  fundamental tie-break with common-divisor canonicalization), linear least-squares fit (offset +
  drift + harmonics), BIC + noise-floor component selection, refit on training data only, and
  strictly disjoint held-out validation. The R03 harmonic-family-ambiguity correction passed
  owner-executed tests. No UI, persistence, activation or adaptation.
- **CP4.2.2b — Model management + persistence (closed — owner-validated).** `EvaluatePec` (per-
  interval, per-pier-side fit outside the locks), `AcceptPec`/`DiscardPec` (candidate lifecycle with
  stale-result protection and atomic acceptance), and the `config.json` `pec` field keyed by
  `device_id` then pier side, with the accepted-model record (learning date, metrics, mount identity).
  The Learned Model tab section (Evaluate/Accept/Discard, summary and periodic-curve graph) is
  implemented. All owner-executed tests passed.
- **CP4.2.3a — Isolated phase recovery + pre-activation validation (closed — owner-validated).**
  `RecoverPhase`: recover the single shared mechanical-angle shift of an accepted model from a fresh
  interval (frozen periods/amplitudes/relative phases, recovered shared shift only), validate on a
  strictly disjoint window, and report the phase shift, duration, validation RMS, full- and 50%-gain
  improvement, the firmware-envelope max gain, confidence and explicit rejection reasons.
- **CP4.2.3b — Runtime phase recovery, PEC activation and safety (implemented — pending review).**
  The activation state machine (disabled → recovering → validated → active → withdrawing / faulted),
  `PEC_CONFIG`/`PEC_ENABLE` with STATE confirmation, the automatic circuit breaker, and phase
  invalidation (see §4.7), with the Compensation and Safety UI section.
- **CP4.2.4a — Harmonic-family discovery fix + offline model tool (closed — owner-validated).**
  Fix `selectComponents` so the fundamental harmonic clears a lower noise-relative floor (half the
  full-fit residual RMS) than the other harmonics, so a weak-but-supported fundamental is no longer
  dropped by the full floor (which previously let `canonicalFamily` collapse the fundamental to a
  sub-multiple) without admitting a spurious longer fundamental; add `internal/pec.ParseCSV` (exported
  capture-CSV parsing), `internal/pecstore` (JSON-preserving, atomic accepted-model persistence in
  `config.json`), and the offline `cmd/pecgen` CLI (read-only fit by default, explicit `--accept
  --config`). Real H300 offline: East 854.1 s, 3 components, 62.9 % held-out improvement; West 856.7 s,
  3 components, 55.3 %. See [`PEC01_CP4_2_4A_DESIGN.md`](PEC01_CP4_2_4A_DESIGN.md).
- **CP4.2.4b — Single-action session authorization + automatic flip recovery (implemented — pending
  review).** One `Enable` authorizes PEC for the whole observing session, separating session
  authorization from firmware compensation state; the gateway auto-recovers phase, activates, and —
  after an unattended meridian flip, an ordinary GoTo or a tracking pause — suspends, re-selects the
  current side's model, re-recovers and re-activates; a bounded rolling recovery window, mutual
  exclusion with supervised learning, explicit firmware active/inactive/unknown status, and
  withdraw-before-motion with D33 (`operation_id`/`positioning_completed`/`termination_reason`)
  completion are implemented. See [`PEC01_CP4_2_4B_DESIGN.md`](PEC01_CP4_2_4B_DESIGN.md).

### CP4.2.1 field-validation evidence

Owner-executed on H300 (reduction 303:1), captures in `docs/analysis/` (`pec_session_20261227_west.csv`,
`pec_session_20261227_east.csv`, with `PHD2_GuideLog_2026-12-26_223614.txt` and its DebugLog):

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

### CP4.2.3b field-activation evidence (H300, 2026-12-27/28)

East PEC activation confirmed by the owner at 03:11. The activated model compensated the 427 s and
213 s harmonics but left the 854 s fundamental uncompensated (the discovery defect fixed in
CP4.2.4a):

| Metric | Before | After |
|---|---:|---:|
| Guided RA RMS | 1.035 ″ | 0.759 ″ |
| RA guiding effort | — | −30.9 % |
| 427 s harmonic amplitude | 13.01 ″ | 7.61 ″ |
| 213 s harmonic amplitude | 16.40 ″ | 7.69 ″ |
| 854 s fundamental | — | ≈ unchanged (uncompensated) |

Independent analysis of the field-night East CSV: the retained 2-component model held out at
10.14 ″, while a 3-component alternative including the fundamental held out at 6.45 ″ — evidence that
the fundamental should have been retained. The full eight-harmonic fit measures the East fundamental
at **8.44 ″** under a **10.24 ″** residual floor (below it, so the full floor dropped it); the West
fundamental is **≈8.11 ″** under a **≈8.11 ″** floor (right at the threshold). See
[`PEC01_CP4_2_4A_DESIGN.md`](PEC01_CP4_2_4A_DESIGN.md).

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
- `internal/pec/phase_test.go` — known-shift recovery against a synthetic fixture (recovered shift ≈
  injected, amplitudes/periods preserved), a valid family without a k=1 component, ambiguous
  (even-only) phase rejection, reduced-gain validation (over-amplitude full-gain degradation does not
  reject a useful 50% correction), negative mechanical-angle progression, and rejection of an
  inconsistent/duplicate-harmonic model, wrong device/pier side, non-finite options/observations,
  insufficient coverage and degrading validation; real West/East evidence (learn on one half, recover
  on the disjoint half) reporting shift, confidence, gain and RMS metrics before asserting.
- `internal/mount/pec_test.go` — invalid-observation exclusion, the transition split, and CSV export.
- `internal/mount/pec_model_test.go` — capture provenance (Start requires a mount identity; a stopped
  H300 capture is rejected after reconnecting as BFT); the candidate lifecycle (Accept rejects
  absent/stale-generation/stale-device/unsuitable/unknown-pier candidates; Discard clears the candidate
  and bumps the generation so an in-flight evaluation cannot reappear); interval selection preferring a
  suitable shorter interval over an unsuitable longer one; independent pier-side persistence and
  other-device preservation; config round-trip; failed-persist preservation of a pre-existing accepted
  model; the device-filtered `PecModels` view (a cross-device candidate is never exposed);
  `StartPecLearning` superseding a prior candidate; atomic acceptance under a concurrent Discard; and
  persistence of the relative waveform phase.
- `internal/mount/pec_activate_test.go` — circuit-breaker effort, sustained-degradation and
  coverage math, gain validation, recovery/connection/model rejection, recovery-buffer accumulation,
  withdrawal under the held PulseGuide opMu (no deadlock), automatic silence withdrawal, unexpected
  firmware-deactivation reconciliation, stale-phase and pier-side rejection, gain-invalidation
  consistency, and a scripted-protocol enable/disable flow (PEC_CONFIG → PEC_ENABLE → STATE
  confirmation).
- (Later checkpoints add the enable/circuit-breaker scripted-port tests and the activation-time
  validate fixtures.)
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
