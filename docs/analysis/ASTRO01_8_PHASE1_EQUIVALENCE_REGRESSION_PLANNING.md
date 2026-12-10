# ASTRO01.8 — Phase 1: Equivalence, Safety and Regression Planning

**Status:** preparatory analysis — NOT implemented, NOT validated, NOT accepted.
**Type:** planning / coverage-gap inventory for the ASTRO01.8 equivalence, safety and
regression campaign. No ASTRO01.8 stage has been executed.
**Reference date:** 2026-12-10.
**Repositories:** `~/Dev/mount_firmware` (read-only during this task) and
`~/Dev/mount_panel` (only test-only corrections + validation executed).

> This document records proposed validation as *proposed* validation; it does not mark ASTRO01.8
> or any validation stage as accepted or closed. **ASTRO01.7.7 is formally owner-accepted and
> closed** (audit K.3.164); **ASTRO01.8 is the active checkpoint** (Phase 2 regression
> consolidation). Software acceptance does not imply physical certification: Stage A/B/C/D remain
> pending, and physical validation is not complete merely because it is scheduled.

---

## 1. Current validation baseline

### 1.1 The consolidated architecture (implemented, on the coordinated branch)

- **Three physical profiles** compiled from one firmware: **H300** (German equatorial,
  300:1, 0.9° motor, `device_id="H300"`), **BFT** (equatorial fork, 500:1, 0.9° motor,
  `device_id="bft"`), **Monturita** (German equatorial, 4:1, 1.8° motor,
  `device_id="monturita"`). Per-profile reference values are the *implementation*, not a
  mechanical-safety certification (`PRODUCT_AND_ARCHITECTURE.md` §3).
- **Mechanical ownership in firmware C.** The firmware is the authority over commanded
  position, motion state, limits, errors, STEP generation and mechanical admission
  (ARCH-001, D07). Its `main/` modules are: `usb_cdc`, `proto`, `mount`, `runtime`, `motors`,
  `tmc`, `motion`, `geometry`, `profiles`, `led`, `buzzer`, `utils`.
- **Astronomical ownership in gateway Go.** Site, time, sidereal time, equatorial↔mechanical
  conversion, GOTO planning, pier-side, tracking rates and guide directions are gateway-owned
  (D06/D07/D08/D34, AST-000). The obsolete firmware C astronomy (`main/mount`, `main/geometry`,
  `slew_ramp`, `proto_query`) was removed in CLEAN-CP1.1.
- **REF02 GPTimer STEP execution.** Shared GPTimer (80 kHz, 25 µs emission tick), dynamic
  microstepping via `CHOPCONF.MRES`, Q28.36 finite-difference trajectory generator
  (`GEN-001`…`GEN-004`, `MRES-001`…`MRES-006`).
- **Canonical executed-position accounting.** Signed canonical position per axis
  (`AXIS_CANONICAL_MICROSTEPS` = 256 units/step), STEP-accounted only, no MSCNT compensation
  (MOT-001, SAFE-002, MRES-006).
- **MOUNT v5 wire protocol** (`proto = 5`). 17-command catalog (id 7 retired), 16-field CAPS,
  18-field STATE, 5-field CONFIG_GET, result codes `0/1/2/3/4/10/11/12/13`
  (`specifications/PROTO01_SPECIFICATION.md`).
- **Firmware-owned static effective manual capability.** CAPS field 15 `max_manual_dps` =
  `min(max_manual_dps, max_continuous_dps, pulse-budget ceiling at the continuous MRES)`,
  computed by `motors_effective_manual_dps()` and consumed verbatim by the gateway (K.3.163).
- **NRM logical Alpaca identities.** Telescope `NRM - MOUNT` / `nrm-telescope-001`;
  accessories `NRM - EAF` (`nrm-eaf-focuser-001`), `NRM - FAN` (`nrm-eaf-switch-001`),
  `NRM - AMB` (`nrm-eaf-observingconditions-001`) (K.3.162). Independent of physical profile.
- **H300 persistence namespace `lim_H300`.** Operational limits persist under a per-profile NVS
  namespace (`lim_<profile_id>`); legacy `"mount"`-namespace limits are NOT auto-applied
  (CFG-002).
- **Current SQLite schema.** `events` audit log `schemaVersion = 3`, with the retained
  (never-written) `max_expected_dps` column so the MOUNT v4→v5 migration does not drop audit
  history (`internal/events/schema.go`).
- **Wails capabilities and controls.** The desktop UI drives `mount`/`eaf`/`fan`/`amb` through
  Wails bindings; the CP3-R01 frontend generation correction and the empty-speed-ladder handling
  are preserved. Obsolete controls (manual date/time update button, ignored positioning-speed
  params) were removed in CLEAN-CP3.

### 1.2 Evidence tiers — what each piece of behaviour is actually backed by

| Tier | Meaning | What falls here |
|---|---|---|
| **Independently reviewed** | Static review by a party other than the implementer | CLEAN-CP5/CP5.1/CP5.2/CP5.3 (K.3.161–K.3.163, incl. R01–R04 and follow-ups) |
| **Agent-validated (this task)** | Executed by the agent, hardware-free | The four `manual_capability_test.go` corrections + `go build/vet/test/race/vet-integration` (see §10–§11) |
| **Owner-validated** | Executed and reported by the owner | MOUNT v4 CP1–CP6, GO-CP1–GO-CP5, CLEAN-CP0…CP4 acceptance, firmware CDC/Alpaca passes (audit K.3.141–K.3.152) |
| **Hardware-validated** | CDC against a live mount (functional, not physical position) | Firmware CDC suites on H300/BFT/Monturita; Alpaca H300/BFT; Go CDC communication |
| **Physically validated** | Mechanical/astronomical truth under real load | **Not yet established** — REF02 integral, MA04 drift, MA05 under-load, Monturita Alpaca |

**A green Host test does not establish physical equivalence** (QA-001, WORKFLOW §12). Passing a
Host or CDC test establishes that the *code* meets the model/oracle, not that the mount moves the
rotor correctly under load.

---

## 2. Equivalence reference assessment

### 2.1 Available historical references

| Reference | Nature | Availability / fitness |
|---|---|---|
| **BASE01** | Pre-REF01 reproducible reference | Preserved as a historical marker; **not physically certified** — cannot serve as a physical oracle |
| **REF01 / RMT executor** | Common RMT executor, suspended by a ramp-smoothness regression | Retained as the BASE02 recovery point; superseded by REF02 — not the equivalence target |
| **MOUNT v2/v3 firmware C astronomy** | The removed astronomical implementation (site/time/sidereal/GOTO/pier-side/tracking modes) | **Removed** in CLEAN-CP1.1; its authoritative spec survives in the ADRs and the audit, but no runnable firmware-C astronomical reference remains |
| **Deferred astronomical v2 pytest files** | `test/proto/test_cfg.py`, `test_got*.py`, `test_mer.py` | **Preserved on disk, excluded from collection** (`conftest.py` `collect_ignore`). They encode the historical astronomical expectations, but they drove the removed firmware-C astronomy — not directly re-runnable against the gateway |
| **Independent mathematical oracles (gateway)** | USNO GMST/LST formula; German HA oracle; fork x/y/z vector oracle; hand-computed arrival/duration | **Live, in `internal/mount`** — the current authoritative astronomical oracles (`TestTimeFoundationMatchesFirmware`, `TestGermanForwardMatchesOracle`, `TestForkForwardMatchesOracle`, `TestGermanPlanIndependentArrivalShift`, …) |
| **Independent firmware oracles** | `test/proto/oracle.py` slew-time model; `profiles.py` expected values; `test_curve_math.py` analytic formulas | **Live** — the mechanical/slew oracles |
| **Historical validation evidence** | Audit K.3.x checkpoints, owner-reported host counts (e.g. 264/263, 329/333/334) | Recorded; reported values, not independently re-executed |

### 2.2 Equivalence strategy

Equivalence for ASTRO01.8 is established by **contract preservation**, not line-by-line
reproduction of the old implementation (which the task explicitly forbids assuming). The
campaign verifies:

1. **Mechanical equivalence** — the MOUNT v5 firmware still produces the same admitted motion
   (position/velocity/limits/termination) as MOUNT v4/v3, via the host + CDC suites
   (D01–D37 preserved).
2. **Astronomical equivalence** — the gateway Go geometry/planner reproduces the behaviour the
   firmware C astronomy used to produce, against the **independent oracles** (§2.1) and the
   **deferred v2 pytest expectations** (as a cross-check, not as runnable firmware tests).
3. **Integration equivalence** — the Alpaca/CDC suites reproduce the owner-validated
   GO-CP1…GO-CP5 behaviour.

### 2.3 Intentional changes — NOT regressions

These approved changes must not be classified as regressions:

- MOUNT v5 (16-field CAPS, `max_manual_dps`, proto 5; 17 commands and ids unchanged).
- H300 identity (`NRM-HA`/`nrm-ha` → `H300`) and `lim_H300` NVS namespace.
- NRM logical Alpaca identity (`nrm-telescope-001` replacing `bft-telescope-001`).
- Removal of obsolete frontend controls (manual date/time button, ignored speed params).
- Removal of the duplicated gateway `moveAxisMaxDps = 2.0` constant (now firmware-reported).

### 2.4 Missing / unavailable reference evidence (owner action required)

1. **No physical certification of any historical reference.** BASE01 is explicitly "not
   physically certified"; REF01/REF02 are host/CDC-functional-validated but physically
   pending. There is **no physical golden reference** against which to assert mechanical
   equivalence. The physical campaign (§16) therefore establishes *safety* and *behavioural
   continuity*, not equivalence to a certified physical baseline.
2. **The removed firmware-C astronomy has no retained runnable reference.** If a byte-level
   astronomical equivalence check is wanted, the deferred v2 pytest files are the only
   surviving expectation set; they are preserved on disk but no longer wired to a running
   firmware. *Owner decision needed:* whether those files remain the astronomical acceptance
   reference (their expectations should be re-expressed as Go assertions) or are retired.
3. **K.3.163 intermittent Host failure has no retained traceback.** One full-suite run reported
   a single failure whose test name was not preserved; three reruns passed 334/0. The cause is
   unknown and must not be assumed pre-existing (see §12).

---

## 3. Requirements-to-tests traceability matrix

Coverage classes: **D** = directly verified (explicit assertion, independent oracle/literal);
**I** = indirectly verified (behavioural consequence); **P** = partially verified; **N** = not
verified; **HW** = hardware (CDC) validation required; **PHY** = physical/bench validation
required.

### 3.1 Mechanical (firmware C) — host + proto

| Requirement / invariant | Authority | Tests (exact) | Env | Profiles | Oracle | Class | Gap |
|---|---|---|---|---|---|---|---|
| Profile scale / reduction / full-step | PROF-001, MOT-001 | `test_profile_contract.py::test_compiled_scale_matches_declared_reduction`, `test_profile_validate.py::*` | host | H300/BFT/Monturita | declared per-profile values (independent of code under test) | D | none |
| DIR polarity | PROF-001 | `test_profile_contract.py::test_dir_polarity_matches_declared` | host | all | declared polarity | D | none |
| Speeds / accel-decel / limits | PROF-001, SAFE-001 | `test_profile_contract.py::test_max_speeds_match_declared`, `_manual_and_dimensioning_…`, `_hard_limits_match_declared`, `test_profile_validate.py::*` | host | all | declared | D | none |
| STEP generation / pulse timing | GEN-002, GEN-003 | `test_step_generator.py::*`, `test_emission_delay.py::*` | host | all | analytic pulse/emission | D | timing artefacts are host-only (not real ISR) |
| Curve / trapezoid / triangular / ramp | MOT-003 | `test_curve_math.py::*`, `test_peak_selection.py::*` | host | all | analytic formulas | D | none |
| Executed-position accounting (canonical) | MOT-001, SAFE-002 | `test_step_generator.py::test_position_persistent`, `test_stop_barrier.py::test_stop_waits_for_motion_task_to_finish` | host | all | emitted-pulse accounting | D | physical drift across MRES transitions not covered |
| Position precision / HOME exactness | MRES-005 | `test_home_exact.py::*`, `test_fine_positioning.py::*` | host | all | exact canonical origin | D | Monturita fine-correction cases profile-skipped (physically impossible) |
| MRES selection (dynamic) | MRES-001/002/003 | `test_microsteps_select.py::*`, `test_tracking_resolution.py::*`, `test_peak_selection.py::test_short_triangular_slew_selects_finer_resolution` | host | all | analytic pulse budget | D | none |
| Continuous-session MRES preservation | MRES-002 | `test_tracking_resolution.py`, `test_unified_tracking.py::test_hot_update_preserves_mres_and_chopper` | host | all | — | D | none |
| Static effective manual capability | K.3.163 | `test_effective_manual.py::*` (12 tests) | host | all | profile 2.0 + pulse-budget boundary | D | none |
| Motion admission (states, combinations) | FUNC-004/005, D21/D22 | `test_tracking_start.py`, `test_unified_tracking.py`, `test_finite_positioning.py`, `test_control_operations.py`, `test_slew_and_track.py`, `test_move_axis_guide_interaction.py` | host | all | admission matrix | D | sub-microsecond interleavings not deterministically exercised |
| Limits / LIMIT termination / D18 | SAFE-001, D18 | `test_step_generator.py::test_limits_clamp`, `test_finite_positioning.py::test_d18_*`, `test_unified_tracking.py::test_unexpected_limit_terminates_continuous_session`, `test/proto/test_limits.py` | host + CDC | all | — | D (host) + HW (CDC) | physical limit-hit under load = PHY |
| Position uncertainty / power | SAFE-002 | `test_move_axis_authorization.py`, `test_control_operations.py::test_set_home_recovery_from_position_uncertain`, `test_home_exact.py::test_set_home_recovery_from_position_uncertain` | host | all | — | D | power-loss liveness is a cached indicator (benign gap) |
| Fault handling / emission delay | GEN-003, SAFE-003 | `test_emission_delay.py::*`, `test_curve_math.py::test_advance_overflow_guard`, `test_step_generator.py::test_overflow_fault` | host | all | — | D | real ISR fault path = PHY |
| STOP barrier | FUNC-005 | `test_stop_barrier.py`, `test_control_operations.py::test_stop_*`, `test/proto/test_stp.py` | host + CDC | all | — | D + HW | STOP-during-fine-correction = not deterministically interruptible (PHY) |
| PARK / UNPARK | REF-002 | `test_control_operations.py::test_park_*`/`test_unpark_*`, `test/proto/test_prk.py` | host + CDC | all | — | D + HW | none |
| HOME / SET_HOME | REF-001, D04/D25 | `test_home_exact.py::*`, `test_control_operations.py::test_set_home_*`, `test/proto/test_ref.py` | host + CDC | all | — | D + HW | HOME-preservation rules are suite-enforced, not a test |
| Tracking composition (base+manual+timed) | FUNC-002/003, D15/D16/D19/D22/D29 | `test_unified_tracking.py::*`, `test_tracking_start.py::*`, `test_move_axis_guide_interaction.py::*` | host | all | — | D | none |
| PulseGuide displacement | FUNC-003 | `test/proto/test_guide_effect.py`, `test/proto/test_phd_calibration.py`, `test_gui.py` | CDC | all | v×t displacement | HW | none |
| Renewable MoveAxis authorization (250 ms) | FUNC-004, D24/D30 | `test_move_axis_authorization.py::*`, `test/proto/test_man.py`, `test_move_axis_continuous.py` | host + CDC | all | timing/oracle | D + HW | **timing not physically proven** (250 ms/100 ms are accepted values) |
| Rejected-request preservation | D28, E180 | `test_unified_tracking.py::test_*_preserves_*`, `test_move_axis_guide_interaction.py::test_invalid_*_preserves_*`, `test_proto_unit/test_dispatch.c::test_rejection_side_effects` | host + proto_unit | all | — | D | none |
| SLEW_AND_TRACK composite | D17 | `test_slew_and_track.py::*`, `test_finite_positioning.py::test_sat_*`, `test/proto/test_actions.py` | host + CDC | all | — | D + HW | none |
| Motion completion / interruption | D02/D03/D20/D33 | `test_slew_completion.py::*`, `test_finite_positioning.py`, `test_slew_and_track.py::test_stop_during_primary_positioning_no_tracking` | host | all | — | D | interrupted finite-move accounting = HW/PHY |

### 3.2 Astronomical (gateway Go) — internal/mount

| Requirement / invariant | Authority | Tests (exact) | Oracle | Class | Gap |
|---|---|---|---|---|---|
| Time foundation (GMST/LST vs USNO) | DOM-001 | `geometry_test.go::TestTimeFoundationMatchesFirmware`, `TestLSTLongitudeShift` | independent USNO formula (1e-9) | D | none |
| RA circular / hour angle | DOM-001 | `geometry_test.go::TestRACircularDifference`, `TestGermanForwardMatchesOracle`, `TestGermanForwardKnownPoints` | independent HA oracle | D | none |
| RA/DEC ↔ axis transforms (German) | DOM-002 | `TestGermanForwardMatchesOracle`, `TestGermanFlipEquivalentsPointAtSameSky`, `TestGermanRoundTripRecoversPosition`, `TestGermanRefOffsetZero` | HA oracle + self-consistency | D (forward) / I (round-trip) | round-trip is self-consistency, not independent |
| Fork transforms | DOM-003 | `TestForkForwardMatchesOracle`, `TestForkForwardKnownPoints` | independent x/y/z vector oracle (1e-6) | D | none |
| RA reference offset | D01 | `TestGermanRefOffsetZero`, `geometry_plan_test.go` | — | D | none |
| Pier-side selection / flip | DOM-002 | `TestGermanMeridianFlipPolicyMatrix`, `TestGermanMeridianFlipExplicitSide`, `TestGermanLimitFallbackAndRejection`, `TestGermanRegressionHaMinus15` | policy matrix | D | meridian-flip physical = PHY |
| GOTO planning | FUNC-001 | `geometry_plan_test.go::TestGermanPlanLocksSideAcrossMeridian`, `TestGermanPlanIndependentArrivalShift`, `TestForkPlanArrivalCompensates`, `TestForkCandidateReachableByArrivalCompensation` | hand-computed independent arrival | D | none |
| Arrival compensation | — | same as above | independent hand-computed | D | none |
| Tracking rates (sidereal/lunar/solar) | FUNC-002 | `tracking_guide_test.go::TestTrackingRates` | literal constants 0.004178074 / 0.004025576 / 0.004166667 | D | none |
| Guide direction (pier/hemisphere) | FUNC-003 | `tracking_guide_test.go::TestGuideDirection` (18-case) | ported firmware regression table | D | none |
| Relative movement (MoveAxisBy → SLEW_TO) | D14 | `slew_test.go::TestMoveAxisBy*` | wire-sequence assertion | D | none |
| HOME/PARK coordinate semantics | D04/D06/REF-001 | `slew_test.go::TestFindHomeSingleSlewTo`, `TestParkDuringMovementNoStop`, `TestSlewTo*` | wire-sequence (`5,1,0,0`) | D | coordinate meaning is wire-level, not celestial |
| Continuous tracking preservation | D03/D17 | `slew_test.go::TestSlewToFromMaintainedUsesSlewAndTrack`, `TestMoveAxisByPreservesMaintainedTracking`, `tracking_idempotence_test.go` | wire-sequence | D | none |
| UTCDate / site handling | CFG-001, D08 | `config_file_test.go::*`, `cfg_test.go` (Alpaca) | — | D (config) | sidereal/UTC integration = HW (Alpaca) |

**Note (astronomical):** the German oracle is "the same formula in float64" as production
(flagged in the test file), so `TestGermanForwardMatchesOracle` is a strong consistency check but
not a fully independent re-derivation; the fork vector oracle and the USNO sidereal formula are
genuinely independent. The plan/oracle tests carry hand-computed independent arrival values
(`TestGermanPlanIndependentArrivalShift`, `TestForkPlanArrivalCompensates`).

### 3.3 Concurrency & operational safety (gateway Go)

| Requirement / invariant | Authority | Tests (exact) | Class | Gap |
|---|---|---|---|---|
| Operation serialization (opMu) | CON-001, E530 | `motion_intent_test.go::TestStopSerializesBehindHeldOperation`, `TestAbortSlewSerializesBeforeGlobalStop`, `TestReadSucceedsDespiteCommandInvalidation`, `TestCacheHitIndependentOfOpMu` | D | none |
| `opMu → reqMu → mu` lock ordering | CON-002 | **no test asserts the literal three-lock ordering by name** | N | see §9 |
| Session isolation / stale response | PROTO01 §8 | `session_test.go::TestFetchStateDetectsRestart`, `TestObsoleteClientDoesNotModifySession`, `TestFetchStateIgnoresObsoleteClient`; `motion_intent_test.go::TestStoreAuthSessionBound`, `TestObsoleteSessionCannotMutateReplacementState` | D | none |
| Reconnection (manual) / boot_id | PANEL-003, E226 | `session_test.go::TestOnSessionErrorDisconnectsOnHandshakeRequired`, `TestDisconnectClearsTransientState`; CDC `client_test.go::TestSessionReconnect` | D + HW | none |
| Cache invalidation (mutation/session/reboot) | PERF01 | `cache_test.go::TestStopInvalidatesStateOnly`, `TestMutationInvalidationNotDisconnected`, `TestSessionLossInvalidatesBothCaches`, `TestResetInvalidatesSession`, `TestTerminalClosure*`, `TestObsolete*` | D | none |
| PERF01 single-flight / coalescing | PERF01 | `statecache/cache_test.go::TestCoalescing`, `TestFreshWaitsBehindExisting`, `TestExactlyOneFresh`; `mount/cache_test.go::TestConcurrentStateCoalescing` | D | none |
| K.3.151 cache publication | K.3.151 | `cache_test.go::TestStateSharedAcrossConsumers`, `TestMixedStateFreshness`, `TestDeviceStateSingleSnapshot` | D | none |
| K.3.152 relative motion + tracking preservation | K.3.152 | `slew_test.go::TestSlewToFromMaintainedUsesSlewAndTrack`, `TestMoveAxisByPreservesMaintainedTracking`, `tracking_idempotence_test.go` | D | none |
| E530 AbortSlew serialization | E530 | `motion_intent_test.go::TestAbortSlewSerializesBeforeGlobalStop`, `abort_slew_test.go::*` | D | none |
| E534 Slewing semantics | E534 | `slew_test.go::TestSlewingPredicate`; Alpaca `man_test.go::TestSlewingDuringMoveAxis` | D + HW | none |
| Rejected-operation preservation | D28 | `slew_test.go::TestFindHomeRejectionPreservesAuth`, `TestMoveAxisByRejectionPreservesAuth`; `motion_intent_test.go::TestMoveAxisSpeedPartialSuccess*` | D | none |
| Fault/LIMIT handling | SAFE-003 | `abort_slew_test.go::TestAbortSlewSafetyTermination`, `TestAbortSlewPositionUncertain`, `TestAbortSlewPowerLoss` | D | none |
| Communication errors | PROTO01 §9 | `proto/csv_test.go::TestCSVTransportErrorIsGoError`, `TestCSVShortWriteFails`, `TestCSVMalformedResultIsNotTimeout`, `TestCSVRoundTripTimeoutFailsClient` | D | none |
| Device disconnection | — | `cache_test.go::TestTerminalClosureNotOperational`, `TestTerminalClosureDuringInvalidation`; per-model `TestSessionDetachReplacesCache` (eaf/fan/amb) | D | none |

### 3.4 MOUNT v5 protocol

| Requirement / invariant | Tests (exact) | Class | Gap |
|---|---|---|---|
| Handshake (proto 5, identity) | `mountproto/csv_test.go::TestHandshakeIdentity`; `proto_unit/test_dispatch.c::test_handshake_compatible`; CDC `client_test.go::TestHandshakeCaps` | D + HW | **CDC assertion stale: `want 4` (§9)** |
| Rejection of MOUNT v4 (and v3) | `TestHandshakeRejectsV4Proto`, `TestHandshakeRejectsV3Proto`, `test_dispatch.c::test_handshake_rejects_v4_boundary`/`v3` | D | none |
| Strict CSV grammar / arity | `proto/csvfield_test.go`, `proto/parse_test.go`, `proto_unit/test_proto.c::test_*` | D | none |
| Command/response arity (17 commands) | `mountproto/csv_test.go::TestWriteCommandWireContract`, `test_dispatch.c::test_wire_contract` | D | none |
| Error codes (0/1/2/3/4/10/11/12/13) | `mountproto/csv_test.go::TestResultErrorMapping`, `parse_test.go::TestUnknownResultCodeRejected`, `test_dispatch.c::test_result_codes` | D | none |
| CAPS 16-field ordering | `TestCapabilitiesParsing`, `parse_test.go::TestCapsRejectsWrongArity`/`ExtraField` | D | none |
| Effective manual capability (field 15) | `TestCapsRejectsManualAboveContinuous`, `TestCapsRejectsNegativeManual`, `TestCapsRejectsExponentManual`, `TestCapsRejectsNonNumericManual` | D | none |
| Numeric boundaries / precision (6/9) | `proto/csvfield_test.go::TestStrictFloatWidthBound`, `proto_unit/test_proto.c::test_numeric_length_limit`, ambproto precision tests | D | 6/9-decimal mount precision is asserted implicitly via literal wire strings, not a dedicated mountproto test |
| STATE 18-field / CONFIG_GET 5-field | `TestStateParsing`, `TestConfigGetParsing`, `parse_test.go::TestStateRejectsMalformedTelemetry` | D | none |
| Idempotency / cache | `test_dispatch.c::test_idempotency_*`, `test_renewal_*`, `test_reset_idempotency` | D | none |
| Retired command id 7 | `test_dispatch.c::test_retired_id_7_rejected` | D | none |
| Accessory protocol independence | `eafproto`/`fanproto`/`ambproto` `csv_test.go` (own `ProtoVersion=2`) | D | no accessory CDC integration suite (`test/cdc` is mount-only) |

### 3.5 Alpaca / Wails integration

| Requirement / invariant | Tests (exact) | Env | Class | Gap |
|---|---|---|---|---|
| NRM discovery / logical identity | `test/alpaca/con_test.go::TestDiscoverFromNewClient` | HW (bridge) | HW | none |
| Telescope capability publication | `con_test.go::TestIdentityVersionCapabilities`, `val_test.go::TestUnimplementedCapabilityHonest` | HW | HW | none |
| AxisRates | `man_test.go::TestAxisRatesAdvertiseMoveAxisMax` ([0,2.0]); unit `manual_capability_test.go::TestAxisRates*` | HW + unit | HW + D | none |
| CanMoveAxis | `con_test.go::TestIdentityVersionCapabilities` (true); unit `TestCanMoveAxisZeroCapability`/`PositiveCapability` | HW + unit | HW + D | **no HW-level zero-capability (CanMoveAxis=false) test** |
| Zero manual capability / MoveAxis(0) stop | `man_test.go::TestMoveTwoAxesStopOne`, `TestReleaseAxisRepeatedly`, `TestChangeRateWithoutRelease`, `TestMoveAxisConstantSpeed`; CDC `renewal_test.go` | HW | HW | none |
| Tracking | `trk_test.go`, `got_tracking_test.go`, `mer_test.go::TestMeridianCrossingPreservesTracking` | HW | HW | none |
| Slewing | `con_test.go::TestQueryDuringMotion`, `man_test.go::TestSlewingDuringMoveAxis` (E534), `v4_test.go` | HW | HW | none |
| AbortSlew | `stp_test.go::TestAbortSlew*` | HW | HW | none |
| GOTO | `got_test.go`, `got_seq_test.go`, `got_sites_test.go`, `got_meridian_test.go`, `got_limits_test.go`, `got_tracking_test.go`, `got_guide_test.go` | HW | HW | none |
| PulseGuide | `gui_test.go`, `got_guide_test.go`, `session_test.go`, `val_test.go::TestPulseGuideRejectsBadDirection` | HW | HW | none |
| HOME | `ref_test.go` (FindHome), `session_test.go` | HW | HW | none |
| PARK | `prk_test.go` | HW | HW | none |
| Coordinates / site config | `cfg_test.go`, `got_sites_test.go`, `setup_test.go::setupSiteTime`, `val_test.go` | HW | HW | none |
| Error mapping (1025/1027/1035) | `val_test.go`, `got_limits_test.go`, `man_test.go`, `got_test.go`, `got_guide_test.go`, `ref_test.go`, `stp_test.go`; unit `mountaplaca/errors_test.go` | HW + unit | HW + D | none |
| Wails connection state | `ui/app_test.go::TestAppBindingDelegation` | unit | D | real Wails-binding E2E deferred |
| Frontend manual speed filtering | frontend `app-logic.test.js` (speed ladder) | node | D | none |
| Empty speed ladder (no fallback) | frontend + `TestMoveAxisSpeedsFiltersToCapability` (5/1/0) | node + unit | D | none |
| CP3-R01 frontend integrity | frontend `build.test.js` | node | D | none |

---

## 4. Firmware mechanical coverage — summary

The firmware host suite exercises **production C** (`mount`/`motors`/`motion`/`tmc`) with RTOS,
time and GPTimer/GPIO mocked, and observes **actual STEP transmissions** (not a faked mover).
Independent oracles: analytic curve/peak formulas, the per-profile `profiles.py`/declared values,
and the `test/proto/oracle.py` slew-time model. This is the strongest hardware-free mechanical
coverage in the product.

**Limitations of Host simulation (explicit):**

- It compiles the generator but mocks the GPTimer/GPIO, so it cannot certify real ISR timing,
  UART/STEP electrical behaviour, or thermal/electrical interaction.
- STOP-during-fine-correction (a single short triangular move) is not deterministically
  interruptible in the harness → deferred to bench (K.4).
- Sub-microsecond fault-between-publication-stage interleavings are not deterministically
  exercised (no simulation framework).
- MRES-transition positional drift (B2 investigation) was closed by owner *decision*, not by
  proof of exactly-zero physical error (MRES-006).
- The 250 ms/100 ms MoveAxis authorization timing and the 2.5°/s continuous ceiling are accepted
  experimental values, not demonstrated physical guarantees.

---

## 5. Astronomical coverage — summary

Independent oracles live in `internal/mount`: the USNO GMST/LST formula, the German HA oracle
(ported from the firmware host `test_fork*.py`), the fork x/y/z vector re-derivation, and
hand-computed arrival/duration values in `geometry_plan_test.go`. These establish **mathematical
accuracy**. Physical pointing accuracy is a different, unestablished tier (physical validation).

**Important distinction (as required):** several geometry tests are *self-consistency* checks
(round-trips, flip-equivalence, plan==reverse, plan-side==solve-side) and are **not** independent
expected results — they are documented as such, not misrepresented as oracles.

**Out of scope (not implemented, per task):** AST01 Sync, multi-point alignment, AST04/AST05.
No sync/alignment test exists and none is proposed here.

---

## 6. Gateway concurrency and safety coverage — summary

- Operation serialization and the E530 AbortSlew/global-STOP ordering are directly tested
  (`TestStopSerializesBehindHeldOperation`, `TestAbortSlewSerializesBeforeGlobalStop`).
- PERF01 single-flight, per-consumer freshness, coalescing and generation invalidation are
  exhaustively covered in `statecache/cache_test.go` and per-model `*_test.go`.
- Session isolation, boot-id restart detection, stale-response/obsolete-session rejection are
  covered across mount/eaf/fan/amb.
- The literal `opMu → reqMu → mu` three-lock ordering is **not** asserted by name (see §9).
- No additional state machine or coordination mechanism is proposed (per task).

---

## 7. MOUNT v5 protocol coverage — summary

- Full 17-command wire contract: `mountproto/csv_test.go::TestWriteCommandWireContract` (12 write
  commands) + handshake/CAPS/STATE/CONFIG_GET/CONFIG_LIMITS, mirrored in
  `proto_unit/test_dispatch.c::test_wire_contract` and `test_proto.c` for framing/grammar.
- Handshake v4/v3 rejection, retired id 7, idempotency/collision/replay, result-code mapping,
  and the v4→v5 CAPS-arity boundary are all directly covered.
- **One confirmed defect:** the CDC integration test still asserts `proto == 4` (see §9).

---

## 8. Alpaca and Wails coverage — summary

The Alpaca suite (`test/alpaca`, build tag `integration`) is a **real bridge-to-real-mount**
suite (no fake client): it drives `go run .` over HTTP against a live mount. It covers the NRM
identity, capability publication, AxisRates/CanMoveAxis, MoveAxis(0) semantics, tracking,
slewing/AbortSlew, GOTO, PulseGuide, HOME, PARK, site/time and error mapping. The CDC suite
(`test/cdc`, integration) connects the production `mountproto.Client`/`mount.Mount` directly to a
live MOUNT v5 device; communication-only tests skip gracefully unless `CDC_REQUIRE=1`, and
motion tests are gated behind `CDC_MOTION=1`. Wails connection state and the frontend speed
ladder / empty-ladder / build-integrity are covered by `internal/ui` and `node --test`.

**Accessory behaviour is preserved and unchanged** — the EAF/FAN/AMB protocols (`ProtoVersion=2`)
and their unit suites are independent of the mount v5 change.

---

## 9. Identified test gaps, prioritized by risk

### 9.1 Confirmed defects (test-side; reported, not fixed here)

1. **`test/cdc/client_test.go:15` asserts `ident.Proto != 4` ("want 4").** The gateway speaks
   MOUNT v5 (`mountproto.ProtoVersion = 5`); the firmware speaks v5. `TestHandshakeCaps` will
   fail against current MOUNT v5 firmware. This is a hardware-gated integration test, so it only
   surfaces on a live run. **Fix (test-only):** assert against `mountproto.ProtoVersion` (or
   `want 5`). Out of the authorized §11 scope, so reported for owner review.

### 9.2 Suspected coverage gaps (not confirmed defects)

Prioritized by safety/regression risk:

1. **(High) No explicit `opMu → reqMu → mu` lock-ordering test.** The ordering is exercised
   behaviourally (opMu serialization, cache-hit-without-opMu), but there is no deadlock/lock-order
   assertion. *Recommendation:* add a source-level invariant check or a documented justification;
   do not manufacture a test solely for count.
2. **(High) No hardware-level zero-manual-capability test.** `CanMoveAxis=false` and empty
   `AxisRates` are covered only at the unit level (`manual_capability_test.go`, corrected §10).
   All current profiles report 2.0, so no live profile exercises the zero path. *Recommendation:*
   a CDC/Alpaca scenario with a synthetic zero capability is impractical without a
   capability-forcing hook; record as an accepted unit-level-only guarantee or add a test-only
   capability override.
3. **(Medium) No accessory CDC integration suite.** `test/cdc` is mount-only; EAF/FAN/AMB
   integration is validated through the Alpaca bridge (requiring the physical accessory devices)
   and unit tests. *Recommendation:* document the accessory hardware prerequisites for the
   Alpaca stage, or accept unit-level accessory validation as the boundary.
4. **(Medium) No dedicated mountproto 6/9-decimal precision test.** Precision is asserted
   implicitly via literal wire strings; ambproto has explicit `Test*Precision`. *Recommendation:*
   a small explicit mountproto precision regression if the equivalence campaign wants it explicit.
5. **(Medium) Unverified combinations of accepted operations.** Some cross-products of
   (tracking × manual × timed × finite × park × limit) are covered in host admission matrices,
   but the *gateway*-level compound combinations (e.g. AbortSlew during every residual
   combination) are not exhaustively enumerated. *Recommendation:* a coverage review, not new
   state machines.
6. **(Low, but tracked) Intermittent Host failure (K.3.163) has no retained evidence.** See §12.
7. **(Documentation, not a test gap) Stale "MOUNT v3"/"proto 4" references** in gateway docs
   (`docs/DEVELOPMENT.md`, `docs/VALIDATION.md`, `README.md`) and a few `// MOUNT v4` comments —
   the wire contract is now v5. Proposed reconciliation, applied later (not during this task).

### 9.3 Out-of-scope / explicitly not expanded

- STOP-during-fine-correction, physical drift across MRES transitions, real-ISR fault timing:
  bench/physical only (do not simulate).
- Sync/alignment (AST01/AST02): not implemented; not covered; not proposed.
- No additional tests manufactured merely to increase counts.

---

## 10. Authorized gateway test fixture corrections (`manual_capability_test.go`)

Two test-only corrections were authorized by §11 and applied:

1. **Deterministic `t.Cleanup()` for every fixture.** All four tests now register
   `t.Cleanup(func(){ restoreInstance(prev, c) })` instead of `defer`/manual restore. In the
   loop test this removes the `continue`-on-error path that previously leaked the singleton.
   `restoreInstance` closes the fake client (unblocking the `blockPort` read loop) and restores
   the previous `mount` singleton; the cleanup runs even on assertion failure or early return.
   No new production API/abstraction; `restoreInstance` retained.
2. **Explicit JSON-response validation.** `runHandler` now takes `t *testing.T`, calls
   `t.Helper()`, and `t.Fatalf`s on any `json.Unmarshal` error (reporting the offending body),
   instead of silently discarding the error.

All existing capability assertions were preserved verbatim. **Zero-rate MoveAxis stop semantics
already have direct regression coverage** (no new test added): `test/alpaca/man_test.go`
`TestMoveTwoAxesStopOne`, `TestReleaseAxisRepeatedly`, `TestChangeRateWithoutRelease`,
`TestMoveAxisConstantSpeed`, and `test/cdc/renewal_test.go` (MoveAxis(0,0) cancel in all four
motion tests).

---

## 11. Gateway validation results (agent-executed, hardware-free)

Exact commands and results (all passed):

```
go build ./...                          → OK
go vet ./...                            → OK
go test -count=1 ./...                  → ok (18 packages, incl. mountaplaca)
go test -race -count=1 ./...            → ok (18 packages, no data races)
go vet -tags integration ./test/...     → OK (integration tests compile, not executed)
```

Targeted confirmation:

```
go test -count=1 -run 'TestAxisRates|TestCanMoveAxis' -v ./internal/mountaplaca/
  PASS TestAxisRatesUnavailableReturnsEmpty
  PASS TestAxisRatesAvailablePublishesCapability
  PASS TestCanMoveAxisZeroCapability
  PASS TestCanMoveAxisPositiveCapability
```

No firmware build, no firmware test, no hardware, no CDC/Alpaca execution, no Git operation, no
database/NVS change was performed.

---

## 12. Log-preservation procedure (intermittent Host failure evidence)

K.3.163 records one full-suite run that reported a single failure whose **test name and traceback
were not preserved**; three subsequent runs passed 334/0. The cause is **unknown** and must not
be assumed pre-existing or harmless. A successful rerun must not erase evidence of an earlier
failure. The earlier diagnosed case (`test_limit_preserved_during_base_update`, CLEAN-CP1.2
§"Investigation") was a genuine test synchronization gap — evidence that single intermittent
Host failures *can* be real test defects, not always benign.

**Capture policy for every Host run (owner-executed):** preserve, in a run-specific directory
and before any rerun overwrites it —

1. The exact command line (including `NRM_TEST_PROFILE=…`).
2. Start and completion timestamps (`date -u` before/after).
3. Full stdout+stderr (`tee`), without masking the exit status:
   `set -o pipefail; make -C test test-host … 2>&1 | tee host_$(date -u +%Y%m%dT%H%M%SZ).log; echo "EXIT=$?"`
4. The per-test failure traceback (run with `-v` to retain per-test names; the host harness is
   `unittest`, so `python3 -m unittest discover -s test/host -v`).
5. Expected vs actual values in the traceback (assertion messages).
6. Test/skip counts and exit status.
7. Environment: OS, Python version, git HEAD of `mount_firmware`, firmware profile.

**Guidance:**

- Always run verbosely so a failing test name is captured; never rely on summary-only output.
- Archive each run's log with a unique timestamp; **never** overwrite a failing run's log with a
  later passing rerun.
- On any failure, re-run the *single* failing test in isolation 50× and the *full class/suite*
  a bounded number of times (as in the CLEAN-CP1.2 investigation) to classify intermittent vs
  deterministic — but **without** increasing timeouts, relaxing tolerances, adding retries or
  skips to obtain a pass.
- If a failure recurs, capture the traceback and stop; report for diagnosis rather than
  re-running into a pass.

---

## 13. Proposed campaign — Stage A: Hardware-free regression

Gate: none (no hardware). Executed by the owner at ASTRO01.8 execution time; **not executed here**.

| Step | Command (owner) | Purpose |
|---|---|---|
| A1 | `idf.py` builds for `H300`, `bft`, `monturita` (3×) | compile all three firmware profiles |
| A2 | `make -C test test-host NRM_TEST_PROFILE=H300` (and BFT, Monturita) | full host suite per profile |
| A3 | `make -C test test-proto` (proto_unit C) | framing/parser/handshake/idempotency |
| A4 | Python client checks (`test/proto/client_checks.py`) | Python CSV client conformance |
| A5 | `go build ./...`, `go vet ./...` | gateway compile/vet |
| A6 | `go test -count=1 ./...`, `go test -race -count=1 ./...` | gateway unit/race regression |
| A7 | `go vet -tags integration ./test/...`; `go test -tags integration -run '^$' ./test/...` | integration compile |
| A8 | `cd frontend && npm test` (`node --test`) | frontend unit tests |
| A9 | `cd frontend && npm run build` (regenerate `dist/index.html`) | frontend generation integrity (CP3-R01) |
| A10 | `make build` (hardware-free Wails production build) | desktop binary compiles |

Evidence: exact command + per-profile host counts + full log per §12.

---

## 14. Proposed campaign — Stage B: Hardware CDC validation

- **Required firmware:** MOUNT v5 (`proto=5`), flashed per profile. **Gateway:** current
  `mount_panel` (v5 client). **Hardware:** one ESP32-S3 mount (12 V rail + 5.5 V logic), USB
  CDC-ACM on the native SoC port (VID 0x303A). **Safety prerequisite:** HOME established by the
  operator; REST; `position_uncertain` false; within limits with margin (see §17).
- **Suites:** `make -C test test-cdc NRM_TEST_PROFILE=<profile>` for each profile; Go
  `test/cdc` communication (`go test -tags integration -count=1 -v ./test/cdc/`), then motion
  (`CDC_MOTION=1 …`). *Note:* fix `test/cdc/client_test.go` proto assertion first (§9.1).
- **Motion-producing tests** (require the safety prerequisites and stop conditions): all
  `test/man/trk/actions/prk/ref/limits/gui/guide_effect/phd_calibration` and the Go CDC
  `renewal_test.go` motion tests.
- **Stop conditions:** global STOP available at all times; HOME-preservation rules (no
  `set_home` to correct drift); abort the suite on lost position certainty or failed
  return-to-origin; `CDC_MOTION=1` tests skip (not pass) on any unsafe state.
- **Required evidence:** per-profile CDC pass, per-test log, no NVS/HOME redefinition.

---

## 15. Proposed campaign — Stage C: Hardware-backed Alpaca validation

- **Suites:** `test/alpaca` (bridge + live mount), plus the four accessory Alpaca devices when
  the corresponding accessory hardware is present (EAF/FAN/AMB).
- **Non-motion vs motion distinction:**
  - Non-motion: discovery (`TestDiscoverFromNewClient`), identity/capabilities, property reads,
    connection state, site/time, error mapping, `val_test.go` rejection cases.
  - Motion: GOTO/HOME/PARK/tracking/PulseGuide/MoveAxis/AbortSlew scenarios (require §17 safety).
- **Coverage of NRM identity:** `TestDiscoverFromNewClient` asserts the four `NRM - *` device
  names and `nrm-telescope-001`.
- **Known pending:** Monturita Alpaca integration (if still pending); accessory hardware
  prerequisites. `TestSlewingDuringMoveAxis` (E534) must be green on the corrected v5 firmware.

---

## 16. Proposed campaign — Stage D: Physical validation

Mechanical and astronomical behaviour that cannot be established by Host/PROTO/Go simulation:

1. **REF02 integral physical validation (3 mounts).** Smoothness, STOP-during-fine-correction,
   MRES-transition drift, reversal/desync, vibration-without-rotation, repeatability, load.
2. **MA04 physical drift diagnosis.** Monturita ~10° RA / ~8° DEC drift — unresolved.
3. **MA05 mechanical validation under load.**
4. **Experimental parameter validation.** `max_continuous_dps` (2.5°/s) resonance/start/reversal
   bench; 250 ms/100 ms MoveAxis authorization timing.
5. **Astronomical physical pointing** (slews to known sky targets, return-to-HOME repeatability)
   — distinguishes mathematical accuracy (established) from physical pointing (pending).

**Prerequisites (each mount, before any motion):** correct mechanical reference, HOME
established by operator, limits confirmed, position certainty, physical safety (§17).

**Measurement taxonomy (explicit):** distinguish *measurements* (numeric, e.g. drift deg,
return error), *observations* (qualitative, e.g. "no visible vibration"), and *qualitative
assessments* (operator judgement, e.g. "acceptable smoothness").

**Hardware availability (owner-confirmed, Phase 2).** All three mount profiles (H300, BFT,
Monturita) and all three accessory types (EAF, AMB, FAN) are physically available — no deferral
is required. There is **no historical certified physical measurement baseline**, so Stage D must
*establish* an initial reproducible physical baseline (measurement methods, instruments,
environmental conditions, firmware/profile configuration, uncertainties and observed results),
not compare against a prior certified reference. This baseline must support future comparative
validation of MA09, AST01 and satellite tracking.

---

## 17. Safety prerequisites and stop conditions

### 17.1 Mandatory H300 safety prerequisite (lim_H300)

The H300 rename changed the operational-limits namespace to `lim_H300`; the former custom limits
are **not** automatically recovered (CFG-002). Before any H300 hardware movement campaign:

1. Restore the appropriate **customized operational limits** (explicit operator action).
2. **Verify the effective limits reported by firmware** (CONFIG_GET).
3. Verify the required **mechanical reference and position state** (HOME/`position_uncertain`).
4. Confirm the mount is **physically safe to move**.

Do not modify NVS or issue movement commands until this is done.

### 17.2 Universal stop conditions (all hardware stages)

- Global STOP is available at all times, including ERROR (DEF-05).
- HOME-preservation: never redefine HOME, never use `set_home` to correct drift or clear
  `position_uncertain`; `action home` only returns to the existing origin.
- Abort the suite on lost position certainty or a failed return-to-origin.
- `CDC_MOTION` tests skip (never pass) on an unsafe state; under `CDC_REQUIRE=1` they fail
  without issuing movement.
- No auto-recovery: no restoring tracking after a concurrent STOP; no resurrecting expired
  authorizations; no silent limit widening.

---

## 18. Decisions or evidence required from the owner

1. **Confirm the equivalence reference (§2.4):** are the deferred astronomical v2 pytest files
   the astronomical acceptance reference (re-expressed as Go assertions), or retired?
2. **Physical-reference availability — resolved (Phase 2):** all three mounts and all three
   accessory types are physically available, and there is no historical certified physical
   baseline (see §16). No deferral is required.
3. **Approve the `test/cdc/client_test.go` proto-5 correction** (test-only, §9.1) — and
   authorize whether the zero-manual-capability and `opMu→reqMu→mu` gaps (§9.2) are accepted as
   documented or require coverage.
4. **Confirm firmware Host acceptance** (ASTRO01.7.7) before Stage A/B/C begin. (The ROADMAP
   already records it closed; this is a checkpoint, not a request to re-close.)
5. **Provide the missing K.3.163 failure evidence** if it can be recovered, or adopt the §12
   capture policy going forward.
6. **Documentation reconciliation** (stale "MOUNT v3"/"proto 4" references) — authorize the
   later application of the proposed doc updates.

---

## 19. Proposed ASTRO01.8 acceptance criteria

ASTRO01.8 is accepted when, **independently of this analysis**:

1. Stage A is green: three `idf.py` builds, full Host suites (H300/BFT/Monturita), PROTO C +
   Python, `go build`/`vet`/`test`/`test -race`, integration compile, `node --test`, frontend
   generation, and the hardware-free Wails build — with per-run logs preserved per §12.
2. Stage B is green per profile: firmware + gateway CDC suites (communication and motion), no
   HOME/NVS redefinition, all §17 stop conditions observed.
3. Stage C is green: Alpaca bridge suite (incl. NRM identity and E534) against a live mount,
   plus accessory Alpaca when accessory hardware is present.
4. Stage D (physical) is scheduled and its prerequisites recorded; physical results are recorded
   as measurements/observations/assessments, and unavailable profiles are recorded as open items
   (not waived).
5. Every confirmed defect (§9.1) is fixed or explicitly dispositioned; every gap (§9.2) is
   closed, documented as accepted, or explicitly deferred with owner approval.
6. No tolerance was relaxed, no timeout raised, no retry/skip introduced, and no contract test
   removed to obtain a pass.

**Stop condition:** after completing this preparatory analysis and the authorized test-only
corrections, do not execute any Stage A/B/C/D work, Git operation, flash, firmware build/test, or
database/NVS change. Await owner firmware acceptance and independent review before executing the
subsequent validation stages.
