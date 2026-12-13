# PROTO01 — EAF focuser wire protocol: technical specification

**Status:** implemented in the firmware, flashing scripts and host test suite.
The `mount_panel` gateway migration (detection, transport, wire contract,
functional translation, error mapping) is specified here and tracked separately;
it is not yet applied.

**Repositories in scope:** `~/Dev/eaf_firmware` (this repo), `~/Dev/mount_panel`
(gateway, EAF consumer), `~/Dev/mount_firmware` (reference PROTO01).

**Common rules.** Framing, grammar, handshake shape, request identity and
idempotency, line size, parser, precision, session lifecycle and the common
result codes `0–4` are normative in
**`~/Dev/mount_firmware/docs/PROTO01_COMMON.md`** and are not repeated here.
This document defines only the EAF-specific contract: the command catalog,
enums, domain result codes, domain semantics, flashing and tests.

Retained and closed: wire protocol version **`3`**, **`device_type=1`** meaning
ACCESSORY, **`device_id="eaf"`**, a **decimal uint32 `boot_id`**, and command ids
**`0/1/2/10/17/18/21/22`**.

---

## 1. Scope and governance

Read `CLAUDE.md` in all three repositories. Owner decisions and approved
contracts take precedence over implementation and tests. Report conflicts
before implementing. The firmware source is the authoritative source for device
capabilities, limits and current behavior; this document derives the wire
catalog from the actual EAF handlers (`main/proto/`) and the actual gateway
consumers (`mount_panel/internal/eaf*`, `internal/alpaca_eaf`).

Migration goal: **one communication protocol (positional CSV over USB CDC-ACM)
with device-specific command catalogs** for MOUNT, EAF, FAN and AMB. EAF
migrates from length-prefixed JSON to CSV.

Out of scope and **preserved unchanged**: the focuser motion/ramp/limits
contracts (`main/motors/`, `main/tmc/`), the Alpaca REST and web JSON
interfaces, and the FAN/AMB accessory JSON protocols.

---

## 2. Common rules reference

The following are defined in `PROTO01_COMMON.md` and are EAF-normative:

- Unified message grammar (§1) — request/response shape, `cmd`/`id`/`result`.
- Handshake (§2) — command `0`, field order, equality-only `proto` comparison,
  failed/malformed-handshake authorization revocation (incl. timeout-abandoned
  HANDSHAKE) with cache preservation.
- Device identity (§3) — `device_type` (`0` MOUNT, `1` ACCESSORY), identity
  bounds, `boot_id` lifetime.
- Request identity and idempotency (§4) — eight-entry cache, lookup/collision
  precedence (collision before range validation, exact typed-arg equality),
  rejected-action caching, handshake-authorization-before-replay, no auto-retry.
- Maximum line size (§5) — `PROTO_MAX_LINE = 512`, checked transmission.
- Parser (§6) — framing, numeric/boolean/empty-field grammar, percent-encoding,
  strict UTF-8, control bytes, incomplete-line timeout, error correlation.
- Numeric precision (§7).
- Session lifecycle and recovery (§8) — DTR teardown, reconnect, `boot_id`
  restart detection, stale responses, teardown during an in-flight handler,
  gateway invalidation.
- Gateway transport (§9) — one in-flight request, `cmd`+`id` correlation, distinct
  transport errors, checked short writes, valid-session connectivity.
- Common result codes (§10) — `0 OK`, `1 INVALID_REQUEST`, `2 HANDSHAKE_REQUIRED`,
  `3 INCOMPATIBLE_PROTOCOL`, `4 INTERNAL`.
- Global allocation registry (§11) and common conformance tests (§12).

**EAF-specific deltas (kept here):** handshake field values (§3), the idempotency
cache *scope* (§8), the device result codes and enums (§6, §7), numeric widths
(§5 field types), and the temperature float field (`temp_c`, EAF's only float).

---

## 3. Handshake (EAF values)

Command `0`, shape per `PROTO01_COMMON.md` §2.

| Field | EAF value |
|---|---|
| `proto` | `3` |
| `device_type` | `1` (accessory) |
| `device_id` | `eaf` |
| `firmware_version` | build value, currently `"0.1.0"` (not a protocol constant) |
| `boot_id` | decimal uint32 (was 8-hex string — `proto_session.c` `proto_boot_id_str`) |

`proto` (`3`) is the fixed wire-protocol version; `firmware_version` is a
**build value** — the current `"0.1.0"` is a hard-coded literal in
`proto_capabilities.c` and should become a named build macro (as the mount's
`MOUNT_FIRMWARE_VERSION`).

The gateway announces Alpaca `Connected` only after `result=0`, `proto==3`,
`device_type==1`, `device_id=="eaf"`. Authorization revocation on failed or
identifiable malformed handshakes, with the cache preserved until teardown, is
per `PROTO01_COMMON.md` §2.

```
0,1,2\n            →  0,1,0,3,1,eaf,0.1.0,383890973\n
0,1,1\n            →  0,1,3,2\n
```

---

## 4. Automatic device detection with mixed framing

The gateway probes CDC ports with each device's own framing; a device speaks one
framing only (no dual-protocol firmware).

- **Port enumeration** — `proto.CandidatePorts()` (`internal/proto/detect.go`,
  `usbmodem`/`ttyacm`/`ttyusb`/`com*`).
- **Atomic claiming** — `proto.ClaimPort(name)` + global `proto.DetectMu`, so
  mount/EAF/fan/amb detectors never race (`internal/eafproto/detect.go`,
  `internal/mountproto/detect.go`).
- **Per-device probe** — mount → CSV HANDSHAKE (`device_type=0`); eaf → CSV
  HANDSHAKE (`device_type=1 && device_id=="eaf"`); fan/amb → JSON `capabilities`
  (`device_type=="accessories" && device_id`).

**Incorrect probes have no side effect:** a CSV device rejects a malformed line
without routing it to a handler (`proto_dispatch_malformed` correlates only), and
a JSON device drops a frame with a non-plausible length and resynchronizes —
neither executes a command. EAF detection is a CSV handshake, **not** the current
JSON `capabilities` probe (`internal/eafproto/detect.go:47` checks the string
`"accessories"`; it must change to `device_type==1 && device_id=="eaf"`).

---

## 5. Command catalog

Arity is the number of fields after `cmd,id` (request) or after `cmd,id,result`
(success response).

| # | Command | Request args | Success args | Cache | Notes |
|---|---|---|---|---|---|
| 0 | HANDSHAKE | 1 (`client_proto`) | 5 | no | §3 |
| 1 | CAPABILITIES | 0 | 8 | no | §5.1 |
| 2 | STATE | 0 | 12 | no | §5.2 |
| 10 | STOP | 0 | 0 | yes | §5.4 |
| 17 | RESET | 0 | 0 | yes | §5.6 |
| 18 | MOVE | 2 (`delta_steps`,`expected_counter`) | 0 | yes | §5.3 |
| 21 | ENABLE | 1 (`enabled`) | 0 | yes | §5.5 |
| 22 | BOOTLOADER | 0 | 0 | yes | §5.7 |

Common ids reused: `0/1/2` (skeleton), `10 STOP` (mount's `scope` dropped — a
single axis), `17 RESET` (identical), `18 MOVE` (mount's `(axis,degrees,speed)`
becomes `(delta_steps,expected_counter)`). `21 ENABLE`, `22 BOOTLOADER` are
EAF-specific.

**Unsupported commands are defined by the EAF catalog (`device_id=eaf`), not by
`device_type`:** any id outside `{0,1,2,10,17,18,21,22}` — including the mount's
`3–9`, `11–16`, `19`, `20` — answers `INVALID_REQUEST` (1).

### 5.1 `1 CAPABILITIES` (read)

Request: `1,<id>` — Response: `1,<id>,0,` then:

`<name>,<flags>,<microsteps>,<max_speed_hz>,<reference_position>,<max_travel_steps>,<min_counter>,<max_counter>`

| Field | Type | Meaning |
|---|---|---|
| `name` | text | `EAF` |
| `flags` | uint bitfield | §7.3 |
| `microsteps` | uint | `MICROSTEPS` (16) |
| `max_speed_hz` | uint | `MOTORS_MAX_SPEED_HZ` (1000) |
| `reference_position` | int64 | `MOTORS_REFERENCE_POSITION` (100000) |
| `max_travel_steps` | uint | `MOTORS_MAX_TRAVEL_STEPS` (100000) |
| `min_counter` | int64 | `motors_min_position()` (0) |
| `max_counter` | int64 | `motors_max_position()` (200000) |

All four limit fields are authoritative and reported directly (no derivation).
Identity is in the handshake.

### 5.2 `2 STATE` (read)

Request: `2,<id>` — Response: `2,<id>,0,` then:

`<boot_id>,<state>,<counter_steps>,<counter_valid>,<enabled>,<power>,<driver_ok>,<fault>,<op_status>,<temp_valid>,<temp_c>,<sensor_fault>`

| Field | Type | Meaning |
|---|---|---|
| `boot_id` | uint32 decimal | restart detection |
| `state` | enum §7.2 | focuser operational state |
| `counter_steps` | int64 | absolute STEP counter (exact) |
| `counter_valid` | 0/1 | position reference valid |
| `enabled` | 0/1 | enable intent (EN pin state) |
| `power` | 0/1 | external 12 V present |
| `driver_ok` | 0/1 | TMC2209 initialised |
| `fault` | enum §7.2 | `0` none, `1` recoverable, `2` latched |
| `op_status` | enum §7.2 | last operation lifecycle |
| `temp_valid` | 0/1 | a valid (CRC-checked) temperature is cached |
| `temp_c` | float (2 decimals) | temperature in °C; `0.00` placeholder when `temp_valid=0` |
| `sensor_fault` | 0/1 | sensor repeatedly failed (drives the blue LED beacon) |

The temperature is its own coherent snapshot (`ds18b20_get_state`), read
independently of the motor state: `temp_valid` is authoritative over `temp_c`
(the `0.00` placeholder is never a measurement), and `sensor_fault` is a
persistent thermal fault that does **not** alter `state`, `fault` or the motor's
movement capabilities.

`fault` is a **three-value code**, not a boolean, preserving the recoverable-vs-
latched distinction without increasing arity:

- `0` — no fault.
- `1` — **recoverable** fault (external power loss / TMC silent). Cleared by
  power return + TMC re-init (`motors_update_power`).
- `2` — **latched** hardware fault (`motors_has_hardware_fault()` — TMC init/
  re-init/transmit/settle failure). Cleared only by reboot.

**Latched (`2`) takes precedence over recoverable (`1`):** if
`motors_has_hardware_fault()` is set, report `2` regardless of a concurrent power
loss.

The handler computes it from `motors_has_hardware_fault()`,
`motors_status_is_error()` and `tmc2209_is_initialized()` — no new firmware API.

**Snapshot consistency:** the handler reads `motors_current_state()` (position,
status, `counter_valid` under one spinlock), `tmc2209_is_initialized()`, and
`proto_operation_get()` (under `s_op_lock`) in one request. Each read is
individually atomic (no torn values); the three are not under one lock, so a
transition between reads can leave a momentarily stale combination. This is
strictly more consistent than the current two-request `Status()`
(`internal/eaf/status.go:39-62`).

`config_rev` and `uptime_ms` are **not** carried: EAF has no config writes, and
the gateway reads neither field (they appear only in the dropped mock `config`
and never-called `heartbeat`).

### 5.3 `18 MOVE` (write, relative)

Request: `18,<id>,<delta_steps>,<expected_counter>`

- `delta_steps` — signed int64, `|delta_steps| ≤ 4294967295` (the motion task
  counts a single move in uint32 steps). `0` is accepted (no motion).
- `expected_counter` — int64, **required** (the JSON protocol treated it as
  optional; the gateway always sends it — `internal/eafproto/action.go:25-35`).

Response: `18,<id>,0` (bare success; read the position from STATE).

**Integer safety.** `delta_steps` parses as int64 (int64 overflow → `INVALID_REQUEST`).
`INT64_MIN` is a *valid* int64 (not a parse error) and, since its magnitude
exceeds `UINT32_MAX`, maps to `OUT_OF_RANGE` (18). `|delta_steps| > 4294967295`
→ `OUT_OF_RANGE` (18). The destination `counter_steps + delta_steps` is in
`[-4294967295, 4294969295]`, well inside int64.

**Exact validation precedence** (`proto_action.c handle_move` +
`motors_move_enqueue`):

1. arity `2`, else `INVALID_REQUEST` (1)
2. `delta_steps` parses as int64, else `INVALID_REQUEST` (1)
3. `expected_counter` parses as int64, else `INVALID_REQUEST` (1)
4. `|delta_steps| > 4294967295`, else `OUT_OF_RANGE` (18)
5. motors in error state → `ERROR_STATE` (13)
6. motors busy → `BUSY` (20)
7. `expected_counter != current counter` → `COUNTER_CHANGED` (31)
8. `delta_steps == 0` → `OK` (no motion)
9. focuser disabled → `DISABLED` (30)
10. destination outside `[min_counter, max_counter]` → `OUT_OF_RANGE` (18)
11. `OK`

Cache admission (identical replay / same-command-different-args collision, per
`PROTO01_COMMON.md` §4) runs after steps 1–3 and before step 4: a cached id
re-sent with different — even out-of-range — arguments answers `INVALID_REQUEST`
(1), never `OUT_OF_RANGE`.

### 5.4 `10 STOP`

Request: `10,<id>` — Response: `10,<id>,0`.

Stops all motion and settles to READY (or stays DISABLED). Stop on an idle axis
is a no-op success. On failure (`ERROR` or failed-to-settle within 5.5 s, which
latches a hardware fault) → `ERROR_STATE` (13). The JSON `"INTERNAL"` string for
these cases becomes `ERROR_STATE` (13), matching the mount's "Stop failed"
mapping; `INTERNAL` (4) is reserved for reboot/bootloader timer failures.

### 5.5 `21 ENABLE`

Request: `21,<id>,<enabled>` (`enabled` ∈ {0,1}) — Response: `21,<id>,0`.

`motors_set_enabled` semantics (`main/motors/motors_enable.c`): `enabled=0`
settles in-flight motion, releases EN (no torque), DISABLED, `counter_valid=false`;
`enabled=1` drives EN low, DISABLED→READY, re-declares
`counter_steps = MOTORS_REFERENCE_POSITION`, `counter_valid=true`. Idempotent by
value.

**`result=0` means the intent was accepted** (the flag and EN pin were set) — it
is **not** a guarantee that the driver is physically enabled or that a fault was
recovered.

`enabled` is a **strict boolean** — exactly the single character `0` or `1` (per
`PROTO01_COMMON.md` §6.2); `00`, `01` and any other token answer
`INVALID_REQUEST` (1). When the motor control path cannot accept the intent at
all (control mutex unavailable), ENABLE answers `ERROR_STATE` (13) instead of a
false `OK`.

- In ERROR: `enabled=1` sets the flag but leaves `state=error`; `enabled=0`
  releases torque but leaves `state=error` (`motors_transition_disable` applies
  only from READY).
- **`enabled=0` when the internal STOP fails** (does not settle within 5.5 s):
  `motors_stop()` latches a hardware fault, so the axis ends in `state=error`
  with `fault=2` (latched) — **not** DISABLED — yet EN is still released and the
  command still returns `0` (intent accepted; the fault is reported via STATE).
- **Recoverable vs latched:** ENABLE never recovers either — only power return
  recovers `fault=1` (recoverable), and only reboot clears `fault=2` (latched).
  The authoritative state is read back from STATE.

### 5.6 `17 RESET`

Request: `17,<id>` — Response: `17,<id>,0` (reboot ~200 ms later).

### 5.7 `22 BOOTLOADER`

Request: `22,<id>` — Response: `22,<id>,0` (USB disconnect, then ROM download
device ~200 ms later).

**Timer-failure semantics.** RESET/BOOTLOADER answer success only once the timer
is armed; a create/start failure answers `INTERNAL` (4). Defect F6: `handle_restart`
does not check `esp_timer_start_once` (unlike `handle_bootloader`).

### 5.8 Consolidation and removals

Consolidated into STATE and **dropped** (none consumed by gateway, web, or
flashing/diagnostic code): `state/buttons`, `state/operation`, mock `config`,
`control/device/session_open` + `heartbeat`, `config_rev`, `uptime_ms`, and the
placeholder/debug telemetry (`source`, `op_id`, `speed_steps_s`,
`enabled_command`, `driver.*` detail, `error`, `last_error`, `reset_reason`,
`faults[]`, `focuser_busy`, and the move-response `op_id`/`status`/`is_moving`/
`counter_steps`).

**Preserved:** relative motion, exact int64 counters, `expected_counter`
protection, enable/disable semantics, position-reference re-declaration, soft
limits, operation lifecycle (`op_status`), and fault reporting (`fault` (0/1/2),
`driver_ok`, `power`).

### 5.9 Exact wire examples

**Each line is an independent scenario** — a standalone request and its response,
not a sequential session transcript. (A `busy`, `disabled` and `error` MOVE with
the same id cannot all occur in one session; they are separate cases.)

```
# HANDSHAKE compatible:        0,1,2\n            →  0,1,0,3,1,eaf,0.1.0,383890973\n
# HANDSHAKE incompatible:      0,1,1\n            →  0,1,3,2\n
# CAPABILITIES:                1,2\n              →  1,2,0,EAF,575,16,1000,100000,100000,0,200000\n
# STATE (ready @ reference):   2,3\n              →  2,3,0,383890973,0,100000,1,1,1,1,0,0,1,20.50,0\n
# MOVE:                        18,4,-320,100000\n →  18,4,0\n
# MOVE COUNTER_CHANGED:        18,4,-320,99999\n  →  18,4,31\n
# MOVE delta out of range:     18,4,5000000000,100000\n → 18,4,18\n
# MOVE INT64_MIN delta:        18,4,-9223372036854775808,100000\n → 18,4,18\n
# MOVE limit (at max):         18,4,10,200000\n   →  18,4,18\n
# MOVE busy:                   18,4,10,100000\n   →  18,4,20\n
# MOVE disabled:               18,4,10,100000\n   →  18,4,30\n
# MOVE error:                  18,4,10,100000\n   →  18,4,13\n
# STOP:                        10,5\n             →  10,5,0\n
# STOP in error:               10,5\n             →  10,5,13\n
# ENABLE disable:              21,6,0\n           →  21,6,0\n
# ENABLE enable:               21,7,1\n           →  21,7,0\n
# RESET:                       17,8\n             →  17,8,0\n
# RESET timer failure:         17,8\n             →  17,8,4\n
# BOOTLOADER:                  22,9\n             →  22,9,0\n
# BOOTLOADER timer failure:    22,9\n             →  22,9,4\n
# before handshake:            2,1\n              →  2,1,2\n
# unknown command:             99,1\n             →  99,1,1\n
```

`flags=575` reflects the approved `local_buttons=true` and the added
`temperature_sensor=true` (§7.3).

---

## 6. Result codes

Common codes `0–4` are defined in `PROTO01_COMMON.md` §10. EAF device codes:

| Code | Name | Meaning |
|---|---|---|
| 13 | ERROR_STATE | focuser in **error state** — recoverable (power loss) or latched (driver fault); also "stop did not settle" |
| 18 | OUT_OF_RANGE | `delta_steps` magnitude > 4294967295, or destination outside `[min_counter, max_counter]` |
| 20 | BUSY | focuser busy with another move |
| 30 | DISABLED | move requested while the focuser is disabled |
| 31 | COUNTER_CHANGED | `expected_counter` ≠ current counter |

`ERROR_STATE` (13) covers **recoverable** errors (power loss) as well as latched
ones; the wire does not distinguish them in the result code — the distinction is
in the STATE `fault` field (§5.2). `INTERNAL` (4) is common, used for
reboot/bootloader timer failures.

Allocation: `0–4` common (`PROTO01_COMMON.md` §10); `5–9` and `24–29` unassigned;
`10–23` the mount's domain codes (mount spec §8), of which EAF reuses `13`, `18`,
`20`; `30–31` EAF-specific.

**Alpaca mappings** (gateway, `internal/alpaca_eaf/*`; error numbers
`internal/alpaca_mount/server/constants.go`):

| Wire result | Move/Halt | Read | Session |
|---|---|---|---|
| 0 | success | success | — |
| 1 INVALID_REQUEST | 1025 | 1027 | — |
| 2 HANDSHAKE_REQUIRED | — | — | invalidate + re-handshake |
| 3 INCOMPATIBLE_PROTOCOL | — | — | refuse connect |
| 4 INTERNAL | 1025 | 1027 | — |
| 13 ERROR_STATE | 1025 | 1027 | — |
| 18 OUT_OF_RANGE | 1025 | — | — |
| 20 BUSY | 1025 | — | — |
| 30 DISABLED | 1025 | — | — |
| 31 COUNTER_CHANGED | retry ≤ 3, then 1025 | — | — |

`counter_valid=false` (no reference) is a gateway-level check → `ErrNoReference`
→ Alpaca `1035 ErrInvalidOperation` (`internal/alpaca_eaf/methods.go:22-24`,
`internal/eaf/position.go:73-75`).

---

## 7. Enumerations

Wire-stable, independent of internal C enum numbering.

### 7.1 device_type
`0` mount; `1` accessory. FAN/AMB would also be `1`, distinguished by
`device_id`.

### 7.2 state, op_status, fault

`state`: `0` ready, `1` busy, `2` disabled, `3` error.

`op_status`: `0` idle, `1` running, `2` completed, `3` cancelled, `4` failed.

`fault`: `0` none, `1` recoverable (power), `2` latched (driver fault).

### 7.3 CAPABILITIES `flags` bitfield (LSB first)

| Bit | Capability | Value |
|---|---|---|
| 0 | relative_move | 1 |
| 1 | signed_counter | 1 |
| 2 | stop | 1 |
| 3 | enable | 1 |
| 4 | local_buttons | **1** (approved) |
| 5 | tmc_uart | 1 |
| 6 | encoder | 0 |
| 7 | home_sensor | 0 |
| 8 | temp_comp | 0 |
| 9 | temperature_sensor | 1 |

Value = `575` (was `63` before `temperature_sensor`).

---

## 8. Idempotency cache scope (EAF)

The cache mechanism and precedence are in `PROTO01_COMMON.md` §4. The EAF
**cache scope** is the five write commands: `10 STOP`, `17 RESET`, `18 MOVE`,
`21 ENABLE`, `22 BOOTLOADER`. Reads (`0`, `1`, `2`) are uncached but still
subject to the global cross-command collision check, and to the
handshake-authorization gate (a cached non-handshake command replayed before a
valid session answers `HANDSHAKE_REQUIRED`, never the cached result).

---

## 9. Domain semantics

### 9.1 F8 — `expected_counter` atomicity (implemented)

**Race.** No synchronizer excludes a full READY→DISABLED→READY or
READY→ERROR→READY cycle between the handler's snapshot read and the reservation;
a full cycle resets `position` to `MOTORS_REFERENCE_POSITION` and defeats the
check. A single intermediate transition is safe (the reserve rejects), but event
cadence is **not** a concurrency guarantee.

**Correction.** Compare `expected_counter` atomically with the motion
reservation using the existing `motors_state_lock`: a motors-level reserve reads
`position` and transitions READY→QUEUED in one critical section, returning a new
`MOTOR_ERR_COUNTER_CHANGED` when `expected_counter != position` (alongside the
existing DISABLED/BUSY/HARDWARE_ERROR outcomes). The proto handler calls this
instead of its separate snapshot check, and the reserved `position` is used to
compute the **absolute target** stored in the command (no relative
recalculation at execution). No new task, queue or lock; the existing spinlock is
reused.

### 9.2 F7 — reserve/queue-put generation race (implemented)

**Race.** `motors_move_enqueue` is not atomic against a concurrent
STOP/disable/power-loss between `motors_transition_reserve` and
`motors_queue_put`: `motors_queue_put` re-stamps `cmd->generation =
motors_stop_generation` (`main/motors/motors_command_queue.c`), so a STOP that
increments the generation (and whose `motors_queue_clear` runs before the put)
does not invalidate the just-reserved move.

**Correction.** Capture the STOP generation **atomically at motion
reservation**, not at queue insertion: stamp `cmd->generation` inside the same
`motors_state_lock` critical section as the READY→QUEUED transition, and remove
the re-stamp from `motors_queue_put`. All generation accesses go through
`motors_generation_get`/`motors_generation_bump` (under `motors_state_lock`).
The reservation release and the QUEUED→MOVING transition are both
generation-guarded (`motors_transition_release`, `motors_transition_moving`), so
a stale command never overwrites ERROR/DISABLED or a newer reservation and a
skipped stale command emits no STEP pulses. The motion task and the host test
share one processing path (`motors_motion_process`).

Synchronization model: the reference epoch is captured **at reservation** and
carried in the command; the **reservation generation** (`reservation_generation`)
is stored in the motor state so a settle/release verifies it is releasing the
reservation it means to. ERROR admission and the disable transition each bump
the generation atomically; a STOP atomically admits a transient **STOPPING**
state (blocking MOVE admission) before clearing the queue, waits for the motion
task to settle, then publishes READY — so READY never publishes an incomplete
counter and a MOVE cannot be admitted mid-cancellation. The complete control
operations (STOP, ENABLE, DISABLE, power recovery) are serialized by a **control
mutex** (not the state spinlock, because the disable/stop path blocks on the
settle wait); recovery waits for the motion task to settle before re-enabling the
driver or re-declaring the reference, and checks the latched hardware fault
atomically under the state lock. The relative destination is guarded against
int64 overflow (`|delta| ≤ UINT32_MAX`); the STOP error checks read the status
under `motors_state_lock` (`motors_status_get`); and the shared flags
(`s_enabled`, `s_hardware_fault`, `s_power_ok`) are read/written under
`motors_state_lock` (the getters take the lock; the latched fault is established
atomically with the generation bump and ERROR admission in
`motors_enter_hardware_fault`); `s_power_fault` is owned by `motors_update_power`
under the control mutex (plus boot-time init), not the state lock.

### 9.3 Deterministic regression tests (implemented)

`test/host/` compiles the production motors C with mocked FreeRTOS/ESP-IDF/RMT/
TMC and drives the motion task synchronously through the same production
processing path (`motors_motion_process`). Build-time hooks inject the
concurrent events deterministically. Run with `make -f test/host/Makefile run`.

Covered scenarios: expected-counter rejection (F8), zero-delta no-op, a valid
move, the F7 STOP race (a stale command emits no STEP pulses), disable and power
loss between reservation and enqueue, a cancellation between dequeue and the
QUEUED→MOVING transition, a stale command processed while a newer reservation
exists, an enqueue failure after cancellation with a newer reservation, disable,
reference re-declaration on enable, power loss/recovery, ERROR-vs-COUNTER_CHANGED
precedence, cancellation during motion, INT64_MIN/INT64_MAX overflow rejection,
the disable-race admission (QUEUED→DISABLED), reference corruption during a
pending RMT transmission (power loss + recover does not corrupt the reference),
a MOVE rejected/blocked during driver disable, soft-limit rejection, and failed
queue insertion. The hooks are compiled out of production (guarded by
`MOTORS_TEST_HOOK`); no new runtime task, queue or synchronization primitive.

### 9.4 STOP / ENABLE in ERROR, power-loss, failed stop

- **STOP in ERROR** — `motors_stop` returns `MOTOR_ERR_HARDWARE_ERROR`, axis stays
  in ERROR → `ERROR_STATE` (13).
- **STOP failed to settle** (5.5 s) — latches a hardware fault, axis → ERROR →
  `ERROR_STATE` (13).
- **STOP on power loss** — power loss already forced ERROR; STOP behaves as above.
- **ENABLE in ERROR / power loss** — toggles the flag and EN pin but never
  transitions out of ERROR; only power return recovers. ENABLE still returns `0`
  (intent accepted).
- **Recoverable power vs latched fault** — distinguished by STATE `fault`
  (`1` vs `2`), not by the result code.

---

## 10. Gateway migration (functional contract)

### 10.1 Position and IsMoving

- **Position always represents the last firmware-reported `counter_steps`.** No
  optimistic assignment of the commanded destination on MOVE acceptance; the
  cache is refreshed from STATE. (Remove `position = resp.TargetCounter` at
  `internal/eaf/focuser.go:34-42`.)
- **IsMoving** is a live STATE read (`state == 1`), never derived from the cache
  (`internal/eaf/position.go:91-101`).

### 10.2 Concurrency and COUNTER_CHANGED retry

`MoveBy`'s read-modify-write (`StateFocuser` → `FocuserMove`) is currently
unsynchronized (`internal/eaf/focuser.go:21-50`); serialize it so two concurrent
`MoveTo`/`MoveBy` cannot interleave their counter reads.

Retries after `COUNTER_CHANGED` (≤ 3, fresh id each attempt) preserve caller
intent:

- **`MoveBy(delta)`** — preserve the requested **relative displacement**; re-read
  `counter_steps` each attempt, send `MOVE(delta, counter_steps)`.
- **`MoveTo(position)`** — preserve the requested **absolute destination**;
  recompute `delta = position − counter_steps` from a fresh STATE read each
  attempt.

**Defect (gateway):** `MoveTo` computes `delta` once from the cached `Position()`
and `MoveBy` retries that stale `delta`, so the absolute destination is not
preserved across `COUNTER_CHANGED` (`internal/eaf/position.go:69-88`). The
absolute-destination loop above fixes it.

### 10.3 Limits and Alpaca MaxIncrement

Approved: align `MaxIncrement` with the firmware's actual travel range and remove
the artificial per-move cap.

- `MaxStep` = `max_counter` (200000).
- `MaxIncrement` = `max_counter − min_counter` (200000) — the firmware accepts a
  single move to any position within `[min_counter, max_counter]`, so the
  maximum single-move increment is the full soft-limit range. (`MOTORS_MAX_TRAVEL_STEPS`
  is a reference-relative bound used only to define those limits, not a per-move
  cap.)
- **Remove** the gateway's `|delta| > maxIncrement` check
  (`internal/eaf/position.go:84-86`) and replace the `[0, maxStep]` check with
  `position ∈ [min_counter, max_counter]` read from CAPABILITIES. The firmware's
  soft limits remain authoritative and unchanged; the gateway's MoveTo check
  becomes a fast-fail mirror of them, not a new restriction.

### 10.4 Session, detection, error mapping

Per §3, §4, §6 and `PROTO01_COMMON.md` §8: CSV handshake on connect/reconnect,
`boot_id` restart detection, `device_type==1 && device_id=="eaf"` detection, and
the §6 Alpaca error mapping. FAN/AMB stay on JSON.

---

## 11. Button-less flashing

Preserved; the command is now CSV. `make flash`: build → `0,1,2\n` (HANDSHAKE,
used only to authorize the session so BOOTLOADER can be sent; the response's
`device_type`/`device_id`/`firmware_version` are **not** validated — flashing is
independent of device identity) → `22,2\n` (BOOTLOADER) → expect `22,2,0\n` →
wait for the ESP32-S3 ROM handshake (esptool `read-mac`,
`--no-reset --no-stub --connect-attempts 1`, used purely as a ROM-communication
check). A missing `22,2,0` is accepted only if the ROM responds; an explicit
rejection (a nonzero result, including `result=3`) aborts.
`make flash-download` / `make enter-flash` are unchanged.

**JSON→CSV bootstrap.** The first CSV firmware must be flashed with
`make flash-download` (BOOT/RESET; the JSON firmware cannot answer the CSV
BOOTLOADER). Subsequent flashes use the CSV BOOTLOADER. No legacy EAF JSON
framing remains in the scripts.

**Script/test changes (not implemented here).** `scripts/flash.py` /
`enter_download.py` replace the JSON `send_bootloader` with the CSV sequence;
`scripts/test_flash.py` **converts** `test_command_ack_and_rejection` to CSV and
its flow tests (build-failure, lost-ACK, rejection, ROM-failure, download,
enter-only) must pass against CSV.

**Timer/transmission failures.** A timer create/start failure answers `INTERNAL`
(4) (`handle_restart` must also check `esp_timer_start_once` — F6). If the
success response is lost, the reboot still proceeds; treat a missing ACK as an
ambiguous outcome and re-verify (re-handshake for RESET, ROM handshake for
BOOTLOADER), never auto-retry.

---

## 12. Validation plan

The EAF repo has no host or CDC suite today (`test/` holds only a Makefile). Add
both, following the mount's `test/README.md`.

**Firmware host suite (`test/host`)** — exercise the real dispatch and handlers:

- Every command, success and rejection, with the **§5.9 literal vectors**
  asserted byte-for-byte against strings derived from this spec (never the
  production encoder).
- Wrong field count, empty/extra fields, unknown command (mount ids and `23+`),
  unknown/out-of-range enum, out-of-range boolean.
- Overflow (int64/u32), **INT64_MIN** (valid int64, `OUT_OF_RANGE`), embedded
  NUL, malformed/unknown percent-escape, over-long and non-UTF-8 text, control
  bytes, **24-vs-25-byte numeric bound**, **decoded-text bound**.
- CR/CRLF, truncated line, line > `PROTO_MAX_LINE`, fragmented reads, several
  lines per read, recovery after an invalid line, **incomplete-line timeout
  discard-to-LF (no response, no correlation)**.
- Correlation by id; unrecoverable id (`0,0,1`); handshake mismatch; reconnect;
  firmware reset; stale response; `HANDSHAKE_REQUIRED` before handshake;
  **malformed-handshake invalidation with the cache surviving**; **unauthorized
  cache replay → `HANDSHAKE_REQUIRED`**.
- Cache: identical replay (including a cached **rejection**), cross-command
  collision, same-command different-args collision, id `0` bypass, cache survives
  a failed handshake, cleared on teardown.
- **No side effects on rejection:** a rejected MOVE leaves counter and status
  unchanged.
- **Dedicated RESET/BOOTLOADER** — success returns `0` and arms the reboot timer;
  timer create/start failure returns `INTERNAL` (4); a lost success response is an
  ambiguous outcome (no auto-retry). RESET reboots and BOOTLOADER re-enumerates,
  so these are exercised with a mocked timer/ROM path in the host suite and
  excluded from the ordinary CDC loop.
- **TX failure** — a partial/refused send desyncs and requires reconnect.
- Numeric precision round-trips (int64 min/max, the `4294967295` delta boundary).

**Firmware CDC suite (`test/proto`)** — real-hardware functional equivalence:
relative move + `expected_counter` (COUNTER_CHANGED, LIMIT, DISABLED, BUSY),
STOP, enable/disable + reference re-declaration, power-loss/fault reporting
(recoverable vs latched `fault`), RESET (excluded — reboots), BOOTLOADER
excluded. **Cross-framing probe:** a JSON probe to the CSV EAF has no side effect.

**Gateway unit suite (`internal/*_test.go`)** — reuse `fakePort`/`scriptedPort`,
the `go.bug.st/serial.Port` interface, no mocking framework:

- **Transport (`internal/proto`)** — CSV framing (a `Read` is not a boundary,
  several lines per read, exact `PROTO_MAX_LINE`, over-long/malformed lines,
  resync to LF); short write is a transport failure; timeout/context/disconnect
  are distinct errors, never a fabricated response; duplicate/stale responses
  dropped; correlation keyed on both `cmd` and `id`.
- **Wire contract (`internal/eafproto`)** — table-driven literal vectors for all
  eight commands; exact arity, field order, types, ranges, enums, result codes
  (0 and every §6 code), truncated/malformed responses.
- **Session lifecycle** — handshake success; `INCOMPATIBLE_PROTOCOL` (+ reported
  `proto`); wrong `device_type`/`device_id`; command before handshake; disconnect;
  reconnect; restart via `boot_id`; stale response discarded; motion never
  auto-retried after an ambiguous timeout.
- **Functional translation** — limits from CAPABILITIES, `MaxIncrement` = full
  soft-limit range, `IsMoving` from `state`, `COUNTER_CHANGED` retry with fresh
  ids and MoveTo absolute-destination preservation, MoveTo/MoveBy serialization,
  Position tracking `counter_steps` (no optimistic assignment), the §6 Alpaca
  error mapping.
- **Accessory regression** — FAN/AMB keep JSON and pass unchanged; the CSV and
  JSON paths do not interfere.

**Regression and build.** `go test ./...`, `go test -race ./...`, and the full
gateway build pass; `test/alpaca` (build tag `integration`) stays separate.
MOUNT, FAN and AMB remain unaffected. No coverage targets; record exact results.

---

## 13. Consolidation of common rules

**Done:** `~/Dev/mount_firmware/docs/PROTO01_COMMON.md` is the single normative
source of the common rules; this document and the mount's
`PROTO01_SPECIFICATION.md` reference it and carry only device-specific content.
No new repository or shared library. The extraction preserves approved MOUNT
contracts and reports two deltas for owner sign-off (already applied in the
common document): `INTERNAL=4` as a common code, and the decoded-text
`o + 1 >= cap` off-by-one correction.

---

## 14. Audit

### Verified existing behaviour (source references)

- Motion: int64 STEP counter, reference 100000 re-declared at boot and every
  disable→enable, soft limits ±100000 (range 0..200000), trapezoidal RMT ramp
  (200→1000 Hz, accel 2000 Hz/s²) — `main/config/config.h`,
  `main/motors/motors_transition.c`, `main/motors/motors_motion_task.c`.
- Move enforcement is **soft-limit only** (destination ∈ [min,max]) —
  `main/motors/motors_move.c`.
- Recoverable power error vs latched driver fault —
  `main/motors/motors_power.c` (`s_power_fault`, `motors_mark_power_fault`),
  `main/motors/motors_error.c` (`motors_has_hardware_fault`).
- `motors_current_state()` snapshot under one spinlock —
  `main/motors/motors_current_state.c`.
- Idempotency ring + handshake gate + cache semantics —
  `main/proto/proto_session.c`, `main/proto/proto_dispatch.c`,
  `main/proto/proto_line.c`, `main/proto/proto_csv.c`.
- Gateway: hard-coded limits, MoveTo stale-delta, MoveBy RMW + retry, IsMoving
  live read, detection, id-only correlation — `internal/eaf/position.go`,
  `internal/eaf/focuser.go`, `internal/eafproto/detect.go`,
  `internal/proto/client.go`.

### Confirmed defects

- **F1 (EAF)** — `local_buttons=false` despite a wired, handled button
  (`proto_capabilities.c:28` vs `buttons.c`). Approved: `local_buttons=true`.
- **F2 (EAF)** — README/CLAUDE.md say button GPIO 8; `config.h` says GPIO 4.
  Doc-only.
- **F3 (gateway)** — hard-coded `maxStep`/`maxIncrement` (`position.go:9-12`);
  fixed by §10.3.
- **F4 (gateway)** — optimistic Position assignment (`focuser.go:40`); fixed by
  §10.1.
- **F5 (gateway)** — MoveTo stale `delta` across COUNTER_CHANGED
  (`position.go:80-87`); fixed by §10.2.
- **F6 (EAF)** — `handle_restart` does not check `esp_timer_start_once`
  (`proto_action.c:183-199` vs `:203-223`).
- **F7 (EAF, motor layer)** — reserve/queue-put generation race; **fixed** in
  §9.2 (generation captured atomically at reservation, `motors_transition_release`
  guards the release).
- **F8 (EAF, motor layer)** — `expected_counter` full-cycle race; **fixed** in
  §9.1 (expected counter compared atomically with the reservation).
- **F9 (mount)** — decoded-text `o + 1 >= cap` off-by-one (corrected in the
  common doc).
- **F10 (gateway)** — `AccessoryCaps.Focuser.Halt` tagged `json:"halt"` (firmware
  sends `stop`); struct lacks `enable` (`internal/eafproto/capabilities.go`).
  Harmless (unused).

### Owner decisions applied (this spec)

`INTERNAL=4` common; STOP→ERROR maps to `13`; `local_buttons=true` and
`temperature_sensor=true` (`flags=575`);
range errors → `18`; removed unused legacy fields; decimal `boot_id`; MaxIncrement
aligned with the firmware travel range (gateway 100000 cap removed, soft limits
preserved); MoveTo absolute-destination + Position reporting corrected; STATE
`fault` is a three-value code (`0/1/2`) preserving recoverable-vs-latched.

### Remaining decisions

1. **F7/F8 corrections** — implemented (§9.1/§9.2) with deterministic host tests
   (§9.3, `test/host/`); committed in the current firmware baseline.
2. **Fault code consumers** — the gateway maps `fault` (`1` recoverable /
   `2` latched) to `Status.Health`; latched (`2`) takes precedence. Gateway-only,
   part of the separate `mount_panel` migration.
3. **`firmware_version` macro** — introduced as `EAF_FIRMWARE_VERSION`
   (`main/proto/proto_internal.h`), mirroring the mount's `MOUNT_FIRMWARE_VERSION`.

---

## 15. Acceptance

Build the EAF firmware (CSV), add and run the host and CDC suites; build and test
`mount_panel` (unit + `-race` + build) including the accessory regression;
exercise a real Go client against CDC (compatible/incompatible handshake,
reset/reconnect, malformed/fragmented/oversized lines, stale responses, same-id
collisions, unknown outcomes after timeout, `COUNTER_CHANGED` retry with
MoveTo/MoveBy intent, int64/u64/INT64_MIN boundaries, reference re-declaration on
enable). Preserve the button-less flash workflow end to end, including the
JSON→CSV first-flash bootstrap. Record exact results and commands per repository;
report any contract change; do not change tolerances or product rules to pass
tests. No commit or flash without owner authorization.
