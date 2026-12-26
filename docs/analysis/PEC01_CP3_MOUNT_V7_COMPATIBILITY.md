# PEC01-CP3 — mount_panel MOUNT v7 compatibility (proposal)

**Status:** proposal for owner review — **not authorized for implementation.**
**Initiative:** PEC01. CP2.2 (firmware MOUNT v7 protocol) is closed and owner-validated.
**Owner:** `mount_panel` (gateway). The firmware protocol contract is
[`mount_firmware/docs/analysis/PEC01_CP2_PROTOCOL_CONTRACT.md`](../../mount_firmware/docs/analysis/PEC01_CP2_PROTOCOL_CONTRACT.md)
and the normative spec `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md` (mirrored at
`docs/reference/proto01/mount/PROTO01_SPECIFICATION.md`).

---

## 1. Objective and scope

Adapt the `mount_panel` gateway to the firmware's **MOUNT v7** protocol, restricted to **transport,
serialization, STATE parsing and PEC command support**. No learning, phase estimation, confidence,
automatic activation, adaptation, UI or Alpaca surface is added.

- Bump the gateway's MOUNT protocol version to 7.
- Parse the 26-field STATE (append `pec_active`, `pec_velocity_dps`).
- Add typed request encoders for `PEC_CONFIG` (19) and `PEC_ENABLE` (20), RA-only, with the fixed
  eight-component arity and canonical zero padding.
- Preserve the existing typed-argument idempotency, session/`boot_id` handling and disconnect
  behavior unchanged.

**Non-goals (deferred):** PEC learning/model-fitting, phase estimation, confidence/validity,
automatic activation, gain/adaptation, and any Alpaca/UI exposure of PEC.

---

## 2. Changes

### 2.1 `internal/mountproto`

- `cmd.go` — `ProtoVersion` 6→7; `CmdPecConfig = 19`, `CmdPecEnable = 20`; STATE success arity 26.
- `messages.go` / `state.go` — `StateResponse` gains `PecActive bool` and `PecVelocityDps float64`
  (fields 24/25); parse and validate them like the other STATE fields.
- `action.go` (or `control.go`) — `PecConfig`/`PecEnable` typed request methods that emit the exact
  wire forms (RA-only, no axis argument), with the same non-finite/range validation discipline as the
  other commands.
- `audit.go` — audit-family mapping for the two new commands (e.g. family `action`/`control`), reusing
  the existing command/response audit path.

### 2.2 `internal/database` (optional, minimal)

Only if PEC commands should be observable in the audit log: extend `event_mount_command` with the
typed PEC columns (gain, count, component fields) — otherwise the envelope is sufficient. No schema
change is required for transport compatibility.

### 2.3 `internal/mount`

Expose no new public behavior: optionally add session-bound internal methods
`SetPecModel`/`EnablePec`/`DisablePec` that hold `opMu`, apply the session checks, issue the
`mountproto` calls and invalidate the STATE cache — **not** wired to Alpaca/UI, **no** automatic
activation. These are the mechanical hooks a later learning checkpoint will drive.

---

## 3. Preserved contracts

The step generator, ISR, TMC, profiles, firmware motion behavior, and the gateway's existing session
ownership, `opMu` serialization, PERF01 caching, and disconnect/reconnect handling are unchanged.
MOUNT v7 is a breaking revision with coordinated deployment (no dual version, D37).

---

## 4. Validation

- `mountproto` literal-wire unit tests for the two new commands and the 26-field STATE (mirror the
  existing `csv_test.go` / `parse_test.go` pattern).
- Handshake incompatibility: a v6 firmware is rejected (`INCOMPATIBLE_PROTOCOL`) and reported.
- Gateway host regression (`go build`/`vet`/`test`/`test -race`).

---

## 5. Authorization status

- **Authorized now:** this proposal only.
- **Not authorized:** implementation, gateway production code, learning/phase/activation/adaptation,
  or any build/test/Git execution by the assistant.
- **Next:** owner approval, then implementation as the next checkpoint.
