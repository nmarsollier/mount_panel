# ROADMAP — Mount product global development roadmap

**Status:** canonical global development roadmap for the entire NRM project (MOUNT firmware +
gateway `mount_panel`, and the EAF/FAN/AMB firmware). **Authoritative location: this file,
`mount_panel/docs/ROADMAP.md`.** Formerly maintained in `mount_firmware/docs/ROADMAP.md` (relocated
as part of ASTRO01.9; no duplicate copy is maintained).

> **Local authority during development.** The current local repository files are the authoritative
> working references. Cross-repository references in this document use repository-qualified local
> paths (`mount_firmware/docs/…`); any remote GitHub links are navigation conveniences and may not
> reflect the current development branch or uncommitted documentation.

Supersedes the historical `Plan_Global_Mount_Firmware.md` snapshot, preserved at
[`mount_firmware` `docs/audit/Plan_Global_Mount_Firmware.md`](mount_firmware/docs/audit/Plan_Global_Mount_Firmware.md).
Full historical evidence and the D/E decision/finding registers live in the ASTRO01 audit
([`mount_firmware` `docs/audit/ASTRO01_AUDIT.md`](mount_firmware/docs/audit/ASTRO01_AUDIT.md),
preserved in its current location); current normative decisions live in the ADRs
([`docs/adr/README.md`](adr/README.md), in this repository).
Component-specific normative documentation stays in its owning repository.

## Purpose

Single authoritative roadmap for the mount product — the MOUNT firmware and the Go
gateway (`mount_panel`). The EAF/FAN/AMB firmwares follow the same ownership
principles and appear here only for product-level initiatives that span the whole
product. This document establishes the delivery order, dependencies, exit criteria
and current implementation/validation status; it does **not** duplicate the
normative contracts (product/architecture in
[`PRODUCT_AND_ARCHITECTURE.md`](PRODUCT_AND_ARCHITECTURE.md),
protocol in
[`PROTO01_SPECIFICATION.md`](mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md)/
[`PROTO01_COMMON.md`](mount_firmware/docs/specifications/PROTO01_COMMON.md),
decisions in the ADRs).

## Approved astronomical sequence

```
ASTRO01 → AST01 → AST02 → AST04 → AST05
```

There is **no AST03**. This is the approved sequence. Dependencies may justify
**proposing** a roadmap change, but any actual change to the sequence requires
explicit owner approval. Early research does not authorize implementing a later
initiative out of order.

## Initiative registry

| ID | Scope | Dependency / exit criterion | Status |
| --------- | --- | ----------------------------- | -------- |
| BASE01 | Pre-REF01 reproducible reference | — | Historical reference; not physically certified |
| REF01 | Common RMT executor | — | Implemented; suspended by a ramp-smoothness regression; retained as the BASE02 recovery point |
| BASE02 | REF01 checkpoint | user commit/tag | Pending user commit/tag |
| REF02 | Mathematical generator (GPTimer + dynamic microstepping) | BASE02 | Implemented, host-validated, CDC-functional-validated; **integral physical validation pending** (3 mounts) |
| MA04 | CDC safety diagnosis + physical drift | — | **Physical validation pending** (Monturita ~10° RA / ~8° DEC drift unresolved) |
| MA05 | MoveAxis normalization + HOME unification with Slew | — | Functionally approved (CDC); mechanical validation under load pending |
| MA06 | Telemetry and velocity contract | MA05 | Pending |
| MA07 | mount_panel / Alpaca integration | — | Implemented (gateway + Alpaca integration, owner-validated via GO-CP1…GO-CP5); physical validation remains outstanding. The original MA06 dependency is removed — telemetry is a separate pending initiative, not a prerequisite of the delivered integration |
| MA08 | External Tracking | MA07 | Documented; mechanical continuous-motion responsibilities absorbed into MA10 (AST05 astronomical responsibilities preserved in the panel) |
| PROTO01 | Internal USB-CDC protocol simplification | — | Implemented and validated — CDC and Alpaca across all three mount profiles (owner-validated) |
| PERF01 | Shared state cache (all devices) | after PROTO01, before MA06 | Contract in [`specifications/PERF01.md`](specifications/PERF01.md) (this repository); implemented in the gateway |
| ASTRO01 | Astronomical/mechanical decoupling | — | **Completed and formally closed.** Implemented and owner-validated (MOUNT v4 CP1–CP6, GO-CP1–GO-CP5, ASTRO01.7.7 CLEAN-CP0…CP5.3); **ASTRO01.8 Stages A/B/C + qualitative Stage D accepted and closed**; **ASTRO01.9 documentation consolidation accepted and closed** (final independent review approved, owner acceptance approved) |
| MA09 | Fixed Motion Configurations | ASTRO01 | **Deprecated (superseded by MA10); retained unchanged as a historical record** — `mount_firmware` [`specifications/MA09_SPECIFICATION.md`](mount_firmware/docs/specifications/MA09_SPECIFICATION.md) |
| MA10 | Fine/High Motion Architecture | MA09 (deprecated) | **Completed and formally closed.** CP0–CP7 implemented and owner-accepted (final regression and integration testing completed by the owner) — `mount_firmware` [`specifications/FINE_HIGH_DESIGN_SPECIFICATION.md`](mount_firmware/docs/specifications/FINE_HIGH_DESIGN_SPECIFICATION.md); ADR D38 |
| USB01 | Persistent serial-port discovery optimization | — | Implemented — owner-accepted and closed (see `analysis/USB01_CP0_DESIGN.md`) |
| UI01 | Device disconnection confirmation | — | Implemented — owner-accepted and closed |
| UI02 | Sidereal multiplier speed labels | — | Implemented (presentation) — folded into UI04, owner-accepted |
| UI03 | Compact mount identity and status | — | Implemented (presentation) — folded into UI04, owner-accepted |
| UI04 | Merge Mount and Movement tabs | — | Implemented — owner functionally accepted (see `analysis/UI04_CP0_DESIGN.md`) |
| UI04.1 | Compact coordinate entry | UI04 | Implemented — owner functionally accepted |
| AST06 | Bright-star catalog (38 stars, focusing) | — | Implemented — owner-accepted and closed (see `analysis/AST06_DESIGN.md`) |
| AST01 | Sync and astronomical reference | geometry contracts | **Technically closed (owner decision)** — production implementation complete; host regression + race passed; automated physical integration passed on H300/BFT/Monturita (owner-confirmed); NINA interoperability deferred (not failed). See [`analysis/AST01_CP0_DESIGN.md`](analysis/AST01_CP0_DESIGN.md) and [`analysis/AST01_VALIDATION_MATRIX.md`](analysis/AST01_VALIDATION_MATRIX.md) |
| SW01/SW02 | Unified Alpaca Switch Device | — | Consolidated into ALP01 (below) |
| ALP01 | Logical Alpaca device architecture (package rename + common-infrastructure independence + unified Switch) | CP0 design approved | **CLOSED — owner-accepted** (CP0–CP8 complete; Monturita CDC + Alpaca + NINA owner-confirmed; ConformU NOT RUN, deferred) |
| STOW01 | Configurable storage position (mechanical stow) | — | **Completed — owner-accepted and closed** (CP0 approved; CP1 implemented and reviewed; CP2 physically validated and owner-accepted) — see [`analysis/STOW01_CP0_DESIGN.md`](analysis/STOW01_CP0_DESIGN.md) |
| NINA01 | NINA Framing Assistant integration (send bright star; AST06 polar ordering) | — | Implemented — owner functionally validated; final closure pending owner test results — see [`analysis/NINA01_CP0_DESIGN.md`](analysis/NINA01_CP0_DESIGN.md) |
| NINA02 | Dual Scope Alignment (calibrate main/guidescope optical offset; adjusted guidescope coordinates) | NINA01 (reuse `internal/nina`) | **Implementation + automated validation complete; physical validation pending** — see [`analysis/NINA02_CP0_DESIGN.md`](analysis/NINA02_CP0_DESIGN.md) |
| PEC01 | RA-only periodic-error correction (firmware execution; gateway learning/model/activation) | MOUNT v7 (firmware CP0–CP2 host-validated) | CP3.1 gateway MOUNT v7 migration **closed — owner-validated**; CP4.0 learning-algorithm design **accepted**; CP4.1 offline prototype **validated**; CP4.2.1 supervised capture **field-validated** (6095 commands matched PHD2; command-only reconstruction feasible); CP4.2.2a learning engine **closed — owner-validated**; CP4.2.2b model management + persistence **closed — owner-validated**; CP4.2.3a phase recovery **closed — owner-validated**; CP4.2.3b runtime activation + safety **implemented — pending review**; CP4.2.4a harmonic-family discovery fix + offline model tool **closed — owner-validated**; CP4.2.4b single-action session authorization + automatic flip recovery **implemented — pending review** — see [`analysis/PEC01_CP4_2_DESIGN.md`](analysis/PEC01_CP4_2_DESIGN.md) |

## Pending Initiatives

| ID | Scope | Dependency / exit criterion | Status |
| --------- | --- | ----------------------------- | -------- |
| AST02 | Multi-point alignment model | AST01 | Pending |
| AST04 | Comet tracking | — | Pending |
| AST05 | Satellites and ISS (incl. "Tracking ISS v2" dynamic satellite tracking) | MA08 | Pending |

## Post-ASTRO01 initiatives

The requirements below were the post-ASTRO01 backlog. USB01, UI01, UI02, UI03, UI04, UI04.1 and
AST06 are implemented, owner-accepted and closed. None is part of ASTRO01 and none was implemented
during ASTRO01.9. `AST06` is the owner-approved identifier for the bright-star catalog (the existing
`AST02`
is the multi-point alignment model).

### USB01 — Persistent serial-port discovery optimization

Persist the last successfully validated serial port for MOUNT, EAF, AMB and FAN. On connect/reconnect,
try that port first and validate device identity and protocol version through the existing handshake;
if unsuccessful, fall back to the existing discovery procedure; update the remembered port after a
successful validated connection. A remembered port is a discovery preference, never device-identity
authority. Preserve serial-port ownership and session isolation. Prefer existing persistence
mechanisms (do not prescribe a database migration prematurely). No firmware or protocol change is
anticipated.

### UI01 — Device disconnection confirmation

Apply to the upper-right device connection/disconnection controls for MOUNT, EAF, AMB and FAN.
Connecting remains immediate, without confirmation. An intentional user-requested disconnection
requires confirmation identifying the affected device, with Cancel as the safe default. Do not
interfere with STOP, automatic safety behavior, communication failures or involuntary disconnection.

### UI02 — Sidereal multiplier speed labels

Display the current MoveAxis speed presets as readable sidereal-rate multipliers: 2×, 8×, 32×, 128×,
256×. Preserve the exact underlying numeric rates and dynamic capability filtering, and do not
reintroduce a positive fallback for an empty speed ladder. Presentation-only; no mechanical behavior
change and no change to the firmware-owned effective manual capability.

### UI03 — Compact mount identity and status

Remove the redundant "Status" heading. Show a single compact row containing: the active mount profile
name (slightly larger, stronger typography), the current actual operational state, and the actual
error message when applicable. Preserve existing state and error semantics; do not invent new
operational states or hide error information.

### UI04 — Merge Mount and Movement tabs

Unify the Mount and Movement tabs into a single Mount tab (remove the redundant Movement tab), with a
compact two-column layout where appropriate. Preliminary owner-approved direction: compact identity/
state/error row; Actions and Tracking in adjacent columns; Move Axis and Manual Slew in adjacent
columns; Slew to Coordinates as a compact full-width section; STOP readily accessible alongside
movement controls. Preserve all existing operations, safety behavior and command semantics. The final
visual design must be agreed with the owner before implementation.

### UI04.1 — Compact coordinate entry

Replace the six separate coordinate fields with one RA text field and one DEC text field, plus one
SLEW button, on the same row where screen width permits. Support convenient copy/paste and strict
parsing/validation (sexagesimal and decimal; RA decimal values are hours, DEC decimal values are
degrees; signed declination and valid ranges preserved). Do not silently normalize invalid input or
initiate unintended movement; disable SLEW while coordinates are invalid. Reuse a single
coordinate-validation and movement path; finalize the accepted input grammar during the future
implementation design review.

### AST06 — Bright-star catalog (focusing)

A fixed local catalog of 38 named bright stars (20 southern, 18 northern) for focusing-target
selection, integrated into Slew to Coordinates. Selecting a star fills the existing RA/DEC fields but
never initiates movement (movement requires an explicit SLEW action). Catalog coordinates are ICRS
J2000.0 (SIMBAD / Yale Bright Star Catalogue), precessed to mean-of-date with proper motion for the
nearby high-proper-motion stars; filtering (≥30° altitude) and ordering (hemisphere/meridian
preference, then brightness, then altitude) run in the gateway. Implemented independently of MA09,
AST01 and AST02; no Sync, alignment, autofocus or new Alpaca commands.

## STOW01 — Configurable Storage Position

**Status: Completed — owner-accepted and closed.** CP0 (design) approved; CP1 (implementation)
completed and independently reviewed; CP2 (physical validation and owner acceptance) completed. The
approved functional and architectural contract and the implementation record live in
[`analysis/STOW01_CP0_DESIGN.md`](analysis/STOW01_CP0_DESIGN.md).

### Motivation

The BFT telescope uses a plastic optical tube. Leaving the tube horizontal during prolonged storage may
contribute to mechanical deformation under its own weight. The owner wants a convenient storage
position — preferably with the optical tube vertical — to which the mount can be returned before
powering it off and storing it. The capability applies to all supported mount profiles, not only BFT.

### Functional scope

**Set Stow** — store the current mechanical position of both axes as the configured storage position;
one configurable storage position per mount; persisted across application and device restarts; no
movement is initiated; HOME, PARK and the astronomical synchronization reference are not modified.

**Go to Stow** — move the mount to the previously configured mechanical storage position; tracking is
not resumed after arrival; the mount is left stationary and operational. It is allowed from PARKED
(UNPARK is issued automatically), terminates a maintained tracking session, and reuses the existing
mechanical `SLEW_TO`. It rejects active motion, a fault and an uncertain reference, and defaults to
(0,0) only when no position has ever been configured.

### Architectural constraints

STOW is a stored mechanical position, not a new operational state. It preserves the existing behavior
and semantics of HOME, SET HOME, FIND HOME, PARK, UNPARK, STOP, SYNC, tracking, manual movement and
standard astronomical GOTO. In particular:

- STOW is independent of PARK, and going to STOW does not mark the mount as parked.
- STOW coordinates are mechanical axis coordinates, not celestial RA/DEC; they are independent of
  astronomical time, geographic location and synchronization corrections.
- Reuse the existing mechanical movement capabilities (SLEW_TO); preserve
  mechanical position authority in the firmware; introduce no new motion engine.
- Do not introduce new firmware protocol commands.
- Do not extend or modify the standard Alpaca contract.
- Preserve the existing AST01 synchronization reference during ordinary STOW movement.
- Respect the existing operation admission, serialization and safety mechanisms.

### Safety requirements

- Respect all configured mechanical limits; never bypass existing motion protections.
- Preserve STOP and movement cancellation behavior.
- Do not execute movement automatically at startup, shutdown or disconnection.
- Do not redefine the mechanical HOME reference.
- A stored position must not be used when the mechanical position reference is invalid or uncertain.

### Independence from HOME, PARK and UNPARK

STOW does not redefine HOME, does not reuse the PARK mechanism, does not mark the mount parked, and
does not require Unpark to resume normal operation after arriving at the storage position. SET HOME
does not invalidate, clear or modify stored STOW coordinates.

### Design decisions (resolved in CP0)

- **Persistence** — the existing `mount_panel/config.json` (site/guide-rate file); STOW positions in a
  `map` keyed by the handshake `DeviceID` (profile-level isolation; no physical-device registry).
- **Identity** — the session-bound `captureSession().caps.DeviceID`; empty identity rejected.
- **Coordinates** — mechanical axis degrees, nullable fields so an explicit (0,0) is distinguishable
  from missing; default (0,0) only when unconfigured, never on a failed config load.
- **UI** — SET STOW next to SET HOME in Settings; GO TO STOW next to HOME in Actions.
- **Movement** — a single `opMu`-serialized composite: UNPARK (if parked) → TRACKING_STOP (if
  tracking) → SLEW_TO.
- **No firmware changes.**

## ALP01 — Logical Alpaca Device Architecture

**Status:** **CLOSED — owner-accepted.** CP0 (inventory + architectural design) was accepted; **CP1
(structural package migration), CP2 (common-infrastructure independence) and CP3 (unified logical
Switch) are complete**, and **CP4.1 (common Alpaca HTTP protocol compliance), CP4.2 (discovery,
management and server lifecycle compliance), CP4.3 (common device interface compliance), CP4.4
(Telescope interface compliance), CP4.5 (Focuser interface compliance), CP4.6 (Switch interface
compliance), CP4.7 (ObservingConditions interface compliance), CP4.8 (integral reconciliation and
residual corrections), CP4.8-R01 (final connection admission and residual reconciliation),
CP4.8-R02 (complete logical connection admission) and CP5 (comprehensive automated regression) are
complete. The four CP4.8 owner decisions are resolved and implemented:
**ALP10** (retain identifiers, accepted), **ALP15** (SiteElevation → float64), **ALP18** (optical
properties → PropertyNotImplemented) and **ALP20** (effective connection semantics, now guarded across
all four adapters); CP4.8-R01 closed **ALP33** (Refresh → MethodNotImplemented); CP4.8-R02 reclassified
**ALP32** as partial (gateway acquisition age implemented; precise physical age firmware-limited).
CP5 added production HTTP-level tests (closing the Telescope PUT test-helper gap) and confirmed the
complete host regression (`go build`/`vet`/`test`/`test -race`, integration compile/vet) with no
defect reproduced. **CP5-R01** (NINA 3.2 Manual Control regression) established the root cause and, by
owner decision, restored `CanSlew=true` as a NINA interoperability exception (ALP11 → ACCEPTED;
synchronous slew remains unsupported). **CP5-R02/R03** established that the FindHome `position_uncertain`
was a correct firmware rejection of an unestablished reference, and corrected the Mount Panel
presentation to surface mechanical-reference uncertainty (status + coordinate gating + Alpaca
`ErrPositionUncertain` → 1035) without any movement/firmware change. **CP5-R03-R01** confirmed the
startup uncertainty is correct firmware safety behavior (USB power without motor power, then motor
power restored, reference remaining uncertain) — no firmware defect, no investigation item.
**CP6-R01** corrected the stale `TestConnectDisconnect` (test-only, reflecting the approved
effective-connection contract; original failure preserved). The owner then confirmed that all
applicable CDC and Alpaca integration tests pass on Monturita (accepted as the representative physical
platform), and **CP8 closes ALP01**: the owner confirms NINA interoperability works correctly and
authorizes complete closure. Final validation disposition — host build/vet/test/race and frontend PASS;
Monturita CDC and Alpaca PASS (owner-confirmed); H300/BFT not repeated (owner decision); NINA PASS
(owner-confirmed); **ConformU NOT RUN** (deferred by the owner closure decision). No formal
ASCOM/Alpaca certification is claimed. The accepted deviations (loopback ALP09, identifiers ALP10, the
`CanSlew` interoperability exception ALP11, temperature aggregation ALP21) and the unresolved normative
limitations (ALP19 EquatorialSystem — NOT VERIFIED; ALP29 physical capability readback — NOT VERIFIED;
ALP32 measurement age — PENDING partial; ALP42 native-platform runtime — deferred) are preserved. The
CP0 design is
[`analysis/ALP01_CP0_DESIGN.md`](analysis/ALP01_CP0_DESIGN.md); the
persistent compliance register is [`analysis/ALP01_COMPLIANCE_AUDIT.md`](analysis/ALP01_COMPLIANCE_AUDIT.md).

The previously registered **SW01/SW02 "Unified Alpaca Switch Device"** initiative is consolidated
into ALP01: the unified logical Switch device is ALP01's CP3, and its full scope (firmware
inventory, unified switch channels, stable identifiers, availability transitions, and NINA
interoperability) is carried into the ALP01 checkpoint plan unchanged.

### Owner-approved architecture

Alpaca packages represent **logical astronomical device types**, not physical firmware devices.
Three responsibilities stay distinct: firmware (hardware control and safety), Go device models
(`mount`/`eaf`/`fan`/`amb`), and Alpaca adapters (standard astronomical interfaces). The approved
package organization and migration are:

    internal/alpaca           (common infrastructure — unchanged name)
    internal/alpacatelescope  (was mountaplaca)
    internal/alpacafocuser    (was eafaplaca)
    internal/alpacaswitch     (was fanaplaca)
    internal/alpacaweather    (was ambaplaca)

The common `alpaca` layer owns the HTTP server, UDP discovery, management endpoints, request
parsing, response serialization, transaction ids and common errors — and must not depend on the
operational state of MOUNT/EAF/FAN/AMB, so a physical-device failure never suppresses discovery of
the complete server. The physical models and protocol packages are preserved unchanged.

### Implementation checkpoints

CP1 package restructuring → CP2 common-infrastructure independence → CP3 unified Switch + FAN mode
representation → CP4.1 common HTTP protocol compliance (ALP01–ALP05) → CP4.2 discovery/management/
server lifecycle compliance (ALP04, ALP06, ALP08, ALP41, ALP42) → CP4.3 common device interface
compliance (ALP12, ALP39, ALP40; ALP10/ALP20 proposed) → CP4.4 Telescope interface compliance (ALP11,
ALP13, ALP14, ALP17; ALP15/ALP18 owner decisions) → CP4.5 Focuser interface compliance (ALP21, ALP22,
ALP23, ALP34-Focuser) → CP4.6 Switch interface compliance (ALP24–ALP30, ALP34-Switch) → CP4.7
ObservingConditions interface compliance (ALP31–ALP35, ALP34-ObservingConditions, ALP27 residual) →
CP4.8 integral reconciliation and residual corrections (ALP04/ALP06 residuals, ALP12 Action,
ALP16, ALP19, ALP25, ALP27, ALP32/ALP33, owner decision matrix) → CP5 automated acceptance coverage →
CP6 ConformU + controlled
physical integration → CP7 NINA interoperability → CP8 formal closure. Entry/exit criteria are in
the design document.

### Compliance backlog and deferred decisions

The explicit Alpaca compliance backlog, the six owner decisions (including the authoritative
35-findings register, the unified switch channel table, the FAN mode representation, and any
externally observable identity change), and the acceptance strategy are recorded in
[`analysis/ALP01_CP0_DESIGN.md`](analysis/ALP01_CP0_DESIGN.md) (§10, §12).

### Restrictions

ALP01 does not modify firmware, protocols, or the frontend; it does not redesign the physical device
engines or begin STOW01 or unrelated initiatives.

## NINA01 — NINA Framing Assistant integration

**Status:** implemented; owner functionally validated. Final closure awaits the owner's test results
(see [`analysis/NINA01_CP0_DESIGN.md`](analysis/NINA01_CP0_DESIGN.md)). Two independent sub-scopes.

### Motivation

The operator focuses on a bright star before imaging. NINA01 adds a **Send to NINA** action to the
existing bright-star selector that sends the selected AST06 star (its J2000 RA/DEC) to the Framing
Assistant of a chosen local N.I.N.A. instance with the Advanced API V2 plugin enabled. It also revises
the AST06 recommendation *ordering* so the polar-alignment workflow (Three Point Polar Alignment →
star focusing → imaging) surfaces polar-proximate stars first.

### Functional scope

- Discover local N.I.N.A. Advanced API V2 instances by bounded concurrent localhost probing of ports
  1888–1895; identify by the connected camera name (profile/endpoint fallback); deterministic port
  order; on-demand refresh only (no background polling).
- Send the selected star's J2000 coordinates (RA/DEC in decimal degrees, rotation 0) to the target
  instance's Framing Assistant. Coordinates only — never telescope motion, sync, plate solving,
  acquisition or sequencing. The destination identity is re-verified against a fresh discovery before
  each send.
- AST06 ordering: polar angular distance (ascending) → magnitude (ascending) → altitude (descending) →
  catalog order; eligibility/visibility filters unchanged.

### Architectural constraints

- Isolated `internal/nina` package (Go stdlib HTTP client, redirect refusal, loopback+range endpoint
  validation); two additive `ui.App` bindings (`NinaDiscover`, `NinaSendFraming`); no new dependencies,
  configuration or background polling.
- No firmware, serial protocol, mount domain authority or Alpaca contract changes.
- Revises the AST06 ordering contract (see [`analysis/AST06_DESIGN.md`](analysis/AST06_DESIGN.md) §3).

## NINA02 — Dual Scope Alignment

**Status:** **Implementation and automated validation complete; physical validation pending.** CP0
approved; CP1/CP1.1 delivered, with the independent-review passes, the offline OpenNGC catalog, and the
final source-level validation (including the N.I.N.A. mount identity-contract correction). Physical
validation (CP2) is the owner's to perform; no physical acceptance is claimed. Design and source/API
findings in [`analysis/NINA02_CP0_DESIGN.md`](analysis/NINA02_CP0_DESIGN.md); nothing committed.

### Motivation

Long-focal-length telescopes often cannot plate-solve reliably (too few stars in field). NINA02 uses a
wide-field guidescope as a calibrated astrometric reference for the main telescope, without requiring
perfect mechanical alignment between the two optical axes.

### Functional scope

- Select two distinct local N.I.N.A. Advanced API V2 instances (Main Telescope, Guidescope), identified
  by camera/profile name — never by transient port — and independent of any mount_panel mount connection.
- Calibrate the relative optical displacement from two simultaneous plate-solves (one per instrument),
  using the plate solvers configured in the respective N.I.N.A. instances. Never issues mount SYNC /
  slew / reslew / reference change.
- Single-point instrument-frame transform in Go (main telescope's solved PositionAngle + local tangent
  basis; RA wraparound, declination scaling, J2000, zero offset, flip). Valid for fixed-camera
  equatorial mounts; the pier side is explicitly selected by the operator, not inferred from hour angle
  (no multi-point flexure model).
- Named calibration profiles persisted under the gateway config convention (`dual_scope.json`), keyed by
  N.I.N.A. profile + camera identity (never transient port).
- Object resolution by name/catalog designation via CDS Sesame (J2000).
- Compute and send the adjusted J2000 guidescope coordinates (coordinates only, via the existing
  `nina.SetCoordinates`) so the main telescope centres the chosen object; the operator runs Slew and
  Center in N.I.N.A.

### Architectural constraints

- Reuses `internal/nina` (discovery, client, endpoint validation, `SetCoordinates`); adds a plate-solve
  request (`CaptureSolve`) and a new `internal/dual_scope` domain (transform, resolver, profiles,
  calibrate); additive `ui.App` bindings and a Tools-tab panel.
- No firmware, serial protocol, mount domain authority or Alpaca contract change; no new plate-solving
  engine, no automatic telescope movement, no guiding/imaging pipeline.

## PEC01 — RA-only Periodic Error Correction

**Status:** CP3.1 (gateway MOUNT v7 migration) **closed — owner-validated** (host regression/race/vet
green; physical integration pending). CP4.0 (learning-algorithm design) **accepted**; CP4.1 (isolated
offline prototype, `tools/pec_prototype/`) **validated**; CP4.2.1 supervised capture **field-validated** —
6095 captured PulseGuide commands matched their PHD2 guide-log corrections in direction and duration,
demonstrating **command-only reconstruction feasibility** with real observations (not compensated
guiding performance). CP4.2.2a (isolated mathematical learning engine) is **closed — owner-validated**
(the R03 harmonic-family-ambiguity correction passed owner-executed tests). CP4.2.2b (model management
+ persistence) is **closed — owner-validated** (all owner-executed tests passed). CP4.2.3a (isolated
phase recovery + pre-activation validation) is **closed — owner-validated**. CP4.2.3b (runtime phase
recovery, PEC activation and safety) is **implemented and pending independent review and owner
validation**. CP4.2.4a (harmonic-family discovery fix + offline `cmd/pecgen` model tool) is
**closed — owner-validated** (real H300 offline: East 854.1 s, 3 components, 62.9 % held-out
improvement; West 856.7 s, 3 components, 55.3 %). CP4.2.4b (single-action session authorization with
automatic flip recovery) is **implemented and pending source review and owner validation** — see
[`analysis/PEC01_CP4_2_4B_DESIGN.md`](analysis/PEC01_CP4_2_4B_DESIGN.md). The firmware
owns mathematical evaluation, motion admission and execution (PEC01
CP0–CP2, implemented and host-validated in `mount_firmware`); the gateway owns learning, model
persistence, phase estimation, confidence and activation decisions (future checkpoints). See
[`analysis/PEC01_CP4_2_DESIGN.md`](analysis/PEC01_CP4_2_DESIGN.md) and
[`analysis/PEC01_CP4_DESIGN.md`](analysis/PEC01_CP4_DESIGN.md).

### Motivation

Mechanical periodic error (predominantly wave-generator-locked, ≈63–64 ″ peak-to-peak on the H300) is
a repeatable disturbance PEC corrects open-loop. MOUNT v7 adds the firmware execution surface —
`PEC_CONFIG` (command 19) loads the RA-only component model, `PEC_ENABLE` (command 20) activates it,
and STATE reports `pec_active` and `pec_velocity_dps` — while the gateway owns the model and
activation decisions.

### Scope

- **CP3 (gateway MOUNT v7 migration):** the gateway speaks `proto = 7`, parses the 26-field STATE,
  serializes `PEC_CONFIG`/`PEC_ENABLE`, and records the PEC model and telemetry in the audit log
  (schema v6, history discarded by owner decision). No learning, activation, persistence or UI.
- **Deferred (KISS/YAGNI):** learning algorithm, phase estimation, confidence, model persistence
  (future `config.json`), automatic activation, UI.

### Architectural constraints

- Learning is **supervised and operator-controlled** (Start/Pause/Resume/Stop → fit → Evaluate →
  Accept/Discard); no continuous automatic learning. Only the accepted model persists in `config.json`.
- The durable PEC model persists in `config.json` (D-PEC7), never the audit database (a disposable
  event trail).
- No firmware change in the gateway checkpoint; no Alpaca surface (ITelescopeV4 has no PEC property);
  no UI change.

## Current checkpoint

**Current status (ASTRO01 complete).** ASTRO01 is **formally closed**: ASTRO01.7.7, ASTRO01.8
(Stages A/B/C + qualitative Stage D) and ASTRO01.9 (documentation consolidation) are all accepted and
closed, with final independent review and owner acceptance approved. The consolidated baseline is
firmware commit `2fb709477886e291d1cf7d1149a7fb6a51dfcc44` and gateway commit
`66e01f6e2b0621f6a844fd695f19040399fcacc5`. The post-ASTRO01 backlog is registered above and was
not begun at closure; the final documentation commit and the `extract_maths` → `main` merge have
since been completed and pushed by the owner. See
[`ASTRO01_CLOSURE_REPORT.md`](mount_firmware/docs/ASTRO01_CLOSURE_REPORT.md).

Historical checkpoint narrative (preserved):

ASTRO01.7.5.3 and ASTRO01.7.5.4 are closed as owner-validated Go development
checkpoints (not integrated or physical validation). ASTRO01.7.5.4 — session
lifecycle, authorization renewal and reconciliation — delivered the approved A3
architecture (session-bound motion-intent admission, serialized authorization
publication, the session-bound renewal worker, obsolete-session isolation), with
owner-confirmed build, vet and race-enabled Go regression success; see
[`mount_firmware` `analysis/ASTRO01_7_5_4_SESSION_RENEWAL_RECONCILIATION_ANALYSIS.md`](mount_firmware/docs/analysis/ASTRO01_7_5_4_SESSION_RENEWAL_RECONCILIATION_ANALYSIS.md)
and audit checkpoints K.3.77–K.3.84. A race-enabled pass does **not** establish
exhaustive concurrency correctness, and a Go pass does **not** establish physical CDC
timing.

ASTRO01.7.5.5 — integrated validation (build + unit test + CDC against a live mount) — is
in **analysis**; see
[`mount_firmware` `analysis/ASTRO01_7_5_5_INTEGRATED_VALIDATION_ANALYSIS.md`](mount_firmware/docs/analysis/ASTRO01_7_5_5_INTEGRATED_VALIDATION_ANALYSIS.md).
Its execution is not authorized.

The **MOUNT v4 firmware** implementation proceeds in six authorized checkpoints (firmware C
first, Go/protocol later): 1. Continuous configuration and unified TRACKING (**checkpoint 1
complete and owner-validated** — audit K.3.133); 2. MoveAxis and PulseGuide interaction
(**complete and owner-validated** — audit K.3.135, K.3.137); 3. Finite-positioning transitions
(**complete and owner-validated** — audit K.3.134, K.3.138); 4. Control operations
(**complete and owner-validated** — audit K.3.139); 5. MOUNT v4 protocol consolidation
(**complete and owner-validated** — audit K.3.140); 6. Complete firmware validation
(**complete and owner-accepted** — audit K.3.141). The MOUNT v4 mechanical firmware
implementation is **complete and its production code is now frozen**; physical validation and
ASTRO01.7.7 (obsolete C astronomy cleanup) were then completed.

The **MOUNT v4 gateway migration** proceeds in the GO-CP sequence (the analysis `GO-CP0` and the
GO-CP1…GO-CP5 records live in the gateway's own documentation at
`analysis/ASTRO01_GOCP0_GATEWAY_MIGRATION_ANALYSIS.md`): **GO-CP1 — MOUNT v4 protocol
migration — implemented and owner-validated** (audit K.3.142); **GO-CP2 — `opMu` replaces A3 —
implemented and owner-validated** (audit K.3.143); **GO-CP3 — consumer simplification + E532/E533/E534 —
implemented and owner-validated** (audit K.3.144); **GO-CP4 — functional and integration regression
consolidation — implemented and owner-validated** (audit K.3.145); **GO-CP5 — final gateway audit and
integration readiness — implemented, pending owner validation** (audit K.3.146). Operational deployment
remains deferred to the coordinated activation stage (ASTRO01.7.6).

**Checkpoint-5 note (protocol v4).** The firmware now speaks MOUNT protocol v4 (`proto = 4`):
command id 6 is the unified `TRACKING` (two velocity parameters) and id 7 (`TRACKING_UPDATE`) is
retired and unassigned. This is a breaking revision requiring coordinated firmware and gateway
deployment; the temporary incompatibility with the existing v3 gateway is intentional during
development and must not be operationally deployed before the coordinated activation increment
(ASTRO01.7.6). *(Historical: the final consolidated protocol is **MOUNT v5**, `proto = 5`.)*

**Checkpoint-3 carry-over (D18 compliance defect — audit K.3.134).** Resolved in checkpoint 3
(K.3.138): a finite axis truncated by an unexpected limit now reports `GEN_FINISH_LIMIT` as soon as it
is clamped and settled, so the coordinator stops the other axis immediately rather than waiting for the
originally planned trajectory to expire.

Remaining ASTRO01 increments (approved cleanup sequence, in order — not merged or renumbered):

- **ASTRO01.7.6** — the astronomical activation was delivered by the gateway GO-CP migration
  (the Go astronomical authority is active), and the consolidated MOUNT v5 firmware/gateway
  architecture is owner-accepted (Stages A–C functional integration). What remains deferred is
  the **coordinated operational release certification**, i.e. the quantitative physical
  characterization (future work) — not a pending code milestone. AST-000 preserved until its Go
  replacement is validated.
- **ASTRO01.7.7** — removal of the obsolete firmware C astronomy:
  - **CLEAN-CP1.1** — firmware astronomy (`main/mount`, `main/geometry`, `slew_ramp`,
    `proto_query`) removed (audit K.3.154).
  - **CLEAN-CP1.2** — legacy motors machinery + the FW-07 guide-MRES correction (K.3.155).
  - **CLEAN-CP1.3** — package and header organization (owner-accepted, audit K.3.157).
  - **CLEAN-CP2** — gateway Go cleanup (owner-accepted, audit K.3.158).
  - **CLEAN-CP3** — Wails/frontend cleanup (owner-accepted, audit K.3.159).
  - **CLEAN-CP4** — coordinated H300 rename (owner-accepted, audit K.3.160).
  - **CLEAN-CP5** — residual audit and documentation reconciliation (owner-accepted, audit K.3.161).
  - **CLEAN-CP5.1** — repository hygiene + logical Alpaca identity + mechanical/CAPS analysis
    (owner-accepted, audit K.3.162).
  - **CLEAN-CP5.3** — mechanical capability authority + MOUNT v5 (owner-accepted, audit K.3.163).
  See [`mount_firmware` `analysis/ASTRO01_7_7_CLEANUP_ANALYSIS.md`](mount_firmware/docs/analysis/ASTRO01_7_7_CLEANUP_ANALYSIS.md)
  (K.3.153–K.3.164). CLEAN-CP0 through CLEAN-CP5.3 are owner-accepted; ASTRO01.7.7 is closed.
- **ASTRO01.8** — equivalence, safety and regression validation (Stages A/B/C + qualitative Stage D
  accepted and closed; see the closure report and audit K.3.166).
- **ASTRO01.9** — final consolidation and closure (documentation-only; accepted and closed).

Outstanding physical validation (from the original plan, preserved in
`docs/audit/Plan_Global_Mount_Firmware.md`): REF02 integral physical validation on
all three mounts; MA04 physical drift diagnosis/closure; MA05 mechanical validation
under load; the experimental `max_continuous_dps` ceiling and the 250 ms/100 ms
authorization timing. Quantitative physical characterization (measurement methods,
instrumentation, uncertainty and a reproducible baseline) is future work, not yet performed.

**Next action.** **ASTRO01 is complete and formally closed** (ASTRO01.7.7, ASTRO01.8 and ASTRO01.9
all accepted and closed), and the final documentation commit plus the `extract_maths` → `main` merge
have since been completed and pushed by the owner. **UI04/UI04.1 are implemented and owner
functionally accepted**, with the UI02 sidereal-speed-label and UI03 compact-status presentations
folded in — see [`analysis/UI04_CP0_DESIGN.md`](analysis/UI04_CP0_DESIGN.md). **USB01 and UI01 are
implemented, owner-accepted and closed** — see
[`analysis/USB01_CP0_DESIGN.md`](analysis/USB01_CP0_DESIGN.md). **AST06 (bright-star catalog) is
implemented, owner-accepted and closed** — see
[`analysis/AST06_DESIGN.md`](analysis/AST06_DESIGN.md). **AST01 (Sync and astronomical reference) is
technically closed by owner decision.** Production implementation is complete (CP0–CP5); the host
regression and race detector passed (`go build`/`go vet`/`go test`/`go test -race`); and automated
physical integration passed on all three profiles (H300, BFT, Monturita) as confirmed by the owner. The
coverage matrix is [`analysis/AST01_VALIDATION_MATRIX.md`](analysis/AST01_VALIDATION_MATRIX.md); the
design is [`analysis/AST01_CP0_DESIGN.md`](analysis/AST01_CP0_DESIGN.md); the hardware procedures are
[`analysis/AST01_HARDWARE_VALIDATION.md`](analysis/AST01_HARDWARE_VALIDATION.md). **NINA
interoperability validation is deferred, not failed**; it will be performed separately and does not
block subsequent roadmap initiatives. Any unexecuted operator-assisted procedures remain recorded as
**NOT RUN**. The coordinated operational release certification (ASTRO01.7.6) and the outstanding
quantitative physical characterization remain deferred.

**ALP01 is CLOSED — owner-accepted.** CP0 through CP8 are complete; the owner confirmed NINA
interoperability works correctly and authorized closure. Monturita CDC and Alpaca integration PASS
(owner-confirmed); ConformU is NOT RUN (deferred by the owner closure decision). The four CP4.8 owner
decisions are resolved and implemented (see the ALP01 section below). Preserved unresolved normative
limitations (not implementation defects): ALP19 EquatorialSystem (NOT VERIFIED), ALP29 physical
capability readback (NOT VERIFIED), ALP32 measurement age (PENDING partial), ALP42 native-platform
runtime verification (deferred).

**NINA01 is implemented and owner functionally validated.** CP0 approved (both streams); CP1
implemented; CP2 final validation and closure is in progress — final closure awaits the owner's test
results. See [`analysis/NINA01_CP0_DESIGN.md`](analysis/NINA01_CP0_DESIGN.md).

## Historical and normative references

- Historical roadmap snapshot (v1.2, 2026-11-29): `mount_firmware` `docs/audit/Plan_Global_Mount_Firmware.md`.
- Historical audit + decision/finding registers: `mount_firmware` `docs/audit/ASTRO01_AUDIT.md`.
- Normative decisions: `docs/adr/` (this repository).
- Product/architecture: `docs/PRODUCT_AND_ARCHITECTURE.md` (this repository).
- Protocol: `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md` / `mount_firmware/docs/specifications/PROTO01_COMMON.md`.
- PERF01 contract: `docs/specifications/PERF01.md` (this repository).
- Closure report: `mount_firmware/docs/ASTRO01_CLOSURE_REPORT.md`.
