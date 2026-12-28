# PEC01-CP4.2.4b — Single-action session authorization + automatic flip recovery (design + implementation)

**Status:** CP4.2.4b — **implemented**, pending independent source review and owner validation.
**Initiative:** PEC01.
**Owner of this work:** `mount_panel` (gateway).
**Date:** 2026-12-28.

**Resolved design decisions:**

- **Any normally admitted GoTo/slew suspends PEC while preserving session authorization**, whether or
  not the pier side changes.
- **A bounded rolling recovery window** is used; insufficient evidence alone is **never** a fault.

---

## 1. Objective and scope

Replace the CP4.2.3b two-step activation (Start Recovery → Enable) with a **single operator
`Enable`** that authorizes PEC for the **entire observing session**. The gateway then automatically
recovers phase, validates the selected gain, activates, and — after an unattended **meridian flip**
or an ordinary tracking pause — withdraws, re-selects the current pier side's accepted model,
re-recovers and re-activates, all without a second operator action.

The central change is to **separate session authorization from firmware compensation state**: the
operator authorizes *once* (Enable); the gateway owns the compensation lifecycle (recover → activate
→ suspend on a slew/pause → recover → activate), driven by a gateway-owned background supervisor
independent of UI polling.

No firmware, protocol, database or mathematical-algorithm change. Supervised learning remains
separate and never consumes compensated observations.

---

## 2. Existing runtime recap (CP4.2.3b)

The current activation state machine (`internal/mount/pec_activate.go`) is
`disabled → recovering → validated → active → withdrawing / faulted`:

- `StartPecRecovery` binds the connection/boot/device/pier, selects the accepted model, and begins
  collecting fresh RA observations.
- The supervisor completes recovery (`RecoverPhase`) into `validated`; the operator then explicitly
  `EnablePec` (`PEC_CONFIG` + `PEC_ENABLE 1` + STATE confirmation) into `active`.
- `DisablePec` / the circuit breaker / `invalidatePecPhase` issue `PEC_ENABLE 0` and return to
  `disabled`. Every slew, STOP, HOME, manual move, tracking change and policy change invalidates the
  phase (the phase is not durable).

Preserved primitives (requirement 7): `opMu` serialization of every firmware round-trip; the
`pecRunSeq` monotonic runtime generation; fresh (never cached) STATE reads for activation/withdrawal
confirmation; the bounded unresolved-withdrawal retry under the supervisor.

The deficiency: a flip drops the runtime to `disabled` and the operator must manually
Start-Recovery + Enable again; "authorization" is not separated from "currently compensating".

---

## 3. Core design — session authorization vs firmware compensation

Two orthogonal pieces of runtime state replace the single `state`:

- **`authorized bool`** — the operator's session-level intent. Set by `Enable`, cleared by `Disable`,
  a fault, STOP/HOME/manual movement, tracking-rate/policy change, model replacement, a
  circuit-breaker trip, unexpected firmware deactivation, a communication fault, or application
  restart. Never persisted; never re-armed automatically.
- **`state pecActState`** — what the gateway is currently doing to the firmware: `idle`,
  `recovering`, `active`, `suspended`, `withdrawing`, `faulted`.

`recovering`, `active` and `suspended` are **authorized**; `idle`, `withdrawing` and `faulted` are
**unauthorized** (withdrawing is a transient bridge to a confirmed safe state). The observed
firmware `pec_active` stays a separate field (`firmwareActive *bool`): `nil` = unknown, `true/false`
= confirmed from a fresh STATE — **unknown is never represented as confirmed inactive**.

| State | authorized | compensating | meaning |
|---|---|---|---|
| `idle` | no | no | no session authorization |
| `recovering` | yes | no | collecting fresh observations (initial or post-motion); will auto-activate |
| `active` | yes | yes | firmware compensating |
| `suspended` | yes | no | withdrawn for a recoverable reason (slew/pause); awaiting eligibility to re-recover |
| `withdrawing` | no | unknown | `PEC_ENABLE 0` in flight, unresolved; retried |
| `faulted` | no | unknown | a command failed; no auto-rearm; only explicit Disable leaves |

---

## 4. State machine and transition table

```
                 Enable (early authorization)
   idle ─────────────────────────────────────────────▶ recovering
                                                         │  RecoverPhase sufficient + eligible (auto)
                                                         ▼
                                                      active
   active ── slew / tracking-pause ──▶ suspended ── eligible ──▶ recovering ──▶ active
   active / recovering / suspended ── STOP · HOME · manual · rate · policy ──▶ idle (withdrawing)
   active ── breaker · deactivation · comm fault · Disable ──▶ idle (withdrawing)
   any active/recovering/suspended ── command failure ──▶ faulted
```

| From | Event | To | Gateway action (all under `opMu`; fresh STATE; generation re-checked) |
|---|---|---|---|
| idle | **Enable** | recovering | early admission (§5); bind device/boot; clear recovery/phase; `pecRunSeq++` |
| idle | Enable refused | idle | disconnected / no identity / error state / power lost / no model for the **device** |
| recovering | `RecoverPhase` sufficient + eligible | active | re-check identity/gen/pier/model/gain/eligibility; `PEC_CONFIG` + `PEC_ENABLE 1` + STATE confirm |
| recovering | `RecoverPhase` insufficient | recovering | keep waiting (rolling window); never activate |
| recovering | no model for current side | recovering | remain uncompensated; expose "no accepted model for side X" |
| active | **slew (flip or same-pier)** | suspended | best-effort `PEC_ENABLE 0` **before** the slew; clear phase+obs; `pecRunSeq++` |
| active | **ordinary tracking pause** (`SetTracking(false)`) | suspended | best-effort `PEC_ENABLE 0`; clear phase+obs |
| recovering | **slew** | suspended | clear partial recovery; wait for the slew to complete |
| suspended | **slew** | suspended | clear any phase/obs; remain suspended |
| suspended | eligible (not slewing, maintained fine sidereal tracking, valid ref, power, model for side) | recovering | select current-side model; begin collecting |
| active/recovering/suspended | **STOP / HOME / manual** | idle (via withdrawing) | movement issued **first**; withdraw best-effort after |
| active/recovering/suspended | **tracking-rate / policy change** | idle (via withdrawing) | revocation event |
| active/recovering/suspended | **Disable** | idle (via withdrawing if active) | revoke; PEC_ENABLE 0 + confirm |
| active | breaker / deactivation / comm fault | idle (via withdrawing) | revoke; expose reason |
| recovering/suspended | breaker / deactivation / comm fault | idle | revoke (no firmware command needed) |
| recovering/active/suspended | gain set to 0 | idle | zero gain is explicit "disabled" |
| withdrawing | fresh STATE confirms inactive | idle | established safe state; `firmwareActive=false` |
| withdrawing | unresolved | withdrawing | bounded retry |
| faulted | explicit **Disable** | idle | only operator action leaves faulted |

---

## 5. Single `Enable` (early authorization)

`EnablePec` replaces `StartPecRecovery` + `EnablePec`, and authorizes **before** tracking/guiding is
established. Early admission requires only:

1. a connection and a known handshake device identity;
2. basic safety: the mount is **not** in `error` state and has power;
3. an **accepted model exists for the device** (any pier side).

If these fail, `Enable` refuses with the reason. On success: `authorized = true`, `state =
recovering`, bind device/boot, clear recovery/phase, `pecRunSeq++`. The full eligibility for
**compensation** (§7) is checked only at activation, never at Enable. A temporary waiting condition
(not yet maintained Fine sidereal tracking, no fresh guiding observations, the current side has no
model yet) keeps the runtime in `recovering` with the reason exposed — it is not a safety failure.
A safety failure (error state, power loss, disconnect) revokes authorization.

---

## 6. Motion lifecycle

**Investigated N.I.N.A./Alpaca lifecycle.** N.I.N.A. drives slews via ASCOM `ITelescopeV4`
`SlewToCoordinatesAsync` / `SlewToAsync` (gateway `internal/mount/slew.go` → `slewToLocked`) and
tracking via `Tracking = false/true` (`SetTracking` → `TrackingStop` / `Tracking`). There is **no
dedicated meridian-flip command** and no N.I.N.A.-specific command to detect: a flip is an ordinary
slew whose destination crosses the meridian, so the German mount's DEC axis passes over the pole and
`sideOfPier` (from `STATE.DecDeg`) changes sign. The slew is asynchronous (`SLEW_AND_TRACK` returns
immediately; the firmware finishes the slew and, for `SLEW_AND_TRACK`, resumes maintained tracking),
after which PHD2 resumes guiding and fresh RA PulseGuide observations flow.

**Slew handling in every state.** `slewToLocked` runs under `opMu`:

- **active** → before the slew, best-effort `PEC_ENABLE 0` (§6.1); then `suspendPec("slew")` (clear
  phase + observations, `pecRunSeq++`).
- **recovering** / **suspended** → `suspendPec("slew")` (clear any partial phase/observations);
  remain suspended.
- **rejected / failed / aborted slew** — a rejected GOTO issues no command and leaves the runtime
  untouched; a command error follows the existing `onSessionError` path (disconnect → revoke). An
  aborted slew (STOP during the slew) reaches `Stop()` → revoke. There is **no** automatic rearming
  after any safety fault.

**Asynchronous slew completion.** The supervisor never resumes from a stale pre-slew snapshot: it
reads a **fresh STATE** and re-enters `recovering` only when `slewingState(s) == false` and
`trackingState(s) == true` (maintained tracking restored), using the authoritative `sideOfPier(s,
meridianFlip)` for the current side. The runtime generation (`pecRunSeq`) is re-checked against the
generation captured at suspension, so a result computed for a superseded suspension is discarded.

**6.1 Withdraw before an ordinary slew.** The gateway issues `PEC_ENABLE 0` and confirms through a
fresh STATE before the movement. If the withdrawal cannot be confirmed (a lost ACK or an unreadable
STATE), the gateway **proceeds with the slew anyway**, relying on the existing firmware motion
admission — a `SLEW_AND_TRACK`/`SLEW_TO` admission terminates the current motion including the PEC
velocity overlay — and sets `firmwareActive = nil` (unknown). Unknown firmware compensation is
**never** reported as confirmed inactive; the supervisor reconciles it from the next fresh STATE.

**Tracking pause vs safety.** `SetTracking(false)` (an ordinary pre-slew tracking-off) **suspends**
PEC; `Stop()` (emergency), `HOME`, manual axis motion, tracking-rate change and tracking-policy
change **revoke** authorization. Tracking-rate/policy changes remain invalidation events (revoke).

---

## 7. Eligibility and activation

The full eligibility from `pecEligibilityLocked` (CP4.2.3b) is re-checked **at every automatic
activation attempt**, not at Enable: connection, identity, **accepted model for the current pier
side**, not in error state, power, valid reference, maintained tracking, `ActiveConfig == "fine"` and
`SelectedPolicy == "fine"`, sidereal, not slewing, no in-progress guide pulse. Compensation is never
applied until all of these pass.

---

## 8. Circuit breaker and safety precedence

The circuit breaker, silence detection and effort math (`pecTripReasonLocked` and its thresholds) are
**preserved**. A trip, unexpected firmware deactivation, a communication fault, explicit Disable or
application restart **revokes** authorization (→ `idle` via `withdrawing`), with **no automatic
rearming**.

**Safety precedence (STOP/HOME/manual).** `Stop()`, `HOME` and manual `MoveAxis` issue their motion
command **immediately and never wait for PEC withdrawal or confirmation** — the firmware's safety
authority is preserved and PEC must not obstruct emergency operations. The PEC withdrawal is issued
best-effort **after** the motion command, and any unconfirmed outcome is marked `firmwareActive =
nil`, never "confirmed inactive". The existing `stopEpoch` and `pecRunSeq` semantics are unchanged.

---

## 9. Bounded rolling recovery window

The recovery buffer is a **bounded rolling window** (`pecMaxRecoveryObs`), always ordered and
continuous. Two counters replace the current `lastRecoveryLen` (which relied on a monotonically
growing length and breaks once the window is full):

- `recoveryCount uint64` — total observations appended since the current recovery span began,
  monotonic, reset on every suspension/revocation.
- `lastRecoveryCount uint64` — the `recoveryCount` at the last `RecoverPhase` attempt.

The supervisor attempts `RecoverPhase` only when `recoveryCount > lastRecoveryCount` **and**
`len(recovery) ≥ pecRecoveryMinObs` — i.e. a bounded number of attempts, each **triggered by new
evidence**, never repeated identical numerical fits over an unchanged buffer. When the window is
full, appending a new observation drops the oldest, so the window length stays bounded while new
evidence still triggers a fresh attempt. Phase and observations are **discarded** across any motion
or tracking discontinuity (slew, pause, STOP, manual, rate/policy change): the buffer, `result`,
`recoveryCount` and `lastRecoveryCount` are all cleared on suspension/revocation.

Insufficient evidence (`RecoverPhase` not sufficient — e.g. ambiguous phase, insufficient coverage,
no held-out improvement) **waits** and never faults. Provenance (device/boot/pier mismatch),
consistency (invalid model) and numerical failures are handled separately: they revoke/fault, not
wait. A communication failure is a safety failure (revoke), never "insufficient evidence".

---

## 10. Learning separation

Supervised learning and authorized PEC are **mutually exclusive**:

- `StartPecLearning` refuses while PEC is authorized (`authorized` true) or the compensation state is
  unresolved (`withdrawing`/`faulted`), and vice versa.
- `EnablePec` refuses while a supervised capture is in progress (`learning` or `paused`); a `stopped`
  capture (finished, awaiting evaluation) does not block Enable.
- `pecFeedRuntime` never feeds the recovery buffer a compensated observation, and `pecCompensating`
  still gates the supervised capture (`pecObserve`), as today.

---

## 11. Concurrency and UI

- Preserve `opMu` serialization and the `pecRunSeq` generation; every activation re-checks
  authorization, generation, device, boot, current pier side, model, gain and full eligibility under
  `opMu` immediately before `PEC_CONFIG`/`PEC_ENABLE`.
- Activation and withdrawal confirmation always use a fresh STATE read; an unresolved withdrawal is
  retried at a bounded interval; a stale outcome is never applied to a newer generation.
- The UI distinguishes three things: **session authorization** (authorized vs idle), the
  **suspension/recovery** sub-state (recovering / suspended / active), and the **actual firmware
  status** (`firmware_active`: active / inactive / unknown). `Disable` stays available whenever
  authorized, including while recovering or suspended (it revokes and, if the firmware may still be
  compensating, withdraws).

---

## 12. UI scope

Only the change required for one Enable/Disable workflow and its runtime status: remove the **Start
Recovery** button and the **validated** wait-for-Enable state; **Enable** becomes the single
authorization action and **Disable** the revocation; the status line shows the state, `firmware_active`,
phase confidence, predicted improvement, recovery observation count/span, gain and the reason
(including "waiting for tracking/observations", "no accepted model for this pier side", and the
withdrawal reason). The Learned Model section is unchanged. No gain persistence (CP4.2.4c), no broader
UI work (CP4.2.4d).

---

## 13. Affected files

- `internal/mount/pec_activate.go` — runtime struct (`authorized`, `recoveryCount`/`lastRecoveryCount`,
  new states), `EnablePec` (early authorization), `DisablePec`, the supervisor per-state work, the
  auto-activation path, `suspendPec`/`revokePec` and withdraw-before-movement. `StartPecRecovery` is
  removed.
- `internal/mount/slew.go` — withdraw-before-movement and `suspendPec` (slew).
- `internal/mount/tracking.go` — `suspendPec` on `SetTracking(false)`; revoke on rate change.
- `internal/mount/stop.go` / `park.go` / `move_axis.go` / `policy.go` — revoke (safety) ordering
  (motion first, withdraw after).
- `internal/mount/pec_model.go` — `AcceptPec`/model replacement revokes an authorized runtime.
- `internal/mount/mount.go` — `pecRT` gains `authorized`; disconnect/restart revokes (existing
  `markPecDisabledLocked` path).
- `internal/mount/pec.go` — `StartPecLearning` mutual exclusion with the authorized runtime.
- `internal/ui/app.go` — remove `StartPecRecovery`; adjust `PecRuntime` view.
- `frontend/src/tabs/pec.html` + `pec.js` — single Enable/Disable; runtime status for the new states.
- No firmware, `mountproto`, `database`, `pec` (algorithm) or `pecstore` change.

---

## 14. Out of scope

- Gain persistence (CP4.2.4c) and broader UI improvements (CP4.2.4d).
- Automatic PEC authorization on application startup.
- Firmware, protocol or database changes.
- Mathematical algorithm changes (`Fit`/`RecoverPhase` are untouched).
- Regeneration of the owner's `config.json`.

---

## 15. Test strategy

- `internal/mount/pec_activate_test.go` — the eight required scenarios, each against a scripted
  protocol and fresh STATE:
  1. **normal same-pier slew** — active → suspended → recovering → active on the same side;
  2. **unattended meridian flip** — suspended, new `DecDeg` sign, re-select the new side's model,
     never reuse old-side phase/observations;
  3. **tracking pause** — `SetTracking(false)` suspends, tracking resume auto-recovers;
  4. **Disable during recovery** — revokes without a firmware command;
  5. **STOP with failed PEC communication** — STOP issued first, withdrawal unconfirmed →
     `firmwareActive=nil`, then reconciled;
  6. **missing opposite-side model** — remains uncompensated, exposes the reason, never uses the
     opposite model;
  7. **full rolling buffer** — bounded length, new evidence still triggers a fresh `RecoverPhase`;
  8. early authorization, insufficient-evidence-waits, breaker/deactivation/comm-fault/restart
     revocation, and withdraw-before-movement ordering.
- `internal/ui`/frontend `node --test` — the single Enable/Disable wiring and the three-way status.
- Hardware-free `go build ./...`, `go vet ./...`, `go test ./...`, `go test -race ./...`; accessory
  and existing PEC regression suites unchanged.

---

## 16. Resolved lifecycle details (implementation)

- **Asynchronous slew completion (D33).** A slew suspends with the admitted operation's `operation_id`
  captured from a fresh STATE, and an explicit `awaitingSlew` marker distinguishes it from an ordinary
  tracking-pause suspension (a missing/zero slew `operation_id` is never interpreted as a pause). The
  supervisor re-enters recovery only when a fresh STATE **matches the admitted `operation_id`**, reports
  `positioning_completed`, and shows a non-abnormal `termination_reason`, with maintained tracking; it
  revokes on `stopped`/`limit`/`fault` or a boot change, and never treats a superseded or missing
  operation identity as a completion. The firmware contract is asymmetric: a clean **SLEW_AND_TRACK**
  publishes `positioning_completed` with `termination_reason` still **NONE** (tracking established),
  while a clean **SLEW_TO** publishes `positioning_completed` with **COMPLETED** (at REST). A
  `SLEW_TO` followed by `TRACKING` is verified against the **pre-TRACKING** STATE (before TRACKING
  replaces the principal operation identity), via `resumePecFromTrackingLocked`; a short `SLEW_AND_TRACK`
  that finishes before a tick is handled because `positioning_completed` persists until the next
  principal movement.
- **Safety supervision.** A single `reconcileAuthorized` supervises authorized-but-not-active
  (recovering/suspended) runtimes — including a model-bound recovery and an ordinary tracking pause — for
  communication failure, reboot, ERROR state, power loss and unexpected firmware PEC activation,
  revoking authorization; temporary lack of tracking, a missing pier-side model and insufficient
  observations remain recoverable. It reuses the existing opMu/fresh-STATE mechanism (no new task) and
  re-checks the runtime generation before side effects.
- **Safety-revocation paths.** `Stop`, `FindHome`, `Park`, `GoToStow`, `MoveAxis`, `SetTrackingRate`,
  `SelectPolicy` and — newly — `AbortSlew`/`abortPreservingTracking` (which previously issued the
  firmware `Stop` directly) and `GoToStow`/`Park` (which previously issued no PEC invalidation) all
  revoke authorization. STOP/HOME/manual issue their motion first and never wait for PEC withdrawal;
  the withdrawal is best-effort after, and any unconfirmed outcome is `firmware_active` unknown (never
  "confirmed inactive"). An ordinary slew withdraws best-effort **before** the movement, relying on the
  firmware motion admission when unconfirmed. **STOP precedence:** `Stop` clears authorization and
  invalidates the recovery generation **before** the STOP (no PEC communication), so revocation survives
  even a failed STOP, and the original STOP result is preserved; the firmware withdrawal runs after.
- **Confirmed-inactive prerequisite.** Authorization/state never prove firmware inactivity. `Disable`,
  `revokePec`, model replacement and `SetPecGain(0)` never assume recovering/suspended implies the
  firmware is inactive: they read a fresh STATE and mark disabled only on a confirmed
  `pec_active == false`; a confirmed-active or unreadable STATE keeps the withdrawal unresolved
  (withdrawing) for reconciliation — a communication failure revokes authorization and preserves the
  unresolved withdrawal, never a confirmed-idle transition. A repeated `Enable` is idempotent and never
  overwrites an existing authorized runtime. The recovery buffer and the supervised capture are fed only
  uncompensated observations; automatic activation starts from a fresh, confirmed-inactive eligibility
  read.
- **Rolling window.** `recoveryCount`/`lastRecoveryCount` replace `lastRecoveryLen`; a full window drops
  the oldest observations while the monotonic count still triggers a fresh `RecoverPhase` on new
  evidence. Phase and observations are cleared across every motion/tracking discontinuity.
- **Learning separation.** `StartPecLearning` refuses while authorization is held or the compensation
  state is unresolved; `Enable` refuses while a capture is `learning`/`paused` (a `stopped` capture does
  not block it). Compensated observations never feed either path.
- **Concurrency.** Numerical recovery (`RecoverPhase`) runs outside `opMu`/`mu`; the supervisor's I/O
  and retries are bounded; authorization, `pecRunSeq`, device, boot, current pier, model, gain and full
  eligibility are re-checked under `opMu` immediately before activation or before publishing a result;
  cancellation and withdrawal semantics are preserved.

---

## 17. Authorization status

- **Authorized now:** implementation delivered for independent source review and owner validation.
- **Not authorized:** firmware, protocol, database, gain-persistence or unrelated-UI changes; no
  build/test/Git/hardware execution by the author.
- **Next action:** independent source review, then owner validation of CP4.2.4b.
