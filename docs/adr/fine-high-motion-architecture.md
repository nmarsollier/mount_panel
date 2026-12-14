# D38 — Fine/High motion architecture (MA10)

- **Decision:** Accepted.
- **Implementation:** CP0–CP7 implemented and owner-accepted.  CP1 (foundation — physical profile
  parameters + centralized capability calculation), CP2 (TMC hybrid chopper + finite positioning in
  High), CP3 (velocity transitions + controlled STOP), CP4 (MOUNT v6 protocol), CP5 (cleanup +
  documentation consolidation), CP6 (panel/UI/Alpaca integration — MOUNT v6 protocol, gateway/
  mechanical-capability integration, user interface, Alpaca integration incl. the Fine/High policy
  channel on the unified Switch) and CP7 (full regression + final validation, owner-executed and
  accepted).
- **Validation:** Owner-reported final regression and integration testing passed: firmware Host,
  Proto and CDC; panel Go, Frontend and CDC; Alpaca integration.  Independent review confirmed the
  implementation against this ADR; no unresolved acceptance blocker remains.

## Context

MA09 (Fine/Dynamic/Slew fixed configurations, with automatic Fine→Dynamic promotion and manual
velocity saturation) is deprecated by owner decision and retained as a historical record. It must be
replaced by a simpler architecture with exactly two selectable mechanical configurations and no
runtime promotion.

## Approved decisions

<a id="d38"></a>
### D38 — two mechanical configurations, two motion types

- **Exactly two selectable continuous configurations:** **Fine** (fixed profile MRES, StealthChop)
  and **High** (fixed profile MRES, hardware-controlled hybrid StealthChop/SpreadCycle via TPWMTHRS).
- **Two motion types:** continuous velocity-controlled motion, and finite position-controlled motion.
  The main finite slew trajectory shares the **High** configuration.
- **Finite positioning uses High throughout.** The entire SLEW_TO runs at the High resolution with the
  hybrid chopper — acceleration, cruise, deceleration and any final adjustment — with no separate final
  correction resolution.  The displacement is quantized onto the High grid and the executed counter
  reports the actual reached position, never an unexecuted destination.
- **Dynamic is removed**, together with automatic MRES promotion during active movement.
- **Selection and immutability:** the Fine/High selector is the panel's **startup policy** for a new
  continuous session from REST — Fine starts in Fine if the initial effective velocity fits, else
  High; High always starts in High. The active configuration is immutable until the session
  terminates; a manual MoveAxis during active tracking belongs to the existing session (no separate
  configuration, no temporary High, no restoration).
- **Centralized capability calculation** in the firmware: effective velocity = `min(configured motor
  RPM, STEP-generation budget, independent mechanical restriction)`, with the panel consuming the
  result without reproducing the calculation.
- **Velocity limiting:** a valid requested velocity exceeding the active configuration's capability is
  saturated to the applicable maximum, preserving direction; the configuration is never changed to
  satisfy it. Malformed and independently-prohibited requests remain rejected. Requested, limited and
  executed velocity are distinguished in telemetry.
- **Hybrid chopper:** no automatic runtime fallback; a failed TPWMTHRS write follows the existing
  latch-a-hardware-fault path. A permanent forced-SpreadCycle High is considered only if physical
  validation demonstrates a need.
- **Protocol:** a breaking MOUNT protocol revision (v6) is approved in direction; wire details are
  subject to their dedicated checkpoint review. No dual-version compatibility layer.
- **MA08** overlapping mechanical continuous-motion responsibilities are absorbed into MA10; AST05
  astronomical responsibilities remain in the panel.
- **PulseGuide** displacement/timing contracts are preserved; the continuous acceleration limiter is
  not applied indiscriminately to timed guide corrections.
- **Safety** precedence is preserved, and continuous motion accounts for ordinary braking distance
  before operational limits.
- **Profile values** are experimental design targets, not physically validated capabilities.

## Established rationale

Two fixed configurations with a shared High/finite-slew regime remove the promotion machinery, the
saturation contract and the runtime MRES-selection heuristics, while a single RPM-based capability
derivation makes the firmware the sole mechanical-capability authority and lets the panel consume the
result without duplicating formulas.

## Consequences

- MA09 `dynamic_mres` and the Fine→Dynamic promotion are removed when their consumers are migrated;
  `manual_saturate` is retained and generalized to the Fine/High ceiling.
- `slew_mres`, `fine_max_dps`, `max_continuous_dps`, `max_manual_dps`, `max_slew_dps`, `accel_dps2`
  and `decel_dps2` cease to be redundant once derived from the physical parameters; genuinely
  independent mechanical ceilings are preserved.
- CAPS/STATE change incompatibly (protocol v6), requiring a coordinated firmware + gateway deployment.

## Related normative contracts

- `mount_firmware/docs/specifications/FINE_HIGH_DESIGN_SPECIFICATION.md` (MA10 specification).
- `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md` / `PROTO01_COMMON.md` (v5 baseline).
- `mount_panel/docs/PRODUCT_AND_ARCHITECTURE.md` §10 (microstepping), §16 (MA08).

## Historical source references

- `mount_firmware/docs/specifications/MA09_SPECIFICATION.md` (deprecated, historical).
- `mount_firmware/docs/analysis/MA09_CP0_IMPLEMENTATION_PLANNING.md` (historical implementation trail).
- `mount_firmware/docs/analysis/FINE_HIGH_CP0_IMPLEMENTATION_PLANNING.md` (CP0/CP1 record).

## Implementation and validation references

- Firmware `main/profiles/profiles.h` (FineHighProfile), `profile_H300.c`/`profile_bft.c`/
  `profile_monturita.c`, `main/motors/motors_capabilities.c`,
  `test/host/test_capabilities.py`, `test/host/test_profile_contract.py`.
