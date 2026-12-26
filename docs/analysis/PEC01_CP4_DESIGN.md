# PEC01-CP4.0 — Gateway Learning Algorithm Design (R01)

**Status:** CP4.0 — design checkpoint, for independent review and owner approval. **No production
implementation, automatic activation, UI change, firmware change, build, test, SQL, Git or hardware
operation is authorized by this document.** Design and read-only investigation only.
**Initiative:** PEC01. The firmware owns deterministic execution, admission, quantization and safety
(CP2, host-validated); the gateway owns learning, mathematical modelling, phase estimation,
confidence and model validation.
**Owner of this work:** `mount_panel` (gateway).
**Date:** 2026-12-26.

This revision (R01) corrects the disturbance reconstruction (duty-cycle-preserving demand rate), adds
the closed-loop observation model, simplifies the fitting pipeline to joint least-squares on ordered
observations, separates model discovery from phase recovery, and clarifies historical-observation
bootstrap. R02 records the **owner decision for supervised, operator-controlled learning** (§0).

---

## 0. Owner decision — supervised learning (2026-12-26)

PEC learning is **supervised and operator-controlled**, not continuous and automatic. The gateway
never learns autonomously; it collects, fits, evaluates and activates only under explicit operator
control. The mathematical pipeline (§2–§11) is unchanged; this section governs *when and how* it is
driven.

### 0.1 Learning lifecycle

| State | Operator action | Effect |
|---|---|---|
| **Start Learning** | begin a training session | collect observations with PEC **disabled** |
| **Pause Learning** | exclude an unsuitable interval | stop collecting; the excluded span is a gap |
| **Resume Learning** | resume | continue collecting without bridging the gap |
| **Stop Learning** | finish | fit a **candidate** model from the collected span |
| **Evaluate Model** | validate | test the candidate against independent observations (§11) |
| **Accept Model** | promote | persist the validated candidate (§0.2) |
| **Discard Model** | reject | preserve the previously accepted model unchanged |

### 0.2 Model lifecycle

- Only the **accepted** model persists in `config.json`.
- Periods and amplitudes are **static** during normal operation.
- An accepted model is **never** automatically overwritten; retraining is an intentional operator
  action.
- A failed or cancelled training preserves the accepted model unchanged.

### 0.3 Normal operation

- Phase is recovered automatically from current observations (§8).
- Agreement with the accepted model is validated before any use.
- Future PEC activation is allowed only when **phase confidence** and the **eligibility** criteria are
  both satisfied.
- Periods and amplitudes are **not** adapted during normal guiding.

### 0.4 Data quality

Clouds, star loss, dithering, seeing and incorrect guiding commands must not contaminate the accepted
model. PulseGuide commands alone do **not** reliably indicate PHD2 guide-star quality (§4): the
measured guide-star error is the authoritative quality signal, and it is not available from commands
alone. Pause/Resume exists precisely to exclude contaminated spans.

### 0.5 Automatic circuit breaker (gateway-owned safety)

PEC is a feed-forward correction; if guiding degrades, a stale or mismatched model can *add* error.
A mandatory gateway-owned automatic circuit breaker will:

- **Monitor sustained guiding degradation** — the gateway has no direct guide-star residual in real
  time; initially it monitors **PulseGuide correction effort** (the magnitude/rate of PHD2's
  correction commands) as the degradation proxy, sustained over a window; a persistent degradation
  (not a transient outlier) trips the breaker.
- **Withdraw PEC without stopping tracking or guiding** — issue `PEC_ENABLE 0` (a deterministic ramp
  of the offset to zero through the existing velocity-publication path), leaving maintained tracking
  and any active PulseGuide untouched (CP2 Q3).
- **Preserve the learned model** — withdrawal never deletes or overwrites the accepted model in
  `config.json` (§0.2).
- **Record the withdrawal reason** — the degradation signature and trigger are recorded as an audit
  event for later diagnosis.
- **Require revalidation before reactivation** — reactivation is gated on the same
  phase-confidence / eligibility / agreement criteria as any activation (§0.3, §8); there is no
  automatic re-enable.

This is a **design requirement, not implemented** at this checkpoint. It is distinct from the
supervised training workflow (§0.1) and from the firmware's own default-disabled behaviour (the
firmware never reactivates PEC autonomously; the circuit breaker is the gateway's own safety layer).

---

## 1. Objective and scope

Design the **gateway-owned, supervised learning system** that reconstructs a periodic mechanical
disturbance from PHD2-originated correction demand, fits a bounded RA-only component model in
mechanical-angle space, and validates it objectively — producing the model the firmware later
executes (`PEC_CONFIG`, MOUNT v7). Learning is **operator-controlled** (§0): the gateway collects,
fits, evaluates and persists only under explicit operator commands, never autonomously.

The model is the CP0/CP2 canonical form: a bounded sum of up to **8** sinusoids, each
`{A_k [arcsec ≥ 0], P_k [output-axis degrees > 0], ψ_k [rad]}`, plus a partial-compensation gain
`g ∈ [0,1]`. It is **zero-mean**. It is expressed purely in mechanical axis-angle space (D12/D31);
the gateway never sees canonical steps, gear ratios or the reduction.

This checkpoint defines the learning algorithm and the **initial (PEC-disabled) learning stage** only.
Residual-aware learning while PEC is active is deferred (§10). No automatic activation is designed
here; the first implementation step is an **isolated offline prototype** (§14), not gateway
integration.

---

## 2. The closed-loop observation model

Three quantities are distinguished, all under a single, stated sign convention and a single angular
domain after calibration (§4):

- **`D(t)`** — the underlying **mechanical disturbance** (the RA-axis position error to be modelled).
- **`C(t)`** — the **accumulated executed correction** (estimated from PHD2-originated PulseGuide
  displacement, §3).
- **`e(t)`** — the **measured guiding residual** (PHD2's per-frame guide-star error, GuideLogs only).

The closed-loop identity, with consistent sign and units and up to a reference (offset) and trend
(drift) term, is:

```
D(t) = e(t) − C(t)
```

Two consequences follow directly:

1. **Unguided Guiding Assistant (C ≡ 0)** — the measured drift **is** the disturbance: `D(t) = e(t)`.
   This is the cleanest, most direct `D` measurement.
2. **Command-only reconstruction (no GuideLog)** — when the residual is sufficiently controlled
   (`e(t) ≈ 0`, a competent PHD2 loop), `D(t) ≈ −C(t)`. This is the in-gateway approximation.

These are **not interchangeable**: an unguided GA measurement is `D`; a guided residual is `e`, not
`D`. A guided validation target must reconstruct `D = e − C`, never compare `D̂` to `e` directly.

---

## 3. Disturbance observation reconstruction (principle 1)

### 3.1 Ordered observations, preserved temporal ordering

For each **accepted** RA PulseGuide (`axis = 0`), the learner captures one observation **in the order
the pulses arrive**, with an **actual monotonic timestamp**; ordering is never discarded through
premature phase binning:

```
o_i = { t_i, θ_i, δ_i, t_eff_i, q_i }
```

- `t_i` — monotonic timestamp (in-process: a monotonic clock; replay: `events.ts`/`events.id`).
- `θ_i` — mechanical RA angle (`ra_deg`, degrees) from the pre-pulse STATE snapshot (`mount/guide.go`).
- `δ_i = velocity_dps · t_eff_i / 1000` [degrees] — the signed **axis** correction displacement
  (9-decimal velocity × effective duration).
- `t_eff_i` — the **effective** duration (ms), bounded to the interval to the next RA pulse, STOP, or
  tracking end (D19 replacement; the audit records only the *requested* duration, CP0 §9.1).
- `q_i` — quality flags (§7.2).

### 3.2 Cumulative displacement over elapsed observation time

The correction-demand **rate** is a derivative of the cumulative correction with respect to
**elapsed observation time** — never displacement over active pulse duration (which loses the
PulseGuide duty cycle and converges to the configured guide speed):

```
C(t) = Σ_{i : t_i ≤ t} δ_i                        (cumulative signed correction, degrees)
v̂(t_a, t_b) = [C(t_b) − C(t_a)] / (t_b − t_a)     (correction-demand rate, deg/s)
```

The denominator `(t_b − t_a)` is **elapsed observation time**, so the rate carries the duty cycle: a
low-duty correction produces a low demand rate even though each individual pulse is at the guide
speed. The cumulative curve `C(t)` is retained as the primary reconstruction signal; the fit works on
the ordered observations directly (§7), not on a pre-binned histogram.

### 3.3 Zero commanded correction ≠ zero physical disturbance

A gap with no pulse is **not** evidence of zero disturbance: PHD2's minimum-move/deadband suppresses
corrections below a threshold, and a gap may equally mean lost tracking or a missing observation. The
command-only learner therefore treats every gap as **no evidence** (conservative). Likewise, a
**near-zero guided residual does not prove zero disturbance** — under §2 it only proves the loop is
correcting well (`D ≈ C`, i.e. the residual `e ≈ 0` while `C` may be large). Zero disturbance is
evidenced **only** by an **unguided** measurement (`C = 0`) with `e ≈ 0`; a guided `e ≈ 0` is
consistent with a large disturbance PHD2 is actively removing.

### 3.4 Sign convention

The correction opposes the disturbance. Under §2's convention the command-only estimate is
`D̂(t) = −C(t)`. The single sign (and any loop-gain scale) is fixed by calibration against the
GuideLog oracle (§4), using the gateway's guide-direction convention (East = negative RA velocity) —
never assumed.

---

## 4. Measured vs inferred; calibration and projection (principle 2)

The learner's runtime input is **correction demand** (§3), from which it reconstructs the **inferred**
disturbance `D̂ = −C`. The **measured** error `e` (GuideLogs) is an off-line **oracle**, never a runtime
input. They are validated against each other, not conflated.

Reconciliation requires an **explicit calibration** carried through the pipeline, covering:

1. **Effective-duration uncertainty** — `δ_i` is an estimate (replacement/interruption), not exact; its
   uncertainty propagates into `C(t)` and the confidence metric (CP0 §9.1).
2. **Pixel scale and sign** — GuideLog `RARawDistance` is pixels; scale to arcsec and apply the
   guide-direction sign.
3. **RA-axis vs sky-projected arc-seconds** — the model lives in **mechanical axis-angle** space
   (`P_k` in axis degrees, `δ` in axis degrees); PHD2 measures **sky-projected** RA arc-seconds. The
   conversion `sky_RA = axis_deg × 3600 × cos(dec)` introduces the **declination** factor `cos(dec)`
   and the projection. This is applied at the validation boundary, not baked into the model.
4. **Reference and trend** — the `D = e − C` identity holds up to an offset (reference) and the linear
   drift (§5), which are estimated, not assumed away.

A persistent mismatch between `D̂ = −C` and `e` is a **calibration finding** (sign / scale /
projection / loop-gain), recorded and corrected before the model is trusted — never silently folded
in.

---

## 5. Mean tracking drift separation (principle 3)

The CP1 evidence measured a persistent positive mean RA drift ≈ **+2.7–3.0 ″/min** (~160–180 ″/h),
separable from the periodic component. The firmware evaluates a **zero-mean** periodic model only
(CP2 Q9); the mean drift is a distinct tracking-rate concern and is **never folded into PEC**.

The drift is estimated **jointly with** the periodic fit (§7), not as a separate pre-pass: the fit
model includes an explicit linear-in-time (or linear-in-accumulated-correction) drift term whose
estimate is reported separately and excluded from the persisted PEC model. This preserves the §2
"up to reference and trend terms" framing.

---

## 6. Component identification without hardcoded periods (principle 4)

Frequency discovery is **independent** and restricted to what the data can actually support:

1. **Periodogram** (Lomb–Scargle, or equivalent) over **output-axis-degree periods**, with a stated
   significance criterion (false-alarm probability).
2. **Search range restricted by the observation span**: only periods that the actual span resolves are
   searched — a period longer than the observed phase span, or shorter than the effective phase
   resolution, is not a free parameter (it would be unidentifiable from the data).
3. Report **all** significant peaks as candidate periods; compare to the mechanical candidates (motor
   revolution `360/R_total`, wave-generator 1× `360/R_harmonic`, 2× `180/R_harmonic`) **only as
   interpretation guidance** (CP0 §7.1). Unexplained peaks are reported, never dropped by assumption.

No H300/BFT/Monturita period is hardcoded; discovered periods are stored as axis degrees.

---

## 7. Joint fitting pipeline, quality, learning speed, confidence, repeatability (principle 5)

### 7.1 Joint sinusoidal least squares (simplified)

The fit operates on the **cumulative reconstructed disturbance** `D̂(t_i)` — the negated cumulative
correction `−C(t_i)`, or the residual-aware `e(t_i) − C(t_i)` where the GuideLog is available — at each
observation time. It does **not** fit the individual per-pulse displacements `δ_i`, which are sparse
and duty-cycle-gated. It estimates **jointly** an offset, an **independent linear-in-time drift**
term, and the periodic terms:

```
min Σ_i ‖ D̂(t_i) − [ b + m·t_i + Σ_k A_k·sin(2π θ_i / P_k + ψ_k) ] ‖²
```

- `b` — offset; `m·t_i` — an **independent linear-in-time** drift term (linearly independent of the
  angle-periodic sinusoids; reported, excluded from the model); `A_k, P_k, ψ_k` — components.
- **Joint least squares** (all terms simultaneously), not sequential per-peak fits, because the
  harmonics are non-orthogonal over a finite window (the CP1 "joint harmonic fit").
- Periods `P_k` come from §6 discovery; they may be refined in the joint fit or held at the discovered
  values (a fixed-grid joint fit is the default; per-period refinement is optional).
- Amplitudes are reported in **arcsec** (`×3600` from degrees), periods in axis degrees, phases in
  radians. At most 8 components, ranked by significance.

**Phase binning is optional** — a diagnostic fold for visualization and quality inspection, never a
mandatory step in the fitting chain.

### 7.2 Data-quality gates

Observations are excluded (not down-weighted) when any of: slew/finite positioning, loss of maintained
tracking, `position_uncertain`, manual motion (dithering), a guide-rate change, a configuration
transition, or an ambiguous ACK. Identifiable dithering bursts are masked (CP1 §4.6). Gaps are "no
evidence" (§3.3).

### 7.3 Learning speed (phase recovery)

For a known period/amplitude, the time to lock phase is quantified by fitting phase on sliding
observation windows (1/2/3/5/10 min) against the full-session phase — a **phase-recovery curve**, not
a single number (CP1 §8.6). This is distinct from model discovery (§8).

### 7.4 Confidence

Per component: **SNR** (amplitude / residual RMS), **independent cycles observed** (`T·ω/P_k`), and
**parameter uncertainty** (least-squares residual RMS / covariance). Per model: combined confidence and
cross-session repeatability (§7.5). Confidence gates *trust and activation* (later), never the design.

### 7.5 Cross-session repeatability

Fit on one session, evaluate on a held-out session; report in-fit vs out-of-fit residual RMS and
amplitude/phase agreement. Repeatability is a prerequisite for *trusting and automatically activating*
a model (CP1 §10) — reported explicitly, not assumed.

---

## 8. Model discovery vs phase recovery

Two distinct operations, run at different times and scales:

1. **Model discovery** — the §6–§7 pipeline on a long observation span; it estimates periods,
   amplitudes **and** phases together, and their confidence. Slow, data-hungry.
2. **Phase recovery** — for an **existing** model, hold the periods and amplitudes **fixed** and
   estimate only the phases `ψ_k` from a **short current prefix** of observations. Few parameters,
   fast.

**Phase is not durable.** Absolute harmonic phase does **not** survive HOME, reboot, a slew, or a
meridian flip (the mechanical-angle → physical mapping shifts; CP0 §10.3). The model persists periods
and amplitudes with a *reference* phase, but a recovered phase is re-estimated from a current prefix
before use, and validated against a **later, independent** window — never trusted from history alone.

---

## 9. Bootstrap and validation (principle 6)

**Bootstrap (no prior model).** Accumulate observations (§3) and, once enough independent cycles are
observed, run §6–§7 to produce the first model. Historical observations may also be replayed from the
audit event log (§13) — best-effort, optional.

**Validate (prior model exists).** A persisted model is **not** reactivated on load. New observations
are folded against the model's prediction:

- Recover phase from a short current prefix (§8), then compare the model's predicted contribution to
  the observed residual over a later, independent window.
- A model that explains the demand leaves a flat, low-amplitude residual; agreement within tolerance is
  the objective gate (§11).
- **Historical recovery ≠ automatic activation** (CP0 §10.4): agreement is a precondition for a future
  activation decision, never activation itself.

---

## 10. Staged learning (principle 7)

The CP0 three-stage sequence is preserved; only **Stage 1** is in scope:

1. **Learn (PEC disabled)** — in scope. Estimate `D̂(θ)` from raw correction demand with no PEC
   self-interference, no deconvolution, no constant-PHD2-gain assumption.
2. **Monitor (PEC active, no adaptation)** — deferred.
3. **Adapt (residual-aware, only after validation)** — deferred (CP0 §9.3).

Observations are collected only while PEC is inactive; any `pec_active=1` window is excluded.

---

## 11. Objective validation criteria (principle 8)

Validation is **held-out**, not in-fit:

1. **Held-out cycles.** Split by cycle; fit on training cycles, evaluate on held-out cycles. Criterion:
   the model reduces the **detrended** held-out residual RMS by a stated fraction (e.g. ≥ 30%) and the
   held-out phase/amplitude agree within stated tolerances.
2. **Held-out sessions.** Fit on session `N`, evaluate on session `N+1` (when data exists). Criterion:
   period/amplitude/phase reproduce within tolerance; report out-of-session residual RMS and the
   fractional reduction vs uncorrected.
3. **GuideLog cross-check.** The reconstructed model's periods and sign/scale agree with the
   residual-aware reference `e − C` (or `e` over unguided GA) after the §4 calibration; a systematic
   offset is a finding, not a pass. **This is not an independent validation of the pulse-execution
   estimate**: comparing `−C` against `e − C` only quantifies the command-only approximation error
   (how much the residual `e` contributes), not whether `C` was estimated correctly. Pulse-execution
   accuracy is validated separately against an independent correction record (the GuideLog's own
   correction columns, or STATE telemetry) and is never conflated with model accuracy.
4. **Explicit insufficient-evidence outcome.** Per component, if cycle count, SNR, or repeatability is
   below its stated floor, record **insufficient evidence** — never force a model.

The CP1 retrospective anchor (detrended RA RMS `16.6 → 3.6 ″` West / `18.6 → 5.2 ″` East, in-sample) is
a feasibility signal, not a predictive claim; the objective gain is the held-out residual reduction.

---

## 12. Model representation and persistence

The learned model mirrors the MOUNT v7 `PEC_CONFIG` shape (CP2.2): `gain`, `count`, and up to 8
`(A_k, P_k, ψ_k)` triplets in angular units. **Only the accepted model** (§0.2) is persisted in
**gateway durable config**
(`config.json`, keyed by the handshake `device_id`, the STOW01/`dual_scope` pattern — CP0 §11), never
in the disposable audit database. Persisted alongside: fit metadata (session, cycle count, SNR,
uncertainty, repeatability) and a version, so a loaded model carries its confidence.

The **observation fold is transient** (in-memory, session-scoped). The durable artifact is the model +
its confidence. **A missing or corrupt audit database must not invalidate a persisted model**: the
config-file model is authoritative and independent of the audit log.

---

## 13. Architecture (supervised capture + optional replay)

A new `internal/pec` package owns learning, kept device-agnostic. The supervised lifecycle (§0) gates
when observations are captured; capture is not always-on. Two observation sources:

- **In-process capture (event-driven, gated).** Only during a **Learning** state (§0.1) does the
  existing `Mount.PulseGuide` path (which already holds the pre-pulse STATE `ra_deg` and the signed
  `velocity_dps`/`duration_ms`) notify an accumulator for RA pulses. O(1) append, non-blocking, never
  contends with `opMu` or the serial link (PERF01). Pause/Resume opens a gap in the fold without
  bridging it.
- **Optional read-only audit-event replay (historical bootstrap).** A best-effort, read-only pass over
  the audit log reconstructs historical `(θ_i, δ_i)` observations for bootstrap. It is optional; the
  audit DB is disposable, and its absence degrades bootstrap only, never the persisted model.

Proposed components: `Observation`, `Accumulator` (ordered list + cumulative `C(t)`), `Fitter` (§7),
`Model`/`Confidence`, `Validator` (§11). The learner is additive and does not change pulse admission,
the audit trail, or the Alpaca/UI contract.

---

## 14. First implementation checkpoint — isolated offline prototype

**Status:** CP4.1 authorized (2026-12-26). The prototype lives in `tools/pec_prototype/`, with
owner-executable analysis and validation commands in its `README.md` (the assistant does not execute
them).

Before any gateway integration, the first step is an **isolated offline prototype** (read-only
analysis, no gateway code path) that uses the available PHD2 logs — and, if the owner elects,
owner-extracted audit data — to quantify the reconstruction feasibility:

- **Command-only reconstruction accuracy** — how well `D̂ = −C` matches the GuideLog `D` (or unguided-GA
  `e`).
- **Period and amplitude recovery error** — discovered vs known/independent periods and amplitudes.
- **Phase recovery time** — the §7.3 curve, from real data.
- **Held-out predictive performance** — the §11 criteria on the available sessions.
- **Insufficient-evidence conditions** — the specific gaps that prevent reconstruction where they do.

The prototype **does not** integrate into `Mount.PulseGuide`, persist models, or activate PEC. It
validates reconstruction feasibility as the gate to any subsequent integration checkpoint. This keeps
CP4.0 KISS/YAGNI: the expensive machinery (capture, persistence, activation) is built only after the
cheap offline prototype demonstrates the reconstruction works.

---

## 15. Non-goals and deferred

- **No continuous, automatic learning** — learning is supervised and operator-controlled (§0).
- **No production implementation**, no `Mount.PulseGuide` integration, no model persistence, no
  activation — until reconstruction feasibility is validated (§14).
- **No residual-aware adaptation** (Stages 2/3, §10).
- **No UI, no firmware, no protocol change, no Alpaca surface.**
- **No DEC PEC**, no non-sidereal/non-tracking modes (CP0 initial scope).
- **No constant-PHD2-gain deconvolution** (unjustified by evidence, CP0 §9.3).

---

## 16. Open decisions for the owner

- **O-CP4-1 — Capture point** — in-process notification from `Mount.PulseGuide` (proposed) plus
  optional audit replay (§13).
- **O-CP4-2 — Joint-fit form** — fixed-grid periods vs per-period refinement; independent peaks vs a
  constrained integer-harmonic joint fit.
- **O-CP4-3 — Significance criterion** and the **span-restricted search range** (§6).
- **O-CP4-4 — Gain selection** — fixed partial gain vs confidence-scaled gain (CP1 §7.3).
- **O-CP4-5 — Minimum-evidence floor** (cycles, SNR) to declare a component learned.
- **O-CP4-6 — Calibration procedure** — sign, scale, pixel scale, and `cos(dec)` projection (§4).
- **O-CP4-7 — Phase-recovery prefix length** (§8).
- **O-CP4-8 — Training-session boundary** — how Pause/Resume is triggered (manual operator only, or
  assisted by automatic quality detection); deferred with the UI controls.

---

## 17. Authorization status

- **Owner decision (2026-12-26):** PEC learning is **supervised and operator-controlled** (§0); no
  continuous automatic learning.
- **Accepted:** CP4.0-R01, subject to the §3.3/§7.1/§11.3 mathematical clarifications (fit `D̂(t_i)`,
  independent linear-in-time drift, guided `e ≈ 0` ≠ zero disturbance, `−C`-vs-`e−C` is not pulse-
  execution validation).
- **Authorized now:** CP4.1 — the isolated offline prototype (§14), validating disturbance
  reconstruction, mathematical fitting and phase recovery. Its analysis and validation commands are
  provided for **owner** execution; the assistant does not execute them.
- **Deferred:** UI controls, production event integration, model persistence and activation — to
  subsequent checkpoints.
- **Not authorized:** production code, gateway integration, automatic activation, UI, firmware,
  protocol, database-schema, config-file, build, test, SQL, Git or hardware changes; the assistant
  executes no build/test/SQL/Git/hardware.
- **Next action:** owner executes the CP4.1 prototype commands against the available PHD2 logs and
  returns the results for review. PEC01 remains a proposed identifier until formally registered.
