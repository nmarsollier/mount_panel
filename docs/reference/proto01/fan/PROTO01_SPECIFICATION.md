# PROTO01 — Fan wire protocol: technical specification

**Status:** consolidated specification with owner-approved decisions. **Not
authorized to modify code, tests, other repositories, commit or flash.**
Implementation is a separate, later step.

**Repositories:** `~/Dev/fan_firmware` (firmware, this repository) and
`~/Dev/mount_panel` (Go gateway). The reference contract is
[`~/Dev/mount_firmware/docs/PROTO01_SPECIFICATION.md`](../../mount_firmware/docs/PROTO01_SPECIFICATION.md)
("the MOUNT PROTO01 spec"). This document reuses its framing, grammar, version,
handshake, correlation, session, idempotency, validation, percent-encoding, line
limits and recovery rules, and defines only the **fan-specific** catalog,
identity, enums and precision on top of it. Rules identical to MOUNT are
summarized with a cross-reference, not restated.

---

## 1. Scope and governance

Replace the fan's internal JSON protocol with the same restricted, positional CSV
over USB CDC-ACM that the mount already uses. Preserve the fan's **functional
contract**: the three modes (`off`/`auto`/`manual`), the manual speed range
(`1..100`), the relay power, the theoretical RPM estimate, the DS18B20 mirror
temperature with its absent-sensor fault, the deferred `reset`, and the deferred
`bootloader` (single-USB flashing) — and nothing else. No new features. The
firmware remains the authority over capabilities and limits.

The external Alpaca/UI interfaces and the EAF/AMB accessory firmwares are
untouched. The flashing workflow (`make flash`, `scripts/flash.py`) is a
first-class consumer and must migrate in lockstep (§13, §14).

The fan has **no** thermal control loop, fan-regulation policy, or persistent
configuration beyond `config_rev`; nothing here modifies them. The fan's AUTO
duty behavior, the `fan_set_speed` clamping and the LED states are **not** changed
by this migration; the AUTO PWM/user-speed discrepancy is documented as an
out-of-scope functional incident (§3.2, §16 D5).

Read `CLAUDE.md` (both repositories), `README.md`, `BOARD.md`,
`main/proto/README.md` and the MOUNT PROTO01 spec before implementing. Owner
decisions (§16) and approved contracts take precedence over implementation and
tests.

---

## 2. Verified repository state (branches and commits)

Audited on 2026-12-04:

- **`mount_firmware`** — branch `main`; latest commit `3cef132` ("MA05 |
  Normalización de velocidades MoveAxis"). The PROTO01 CSV implementation is an
  **uncommitted working-tree change**: `main/proto/proto_csv.{c,h}` and
  `proto_line.{c,h}` are new; `proto_json.c` is deleted; `proto_frame`, `proto_session`,
  `proto_dispatch`, `proto_state`, `proto_capabilities`, `proto_config`,
  `proto_action`, `proto_control`, `proto_query`, `proto_internal.h`, `proto.h`
  and `main/proto/README.md` are modified (16 files, +1750/−1013 lines per
  `git diff --stat`). This is the **reference implementation** for the fan.
- **`mount_panel`** — branch `unificacion`; latest commit `c3bf4c3` ("fixces").
  There is **no CSV code** in the gateway: `internal/proto` frames
  `[u32 LE length][JSON]` (`frame.go`), `internal/mountproto` and
  `internal/eafproto` are JSON clients (`client.go` uses `encoding/json`;
  `internal/mount/reset.go` sends a JSON `ActionRequest{Action:"reset"}`). The
  gateway is still **pre-PROTO01 for both mount and accessories**. Its JSON
  correlation core also carries the defects MOUNT's PROTO01 spec §14 fixes
  (E159/E160/E161), so the fan reuses the **corrected** CSV transport, not the
  current JSON core unchanged (§11.2, §16 D8).

---

## 3. Current behavior (audited — code evidence)

### 3.1 Identity

- `device_id="fan"`, `device_type="accessories"`, `name` = `DEVICE_NAME` `"FAN"`,
  `firmware_version="0.1.0"`, `proto=2` (`main/proto/proto_internal.h:13`). The
  accessory contract uses `device_type="accessories"` (string) + `device_id` to
  tell `fan`/`eaf`/`amb` apart (`eafproto/detect.go:68`). `boot_id` is a random
  `u32` (`proto_session.c:proto_session_init` → `esp_random()`), emitted as an
  8-hex string (`"%08lx"`).
- `config_rev` is a `u32` persisted in NVS (`"proto"/"cfg_rev"`), loaded at boot,
  **never bumped** (no config write exists in the fan) → currently `0`.

### 3.2 Fan domain (`main/fan/fan.c`)

- `FanMode`: `FAN_MODE_OFF=0`, `FAN_MODE_AUTO=1`, `FAN_MODE_MANUAL=2`; boot
  default `AUTO`.
- `fan_set_mode`, `fan_set_speed` (clamps to `1..100`), `fan_get_mode`,
  `fan_get_manual_speed` (`1..100`, default `100`), `fan_get_effective_speed`
  (`0..100`), `fan_get_power` (relay on ⇔ mode ≠ OFF), `fan_get_rpm` (theoretical
  `0..2200`), `fan_get_intensity_pct` = `speed_to_pwm_pct(s_effective_speed)`.

**AUTO discrepancy (out of scope, D5).** `fan_auto_speed()` (`fan.c:117`) returns
`FAN_MAX_PWM_PCT` (100) or `FAN_MIN_PWM_PCT` (20), stored in `s_effective_speed`
and then fed back through `speed_to_pwm_pct`, which interprets its argument as a
*user speed* (`1..100`). Consequence: in AUTO the effective speed is reported as
`20`/`100` (PWM percent) whereas in MANUAL it is the user speed (`1..100`), and in
OFF it is `0`; AUTO-low actually produces ≈35 % duty. This migration reports the
value **verbatim** and changes nothing.

### 3.3 Mirror temperature (`main/ds18b20/`)

- `ds18b20_is_present()` — the DS18B20 answered the boot reset
  (`ds18b20_init.c`); drives the LED green beacon (`led_update.c`).
- `ds18b20_reading_valid()` — a CRC-checked, non-power-on (≠ 85.0 °C) reading is
  cached (`ds18b20_read.c:read_scratchpad`, `:ds18b20_update`).
- `ds18b20_get_temperature_c()` — `float` °C, computed as `raw / 16.0f` for a
  signed 12-bit `raw` (`read_scratchpad`), reported `%.2f`.

`is_present` (hardware detected) and `reading_valid` (valid cached reading) are
**two distinct conditions** and stay distinct on the wire (§6.2). The current JSON
`state/environment` maps `!reading_valid()` to `error="SENSOR_ABSENT"` and
`mirror_c=null` — a missing/faulted sensor is **never** reported as `0.0`.

### 3.4 Current protocol families (`main/proto/`)

| Family | Command | Behavior | Evidence |
|---|---|---|---|
| `capabilities` | — | unified header + fan caps | `proto_capabilities.c` |
| `state` | `device` | `health:"ok"`, `fan_mode`, `reset_reason`, `faults:[]` | `proto_state.c:state_device` |
| `state` | `fan` | `mode`, `power`, `speed`, `manual_speed`, `rpm` | `proto_state.c:state_fan` |
| `state` | `environment` | `error` (`SENSOR_ABSENT`/null), `mirror_c` (float/null), other fields null | `proto_state.c:state_environment` |
| `state` | `buttons` | `fan_mode_pressed`, `local_focus_active:false`, `led_state:"ready"`, `last_input_change_ms:0` | `proto_state.c:state_buttons` |
| `config` | `get` | mock `config_rev`, `saved_rev`, `config:{pwm_freq_hz:25000}` | `proto_config.c` |
| `config` | `set` | `NOT_SUPPORTED` | `proto_config.c` |
| `control` | `fan/mode` | `value` `off`/`auto`/`manual` → `fan_set_mode` | `proto_control.c:handle_fan_mode` |
| `control` | `fan/speed` | `value` `1..100` → `OUT_OF_RANGE` outside; else `fan_set_speed` | `proto_control.c:handle_fan_speed` |
| `control` | `device/session_open` | mock (`session`, `boot_id`, `lease_ms:3000`) | `proto_control.c:handle_session_open` |
| `control` | `device/heartbeat` | `uptime_ms`, `lease_remaining_ms:3000` | `proto_control.c:handle_heartbeat` |
| `action` | `device/restart` | deferred `esp_restart()` (~200 ms) | `proto_action.c:handle_restart` |
| `action` | `device/bootloader` | deferred ROM download | `proto_action.c:handle_bootloader` |

String error codes today: `INVALID_ARGUMENT`, `OUT_OF_RANGE`, `INTERNAL`,
`NOT_SUPPORTED`.

### 3.5 Consumers (verified against `mount_panel`)

Consumed (preserved):

- `state/fan` → `eafproto.FanState` (`mode/power/speed/manual_speed/rpm`), read by
  `internal/fan/control.go`, exposed as Alpaca Switch channels
  (`internal/alpaca_fan/switch.go`).
- `state/environment` → `EnvironmentState.MirrorC`, read by
  `internal/fan/mirror.go` (`MirrorTemperature`).
- `state/device` → `DeviceState` (`health`, `reset_reason`, `faults`, …), read by
  `internal/fan/status.go` (`st.Health`, `st.Power`) and the shared
  `internal/eaf`/`internal/amb` models.
- `control/fan/mode`, `control/fan/speed` → `eafproto.FanSetMode`/`FanSetSpeed`.
- `action/device/bootloader` → `scripts/flash.py:send_bootloader`.

Not consumed by the gateway (verified by grep over `mount_panel/internal`):
`state/buttons` (no `StateButtons`), `control/device/session_open` and `heartbeat`
(no such methods), `config/get`/`config/set` (no `ConfigGet`/`ConfigSet`),
`action/device/restart` (no fan `restart`; `internal/mount/reset.go` is the
*mount's* reset). These are removed per D3 (§6.6, §6.2), with the constant
`health`/`faults`/`power` reconstructed in the gateway per F14 (§16 D3/D4).

`reset_reason` is part of the shared `DeviceState` and is **kept** (§7.3).

---

## 4. Unified message grammar (inherited from MOUNT §3)

Every message is one LF-terminated line of comma-separated fields. There is **no
success boolean**; `result` is the only status field.

```
<cmd>,<id>[,<field>...]\n          request
<cmd>,<id>,<result>[,<field>...]\n  response
```

- `cmd` — numeric command id (§6). `id` — `u32` (0 disables idempotency; the
  gateway assigns `1..n`). `result` — `0` success, else a stable numeric error
  (§9). Success fields follow in fixed order; on failure there are usually none.
- Every command has an exact, fixed request and response arity (§6).
- Framing, parser, numeric grammar, percent-encoding, line-size cap and recovery
  are **exactly** MOUNT PROTO01 §9–§12 (LF/CRLF, embedded-NUL and bad-CR
  rejection, incremental assembly, 1 s stuck-line abandon, `PROTO_MAX_LINE = 512`,
  `PROTO_CSV_MAX_NUM = 24`, integer/float grammar, the four percent escapes, the
  uncorrelated sentinel `0,0,1`). Verified against MOUNT's final implementation:
  a failed, malformed or id-colliding HANDSHAKE **revokes** authorization
  (`proto_dispatch.c`, `proto_handle_handshake` → `proto_session_invalidate`); a
  partial line idle past the 1 s window is **abandoned** and its continuation is
  never interpreted as a new command (`proto_frame.c` → `proto_line_abandon`). Not
  restated further here.

---

## 5. Handshake (inherited from MOUNT §4)

Command `0`, mandatory before any other command and repeated after every
connection, reconnection or detected reset.

```
0,<id>,<client_proto>\n
```

Compatible (`result=0`):

```
0,<id>,0,<proto>,<device_type>,<device_id>,<firmware_version>,<boot_id>\n
```

Incompatible (`result=3`):

```
0,<id>,3,<proto>\n
```

FAN field values:

| Field | Type | FAN value |
|---|---|---|
| `proto` | uint | `2` (CSV protocol version 2 — §5.1) |
| `device_type` | uint (§7.1) | `1` = accessories (shared; **not** fan-specific) |
| `device_id` | text (≤16, percent-encoded) | `fan` |
| `firmware_version` | text (≤32) | `0.1.0` |
| `boot_id` | u32 decimal | per-boot random |

`boot_id` is decimal here (inherited from MOUNT §4 "uint32 decimal"), a
representation change from the current JSON 8-hex string but the same identity
semantics. `device_type` stays a fleet-wide enum: `0` mount, `1` accessories; the
**`device_id`** is what distinguishes `fan` from `eaf`/`amb` — the same
discriminator the JSON accessory protocol already uses (D1).

**Revocation.** A malformed handshake (wrong arity or unparseable `client_proto`),
an incompatible handshake (version mismatch), or a handshake whose id collides
with a cached action id all **revoke** any prior authorization
(`proto_session_invalidate`) — a subsequent non-handshake command then answers
`HANDSHAKE_REQUIRED` (2). This matches MOUNT exactly.

### 5.1 Historical note: two different "proto=2"

The current JSON fan protocol already reports `proto=2`
(`main/proto/proto_internal.h:13`), as does the CSV PROTO01 (`proto_csv.h`,
`PROTO_VERSION 2`). These are the **same number but different wire formats**: JSON
accessory revision 2 (length-prefixed JSON) vs. CSV protocol version 2
(LF-terminated lines). MOUNT's decision "CSV protocol version 2 (the JSON revision
is 1)" does **not** apply to the fan — the fan's JSON was already at 2.

Consequence: the `proto=2` value alone cannot distinguish a JSON fan from a CSV
fan, so the flashing transition cannot key on the version number (§14.2). This is a
historical fact, documented here, not a code change.

Example (compatible, id 1, proto 2):

```
0,1,2\n   →   0,1,0,2,1,fan,0.1.0,383890973\n
```

Example (incompatible):

```
0,1,1\n   →   0,1,3,2\n
```

---

## 6. Command catalog

Command ids `0`–`3` and `17` are common with MOUNT; `4`, `5`, `7` are fan-specific.
**Only `0 HANDSHAKE` and `17 RESET` share the complete structure with MOUNT**;
`1 CAPABILITIES`, `2 STATE` and `3 CONFIG_GET` reuse the id and the read-only shape
but carry fan-specific fields (different arity). Command ids are scoped **per
device** (D2): the gateway routes by `device_type`/`device_id` from the handshake,
so the fan's `4`/`5`/`7` never collide with the mount's `4`/`5`/`7`. Id `6` is
unassigned.

| # | Command | Scope | Kind | Request args | Success args | § |
|---|---|---|---|---|---|---|
| 0 | HANDSHAKE | common | — | 1 (`client_proto`) | 5 | 5 |
| 1 | CAPABILITIES | common id | read | 0 | 6 | 6.1 |
| 2 | STATE | common id | read | 0 | 12 | 6.2 |
| 3 | CONFIG_GET | common id | read | 0 | 1 (`config_rev`) | 6.3 |
| 4 | MODE | fan | write | 1 (`mode`) | 0 | 6.4 |
| 5 | SPEED | fan | write | 1 (`speed`) | 0 | 6.5 |
| 6 | *(unassigned)* | — | — | — | — | 6.6 |
| 7 | BOOTLOADER | fan | action | 0 | 0 | 6.7 |
| 17 | RESET | common | action | 0 | 0 | 6.8 |

On failure every command responds `<cmd>,<id>,<result>` with no success fields
(except HANDSHAKE, which adds `proto` on `result=3`).

### 6.1 `1 CAPABILITIES` (read)

Request: `1,<id>`

Response (success): `1,<id>,0,` then, in order:

`<name>,<speed_min>,<speed_max>,<rpm_min>,<rpm_max>,<flags>`

- `name` — text (`FAN`), ≤16 bytes.
- `speed_min`, `speed_max` — uint (`FAN_SPEED_MIN`=1, `FAN_SPEED_MAX`=100). The
  authoritative manual-speed range; the gateway advertises the Alpaca Speed
  channel from these, not a hardcoded range.
- `rpm_min`, `rpm_max` — uint (`FAN_RPM_MIN`=450, `FAN_RPM_MAX`=2200). The
  **running** RPM range of the Noctua NF-A8 PWM. The `STATE` `rpm` telemetry is
  `0` when the fan is off — a valid "off" value, distinct from the running minimum
  (§6.2). The Alpaca RPM telemetry range is `0..rpm_max`, derived from these
  capabilities (D6): current maximum 2200; the RPM remains a theoretical estimate.
- `flags` — bitfield, LSB first: bit 0 `rpm` (RPM reported — theoretical until the
  tachometer is wired), bit 1 `mirror_sensor` (the board profile declares a
  DS18B20, `fan_profile.hardware.has_temperature_sensor` — D15/D18), bit 2
  `reset`, bit 3 `bootloader`.

Identity is in the handshake (§5), not repeated here. The former JSON `fan.mode`
string list and `sensors.mirror` string are **removed**: the mode enum is §7.2 and
the mirror sensor is a fixed flag (the gateway does not consume either list).

### 6.2 `2 STATE` (read)

Request: `2,<id>`

Response (success): `2,<id>,0,` then, in order (fixed arity 12, always all fields):

`<boot_id>,<mode>,<power>,<speed>,<manual_speed>,<rpm>,<mirror_valid>,<mirror_c>,<sensor_present>,<reset_reason>,<config_rev>,<uptime_ms>`

While the fan's last hardware apply failed and is pending recovery, STATE answers
`2,<id>,13` (`ERROR_STATE`) with the standard 3-field error shape — a pending
failure is never reported as a confirmed snapshot (A26).  The success arity
(12 fields) is unchanged; the failure is the ordinary `<cmd>,<id>,<result>` error.

- `boot_id` — decimal u32 (restart detection, as in MOUNT STATE).
- `mode` — §7.2. `power` — `0`/`1` (relay on ⇔ mode ≠ OFF).
- `speed` — uint, the effective **user speed** `0..100` (0 in OFF; user speed `100`/`1`
  in AUTO — D9; the user speed in MANUAL).  User-speed units are consistent across
  the whole controller; the single user→PWM transformation is internal.
- `manual_speed` — uint `1..100`, the remembered manual speed (default
  `FAN_DEFAULT_MANUAL_SPEED` = 60 until the host sets one — D14).
- `rpm` — uint, `fan_get_rpm()` (theoretical, `0` off / `450..2200` running). A
  computed estimate, always present; `0` means "fan off", **not** "unavailable".
- `mirror_valid` — `0`/`1`, `ds18b20_reading_valid()` (a valid reading is cached).
- `mirror_c` — float, 2 decimals, `ds18b20_get_temperature_c()` **when**
  `mirror_valid=1`; the fixed placeholder `0.00` **when** `mirror_valid=0`. The
  field is **always present** (fixed arity). See §6.2.1 for the value/validity
  rules.
- `sensor_present` — `0`/`1`, `ds18b20_is_present()` (the **current** detection
  state: a sensor present at boot or detected later — D10).  Distinct from
  `mirror_valid` (a sensor can be present but with no valid reading yet — first
  conversion in progress — or lose a reading mid-run).  A never-detected sensor is
  a valid configuration (D15), not a fault.
- `reset_reason` — §7.3.
- `config_rev` — uint (always `0` today; reserved for future `config/set`).
- `uptime_ms` — uint64 (`esp_timer_get_time()/1000`, formerly `heartbeat`).

`health` and `faults` (currently constant `"ok"` and `[]`) are **removed** from the
wire per D3; the gateway reconstructs those constants to preserve the external
`Status`/`DeviceState` shape — it must **not** derive a new health policy from
`sensor_present` (F14, §16 D3).

#### 6.2.1 `mirror_c` value and validity (F16, F24)

| `sensor_present` | `mirror_valid` | `mirror_c` | meaning |
|---|---|---|---|
| 0 | 0 | placeholder `0.00` | sensor absent (no hardware) |
| 1 | 0 | placeholder `0.00` | sensor present but no valid reading yet / read failed |
| 1 | 1 | measured value | valid reading (which **may legitimately be `0.00`**) |

- Precision: 2 decimals (matches the current `%.2f`); the 12-bit conversion
  resolves 0.0625 °C.
- **The firmware does not validate the DS18B20 operating range.** The `-55.0..+125.0`
  °C figure is the datasheet operating range, **not** a driver-enforced bound. The
  driver's only special case is rejecting the power-on default `85.0 °C`
  (`ds18b20_read.c:read_scratchpad`). The wire value is `raw / 16.0` where
  `raw = (int16_t)((sp[1] << 8) | lsb)` — the full `int16_t`, with the high byte
  taken **unmasked** — so the mathematical serialized range is
  `-2048.00..2047.94` (8 bytes worst case), not clamped to the operating range.
  No functional change is introduced here; this is the existing behavior,
  documented.
- **The value alone never indicates availability**: the gateway must key on
  `mirror_valid`, never on whether `mirror_c` is zero. `mirror_valid=1, mirror_c=0.00`
  is a valid 0 °C reading; `mirror_valid=0, mirror_c=0.00` is a placeholder.
- Gateway translation: `mirror_valid=0` → `fan.MirrorTemperature()` returns
  `ErrUnavailable` (`internal/fan/mirror.go`); the Alpaca Switch channel surfaces it
  as `ErrNotConnected` = error number **1027** (`internal/alpaca_fan/switch.go`,
  `server/constants.go`). This is the current behavior, preserved — not "1024", as
  an outdated comment in `mirror.go` claims (the code is authoritative).

### 6.3 `3 CONFIG_GET` (read)

Request: `3,<id>`

Response (success): `3,<id>,0,<config_rev>`

The fan has no persistent configuration (the current `config/get` is a mock and
`config/set` is `NOT_SUPPORTED`). CONFIG_GET is kept to preserve the common id and
the persisted `config_rev` change-detection mechanism for when `config/set` lands.
The mock `saved_rev` (duplicate of `config_rev`) and `pwm_freq_hz` (a hardware
constant, `FAN_PWM_FREQ_HZ`) are dropped — no gateway consumer.

### 6.4 `4 MODE` (write)

Request: `4,<id>,<mode>` (`mode` §7.2)

Response: `4,<id>,0`; `4,<id>,1` (non-enum `mode`); `4,<id>,2` before handshake.

Applies `fan_set_mode(mode)`. Idempotent by nature; **not** recorded in the action
idempotency ring, matching MOUNT's control writes. Returns no data; the gateway
re-reads STATE. No automatic retry after an ambiguous outcome (F15).

### 6.5 `5 SPEED` (write)

Request: `5,<id>,<speed>` (`speed` uint `1..100`)

Response: `5,<id>,0`; `5,<id>,18` (`OUT_OF_RANGE`) when `speed < 1 || speed > 100`.

Applies `fan_set_speed(speed)` (immediate in MANUAL, remembered otherwise). Matches
the current JSON range check exactly. No idempotency ring (naturally idempotent).
No automatic retry after an ambiguous outcome (F15).

### 6.6 `6` — unassigned

Id `6` (formerly RESTART) is **unassigned** and must not be assigned (do not reuse
retired ids, MOUNT PROTO-002). The reboot action moved to `17 RESET` (D7). An
unknown command id answers `INVALID_REQUEST` (1).

### 6.7 `7 BOOTLOADER` (action, fan)

Request: `7,<id>` — Response: `7,<id>,0` (then deferred ROM download:
`usb_cdc_prepare_download()` + `RTC_CNTL_FORCE_DOWNLOAD_BOOT` + restart).
Rejections: `7,<id>,13` (scheduling failure), `7,<id>,20` (a deferred action is
already pending), `7,<id>,1` (collision), `7,<id>,2` (before handshake).

Recorded in the action idempotency ring and the pending-action state (§8, §14.3).

### 6.8 `17 RESET` (action, common)

Request: `17,<id>` — Response: `17,<id>,0` (then a deferred `esp_restart()` ~200 ms
later). Rejections: `17,<id>,13` (scheduling failure), `17,<id>,20` (pending),
`17,<id>,1` (collision), `17,<id>,2` (before handshake).

Same id and request/response shape as MOUNT's `17 RESET`. Recorded in the ring and
the pending-action state (§8, §14.3).

### 6.9 Exact examples

```
# HANDSHAKE (compatible):   0,1,2\n         →  0,1,0,2,1,fan,0.1.0,383890973\n
# HANDSHAKE (incompatible): 0,1,1\n         →  0,1,3,2\n
# CAPABILITIES:             1,2\n           →  1,2,0,FAN,1,100,450,2200,15\n
# STATE (auto, sensor ok):  2,2\n           →  2,2,0,383890973,1,1,100,100,2200,1,22.50,1,0,0,0\n
# STATE (sensor absent):    2,3\n           →  2,3,0,383890973,1,1,100,100,2200,0,0.00,0,0,0,0\n
# CONFIG_GET:               3,4\n           →  3,4,0,0\n
# MODE (manual):            4,5,2\n         →  4,5,0\n
# SPEED (ok):               5,6,80\n        →  5,6,0\n
# SPEED (out of range):     5,7,0\n         →  5,7,18\n
# BOOTLOADER:               7,8\n           →  7,8,0\n
# RESET:                    17,9\n          →  17,9,0\n
```

(`flags` `15` = bits 0,1,2,3: `rpm`, `mirror_sensor`, `reset`, `bootloader`. In the
sensor-absent STATE, `mirror_c` is the fixed placeholder `0.00` with
`mirror_valid=0` and `sensor_present=0`.)

---

## 7. Stable numeric enumerations (fan-specific)

Wire-stable, independent of internal C enum numbering; the fan's `FanMode` happens
to match today but the mapping must still be explicit (as in MOUNT
`proto_internal.h`).

### 7.1 device_type (fleet-wide)
`0` mount, `1` accessories. (Shared enum; `1` is **not** fan-specific — `device_id`
distinguishes the accessory, D1.)

### 7.2 fan mode
`0` off, `1` auto, `2` manual.

### 7.3 reset_reason
Seven wire values (`0`–`6`), matching the current mapping
(`proto_state.c:reset_reason_str`):

| Wire | Name | `esp_reset_reason()` source |
|---|---|---|
| 0 | power_on | `ESP_RST_POWERON` |
| 1 | software | `ESP_RST_SW` |
| 2 | panic | `ESP_RST_PANIC` |
| 3 | brownout | `ESP_RST_BROWNOUT` |
| 4 | watchdog | `ESP_RST_WDT`, `ESP_RST_INT_WDT`, `ESP_RST_TASK_WDT` |
| 5 | usb | `ESP_RST_USB` |
| 6 | unknown | everything else (`ESP_RST_UNKNOWN`, `ESP_RST_EXT`, `ESP_RST_DEEPSLEEP`, `ESP_RST_SDIO`, `ESP_RST_JTAG`, `ESP_RST_EFUSE`, `ESP_RST_PWR_GLITCH`, `ESP_RST_CPU_LOCKUP`) |

Every `esp_reset_reason()` value has a defined wire representation (six named
values plus the `unknown` catch-all); the current firmware already collapses the
unlisted reasons to `unknown`, and this mapping preserves that exactly (D4).

---

## 8. Request identity and idempotency (inherited from MOUNT §7, verified)

Two distinct mechanisms, exactly as MOUNT implements them:

1. **Collision check — every command.** `proto_dispatch.c` checks
   `proto_id_collides(id, cmd)` for **all** commands after the handshake gate and
   before routing (`proto_dispatch.c:115`). A cached id reused under a different
   command → `INVALID_REQUEST`, even for reads and control writes.
2. **Idempotency ring — action commands only.** The `{id, cmd, args, result}` ring
   (`proto_session.c`) is consulted and recorded only by the action handlers
   (`proto_action.c:proto_action_admit/finish`). The control writes (TRACKING,
   MOVE_AXIS in MOUNT; MODE, SPEED here) and reads do **not** record into the ring.

For the fan:

- `RESET`, `BOOTLOADER`: recorded; a retried `(id, cmd, args)` **replays** the
  recorded result (no re-execution); a reused id with different cmd/args →
  `INVALID_REQUEST` with no side effect. A **new** (unrecorded) deferred action
  while one is pending → `BUSY` (20) (§14.3).
- **Caching/replay semantics (F22).** Execution results are recorded and replayed:
  success `0` and scheduling-failure `13` are both recorded (a retry replays them;
  the client must use a fresh id to actually retry). Pre-execution admission
  rejections are **not** recorded: `BUSY` (20) and the arity/range/enum checks
  answer directly and are never cached — by the time the pending action completes,
  a BUSY'd id is a fresh request.
- `MODE`, `SPEED`, reads, `CONFIG_GET`: not recorded, but still subject to the
  dispatch-level collision check against ids already recorded by an action.
- The ring is **cleared on teardown and reboot** (`proto_session_reset`, wired to
  the DTR-disconnect callback in `proto_init.c`), not on an arbitrary repeated
  handshake. The **pending-action state has a different lifecycle** (§14.3).
- Id `0` disables idempotency.
- **No automatic retry** of any command with an ambiguous outcome (timeout,
  reconnect, reboot) — including MODE and SPEED: the write may have been applied.
  Re-handshake and query STATE (a changed `boot_id` proves a restart). No
  exactly-once guarantee beyond the ring and session lifetime (F15).

The fan's current `{id, ok, error}` ring (`proto_session.c`) is replaced by MOUNT's
`{id, cmd, args, result}` ring plus the pending-action state (§14.3).

---

## 9. Result codes (reused from MOUNT §8, verified)

One authoritative catalog; `0` = success. No fan-specific code is needed; the
current JSON string codes map onto existing MOUNT codes:

| Code | Name | Used by FAN for |
|---|---|---|
| 0 | OK | success |
| 1 | INVALID_REQUEST | malformed line, wrong arity, non-numeric field, unknown command, non-enum `mode`, embedded NUL, malformed escape, cached-id collision |
| 2 | HANDSHAKE_REQUIRED | non-handshake command before a successful handshake |
| 3 | INCOMPATIBLE_PROTOCOL | handshake version mismatch |
| 13 | ERROR_STATE | internal failure — `esp_timer_create`/`esp_timer_start_once` failure in RESET/BOOTLOADER; a pending fan hardware apply failure reported by STATE (§6.2, A26) |
| 18 | OUT_OF_RANGE | `speed` outside `1..100` |
| 20 | BUSY | a new deferred action while one is pending (§14.3) |

**Result 13 verification.** In MOUNT, `13 ERROR_STATE` is documented as "mount in
unrecoverable error", but the single mapping function
(`proto_csv.c:proto_mount_result_code`) also classifies internal failures to `13`:
a `NULL` message, `"Mount in error state"`, `"Failed to set system time"` and
`"Stop failed"` all return `PROTO_RESULT_ERROR_STATE`. Reusing `13` for the fan's
scheduling failure is consistent with MOUNT's own usage; no new code is introduced.

**Result 20 verification.** MOUNT §8: `20 BUSY — mount busy with another
operation`. Reused for "a deferred action is already pending" (F11), the fan's only
busy condition.

Mapping of the current strings (for the record): `INVALID_ARGUMENT` → 1 (or 18 for
range), `OUT_OF_RANGE` → 18, `INTERNAL` → 13, `NOT_SUPPORTED` → 1 (unknown
command/op). `SENSOR_ABSENT` is **not** a result code — it is a STATE condition
(`sensor_present`/`mirror_valid`), never a command rejection.

The uncorrelated sentinel `0,0,1` and the unrecoverable-`cmd`/`id` rules are
inherited unchanged (MOUNT §8, §12).

---

## 10. Maximum line size (recalculated)

`PROTO_MAX_LINE = 512` bytes payload (excluding LF, optional CR, terminating NUL),
inherited from MOUNT §9; the fan's current `PROTO_MAX_FRAME = 2048` length-prefix
buffer is replaced by a `512 + 3` static buffer. The same cap applies both ways;
`snprintf` truncation refuses to send, never emits a partial line.

Worst-case component widths (payload bytes, no LF):

| Component | Max bytes |
|---|---|
| `cmd` | 1 (`0..5`, `7`) / 2 (`17`) |
| `id`, `boot_id`, `config_rev`, `client_proto` (u32) | 10 each |
| `proto`, `device_type`, `result`, enums, booleans | 1 each |
| `speed`, `manual_speed`, `speed_max` (u32 ≤ 100) | 3 |
| `speed_min` (1) | 1 |
| `rpm`, `rpm_min`, `rpm_max` (≤ 2200) | 4 each |
| `mirror_c` (`int16_t` / 16, `-2048.00`..`2047.94`) | 8 |
| `uptime_ms` (u64) | 20 |
| `name` (`FAN`; bounded 16, 48 if fully percent-encoded) | 3 (≤48) |
| `device_id` (`fan`; bounded 16) | 3 (≤48) |
| `firmware_version` (`0.1.0`; bounded 32) | 5 (≤96) |

Requests (payload):

| Request | bytes |
|---|---|
| HANDSHAKE `0,<id:10>,<client_proto:10>` | 23 |
| MODE `4,<id:10>,<mode:1>` | 14 |
| SPEED `5,<id:10>,<speed:3>` | 16 |
| RESET `17,<id:10>` | 13 |
| CAPABILITIES / STATE / CONFIG_GET `n,<id:10>` | 12 |
| BOOTLOADER `7,<id:10>` | 12 |

Responses (payload):

| Response | bytes |
|---|---|
| STATE (12 fields, `mirror_c` 8) | 89 |
| HANDSHAKE (bounded: identity at the percent-encoded bounds) | 175 |
| CAPABILITIES (typical `FAN` name; 49 at the 16-byte bound) | 36 |
| CONFIG_GET `3,<id:10>,0,<config_rev:10>` | 25 |

HANDSHAKE bounded derivation: `0,<id:10>,0,<proto:1>,<device_type:1>,
<device_id:≤48>,<firmware_version:≤96>,<boot_id:10>` = 175 bytes. The current
identity (`fan` / `0.1.0`) yields 39 bytes.

All messages are far under half of `PROTO_MAX_LINE`; the tests in §12 exercise the
exact maxima and the bounded text fields.

---

## 11. Reusable components (DRY)

### 11.1 Firmware (C) — direct reuse from `mount_firmware`

| Component | Reuse | Notes |
|---|---|---|
| `main/proto/proto_csv.{c,h}` | **copy as-is** | Pure (no ESP-IDF, no mount deps): field split, u32/u64/i64/i32/f32 parsers, percent-decode + UTF-8, bounded `proto_csv_writer_t`. Already host-tested (`test/proto_unit/test_proto.c`). |
| `main/proto/proto_line.{c,h}` | **copy as-is** | Pure LF/CRLF/NUL/oversize framing + `abandon`. Already host-tested. |
| `main/proto/proto_frame.c` | copy, adapt constants | `PROTO_RX_STUCK_US` feed/abandon/reset/send-line/send-result/send-writer shape; the fan's current `proto_frame.c` (length-prefix JSON) is replaced. |
| `main/proto/proto_session.c` | copy, upgrade ring | `boot_id`, `config_rev` (NVS), handshake gate, `{id,cmd,args,result}` ring replace the fan's `{id,ok,error}` ring; add the pending-action state (§14.3). |
| `main/proto/proto_dispatch.c` | copy, swap command table | cmd/id recovery, handshake gate + revocation, id-collision check (all commands), `0,0,1` sentinel, per-command route — the fan registers its 8 commands. |
| `main/proto/proto_internal.h` | copy, swap enums | Wire-id mappings and result constants; the fan adds §7.1/7.2/7.3 mappings and `DEVICE_TYPE_ACCESSORIES`. |
| Handlers (`proto_state.c`, etc.) | pattern only | Fan-specific fields; follow the mount handler shape (exact arity → parse → range → apply → send). |

`main/usb_cdc/*` is **unchanged** except possibly a minimal ordering/timing
correction for the deferred-action ACK (§14.3). `proto_init.c` rewires `proto_rx`
to the CSV line parser (identical to `mount_firmware/main/proto/proto_init.c`). The
RX-task stack (16 KiB, sized for the ~2 KiB JSON buffers) can shrink later but is
not required to.

### 11.2 Gateway (Go) — shared, write-once, corrected (D8, F17)

- The CSV transport path is implemented and validated **first in the MOUNT
  migration** (D8), then reused by the fan. It is a port of the firmware
  `proto_line` framing rules over the existing `internal/proto` `Client` **with its
  defects fixed**, not the current JSON correlation core unchanged. The defects to
  fix are MOUNT PROTO01 §14's E159 (blocking `ch <- body` on a buffered-1 channel),
  E160 (`failAll` fabricates a device response) and E161 (`RoundTrip` ignores a
  short `Write`) — plus CSV-line framing (a `Read` is never a message boundary,
  several lines per read, the `PROTO_MAX_LINE` boundary, over-long rejection, resync
  to LF) and correlation keyed on **both** `cmd` and `id`.
- The fan gets a typed CSV client (mirroring `internal/mountproto`'s typed
  request/response pattern, but reading positional CSV fields, not
  `encoding/json`). Package placement is an implementation detail; the CSV
  transport must not be duplicated.
- **Not reusable as-is**: `internal/mountproto` and `internal/eafproto` are JSON
  (verified §2). `internal/eafproto` remains for EAF/AMB. The fan model
  (`internal/fan`) switches from `eafproto.Client` to the CSV client; the Alpaca
  Switch surface (`internal/alpaca_fan`) is preserved, and the constant
  `health`/`faults`/`power` fields are reconstructed in `internal/fan` (F14).
- Test fixtures are reusable patterns: `fakePort` (`internal/proto/client_test.go`)
  and `scriptedPort` (`internal/mountproto/query_test.go`), both implementing
  `go.bug.st/serial.Port`.

---

## 12. Validation plan

### 12.1 Firmware unit tests (C, host — new to the fan repo)

The fan has **no** test directory today. The migration introduces a host harness
mirroring `mount_firmware/test/proto_unit`:

- **`test_proto.c` (pure)** — copied from mount (CSV field/number/percent/writer
  and line framing). Unchanged, already passing there.
- **`test_dispatch.c` (handlers + wire contract)** — the fan's own table of literal
  wire cases for all 8 commands, driven through **real** framing/dispatch/session
  with `fan.c`/`ds18b20`/ESP stubbed (mirroring `mount_firmware/test/proto_unit/stubs.c`
  with fan stubs). Mandatory cases:
  - handshake compatible/incompatible/malformed/**revocation**/collision;
    HANDSHAKE_REQUIRED gate;
  - idempotency **replay** and **collision** for RESET/BOOTLOADER; collision of a
    read/MODE/SPEED against a recorded action id;
  - **pending-action**: a second RESET/BOOTLOADER (different id) while one is
    pending → `20 BUSY`; identical-id retry replays `0` (no second timer); the
    pending state **survives `proto_session_reset`** (disconnect) and clears when
    the timer fires (including a bootloader-prep failure);
  - **scheduling failure**: stubbed `esp_timer_create`/`esp_timer_start_once`
    failure → `13`, no pending state set, no reboot scheduled; a replay of the
    recorded `13`;
  - **transmission failure**: stubbed `usb_cdc_send` returning `false` → the
    deferred action still proceeds (best-effort), no fabricated OK;
  - MODE enum rejection; SPEED range rejection; rejection with **no side effect**
    (fan mode/speed unchanged after a rejected command);
  - `mirror_c`: valid zero (`mirror_valid=1, mirror_c=0.00`), sensor absent
    (`sensor_present=0, mirror_valid=0` → placeholder), sensor present without a
    valid reading (`sensor_present=1, mirror_valid=0` → placeholder);
  - the `0,0,1` sentinel; fragmented reads; oversize line; timeout abandon; recovery
    after a malformed line; response count/order; and the exact STATE/CAPABILITIES
    wire bytes.
- **Stubs**: `fan_*` getters/setters (call counters), `ds18b20_*` (present/valid/
  temperature), `esp_random`, `nvs_*`, `esp_timer_get_time`, `esp_timer_create`/
  `esp_timer_start_once` (success + failure), `usb_cdc_send` accumulator (asserting
  ACK-before-reboot ordering and success/failure paths), `esp_restart` counter.

### 12.2 CDC functional suite (mandatory)

A CDC suite over the real serial link is **mandatory** for this migration (the fan
has none today; the MOUNT repo's `test/proto` Python suite is the reference
structure). Minimum scope:

- Handshake + identity; command before handshake (`HANDSHAKE_REQUIRED`);
  reconnect (fresh handshake); restart detected via changed `boot_id`.
- STATE/CAPABILITIES field coherence; `mirror_c` placeholder when the sensor is
  absent or present-but-unread; a valid `0.00` reading when the sensor reads 0 °C.
- MODE/SPEED round-trip against STATE; SPEED `1`/`100` bounds and rejection of
  `0`/`101`; MODE enum rejection.
- RESET/BOOTLOADER: ACK received before the reboot, `boot_id` change after
  reconnect (RESET) / ROM download-mode detection (BOOTLOADER), idempotent replay
  (no double reboot), a second action while pending → `20 BUSY`.
- Malformed/fragmented/oversized lines and recovery.
- The BOOTLOADER end-to-end path is the migrated `scripts/flash.py` itself (§14).

Physical/hardware tests (actual fan PWM, real tach, thermal behavior) stay
separate from the unit and CDC suites and remain out of the protocol migration's
scope.

### 12.3 Gateway unit tests (Go — mandatory, F17)

Run `go test ./internal/...`, `go test -race ./internal/...`, the full unit suite
and the gateway build. Required coverage:

- **Transport (`internal/proto`)**: CSV framing (a `Read` is never a message
  boundary; several lines in one read; the exact `PROTO_MAX_LINE` boundary;
  over-long lines rejected; malformed lines — embedded NUL, stray `\r`, bad
  numeric — rejected; resync to next LF); a short `Write` is a transport failure;
  duplicate and stale responses dropped; correlation keyed on **both** `cmd` and
  `id`; timeout, context cancellation, disconnect and blocked-write interruption
  surface as distinct transport errors (never a fabricated device response).
- **Wire contract (fan client)**: table-driven tests for all 8 commands; expected
  wire bytes are literal strings from this spec, never produced by the production
  encoder; assert arity, field order, types, ranges, enums, booleans, precision and
  every applicable result code; truncated/malformed responses.
- **Session lifecycle**: handshake success, `INCOMPATIBLE_PROTOCOL`, wrong
  `device_type`/`device_id`, `HANDSHAKE_REQUIRED`, disconnect/reconnect, restart via
  changed `boot_id`. Alpaca `Connected` is not reported without a valid session.
- **Functional translation (`internal/fan`, `internal/alpaca_fan`)**: the five
  Switch channels and their bounds are preserved; the RPM channel range is derived
  from CAPABILITIES `0..rpm_max` (2200), not the old hardcoded `100000` (D6);
  `mirror_valid=0` maps to `ErrUnavailable` → Alpaca `1027`, never `0.0`; the
  removed constant `health`/`faults`/`power` fields are reconstructed so the
  external `Status` shape is unchanged (F14).
- **Mixed-fleet regression (§15)**: MOUNT (JSON today), EAF and AMB (JSON) must not
  regress when the fan switches to CSV; a guard asserts the CSV fan path and the
  JSON accessory path do not interfere and that detection still resolves each
  device correctly.

---

## 13. Coordinated migration (firmware + gateway + flashing)

- **No build flag, no dual JSON/CSV protocol in the firmware.** Each firmware build
  speaks exactly one wire protocol. The migration lives on a dedicated branch
  (e.g. `proto01`); after it, `proto_json.c`, the length-prefix `proto_frame.c` and
  the JSON handlers are removed.
- **Firmware (`fan_firmware`)**: replace the JSON parser/framing with the reused
  CSV primitives; rewire `proto_init.c`; port the session idempotency ring; add the
  pending-action state; write the 8 handlers; drop the JSON-era `session_open`/
  `heartbeat` mocks (`uptime_ms` moves into STATE), the `state/buttons` handler and
  the `config/set` mock.
- **Gateway (`mount_panel`)**: **sequenced per D8** — the shared CSV transport is
  implemented and validated in the MOUNT migration **first**, then reused. Add the
  fan CSV client and detection (handshake `device_type=1` + `device_id="fan"`);
  update `internal/fan` to the new client and reconstruct the constant fields
  (F14); derive the Alpaca RPM range from CAPABILITIES (D6); keep
  `internal/alpaca_fan` and the EAF/AMB JSON path otherwise unchanged.
- **Flashing (`fan_firmware/scripts/flash.py`, `enter_download.py`)**: see §14.
- No commit or flash without owner approval.

---

## 14. Flashing procedure and deferred-action semantics

### 14.1 CSV flashing (normal, post-migration) — `make flash`

`scripts/flash.py` performs, in order (D19 — no identity verification):

1. **HANDSHAKE** — send `0,<id>,2\n`; read the response.  The handshake only opens
   the session so BOOTLOADER can be sent; the identity fields (`device_type`,
   `device_id`, `firmware_version`, `boot_id`) are **not** used to authorize the
   flash (D19).
2. **BOOTLOADER** — send `7,<id2>\n` with a non-zero correlated `id2`; wait for
   `7,<id2>,0\n` (the ACK). The firmware writes and flushes the ACK **before** the
   200 ms download-mode transition (§14.3).
3. **Wait for ROM** and flash — the script probes the single connected port
   (`wait_for_rom`/`probe_rom`) and then `idf.py -D FAN_PROFILE=<profile> flash`.
   No USB location, serial number or other physical identity is checked (D19).

### 14.2 Legacy first update (one-time, separate — no automatic fallback)

A board still running the **JSON** firmware cannot answer a CSV handshake. The
first update is therefore a **distinct, explicit procedure**, not an automatic
fallback inside the normal `make flash` flow:

1. **Select the legacy path explicitly** (e.g. a dedicated script mode or a
   documented manual step), targeted at a known-JSON board — never inferred by
   "try CSV, then JSON" inside the normal flow.
2. Send the JSON `action/device/bootloader` (length-prefixed); wait for its
   `{ok:true, data:{status:"accepted"}}` ACK.  No identity validation is
   performed (D19).
3. Wait for the ROM and flash the CSV firmware (`idf.py flash`).

After the first flash the board is CSV, and all subsequent `make flash` use §14.1.
No firmware build ever speaks two protocols; only the host script understands both.

### 14.3 RESET / BOOTLOADER scheduling, ACK and pending-action (F11, F12, F21, F22, F23)

**Scheduling.** Both `esp_timer_create` **and** `esp_timer_start_once` are checked
(the current `handle_restart` checks only `create`; `handle_bootloader` checks both
and deletes the timer on a failed start). The order is:

1. Validate (arity, handshake, idempotency replay/collision).
2. Reject a **new** deferred action with `20 BUSY` if one is already pending.
3. `esp_timer_create` — on failure → `13 ERROR_STATE`, no pending state, no reboot.
4. Set the pending-action state (before arming, so the callback can never fire while it is unset).
5. `esp_timer_start_once` — on failure → delete the timer, clear pending, `13`.
6. Record the idempotency ring and emit the bounded `0` ACK.

**OK is never reported before successful scheduling** — the ACK is emitted only
after both timer calls succeed.

**ACK transmission.** The ACK is queued with a **bounded** drain timeout via
`usb_cdc_send_timeout(…, PROTO_ACK_SEND_TIMEOUT_MS = 100 ms)`, so it is either
delivered or abandoned **before** the 200 ms reboot fires — it never waits the
full 1000 ms default (`usb_cdc_tx.c`). The ACK is a tiny line (≤ 16 bytes for
RESET) queued in one write in the normal case. **No byte-level delivery guarantee
is asserted**: if the host is absent or stops draining, the bounded send abandons
the ACK, logs the failure (diagnosis), and the reboot is **unconditional** — the
host must treat a missing ACK as an unknown outcome. The firmware never fabricates
an OK it could not schedule, and never emits a second, contradictory response when
the ACK could not be queued.

**Pending-action state (F22).** A single flag (guarded by a `portMUX_TYPE`
critical section, the same mechanism as the idempotency ring) marks "a deferred
action is armed or executing". Its lifecycle is **independent of the idempotency
cache**:
- **Set** on successful scheduling, before arming.
- **Cleared** only on a **recoverable failure** (the `bootloader` download-prep
  fails and the device stays running) or by the **real reboot**. It is **not**
  cleared when the timer callback merely starts — it is held across the whole
  execution of `usb_cdc_prepare_download()`.
- **Not cleared** by a disconnect or `proto_session_reset` — a disconnect does not
  cancel an armed timer, so a reconnect within the 200 ms window must still see
  `BUSY` rather than schedule a second timer.

During the pending window: reads and MODE/SPEED are accepted; a **new**
RESET/BOOTLOADER → `20 BUSY` (not cached); an identical cached retry replays `0`.

**Recovery (F23).** A deferred action whose outcome is unknown is **never
auto-repeated**:
- **RESET** → the device returns as the same CSV firmware with a new `boot_id`:
  re-handshake and detect the `boot_id` change via STATE.
- **BOOTLOADER** → the device enters ROM download mode (it no longer speaks CSV):
  recovery is ROM download-mode detection (the flash script's `wait_for_rom`/
  `probe_rom`), not a `boot_id` check.

---

## 15. Mixed CSV/JSON detection in `mount_panel` (no regressions, F13, F20)

After the fan migrates, the gateway faces a mixed fleet and must resolve each
device without regressions:

| Device | Wire | Detection |
|---|---|---|
| MOUNT | JSON today (CSV after its own migration) | `mountproto.Detect` (`device_type=="mount"`) |
| FAN | CSV | handshake `device_type=1` + `device_id="fan"` |
| EAF | JSON | `eafproto.Detect("eaf")` (`device_type=="accessories"` + `device_id`) |
| AMB | JSON | `eafproto.Detect("amb")` |

The mixed CSV/JSON discovery is resolved **as part of the shared transport built in
the MOUNT migration (D8)**, not as a fan-specific mechanism. Two requirements:

- **Atomic port claiming** — each candidate is claimed via the existing
  `proto.ClaimPort`/`DetectMu` before probing (`mountproto`/`eafproto` `detect.go`).
- **Firmware-side parser reset (F20).** Resetting the gateway's local line/frame
  scanner does **not** reset the firmware's parser. The real reset is a **close and
  reopen (or DTR toggle)**: deasserting DTR fires the firmware's disconnect handler
  (`proto_on_conn` → `proto_frame_reset` + `proto_session_reset`), which drops the
  firmware's partial line and clears its session. Each probe therefore closes the
  port (DTR deassert) before the next probe reopens it, so a failed CSV probe never
  leaves the firmware waiting on a half-consumed line for the next JSON probe (and
  vice versa). No new layer or framework; this is the existing
  `usb_cdc` connection callback.

The JSON accessory detection and the mount detection are unchanged; the shared
transport's JSON path continues to serve EAF/AMB, and the CSV path serves the fan
(and, later, the mount). A regression test asserts each of the four devices still
resolves on its own port and that the CSV and JSON probes do not corrupt each
other's ports.

---

## 16. Approved decisions (owner)

These are **final contracts**; implementation follows them without re-litigating.

- **D1 — `device_type`.** `0` mount, `1` accessories (shared fleet enum). FAN
  identity is `device_id="fan"`.
- **D2 — command ids scoped per device.** The fan's `4`/`5`/`7` do not collide with
  the mount's `4`/`5`/`7` because the gateway routes by `device_type`/`device_id`.
- **D3 — remove unnecessary fields/mocks.** Removed: `state/buttons`,
  `control/device/session_open` and `heartbeat`, `config/set`, the `config/get`
  mock `saved_rev`/`pwm_freq_hz`, and the constant `health`/`faults` (and
  `power_external_present`) from the fan's state — **while preserving the external
  contracts**. The gateway reconstructs the removed constants where needed (F14).
- **D4 — keep `reset_reason`.** Exhaustive mapping in §7.3.
- **D5 — (superseded by D9)** the old AUTO PWM/user-speed discrepancy is corrected,
  not preserved.
- **D6 — Alpaca RPM telemetry range `0..rpm_max`.** Derived from firmware
  CAPABILITIES; current maximum 2200. RPM remains a theoretical estimate.
- **D7 — `17 RESET`.** The reboot action is `17 RESET`, matching MOUNT; id `6`
  (former RESTART) is unassigned and not reused.
- **D8 — shared Go CSV transport, MOUNT first.** The corrected CSV transport is
  implemented and validated in the MOUNT migration first, then reused for FAN.
- **D9 — AUTO uses user-speed units.** AUTO runs 100 % PWM (user speed 100) for the
  first 45 minutes from boot, then 20 % PWM (user speed 1).  A single user→PWM
  transformation; the 45-minute period is never reset by a mode change or USB
  connect/disconnect.
- **D10 — sensor recovery.** A later-connected DS18B20 is detected automatically;
  acquisition recovers after disconnections/communication failures, using the
  existing runtime with bounded probe intervals.
- **D11 — LED diagnostics.** A **persistent** failure of a previously-operative
  sensor is indicated by the green beacon; the initial conversion is not a fault,
  and the normal indication is restored on recovery.  Mode colours are preserved.
- **D12 — USB recovery.** A failed BOOTLOADER download-prep triggers a normal
  (recoverable) reboot rather than leaving the device USB-inaccessible; a single
  deferred action stays pending across its whole execution.
- **D13 — standalone operation.** The fan, PWM, relay, AUTO timing, button and LED
  work without USB; USB connect/disconnect never changes the mode, manual speed or
  AUTO timing; the button cycles `AUTO → MANUAL → OFF → AUTO`.  No leases/heartbeats.
- **D14 — default manual speed.** `FAN_DEFAULT_MANUAL_SPEED = 60`; range `1..100`;
  the host-set manual speed is preserved across mode changes/USB cycles and reset
  to 60 on reboot; no NVS persistence.
- **D15 — optional sensor.** The DS18B20 is optional; a board without one works
  normally.  Absence is never a fault by itself; the sensor never influences the
  AUTO policy; detection state is RAM-only.
- **D16 — build-time hardware profiles.** One codebase, exactly one hardware
  profile selected at build time (this supersedes the earlier no-build-variant
  restriction).  Business code reads `fan_profile` and never branches on profile
  names.  Selection is `idf.py -D FAN_PROFILE=<id>` or the `FAN_PROFILE`
  environment variable; a missing or unknown profile is a build error.
- **D17 — profile-owned GPIO assignments.** The GPIO numbers (fan PWM, relay,
  button, LED, DS18B20) live in the hardware profile, not in `config.h`.
  Functional constants common to all variants stay in `config.h`.
- **D18 — profile-defined sensor availability.** `has_temperature_sensor` is the
  build-time physical configuration, distinct from the runtime detection state.
  When false the board never brings up OneWire, never probes or acquires, never
  declares `mirror_sensor`, and reports `sensor_present=0, mirror_valid=0,
  mirror_c=0.00`.  This refines D10, D11 and D15.
- **D19 — flashing policy.** Only one ESP32 is connected during firmware
  flashing; selecting the correct firmware and hardware profile is entirely the
  operator's responsibility.  The flashing tooling does not verify device
  identity, installed-firmware compatibility or profile/hardware match — it only
  performs the operations needed to flash the connected board.  This supersedes
  the earlier physical-identity requirements during flashing (F44 and the related
  F39/F43 restrictions); PROTO01 validation is unchanged for normal use.

The approved command catalog:

```
0  HANDSHAKE
1  CAPABILITIES
2  STATE
3  CONFIG_GET
4  MODE
5  SPEED
7  BOOTLOADER
17 RESET
```

---

## 17. Summary

Approved catalog: `0 HANDSHAKE`, `1 CAPABILITIES`, `2 STATE`, `3 CONFIG_GET`
(common ids), `4 MODE`, `5 SPEED`, `7 BOOTLOADER` (fan-specific), `17 RESET`
(common); `6` unassigned. Identity: `device_type=1` (accessories, shared) +
`device_id="fan"`. Only HANDSHAKE and RESET share the complete structure with
MOUNT. Result codes reused: `0,1,2,3,13,18` plus `20 BUSY`. Technical corrections
F11–F25 are folded into §6.2.1, §8, §9, §10, §12, §14.2–14.3 and §15.

Build-time hardware profiles select the GPIO assignment and the sensor
availability: `bft` (hardware without a DS18B20) and `stella` (hardware with the
DS18B20 on GPIO 7) — D16/D17/D18. The CAPABILITIES `mirror_sensor` flag is the
only wire field that varies between them (`bft` → flags `13`, `stella` → flags
`15`); the identity, catalog, arities and result codes are identical.

**Remaining genuinely unresolved technical items:**

1. **Mount gateway CSV transport not yet implemented** (D8 sequencing). The fan's
   gateway side cannot be built until the MOUNT migration lands the corrected CSV
   transport. This is a dependency, not a conflict.
2. **Stale comment vs. code** (`internal/fan/mirror.go` claims Alpaca 1024 for an
   unavailable reading; the actual `internal/alpaca_fan/switch.go` maps it to 1027).
   This specification records the code behavior (1027); the stale comment is a
   cosmetic gateway-side fix, out of the firmware migration's scope.
3. **ACK delivery is best-effort.** There is no hard guarantee the host reads the
   RESET/BOOTLOADER ACK before the reboot; the outcome is defined as "unknown" and
   recovered by re-handshake + `boot_id` (RESET) or ROM detection (BOOTLOADER). This
   is a documented property, not a defect.
