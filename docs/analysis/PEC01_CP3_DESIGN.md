# PEC01-CP3.0 — Gateway MOUNT v7 Migration (design-only)

**Status:** CP3.0 (design) approved; CP3.1 (implementation) delivered — **pending owner validation.**
The design and the CP3.1 implementation record live in this document (§11). No builds, tests, SQL,
Git or hardware operations are executed by the assistant; the owner performs all execution.
**Initiative:** PEC01 (proposed identifier). RA-only periodic-error correction. The firmware owns
mathematical evaluation, motion admission and execution; the gateway owns learning, model
persistence, phase estimation, confidence and activation decisions (future checkpoints).
**Owner of this work:** `mount_panel` (gateway protocol client + audit schema).
**Date:** 2026-12-26.

---

## 1. Objective

Migrate the `mount_panel` gateway client from **MOUNT v6** to **MOUNT v7** so it is a complete,
byte-accurate peer of the now-v7 firmware, without changing any existing Alpaca, mount-model or UI
behaviour.

The firmware speaks **v7 only** (`proto = 7`). The gateway still speaks v6, so today:

- the handshake **fails** (`INCOMPATIBLE_PROTOCOL`: firmware `7` vs gateway `6`);
- every `STATE` read **fails** at the arity gate (firmware sends 26 fields, the client expects 24);
- the two new commands (`PEC_CONFIG` 19, `PEC_ENABLE` 20) are **not representable**.

This document identifies the exact production and test files that change, the design decisions, and
a minimal implementation sequence with acceptance criteria.

The authoritative wire contract is `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md`
(MOUNT v7). The read-only mirror at `docs/reference/proto01/mount/PROTO01_SPECIFICATION.md` is
already at v7 (working-tree copy); the mirror manifest (`docs/reference/proto01/README.md`) is stale
and must be re-synced (see §9.3).

---

## 2. Scope and non-goals

### 2.1 In scope (CP3.0)

1. **Protocol version and handshake** — bump `ProtoVersion` 6 → 7.
2. **Command catalog** — add `CmdPecConfig` (19) and `CmdPecEnable` (20); register their success
   arity and audit family.
3. **STATE representation** — extend `StateResponse` from 24 to 26 fields
   (`pec_active`, `pec_velocity_dps`) and parse them.
4. **Command serialization** — `Client.PecConfig` (26 request args) and `Client.PecEnable` (1 arg),
   with the existing local-validation and non-finite-grammar conventions.
5. **Audit recording and database schema** — persist the two new STATE fields on
   `event_mount_response` and the two new commands on `event_mount_command` via the schema-rebuild
   mechanism (`schemaVersion` 5 → 6, history discarded — owner-authorized).
6. **Regression tests** — update every v6 wire/STATE fixture to v7 and add literal-wire tests for the
   two new commands and the two new STATE fields.

### 2.2 Out of scope (KISS / YAGNI — deliberately deferred)

- **No v6 compatibility layer.** The handshake rejects `proto != 7` exactly as it rejected `!= 6`
  (D37/E369). One version, no dual dispatch.
- **No learning algorithm, no phase estimation, no confidence, no model persistence** — the gateway
  model/persistence/activation ownership is a later checkpoint (PEC01 CP4+).
- **No automatic PEC activation** — nothing in the gateway calls `PecEnable(true)` at this
  checkpoint.
- **No mount-model wrapper** (`Mount.PecConfig` / `Mount.PecEnable`) — deferred until a caller
  (activation/learning) exists, following the `Mount.SelectPolicy` pattern (§5.4).
- **No Alpaca surface** — ASCOM/ITelescopeV4 has no PEC property; no adapter change.
- **No UI changes** — `Status()` and the frontend are untouched; `pec_active`/`pec_velocity_dps` are
  not added to the UI status snapshot.

---

## 3. Current gateway state (v6) — investigation findings

The gateway is a complete MOUNT v6 client. The relevant surface:

| Concern | Location | Current v6 value |
|---|---|---|
| Wire version | `internal/mountproto/cmd.go:28` | `const ProtoVersion = 6` |
| Command ids | `internal/mountproto/cmd.go:6-25` | ids 0–18 (`CmdSelectConfig = 18`); no 19/20 |
| Result codes | `internal/mountproto/cmd.go:31-41` | 0–4, 10–13 (unchanged in v7) |
| Response arity | `internal/mountproto/cmd.go:69-88` | `CmdState: 24`; 18 entries |
| STATE struct | `internal/mountproto/state.go:14-39` | 24 fields; no PEC fields |
| STATE parse | `internal/mountproto/state.go:52-85` | parses `f[0..23]` |
| Audit families | `internal/mountproto/audit.go:14-32` | 18 entries; no 19/20 |
| STATE audit | `internal/mountproto/audit.go:75-98` | maps 24 fields to `MountResponse` |
| Schema version | `internal/database/schema.go:44` | `const schemaVersion = 5` |
| Command DDL | `internal/database/schema.go:91-113` | `policy` column (v6); no PEC columns |
| Response DDL | `internal/database/schema.go:115-155` | six Fine/High columns; no PEC columns |
| Command detail | `internal/database/details.go:33-56` | `Policy *uint32`; no PEC fields |
| Response detail | `internal/database/details.go:61-103` | six Fine/High fields; no PEC fields |
| Writer mapping | `internal/database/writer.go:223-249` | maps the above |
| Migration chain | `internal/database/schema.go:298-333` | `case 3`, `case 4`; no `case 5` |

The handshake code (`internal/mountproto/client.go:45-108`) is version-generic: it compares
`protoVer != ProtoVersion` and reports both versions. **No handshake code change is needed** — only
the constant and the test fixtures.

The MOUNT v7 delta (from the v7 spec, which consolidates v6 + the PEC01 CP2.2 extension):

- **Handshake**: `proto = 7` (shape unchanged, §4).
- **Command catalog**: +`19 PEC_CONFIG` (26 → 0), +`20 PEC_ENABLE` (1 → 0). All existing 18 commands
  are byte-identical (ids, arities, result codes, semantics). (§5)
- **STATE**: 24 → 26 fields; the two appended fields are `pec_active` (bool) and `pec_velocity_dps`
  (signed float, 9 decimals). The 24 pre-existing fields are byte-identical and in the same order.
  (§5.3)
- **Result codes**: unchanged (0–4 common; 10–13 mount-domain). (§8)
- **CAPS / CONFIG_GET**: unchanged (16 / 5 fields). (§5.2, §5.4)

---

## 4. Design decisions

### D-PEC1 — Wire version bump only; no compatibility layer

`ProtoVersion` becomes `7`. The handshake's incompatible path and its `INCOMPATIBLE_PROTOCOL` result
(3) are already generic and require no change. No build flag, no dual dispatch, no v6 fallback
(D37/E369). A v6 firmware is rejected with `INCOMPATIBLE_PROTOCOL` reporting `firmware 6, gateway 7`.

### D-PEC2 — STATE: append two typed fields, keep one-pass parsing

`StateResponse` gains `PecActive bool` and `PecVelocityDps float64`, parsed as `f[24]` (bool) and
`f[25]` (signed float) in the existing single-pass `parseState` accumulator. `pec_velocity_dps` is a
signed commanded reference, so it uses `ps.Float` (not `nonNegative`). Malformed fields are rejected,
never zero-substituted (E198). The arity gate moves from 24 to 26, which is what currently rejects
the firmware's 26-field response.

### D-PEC3 — PEC command serialization and local validation

A new `internal/mountproto/pec.go` (one file per use case) carries:

```go
type PecComponent struct {
    AmplitudeArcsec float64 // ≥ 0 arc-sec
    PeriodDeg       float64 // ≥ 0.01 output-axis degrees (MOTORS_PEC_MIN_PERIOD_DEG)
    PhaseRad        float64 // radians
}

func (c *Client) PecConfig(gain float64, components []PecComponent) error
func (c *Client) PecEnable(enable bool) error
```

- `PecConfig` emits exactly 26 request args: `gain`, `count = len(components)`, then eight
  `(A, P, φ)` triplets (unused triplets are canonical zero padding). `len(components) > 8` is a local
  **INVALID_REQUEST** (structural arity, analogous to the `policy > 1` / `axis > 1` local
  validations). Non-finite `gain`/`A`/`P`/`φ` are local **INVALID_REQUEST** via `f64` (E212).
  Numeric domain bounds (`gain ∉ [0,1]`, `A < 0`, `P < 0.01`, the aggregate envelope) are **left to
  the firmware** (`OUT_OF_RANGE`), matching the existing convention that the client never duplicates
  dynamic admission (see `ConfigLimits`).
- `PecEnable` emits one arg `0`/`1`; the bool is already normalized, no local validation.
- Both use the `request` helper, so auditing and arity/result handling are inherited.

### D-PEC4 — Audit: scalar STATE columns; JSON block for the model

- `event_mount_response` gains two **scalar** columns (`pec_active INTEGER`,
  `pec_velocity_dps REAL`), matching the existing 24 discrete STATE columns.
- `event_mount_command` gains four columns: `pec_gain REAL`, `pec_count INTEGER`, `pec_model TEXT`
  (JSON array of the eight components), `pec_enable INTEGER`. `pec_model` mirrors the existing
  `capabilities_json` precedent: a coherent block of 24 values is stored as JSON, while the two
  scalar summary facts (`gain`, `count`) remain filterable columns. `pec_enable` records the
  `PEC_ENABLE` toggle.
- `MountCommand` gains `PecGain *float64`, `PecCount *uint32`, `PecModel json.RawMessage`,
  `PecEnable *bool`; `MountResponse` gains `PecActive *bool`, `PecVelocityDps *float64`. Pointer
  fields stay `nil` (NULL) for commands/responses that do not carry them.

### D-PEC5 — Audit family labels

`PEC_CONFIG` → `config` (a model/configuration write, alongside `CONFIG_LIMITS`/`SELECT_CONFIG`).
`PEC_ENABLE` → `control` (an activation toggle of an ongoing correction, alongside
`TRACKING`/`TRACKING_STOP`). *(Proposed; confirm at review.)*

### D-PEC6 — Schema rebuild; audit history discarded (owner decision)

**Owner-authorized (2026-12-26):** this schema revision discards existing audit history. The audit
database remains a disposable audit trail.

- `schemaVersion` 5 → 6.
- The PEC columns are added to the current `schema` DDL, not via `ALTER TABLE`.
- The existing schema-rebuild mechanism is reused: any database whose `user_version != 6` is dropped
  and rebuilt from the current schema.
- **No `migrateV5toV6`** and **no new `case` branch.** The additive v3→v4→v5 migration paths are
  removed: a retained additive path can no longer reach a correct v6 schema (it adds the v5 columns
  and would stamp `user_version = 6` without the PEC columns). Removing them is the necessary
  consequence of "no additive v5→v6 migration" + "reuse the rebuild mechanism".

### D-PEC7 — Durable PEC model lives in `config.json` (owner decision)

The audit database records the PEC **events** (which model was loaded/enabled, and the STATE
telemetry), but it is never the durable store for a learned model. When the gateway implements model
persistence (PEC01 CP4+), the learned PEC model persists in `config.json` (the gateway configuration
file, alongside site, guide rates and STOW positions), independently of the audit database. The audit
`pec_model` JSON column is an event record of what was commanded, not durable state.

---

## 5. Public and internal interfaces

### 5.1 `internal/mountproto` (the client — internal to the repo, public to the models)

- `ProtoVersion = 7`; `CmdPecConfig = 19`; `CmdPecEnable = 20`.
- `responseArity`: `CmdState` 24 → 26; `CmdPecConfig: 0`; `CmdPecEnable: 0`.
- `StateResponse` + `PecActive`, `PecVelocityDps`.
- `Client.PecConfig`, `Client.PecEnable` (new `pec.go`).
- `commandFamily` + two entries; `responseDetails` + two STATE fields; a `marshalPec` for the JSON
  model column.

### 5.2 `internal/mount` (model)

**No change at CP3.0.** `StateResponse` gains two fields accessed only by name; the model's
consumers (`state.go`, `status.go`, `slew.go`, `tracking.go`, …) read the fields they need and are
unaffected. The two new fields are available for a future activation/learning consumer but are not
surfaced.

### 5.3 `internal/alpacatelescope` / `internal/alpacaswitch` / `internal/alpacaweather` /
`internal/alpacafocuser`

**No change.** The Alpaca Telescope interface has no PEC surface. The unified Switch exposes the
Fine/High policy channel via `Mount.SelectPolicy`; PEC adds **no** switch channel at this checkpoint.

### 5.4 `internal/ui` / `frontend`

**No change.** No binding, no `Status()` field, no frontend control.

### 5.5 `internal/database`

Schema + detail structs + writer mapping + schema rebuild (owner-authorized history discard; see §4,
§6).

---

## 6. Exact files requiring change

### 6.1 Production files

| File | Change |
|---|---|
| `internal/mountproto/cmd.go` | `ProtoVersion = 7`; add `CmdPecConfig = 19`, `CmdPecEnable = 20`; `responseArity[CmdState] = 26`; add `CmdPecConfig: 0`, `CmdPecEnable: 0`; refresh the `MOUNT v6` header comments → v7 |
| `internal/mountproto/state.go` | `StateResponse` + `PecActive bool`, `PecVelocityDps float64`; parse `f[24]`, `f[25]`; refresh the "24-field" doc comment → 26 |
| `internal/mountproto/pec.go` (new) | `PecComponent`; `Client.PecConfig`; `Client.PecEnable`; `marshalPec` |
| `internal/mountproto/audit.go` | `commandFamily` + `CmdPecConfig: "config"`, `CmdPecEnable: "control"`; `responseDetails` STATE case + `PecActive`, `PecVelocityDps` |
| `internal/database/schema.go` | `schemaVersion = 6`; PEC columns added to the `schema` DDL (`event_mount_command` + `pec_gain`/`pec_count`/`pec_model`/`pec_enable`; `event_mount_response` + `pec_active`/`pec_velocity_dps`); `insertMountCommandSQL` + `insertMountResponseSQL` column lists; remove `migrateV3toV4`/`migrateV4toV5` and the `case 3`/`case 4` branches so any non-v6 database drops and rebuilds (reuse the existing rebuild mechanism) |
| `internal/database/details.go` | `MountCommand` + 4 PEC fields; `MountResponse` + 2 PEC fields |
| `internal/database/writer.go` | `childInsert` `TypeMountCommand` + 4 values; `TypeMountResponse` + 2 values |

### 6.2 Test files (fixtures and regressions)

The handshake prefix `6` and every 24-field STATE fixture must move to v7. STATE arity is enforced by
the `request` helper, so any 24-field fixture would fail as "response arity 24 != 26" — the fixtures
must be extended to 26 fields so the tests keep exercising their original intent (not arity).

| File | Change |
|---|---|
| `internal/mountproto/csv_test.go` | `handshakeResp` → `7`; `TestHandshakeIdentity` proto 7; incompatible/`RejectsV3/V4/V5` error strings → `gateway 7`; add `TestHandshakeRejectsV6Proto`; `TestHandshakeWrongDeviceType`/`TestHandshakeUnrecognizedDevice` fixtures → `7`; `TestWriteCommandWireContract` prefix `0,1,6\n` → `0,1,7\n` (and add `pec_config`/`pec_enable` cases); `TestStateParsing` → 26 fields (assert `PecActive`/`PecVelocityDps`) |
| `internal/mountproto/parse_test.go` | every 24-field STATE malformed-enum line → 26 fields (append valid `,0,0.000000000`); add `TestStateRejectsMalformedPecActive` / `…PecVelocity`; add `TestPecConfigRejectsTooManyComponents`, `TestPecConfigRejectsNonFinite` |
| `internal/mountproto/audit_test.go` | `TestCommandFamily` + 2 entries; `TestResponseDetailsState` + `PecActive`/`PecVelocityDps` assertions |
| `internal/mount/motion_intent_test.go` | `stateFields` helper (line 511) → 26 fields |
| `internal/mount/cache_test.go` | `stateResp` helper (line ~103) → 26 fields |
| `internal/mount/sync_concurrency_test.go` | `gatedState` const (line 130) → 26 fields |
| `internal/mount/abort_slew_test.go` | inline STATE helper (line 16) → 26 fields |
| `internal/mount/state_test.go` | STATE helper (line 15) + inline strings (lines 197, 271) → 26 fields |
| `internal/mount/stow_test.go` | STATE helper (line 26) → 26 fields |
| `internal/mount/sync_test.go` | STATE helpers (lines 29, 271) → 26 fields |
| `internal/mount/unstow_test.go` | STATE helper (line 12) → 26 fields |
| `internal/database/events_test.go` | remove the v3→v4 / v4→v5 additive-migration tests and their `createV3DB`/`createV4DB` fixtures (history preservation is retired); add a rebuild test (a v5-shaped database is dropped and rebuilt at v6 — history gone, PEC columns present) and `TestRecordMountResponseV7Fields` / `TestRecordMountCommandPec` for the PEC columns |

Not affected: `test/cdc` (uses `mountproto.ProtoVersion` and typed `StateResponse`; no raw fixtures),
`test/alpaca` (builds `mount.NewForTest` with fake clients; no wire fixtures), the three accessory
protocol suites (EAF/FAN/AMB are unchanged, D37), and `internal/proto`/`internal/statecache`
(transport- and device-agnostic).

---

## 7. Minimal implementation sequence

Each step compiles and its unit tests pass in isolation; the owner executes builds/tests (assistant
does not).

1. **Protocol constant + command catalog** — `cmd.go`: `ProtoVersion = 7`, add `CmdPecConfig`/
   `CmdPecEnable`, arity entries. *Acceptance: `go build ./...`; `go test ./internal/mountproto/` with
   updated handshake fixtures passes.*

2. **STATE 26 fields** — `state.go`: add `PecActive`/`PecVelocityDps`; parse `f[24..25]`; arity 26.
   Update all 24-field STATE fixtures (§6.2) to 26 fields. *Acceptance: `go test ./internal/mount/...`
   passes (mount-model tests exercise the arity gate through the real client); `go test ./internal/mountproto/...`
   passes.*

3. **PEC commands** — new `pec.go` (`PecConfig`, `PecEnable`); `audit.go` family + `marshalPec`.
   Add literal-wire tests. *Acceptance: `TestPecConfigWire`/`TestPecEnableWire` assert exact bytes;
   local-validation tests pass; `go test ./internal/mountproto/...` passes.*

4. **Database schema + audit** — `schema.go` v6 (schema-rebuild, history discarded); `details.go`;
   `writer.go`. Reconcile the migration tests and add column-persistence + rebuild tests. *Acceptance:
   `go test ./internal/database/...` passes (a non-v6 database is dropped and rebuilt at v6; the PEC
   columns persist).*

5. **Full regression** — `go build ./...`, `go vet ./...`, `go test ./...`, `go test -race ./...`,
   and `node --test` in `frontend/` (unchanged, but run to confirm no frontend regression). Accessory
   suites (EAF/FAN/AMB) must pass unchanged. *Acceptance: green across all; no test weakened, no
   tolerance relaxed, no timeout extended.*

6. **Documentation consolidation** — re-sync the mirror manifest (§9.3); register PEC01 in the
   roadmap (§9.1); record validation results in this document (§10). *Acceptance: owner confirms the
   manifest hash and roadmap entry.*

---

## 8. Acceptance criteria (summary)

- `proto = 7` handshake succeeds against v7 firmware; a v6 firmware is rejected with both versions
  reported.
- A 26-field `STATE` parses; a 24-field (v6) `STATE` is rejected at the arity gate as a protocol
  error (no silent truncation).
- `PEC_CONFIG` serializes exactly 26 args (gain, count, 8 triplets); `PEC_ENABLE` serializes exactly 1.
- `count > 8` and non-finite model fields are local `INVALID_REQUEST`; domain bounds are the
  firmware's `OUT_OF_RANGE`.
- `event_mount_response` carries `pec_active`/`pec_velocity_dps`; `event_mount_command` carries the
  PEC model/command columns; a v5 (or any pre-v6) database is dropped and rebuilt at v6 (audit history
  discarded — owner-authorized); the PEC columns persist.
- All existing Alpaca, mount-model, UI and accessory behaviour is preserved; no UI, Alpaca, or model
  surface change.

---

## 9. Cross-cutting notes

### 9.1 Roadmap registration

PEC01 is not yet in `docs/ROADMAP.md` (it is a "proposed identifier"). Registering the initiative and
this checkpoint is a **roadmap (normative) change requiring owner approval**; it is listed as a
closure-time action, not performed here.

### 9.2 Analysis-record ownership

This document is the persistent roadmap-task reference for CP3 (§13.1). CP1
(`PEC01_CP1_LEARNING_FEASIBILITY.md`) covers learning feasibility; the firmware side (PEC01 CP0/CP2)
lives in `mount_firmware`. The gateway activation/learning checkpoints (CP4+) will extend this record
rather than open a new one.

### 9.3 Mirror manifest is stale

`docs/reference/proto01/mount/PROTO01_SPECIFICATION.md` is already the v7 document (read and verified
in this investigation), but `docs/reference/proto01/README.md` still lists the mount snapshot as
`proto = 3` / HEAD `b6f76ff…` / "dirty". Per the mirror governance, re-copy the upstream v7 spec and
update the manifest row (proto `7`, new HEAD + SHA-256, doc-vs-HEAD status) as part of the
implementation checkpoint — a byte-copy + hash verification the owner executes.

---

## 10. Open items and authorization status

- **D-PEC5** (family labels `config`/`control` for the two PEC commands) is proposed; confirm at
  review.
- **Owner decision (2026-12-26) — database schema:** discard audit history for the v6 revision;
  reuse the schema-rebuild mechanism; no v5→v6 additive migration; durable PEC models will persist in
  `config.json`, independently of the audit database (D-PEC6, D-PEC7).
- **Deferred by design:** mount-model `PecConfig`/`PecEnable` wrappers, model persistence, learning,
  phase estimation, confidence, activation, any UI/Alpaca surface, and the roadmap registration.

**Authorized now:** this design document (the analysis checkpoint) only.
**Not authorized:** production code, firmware, protocol, database-schema or normative-contract
changes; SQL/build/test/Git/hardware execution by the assistant.
**Next action:** independent review of this design; owner approval to begin CP3 implementation.

---

## 11. Implementation record (CP3.1)

**Status:** CP3.1 **closed — owner-validated** (2026-12-26); physical integration validation remains
pending. CP3.1-R01 source review accepted; corrections applied (test wire arity, the canonical
eight-component audit model, the remaining legacy STATE fixtures, regression coverage, documentation).

**Owner validation (owner-provided; not independently executed by the assistant):**

- Protocol and database tests: **passed**.
- Full Go regression: **all 21 packages passed**.
- Race detector: **all 21 packages passed**.
- Go vet: **no errors reported**.

**Production changes:**

- `internal/mountproto/cmd.go` — `ProtoVersion = 7`; `CmdPecConfig`/`CmdPecEnable` (19/20); `CmdState`
  arity 26.
- `internal/mountproto/state.go` — `StateResponse` + `PecActive`/`PecVelocityDps` (fields 24/25).
- `internal/mountproto/pec.go` *(new)* — `PecComponent`; `PecConfig` (normalized canonical
  eight-component model, shared by wire and audit); `PecEnable`; `marshalPec`.
- `internal/mountproto/audit.go` — PEC families (`config`/`control`); STATE `boot_id` +
  `pec_active`/`pec_velocity_dps`.
- `internal/database/details.go` — `MountCommand` + `PecGain`/`PecCount`/`PecModel`/`PecEnable`;
  `MountResponse` + `PecActive`/`PecVelocityDps`.
- `internal/database/schema.go` — `schemaVersion = 6`; PEC columns; schema-rebuild (history
  discarded); obsolete `migrateV3toV4`/`migrateV4toV5` removed.
- `internal/database/writer.go` — column/value mapping for the new fields.

**Test changes:** v7 handshake + `TestHandshakeRejectsV6Proto`; 26-field STATE everywhere (mount,
alpacatelescope, alpacaswitch, mountproto); PEC wire/parse/audit tests (zero and eight components,
enable false, negative and zero velocity); schema-rebuild, PEC-column persistence, NULL-vs-0 audit
distinction, and reopen-preserves tests; obsolete migration tests removed.

**Documentation:** ROADMAP PEC01 registration; mirror manifest mount row → v7 (verified byte-identical,
SHA-256 `d2e44ae54cde430b907b54d38013ebe301e8911b49be4cb8b740396a070ee194`).
