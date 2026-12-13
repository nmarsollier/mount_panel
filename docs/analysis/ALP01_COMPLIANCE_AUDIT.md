# ALP01 — Alpaca Compliance Audit Register

**Status:** persistent cross-checkpoint review artifact. This register is reviewed at every
subsequent ALP01 patch delivery; it is not a one-time CP4 checklist.

**Origin.** ALP01–ALP35 were produced during an independent review outside the repository and are
supplied here verbatim (identifiers, descriptions and preliminary classifications preserved).
They are **preliminary audit findings, not 35 independently certified standards violations.**
ALP36–ALP40 are the 14 source-derived CP0 findings (`docs/analysis/ALP01_CP0_DESIGN.md` §10.1)
reconciled against ALP01–ALP35: overlapping findings are cross-referenced rather than counted as
independent defects, and only genuinely new findings received additional identifiers.

**Package naming.** Affected files are listed at their current (post-CP3) locations. Historical name
mapping (CP1 then the CP3 Alpaca-first rename): `mountaplaca → alpacatelescope`,
`eafaplaca → alpacafocuser`, `fanaplaca → alpacaswitch`, `ambaplaca → alpacaweather`. Historical
audit records are preserved unchanged; the mapping above is for navigation only.

**Status legend:** `PENDING` — open, not yet dispositioned; `RESOLVED` — corrected with evidence;
`REGRESSION` — previously resolved, since reintroduced; `NEW` — added after the original review;
`ACCEPTED` — retained as an approved product decision (not a defect); `NOT VERIFIED` — no
noncompliance is assumed until normatively verified.

**Checkpoint legend:** `CP1` structural rename · `CP2` common-infrastructure independence ·
`CP3` unified Switch + FAN mode · `CP4` standards compliance corrections · `CP7` NINA
interoperability · `—` no code checkpoint (policy/verification only).

---

## 1. Common HTTP protocol and communication

| ID | Description | Affected files (target pkg) | Classification | Verification | CP | Status |
|---|---|---|---|---|---|---|
| ALP01 | GET parameter lookup is case-sensitive despite the applicable Alpaca case-insensitivity requirements | `internal/alpaca/params.go` (`alpaca`) | Normative — HTTP | ASCOM Alpaca: parameter keys are case-insensitive | CP4.1 | RESOLVED |
| ALP02 | Registered HTTP routes are case-sensitive; verify against normative path-handling requirements | `internal/alpaca/engine.go` | Normative — HTTP | ASCOM Alpaca: paths are lowercase and case-sensitive | CP4.1 | RESOLVED |
| ALP03 | Incomplete HTTP error handling; distinguish malformed protocol requests, valid device errors and internal server failures | `internal/alpaca/engine.go`, `http.go` (`alpaca`) | Normative — HTTP | ASCOM 400 for bad paths; 200 for device errors | CP4.1 | RESOLVED |
| ALP04 | ClientID and ClientTransactionID validation, malformed identifiers and management transaction responses require review | `internal/alpaca/http.go`, `params.go`, `management.go` (`alpaca`) | Normative — HTTP | ASCOM ClientTransactionID echo + uint32 domain | CP4.2 | RESOLVED |
| ALP05 | JSON serialization errors are ignored; non-finite response values may produce invalid JSON or misleading success responses | `internal/alpaca/response.go` (`RawJSON`, `RawFloat`) | Normative — HTTP | JSON validity / finite-number handling | CP4.1 | RESOLVED |
| ALP06 | HTTP server timeout, resource-limit, startup-error and lifecycle handling require review | `internal/alpaca/serve.go`, `discovery.go`, `main.go` | Normative — HTTP | ASCOM server behavior | CP4.2 | RESOLVED |

> **ALP01–ALP05 CP4.1-R02 disposition.** The ASCOM Alpaca API Reference distinguishes GET query
> parameters (keys case-insensitive) from PUT form parameters (API-defined casing), and
> `ClientID`/`ClientTransactionID` follow the same method-specific source (query for GET, form body for
> PUT). Implemented: `Param`/`ParamRaw`/`ClientTransactionID` use a single method-aware lookup — GET
> reads the query case-insensitively, PUT reads the form body case-sensitively, value casing preserved,
> and `ParamRaw` distinguishes absent from present-but-empty; the `admit` middleware parses the form
> once and rejects malformed requests, unsupported PUT content types, duplicate/conflicting parameters
> (a documented communication-robustness policy — the spec does not prescribe duplicate handling), and
> malformed or duplicate transaction identifiers with HTTP 400; `NoRoute`/`NoMethod` return 400;
> `WriteValue` returns HTTP 500 for empty or invalid raw JSON, and `RawFloat`/`RawJSON` return empty
> (never `null`) so a serialization failure propagates to the response boundary. ALP02's
> case-sensitivity defect hypothesis is **disproven** (Gin already matches paths case-sensitively); the
> only change is disabling the trailing-slash redirect as a robustness improvement. Gin's Recovery
> already returns 500 without exposing a stack trace. ALP04 remains **partially resolved**: device
> `ClientID`/`ClientTransactionID` validation and echo are done, but management-endpoint transaction
> responses are deferred to CP4.2.

## 2. Discovery, management and identity

| ID | Description | Affected files (target pkg) | Classification | Verification | CP | Status |
|---|---|---|---|---|---|---|
| ALP07 | UDP discovery is suppressed when MOUNT reports an operational error | `internal/alpaca/discovery.go` | Structural + behavioral | §4 CP0: physical-device failure must not suppress discovery | CP2 | RESOLVED |
| ALP08 | Discovery request validation uses substring matching rather than validating the specified discovery message | `internal/alpaca/discovery.go` | Normative — discovery | ASCOM Alpaca Discovery prefix + version byte | CP2 | RESOLVED |
| ALP09 | Loopback-only deployment is a product policy, not automatically a defect. Preserve it unless the owner authorizes a change | `internal/alpaca/constants.go` (`Host`) | Product policy | Owner authorization | — | ACCEPTED |
| ALP10 | Fixed device UniqueIDs may conflict across independent gateway installations. Review global uniqueness and client compatibility | `internal/{alpacatelescope,alpacafocuser,alpacaswitch,alpacaweather}/constants.go` | Identity | ASCOM UniqueID uniqueness | CP4.8 | ACCEPTED (owner: retain identifiers; one installation per computer) |
| ALP41 | Discovery port is fixed at 32227; verify the ASCOM requirements on user-configurable discovery ports and classify accordingly | `internal/alpaca/discovery.go` | Normative — discovery | ASCOM Alpaca Discovery §5.8.1 port configurability | CP4.2 | RESOLVED |
| ALP42 | UDP listener does not explicitly configure the platform-specific socket-reuse options required for discovery port sharing (Windows/Linux/macOS) | `internal/alpaca/discovery_reuseport_{unix,windows}.go` | Normative — discovery | ASCOM Alpaca API Reference v12 §5.8.2 discovery port sharing | CP4.2 | RESOLVED |

> **ALP06 CP4.2-R02 disposition.** `Serve` binds the TCP listener before starting Discovery (so
> discovery never advertises an unavailable HTTP endpoint), returns the startup/serve error, applies a
> conservative `ReadHeaderTimeout` (10 s), `ReadTimeout` (30 s, bounding a slow/trickling request body)
> and `IdleTimeout` (120 s), bounds the request body at 1 MiB, and exposes `Shutdown` for graceful
> teardown; `main` calls `Shutdown` after the Wails UI exits. `Shutdown` waits for the whole serve
> lifecycle — HTTP server and Discovery listener — via a `done` channel, so it does not return while a
> UDP listener could still advertise. Lifecycle ordering uses a `sync.Once` (exactly-once startup), a
> `ready` channel (startup observable), and the active server reference is cleared on lifecycle end.
> `startDiscovery` returns a readiness channel (closed once the listener is bound or its startup has
> failed) and a stop function that closes the listener and waits for its receive loop to terminate; a
> UDP read error is treated as permanent and terminates the loop (the stop channel distinguishes clean
> shutdown), and a response-write error is logged. Host tests cover startup success/failure, shutdown
> during startup, repeated shutdown, exactly-once Serve, discovery request/response and no-response
> after stop, and listener termination (repeated 10× without timing failures).

> **CP4.2 residual items (assigned to CP4.8).** (1) `Shutdown`'s nil-`activeServer` branch may return
> before `serve`'s deferred Discovery cleanup completes; (2) a subsequent `Serve` call does not preserve
> the original startup error because `serveErr` is local to each `serveOnce.Do` invocation. (3) ALP04:
> complete uint32 transaction-counter rollover verification and mixed Management/device concurrent
> allocation verification. These are recorded for CP4.8 and must not be lost during audit
> reconciliation.
>
> **ALP41/ALP42 CP4.2 disposition.** Discovery port defaults to 32227 and is overridable via the
> `ALPACA_DISCOVERY_PORT` environment variable (invalid values fall back to the default with a
> warning). Socket sharing sets `SO_REUSEADDR` on Windows and `SO_REUSEADDR` + `SO_REUSEPORT` on
> Linux/macOS before binding (`golang.org/x/sys/unix`). Cross-compilation for linux/amd64,
> windows/amd64 and darwin/arm64 succeeds. **ALP42 is RESOLVED as an implementation:** the socket
> options are set, but native runtime verification of the port-sharing behavior on Windows/macOS is a
> deferred platform-validation requirement, not evidence from cross-compilation alone.

> **ALP08 CP2 validation item (resolved in CP4.2).** `TestDiscoveryResponseCarriesPort` now asserts the
> actual advertised `AlpacaPort` value (equal to `Port`), not merely the presence of the field.

> **ALP09 note.** The loopback policy is retained. A temporary local test override
> (`Host = "0.0.0.0"`) exists in the working tree by explicit owner request and is out of scope for
> this register; it is not a production change.

> **Identity amendment (CP3, owner-approved — not a regression).** The final logical identities are
> approved: `NRM TELESCOPE` / `nrm-telescope`, `NRM FOCUSER` / `nrm-focuser`, `NRM WEATHER` /
> `nrm-weather`, `NRM SWITCH` / `nrm-switch`. The `-001` instance suffix and the `"NRM - "` name
> separator were removed (the gateway exposes one logical device per type). These
> `UniqueID`/`DeviceName` changes are a deliberate identity decision, not a compliance regression.
> ALP10 (global `UniqueID` uniqueness across independent installations) remains open for CP4 —
> removing the suffix does not by itself establish global uniqueness.

## 3. Telescope

| ID | Description | Affected files (target pkg) | Classification | Verification | CP | Status |
|---|---|---|---|---|---|---|
| ALP11 | CanSlew=true while synchronous SlewToCoordinates and SlewToTarget are unsupported | `internal/alpacatelescope/capabilities.go` | Normative — Telescope | ITelescopeV4 Can* consistency | CP5-R01 | ACCEPTED (owner-approved NINA 3.2 interoperability exception; synchronous slew remains unsupported) |
| ALP12 | Standard Telescope endpoints are missing, including applicable common and unsupported-operation handlers | `internal/alpacatelescope/router.go` | Normative — Telescope | ITelescopeV4 member inventory | CP4.8 | RESOLVED (legacy `command*` + `action` + `Connect`/`Disconnect` all present) |
| ALP13 | Can* capability properties are mixed with transient operational availability; some failures may produce optimistic capability responses | `internal/alpacatelescope/capabilities.go` | Normative — Telescope | ITelescopeV4 Can* semantics | CP4.4 | RESOLVED |
| ALP14 | TrackingRate setter ignores parameter parsing errors, potentially selecting sidereal tracking after invalid input | `internal/alpacatelescope/setters.go` | Normative — Telescope | ITelescopeV4 TrackingRate | CP4.4 | RESOLVED |
| ALP15 | SiteElevation accepts only integer values instead of the required real-valued elevation domain | `internal/alpacatelescope/setters.go` | Normative — Telescope | ITelescopeV4 SiteElevation | CP4.8 | RESOLVED (float64 throughout the data path; integer configs remain compatible) |
| ALP16 | Telescope error mapping conflates communication, hardware, operational and reference failures | `internal/alpacatelescope/errors.go` | Normative — Telescope | ASCOM error-number mapping | CP4.8 | RESOLVED |
| ALP17 | AxisRates ignores the Axis parameter and may return rates for invalid or unsupported axes | `internal/alpacatelescope` (AxisRates handler) | Normative — Telescope | ITelescopeV4 AxisRates | CP4.4 | RESOLVED |
| ALP18 | Fixed aperture and focal-length properties may not describe the actual optical configuration | `internal/alpacatelescope/constants.go` | Verification | ITelescopeV4 Aperture*/FocalLength | CP4.8 | RESOLVED (fictitious values removed → PropertyNotImplemented) |
| ALP19 | EquatorialSystem must be verified against the actual astronomical coordinate model. No noncompliance is assumed until verified | `internal/alpacatelescope` (EquatorialSystem handler) | Verification | ITelescopeV4 EquatorialSystem | CP4 | NOT VERIFIED |

> **ALP11/ALP13 CP4.4 disposition.** Capability flags are now static — they report the implemented
> contract, not the mount's operational/connection state. `CanSlew` is false (only the asynchronous
> slew methods are implemented), `CanSlewAsync` is true, and the `notError()` gate was removed from
> `CanFindHome`/`CanPark`/`CanUnpark`/`CanSync`/`CanSetTracking`/`CanMoveAxis`; `CanMoveAxis` is now the
> firmware's static effective manual capability (`MoveAxisMax > 0`), false when unknown.
>
> **ALP11 CP5-R01 disposition (owner-approved).** NINA 3.2 gates its Manual Control `GroupBox`
> (`NINA/View/Equipment/Telescope/TelescopeView.xaml:563` — `GroupBox IsEnabled="{Binding Telescope.CanSlew}"`)
> and its `MoveAxis` admission (`NINA.Equipment/Equipment/MyTelescope/AscomTelescope.cs:452-454` —
> `if (CanSlew)`) on the **synchronous** `CanSlew` capability. Because this gateway implements only the
> asynchronous slew, `CanSlew=false` (the normative value) disabled the whole Manual Control section.
> The owner approved restoring `CanSlew=true` as a pragmatic NINA interoperability exception.
> **This is not strict Alpaca normative compliance**: the synchronous `SlewToCoordinates`/`SlewToTarget`
> operations remain unsupported (no route is registered), so `CanSlew=true` overstates the synchronous
> capability. `CanSlewAsync=true`, `CanSlewAltAz=false` and `CanSlewAltAzAsync=false` are preserved.
> ALP11 is reclassified **ACCEPTED**. NINA interoperability remains unconfirmed until the owner
> reconnects NINA 3.2 and verifies Manual Control is enabled.
>
> **ALP14 CP4.4 disposition.** `putTrackingRate` now checks the parse result and rejects missing,
> malformed and out-of-range (0–2) `TrackingRate` values with `InvalidValue` instead of silently
> selecting sidereal.
>
> **ALP17 CP4.4-R01 disposition.** `getAxisRates` now validates the `Axis` identifier: axes 0/1 return
> the firmware-derived rate range, the valid-but-unsupported tertiary axis (2) returns an empty
> collection (not an error), and an invalid identifier (<0 or >2, or malformed) is rejected with
> `InvalidValue`. `CanMoveAxis(2)` reports false and `MoveAxis(2)` returns `NotImplemented` without
> generating a movement command.
>
> **ALP15 CP4.4 assessment (owner approval required).** `SiteElevation` is stored as an integer in the
> mount model and its JSON config (`site_elevation`), so fractional elevations are rejected. Correcting
> to the required real-valued domain requires a mount-model and persistence change — deferred for owner
> approval.
>
> **ALP18 CP4.4 assessment (owner decision required).** `ApertureArea`/`ApertureDiameter`/`FocalLength`
> are hardcoded (0.120 m / 0.0113 m² / 0.900 m) and are not derived from actual configured optical
> equipment; returning a fictitious value is not compliant, and the correct disposition (fixed OTA,
> NotImplemented, or an optical-config field) requires an owner decision.
>
> **ALP16/ALP19 CP4.4 assessment.** The operation error mapping (`mountErrorNumber`) already
> distinguishes invalid arguments, invalid operation, parked, unset target and not-connected; the read
> mapping (`readErrorNumber`) collapses reads to `NotConnected` (a documented read contract). `ALP19`:
> the Go astronomy produces mean-of-date coordinates (J2000 precessed), closest to `equTopocentric`;
> the exact nutation/aberration semantics remain NOT VERIFIED and require independent review before
> changing the advertised `EquatorialSystem`.

## 4. Focuser

| ID | Description | Affected files (target pkg) | Classification | Verification | CP | Status |
|---|---|---|---|---|---|---|
| ALP20 | Logical Connected may report success without a corresponding physical device connection. Review all affected adapters | `internal/{alpacafocuser,alpacaswitch,alpacaweather}/common.go` (and `alpacatelescope/common.go`) | Normative — common | ASCOM Connected semantics | CP4.8 | RESOLVED (effective connection = logical intent ∧ physical availability; loss/recovery/restore semantics implemented) |
| ALP21 | Focuser temperature aggregation semantics require normative and product-level confirmation. Preserve the owner-approved algorithm pending that review | `internal/alpacafocuser/temperature.go` | Product + normative | owner-approved averaging algorithm | CP4.5 | ACCEPTED (owner-approved equal-weight aggregation is a project-specific interpretation of Temperature) |
| ALP22 | Failed asynchronous focuser operations must remain observable across power recovery before subsequent client polling | `internal/alpacafocuser` + `internal/eaf` | Normative — Focuser | IFocuserV4 + EAF fault propagation | CP4.5 | RESOLVED (IsMoving reports a driver error on a failed op_status, which survives recovery) |
| ALP23 | Focuser DeviceState operational-property validity must remain consistent with individual getters without duplicating hardware acquisition | `internal/alpacafocuser/common.go` | Normative — Focuser | IFocuserV4 DeviceState | CP4.5 | RESOLVED (UTC TimeStamp = response construction time; IsMoving/Position/Temperature consistent with getters) |

> **ALP20 CP3/R02 note.** The unified Switch's logical connection now belongs to `alpacaswitch` (a
> minimal `atomic.Bool`), independent of FAN/AMB/EAF physical state — connecting or disconnecting the
> Switch never activates, deactivates or reconnects a physical provider, and the obsolete FAN
> `Connected`/`SetConnected` methods were removed. The Focuser, Weather and Telescope adapters still
> delegate `Connected` to their physical model; the remaining normative Connected semantics for those
> adapters are recorded under ALP20 for CP4.
>
> **ALP20 CP4.3 assessment (owner decision required).** Current behavior: every adapter exposes a
> **logical** Alpaca connection (a client-controlled boolean), independent of physical USB/CDC
> availability; `Connected` reports that logical flag; `getConnecting` is always false; Focuser/Switch/
> Weather implement `Connect`/`Disconnect` as `SetConnected(true/false)`, while the Telescope omits
> them. Physical connection (USB detection, hot-unplug, manual reconnect) is owned by the models and
> never driven by Alpaca `Connect`/`Disconnect`. **Proposed minimal lifecycle:** add `Connect`/
> `Disconnect` to the Telescope (mirroring the accessories), where `Connect`/`Disconnect` set the
> logical flag, `Connecting` stays false (the link is instantaneous), and a physical disconnection is
> reported through per-operation `NotConnected` errors rather than by forcing `Connected=false`.
> Multiple Alpaca clients share one logical flag. This does not change device business rules, but it is
> a connection-policy change and requires owner approval before implementation (CP4.4).
>
> **ALP10 CP4.3 proposal (owner approval required; no implementation).** The current meaningful
> UniqueIDs (`nrm-telescope`, `nrm-focuser`, `nrm-weather`, `nrm-switch`) may collide across independent
> installations. Proposed strategy: generate one UUIDv4 per logical device on first run, persist it in a
> small JSON file in the user config directory (reusing the `deviceconn` `ports.json` pattern), and use
> it as the `UniqueID` thereafter. This is stable across restarts, IP/interface changes and physical
> reconnection, independent of firmware/hardware availability, never reassigned across device types,
> and preserves the approved `DeviceName` values. NINA profiles would need to reselect each device once
> after the change. No schema/framework change is required; the exact storage file and migration
> require owner approval.

> **ALP21 CP4.5 disposition.** The owner-approved Focuser Temperature aggregation (equal-weight mean of
> all currently valid ambient/mirror/focuser sources) is preserved unchanged; it is a documented
> project-specific interpretation of the IFocuserV4 `Temperature` property (which nominally denotes the
> focuser's own temperature). Valid zero and negative readings participate; invalid/unavailable sources
> are excluded, never treated as zero.
>
> **ALP22 CP4.5 disposition (firmware-verified).** Failed asynchronous movement is observable. Direct
> firmware evidence: `proto_operation_poll()` (`main/proto/proto_operation.c:46-47`) sets
> `s_op_status = PROTO_OP_FAILED` when the motor stops in an error state; `motors_update_power()`
> (`main/motors/motors_power.c`) re-initialises the driver on power return but does **not** touch
> `s_op_status`; a rejected `MOVE` (`proto_action.c:128-133`) returns before `proto_operation_start()`;
> a subsequent admitted `MOVE` (`proto_action.c:140-141`) calls `proto_operation_start()` (→ RUNNING,
> replacing the failure), and a session reset (`proto_session.c:48`) calls `proto_operation_reset()`.
> The Go model (`eaf/position.go` `IsMoving`) reports the driver error (0x500) on
> `STATE.OpStatus == "failed"`. The host tests are scripted and only establish the Go mapping; the
> firmware persistence is established by the source above, not by those scripted responses.
>
> **ALP23 CP4.5 disposition.** The Focuser `DeviceState` now includes a UTC `TimeStamp` (the response
> construction time, not the measurement acquisition instant — the exact acquisition time is not
> exposed by the STATE snapshot) and keeps `IsMoving`/`Position` derived from one shared STATE snapshot
> and `Temperature` from the same aggregation as the individual getters; unavailable properties are
> omitted, never fabricated.
>
> **ALP34 CP4.5 disposition (Focuser portion).** `getTemperature` now maps "no valid temperature source"
> to the driver-specific hardware error `DriverError` (0x500) rather than `NotImplemented` (1024) — the
> IFocuserV4 `Temperature` exceptions are PropertyNotImplemented, NotConnected and Driver, and a
> temporarily unavailable implemented measurement is a driver condition, not unsupported functionality.
> The Switch (CP4.6) and ObservingConditions (CP4.7) portions remain outstanding.

## 5. Switch

| ID | Description | Affected files (target pkg) | Classification | Verification | CP | Status |
|---|---|---|---|---|---|---|
| ALP24 | GetSwitch compares numeric values against zero instead of the declared minimum; DeviceState may reproduce the same inconsistency | `internal/alpacaswitch/switch.go` | Normative — ISwitchV3 | GetSwitch boolean semantics (min vs zero) | CP3 | RESOLVED |
| ALP25 | Switch setters clamp, truncate or reinterpret invalid values rather than rejecting inappropriate requests without changing hardware | `internal/alpacaswitch/switch.go` | Normative — ISwitchV3 | SetSwitch/SetSwitchValue | CP3 | RESOLVED |
| ALP26 | SetSwitchName returns success without applying the requested name | `internal/alpacaswitch/switch.go` | Normative — ISwitchV3 | SetSwitchName | CP3 | RESOLVED |
| ALP27 | Switch errors indiscriminately map hardware faults or unavailable sensor readings to InvalidValue or NotConnected | `internal/alpacaswitch/switch.go` | Normative — ISwitchV3 | per-channel error mapping | CP4.7 | RESOLVED |
| ALP28 | CanAsync does not validate the requested switch identifier | `internal/alpacaswitch/switch.go` | Normative — ISwitchV3 | CanAsync Id validation | CP3 | RESOLVED |
| ALP29 | Published switch ranges and increments require verification against actual firmware capabilities and readback values | `internal/alpacaswitch/switch.go` | Verification | FAN/EAF/AMB firmware CAPABILITIES | CP4.6 | NOT VERIFIED (manual-speed static 1..100; RPM max capability-derived with NotConnected when unknown; physical readback deferred to CP6) |
| ALP30 | Per-switch availability, independent provider failures, recovery and NINA presentation require verification | `internal/alpacaswitch` | Verification | ISwitchV3 + NINA client behavior | CP8 | RESOLVED (gateway-side host-tested; NINA interoperability owner-confirmed) |

> **CP3-R01/R04/R05 note.** `setSwitchValue` validates each channel's discrete set or declared range
> before any `int` conversion (no overflow/truncation), `switchErrorNumber` distinguishes EAF/FAN
> ERROR_STATE (0x500), lost sessions (1031) and domain rejections (1025), and the temperature ranges
> now match the physical sensor contracts (DS18B20 −55..125, SHT31 −40..125). The manual-speed and RPM
> bounds remain derived from cached firmware capabilities and are 0 before connection and after
> disconnection — a documented stability limitation retained under ALP29, not fabricated.
> (Superseded by the CP4.6 disposition below.)

> **ALP24–ALP30, ALP34 (Switch) CP4.6 disposition.** Verified against the official ISwitchV3
> documentation (`ascom-standards.org/newdocs/switch.html`): `GetSwitch` "must return False if it is at
> its minimum value, else True"; `SetSwitch(true)`/`SetSwitch(false)` select the maximum/minimum value
> respectively; `SetSwitch`/`SetSwitchValue` raise `MethodNotImplemented` "If `CanWrite()` is False for
> switch `Id`"; `SetSwitchName` raises `MethodNotImplemented` "If the switch name cannot be set by the
> client"; `CancelAsync` "must not throw a `MethodNotImplementedException`"; and the `DeviceState`
> property name "must be appended" with the controllable switch number (`GetSwitch0`…`GetSwitch6`,
> `GetSwitchValue0`…`GetSwitchValue6`, plus `TimeStamp`).
>
> **ALP24 (boolean semantics).** Confirmed, no regression: `getSwitch` returns `value != switchMin(id)`
> (never `!= 0`), `setSwitch` selects the declared maximum/minimum. Verified for a zero-min channel
> (Fan Mode 0..2, Focuser Enable 0..1), a nonzero-min channel (Manual Speed min 1) and a negative-min
> channel (temperatures min −55/−40): `TestSwitchManualSpeedBoolean`, `TestSwitchNegativeTemperature`,
> `TestSwitchFanModeBoolean`. `setSwitch(true)` for Fan Mode selects MANUAL (max), never a remembered
> intermediate value.
>
> **ALP25 (numeric validation).** Preserved unchanged; no regression. Values are validated before
> integer conversion: missing/malformed/non-finite/fractional/huge/out-of-range values are rejected
> with 1025 and transmit no physical command (`TestSwitchSetValueRejectsOverflow`,
> `TestSwitchSetManualSpeedBoundaries`).
>
> **ALP26 (SetSwitchName).** Preserved: returns 1024 (MethodNotImplemented), no fictitious success, no
> user-editable names (`TestSwitchSetSwitchNameUnsupported`).
>
> **ALP27 (error classification).** `switchErrorNumber` now also maps a locally rejected position
> representation (`eaf.ErrCounterChanged`, `eaf.ErrPositionRange`) to 1025, consistent with the Focuser
> adapter's read mapping (EAF-G10-B); previously they fell through to 1031. Full classification:
> unavailable measurement (`fan`/`amb`/`eaf` `ErrUnavailable`) → 0x500; EAF motor error → 0x500; EAF
> missing position reference → 1035; EAF/FAN `ERROR_STATE` → 0x500; `HANDSHAKE_REQUIRED` /
> `INCOMPATIBLE_PROTOCOL` → 1031; domain rejection (invalid request, out-of-range, busy) → 1025;
> plain transport error / disconnect sentinel → 1031; read-only channel write → 1024. RESOLVED.
>
> **ALP28 (CanAsync).** Preserved: `CanAsync` validates the Id then returns false; `setAsync` /
> `setAsyncValue` / `StateChangeComplete` return 1024; `CancelAsync` validates the Id and returns
> success (the spec forbids MethodNotImplemented here). No async engine is introduced
> (`TestSwitchAsyncIdentifierValidation`, `TestSwitchInvalidIDAllMembers`).
>
> **ALP29 (capability metadata).** The manual-speed range is now the static percent contract (1..100,
> the firmware compile-time `FAN_SPEED_MIN`/`FAN_SPEED_MAX`, FAN spec §6.2), never a capability-derived
> value fabricated from a zero-initialised model field. The RPM minimum is the static off value (0);
> the RPM maximum remains firmware-declared (FAN spec D6: `0..rpm_max`, currently 2200) and is reported
> as 1031 (NotConnected) — never a fabricated 0 — while the FAN provider is disconnected. `SwitchStep`
> is 1 for RPM (the running range 450..2200 advances in 1-unit increments; the 0→450 gap is the
> off/running telemetry discontinuity, not a step value — a documented semantic limitation). The RPM
> description now states it is a theoretical estimate (tachometer not wired), matching the firmware's
> `fan_get_rpm`. Physical readback of the declared limits remains NOT VERIFIED (deferred to CP6).
> `TestSwitchManualSpeedMetadataStatic`, `TestSwitchRPMMetadataCapabilityDerived`.
>
> **ALP30 (provider independence).** Preserved; the seven-channel inventory and per-provider error
> paths are independent of provider availability. NINA per-channel presentation remains unverified
> (CP7); ALP30 is not marked fully verified (`TestSwitchProviderIndependence`,
> `TestSwitchAllProvidersUnavailable`, `TestSwitchDeviceStatePartialAvailability`).
>
> **DeviceState.** The Switch `DeviceState` now appends a UTC `TimeStamp` (response construction time,
> not the measurement acquisition instant — each channel's value derives from its provider's shared
> STATE snapshot, whose exact acquisition time is not exposed; mirrors ALP23). Unavailable channels are
> omitted, never fabricated (`TestSwitchDeviceStateTimeStamp`).
>
> **ALP34 (Switch portion).** An unavailable implemented measurement (mirror/ambient/focuser
> temperature with no valid reading) maps to the driver-specific hardware error 0x500, never
> NotImplemented. `GetSwitch` and `GetSwitchValue` report the same error for the same unavailable
> channel (`TestSwitchUnavailableReadConsistent`, `TestSwitchAmbientUnavailable`,
> `TestSwitchMirrorTemperatureUnavailable`). The ObservingConditions portion remains for CP4.7.

> **ALP27 / ALP34 (Switch) CP4.7 re-correction.** The independent CP4.6 review identified that the
> ISwitchV3 `GetSwitch`/`GetSwitchValue` exception list includes `InvalidOperationException` for "a
> temporary condition that prevents the device value being returned"
> (`ascom-standards.org/help/html/M_ASCOM_DeviceInterface_ISwitchV3_GetSwitch.htm` /
> `…_GetSwitchValue.htm`). A temporarily unavailable measurement and a missing/in-flux position
> reference are that temporary condition, so `switchErrorNumber` now maps them to **1035
> (InvalidOperation)**, not the driver-specific 0x500:
> - `fan`/`amb`/`eaf` `ErrUnavailable` (sensor absent or no valid reading) → **1035** (was 0x500);
> - `eaf.ErrNoReference` and `eaf.ErrCounterChanged` (counter kept changing under local control) →
>   **1035** (the latter was 1025 in CP4.6 — an internal state change is not an invalid client argument).
> A hardware/driver fault (`eaf.ErrMotorError`, EAF/FAN `ERROR_STATE`) remains **0x500**; a locally
> rejected out-of-range position representation remains **1025**; a lost session / plain disconnect
> remains **1031**; a read-only channel write remains **1024**. `GetSwitch` and `GetSwitchValue` stay
> consistent because both share `switchErrorNumber`. The broad `*proto.Error` default → 1025 and plain
> error → 1031 mappings were reviewed and retained as defensible for the (unreachable or protocol-level)
> edge cases they cover (`TestSwitchErrorClassification`). RESOLVED.
>
> **SwitchStep residual (registered for CP4.8).** The official Switch documentation discusses rounding
> intermediate values to a supported step. Whether the existing rejection of fractional
> `SetSwitchValue` values conflicts with a mandatory rounding requirement is recorded for CP4.8 and is
> **not** implemented here (no rounding, no behavior change; any change requires a verified normative
> basis and independent review).

## 6. ObservingConditions

| ID | Description | Affected files (target pkg) | Classification | Verification | CP | Status |
|---|---|---|---|---|---|---|
| ALP31 | AveragePeriod is stored but is not applied to sensor readings | `internal/alpacaweather/observingconditions.go` + `internal/amb` | Normative — OC | ObservingConditions AveragePeriod | CP4.7 | RESOLVED |
| ALP32 | TimeSinceLastUpdate always returns zero rather than the actual reading age; empty SensorName semantics require verification | `internal/alpacaweather/observingconditions.go` | Normative — OC | ObservingConditions TimeSinceLastUpdate | CP4.8-R02 | PENDING (partial — gateway acquisition age implemented; precise physical age and the negative-value distinction are firmware-limited, so complete normative compliance is not established; R04/R06) |
| ALP33 | Refresh returns success without actually refreshing measurements | `internal/alpacaweather/observingconditions.go` | Normative — OC | ObservingConditions Refresh | CP4.8-R01 | RESOLVED (optional method → MethodNotImplemented; firmware has no on-demand refresh, R03) |
| ALP34 | Temporarily unavailable implemented sensors are mapped to NotImplemented | `internal/alpacaweather/shared.go`, `internal/alpacafocuser/properties.go`, `internal/alpacaswitch/switch.go` | Normative — OC/Focuser/Switch | error mapping for absent sensors | CP4.7 | RESOLVED |
| ALP35 | ObservingConditions SensorName handling requires verification against the standard, including empty, unsupported and invalid sensor names | `internal/alpacaweather/observingconditions.go` | Normative — OC | ObservingConditions SensorName | CP4.7 | RESOLVED |

> **ALP31–ALP35 CP4.7 disposition.** Verified against the official IObservingConditionsV2 documentation
> (`ascom-standards.org/newdocs/observingconditions.html` and the ASCOM interface docs): `AveragePeriod`
> is in hours, "All drivers must accept 0.0", and "If the device is delivering instantaneous sensor
> readings this property must return a value of 0.0"; `TimeSinceLastUpdate` is "Elapsed time (seconds)
> since last update of the sensor", empty `PropertyName` → "time since the most recent update of any
> sensor", and "Return a negative value to indicate that no valid value has ever been received";
> `Refresh` "Forces the device to immediately query its attached hardware" and is "short-lived and
> synchronous"; `SensorDescription`/`TimeSinceLastUpdate` take the caseless `SensorName` (the Alpaca
> query parameter; the COM signature calls it `PropertyName`).
>
> **ALP31 (AveragePeriod).** The AMB firmware delivers instantaneous readings only, so `AveragePeriod`
> now returns a constant **0.0** and `putAveragePeriod` accepts only **0.0** — any non-zero, negative,
> missing, malformed or non-finite value is rejected with 1025 (averaging is not implemented, and the
> value is never stored while leaving acquisition unchanged). The unused `amb.AveragePeriod` /
> `SetAveragePeriod` storage was removed (`TestObservingConditionsAveragePeriod`).
>
> **ALP32 (TimeSinceLastUpdate).** `getTimeSinceLastUpdate` now reports `time.Since(AcquiredAt)` — the
> gateway's last successful `STATE_ENVIRONMENT` acquisition time — never a constant zero and never the
> HTTP response-construction time. An implemented sensor that currently has no valid reading returns a
> negative value (−1); an empty `SensorName` returns the shared snapshot age ("any sensor"); an
> unimplemented standard sensor is 1024; a missing/unknown name is 1025; a disconnected provider is
> 1031. **Limitation (documented):** the AMB firmware exposes no per-sensor acquisition timestamp, so
> the reported age is the gateway acquisition time (a lower bound on the true sensor age), not the
> firmware's physical sampling instant; a precise firmware timestamp would require a firmware change
> (not authorized). `TestObservingConditionsTimeSinceLastUpdate` (+ `_Faulted`, `_Disconnected`).
>
> **ALP33 (Refresh).** `putRefresh` now calls `amb.RefreshEnvironment()`, which invalidates the shared
> snapshot and performs one synchronous `STATE_ENVIRONMENT` round-trip (reusing the single-flight cache
> loader, no new worker/engine); it returns success only after a real acquisition and surfaces the
> acquisition error otherwise (`TestObservingConditionsRefresh`, `…RefreshDisconnected`).
>
> **ALP34 (environmental availability).** `writeEnvironmentError` now maps an implemented sensor that is
> temporarily unavailable (`amb.ErrUnavailable`: sensor absent/faulted) to the driver-specific hardware
> error **0x500**, never NotImplemented — the IObservingConditionsV2 measurement properties raise
> `PropertyNotImplemented`, `NotConnected` and `DriverException` (no `InvalidOperationException`), so a
> driver/hardware condition is the correct class. Valid zero and negative readings are preserved
> (`TestObservingConditionsEnvironmentReads`). The three device portions are now all resolved: Focuser
> → 0x500 (CP4.5); Switch → 1035 (CP4.7 re-correction, see §5); ObservingConditions → 0x500 (here).
>
> **ALP35 (SensorName).** Confirmed the Alpaca query parameter is `SensorName` (not the COM signature's
> `PropertyName`) and is caseless. `SensorDescription`/`TimeSinceLastUpdate` now distinguish: an
> implemented sensor (temperature/humidity/dewpoint) → value/age; a valid-but-unimplemented standard
> sensor (cloudcover, pressure, rainrate, skybrightness, skyquality, skytemperature, starfwhm,
> winddirection, windgust, windspeed) → 1024; an empty `SensorName` (present but empty) → the
> "any sensor" age for `TimeSinceLastUpdate`, 1025 for `SensorDescription`; a missing or unknown name →
> 1025. `AveragePeriod` is a configuration property, not a sensor, so `"averageperiod"` is no longer
> accepted as a sensor name (`TestObservingConditionsSensorDescription`,
> `TestObservingConditionsTimeSinceLastUpdate`).
>
> **DeviceState.** The ObservingConditions `DeviceState` now appends a UTC `TimeStamp` (response
> construction time, mirroring ALP23/CP4.6) alongside the implemented `Temperature`/`Humidity`/
> `DewPoint` entries; unavailable measurements are omitted, never fabricated
> (`TestObservingConditionsDeviceStateTimeStamp`).

---

## 7. CP0 source-derived findings — reconciliation

The 14 CP0 findings (`ALP01_CP0_DESIGN.md` §10.1, C-1…C-14) are preserved. The reconciliation is:

| CP0 id | Disposition |
|---|---|
| C-1 | Genuinely new (structural) → **ALP36** |
| C-2 | Cross-referenced → **ALP07** (same defect) |
| C-3 | Genuinely new (structural) → **ALP37** |
| C-4 | Genuinely new (structural, spelling) → **ALP38** |
| C-5 | Cross-referenced → **ALP24, ALP25, ALP29** + deferred CP3 decisions D-2/D-3 |
| C-6 | Cross-referenced → **ALP25** + deferred CP3 decision "Manual Fan Speed" |
| C-7 | Cross-referenced → **ALP27** (same defect) |
| C-8 | Cross-referenced → **ALP28** (async member consistency) |
| C-9 | Cross-referenced → **ALP26** (same defect) |
| C-10 | Cross-referenced → **ALP03, ALP16** (comment-level error-number drift) |
| C-11 | Cross-referenced → **ALP34** (same defect) |
| C-12 | Cross-referenced → **ALP32, ALP33** (same defects) |
| C-13 | Genuinely new (minor) → **ALP39** |
| C-14 | Genuinely new (optional DRY) → **ALP40** |

New identifiers (genuinely new, no renumbering of ALP01–ALP35):

| ID | Description | Affected files (target pkg) | Classification | Verification | CP | Status |
|---|---|---|---|---|---|---|
| ALP36 | `alpacatelescope` is both a device adapter and the composition root, importing its sibling adapters (`alpacaweather`, `alpacafocuser`, `alpacaswitch`) to register routes and assemble `configuredDevices` | `main.go` (composition), `internal/alpacatelescope/router.go` | Structural | §4 CP0: composition point in `main` | CP2 | RESOLVED |
| ALP37 | Management endpoints, UDP discovery and `configureddevices` aggregation live in a device adapter rather than the common layer | `internal/alpaca/{management,discovery,device,serve}.go` | Structural | §4 CP0: common infrastructure in `alpaca` | CP2 | RESOLVED |
| ALP38 | Package names misspell "alpaca" as "aplaca" | all four adapter packages | Structural (naming) | correct spelling | CP1 | **RESOLVED** |
| ALP39 | Interface version reported from a shared telescope constant in some adapters (4) and hardcoded in others (Switch 3, ObservingConditions 2) | `internal/alpacatelescope`, `internal/alpacaswitch/common.go`, `internal/alpacaweather/common.go` | Minor consistency | per-interface correct version | CP4.3 | RESOLVED |
| ALP40 | The "common device" handlers (`description`, `driverinfo`, `driverversion`, `interfaceversion`, `name`, `supportedactions`, `command*`, `action`) are duplicated across the four adapters | all four adapters | DRY (optional) | KISS/YAGNI | CP4.3 | RESOLVED (protocol-level handlers shared in `internal/alpaca`) |

> **ALP38 evidence.** CP1 renamed the directories and package clauses to the correct "alpaca"
> spelling; a repository-wide search for the four misspelled tokens (`mountaplaca`, `eafaplaca`,
> `fanaplaca`, `ambaplaca`) returns no active source references. This is the one finding whose
> defect *is* the naming, so the rename is its direct correction — not a resolution-by-rename of an
> unrelated defect.

## 8. Summary

- Original findings: ALP01–ALP35 (**35**), preserved verbatim.
- Additional source-derived findings: ALP36–ALP40 (**5**).
- CP2 reviewer findings: ALP41–ALP42 (**2**).
- Cross-referenced CP0 findings (no new id): C-2, C-5, C-6, C-7, C-8, C-9, C-10, C-11, C-12.
- Current status: **35** RESOLVED (ALP38 CP1; ALP07, ALP08, ALP36, ALP37 CP2; ALP24–ALP26, ALP28 CP3;
  ALP01–ALP03, ALP05 CP4.1; ALP04, ALP06, ALP41, ALP42 CP4.2; ALP39, ALP40 CP4.3; ALP13,
  ALP14, ALP17 CP4.4; ALP22, ALP23 CP4.5; ALP27 CP4.7; ALP31, ALP33–ALP35 CP4.7/CP4.8-R01; ALP16 CP4.8;
  ALP12, ALP15, ALP18, ALP20 CP4.8-owner; ALP30 CP8); **4** ACCEPTED (ALP09, ALP10, ALP11, ALP21);
  **2** NOT VERIFIED (ALP19, ALP29); **1** PENDING (ALP32, partial).

### CP2 resolution evidence

- **Dependency graph (programmatic).** `go list -deps ./internal/alpaca` lists no physical model
  (`mount`/`eaf`/`fan`/`amb`) and no logical adapter; `go list -f '{{.ImportPath}}: {{.Imports}}'`
  shows no adapter→adapter edge and no model/adapter edge into `alpaca`.
- **ALP07.** `discoveryLoop` no longer references `mount`; it answers every valid discovery request
  regardless of physical device state.
- **ALP08.** `isDiscoveryRequest` validates the 15-byte `alpacadiscovery` prefix and version byte
  `'1'`; `internal/alpaca/discovery_test.go` covers valid, padded, empty, wrong-prefix and
  unsupported-version requests.
- **ALP36/ALP37.** Composition is `main.composeRouter`; management/discovery/inventory live in
  `internal/alpaca`; `alpacatelescope` exposes only `Init` + `Devices`.
- **Validation.** `go build ./...`, `go vet ./...`, `go test -count=1 ./...` exit 0; integration
  packages compile (`go test -c -tags integration`) without executing TestMain.

### CP3 resolution evidence (with R01–R06)

- **ALP24.** `getSwitch` and Switch `getDeviceState` report the boolean state as `value != switchMin(id)`,
  never `value != 0`.
- **ALP25 (R01).** `setSwitchValue` validates each channel's discrete set or declared range *before* any
  `int` conversion — no overflow, truncation, clamping or reinterpretation; missing/malformed/fractional/
  non-finite/huge values are rejected with 1025 and transmit no hardware command
  (`TestSwitchSetValueRejectsOverflow`, `TestSwitchSetManualSpeedBoundaries`).
- **ALP26.** `setSwitchName` returns 1024 (NotImplemented), never a false success.
- **ALP27 (R04).** `switchErrorNumber` distinguishes invalid arguments (1025), unavailable measurement
  (1024 — cross-referenced to ALP34), EAF/FAN ERROR_STATE (0x500), missing reference (1035), lost
  session (1031) and link down (1031).
- **ALP28 (R06).** every channel-specific member validates the identifier (`TestSwitchInvalidIDAllMembers`).
- **ALP29 (R05).** temperature ranges corrected to physical sensor contracts (DS18B20 −55..125, SHT31
  −40..125); manual-speed/RPM bounds remain capability-derived (0 before connection / after disconnection)
  — a documented stability limitation retained as NOT VERIFIED; physical readback verification deferred to CP6.
- **ALP30 (gateway side).** stable seven-channel inventory independent of provider availability
  (`TestSwitchProviderIndependence`, `TestSwitchAllProvidersUnavailable`,
  `TestSwitchDeviceStatePartialAvailability`); NINA per-channel presentation remains unverified (CP7).
- **R02.** logical Switch connection owned by `alpacaswitch` (`atomic.Bool`), independent of FAN
  (`TestSwitchLogicalConnectionIndependentOfFan`); obsolete FAN `Connected`/`SetConnected` removed.
- **R03.** EAF enable reports the EN-pin state (enable intent), not motor health; enable writes during
  ERROR_STATE / session loss map to 0x500 / 1031 (`TestSwitchEnableDuringFault`).
- **Validation.** `go build`, `go vet`, `go test -count=1 ./...`, targeted `go test -race`
  (alpacaswitch/eaf/fan/amb), and integration `-c`/`vet` all exit 0.

### CP4.6 resolution evidence (Switch)

- **ALP27.** `switchErrorNumber` maps `eaf.ErrCounterChanged`/`eaf.ErrPositionRange` to 1025
  (previously fell through to 1031), consistent with `alpacafocuser/errors.go` (EAF-G10-B).
- **ALP29.** `switchMin`/`switchMax` now publish the static manual-speed contract (1..100) and the
  capability-derived RPM maximum (with `errRPMRangeUnknown` → 1031 while the FAN provider is
  disconnected); no zero-initialised capability is fabricated. `switchDescription(RPM)` now says
  "theoretical estimate", matching the firmware's `fan_get_rpm` (FAN spec §6.2, D6).
- **ALP34 (Switch).** Unavailable mirror/ambient/focuser temperatures map to 0x500; `GetSwitch` and
  `GetSwitchValue` are consistent for the same unavailable channel.
- **DeviceState.** A UTC `TimeStamp` entry is appended (response construction time), mirroring ALP23.
- **Validation.** `go build ./...`, `go vet ./...`, `go test -count=1 ./...`, `go test -race` on
  alpacaswitch/fan/amb/eaf, `go test -c -tags integration` (alpaca + cdc), and
  `go vet -tags integration ./test/alpaca ./test/cdc` all exit 0.

### CP4.7 resolution evidence (ObservingConditions + Switch re-correction)

- **ALP31.** `AveragePeriod` returns a constant 0.0 (instantaneous); `putAveragePeriod` accepts only 0.0
  and rejects non-zero with 1025; the unused `amb.AveragePeriod`/`SetAveragePeriod` storage removed.
- **ALP32.** `getTimeSinceLastUpdate` reports `time.Since(AcquiredAt)` (gateway acquisition time), −1 for
  a faulted implemented sensor, the shared age for an empty `SensorName`, and 1024/1025/1031 for
  unimplemented/unknown/disconnected; the gateway-acquisition-time limitation is documented.
- **ALP33.** `putRefresh` calls `amb.RefreshEnvironment()` — invalidate + one synchronous
  `STATE_ENVIRONMENT` round-trip — never a false success.
- **ALP34 (Weather).** `amb.ErrUnavailable` → 0x500 (driver error), never 1024. All three device
  portions now resolved (Focuser 0x500, Switch 1035, Weather 0x500).
- **ALP35.** `SensorName` (caseless) handling distinguishes implemented / unimplemented-standard / empty
  / missing / unknown; `"averageperiod"` removed as a sensor name.
- **ALP27 re-correction.** `switchErrorNumber` maps temporary conditions (`ErrUnavailable`,
  `eaf.ErrNoReference`, `eaf.ErrCounterChanged`) to 1035 (InvalidOperation), superseding the CP4.6
  mapping of `ErrUnavailable`→0x500 and `ErrCounterChanged`→1025; hardware/driver faults stay 0x500.
- **DeviceState.** ObservingConditions `DeviceState` appends a UTC `TimeStamp`.
- **Validation.** `go build ./...`, `go vet ./...`, `go test -count=1 ./...`, `go test -race` on
  alpacaweather/amb/alpacaswitch, `go test -c -tags integration` (alpaca + cdc), and
  `go vet -tags integration ./test/alpaca ./test/cdc` all exit 0.

No finding is marked resolved solely because tests pass: ALP24–ALP28, ALP31–ALP32, ALP34–ALP35 and
ALP16 are RESOLVED at the implementation level with host validation; ALP29 is NOT VERIFIED (physical
readback of the declared limits deferred to CP6); ALP30 is NOT VERIFIED (NINA unverified); ALP33 is
PENDING (on-demand physical refresh requires a firmware change); ALP41/ALP42 native-platform
verification remain CP4.8 backlog.

### CP4.8 resolution evidence (integral reconciliation)

- **ALP04 (transaction residuals).** `NextServerTx` is a single `atomic.AddUint32` shared by management
  and device endpoints; mixed concurrent allocation is verified unique
  (`TestSharedServerTxManagementAndDevice`); the ClientTransactionID echo (incl. max uint32
  `4294967295`) and boundary rejection are covered (`TestManagementEndpointsTransactionCases`). Rollover
  is the modulo-2³² wraparound of `atomic.AddUint32` — the correct uint32 domain, not a defect.
- **ALP06 (lifecycle residuals).** `Serve` now stores the single serve outcome in a package-level
  `serveErr` so a later `Serve` reports the original startup error, not a fresh nil
  (`TestServePreservesStartupError`); `Shutdown`'s nil-`activeServer` branch now waits for `done` before
  returning, so it never returns while Discovery cleanup is still pending.
- **ALP12 (Action handler).** The common `PutAction` now returns `ActionNotImplemented` (0x40C/1036) —
  the `Action` method's specific exception — instead of generic `NotImplemented` (0x400/1024)
  (`TestCommonUnsupportedHandlers`). The Telescope `Connect`/`Disconnect` inventory gap remains with
  ALP20.
- **ALP13 (capability consistency).** Reviewed; no regression — capability flags remain static and are
  not conflated with operational/connection state (CP4.4).
- **ALP16 (Telescope read error).** `readErrorNumber` now maps `mount.ErrSiteNotConfigured` → 1026
  (ValueNotSet) instead of the read-contract fallback 1031: an unconfigured site is a not-set value, not
  a disconnection (`TestReadErrorNumber`). The operation mapping was already comprehensive.
- **ALP19 (EquatorialSystem).** Technical conclusion below; retained NOT VERIFIED.
- **ALP25 (SwitchStep).** Verified: the official `SetSwitchValue`/`SwitchStep` documentation specifies
  only that `SwitchStep` > 0 and the range is an exact multiple of it; it does **not** require rounding
  intermediate values. The three writable channels are discrete (Fan Mode 0/1/2, Manual Speed 1..100,
  Focuser Enable 0/1), so rejecting a fractional value with 1025 is compliant — no rounding, no owner
  decision.
- **ALP27 (final classification).** Verified reachable paths; the CP4.7 mapping (temporary → 1035,
  hardware → 0x500, invalid argument → 1025, session loss → 1031, unsupported → 1024/1036) is correct
  and consistent across `GetSwitch`/`GetSwitchValue`.
- **ALP32/ALP33 (AMB firmware verification).** See the firmware evidence below; ALP33 downgraded to
  PENDING.
- **Validation.** `go build ./...`, `go vet ./...`, `go test -count=1 ./...`, `go test -race` on
  alpaca/alpacatelescope/mount, `go test -c -tags integration` (alpaca + cdc), and
  `go vet -tags integration ./test/alpaca ./test/cdc` all exit 0.

### ALP19 — EquatorialSystem technical conclusion

`internal/alpacatelescope/properties.go` `getEquatorialSystem` returns `1` (`equLocalTopocentric`).
The Go astronomy (`internal/mount/brightstars.go` `precessJ2000ToDate`, lines 22–50) applies proper
motion + the IAU 1976 precession (Meeus ch. 21) and **omits nutation** ("a sub-arcminute effect,
negligible for target selection"); there is no aberration or topocentric parallax term. The result is
**mean-of-date**, not true-of-date/apparent/topocentric. `equLocalTopocentric` is defined as "precession,
nutation and aberration"; mean-of-date is therefore **not equivalent**. The reported value is an
approximation, so ALP19 stays **NOT VERIFIED**. Smallest correction (no astronomy change, owner decision):
either document the reported frame as mean-of-date (accepting the ~20″ aberration omission) or report a
value that reflects the actual frame; there is no "mean-of-date" enum value, so this needs an owner
choice between `equLocalTopocentric` (closest) and `equOther`.

### ALP32/ALP33 — direct AMB firmware evidence

`~/Dev/amb_firmware`:
- `main/runtime/runtime_loop.c:26–34` — the runtime loop calls `environment_update()` every 200 ms
  (`MAIN_LOOP_PERIOD_MS = 200`), i.e. acquisition is **periodic**, not request-triggered.
- `main/environment/environment.c:80–148` — `environment_update()` reads the SHT31 (I2C, one retry) and
  caches the result; on failure `s_ambient_valid` is cleared (no previous-value retention). No
  per-measurement timestamp is stored.
- `main/proto/proto_state.c:77–108` — `proto_handle_state_environment()` serialises
  `environment_get_reading()` (the cache) and does **not** trigger a physical read.

Consequences:
- **ALP32** — `time.Since(AcquiredAt)` is the gateway acquisition age; the true physical age is up to
  ~200 ms older (the firmware's cache staleness), and the firmware exposes no timestamp. This is a
  documented lower-bound limitation, not a defect — RESOLVED. The negative value means "currently
  invalid", not "never valid": the firmware exposes only current validity, so the two states cannot be
  distinguished without a measurement history (not authorized).
- **ALP33** — `RefreshEnvironment` refreshes the gateway snapshot (narrowing staleness from ≤800 ms to
  ≤200 ms) but does **not** trigger a physical SHT31 read; the firmware re-reads on its own 200 ms
  cadence regardless. The normative "immediately query the hardware" contract is therefore not
  satisfied. **PENDING** — the minimum correction is a firmware REFRESH command that triggers a
  synchronous `environment_update()` (owner approval required; no firmware change is authorized here).

### Owner decision matrix (owner-resolved, implemented)

The product owner has explicitly resolved the four decisions (CP4.8 amendment):

| Decision | Owner decision | Disposition |
|---|---|---|
| ALP10 UniqueID | retain the existing `nrm-telescope`/`nrm-focuser`/`nrm-weather`/`nrm-switch`; one installation per computer | **ACCEPTED** (no UUID/persistence; global uniqueness is not claimed) |
| ALP15 SiteElevation | change to float64 throughout | **RESOLVED** (float64 data path, integer configs remain compatible, range −300..10000 m) |
| ALP18 optical props | remove fictitious values → PropertyNotImplemented | **RESOLVED** (`ApertureArea`/`ApertureDiameter`/`FocalLength` → 1024) |
| ALP20 connection lifecycle | effective connection = intent ∧ physical; loss/restore semantics | **RESOLVED** (per-device effective `Connected`, Connect/Disconnect, intent preservation, automatic restore) |

**ALP10 note.** The retained identifiers do not establish strict normative global uniqueness across
independent installations; this is recorded as an accepted product decision, not a claim of global
uniqueness. **ALP15/ALP18/ALP20** are marked resolved with the host-side automated evidence in the CP4.8
owner-amendment section; physical ConformU/NINA validation remains deferred (CP6/CP7).

### CP4.8 owner-amendment resolution evidence

- **ALP15.** `mount.SiteElevation`/`SetSite`/`SetSiteElevation` are float64; the JSON config uses
  `*float64` (integer legacy files unmarshal as float64 — backward compatible); the database snapshot,
  UI binding and Alpaca GET/PUT all carry float64; range −300..10000 m enforced
  (`TestConfigFractionalElevationPersistence`, `TestConfigIntegerElevationBackwardCompatible`,
  `TestConfigElevationOutOfRange`).
- **ALP18.** `getApertureArea`/`getApertureDiameter`/`getFocalLength` return 1024, never a fictitious
  value (`TestOpticalPropertiesNotImplemented`); the hardcoded constants are removed.
- **ALP20.** `mount`/`eaf`/`amb` `Connected()` report the effective connection (intent ∧ physical);
  `SetConnected` records the intent and rejects a connect without a reachable provider (still recording
  the intent for automatic restore); physical disconnect preserves the intent; `Connect`/`Disconnect`
  are now registered for the Telescope; the Switch gates physical writes on its logical connection
  (`TestEffectiveConnectionSemantics`, `TestConnectRequiresPhysicalProvider`, EAF/AMB
  `TestEffectiveConnection`/`TestConnectRequiresPhysical`, `TestSwitchWriteRequiresConnection`,
  `TestConnectRequiresPhysicalProvider`).
- **Validation.** `go build ./...`, `go vet ./...`, `go test -count=1 ./...`, `go test -race` on the
  affected packages, `go test -c -tags integration` (alpaca + cdc) and `go vet -tags integration` all
  exit 0.

### CP4.8-R01 — final connection admission and residual reconciliation

- **R01 (operation admission).** The operational members of `alpacatelescope` that initiate a physical
  operation — `SlewToCoordinatesAsync`, `SlewToTargetAsync`, `SyncToCoordinates`, `SyncToTarget`,
  `Park`, `Unpark`, `FindHome`, `AbortSlew`, `MoveAxis`, `PulseGuide` and `Tracking` — now gate on the
  effective connection via `rejectIfDisconnected` (changed from physical-only `IsConnected` to
  `Connected`). Local setpoints (`TrackingRate`, `TargetRA/Dec`) and the operational reads are left to
  the model's physical check, so the physical model stays independently usable by Mount Panel and the
  setpoints still work while disconnected. The Switch already gated `setSwitch`/`setSwitchValue`
  (CP4.8). `TestLogicallyDisconnectedBlocksPhysicalOperation` proves a logically disconnected client
  cannot initiate a physical operation while the provider remains available; the model's physical link
  is still reported available (`m.IsConnected()`), demonstrating Mount Panel independence
  (`TestPhysicalModelIndependentOfLogicalIntent`).
- **R02 (failure and recovery).** `Connected` PUT and `Connect` are synchronous logical-intent setters;
  `Connecting` is always false (the intent is recorded instantaneously, no asynchronous connect
  handshake). A failed `Connect` records the intent and returns NotConnected, so the effective
  connection restores automatically on physical recovery — distinct from a fresh connect (which fails
  while the provider is unreachable). This matches the approved product policy; no normative conflict.
- **R03 (Refresh).** IObservingConditionsV2 `Refresh` is optional and permits
  `MethodNotImplemented`. The AMB firmware has no on-demand refresh, so `putRefresh` now returns 1024
  (MethodNotImplemented) instead of a fictitious gateway-snapshot "success"; the `amb.RefreshEnvironment`
  helper was removed as unused (`TestObservingConditionsRefreshNotImplemented`).
- **R04 (measurement age).** `TimeSinceLastUpdate` reports the gateway snapshot acquisition age
  (`time.Since(AcquiredAt)`), a documented lower bound; the firmware exposes no per-measurement
  timestamp, so the precise physical age is unavailable, and the negative value cannot distinguish
  "currently invalid" from "never valid". Recorded as limitations (ALP32 partially resolved, no
  measurement-history/cache/firmware change).
- **R05 (reconciliation).** ALP20 (effective connection + admission) and ALP33 (Refresh → 1024) are
  resolved; ALP32 remains resolved with the physical-age limitation documented. ALP19, ALP29, ALP30 and
  ALP42 remain NOT VERIFIED / deferred. No finding is claimed fully resolved where evidence is missing.
- **Validation.** `go build ./...`, `go vet ./...`, `go test -count=1 ./...`, `go test -race` on
  alpacatelescope/alpacaweather/amb/mount, `go test -c -tags integration` and `go vet -tags integration`
  all exit 0.

### CP4.8-R02 — complete logical connection admission

The independent review identified that the Telescope admission was complete but the Focuser,
ObservingConditions and Switch adapters had not yet applied equivalent effective-connection guards.
Completed here (no reopened product decisions):

- **Focuser.** A per-adapter `rejectIfDisconnected` (checks `eaf.Get().Connected()`) now guards `Move`,
  `Halt`, `Position`, `IsMoving`, `Temperature` and `DeviceState`; capability/metadata members
  (`MaxStep`, `MaxIncrement`, `StepSize`, `Absolute`, `TempComp*`) stay accessible while disconnected.
  `TestLogicallyDisconnectedBlocksOperations` proves Move/Halt/reads return NotConnected and no command
  is transmitted while the CDC link is up.
- **ObservingConditions.** `rejectIfDisconnected` (checks `amb.Get().Connected()`) guards `Temperature`,
  `Humidity`, `DewPoint`, `TimeSinceLastUpdate` (after SensorName classification) and `DeviceState`;
  `AveragePeriod`/`SensorDescription` stay accessible while disconnected.
  `TestLogicallyDisconnectedBlocksReadings`.
- **Switch.** `getSwitch`/`getSwitchValue`/`getDeviceState` now gate on `switchConnected`, matching the
  already-accepted `setSwitch`/`setSwitchValue` guards; metadata (`MaxSwitch`, `CanWrite`, names,
  min/max/step) stays accessible. Provider independence is preserved — a logically connected Switch
  with an unavailable FAN still serves AMB/EAF channels (`TestSwitchOperationsRequireConnection`,
  `TestSwitchProviderIndependence`).
- **Model independence.** `eaf.NewForTest`/`amb.NewForTest` now treat a non-nil transport as logically
  connected (matching `mount.NewForTest`), and the physical models never consult the logical intent.
- **R06 reconciliation.** ALP20 is RESOLVED across all four adapters. ALP32 is **PENDING (partial)**:
  the gateway acquisition age is implemented, but the precise physical age and the negative-value
  "never valid" distinction are firmware-limited and do not establish complete normative compliance
  (no further implementation authorized). ALP33 remains RESOLVED.
- **Validation.** `go build ./...`, `go vet ./...`, `go test -count=1 ./...` (19 packages), `go test
  -race` on all four adapters + models, `go test -c -tags integration` and `go vet -tags integration`
  all exit 0.

### CP5 validation evidence (comprehensive automated regression)

- **CP5-A (architecture).** `go list -deps ./internal/alpaca` lists only `internal/database` (no
  physical model, no logical adapter); no adapter imports another adapter; the models (`mount`/`eaf`/
  `fan`/`amb`) import no `alpaca`/adapter; `main` remains the single composition point (`composeRouter`).
  No obsolete `*aplaca` packages.
- **CP5-B (production HTTP).** `alpaca.NewRouter` is extracted from `Router` so tests compose an
  isolated engine with the real `admit` + `Events` + `NoRoute`/`NoMethod` middleware;
  `composeRouter` now builds a fresh engine (idempotent). New HTTP-level tests exercise the full
  routing + admission + response path through `engine.ServeHTTP` — closing the Telescope PUT
  test-helper gap (a PUT now travels as a URL-encoded form body, not a synthetic GET):
  `TestProductionHTTPPutExercisesFormBody`, `TestProductionHTTPAdmission`,
  `TestProductionHTTPCaseInsensitiveParam` (telescope) and `TestProductionHTTPRouterExercisesFullPath`
  (composed router: management inventory, all four adapters, content-type rejection, unknown path).
- **CP5-C..G (device regressions).** The existing device, connection, concurrency and provider-
  independence suites were reviewed and reused; no new defect was surfaced. New admission tests added
  in CP4.8-R01/R02 remain the coverage for logical-connection admission across all four adapters.
- **CP5-H (concurrency/recovery).** Full `go test -race -count=1 ./...` passes (19 packages); the
  lifecycle/concurrency tests pass under `-count=5` repetition (`TestServeAndShutdown`,
  `TestShutdownDuringStartupAndRepeated`, `TestServeExactlyOnce`,
  `TestManagementConcurrentServerTx`, `TestSharedServerTxManagementAndDevice`,
  `TestStartDiscoveryLifecycle`). Disconnect is not serialized against operation admission (no new
  lock): an already-admitted physical operation is not aborted by a logical Disconnect.
- **Integration.** `go test -c -tags integration` (test/alpaca + test/cdc) and
  `go vet -tags integration` exit 0; the hardware-dependent `TestMain` is not executed.
- **No defect discovered.** The cumulative implementation passes the complete host regression; no
  production defect was reproduced.

No finding is newly resolved or re-opened by CP5: ALP19 (EquatorialSystem) and ALP29/ALP30/ALP42
remain NOT VERIFIED / deferred; ALP32 remains PENDING (partial). CP5 establishes host-side regression
evidence only — it is not physical, ConformU, NINA or native-platform validation.

### CP5-R03 — mechanical reference validity presentation (owner-approved)

The owner confirmed the `position_uncertain` rejection occurs in both NINA and Mount Panel, and that
the Mount Panel defect is the presentation of an unqualified "Ok" while the firmware's mechanical
reference is uncertain (CP5-R02 root cause). Corrected here without any movement/admission or firmware
change:

- **R01/R02 (presentation).** `mount.Status` now carries `PositionUncertain`; the UI shows "Position
  uncertain — the mechanical reference is not established. Set Home first." with a warning class, and
  RA/DEC show their absent-value placeholder (`--:--:--`) while the reference is uncertain (LST stays
  present — it is gateway-computed). `statusFlags` exposes `isPositionUncertain`, and the SLEW/HOME
  controls are disabled on it (R03); STOP/PARK/UNPARK/SET_HOME and relative MoveAxis remain enabled
  (firmware admission is the final authority).
- **R04 (Alpaca validity).** `RightAscension`/`Declination`/`Altitude`/`Azimuth` now return
  `mount.ErrPositionUncertain` (mapped to 1035 InvalidOperation by `readErrorNumber`), never a
  fabricated coordinate; `DeviceState` omits the coordinate properties while the reference is
  uncertain but retains the non-coordinate operational properties. `Connected` is unaffected —
  reference uncertainty is not a disconnection.
- **Tests.** `TestPositionUncertainRejectsCoordinates`, `TestPositionUncertainStatusPresentation`
  (mount); `TestDeviceStateOmitsUncertainCoordinates`, `TestDeviceStateIncludesValidCoordinates`
  (telescope); frontend `mountStatusText`/`mountStatusClass`/`statusFlags` position-uncertain cases.
- **R06 (confirmed explanation, no firmware defect).** The owner established the exact cause: startup
  with USB power but without motor power, then restoration of motor power, leaves the mechanical
  reference uncertain — correct, intentional and accepted firmware safety behavior. No firmware
  defect remains under investigation for this scenario, and `mount_firmware` is not modified.
- **Validation.** `go build ./...`, `go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1
  ./...` (19 packages), `go test -c -tags integration` + `go vet -tags integration`, and frontend
  `node --test` (67 tests) all pass.

### CP5-R03-R01 — final reference status reconciliation

- **R01.** The firmware investigation item is removed and replaced with the confirmed explanation
  (startup with USB power but without motor power → motor power restored → reference remains
  uncertain, which is accepted firmware safety behavior).
- **R02.** `mountStatusText` now appends "Position uncertain." to a real firmware error message when
  both are present (error keeps `status-error` precedence; the reference warning is never a substitute
  for the fault).
- **R03.** A `trackingSetDisabled` helper gates the Tracking "Set" control: starting tracking (a
  SLEW_AND_TRACK) is blocked while the reference is uncertain, but stopping tracking (index 0) and all
  other safety/recovery controls remain available.
- **R04.** Added `TestStatusReferenceValidityTransitions` (power down + uncertain → power restored +
  still uncertain → reference recovered + valid) and the frontend combined-status and
  `trackingSetDisabled` cases.
- **Validation.** `go build ./...`, `go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1
  ./...`, integration compile/vet, and frontend `node --test` (69 tests) all pass.

### CP6-R01 — integration connection contract regression

The owner executed the Alpaca integration suite against Monturita: **119 tests, 104 PASS, 1 FAIL,
14 SKIP, 544.5 s**. All GOTO, manual movement, tracking, guiding, Home, Park, Sync, AbortSlew and
prolonged-session tests passed. The single failure was `TestConnectDisconnect`, which still assumed the
pre-ALP01 connection semantics (operational reads and cleanup commands remain available after a logical
`Disconnect`). Corrected as a test-only change (no production change, no connection-policy change):

- **R01.** `TestConnectDisconnect` now asserts the approved contract: `Connected=false` after
  Disconnect; `rightascension` and `abortslew` return NotConnected (1031); metadata (`name`) stays
  available; an explicit `Connect` restores operational access; the physical transport is not closed.
- **R02.** `newTestClient`'s cleanup now re-establishes the logical connection before issuing its
  cleanup motion commands, so a test that leaves the mount logically disconnected cannot poison the
  next test, and NotConnected cleanup errors are reported (not ignored).
- **R03.** Reviewed the remaining integration suite: no other test reads operational properties or
  issues commands after a logical disconnect (`TestConnectIdempotent` reconnects first).
- **R04 (evidence).** The CDC campaign was **not** executed (all seven tests skipped — serial ports busy
  or `CDC_MOTION` not enabled) and is **not** recorded as passed. Physical execution remains with the
  owner.

### CP6 acceptance — physical integration validation (owner-confirmed)

The owner confirms that, after CP6-R01, all applicable CDC and Alpaca integration tests pass on
Monturita, and accepts Monturita as the representative physical validation platform for ALP01 (the
changes are mount-independent Alpaca gateway changes):

- **Monturita CDC integration: PASS** (owner-confirmed).
- **Monturita Alpaca integration: PASS** (owner-confirmed).
- **H300 and BFT: ALP01-specific campaigns not repeated** — accepted by owner decision; no additional
  campaigns are required under this initiative.
- **ConformU remains pending.**
- **NINA interoperability remains partially validated** (Manual Control, connection and coordinate
  presentation confirmed; full NINA validation remains CP7).
- No test counts, execution durations or logs for the successful rerun are recorded; the original
  failure and CP6-R01 correction remain preserved above.

### CP8 — final initiative closure (owner-accepted)

The owner confirms that NINA interoperability works correctly and authorizes the complete closure of
ALP01. Final validation disposition (as recorded, no invented results):

- Host `go build`/`go vet`/`go test`/`go test -race`: **PASS** (as previously reported).
- Frontend `node --test`: **PASS** (as previously reported).
- Monturita CDC integration: **PASS** (owner-confirmed).
- Monturita Alpaca integration: **PASS** (owner-confirmed).
- H300 / BFT ALP01-specific campaigns: **not repeated** (owner decision).
- **NINA interoperability: PASS** (owner-confirmed).
- **ConformU: NOT RUN** (deferred by the owner closure decision).
- Native-platform socket-sharing runtime verification: **retains its actual (unverified) status** —
  cross-compilation is not runtime evidence.

No formal ASCOM/Alpaca certification is claimed. ALP30 is reclassified RESOLVED on the owner-confirmed
NINA acceptance. The accepted deviations (ALP09 loopback, ALP10 identifiers, ALP11 `CanSlew`
interoperability exception, ALP21 temperature aggregation) and the unresolved normative limitations
(ALP19 EquatorialSystem — NOT VERIFIED; ALP29 physical capability readback — NOT VERIFIED; ALP32
measurement age — PENDING partial; ALP42 native-platform runtime — deferred) are preserved and
distinguished from implementation defects.

### Deferred validation requirements (grouped by checkpoint)

- **ConformU** — NOT RUN, deferred by the owner closure decision.
- **ALP29** — physical capability readback (NOT VERIFIED; Monturita Alpaca integration does not by
  itself certify the declared RPM/speed readback).
- **ALP42** — native-platform socket-sharing runtime verification.
- **ALP19** — EquatorialSystem enumeration choice (NOT VERIFIED).
