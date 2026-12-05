# PROTO01 Accessories — Implementation Plan (PLAN01)

**Status:** this is the single maintained implementation-and-validation report
(PLAN03) for the PROTO01 accessory migration. **Phase 1 (shared CSV grammar
extraction + MOUNT regression), Phase 2 (FAN CSV integration) and Phase 3 (AMB
CSV integration) are implemented and validated**; Phases 4–7 are planned but
not authorized. It records, for every phase, the exact contractual baseline and
the work required, and tracks each phase's review and validation status
(PLAN02). It derives from
[`PROTO01_ACCESSORIES_AUDIT.md`](PROTO01_ACCESSORIES_AUDIT.md).

**Contract precedence:** (1) explicit owner decisions, (2) approved
specifications, (3) implementation, (4) tests. Firmware remains the authority for
capabilities, states, and limits.

---

## 1. Contractual baseline (reviewable)

Local reference snapshots are the reviewable baseline; the firmware repositories
remain authoritative. See
[`docs/reference/proto01/README.md`](reference/proto01/README.md) for the full
manifest and SHA-256 verification.

| Device | Source repo | Source commit | Spec SHA-256 | Approval status | Local snapshot |
|---|---|---|---|---|---|
| common | `mount_firmware` | `6d832a58bb62b49cc4778c2a6bf05d9e711ced06` | `b4a21cdd9b430cb4fcb8bf9e17be9cb494d295c6177fb352ae37bfd89efeff25` | finalized normative | [`common/PROTO01_COMMON.md`](reference/proto01/common/PROTO01_COMMON.md) |
| mount | `mount_firmware` | `6d832a58bb62b49cc4778c2a6bf05d9e711ced06` | `328e1b3431046ef3f003ade9962ac6ca9554fc96534c428310dfde273aa92798` | approved (§15) | [`mount/PROTO01_SPECIFICATION.md`](reference/proto01/mount/PROTO01_SPECIFICATION.md) |
| fan | `fan_firmware` | `460d582c70c179710a4607a28ff8e0829100fb22` | `55249a88e8b11e2253d03c8e60663dc5659d747b418e94f65abfd5cf0e980f2d` | owner decisions approved (§16) | [`fan/PROTO01_SPECIFICATION.md`](reference/proto01/fan/PROTO01_SPECIFICATION.md) |
| amb | `amb_firmware` | `69b4edf79314a537abf38b9c851da5a06d2526af` | `bad73e7b6d8924eea20ec06ca1fc523427aa911c76f86898f4f9cffdd854fdb2` | owner decisions A–I approved (§15) | [`amb/PROTO01_SPECIFICATION.md`](reference/proto01/amb/PROTO01_SPECIFICATION.md) |
| eaf | `eaf_firmware` | `a8ecda8735165dcfe037836ff276e00b916b8870` | `aa7f7a4f7d9221d8bf12ba2cd7dda12d0c4d40d185ef3702c820378d059c2e51` | **draft — not approved** | [`eaf/PROTO01_SPECIFICATION.md`](reference/proto01/eaf/PROTO01_SPECIFICATION.md) |

Each implementation phase must record this baseline (repo, commit, SHA-256,
approval status) in its own change report; the snapshots are never edited in
place.

---

## 2. Proposed sequence (with per-phase baseline)

1. Minimal common infrastructure changes and MOUNT regression.
2. FAN integration.
3. AMB integration.
4. EAF integration (conditional on spec approval).
5. Cross-device regression.
6. Physical validation.
7. Legacy internal JSON removal.

**Sequence-change assessment:** no verified dependency or contract conflict
requires changing this order. FAN and AMB firmware are already CSV (so their
gateway side is the blocker); FAN is placed before AMB because its catalog is the
simplest (no read-and-reset, only `mirror_c` is a float) and its firmware already
has a full Python CDC suite to test against. AMB follows with its read-and-reset
`STATE_VIBRATION`. EAF is last and conditional (spec draft + firmware still JSON).
No conflict found that would reorder FAN/AMB or move EAF earlier.

---

## 3. Phase tracking (PLAN02)

Stable tracking table for all phases. Legend: ✅ done · ⬜ not started · ⚠️
partial/conditional · — not applicable.

- **Static review** = independent static review of the submitted patch (distinct
  from implementation and from test execution). Phase 1 passed, subject to
  SHARED01–SHARED04 (now closed).
- **Unit / Race / Build** = tests actually executed and recorded in this report.
- **Physical validation** and **Owner acceptance** are hardware/owner-gated and
  are never marked complete without the corresponding evidence.

| Phase ID | Scope | Prerequisites | Blockers | Impl. | Static review | Unit | Race | Build | Physical | Owner |
|---|---|---|---|---|---|---|---|---|---|---|
| 1 | Shared CSV grammar extraction + MOUNT regression | — | — | ✅ | ✅ (SHARED01–04 closed) | ✅ | ✅ | ✅ | — | pending |
| 2 | FAN integration | Phase 1 | — (AUD03 owner-approved) | ✅ | ✅ (FAN01–10, FAN03-B/FAN06-B/FAN11/FAN12 accepted) | ✅ | ✅ | ✅ | — | pending |
| 3 | AMB integration | Phase 1 | — | ✅ | ✅ (AMB-G01–G07, AMB-G01-B, AMB-G02-B accepted) | ✅ | ✅ | ✅ | ⬜ | ⬜ |
| 4 | EAF integration (conditional) | Phase 1 | EAF spec approval + firmware CSV | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ |
| 5 | Cross-device regression | 1–4 (partial mixed-fleet allowed during migration) | — | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ |
| 6 | Physical validation | 1–5 | hardware | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ |
| 7 | Legacy internal JSON removal | physical validation of MOUNT, FAN, AMB, EAF | — | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ | ⬜ |

---

## 3.1 Phase 1 — Minimal common infrastructure changes + MOUNT regression — ✅ IMPLEMENTED

- **Baseline:** common + mount (both approved; hashes above).
- **Dependencies / blockers:** none.
- **Implemented (recorded here):**
  - Extracted the device-independent grammar from `internal/mountproto/parse.go`
    into a new `internal/proto/csvfield.go`: `StrictUint`, `StrictInt`,
    `StrictFloat`, `DecodeText`, `EncodeText`, and the exported `MaxNumField`
    (24-byte bound). `numericWidth`, `hexVal`, and `validateText` stay unexported
    inside `proto`.
  - `internal/proto/csv.go` now reuses `MaxNumField` (single constant; the old
    unexported `csvMaxNum` was removed).
  - `internal/mountproto/parse.go` keeps the MOUNT-specific `parseState`
    accumulator, `numField`/`f64`/`i64s`/`u32s`/`i32s`/`u8s`, `textField` (now a
    thin wrapper over `proto.EncodeText`), and `validateUTC` (now calls
    `proto.DecodeText`).
  - `internal/mountproto/client.go` handshake now calls `proto.DecodeText`.
  - No `boot_id` formatting helper was introduced (PLAN07 — deferred to the first
    accessory consumer).
- **Tests:**
  - Relocated the primitive grammar tests (`TestStrictFloatGrammar`,
    `TestStrictFloatWidthBound`, `TestStrictUintGrammar`, `TestStrictIntGrammar`,
    `TestDecodeText`) from `internal/mountproto/parse_test.go` to
    `internal/proto/csvfield_test.go`, retargeted to the exported API.
  - Added AUD06 regression tests in `internal/proto/csv_test.go`:
    `TestCSVParseLinePreservesEmptyFields` (intermediate + trailing empty
    fields) and `TestCSVLineScannerMaxLineBoundary` (exact 512-byte payload
    boundary).
  - All existing MOUNT tests preserved unchanged.
- **Validation (actual results, macOS darwin/arm64, Go 1.25.0):**
  - `go test ./...` — all packages `ok` (7 packages with tests).
  - `go test -race ./internal/...` — all `ok`, no races.
  - `go build ./...` — OK.
  - `go vet ./internal/proto ./internal/mountproto` — clean.
  - `gofmt -l` on the changed files — clean (no output).
- **Acceptance criteria met:** build + unit + race green; MOUNT behaviour
  unchanged; the grammar is extracted once into `internal/proto` with no
  duplicate copies and no new package.

### 3.2 Phase 1 review closure (SHARED01–SHARED04, DOC01–DOC02)

Independent static review passed Phase 1 with four targeted findings, now closed:

- **SHARED01 (exact payload boundary)** — `TestCSVLineScannerMaxLineBoundary`
  extended to cover 512+LF and 512+CRLF (accepted) and 513+LF and 513+CRLF
  (rejected, then resynchronised at the next LF). No production framing change
  was needed: the scanner already treats LF/CRLF as terminators outside the
  512-byte payload limit.
- **SHARED02 (mandatory empty fields)** — added `TestStateRejectsEmptyMandatoryField`
  (`internal/mountproto/parse_test.go`): an empty mandatory field in a STATE
  response is a protocol error, never a zero value. The transport still preserves
  empty fields (`TestCSVParseLinePreservesEmptyFields`); field nullability remains
  a device-catalog responsibility.
- **SHARED03 (shared grammar tests)** — added `TestEncodeText`,
  `TestTextEncodeDecodeSymmetry`, `TestDecodeTextSinglePassAndUTF8`,
  `TestStrictIntOverflowAndWidth`, `TestStrictUintOverflowAndWidth`
  (`internal/proto/csvfield_test.go`): literal comma/percent escaping, single-pass
  decoding, multibyte UTF-8, decoded byte-length boundaries, invalid UTF-8
  (overlong + surrogate), control characters, encoder/decoder symmetry, and
  signed/unsigned overflow + width boundaries.
- **SHARED04 (header numeric parser)** — `csvParseUint` and `StrictUint` are
  equivalent under the common grammar (both accept only `[0-9]+` within the
  24-byte bound and reject empty/over-long/sign/whitespace/non-digit/overflow).
  `csvParseUint` now delegates to `StrictUint`; correlation behaviour is unchanged
  (verified by `TestCSVParseLine` / `TestCSVParseLineHeaderWidthBound`).

**DOC01** — implementation, test execution, independent static review, physical
validation, and owner acceptance are recorded separately in the §3 tracking table.
Physical validation and owner acceptance remain **pending** (not executed;
hardware/owner-gated). AUD04 stays open (overlapping AMB UI status requests not
yet investigated). AUD08 evidence remains spec/commit-level, not physical
acceptance.

**DOC02** — the §3 table now records that final cross-device acceptance requires
all four catalogs (partial mixed-fleet regression may occur during migration), and
that legacy JSON removal requires successful physical validation of MOUNT, FAN,
AMB, and EAF. External JSON APIs are preserved.

**Final Phase 1 gate (with SHARED tests; macOS darwin/arm64, Go 1.25.0):**
`go test ./...` (7 packages with tests, all `ok`) · `go test -race ./internal/...`
(all `ok`, no races) · `go build ./...` (OK) · `go vet ./internal/proto
./internal/mountproto` (clean) · `gofmt -l` (clean).

---

## 4. Phase 2 — FAN integration — ✅ IMPLEMENTED

- **Baseline:** fan spec, `fan_firmware@460d582c70c179710a4607a28ff8e0829100fb22`,
  SHA-256 `55249a88e8b11e2253d03c8e60663dc5659d747b418e94f65abfd5cf0e980f2d`,
  owner decisions approved (§16); snapshot
  [`fan/PROTO01_SPECIFICATION.md`](reference/proto01/fan/PROTO01_SPECIFICATION.md).
  Snapshot verified byte-identical to the upstream source (no upstream change).
- **Owner approval (AUD03):** the owner explicitly approved the compatibility
  policy — preserve `Status.Power = false` and `FanView.PowerOK = false` as legacy
  placeholders; `FanView.Power` = actual relay state; reconstruct `Health = "ok"`
  and an empty `Faults`; do not derive external power from relay state; use
  firmware-declared RPM/speed limits; never fabricate a temperature zero.

### 4.1 Implemented

**Shared infrastructure (one small addition):**
- `internal/proto/bootid.go` — `BootIDHex(uint32) string`, the lossless `%08x`
  bijection that preserves the accessory `boot_id` external representation and the
  SQLite TEXT columns (AUD02). Justified by the first actual consumer (FAN).

**New `internal/fanproto` package (the FAN CSV command catalog):**
- `cmd.go` — command ids (`0,1,2,3,4,5,7,17`), result codes (`0,1,2,3,13,18,20`),
  mode/reset_reason enums, and the success arity table.
- `client.go` — `Client` (embeds `*proto.CSVClient`), `Open`/`handshake`
  (equality-only `proto==2`, `device_type==1`, `device_id=="fan"`, decoded
  `firmware_version`, decimal `boot_id` incl. zero), `Identity`, and the generic
  `request` (Malformed/result/arity validation → `ProtocolError`).
- `parse.go` — a small `parseState` accumulator reusing `proto.StrictUint`/
  `StrictFloat`/`DecodeText`.
- `capabilities.go` / `state.go` / `config.go` / `control.go` / `action.go` /
  `detect.go` — typed CAPABILITIES, STATE, CONFIG_GET, MODE, SPEED, RESET,
  BOOTLOADER, and CSV-handshake detection.

**FAN model (`internal/fan`) switched from `eafproto` to `fanproto`:**
- `fan.go` — session lifecycle (handshake on connect/reconnect, `boot_id` restart
  detection, `HANDSHAKE_REQUIRED` invalidation, stale-client isolation), firmware
  capabilities cached at connect and cleared on disconnect, `SpeedMin/Max`/
  `RpmMin/Max` getters.
- `control.go` / `mirror.go` / `status.go` — all reads via one `fetchState`;
  AUD03 policy applied; `MirrorTemperature` returns `ErrUnavailable` when
  `mirror_valid=0` (a valid 0 °C stays distinguishable).

**Alpaca Switch (`internal/alpaca_fan/switch.go`):**
- `switchMin`/`switchMax` for the speed and RPM channels now derive from the
  cached firmware capabilities (D6) instead of hardcoded `0..100` / `100000`.

### 4.2 Command coverage matrix (all 8 commands)

| Command | Request (arity) | Success response | Implemented | Tested |
|---|---|---|---|---|
| 0 HANDSHAKE | 1 `client_proto` | 5 (identity) | ✅ | ✅ |
| 1 CAPABILITIES | 0 | 6 | ✅ | ✅ |
| 2 STATE | 0 | 12 | ✅ | ✅ |
| 3 CONFIG_GET | 0 | 1 | ✅ | ✅ |
| 4 MODE | 1 `mode` | 0 | ✅ | ✅ |
| 5 SPEED | 1 `speed` | 0 | ✅ | ✅ |
| 7 BOOTLOADER | 0 | 0 | ✅ | ✅ |
| 17 RESET | 0 | 0 | ✅ | ✅ |

### 4.3 Tests

- `internal/fanproto/csv_test.go` — literal wire vectors for all 8 commands
  (request bytes + response decode, from FAN spec §6.9), handshake identity/
  incompatible/wrong-type/wrong-id/boot-id-zero, result-code mapping, unknown
  result code, malformed arity, local argument validation (unknown mode, negative
  speed).
- `internal/fan/fan_test.go` — AUD03 policy, mirror valid-zero vs unavailable,
  `boot_id` restart detection, capability getters, effective vs manual speed.
- Existing MOUNT, proto, and eafproto tests unchanged (mixed-fleet regression via
  the shared transport coexistence tests).

### 4.4 Validation (actual results, macOS darwin/arm64, Go 1.25.0)

- `go test ./...` — all packages `ok` (now 9 packages with tests).
- `go test -race ./internal/...` — all `ok`, no races.
- `go build ./...` — OK.
- `go vet ./internal/fanproto ./internal/fan ./internal/alpaca_fan ./internal/proto` — clean.
- `gofmt -l` on the changed files — clean.

### 4.5 Physical validation checklist (pending — hardware/owner)

Handshake + identity; all 8 commands; OFF/AUTO/MANUAL and speed; relay state;
RPM (0 off / 450..2200 running); mirror temperature valid/absent/present-no-
reading (valid 0 °C vs unavailable); `RESET` → new `boot_id`; `BOOTLOADER` → ROM;
disconnect/reconnect (fresh handshake + capabilities reacquisition); simultaneous
operation with MOUNT; JSON AMB/EAF unaffected.

### 4.6 Remaining blockers

- Independent static review of the Phase 2 patch — **accepted** (residual
  observations FAN-R01–FAN-R06 deferred to Phase 5, see §4.9).
- Physical validation (pending — hardware).
- Owner acceptance of the phase (pending).
- **DOC03** — AUD04 was resolved in Phase 3 (§5.1); no AMB polling change was
  made in Phase 2.
- **DOC04** — legacy JSON removal (§9) still requires successful migration and
  physical validation of all four device types (MOUNT, FAN, AMB, EAF).

### 4.7 FAN01–FAN10 static review corrections

Each finding records the defect/gap, the correction, the regression tests, and
the validation results. Independent static acceptance of the corrected patch is
**not** claimed before the reviewer re-examines it.

- **FAN01 (enum narrowing overflow)** — `parseState.enum` parsed a u32 then cast
  to uint8, so 256/257/258 narrowed to OFF/AUTO/MANUAL. Corrected: the enum is
  parsed with `proto.StrictUint(s, 8)`, rejecting out-of-representation and
  unknown members. Tests: `TestStateEnumNarrowingOverflow` (mode 256/257/258,
  reset_reason 256/262, unknown in-range, negative, overflow) — all ProtocolError.
- **FAN02 (complete STATE validation)** — enforced the §6.2/§6.2.1 invariants:
  `speed ∈ [0,100]`, `manual_speed ∈ [1,100]`, `power == (mode != "off")`, OFF
  speed/rpm 0, AUTO `speed ∈ {1,100}`, MANUAL `speed == manual_speed`,
  `mirror_valid ⇒ sensor_present`, `mirror_valid=0 ⇒ mirror_c==0.00` padding, the
  documented wire range `[-2048.00, 2047.94]`, and 2-decimal precision — with no
  narrower datasheet clamp and valid zero preserved. Tests:
  `TestStateSemanticValidation` (incl. AUTO/MANUAL speed, mirror padding, range,
  precision).
- **FAN03 (firmware-authoritative limits)** — the running-RPM bound now comes from
  the validated capabilities of the same session (`c.caps`, cached by
  `Capabilities`), not hardcoded 450/2200; capability ranges are validated before
  publication; unknown flag bits stay forward-compatible. Tests:
  `TestCapabilitiesValidation`, `TestStateRpmRespectsCapabilities` (non-default
  rpm bounds).
- **FAN04 (complete handshake validation)** — the handshake now rejects
  `resp.Malformed`, unknown result codes (ProtocolError), bad error arity, a
  malformed incompatible `proto`, and invalid identity/boot_id text; boot_id zero
  remains valid. Tests: `TestHandshakeUnknownResult`,
  `TestHandshakeIncompatibleMalformed`, `TestHandshakeInvalidIdentityText`,
  `TestHandshakeBootIDZero`.
- **FAN05 (complete initialization and recovery)** — `tryConnect` now drives the
  full `initSession` sequence (CAPABILITIES + CONFIG_GET + initial STATE with
  `boot_id` verified); a recoverable ERROR_STATE is published as a valid session,
  not a disconnect, and no stale snapshot is published. Config revision is
  acquired but not retained (no consumer). Tests: `TestInitSession`,
  `TestInitSessionCapabilitiesFailure`, `TestInitSessionConfigFailure`,
  `TestInitSessionBootIDMismatch`, `TestInitSessionErrorState`.
- **FAN06 (atomic invalidation)** — the session is detached inside the same
  critical section that detects the `boot_id` mismatch (no unlock window), and the
  transport is closed outside the lock; the authoritative boot identity is never
  overwritten. Tests: `TestFetchStateDetectsRestart`,
  `TestFetchStateDetectsRestartClearsCaps`, `TestHandshakeRequiredInvalidates`,
  `TestObsoleteClientDisconnectDoesNotModifySession`, `TestStaleSnapshotRejected`
  (deterministic delayed-response barrier).
- **FAN07 (coherent SPEED validation)** — `SetFanSpeed` acquires the client and its
  capability snapshot under one lock and applies error precedence
  NotConnected → INVALID_REQUEST → OUT_OF_RANGE; rejected requests are not
  transmitted. Tests: `TestSetSpeedRepresentation`, `TestSetFanSpeedOutOfRange`,
  `TestSetFanSpeedValidTransmitted`, `TestSetFanSpeedDisconnected`,
  `TestSetFanSpeedErrorPrecedence`.
- **FAN08 (error classification + external mapping)** — parse failures are
  `ProtocolError`; domain codes remain `*Error`; local arguments remain
  INVALID_REQUEST, never NotConnected; the Alpaca read handlers surface
  unavailable/transport errors as 1027 and write errors as 1025. Tests:
  `TestParseErrorsAreProtocolErrors`, `TestSwitchReadHandlersNotConnected`,
  `TestSwitchWriteHandlersNotConnected`.
- **FAN09 (reliable cleanup)** — `scriptedPort.Close` unblocks `Read`
  (idempotent); `t.Cleanup` is registered in `newClient` before the handshake, so
  a failed handshake still closes the client. Verified race-clean.
- **FAN10 (integration coverage)** — added the device-specific tests above without
  duplicating generic transport tests, plus `TestSwitchBoundsDisconnected` for the
  Alpaca channel bounds. RESET/BOOTLOADER are implemented in `fanproto` but have
  no gateway consumer today (they serve the firmware flashing workflow); the
  gateway `App.Reset` is the MOUNT reset, not the fan's. No new external
  functionality was added.

### 4.8 FAN final closure (FAN03-B, FAN06-B, FAN11, FAN12, FAN10)

- **FAN03-B (capability ownership + validation)** — `fanproto.Client.caps` is
  guarded by `capsMu` and `Capabilities()` returns an independent copy so a caller
  cannot mutate the cached snapshot (`TestCapabilitiesReturnCopy`). The running-
  RPM bound and the `manual_speed`/`speed` bounds use the session's validated
  capabilities (`speed_min`/`speed_max`, `rpm_min`/`rpm_max`) instead of hardcoded
  defaults, per §6.1 "authoritative manual-speed range" (`TestStateRpmRespectsCapabilities`,
  `TestStateSemanticValidation`). Race-clean.
- **FAN06-B (serialize the complete logical operation)** — added a FAN-specific
  `opMu` (independent of the model state mutex) that serialises the full logical
  operation: acquire client + capability snapshot, typed CSV request, parse +
  validation, session-identity check, invalidation, release. A queued MODE/SPEED
  request therefore cannot transmit before a prior STATE's `boot_id`/HANDSHAKE_REQUIRED
  validity is established. The transport is closed outside the model mutex and
  `Disconnect`/reader shutdown can still interrupt a blocked operation. The
  now-redundant `MarkClosed` was removed. Tests (deterministic, no sleeps):
  `TestConcurrentBootIDMismatchBlocksQueuedWrite`,
  `TestConcurrentHandshakeRequiredBlocksQueuedWrite`,
  `TestRestartPreventsSubsequentTransmit`, `TestStaleSnapshotRejected`.
- **FAN11 (test seams)** — removed the hardcoded `boot_id` from `fan.NewForTest`
  (all values are now provided explicitly); `fan.SetInstance` / `fan.NewForTest`
  are retained as the minimum cross-package seam and documented as test-only —
  they can only inject the state a test explicitly supplies, and production code
  uses `Init`.
- **FAN12 (connected Alpaca assertions)** — `TestSwitchConnectedMirrorTemperature`
  now asserts `ErrorNumber == 0` and `Value == 0` for a valid zero reading, and
  `ErrorNumber == 1027` for an unavailable reading; `TestSwitchConnectedBounds`
  asserts the capability-derived speed/RPM channel bounds against a coherent
  simulated session.
- **FAN10 (no auto-retransmit + discovery)** — `TestNoRetransmitOnTimeout` verifies
  an ambiguous side-effecting write is transmitted exactly once at the client
  level; the model introduces no retry (verified by the concurrent tests above).
  Device-specific discovery is exercised by the fanproto CSV-handshake tests and
  the generic CSV/JSON coexistence tests; a full four-device serial discovery
  emulator is out of scope. RESET/BOOTLOADER workflow compatibility is preserved
  (the flashing path is firmware-side); no new external functionality was added.

### 4.9 FAN static acceptance and residual observations (FAN-R01–R06)

The Phase 2 FAN patch **passed independent static review**. The typed catalog,
shared transport reuse, strict validation, capability ownership, initialization
and model-level operation serialization are accepted. Physical validation and
final cross-device regression remain pending and are **not** claimed.

The reviewer recorded six residual observations, deferred to Phase 5
(cross-device regression) consolidation:

- **FAN-R01** — concurrent invalidation tests can strengthen the queued-operation
  synchronization barrier.
- **FAN-R02** — `NewForTest` and `SetInstance` remain test-oriented production
  APIs.
- **FAN-R03** — `TestSwitchConnectedBounds` injects a nil client and therefore
  proves capability getter behaviour rather than complete operational-session
  behaviour.
- **FAN-R04** — Alpaca tests should restore the previous singleton during
  cleanup.
- **FAN-R05** — explicit disconnect during a blocked operation requires focused
  verification.
- **FAN-R06** — full device-specific mixed-fleet discovery remains pending.

None of these were claimed verified by the FAN patch.

---

## 5. Phase 3 — AMB integration — ✅ IMPLEMENTED

- **Baseline:** amb spec, `amb_firmware@69b4edf79314a537abf38b9c851da5a06d2526af`,
  SHA-256 `bad73e7b6d8924eea20ec06ca1fc523427aa911c76f86898f4f9cffdd854fdb2`,
  owner decisions A–I approved (§15). Snapshot
  [`amb/PROTO01_SPECIFICATION.md`](reference/proto01/amb/PROTO01_SPECIFICATION.md).
  The SHA-256 was re-verified this phase: the authoritative
  `amb_firmware/docs/PROTO01_SPECIFICATION.md` and the local snapshot are
  byte-identical. The firmware CSV implementation (`main/proto/proto_csv.h`,
  `proto_state.c`) confirms the command ids `0,2,3,4,5,17,24`, the result codes
  `0–4`, and the exact field order/arity of every STATE command (§5 below).

### 5.1 AUD04 — vibration ownership (resolved)

**Investigation.** The single call path was re-verified and the overlapping-
request question answered with source evidence:

- `STATE_VIBRATION` is reachable only through `Amb.Status()`
  (`internal/amb/status.go`) — the read-and-reset command is not issued from any
  Alpaca, HTTP, or history path. `internal/alpaca_amb` calls only
  `AmbientTemperature`/`Humidity`/`DewPoint` (`observingconditions.go`), and
  `internal/alpaca_fan` channel 4 calls only `amb.AmbientTemperature()`
  (`switch.go`); both read `STATE_ENVIRONMENT`, never `STATE_VIBRATION`.
- `Amb.Status()` is reachable only through `ui.App.EAFStatus()`
  (`internal/ui/app.go:259`), polled at 1 Hz by the frontend
  (`frontend/src/app.js:528`).
- `ui.App.VibrationHistory()` reads only the local buffer
  (`amb.VibrationHistory()`), never the wire.

**Overlapping-request finding.** The frontend `setInterval` fires
`fetchEAFStatus()` every 1000 ms without awaiting the previous promise, so two
`EAFStatus()` calls can overlap if a `Status()` read cycle (four serial USB
round-trips) exceeds the poll interval. Before this phase, `Amb.Status()`
performed those four reads with no model-level serialization, so overlapping
calls could interleave their `STATE_VIBRATION` reads and double-consume the
accumulation window (the trailing read observing `valid=0`).

**Minimum correction (preserved architecture, no new framework).** A model
operation mutex (`opMu`, the accepted FAN pattern) now serializes the complete
`Status()` read cycle and the `fetchEnvironment()` read.

**Current guarantees (recorded accurately, not overstated):**

- **One call path** — `STATE_VIBRATION` is read only inside `Amb.Status()`; no
  second reader was added.
- **Environment getters do not read vibration** — `Humidity`/`DewPoint`/
  `AmbientTemperature` read `STATE_ENVIRONMENT` only.
- **History getters do not read the firmware** — `VibrationHistory()` reads the
  local buffer only.
- **Concurrent `Status()` operations are serialized** — `opMu` makes a
  concurrent `Status()` queue behind the in-flight one (proven by
  `TestOverlappingStatusSerialize`).

**Not deduplicated.** `TestOverlappingStatusSerialize` asserts two complete
physical `Status` cycles, including two `STATE_VIBRATION` read-and-reset
requests. It proves *serialization*, not *acquisition deduplication*: overlapping
`Status()` operations can still generate redundant physical acquisitions (the
trailing read observes a fresh, post-reset — possibly empty — window and appends
nothing when empty). Acquisition cadence protection and snapshot deduplication
are deferred to the owner-approved global task below and are **not** implemented
here.

### 5.1.1 Deferred owner-approved task — "Global Snapshot Caching and Firmware Load Protection"

The owner has decided to complete the AMB and EAF CSV migrations before
implementing the global TTL snapshot-caching and firmware-load optimization
architecture. It is **approved in principle** (including command-driven
invalidation) but its audit and implementation are **deferred** until both
accessory migrations are complete. Not implemented in this phase.

Scope of that future task:

- MOUNT, FAN, AMB, and EAF.
- Appropriate TTL-based state snapshots.
- Command-driven snapshot invalidation.
- Session invalidation.
- Explicit non-cacheable operations, including HANDSHAKE.
- Safety-sensitive fresh-read exceptions.
- Failed acquisition coalescing.
- AMB destructive-read ownership.
- Firmware load protection.

TTL values and cache policies are **not** finalized in this phase.

### 5.2 Implemented

**New `internal/ambproto` package (the AMB CSV command catalog):**

- `cmd.go` — command ids (`0,2,3,4,5,17,24`; id 1 reserved), result codes
  (`0,1,2,3,4`), enum name maps (`health`, `reset_reason`, `iso_zone`), and the
  success arity table.
- `client.go` — `Client` (embeds `*proto.CSVClient`), `Open`/`handshake`
  (equality-only `proto==2`, `device_type==1`, `device_id=="amb"`, decoded
  `firmware_version`, decimal `boot_id` incl. zero), `Identity`, and the generic
  `request` (Malformed/result/arity validation → `ProtocolError`).
- `messages.go` — `Error` (domain rejection), `errorForResult`, `ProtocolError`.
- `parse.go` — a small `parseState` accumulator reusing `proto.StrictUint`/
  `StrictFloat`; the sensor `error` enum maps to the external nil/
  `"SENSOR_ABSENT"`/`"SENSOR_FAULT"` string.
- `state.go` — typed `DeviceResponse`/`EnvironmentResponse`/`VibrationResponse`/
  `OrientationResponse` and their parsers, enforcing the §5.2–§5.4 valid/invalid
  combinations and mapping finite padding to nil (never a fabricated zero).
- `action.go` — `Reset`/`Bootloader` (implemented for the flashing workflow; no
  gateway consumer, no new external functionality).
- `detect.go` — CSV `HANDSHAKE` detection (`device_id=="amb"`).

**AMB model (`internal/amb`) switched from `eafproto` to `ambproto`:**

- `amb.go` — session lifecycle (handshake on connect/reconnect, `boot_id`
  restart detection, `HANDSHAKE_REQUIRED` invalidation, stale-client isolation),
  `opMu` operation serialization, and the `SetInstance`/`NewForTest` test seams.
- `status.go` — the `Status()` read cycle (STATE_DEVICE → ENVIRONMENT →
  VIBRATION → ORIENTATION) with restart detection on the STATE_DEVICE `boot_id`,
  velocity µm/s → mm/s preserved, and the existing event shape unchanged.
- `environment.go` — `Humidity`/`DewPoint`/`AmbientTemperature` via
  `fetchEnvironment()` (STATE_ENVIRONMENT only; never vibration).

### 5.3 Command coverage matrix (all 7 commands)

| Command | Request (arity) | Success response | Implemented | Tested |
|---|---|---|---|---|
| 0 HANDSHAKE | 1 `client_proto` | 5 (identity) | ✅ | ✅ |
| 2 STATE_DEVICE | 0 | 4 `health,sensor_health,reset_reason,boot_id` | ✅ | ✅ |
| 3 STATE_ENVIRONMENT | 0 | 5 `error,dew_valid,ambient_c,humidity_pct,dew_point_c` | ✅ | ✅ |
| 4 STATE_VIBRATION | 0 | 20 (read-and-reset) | ✅ | ✅ |
| 5 STATE_ORIENTATION | 0 | 6 `error,pitch_deg,roll_deg,ax_g,ay_g,az_g` | ✅ | ✅ |
| 17 RESET | 0 | 0 | ✅ | ✅ |
| 24 BOOTLOADER | 0 | 0 | ✅ | ✅ |

Id 1 (reserved CAPABILITIES) has no command and answers `INVALID_REQUEST`
(firmware-side); the gateway never sends it.

### 5.4 Session lifecycle

- Handshake on connect/reconnect; `boot_id` (decimal u32, zero valid) captured
  from the handshake and re-verified against `STATE_DEVICE` during
  initialization and every `Status()` poll.
- A changed `boot_id` detaches the session atomically (under `mu`), closes the
  transport outside the model mutex, and clears the vibration history
  (preserving the existing disconnect behaviour — AMB spec §13.5).
- `HANDSHAKE_REQUIRED` invalidates the session; the next connect re-handshakes.
- Obsolete-client late responses and obsolete disconnects are rejected and never
  modify a replacement session.
- `STATE_VIBRATION` is never read during initialization (it is read-and-reset);
  no automatic retransmission after an ambiguous outcome (AMB spec §7).

### 5.5 External compatibility

- Web/Wails JSON contracts (`Status` fields, `VibrationHistory`, `AveragePeriod`)
  unchanged; `boot_id` preserved as the 8-hex string via `proto.BootIDHex`.
- Alpaca ObservingConditions V2 unchanged; `amb.ErrUnavailable` → 1024 preserved
  (`writeEnvironmentError`); environment reads never consume a vibration window.
- Cross-device consumers (`alpaca_eaf` focuser temperature, `alpaca_fan` channel
  4) unchanged — both read `STATE_ENVIRONMENT`, never `STATE_VIBRATION`.
- Events `SensorAmb` shape unchanged (all fields still populated from the same
  `Status` snapshot).
- No database schema change, no new dependency, no new external functionality.

### 5.6 Tests

- `internal/ambproto/csv_test.go` — literal wire vectors for all 7 commands
  (request bytes + response decode from AMB spec §5.5), handshake identity/
  incompatible/wrong-type/wrong-id/boot-id-zero/malformed/unknown-result, result
  mapping (`1`,`2`,`4`), arity rejection, enum narrowing overflow, invalid
  booleans, malformed/non-finite floats, validity-flag invariants and padding,
  valid-zero vs unavailable, and no-auto-retransmit.
- `internal/amb/amb_test.go` — `Status` mapping (velocity µm/s → mm/s, iso_zone
  letter, boot_id 8-hex, history), restart detection + history clear,
  `HANDSHAKE_REQUIRED`, stale-snapshot rejection, obsolete-disconnect isolation,
  explicit disconnect during a blocked read, env valid-zero vs unavailable,
  environment reads not reading vibration, history getter not reading the wire,
  overlapping-`Status` serialization (deterministic barrier, no sleeps), and
  `initSession`.
- `internal/alpaca_amb/observingconditions_test.go` — connected reads
  (value + `ErrorNumber==0`), unavailable → 1024, disconnected → 1027, with
  singleton restoration in cleanup.
- Existing MOUNT, FAN, proto and eafproto tests unchanged (mixed-fleet
  coexistence via the shared transport tests).

### 5.7 Validation (actual results, macOS darwin/arm64, Go 1.25.0)

- `go test ./...` — all packages `ok` (now 10 packages with tests).
- `go test -race ./internal/...` — all `ok`, no races.
- `go build ./...` — OK.
- `go vet ./internal/ambproto ./internal/amb ./internal/alpaca_amb` — clean.
- `gofmt -l` on the changed files — clean.

### 5.8 Physical validation checklist (pending — hardware/owner)

Handshake + identity; all 7 commands; ambient/humidity/dew point (valid /
absent / fault / dew-non-finite); vibration (valid / no-samples / absent /
fault, units milli-g and µm/s, ISO zone); orientation; `RESET` → new `boot_id`;
`BOOTLOADER` → ROM; disconnect/reconnect (fresh handshake); DTR close/reopen
resets framing/session; simultaneous operation with MOUNT/FAN; JSON EAF
unaffected.

### 5.9 Remaining blockers

- Independent static review of the Phase 3 patch (pending).
- Physical validation (pending — hardware).
- Owner acceptance of the phase (pending).

### 5.10 AMB static review corrections (AMB-G01–G07)

The owner accepted the AMB integration architecture and requested seven targeted
corrections (no TTL caching, no coalescing, no polling redesign, no frontend
optimization). Resolution table:

| Finding | Scope | Correction (source files) | Regression tests | Remaining limitation |
|---|---|---|---|---|
| AMB-G01 | Session invalidation at every Status stage | `internal/amb/status.go` (`stageError`, `zeroStatus`); `onSessionError` applied to all four stages; no further request after invalidation | `TestStatusHandshakeRequiredAtEveryStage` | transport-failure partial snapshot (pre-existing, handled by `watch`) |
| AMB-G02 | Obsolete snapshot/history/event isolation during later stages | `internal/amb/status.go` (publication guard + atomic history append), `internal/amb/history.go` (`appendSample` pure), `internal/amb/amb.go` (`current`) | `TestClientReplacementDuringStatus` (env/vib/ori) | events.Record is async; guard is immediately prior |
| AMB-G03 | Environmental semantic validation | `internal/ambproto/state.go`, `parse.go` (ambient −45..130, humidity 0..100, dew *not* range-checked, 2-decimal precision) | `TestEnvironmentRangeValidation`, `TestEnvironmentPrecision` | dew point range deliberately unenforced (approx. bound) |
| AMB-G04 | Vibration semantic validation | `internal/ambproto/state.go`, `parse.go` (non-negative RMS/peak, sample_rate==100, 3-decimal precision) | `TestVibrationNegativeMagnitude`, `TestVibrationSampleRate`, `TestVibrationPrecision` | no DSP-derived magnitude maxima enforced |
| AMB-G05 | Orientation semantic validation | `internal/ambproto/state.go`, `parse.go` (pitch/roll ±90, gravity −2.0..+1.996, precision) | `TestOrientationRangeValidation`, `TestOrientationPrecision` | gravity magnitude not normalized/checked |
| AMB-G06 | Focused session regression coverage | `internal/amb/amb_test.go` (`stagePort`, queued-read-after-restart) | `TestQueuedEnvironmentReadAfterRestart`; existing disconnect/stale-snapshot tests | fresh-handshake recovery covered by ambproto handshake + `initSession` tests |
| AMB-G07 | Documentation and deferred optimization | this report; AUDIT.md §24.1/§24.5 | — | global caching deferred to §5.1.1 |

Independent static acceptance of the corrected patch was subsequently recorded
— see §5.12.

### 5.11 AMB final gateway corrections (AMB-G01-B, AMB-G02-B, retry safety)

The final review pass requested three remaining items; the accepted parser,
catalog, and session-lifecycle components were not reopened.

- **AMB-G01-B (terminal transport failures)** — `onSessionError` now disconnects
  on terminal transport closure in addition to `HANDSHAKE_REQUIRED`, detected via
  the client's `Done()` channel (`sessionDead`). A terminally closed transport can
  no longer remain temporarily attached before the asynchronous `watch()` teardown:
  `Status()`/`fetchEnvironment()` stop transmitting, publish no partial snapshot,
  and report `Detected=false`; a replacement session is never modified. Recoverable
  command failures (domain result codes) and protocol errors still leave the
  session current — it does not disconnect indiscriminately on every error.
  Regression: `TestTerminalTransportFailureStopsStatus`.

- **AMB-G02-B (snapshot and event publication)** — inspected the publication
  sequence after the final current-client guard. The acquisition publication point
  is the atomic `t.conn == c` check + history append under `mu`; the subsequent
  `events.Record` is a best-effort asynchronous audit of an already-committed
  snapshot that carries its own boot identity and never rewrites the replacement
  session. A snapshot is either committed before a disconnect (a legitimate
  historical measurement) or discarded after it; no obsolete data is presented as
  current replacement-session data. No code change was required (documented in
  `internal/amb/status.go`).

- **Vibration retry safety** — `TestNoRetransmitOnTimeout`
  (`internal/ambproto/csv_test.go`) asserts an ambiguous `STATE_VIBRATION`
  (read-and-reset) is transmitted exactly once (`"4,1\n"`) and never automatically
  retransmitted after a timeout; there is no retry loop at the client or model
  level.

- **Validation (macOS darwin/arm64, Go 1.25.0):** `go test ./...` (all `ok`),
  `go test -race ./internal/...` (no races), `go build ./...`, `go vet
  ./internal/ambproto ./internal/amb ./internal/alpaca_amb ./internal/proto`
  (clean), `gofmt -l` (clean).

- **Remaining non-blocking limitations:** redundant physical vibration
  acquisitions across overlapping polls (AUD04) remain deferred to the
  "Global Snapshot Caching and Firmware Load Protection" task (§5.1.1);
  fresh-handshake recovery is covered by the ambproto handshake tests and
  `TestInitSession` rather than an end-to-end reconnect test; physical validation
  remains hardware/owner-gated.

- **AMB physical validation requirements (pending):** handshake + identity; all 7
  commands; ambient/humidity/dew (valid/absent/fault/dew-non-finite); vibration
  (valid/no-samples/absent/fault, milli-g and µm/s units, ISO zone); orientation;
  `RESET` → new `boot_id`; `BOOTLOADER` → ROM; disconnect/reconnect; DTR
  close/reopen; simultaneous operation with MOUNT/FAN; JSON EAF unaffected.

### 5.12 Phase 3 static acceptance

Phase 3 AMB CSV gateway integration has **passed independent static review** and
is accepted. No additional production code changes were requested.

- **AMB-G01 through AMB-G07:** accepted.
- **AMB-G01-B (terminal transport failures):** accepted.
- **AMB-G02-B (snapshot/event publication):** accepted.
- **Vibration no-retransmission:** accepted for the tested scenario
  (`TestNoRetransmitOnTimeout`).
- **Phase 3 independent static review:** accepted.
- **Physical validation:** pending.
- **Owner final product acceptance:** pending.

**Non-blocking residual observations (deferred to future consolidation):**

- **AMB-R01** — strengthen coverage of terminal transport closure immediately
  after a successful response and before snapshot publication.
- **AMB-R02** — strengthen `TestNoRetransmitOnTimeout` to assert the specific
  timeout classification rather than merely any error.

**AUD04** acquisition deduplication remains explicitly deferred to the approved
global snapshot caching and firmware-load protection task (§5.1.1).

**Current gateway migration status:**

- MOUNT: CSV, static acceptance completed.
- FAN: CSV, static acceptance completed (residual FAN-R01–FAN-R06 preserved,
  §4.9).
- AMB: CSV, static acceptance completed.
- EAF: legacy JSON, deferred — the owner has instructed that EAF integration must
  not begin yet.

No global TTL caching, polling optimization, or other implementation phase is
begun. Legacy JSON support is preserved.

---

## 6. Phase 4 — EAF integration (conditional)

- **Baseline:** eaf spec, `eaf_firmware@a8ecda87…b8870`, SHA-256
  `aa7f7a4f7d9221d8bf12ba2cd7dda12d0c4d40d185ef3702c820378d059c2e51`, **draft —
  not approved**. Snapshot:
  [`eaf/PROTO01_SPECIFICATION.md`](reference/proto01/eaf/PROTO01_SPECIFICATION.md).
- **Dependencies / blockers:** Phase 1; **final EAF spec approval**; EAF firmware
  CSV implementation. This phase **must not start** until the spec is signed off
  and the firmware speaks CSV.
- **Required code changes:** new EAF CSV catalog (`0,1,2,10,17,18,21,22`);
  `HANDSHAKE` detection; `fault`→`Status.Health` mapping (owner decision, EAF §15
  item 2); limits from CAPABILITIES (`MaxStep`/`MaxIncrement`); absolute-destination
  `MoveTo` + fresh `expected_counter` across `COUNTER_CHANGED` retries; remove
  optimistic position assignment; numeric result-code mapping.
- **Required tests:** literal vectors for all 8 commands; `COUNTER_CHANGED` retry
  (≤3, fresh id, absolute destination preserved); session lifecycle; `internal/eaf`
  + `internal/alpaca_eaf` tests; Focuser `Temperature = (amb+fan)/2` unchanged.
- **Acceptance criteria:** conditional on spec + firmware; tests green; no external
  Focuser contract change.

### 6.1 EAF readiness verification (2026-12-05) — BLOCKED

Read-only audit of `eaf_firmware@a8ecda87…b8870` (clean tree). Phase 4 remains
**not started**; the evidence and blockers are recorded in
[`PROTO01_ACCESSORIES_AUDIT.md` §25–§31](../PROTO01_ACCESSORIES_AUDIT.md). Summary:

- **Firmware still JSON** — `proto_frame.c` frames length-prefixed JSON
  (`PROTO_MAX_FRAME=2048`); no `proto_csv.c`/`proto_line.c`; `boot_id` is an 8-hex
  string, not decimal u32. A gateway CSV client would have no device to talk to.
- **Spec not approved** — "finalized for owner approval"; three §15 decisions open;
  no owner-acceptance record (contrast MOUNT/FAN/AMB).
- **Motor F7/F8 corrections implemented and verified** — `motors_transition_reserve`
  atomically validates `expected_counter`; generation is captured at reservation;
  the host suite passes (29 scenarios, normal + UBSan).
- **Firmware compiles at HEAD** — `idf.py build` succeeded (ESP-IDF v6.0.1);
  `eaf_firmware.bin` 0x46960 bytes, 81% app partition free.
- **Absent:** CSV proto host suite (`test/proto`), CDC/Python CSV client, and any
  physical validation.

Phase 4 must not start until: (1) the spec is owner-approved; (2) the EAF firmware
migrates to CSV; and (3) the §15 decisions (`fault`→health mapping,
`firmware_version` macro) are resolved.

---

## 7. Phase 5 — Cross-device regression

- **Scope:** mixed fleet during transition (MOUNT CSV, FAN CSV, AMB CSV, EAF JSON
  until Phase 4). Verify detection resolves all four devices without cross-framing
  corruption (AMB spec §13.3: close/reopen between framing switches; wrong-identity
  or incompatible CSV responses never trigger a JSON probe).
- **Required tests:** the existing `TestCSVAndJSONClientsCoexist` pattern extended
  to the four-device fleet; a regression asserting each device still resolves on
  its own port.
- **Acceptance criteria:** no device regresses; CSV and JSON paths do not interfere.

---

## 8. Phase 6 — Physical validation

- **Scope (owner-executed, on hardware):** handshake; `RESET` (new `boot_id` after
  reconnect); `BOOTLOADER` (ROM detection); disconnect/reconnect; malformed/
  fragmented/oversized lines; stale/duplicate responses; `COUNTER_CHANGED` retry;
  button-less flashing workflows (JSON→CSV first-flash bootstrap for each device).
- **Acceptance criteria:** the CDC suites and the Alpaca integration suite pass
  against the connected devices; flashing works end-to-end.

---

## 9. Phase 7 — Legacy internal JSON removal

- **Precondition (PLAN04 / DOC04):** the MOUNT, FAN, AMB, and EAF migrations must
  all be implemented **and physically validated** before any legacy JSON transport
  is removed. JSON support is not removed incrementally; the external Web and
  Alpaca JSON interfaces remain unchanged.
- **Preserve external contracts (PLAN05):** the Web and Alpaca JSON interfaces
  are preserved unchanged during and after this cleanup — only the internal USB
  JSON transport is removed.
- **Scope (PLAN06):** remove only the obsolete legacy JSON implementations with
  no remaining consumers — the JSON transport (`internal/proto/client.go`,
  `internal/proto/frame.go`) and the JSON-era `eafproto` client. If the migrated
  EAF CSV catalog lives in `internal/eafproto`, keep that package and remove only
  its JSON client; do **not** delete the whole package.
- **Acceptance criteria:** build + unit + race green; no legacy JSON code path
  remains; Web/Alpaca contracts unchanged.

---

## 10. Cross-cutting rules

- One shared CSV transport (`proto.CSVClient`); no second CSV transport.
- Firmware as authority for capabilities, states, and limits.
- Never auto-retry a side-effecting operation after an ambiguous outcome
  (timeout/reconnect/reboot): re-handshake and re-read state.
- Preserve the external Web and Alpaca contracts (paths, device numbers, names,
  error numbers) — no external contract change is authorized.
- Record the exact baseline (repo, commit, SHA-256, approval status) in each
  phase's change report.
- **Single report (PLAN03):** this document is the one implementation-and-
  validation report for all phases; do not create a new temporary report per
  patch.
- **Defer `boot_id` helper (PLAN07):** do not extract a `boot_id` formatting
  helper until the first accessory consumer exists (Phases 2/3). No such helper
  was added in Phase 1.
- **`firmware_version` is identity, not a protocol gate (AUD07):**
  `firmware_version` is identity information reported by the handshake. It must
  **not** be compared against a hardcoded release string as a protocol-
  compatibility requirement; only `proto` (equality-only, per framing family) is
  the version gate.

---

*End of PLAN01. This is the single maintained implementation-and-validation
report (PLAN03). Phase 1 (shared CSV grammar + MOUNT regression), Phase 2 (FAN
CSV integration, static acceptance completed with residual FAN-R01–R06) and
Phase 3 (AMB CSV integration, static acceptance completed with residual
AMB-R01–R02) are implemented and validated. MOUNT, FAN and AMB are on CSV with
static acceptance completed; EAF remains on legacy JSON and its integration is
deferred by owner instruction. Physical validation and owner final product
acceptance remain pending. Phases 4–7 remain planned and are not authorized.*
