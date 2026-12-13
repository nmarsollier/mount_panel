# PROTO01 Accessories Migration — Gateway Audit (Phases 1 & 2)

**Repository:** `~/Dev/mount_panel` (the Go gateway). Read-only audit; no
production code, test, or specification was modified.

**Scope:** audit the current gateway in preparation for migrating the three
accessory devices (EAF, FAN, AMB) from the legacy internal JSON protocol to the
restricted positional CSV protocol (PROTO01) already implemented for the MOUNT.

**Normative references — authoritative sources (in the firmware repositories,
read not modified):**

- `~/Dev/mount_firmware/docs/specifications/PROTO01_COMMON.md` — the shared CSV wire contract.
- `~/Dev/mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md` — the MOUNT catalog.
- `~/Dev/eaf_firmware/docs/specifications/PROTO01_SPECIFICATION.md` — the EAF catalog.
- `~/Dev/fan_firmware/docs/specifications/PROTO01_SPECIFICATION.md` — the FAN catalog.
- `~/Dev/amb_firmware/docs/specifications/PROTO01_SPECIFICATION.md` — the AMB catalog.

**Local reference snapshots** (byte-for-byte copies kept for review; the
firmware repositories above remain authoritative):

- Manifest: [`docs/reference/proto01/README.md`](reference/proto01/README.md)
- [`common/PROTO01_COMMON.md`](reference/proto01/common/PROTO01_COMMON.md)
- [`mount/PROTO01_SPECIFICATION.md`](reference/proto01/mount/PROTO01_SPECIFICATION.md)
- [`eaf/PROTO01_SPECIFICATION.md`](reference/proto01/eaf/PROTO01_SPECIFICATION.md)
- [`fan/PROTO01_SPECIFICATION.md`](reference/proto01/fan/PROTO01_SPECIFICATION.md)
- [`amb/PROTO01_SPECIFICATION.md`](reference/proto01/amb/PROTO01_SPECIFICATION.md)

Every finding below is marked **[verified]** (read directly from source, with
file:line) or **[assumption]** (inference flagged as such).

---

## 1. Executive summary

The gateway is mid-migration. The **MOUNT has already been migrated to CSV**:
`internal/proto/csv.go` provides a corrected, device-independent CSV transport
(`CSVClient`, LF line framing, `(cmd,id)` correlation), and `internal/mountproto`
is a complete reference implementation of a CSV device contract (handshake,
fixed arity, numeric result codes, strict parsing, audit hooks). The three
accessories **are still on the legacy JSON protocol** via a single shared client
(`internal/eafproto`, wrapping the JSON `proto.Client`).

The single most important cross-repo fact discovered by this audit is an
**asymmetry between the firmware and the gateway**:

| Device | Firmware (`~/Dev/*_firmware`) | Gateway (`mount_panel`) |
|---|---|---|
| MOUNT | CSV (reference) | CSV (done) |
| FAN | **CSV** (`proto_csv.c`, JSON removed; HEAD `460d582` "CVS protocol") | JSON |
| AMB | **CSV** (`proto_csv.c`, JSON removed; HEAD `69b4edf` "CSV Protocol (#1)") | JSON |
| EAF | **CSV** (`proto_csv.c`/`proto_line.c`/…, JSON removed; HEAD `a4cee98` "CSV Implementation") — *updated by §25–§31* | JSON |

**[verified]** `fan_firmware/main/proto/` and `amb_firmware/main/proto/` contain
`proto_csv.c`/`proto_line.c` and no `proto_json.c`. ~~`eaf_firmware/main/proto/README.md`
still says "currently implemented JSON protocol … not implemented yet"~~ —
**superseded**: the EAF `main/proto/README.md` now describes a positional CSV line
protocol and `proto_json.c` is gone (see §25–§31). Consequence for EAF is now the
reverse of the original finding: the EAF firmware already speaks CSV, and only the
gateway EAF client still speaks JSON.

Reusability is high. The shared CSV transport (`proto.CSVClient`) and the strict
numeric/text parsers in `mountproto/parse.go` are device-independent and are the
DRY foundation. What remains is one **per-device command catalog** for EAF/FAN/AMB
mirroring `mountproto`, plus the model-level session lifecycle (handshake,
`boot_id` restart detection, `HANDSHAKE_REQUIRED` invalidation) that the mount
model already implements and the accessory models currently lack. A second CSV
transport is neither needed nor proposed.

The baseline is green: `go test ./...`, `go test -race ./internal/...` and
`go build ./...` all pass (§11).

---

## 2. Repository baseline

**[verified]**

- **Branch:** `unificacion`.
- **HEAD commit:** `afb3b7c` ("CSV Mount Panel").
- **Working tree:** clean (no uncommitted changes at audit start).
- **Recent commits:** `afb3b7c CSV Mount Panel`, `2f97bf7 CSV protocol`,
  `c3bf4c3 fixces`, `ed44d2d p`, `7616d86 ps`.
- **Toolchain:** Go `1.25.0` (`go.mod:3`), platform `darwin/arm64`.
- **Module:** `github.com/nmarsollier/mount_panel` (`go.mod:1`).
- **Direct dependencies** (`go.mod:5-11`): `gin-gonic/gin v1.12.0`,
  `github.com/google/uuid`, `github.com/wailsapp/wails/v2 v2.16.0`,
  `go.bug.st/serial v1.8.0`, `modernc.org/sqlite v1.59.0`.

The gateway has **no `docs/` directory** of its own — the PROTO01 documentation
lives in the firmware repositories. This report is the first document in
`mount_panel/docs/`.

### Package structure

```
internal/
  proto/          shared serial transport: JSON (frame.go) + CSV (csv.go),
                  port open (port.go), port ownership (ports.go), CDC detection
                  (detect.go)
  mountproto/     MOUNT CSV contract: handshake, 21-command catalog, strict
                  parse, audit (client.go, cmd.go, parse.go, capabilities.go,
                  state.go, config.go, control.go, action.go, query.go,
                  audit.go, detect.go)
  eafproto/       accessory JSON contract, shared by EAF/FAN/AMB
  mount/          mount model (connection + operations, no state cache)
  eaf/  fan/  amb/  accessory models (connection + operations)
  alpaca_mount/   Alpaca ITelescopeV4 + management + UDP discovery
    server/       shared GIN framework (engine, response envelope, error numbers)
  alpaca_eaf/     Alpaca IFocuserV4
  alpaca_fan/     Alpaca SwitchV3
  alpaca_amb/     Alpaca ObservingConditionsV2
  ui/             Wails binding (App)
  events/         async SQLite audit log
  tools/          logx (logger), env (config)
test/alpaca/      Alpaca integration suite (build tag `integration`)
frontend/         embedded Alpine.js SPA (served by Wails)
```

**[verified]** Wiring in `main.go:33-78`: `events.Init` → `mount.Init` →
`eaf.Init` → `fan.Init` → `amb.Init` → `go alpaca_mount.Start()` → Wails UI
(`Bind: []any{app}`). Models are singletons with `Get()`/`Init()` and no
interfaces; Alpaca servers and the UI import the models directly.

### Device discovery and identification

- `proto.CandidatePorts()` (`internal/proto/detect.go:15`) enumerates USB
  CDC-ACM ports only; `IsCdcName()` (`detect.go:32`) matches `usbmodem`,
  `ttyacm`, `ttyusb`, `com*`.
- `proto.DetectMu` (`internal/proto/ports.go:11`) serialises detection scans;
  `ClaimPort`/`ReleasePort` (`ports.go:23,29`) give atomic per-port ownership so
  the four detectors never race.
- **MOUNT detection:** `mountproto.Detect()` (`internal/mountproto/detect.go:23`)
  probes each port with a **CSV HANDSHAKE** (`handshakeTimeout = 1500 ms`).
- **Accessory detection:** `eafproto.Detect(deviceID)` (`internal/eafproto/detect.go:24`)
  probes each port with a **JSON `capabilities`** request and matches
  `device_type == "accessories" && device_id == deviceID` (`detect.go:67-69`).

### Serial connection management

- `proto.OpenPort` (`internal/proto/port.go:6`) opens at 115200 baud.
- **JSON path:** `proto.Client` (`internal/proto/client.go:24`) with length-prefixed
  framing `[u32 LE length][JSON]` (`internal/proto/frame.go`, `maxFrame = 2048`).
- **CSV path:** `proto.CSVClient` (`internal/proto/csv.go:42`) with LF-terminated
  lines (`CSVMaxLine = 512`).

---

## 3. Current architecture

Two transports coexist in `internal/proto`:

```
                 ┌─ mountproto.Client (CSV)  ── proto.CSVClient ─┐
 mount / alpaca  ┼───────────────────────────────────────────────┼─▶ serial CDC
                 └─ eafproto.Client (JSON) ── proto.Client ──────┘
```

- `internal/mount` uses `mountproto.Client` → CSV.
- `internal/eaf`, `internal/fan`, `internal/amb` each hold an
  `*eafproto.Client` → JSON (verified: `eaf/eaf.go:26`, `fan/fan.go:25`,
  `amb/amb.go:26`).

The two paths are already proven to coexist: `TestCSVAndJSONClientsCoexist` and
`TestCSVAndJSONSimulatedCoexist` (`internal/proto/csv_test.go:331,395`) run a CSV
client and a JSON client side by side against the shared port-ownership map.

**External interfaces are unchanged by the migration** (Alpaca REST + web JSON
are preserved); only the internal USB wire protocol changes, per every PROTO01
device spec.

---

## 4. MOUNT CSV infrastructure inventory

### 4.1 Shared CSV transport — `internal/proto/csv.go`

The transport is deliberately transport-only ("knows nothing about the mount
command contract", `csv.go:39-41`).

| Mechanism | Location | Notes |
|---|---|---|
| Framing (LF, CRLF, stray/repeated CR, embedded NUL, over-long) | `csvLineScanner` `csv.go:308-358` | resyncs at next LF via `emitTruncated` (`:351`) |
| Response parse (cmd/id/result + fields) | `parseCSVLine` `csv.go:365-400` | `CSVResponse{Cmd,ID,Result,Fields,Malformed}` (`:30-36`) |
| Max payload | `CSVMaxLine = 512` `csv.go:17` | excludes CR/LF/NUL |
| Partial reads/writes | `readLoop` `:137-151` + `scanner.push`; short-write check `:262-266` | a Read is never a message boundary |
| Request ID allocation | `NextID` `:106-112` | wrap fails the session (ids never reused) |
| Request serialization | `roundTrip` `:206-301` | `reqMu` held across id alloc + audit + write + wait |
| Response correlation | `csvKey{cmd,id}` `:23-26` + `pending` map | keyed on **both** cmd and id |
| Duplicate/stale handling | `dispatch` `:154-174` | non-blocking send (E159) |
| Timeout/cancellation | `roundTrip` `:254-300` | `errCSVTimeout`, `ctx.Done`, one deadline for write+wait |
| Blocked-write interruption | `roundTrip` `:258-266` | write in a goroutine, unblocked by `Close` |
| Connection shutdown | `fail` `:180-187` → `Close` `:117-125` | transport error never fabricated into a device response (E160) |
| Framing error recovery | `emitTruncated` `:351-358` | truncated prefix delivered marked-invalid for correlation |
| Header width bound | `csvMaxNum = 24` `:404`, `csvParseUint` `:409-414` | applied to cmd/id/result |

**Empty-field preservation [verified].** Outbound, `roundTrip` only rejects fields
containing `,\r\n\x00` (`csv.go:221-225`); an empty field `""` passes and is
serialised verbatim (a doubled comma survives). Inbound, `parseCSVLine` uses
`strings.Split(line, ",")`, which preserves intermediate and trailing empty
fields (e.g. `2,3,0,,1` → `Fields = ["", "1"]`). Legality of an empty field is
decided by the command schema (`parseState`), not the transport.

### 4.2 MOUNT command contract — `internal/mountproto`

- **Command ids** `0..20` (`cmd.go:4-26`); **`ProtoVersion = 2`** (`cmd.go:29`);
  **result codes** `0..4,10..23` and `resultNames` (`cmd.go:32-74`); wire enums
  (`cmd.go:79-96`); `responseArity` per command (`cmd.go:100-107`).
- **Client** (`client.go:15-21`) embeds `*proto.CSVClient`, adds a `configMu` and
  `HandshakeIdentity`. `Open` (`client.go:45`) performs the handshake before
  returning.
- **Handshake** (`client.go:62-125`): equality-only `proto==2`, `device_type==0`,
  `device_id ∈ {nrm-ha,bft,monturita}` (`knownDeviceIDs` `:33`), percent-decoded
  `device_id`/`firmware_version`, `boot_id` as decimal u32. Reports both versions
  on mismatch.
- **Generic `request`** (`client.go:136-191`): audits before write
  (`RoundTripAudited`), then validates `Malformed`, result code, and exact
  `responseArity`, and parses the typed payload. Rejects unknown result codes and
  malformed responses as `*ProtocolError` (E199/E198/E207).
- **Strict parsing** (`parse.go`): `strictUint`/`strictInt`/`strictFloat` with the
  inclusive 24-byte bound (`:245-323`), booleans `0/1` and enums (`parseState.b`/
  `.enum` `:105-133`), percent-decoding (`decodeText` `:411-441`), strict UTF-8 +
  control-byte text validation (`validateText` `:445-463`), canonical UTC
  (`validateUTC` `:472-485`). Outbound formatting `numField/f64/i64s/i32s/u8s/
  textField` (`:329-389`).
- **Typed read/write methods:** `Capabilities`/`State`/`ConfigGet`/`ConfigSet`/
  `Control`/`Action`/`DestinationSideOfPier` in `capabilities.go`, `state.go`,
  `config.go`, `control.go`, `action.go`, `query.go`.
- **Audit** (`audit.go`): `commandFamily` (`:14-35`), `commandDetails`,
  `recordResponse`, `responseDetails`, wired through `RoundTripAudited`
  (`client.go:141-149`). Records `mount.command` / `mount.response` events with
  typed details (E202/E214).

### 4.3 Mount model — `internal/mount/mount.go`

Session lifecycle the accessories must mirror:

- `Init`/`Connect`/`Disconnect` (`mount.go:68,79,104`); **no auto-reconnect** —
  `watch` (`:116-124`) tears the link down and the user re-connects from the UI
  (E226).
- `tryConnect` (`:127-164`): `mountproto.Open`/`Detect` → `Capabilities` → stores
  `name`, `meridianFlip`, `bootID` → `provideTime()`.
- `disconnect` (`:170-181`): clears `conn`, logical `connected`, and session-owned
  transient state (target, manual UTC, movement) only when the client is still
  current (E201).
- `onSessionError` (`:219-223`): invalidates on `HANDSHAKE_REQUIRED`.
- `fetchState` (`:272-305`): detects a **changed `boot_id`** and invalidates the
  session (returns `errNotConnected`) rather than a stale snapshot.
- `provideTime` (`:338-355`) + `timeSyncLoop` (`:252-267`): hourly UTC re-sync,
  suppressed by a manual override (`manualUTC`).

---

## 5. Reusability assessment

Classification of each PROTO01 mechanism against the accessory requirements.

**1. Already device-independent (in `internal/proto/csv.go`) — reuse as-is:**

Framing, `CSVMaxLine`, partial read/write, request-id allocation + wraparound,
request serialization (one in flight), `(cmd,id)` correlation, non-blocking
duplicate/stale discard, timeout/cancellation, blocked-write interruption,
connection shutdown, framing-error recovery, short-write detection, the 24-byte
header bound, and empty-field preservation. All of this is transport-only and
needs no change.

**2. Device-independent but currently located in a MOUNT-specific package:**

- The strict numeric grammar `strictUint/strictInt/strictFloat/numericWidth`
  (`mountproto/parse.go:245-323`) — the accessories use the same u32/u64/i32/i64/
  float grammar (EAF §5 field types, FAN §10, AMB §9). Reuse directly.
- Percent-encoding/decoding `textField/decodeText/validateText`
  (`parse.go:369-463`) — needed by FAN/AMB `device_id`/`firmware_version` and
  identity text. Reuse.
- The `parseState` pattern (`parse.go:20-240`) and the generic `request` method
  (`client.go:136-191`: Malformed/result/arity validation) — a template for each
  accessory catalog. The **pattern** is device-independent; the enum maps, arity
  table and result-code names are per device.

**3. MOUNT-specific (needs a per-device equivalent):**

- Handshake identity check (`client.go:62-125`): hardcodes `device_type==0` and
  `knownDeviceIDs` (the mount profiles). Accessories use `device_type==1` +
  `device_id ∈ {eaf,fan,amb}`.
- Command catalog, arity table, result codes, enum maps (`cmd.go`, `capabilities.go`,
  `state.go`, `config.go`, `control.go`, `action.go`, `query.go`).
- Mount model session state (target/manual-UTC/movement) — accessory models have
  their own minimal state (EAF position cache, AMB vibration history).
- Audit detail types (`audit.go`, `MountCommand`/`MountResponse`).

**4. Missing / incompatible with accessory requirements:**

- **Accessory session lifecycle.** `eafproto` has no handshake, no `boot_id`
  validation, no `HANDSHAKE_REQUIRED` invalidation, no restart detection
  (verified: `eafproto/client.go:27-33` `Open` performs no handshake;
  `boot_id` is a string read once at detect and never compared again). The mount
  model (`mount.go:272-305,219-223`) is the pattern to replicate.
- **Accessory command/response audit.** `eafproto` records **no** events
  (no `RoundTripAudited` equivalent). `mountproto` is the template.
- **Detection.** `eafproto.Detect` probes JSON `capabilities`
  (`eafproto/detect.go:47`); it must become a CSV `HANDSHAKE` with
  `device_type==1 && device_id==<id>` (EAF spec §4), including the mixed
  JSON/CSV coexistence sequence in AMB spec §13.3.
- **Result-code mapping.** `eafproto.Error.Code` is a **string**
  (`eafproto/messages.go:7-21`); CSV uses numeric result codes. The common codes
  `0-4` and the device-domain codes (EAF §6, FAN §9, AMB §8) must replace the
  string vocabulary. There is no centralised string-code→Alpaca-error map today
  (§6).
- **`boot_id` representation.** CSV carries `boot_id` as a decimal u32; the legacy
  JSON carried it as an 8-hex string. This is a **lossless bijection** (`u32` ↔
  `%08x`): the gateway formats the u32 as 8-hex at the model boundary, preserving
  the external `boot_id` string and the SQLite `TEXT` columns unchanged (no schema
  migration). See AUD02.

**Conclusion [assumption, derived from the above].** The DRY path is: reuse
`proto.CSVClient` and the `mountproto/parse.go` helpers unchanged; add one
per-device CSV contract per accessory (a thin catalog mirroring `mountproto`), and
replicate the mount model's session lifecycle. **No second CSV transport is
needed.** The `proto.CSVClient` and the strict parsers are the only pieces that
must be shared; everything else is per-device by construction.

---

## 6. EAF implementation inventory

### 6.1 Current JSON wire protocol (shared with FAN/AMB)

`internal/eafproto/client.go`:

- Envelope `{proto:2, type, id, session, boot_id, [target], [action|op], params}`
  (`buildRequest` `:79-103`); response `{ok, data | error{code,message,field}}`
  (`messages.go:26-31`, `parseError` `:35-48`).
- `session` is a random `"g-" + 8 hex` string (`client.go:36-40`); `boot_id` is a
  string set only during auto-detection (`detect.go:49`).
- `protoVersion = 2` (`client.go:13`) — note this is the **JSON accessory
  revision** 2, distinct from CSV `proto=2` (FAN spec §5.1 documents the
  collision).
- String error codes (`eaf_firmware/main/proto/README.md`): `INVALID_ARGUMENT`,
  `BUSY`, `COUNTER_CHANGED`, `DRIVER_FAULT`, `DISABLED`, `LIMIT`, `INTERNAL`,
  `NOT_SUPPORTED`.

### 6.2 Model — `internal/eaf`

| Method | File:line | Wire request |
|---|---|---|
| `MoveBy(deltaSteps)` | `focuser.go:21` | `state/focuser` → `action/focuser/move {delta_steps, expected_counter}` |
| `Stop()` | `focuser.go:60` | `action/focuser/stop` (response discarded) |
| `SetEnabled(bool)` | `focuser.go:70` | `control/focuser/enabled` |
| `Position()` | `position.go:40` | cached (`position`, seeded at connect, refreshed by `Status`) |
| `MoveTo(pos)` | `position.go:69` | `MoveBy` (read-modify-write) |
| `IsMoving()` | `position.go:91` | `state/focuser` (`IsMoving`) |
| `Status()` | `status.go:29` | `state/device` → `state/focuser` |

- **COUNTER_CHANGED retry [verified]:** `MoveBy` re-reads `state/focuser` and
  retries up to `maxMoveRetries = 3` (`focuser.go:11,21-57`), returning
  `errCounterChanged` after exhaustion. Matches EAF spec §10.2 ("retry ≤ 3").
- **Hardcoded limits [verified]:** `maxStep = 200000`, `maxIncrement = 100000`
  (`position.go:9-12`); EAF spec §10.3 removes the `maxIncrement` cap and derives
  `MaxIncrement`/`MaxStep` from CAPABILITIES.
- **Defects the EAF spec already flags [verified in gateway code]:**
  - Optimistic `position = resp.TargetCounter` on MOVE acceptance
    (`focuser.go:34-42`; EAF spec §10.1 F4) — should be read from STATE.
  - `MoveTo` computes `delta` once and `MoveBy` retries the stale delta, so the
    absolute destination is not preserved across `COUNTER_CHANGED`
    (`position.go:69-88`; EAF spec §10.2 F5).
  - `MoveBy` read-modify-write is unsynchronised (`focuser.go:21-50`).
- **Unused [verified, consumers traced]:** `StepSize()` + `errStepSizeUnknown`
  (`position.go:64`) — Alpaca `getStepSize` hardcodes `ErrNotImplemented`
  (`alpaca_eaf/properties.go:53-57`); `IsConnected()` (`eaf.go:164`).
- **Events:** `Status()` records `sensor.reading` (SourceEAF) every connected
  poll (`status.go:64-81`); no command/response audit.

### 6.3 Alpaca consumers — `internal/alpaca_eaf`

- IFocuserV4, path `/api/v1/focuser/0`, static identity `"BFT - EAF"`
  (`constants.go:5-9`).
- Error mapping (no string-code translation): `putMove` maps `eaf.ErrNoReference`
  → 1035, else 1025 (`methods.go:20-27`); `putHalt` any error → 1025;
  property GETs any error → 1027.
- **Cross-device temperature:** `Temperature` = average of
  `amb.Get().AmbientTemperature()` and `fan.Get().MirrorTemperature()`
  (`temperature.go:22-36`), with single-sensor fallback and `errNoTemperature` →
  1024.

> **Superseded (EAF DS18B20, 2026-12-13):** with EAF PROTO01 v3 the focuser
> `Temperature` is the average of the **three** valid sources — ambient (AMB),
> mirror (FAN) and focuser DS18B20 (EAF) — divided by the count of valid
> sources. See `internal/eafaplaca/temperature.go` and
> `docs/reference/proto01/eaf/PROTO01_SPECIFICATION.md` §5.2.

---

## 7. FAN implementation inventory

### 7.1 Model — `internal/fan`

| Method | File:line | Wire request |
|---|---|---|
| `MirrorTemperature()` | `mirror.go:11` | `state/environment` (`MirrorC`); `ErrUnavailable` when `nil` |
| `SetFanMode(mode)` | `control.go:4` | `control/fan/mode {value}` |
| `SetFanSpeed(speed)` | `control.go:13` | `control/fan/speed {value}` |
| `FanMode()` | `control.go:22` | `state/fan` — **no external caller** |
| `FanPower()` | `control.go:35` | `state/fan` |
| `FanSpeed()` | `control.go:48` | `state/fan` |
| `FanManualSpeed()` | `control.go:61` | `state/fan` — **no external caller** |
| `FanRPM()` | `control.go:74` | `state/fan`; `nil` RPM → `-1` |
| `Status()` | `status.go:38` | `state/device` → `state/fan` → `state/environment` |

- No cached sensor state; every read is a fresh round trip.
- **Error mismatch [verified]:** `mirror.go:5-7` claims `ErrUnavailable` maps to
  Alpaca 1024, but `alpaca_fan/switch.go` maps *any* model error to **1027**
  (FAN spec §6.2.1 already records this as a stale comment vs. code).
- **Unused:** `FanMode()`, `FanManualSpeed()`, `IsConnected()`; wire fields
  `EnvironmentState.MirrorAmbientDeltaC`/`MirrorDewMarginC`; most `DeviceState`
  fields (only `PowerExternalPresent`/`Health` are read).

### 7.2 Alpaca consumers — `internal/alpaca_fan`

- SwitchV3, path `/api/v1/switch/0`, static identity `"BFT - FAN"`
  (`constants.go:5-8`); `getInterfaceVersion` hardcodes **3** (not
  `server.InterfaceVersion`).
- Five channels (`switch.go:20-27`): 0 Fan Power, 1 Fan Speed, 2 Fan RPM,
  3 Mirror Temperature, 4 Ambient Temperature (channel 4 reads the **amb** model).
- Reads any error → 1027; writes any error → 1025; read-only channels → 1024.
- `setFanSpeed` forces `SetFanMode("manual")` first (`switch.go:258-263`).

---

## 8. AMB implementation inventory

### 8.1 Model — `internal/amb`

| Method | File:line | Wire request |
|---|---|---|
| `Humidity()` | `environment.go:11` | `state/environment` (`HumidityPct`) |
| `DewPoint()` | `environment.go:27` | `state/environment` (`DewPointC`) |
| `AmbientTemperature()` | `environment.go:43` | `state/environment` (`AmbientC`) |
| `VibrationHistory()` | `history.go:57` | local buffer (stats computed in Go) |
| `Status()` | `status.go:57` | `state/device` → `state/environment` → `state/vibration` → `state/orientation` |
| `AveragePeriod`/`SetAveragePeriod` | `amb.go:175,182` | local Go state (Alpaca window only) |

- `ErrUnavailable` (`environment.go:8`) for a nil measurement.
- **Vibration history [verified]:** `historyWindow = 5 * time.Minute`
  (`history.go:14-15`) — a doc bug: the header, `ui/app.go:302`, and UI comments
  say "two minutes". The only writer is `Amb.Status()` (`status.go:94-99`),
  invoked from the UI's 1 Hz poll; cleared on disconnect (`amb.go:139`).
- **Unused wire fields:** most of `VibrationState` (only `Error`, `RmsTotal`,
  `AccelPeakTotal`, `VelRmsTotal`, `VelPeakTotal`, `IsoZone` are read) and
  `OrientationState.Enabled`.

### 8.2 Alpaca consumers — `internal/alpaca_amb`

- ObservingConditions V2, path `/api/v1/observingconditions/0`, static identity
  `"BFT - AMB"` (`constants.go:5-8`); `getInterfaceVersion` hardcodes **2**.
- `writeEnvironmentError` (`shared.go:28-34`): `amb.ErrUnavailable` → **1024**,
  else 1027. (Note the inconsistency vs. the fan, which maps `ErrUnavailable` →
  1027.)

### 8.3 Cross-device dependencies (verified — models never import each other)

All cross-device composition lives in the upper layers:

- `alpaca_eaf/temperature.go:22-36` → `amb` + `fan`.
- `alpaca_fan/switch.go:284-286` → `fan` + `amb`.
- `ui/app.go:241-300` `EAFStatus()` → `eaf` + `fan` + `amb` (merged into one
  aggregate status, polled at 1 Hz).

---

## 9. External contract dependencies

### 9.1 Alpaca surface (must remain unchanged)

- **Error numbers** (`internal/alpaca_mount/server/constants.go:4-9`):
  `ErrNotImplemented=1024`, `ErrInvalidValue=1025`, `ErrNotConnected=1027`,
  `ErrInvalidOperation=1035`. Servers always answer HTTP 200 with the error in
  the envelope.
- **Mount result→error map** (`internal/alpaca_mount/errors.go:22-42`,
  `mountErrorNumber`): HANDSHAKE_REQUIRED→1027; SYNC_UNSUPPORTED/
  MERIDIAN_FLIP_UNSUPPORTED→1024; ERROR_STATE/NOT_READY/PARKED/BUSY→1035;
  INVALID_REQUEST/other→1025; `*ProtocolError`→1035; plain error→1027.
- **Device registration** (`alpaca_mount/device.go:13-20`): order Mount, EAF, AMB,
  Fan; each under a distinct path prefix with `DeviceNumber: 0`.
- **Static identity strings** are hardcoded `"BFT - MOUNT"`/`"BFT - EAF"`/
  `"BFT - FAN"`/`"BFT - AMB"` (each `constants.go`), not the capabilities `name`
  (documented as a known limitation in the mount validation report).
- **UDP discovery** (`alpaca_mount/discovery.go`): port 32227, magic
  `alpacadiscovery1`, suppressed while the mount reports an error state.

### 9.2 Web UI

- `frontend/src/app.js:3` binds `window.go.ui.App`; there are **no** REST/Alpaca
  calls from the frontend (verified). The UI polls the 31 `App` methods at 1 Hz
  (`src/app.js:528`).
- The embedded `frontend/dist/index.html` is the built artifact
  (`main.go:24-25` `//go:embed all:frontend/dist`).

### 9.3 Events / audit (SQLite)

- `events` (`internal/events/`): async writer, `channelCapacity=8192`,
  `batchSize=256`, `flushInterval=100ms` (`writer.go:12-16`); schema
  **version 2** (`schema.go:16`) with per-source detail tables
  (`event_sensor_mount/eaf/fan/amb`, `event_mount_command/response`,
  `event_alpaca_command/response`).
- Only `mountproto` audits per-command/response (`mountproto/client.go:141-149`,
  `audit.go`). Accessory models record only the `Status()` sensor snapshot
  (`eaf/status.go:64-81`, `fan/status.go:76-97`, `amb/status.go:114-142`).

### 9.4 Functionality that must remain unchanged after migration

- The Alpaca REST and web JSON interfaces, device paths, numbers, names and
  error numbers.
- Focuser Temperature = `(amb + fan)/2` (cross-device, `alpaca_eaf/temperature.go`).
- Fan Switch channel set and bounds; RPM channel range derived from CAPABILITIES
  (FAN spec D6) rather than a hardcoded value.
- AMB vibration read-and-reset semantics and the 5-minute rolling history
  (cleared on disconnect / `boot_id` change per AMB spec §13.5).
- COUNTER_CHANGED ≤3 retry with fresh `expected_counter` (EAF spec §10.2).
- The button-less flashing workflows (`scripts/flash.py` JSON→CSV bootstrap).

---

## 10. Existing test coverage

**[verified]** 44 tracked `*_test.go` files: 16 under `internal/`, 28 under
`test/alpaca/`. No `_test.go` under `internal/eaf`, `internal/fan`,
`internal/alpaca_eaf`, `internal/alpaca_fan`, `internal/alpaca_amb`,
`internal/alpaca_mount/server`, `internal/ui`, or `internal/tools`.

### Reusable test doubles (all implement `go.bug.st/serial.Port`)

| Double | File:line | Purpose |
|---|---|---|
| `fakePort` | `proto/client_test.go:16` | teardown / timeout / blocked-write interruption |
| `scriptedCSVPort` | `proto/csv_test.go:18` | CSV framing + correlation + short-write |
| `singleReadPort` | `proto/csv_test.go:347` | JSON+CSV coexistence simulation |
| `scriptedPort` | `mountproto/csv_test.go:17` | MOUNT wire contract (prepends `handshakeResp`) |
| `requestPort` | `mountproto/concurrent_test.go:19` | stateful concurrent interleavings |
| `csvPort`/`queuePort`/`delayedPort` | `mount/session_test.go:17,77,244` | session lifecycle / stale-client races |

### Coverage by area

- **CSV transport** — comprehensive: `proto/csv_test.go` (23 tests) covers framing
  (fragment/CRLF/CR/NUL/oversize/truncated), `(cmd,id)` correlation, duplicate
  non-blocking, short write, transport-error separation, cancellation, ID wrap,
  malformed-result, timeout, JSON+CSV coexistence.
- **MOUNT contract** — `mountproto/csv_test.go` (21), `parse_test.go` (23),
  `query_test.go` (7), `audit_test.go` (4), `concurrent_test.go` (3).
- **Session lifecycle** — `mount/session_test.go` (8) and `mount/state_test.go`
  (6) cover handshake-required invalidation, `boot_id` restart detection,
  stale-client guards.
- **Accessory (JSON)** — only `eafproto/client_test.go` (2: `buildRequest` wire
  shape, `parseError`). **No** tests for accessory state/action/control decoding,
  session/handshake, detection, transport, or the eaf/fan/amb models.
- **Alpaca** — `alpaca_mount/errors_test.go` (5) + `properties_test.go` (1) only;
  the accessory Alpaca servers have no unit tests.
- **Integration** — `test/alpaca` (build tag `integration`, mount-only,
  hardware-gated): connection/identity, goto (incl. meridian/limits/guide/
  tracking/sequences/sites/speed/time), manual MoveAxis, tracking, guide, stop,
  park, reference/home, config/site/time, DeviceState V4, validation, resilience,
  concurrency, long session, network. Several cases are `t.Skip`ped (they need
  firmware debug REST endpoints or physical axis reads not exposed via Alpaca).

### Gaps relevant to the migration

1. No accessory CSV code or tests (expected — migration not started).
2. No accessory session-lifecycle tests (handshake, `boot_id`, reconnect).
3. No tests for the accessory models or their Alpaca servers.
4. No fuzz targets for the CSV grammar (high-value for a protocol migration).

---

## 11. Baseline validation results

**[verified]** Executed on macOS `darwin/arm64`, Go `1.25.0`:

```sh
go test ./...                    # PASS — 7 packages with tests "ok"; exit 0
go test -race ./internal/...     # PASS — all ok, no races; exit 0
go build ./...                   # PASS — exit 0
```

Package results (`go test ./...`): `alpaca_mount`, `amb`, `eafproto`, `events`,
`mount`, `mountproto`, `proto` all `ok`; `main`, `alpaca_amb`, `alpaca_eaf`,
`alpaca_fan`, `alpaca_mount/server`, `eaf`, `fan`, `tools/env`, `tools/logx`,
`ui` have no test files. No failures, no races. (Exact per-package test-function
counts are enumerated in §10; ~114 internal test functions + ~104 integration
test functions, several of the latter `t.Skip`ped.)

---

## 12. Identified risks and blockers

**Blockers (verified):**

1. **FAN/AMB firmware already speak CSV; the gateway does not.** A freshly-flashed
   FAN or AMB cannot be driven by the current JSON `eafproto`. The gateway
   accessory migration is the critical path for these two devices.
2. ~~**EAF firmware is still JSON.**~~ — **superseded (see §25–§31):** the EAF
   firmware has migrated to CSV, so the gateway EAF client can be built against a
   real CSV device. The remaining gate is owner sign-off, not a missing firmware.

**Functional risks:**

3. **No accessory session lifecycle.** `eafproto` has no handshake, `boot_id`
   validation, `HANDSHAKE_REQUIRED` invalidation, or restart detection; the mount
   model pattern (`mount.go:219-223,272-305`) must be replicated for each
   accessory.
4. **String→numeric result-code migration.** `eafproto.Error.Code` is a string and
   there is **no** centralised string-code→Alpaca-error map; the accessory CSV
   result codes (EAF §6, FAN §9, AMB §8) must be introduced and mapped to the
   existing Alpaca error numbers.
5. **`boot_id` representation** — CSV `boot_id` is a decimal u32; the legacy JSON
   was an 8-hex string. Preserved losslessly by formatting the u32 as 8-hex
   (`%08x`) at the model boundary, keeping the external string form and the
   SQLite `TEXT` columns unchanged (no schema migration — AUD02).
6. **Detection switch.** Accessory detection must move from JSON `capabilities` to
   the CSV `HANDSHAKE`, including the mixed JSON/CSV coexistence sequence
   (AMB spec §13.3: close/reopen between framing switches; wrong-identity or
   incompatible CSV responses must never trigger a JSON probe).
7. **No accessory audit.** Accessory command/response events are absent; the
   `RoundTripAudited` pattern (`mountproto/client.go:200-216`) must be adopted if
   parity with the mount audit is wanted.
8. **No auto-reconnect** in any model (mount or accessory) — E226. This is
   existing behavior, flagged for an owner decision, and is orthogonal to the CSV
   migration.
9. **Known gateway defects the specs already require fixing** (EAF §10): optimistic
   position assignment, stale `delta` across `COUNTER_CHANGED`, unsynchronised
   `MoveBy` read-modify-write, hardcoded `maxStep`/`maxIncrement`.
10. **Inconsistent sensor-unavailable mapping:** `fan.ErrUnavailable` → 1027 vs
    `amb.ErrUnavailable` → 1024.

**Lower-severity observations:**

11. `eafproto.Open` (configured-port path) bypasses the handshake and accepts a
    wrong device blindly.
12. Doc/code mismatches: vibration history is 5 min, not 2 min; `mirror.go`
    comment claims 1024 while the code maps to 1027.
13. Hardcoded Alpaca identity strings (`"BFT - *"`) rather than the capabilities
    `name`.
14. No accessory unit tests exist yet (expected, but the migration must add them
    per each device spec's validation plan).

---

## 13. Preliminary conclusions

1. **One shared CSV transport already exists and is corrected** — `proto.CSVClient`
   (`internal/proto/csv.go`) fixes E159/E160/E161 and is device-independent. It is
   the transport for all four devices; the JSON `proto.Client` remains only for
   EAF/FAN/AMB until they migrate.
2. **`mountproto` is the reference implementation** for a CSV device contract.
   The migration adds three sibling catalogs (EAF commands `0,1,2,10,17,18,21,22`;
   FAN `0,1,2,3,4,5,7,17`; AMB `0,2,3,4,5,17,24`) that reuse `proto.CSVClient` and
   the `mountproto/parse.go` strict numeric/text parsers, plus a handshake with
   `device_type==1` and the matching `device_id`.
3. **The accessory models** must gain the mount model's session lifecycle:
   handshake on connect/reconnect, `boot_id` restart detection, `HANDSHAKE_REQUIRED`
   invalidation — while preserving their external contracts (§9.4).
4. **Sequencing (from the specs):** the shared CSV transport is already landed
   (D8 satisfied by the mount migration). The FAN/AMB firmware already speak CSV,
   so the gateway FAN/AMB clients are the immediate need; EAF is blocked on its
   own firmware.
5. **No second CSV transport, no new framework, no dependency injection** — the
   migration is a set of per-device catalogs and model updates on top of the
   existing, validated transport.

---

# Phase 2 — Protocol Contract and Gap Analysis

This section extends the Phase 1 audit with the contract comparison between the
approved CSV specifications and the current JSON implementations. It is
documentation/analysis only. Contract precedence applied throughout: **(1)
explicit owner decisions, (2) approved specifications, (3) implementation, (4)
tests.** Specifications are not modified to match implementation behaviour.

---

## 14. Normative document inventory and revisions

Repository states recorded at the time of this Phase 2 pass. `mount_panel` shows
one untracked file — this audit document itself; no code is modified.

| Repository | Branch | HEAD | Working tree |
|---|---|---|---|
| `mount_panel` | `unificacion` | `afb3b7c` ("CSV Mount Panel") | 1 untracked (this doc) |
| `mount_firmware` | `main` | `6d832a5` ("Docs") | 1 dirty |
| `eaf_firmware` | `main` | `a8ecda8` ("Docs") | clean |
| `fan_firmware` | `main` | `460d582` ("CVS protocol") | clean |
| `amb_firmware` | `main` | `69b4edf` ("CSV Protocol (#1)") | clean |

Normative documents and their **documented approval status** (uncertainty
reported where the header and the decisions section disagree):

| Document | Status (as written) | Confidence |
|---|---|---|
| `mount_firmware/docs/specifications/PROTO01_COMMON.md` | "finalized common contract … single normative source" (line 3) | **Approved / normative** |
| `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md` | §15 "Approved decisions (resolved) … approved with the following decisions, all final … No open owner decisions remain"; header line 3 still reads "consolidated baseline for owner approval" (stale header) | **Approved** (owner acceptance recorded in `PROTO01_validation_report.md` "PROTO01.4 — accepted by the owner") |
| `eaf_firmware/docs/specifications/PROTO01_SPECIFICATION.md` | ~~"finalized for owner approval"~~ — **superseded** by HEAD `a4cee98`; the header now reads "implemented in the firmware, flashing scripts and host test suite" and the three "Remaining decisions" are resolved (F7/F8 committed, `firmware_version` macro introduced, `fault` mapping is gateway-side) | **Superseded** — re-verified in §25–§31 (see the readiness verdict) |
| `fan_firmware/docs/specifications/PROTO01_SPECIFICATION.md` | "consolidated specification with owner-approved decisions" (line 3); §16 D1–D19 "final contracts" | **Owner decisions approved**; §17 lists 3 "Remaining genuinely unresolved technical items" |
| `amb_firmware/docs/specifications/PROTO01_SPECIFICATION.md` | "owner decisions A–I approved (§15)" (line 3) but line 6 "no implementation … until the consolidated specification is approved"; §15 "Approved decisions (resolved, not to be reopened)" | **Owner decisions A–I approved**; full-spec approval wording is ambiguous (flagged) |

**Uncertainty call-outs:** the EAF spec is explicitly *not* approved yet and its
command catalog must be treated as a proposal until signed off. The AMB spec's
header ("until the consolidated specification is approved") is in tension with
its own §15 ("resolved, not to be reopened"); treat the decisions as approved but
do not assume the document's final text is frozen.

---

## 15. Common protocol compliance analysis

Compliance of the existing gateway CSV infrastructure against
`PROTO01_COMMON.md`. The shared transport is `internal/proto/csv.go`
(`CSVClient`); the strict parsers live in `internal/mountproto/parse.go`. Status
legend: **OK** = device-independent and present; **OK\*** = present but currently
MOUNT-scoped; **GAP** = present only as a MOUNT model behaviour, not reusable
as-is; **N/A** = not applicable to the accessories' fixed-arity, no-empty-field
catalogs.

| # | PROTO01_COMMON requirement | Gateway status | Evidence |
|---|---|---|---|
| 1 | Framing (LF/CRLF/CR/NUL/over-long) | **OK** | `csv.go:308-358` `csvLineScanner`; `:351` `emitTruncated` |
| 2 | Payload limit `PROTO_MAX_LINE = 512` | **OK** | `csv.go:17` `CSVMaxLine`; enforced outbound `:231` |
| 3 | Numeric field limit `PROTO_CSV_MAX_NUM = 24` | **OK** | `csv.go:404` `csvMaxNum`; `parse.go:318` `numericWidth` |
| 4 | Restricted CSV grammar (no `+`/exp/`.5`/`1.`/nan/inf) | **OK** | `parse.go:282-315` `strictFloat`, `:245-277` `strictUint`/`strictInt` |
| 5 | Handshake (cmd 0, equality-only proto) | **OK\*** | `mountproto/client.go:62-125` `handshake` (hardcodes `device_type==0`) |
| 6 | Device type / device ID | **OK\*** | `client.go:33` `knownDeviceIDs`, `:100-111`; accessories need `device_type==1` + `device_id` |
| 7 | Protocol version handling (report both on mismatch) | **OK** | `client.go:71-80,97-99` |
| 8 | Result codes (common `0-4` + domain) | **OK\*** | `cmd.go:32-74` `resultNames` (mount catalog); accessories need their own |
| 9 | Request ID lifecycle (nonzero increasing, wrap fails) | **OK** | `csv.go:106-112` `NextID` |
| 10 | Correlation keyed on `(cmd,id)` | **OK** | `csv.go:23-26` `csvKey`, `:160-173` `dispatch` |
| 11 | Session invalidation (`HANDSHAKE_REQUIRED`, disconnect, boot change) | **GAP** | mount model only: `mount/mount.go:219-223,272-305`; absent in `eafproto`/accessory models |
| 12 | Boot ID handling (incl. a legitimate zero) | **GAP** | mount `bootIDSet` flag `mount.go:41,154`; accessories store a string once and never compare |
| 13 | Text encoding (percent-decode, strict UTF-8, control bytes, decoded bounds) | **OK** | `parse.go:411-463` `decodeText`/`validateText` |
| 14 | Nullable / empty fields | **OK** | empty fields preserved by `strings.Split`/`Join`; legality per schema. Accessory telemetry uses fixed padding + validity flags, never empty fields (AMB §5, FAN §6.2.1) — a padding value must never reach a consumer as a measurement |
| 15 | Timeout & cancellation (distinct transport errors) | **OK** | `csv.go:254-300` |
| 16 | Recovery (resync, teardown, no fabricated response) | **OK** | `csv.go:180-187` `fail`, `:351-358` |
| 17 | Non-blocking duplicate/stale discard | **OK** | `csv.go:168-173` (E159) |
| 18 | Checked short writes | **OK** | `csv.go:262-266` (E161) |

**Common-protocol requirements that the gateway cannot currently support:** none
at the transport level. The gaps are entirely in the per-device layer — accessory
command catalogs, accessory session lifecycle, accessory audit, and the string→
numeric result-code migration. The shared transport already satisfies every
common requirement; no transport work is needed.

**Demonstrated defects vs. potential incompatibilities:**

- *Demonstrated (already known, MOUNT-side, fixed in the CSV path):* E159/E160/
  E161 were fixed in `csv.go`; they remain **unfixed in the JSON path**
  (`proto/client.go:142` blocking dispatch, `:148-163` fabricated `failAll`
  response, `:210` ignored short write). The JSON path is being retired, so this
  is a non-blocking legacy concern for the accessories until they migrate.
- *Potential incompatibility (accessory-specific, not a transport defect):* the
  accessories have no session lifecycle, no audit hook, string result codes, and a
  string `boot_id`. These are per-device work, not common-protocol gaps.

---

## 16. EAF command matrix and gap analysis

### 16.1 Command matrix (derived from EAF spec §5–§8; **see §25–§31 for the current approval/implementation status**)

Identity: `proto=2`, `device_type=1`, `device_id="eaf"`, `firmware_version` (build
value, currently `"0.1.0"`), `boot_id` decimal u32. Enums: `state` {0 ready, 1
busy, 2 disabled, 3 error}; `fault` {0 none, 1 recoverable, 2 latched};
`op_status` {0 idle, 1 running, 2 completed, 3 cancelled, 4 failed} (§7.2).
Capability `flags` bitfield (§7.3): `relative_move`(0) `signed_counter`(1)
`stop`(2) `enable`(3) `local_buttons`(4, =1) `tmc_uart`(5) `encoder`(6=0)
`home_sensor`(7=0) `temp_comp`(8=0); value `63`.

| # | Command | Request (arity) | Success fields | Cache | Result codes |
|---|---|---|---|---|---|
| 0 | HANDSHAKE | 1 `client_proto` | 5 `proto,device_type,device_id,firmware_version,boot_id` | no | 0; 3 `INCOMPATIBLE_PROTOCOL` (+proto) |
| 1 | CAPABILITIES | 0 | 8 `name,flags,microsteps,max_speed_hz,reference_position,max_travel_steps,min_counter,max_counter` | no | 0; 1; 2 |
| 2 | STATE | 0 | 9 `boot_id,state,counter_steps,counter_valid,enabled,power,driver_ok,fault,op_status` | no | 0; 1; 2 |
| 10 | STOP | 0 | 0 | yes | 0; 13 `ERROR_STATE` |
| 17 | RESET | 0 | 0 | yes | 0; 4 `INTERNAL` |
| 18 | MOVE | 2 `delta_steps,expected_counter` | 0 | yes | 0; 13; 18 `OUT_OF_RANGE`; 20 `BUSY`; 30 `DISABLED`; 31 `COUNTER_CHANGED` |
| 21 | ENABLE | 1 `enabled` | 0 | yes | 0; 1; 2 |
| 22 | BOOTLOADER | 0 | 0 | yes | 0; 4 `INTERNAL` |

Field types/ranges: `microsteps` uint (=16); `max_speed_hz` uint (=1000);
`reference_position` int64 (=100000); `max_travel_steps` uint (=100000);
`min_counter`/`max_counter` int64 (0 / 200000); `counter_steps` int64 (exact);
`delta_steps` int64, `|delta| ≤ 4294967295`; `expected_counter` int64 (required);
`enabled`, `counter_valid`, `power`, `driver_ok` ∈ {0,1}.

### 16.2 Corresponding Go client methods and consumers

| Command | Existing Go method | Consumers | Required change |
|---|---|---|---|
| 0 HANDSHAKE | *none* (`eafproto.Open` does no handshake, `client.go:27-33`) | detection | add CSV handshake (new `eafproto` CSV client) |
| 1 CAPABILITIES | `eafproto.Capabilities` → `Detect` | `eaf.tryConnect` | parse 8 fields; replace `AccessoryCaps.Focuser`; limits become authoritative (`min_counter`/`max_counter`) |
| 2 STATE | `eafproto.StateFocuser` + `eafproto.StateDevice` | `eaf.Status`, `Position`, `IsMoving`, `MoveBy` | collapse two JSON reads into one STATE; drop `state/device` + `state/focuser` split |
| 10 STOP | `eafproto.FocuserStop` | `eaf.Stop` | numeric result; no success payload |
| 17 RESET | *none in gateway* | — | ops/manual; no auto-retry |
| 18 MOVE | `eafproto.FocuserMove` | `eaf.MoveBy` | numeric results incl. `COUNTER_CHANGED`(31) → ≤3 retry |
| 21 ENABLE | `eafproto.FocuserSetEnabled` | `eaf.SetEnabled` | numeric result |
| 22 BOOTLOADER | *none in gateway* | `scripts/flash.py` (JSON→CSV) | flashing path; no auto-retry |

### 16.3 Functional gap analysis (EAF)

- **Absolute int64 STEP counter** — `counter_steps` is exact and authoritative.
  The gateway currently **optimistically assigns** `position = resp.TargetCounter`
  on MOVE acceptance (`eaf/focuser.go:34-42`); the spec §10.1 requires Position to
  always be the last firmware-reported `counter_steps` (read from STATE). **[defect,
  must fix]**
- **Position validity** — `counter_valid` is carried in STATE; the gateway caches
  `positionValid` and refreshes it from `Status()` (`eaf/status.go:58-61`). CSV
  keeps this as a STATE boolean. No change in semantics; the cache must be seeded
  from the single STATE, not two requests.
- **Reference declaration on enable** — `ENABLE enabled=1` re-declares
  `counter_steps = MOTORS_REFERENCE_POSITION` and sets `counter_valid=true` (spec
  §5.5). The gateway does not assert this; it must re-read STATE after ENABLE.
  Semantics preserved; no new API.
- **Travel limits** — hardcoded `maxStep=200000` / `maxIncrement=100000`
  (`eaf/position.go:9-12`). The spec §10.3 removes the `maxIncrement` cap and
  derives `MaxStep = max_counter` and `MaxIncrement = max_counter − min_counter`
  from CAPABILITIES. **[defect + derivation change]**
- **Relative movement + expected_counter** — `MoveBy` re-reads the counter and
  retries ≤3 on `COUNTER_CHANGED` (`eaf/focuser.go:21-57`). Correct policy, but the
  spec §10.2 additionally requires `MoveTo` to **preserve the absolute destination**
  across retries (recompute `delta` from a fresh counter each attempt) — the current
  `MoveTo` computes `delta` once (`eaf/position.go:69-88`). **[defect, must fix]**
- **Operation identity/state** — `op_status` (idle/running/completed/cancelled/
  failed) maps to the current `FocuserState.OpStatus`. The move-response `op_id`
  and per-move status fields are dropped (spec §5.8). `IsMoving` must be `state==1`
  (a live STATE read), never derived from a cached response (`eaf/position.go:91-101`).
- **STOP / ENABLE / driver faults / external power** — `power` (external 12 V) and
  `driver_ok` and `fault` (0/1/2) are STATE fields. **Open decision (EAF §15 item
  2):** how `fault` maps to the gateway's `Status.Health` string
  (`eaf/status.go:43` currently reads `DeviceState.Health`). `driver_ok` → the
  existing `FocuserView.DriverOK`; `power` → the existing `Status.Power`.
- **Restart / bootloader** — never auto-retry after an ambiguous outcome (§11);
  RESET → re-handshake + `boot_id`; BOOTLOADER → ROM detection.
- **Fields that may be empty** — none: EAF fields are all numeric/boolean (no text
  except identity in the handshake). Absence is not used to signal nullability for
  EAF (contrast FAN/AMB, which use fixed padding). So the Go decoder must reject
  empty mandatory fields (as `mountproto` already does), never substitute a zero.
- **Alpaca Focuser compatibility** — preserved: `MaxStep`/`MaxIncrement` come from
  CAPABILITIES; `Temperature` remains the `(amb + fan)/2` derivation
  (`alpaca_eaf/temperature.go:22-36`); `Position`/`IsMoving` read STATE;
  `Move`/`Halt` map numeric results (§6). No external contract change.

---

## 17. FAN command matrix and gap analysis

### 17.1 Command matrix (derived from FAN spec §6–§9; owner decisions D1–D19 approved)

Identity: `proto=2`, `device_type=1`, `device_id="fan"`, `firmware_version="0.1.0"`,
`boot_id` decimal u32. Enums: `mode` {0 off, 1 auto, 2 manual} (§7.2);
`reset_reason` {0 power_on, 1 software, 2 panic, 3 brownout, 4 watchdog, 5 usb, 6
unknown} (§7.3). Capability `flags` (§6.1): `rpm`(0) `mirror_sensor`(1) `reset`(2)
`bootloader`(3); `bft`→13, `stella`→15.

| # | Command | Request | Success fields | Cache | Result codes |
|---|---|---|---|---|---|
| 0 | HANDSHAKE | 1 `client_proto` | 5 (identity) | no | 0; 3 (+proto) |
| 1 | CAPABILITIES | 0 | 6 `name,speed_min,speed_max,rpm_min,rpm_max,flags` | no | 0; 1; 2 |
| 2 | STATE | 0 | 12 `boot_id,mode,power,speed,manual_speed,rpm,mirror_valid,mirror_c,sensor_present,reset_reason,config_rev,uptime_ms` | no | 0; 13 `ERROR_STATE` (pending apply failure) |
| 3 | CONFIG_GET | 0 | 1 `config_rev` | no | 0; 1; 2 |
| 4 | MODE | 1 `mode` | 0 | no (naturally idempotent) | 0; 1; 2 |
| 5 | SPEED | 1 `speed` | 0 | no | 0; 18 `OUT_OF_RANGE`; 1; 2 |
| 7 | BOOTLOADER | 0 | 0 | yes | 0; 13; 20 `BUSY`; 1; 2 |
| 17 | RESET | 0 | 0 | yes | 0; 13; 20 `BUSY`; 1; 2 |

Field ranges: `speed_min`=1, `speed_max`=100; `rpm_min`=450, `rpm_max`=2200;
`speed` uint 0..100; `manual_speed` uint 1..100; `rpm` uint 0/450..2200;
`mirror_c` float 2 decimals (placeholder `0.00` when `mirror_valid=0`, §6.2.1);
`config_rev` uint (always 0 today); `uptime_ms` u64. Id 6 unassigned (not reused).

### 17.2 Corresponding Go methods and consumers

| Command | Existing Go method | Consumers | Required change |
|---|---|---|---|
| 0 HANDSHAKE | none | detection | CSV handshake |
| 1 CAPABILITIES | `eafproto.Capabilities` | `fan.tryConnect` | parse 6 fields; RPM/Speed ranges derived from caps (D6) |
| 2 STATE | `StateDevice` + `StateFan` + `StateEnvironment` | `fan.Status`, `FanPower`/`FanSpeed`/`FanRPM`, `MirrorTemperature` | collapse three JSON reads into one STATE |
| 3 CONFIG_GET | *none* (`config/get` mock unused) | — | keep id; `config_rev` only |
| 4 MODE | `FanSetMode` | `fan.SetFanMode`, Alpaca `setSwitch` | numeric enum |
| 5 SPEED | `FanSetSpeed` | `fan.SetFanSpeed`, Alpaca `setSwitchValue` | numeric range |
| 7 BOOTLOADER | none | `scripts/flash.py` | CSV flashing; no auto-retry |
| 17 RESET | none (mount's reset is separate) | — | ops/manual; no auto-retry |

### 17.3 Functional gap analysis (FAN)

- **OFF/AUTO/MANUAL modes** — `mode` enum preserved; the gateway's `FanView.Mode`
  string maps from the enum (`off`/`auto`/`manual`). D9: AUTO runs 100 % PWM (user
  speed 100) for the first 45 min, then 20 % (user speed 1); the gateway reports
  the value verbatim and changes nothing.
- **Manual vs effective speed** — `manual_speed` (remembered, default 60, D14) is
  distinct from `speed` (effective user speed 0..100). Both carried; the gateway's
  `FanView.Speed`/`ManualSpeed` map directly. No conflict.
- **Power state** — STATE `power` is the relay (`mode ≠ OFF`). The gateway has
  **two** "Power" surfaces: `Status.Power` (`DeviceState.PowerExternalPresent`)
  and `FanView.Power` (`FanState.Power`, relay). After migration `FanView.Power`
  ← STATE `power`. `Status.Power` maps to `DeviceState.PowerExternalPresent`,
  which the **fan firmware never emitted** — the legacy `state_device`
  (`fan_firmware@76fbb0d`, `main/proto/proto_state.c`) serialises only
  `health:"ok"`, `fan_mode`, `reset_reason`, `faults:[]` — so `Status.Power` is
  already `false` today and has **no authorized D3 constant** to reconstruct from
  (AUD03).
- **RPM semantics** — theoretical estimate (`0` off / `450..2200` running), never
  measured (no tachometer wired yet); `0` means "off", not "unavailable" (§6.2).
  The Alpaca RPM range is `0..rpm_max` from CAPABILITIES (D6), **not** the current
  hardcoded `100000` — a change required in `alpaca_fan/switch.go`. `FanRPM()`
  returns `-1` on nil (`fan/control.go:74`); after migration `rpm` is always
  present, so the `nil` case disappears.
- **Mirror temperature** — `mirror_valid` gates `mirror_c`; a placeholder `0.00`
  is **never** a reading. `fan.MirrorTemperature()` must return `ErrUnavailable`
  when `mirror_valid=0` (preserved). **[stale-comment defect]** `mirror.go:5-7`
  claims Alpaca 1024 but the code maps to 1027 (`alpaca_fan/switch.go:56-74`); the
  spec records 1027 as authoritative (FAN §6.2.1).
- **Sensor availability/health** — `sensor_present` (hardware detected, runtime)
  vs `mirror_valid` (valid cached reading) vs `has_temperature_sensor` (build-time
  profile, D15/D18). `sensor_present` is a valid configuration when absent, never a
  fault; the gateway must not derive a health policy from it (F14).
- **Local button** — handled in firmware (`buttons.c`); `local_buttons` is not a
  FAN capability flag on the wire (the FAN flags are rpm/mirror_sensor/reset/
  bootloader). No gateway surface.
- **Firmware-declared capabilities/limits** — `speed_min/speed_max/rpm_min/rpm_max`
  are authoritative; the gateway advertises the Alpaca Speed/RPM ranges from them
  (D6), not hardcoded values.
- **Restart/bootloader** — `RESET`/`BOOTLOADER` are deferred actions with a
  pending-action state; a second action while pending → `BUSY` (20); the ring
  replays an identical cached id (F22). Never auto-retry an ambiguous outcome
  (F15, §14.3).
- **FAN constant reconstruction (AUD03) — four-way classification**, verified
  against `fan_firmware@76fbb0d` legacy JSON:
  1. **Authorized historical constants** (emitted by legacy firmware as constants;
     D3/F14 authorize reconstructing them verbatim): `health` = `"ok"`, `faults` =
     `[]` (empty array).
  2. **Dynamic hardware states** (real, carried unchanged in the CSV STATE): `mode`,
     `power` (relay), `speed`, `manual_speed`, `rpm`, `mirror_valid`, `mirror_c`,
     `sensor_present`, `reset_reason`, `config_rev`, `uptime_ms`.
  3. **Fields never emitted by the legacy fan firmware** (present in the shared
     `eafproto.DeviceState`/`FanState` structs but always zero-value for the fan):
     `power_external_present` (→ `Status.Power` is `false` today),
     `power_available` (→ `FanView.PowerOK` is `false` today), `sensor_health`,
     `focuser_busy`, `fan_power`. These are **not** authorized D3 constants.
  4. **Fields without actual consumers** (safe to drop; no external surface):
     `fan.FanMode()`, `fan.FanManualSpeed()`, `fan.IsConnected()`,
     `EnvironmentState.MirrorAmbientDeltaC`, `EnvironmentState.MirrorDewMarginC`.
  **Do not treat `power_available` as an authorized constant** — the FAN
  specification (§3.4, §6.2) never lists it and the firmware never emitted it.
  The `FanView.PowerOK` and `Status.Power` provenance after migration is an **open
  owner decision** (§21), not a D3 reconstruction.

---

## 18. AMB command matrix and gap analysis

### 18.1 Command matrix (derived from AMB spec §5–§8; owner decisions A–I approved)

Identity: `proto=2`, `device_type=1`, `device_id="amb"`, `firmware_version="0.1.0"`,
`boot_id` decimal u32. No CAPABILITIES command (id 1 reserved, §15-C). Enums:
`health`/`sensor_health` {0 ok, 1 fault}; `reset_reason` {0..6} (§6.3); sensor
`error` {0 ok, 1 SENSOR_ABSENT, 2 SENSOR_FAULT} (§6.4); `iso_zone` {0 A, 1 B, 2 C,
3 D} (§6.5).

| # | Command | Request | Success fields | Cache | Result codes |
|---|---|---|---|---|---|
| 0 | HANDSHAKE | 1 `client_proto` | 5 (identity) | no | 0; 3 (+proto) |
| 1 | (reserved CAPABILITIES) | — | — | — | `1` `INVALID_REQUEST` |
| 2 | STATE_DEVICE | 0 | 4 `health,sensor_health,reset_reason,boot_id` | no | 0; 1; 2 |
| 3 | STATE_ENVIRONMENT | 0 | 5 `error,dew_valid,ambient_c,humidity_pct,dew_point_c` | no | 0; 1; 2 |
| 4 | STATE_VIBRATION | 0 | 20 `error,valid,sample_rate_hz,rms_x/y/z/total,accel_peak_x/y/z/total,vel_rms_x/y/z/total,vel_peak_x/y/z/total,iso_zone` | yes (full-replay) | 0; 1; 2; 4 `INTERNAL` |
| 5 | STATE_ORIENTATION | 0 | 6 `error,pitch_deg,roll_deg,ax_g,ay_g,az_g` | no | 0; 1; 2 |
| 17 | RESET | 0 | 0 | yes | 0; 1; 2; 4 |
| 24 | BOOTLOADER | 0 | 0 | yes | 0; 1; 2; 4 |

Precision/units (§11): `ambient_c`/`humidity_pct`/`dew_point_c`/`pitch_deg`/
`roll_deg` 2 decimals; `rms_*`/`accel_peak_*`/`vel_*`/`ax_g` 3 decimals; velocity
is **µm/s** on the wire; `boot_id`/`sample_rate_hz`/enums integer. Invalid numeric
fields are emitted as finite padding `0.00` and **must** be ignored (the
`error`/`valid`/`dew_valid` fields are authoritative).

### 18.2 Corresponding Go methods and consumers

| Command | Existing Go method | Consumers | Required change |
|---|---|---|---|
| 0 HANDSHAKE | none | detection | CSV handshake |
| 2 STATE_DEVICE | `eafproto.StateDevice` | `amb.Status` (`Health`,`SensorHealth`) | 0/1 enum → string; `boot_id` type change |
| 3 STATE_ENVIRONMENT | `eafproto.StateEnvironment` | `amb.Humidity`/`DewPoint`/`AmbientTemperature` | nil-mapping for padding; `error`/`dew_valid` authoritative |
| 4 STATE_VIBRATION | `eafproto.StateVibration` | `amb.Status` → `VibrationHistory` | read-and-reset; `error`/`valid` authoritative; nil-mapping |
| 5 STATE_ORIENTATION | `eafproto.StateOrientation` | `amb.Status` | nil-mapping |
| 17 RESET / 24 BOOTLOADER | none | ops + `scripts/flash.py` | no auto-retry |

### 18.3 Functional gap analysis (AMB)

- **Ambient / humidity / dew point** — 2-decimal floats. The firmware's dew-point
  computation may produce `NAN` internally (humidity ≤ 0), but it is **never
  serialised raw**: the `dew_valid` flag gates it and a non-finite value is emitted
  as finite padding `0.00` (spec §6.4, §11). The gateway's CSV decoder must still
  **reject any raw `NaN`/`Inf`** that reaches the wire (the existing `strictFloat`
  already does) — this is defence-in-depth, **not** a parser exception. A finite
  padding `0.00` with `dew_valid=0` maps to `ErrUnavailable`; a **valid zero**
  (`dew_valid=1`, `dew_point_c=0.00`) must remain distinguishable and is never
  treated as unavailable.
- **Sensor availability/health** — `error` (0/1/2) distinguishes ok / absent /
  fault; `health`/`sensor_health` (0/1) are the device-level health summary. The
  gateway's `Status.Health`/`SensorHealth` strings are derived from these enums.
- **Vibration RMS/peak, ISO, orientation** — per-axis and total values are retained
  in full (§15-G); the gateway reads only the totals + `iso_zone` today
  (`amb/status.go:83-100`) and keeps the rest unused (acceptable; wire is not
  reduced). Velocity is **µm/s on the wire**, converted to mm/s only for display
  (`amb/status.go:149-155` `umPerSToMmPerS`) — the conversion stays.
- **Nullable measurements** — `error`/`valid`/`dew_valid` are authoritative; a
  padding `0.00` must map to a `nil` Go pointer, never to a fabricated `0.0`. This
  is the same nil-semantics the JSON path already implements via `*float64`
  (`eafproto.VibrationState`), so the decoder must translate padding → nil.
- **STATE_VIBRATION read-and-reset** — the command consumes and resets the
  accumulators atomically; a retry with the same id replays the recorded payload
  **without re-consuming** (spec §7). This is a *firmware-side* idempotency guard,
  not a gateway retry strategy. The gateway's current cadence is the UI's 1 Hz
  poll (`frontend/src/app.js:528`), so each read advances one window; the migration
  must preserve that cadence by issuing one `STATE_VIBRATION` per poll tick, never
  adding an extra read (an extra read would consume a window and skew the history).
- **Vibration ownership (AUD04) — verified caller trace:** `StateVibration()` is
  called only from `Amb.Status()` (`internal/amb/status.go:83`); `Amb.Status()` is
  called only from `ui.App.EAFStatus()` (`internal/ui/app.go:259`); `EAFStatus()`
  is polled once per second by the frontend (`frontend/src/app.js:528`).
  `ui.App.VibrationHistory()` (`internal/ui/app.go:304`) reads only the local
  buffer, never the wire. **No Alpaca/HTTP path reads vibration** —
  `internal/alpaca_amb` calls only `AmbientTemperature()`/`Humidity()`/`DewPoint()`
  (`observingconditions.go`). Therefore the accumulation window has exactly **one
  consumer** today, and no simultaneous HTTP client can independently consume a
  vibration window.
  **Minimum required solution:** preserve the single-owner invariant — keep
  `STATE_VIBRATION` reads inside `Amb.Status()` only, and do **not** add a second
  reader (an Alpaca endpoint or a second poll) without first introducing a
  dedicated single-consumer owner, because two concurrent reads would split the
  read-and-reset window (the second read returns `valid=0`). No code change is
  required now; the invariant is a hard constraint for the implementation phase.
- **Preserving the measurement interval without extra reads / unsafe retries** —
  do **not** also read `STATE_VIBRATION` from any Alpaca path. Never auto-retry
  `STATE_VIBRATION` after an ambiguous timeout: the accumulators may already have
  been consumed, so a retry would lose a window (the idempotency cache replays
  only within the same session and only for the same id, and a timeout means the
  link is ambiguous). Recover by re-handshaking and continuing with the next
  window.
- **Distinguishing the four states** (required): sensor absent (`error=1`), sensor
  fault (`error=2`), no new samples (`valid=0, error=0`), and a valid zero reading
  (`valid=1`, fields may legitimately be `0.00`). The gateway must key on `error`/
  `valid`/`dew_valid`, never on whether a value is zero.
- **Restart/bootloader** — `RESET`/`BOOTLOADER` are `INTERNAL`-capable (4); never
  auto-retry after an ambiguous outcome (§13.4).

---

## 19. External contract compatibility assessment

Classification per affected model/interface. **No external Web/Alpaca contract
change is authorized** — the column marks what is *internally* required, not an
external change.

| Component | File | Classification | Notes |
|---|---|---|---|
| `proto.CSVClient` | `internal/proto/csv.go` | **No change** | shared transport is complete |
| `mountproto` (parse helpers) | `internal/mountproto/parse.go` | **No change** (reuse) | strict numeric/text parsers are device-independent |
| `eafproto` (JSON) | `internal/eafproto/*` | **Internal transport adaptation** | replaced by a CSV catalog; JSON client removed after EAF/FAN/AMB migrate |
| `eaf` model | `internal/eaf/*` | **Internal model adaptation** | handshake/`boot_id`/session; Health derivation (open decision); limits from caps; absolute-destination `MoveTo`; optimistic-position fix |
| `fan` model | `internal/fan/*` | **Internal model adaptation** | reconstruct `health`/`power` constants; RPM range from caps; `mirror_valid` gate; `PowerOK` provenance (open question) |
| `amb` model | `internal/amb/*` | **Internal model adaptation** | `boot_id` type; enum→string health; padding→nil; preserve vibration cadence |
| `alpaca_eaf` | `internal/alpaca_eaf/*` | **Internal model adaptation** | numeric result mapping; `Temperature` derivation unchanged |
| `alpaca_fan` | `internal/alpaca_fan/*` | **Internal model adaptation** | RPM range `0..rpm_max` from caps (D6); keep 5 channels |
| `alpaca_amb` | `internal/alpaca_amb/*` | **Internal model adaptation** | `ErrUnavailable` mapping preserved |
| `ui` / `frontend` | `internal/ui`, `frontend/` | **No change** (external shape preserved) | `Status` JSON fields must stay name/type-compatible |
| `events` schema | `internal/events/*` | **No change** | `boot_id TEXT` columns preserved; the CSV u32 is formatted as the legacy 8-hex string before writing (AUD02) |
| Alpaca REST + UDP discovery | `internal/alpaca_mount/*` | **No change** | device paths/numbers/names/error numbers preserved |

**Legitimate derivations from firmware data (not fabrication):** Focuser
`Temperature = (amb + fan)/2`; Alpaca `MaxIncrement`/`MaxStep`/RPM range from
CAPABILITIES; `Health`/`SensorHealth` from the fault/health enums.

**Potential external contract incompatibilities [flagged, need owner decision]:**

1. `eaf.Status.Health` currently surfaces the firmware's `"ok"` string; the EAF
   CSV STATE has no `health`, only `fault` (0/1/2). The mapping is an **open owner
   decision** (EAF §15 item 2).
2. `fan.Status.Power` (`DeviceState.PowerExternalPresent`) and
   `fan.Status.Fan.PowerOK` (`FanState.PowerAvailable`) have no field in the FAN
   CSV STATE, and **neither was ever emitted by the fan firmware** (AUD03). They
   are not authorized D3 constants to reconstruct — the owner must decide whether
   to drop them or derive them (open question 3).
3. ~~`boot_id` format change~~ **resolved (AUD02).** The CSV decimal u32 is
   formatted back to the legacy 8-hex string (`%08x`) at the model boundary, so
   the JSON `boot_id` value and the SQLite `TEXT` columns are preserved unchanged.
   No schema migration; no UI/audit consumer sees a change.

---

## 20. Firmware readiness matrix

Firmware implementation status is reported **separately** from gateway readiness.

| Device | Spec approval | Firmware CSV impl. | Firmware unit tests | Python client / CDC | Physical validation | Known unresolved defects |
|---|---|---|---|---|---|---|
| MOUNT | **Approved** (§15) | ✅ reference (`proto_csv.c`) | ✅ `test/proto_unit/test_proto.c` + `test_dispatch.c` | ✅ `test/proto/client.py` + 222-case CDC suite | ✅ three profiles (owner) | E226/E228/E231 (documented, owner) |
| EAF | **Implemented** (§25–§31) | ✅ CSV committed (`proto_csv.c`/`proto_line.c`/`proto_frame.c`/`proto_session.c`/`proto_dispatch.c` + handlers; JSON removed) | ✅ `test/host` (29) + `test/proto_unit` (89+110) + `test/transport_unit` (23) | ✅ `scripts/flash.py` CSV BOOTLOADER + `test_flash.py` (17) | ❌ none | F1/F2/F7/F8 resolved; F6 resolved in code but still listed in spec §14 |
| FAN | Owner decisions **approved** | ✅ CSV committed (`proto_csv.c`; JSON removed) | ✅ `test/proto_unit/` (dispatch/proto/fan/ds18b20/buttons/led/profile/runtime/usb_cdc) | ✅ `test/proto/client.py` + `test_csv_proto.py` + CDC suite; `scripts/csv_proto.py` | ⚠️ not recorded here | F11–F25 (spec §17: 3 unresolved) |
| AMB | Decisions A–I **approved** | ✅ CSV committed (`proto_csv.c`; JSON removed) | ✅ `test/proto_unit/test_proto.c` + `test_dispatch.c` | ⚠️ `scripts/test_flash.py`/`test_runtime.py`; **no** CDC pytest suite | ⚠️ not recorded here | AMB08–AMB15, AMB39 (spec) |

**Key conclusion:** FAN and AMB firmware are CSV-ready and unit-tested; their
gateway side was the blocker (since resolved in Phases 2–3). The EAF firmware has
now also migrated to CSV (superseding the earlier "still JSON" finding — see
§25–§31), so EAF no longer needs to migrate "both sides in lockstep" from JSON:
the firmware side is done and the gateway side (Phase 4) awaits owner
authorization.

---

## 21. Open questions

1. **EAF `fault` → `Status.Health` mapping** (EAF §14 "Remaining decisions" item 2): `"ok"`/`"power"`/
   `"fault"` or a code; latched (2) precedence over recoverable (1)? **Now
   gateway-only** — the spec states the gateway maps `fault` (`1` recoverable /
   `2` latched) to `Status.Health` with latched precedence, as part of the
   `mount_panel` migration (not a firmware decision).
2. ~~**EAF `firmware_version` macro**~~ — **resolved**: the spec records
   `EAF_FIRMWARE_VERSION` is introduced (`main/proto/proto_internal.h:15`,
   `"0.1.0"`), mirroring the mount's `MOUNT_FIRMWARE_VERSION`.
3. **FAN `Status.Power` and `FanView.PowerOK` provenance (AUD03):** both fields
   are absent from the FAN CSV STATE and were never emitted by the fan firmware
   (already `false` today). No authorized D3 constant exists to reconstruct them —
   the owner must decide whether to drop them or derive them from STATE
   `power`/`sensor_present`.
4. **FAN §17 "Remaining genuinely unresolved technical items"** (stale-comment
   1024/1027; the mount CSV transport sequencing — already satisfied; ACK
   best-effort) — confirm they are accepted.
5. **AMB consolidated-spec approval wording** ("until … approved" vs "resolved") —
   confirm the decisions are frozen.
6. ~~**`boot_id` representation**~~ — **resolved (AUD02)**: preserved as the legacy
   8-hex string via lossless `%08x` conversion of the CSV u32; no schema migration
   and no external change.
7. **EAF approval** — superseded by §25–§31: the catalog is no longer a "proposal"
   (the spec header now reads "implemented" and the firmware speaks CSV), but an
   explicit owner sign-off record is still absent; obtain it before the gateway
   EAF client ships.

## 22. Blocking contract conflicts

1. **FAN/AMB firmware already speak CSV; the gateway speaks JSON** — a freshly
   flashed FAN/AMB cannot be driven today. The gateway FAN/AMB clients are
   blocked on this audit's conclusions, not on firmware.
2. ~~**EAF spec is not approved** and EAF firmware is still JSON~~ — **superseded**:
   the EAF firmware now speaks CSV (JSON removed) and the spec header reads
   "implemented" (§25–§31). The remaining EAF gateways are an explicit owner
   sign-off and the `fault`→health mapping (item 3), not a JSON firmware.
3. **EAF `health` removal vs. the gateway's `Status.Health` surface** — an external
   contract (UI/events) currently fed by a field the approved proposal drops;
   requires the owner's `fault`→health decision (open question 1) before the UI
   contract can be preserved without a data gap.
4. **FAN `power_external_present`/`power_available` removal** — same class of
   conflict as #3 for the FAN `Status`/`FanView` surface (open question 3).

These are contract decisions, not transport work; none can be resolved by code
alone without violating "firmware as authority" or "no fabrication of data".

## 23. Recommended scope of shared infrastructure changes

Bounded to the audit's constraints (KISS/YAGNI/DRY, no redesign, no second CSV
transport):

1. **Reuse `internal/proto/csv.go` unchanged** — the CSV transport already
   satisfies every PROTO01_COMMON requirement (§15).
2. **Extract the strict parsers** (`strictUint`/`strictInt`/`strictFloat`/
   `numericWidth` + `decodeText`/`validateText`/`textField`) from
   `internal/mountproto/parse.go` into `internal/proto` (the shared transport,
   which already owns the CSV framing and the 24-byte header bound in
   `csv.go`). The accessory catalogs and `mountproto` then both use the shared
   helpers — no accessory→mount dependency and no duplication. See AUD05 (§24.2).
3. **Add three device catalogs** (e.g. `eafproto`→CSV, `fanproto`, `ambproto`)
   mirroring `mountproto`'s `client.go`/`cmd.go`/`parse` pattern: handshake with
   `device_type==1` + `device_id`, an arity table, a result-code catalog, and the
   generic `request` (Malformed/result/arity validation + audit hook).
4. **Adopt the `RoundTripAudited` audit hook** for accessories to reach audit
   parity with the mount (currently only `Status()` snapshots are recorded).
5. **Replicate the mount model's session lifecycle** (handshake on connect/
   reconnect, `boot_id` restart detection, `HANDSHAKE_REQUIRED` invalidation) in
   `eaf`/`fan`/`amb`; retire the JSON `proto.Client` once all three migrate.
6. **No changes** to `proto.CSVClient`, the Alpaca servers' external shape, the UI
   binding surface, or the event *sources* (only `boot_id` value type changes).

---

## 24. Audit review resolutions (AUD01–AUD08, REF01, REF02, PLAN01)

### 24.1 Review tracking table

Each finding is marked resolved only where the supporting evidence is cited; an
owner decision is flagged where one remains.

| Finding | Resolution | Supporting evidence | Affected sections | Owner decision needed? |
|---|---|---|---|---|
| REF01 | **Accepted** — snapshot layout + five documents | — | `docs/reference/proto01/` | No |
| REF02 | **Resolved** — full 64-char SHA-256 recorded and re-verified; upstream unchanged | full hashes in `README.md`; source==dest `cmp` | `docs/reference/proto01/README.md` | No |
| AUD01 | **Resolved** — finite wire representation clarified (raw NaN/Inf rejected by decoder; finite padding → nil; valid zero distinguishable) | AMB spec §6.4/§11; `StrictFloat` rejects NaN/Inf (`internal/proto/csvfield.go`) | §18.3 | No |
| AUD02 | **Resolved** — lossless `boot_id` conversion; **no** SQLite schema migration | `u32`↔`%08x` bijection; `boot_id TEXT` (`events/schema.go:177,190,207`) | §5, §12, §19, §21 | No |
| AUD03 | **Resolved (owner-approved)** — `power_available`/`power_external_present` were never emitted; the owner approved the compatibility policy (preserve `Status.Power`/`FanView.PowerOK` false as placeholders; `FanView.Power` = relay; reconstruct `Health`/empty `Faults`; firmware-declared limits; no fabricated zero) | legacy `state_device` (`fan_firmware@76fbb0d`) emits only `health`/`fan_mode`/`reset_reason`/`faults`; Phase 2 §4 records the approval | §17.3, §19, §21 | No (approved) |
| AUD04 | **Resolved (Phase 3)** — single vibration call path preserved and overlapping `Status()` requests serialized by a model `opMu`; no second reader added, no new polling framework. Redundant physical acquisitions across overlapping polls are still possible (serialization ≠ deduplication) and are deferred to the "Global Snapshot Caching and Firmware Load Protection" task | caller trace (`amb/status.go` → `ui/app.go:259` → 1 Hz poll) + `TestOverlappingStatusSerialize` + `TestEnvironmentReadDoesNotReadVibration` + `TestVibrationHistoryDoesNotReadWire`; see the implementation report §5.1/§5.1.1 | §18.3 | No |
| AUD05 | **Completed** — parser extraction analysis | §24.2 | §23 | No |
| AUD06 | **Resolved** — coverage matrix; Phase 1 added `TestCSVParseLinePreservesEmptyFields` + `TestCSVLineScannerMaxLineBoundary` | §24.3; `internal/proto/csv_test.go` | §15 | No |
| AUD07 | **Completed** — version compatibility clarification | §24.4 | §15 | No |
| AUD08 | **Completed (evidence-limited)** — firmware readiness from spec/commit/test-file evidence only, not physical acceptance | §20 (concrete test-suite file lists) | §20 | No |
| SHARED01 | **Resolved** — 512/513-byte payload boundary + CRLF + recovery tests added | `TestCSVLineScannerMaxLineBoundary` (extended) | `internal/proto/csv_test.go` | No |
| SHARED02 | **Resolved** — empty mandatory field rejected as a protocol error | `TestStateRejectsEmptyMandatoryField` | `internal/mountproto/parse_test.go` | No |
| SHARED03 | **Resolved** — EncodeText/DecodeText + overflow/width tests added | `TestEncodeText`/`TestTextEncodeDecodeSymmetry`/`TestDecodeTextSinglePassAndUTF8`/`TestStrict{Int,Uint}OverflowAndWidth` | `internal/proto/csvfield_test.go` | No |
| SHARED04 | **Resolved** — `csvParseUint` ≡ `StrictUint`; now delegates | grammar equivalence + unchanged correlation tests | `internal/proto/csv.go` | No |
| DOC01 | **Resolved** — review statuses separated; physical/owner left pending | §3 tracking table | implementation plan | No |
| DOC02 | **Resolved** — phase dependencies corrected (all-four physical validation before JSON removal) | §3 + §9 | implementation plan | No |
| FAN01 | **Resolved** — enum narrowing overflow; `enum` uses `StrictUint(s, 8)` | `TestStateEnumNarrowingOverflow` | `internal/fanproto/parse.go` | No |
| FAN02 | **Resolved** — complete STATE validation (ranges + mode/relay + AUTO/MANUAL speed + mirror padding/range/precision) | `TestStateSemanticValidation` | `internal/fanproto/state.go` | No |
| FAN03 | **Resolved** — CAPABILITIES range validation; running-RPM bound from session capabilities; flags forward-compatible | `TestCapabilitiesValidation`, `TestStateRpmRespectsCapabilities` | `internal/fanproto/capabilities.go`, `state.go`, `client.go` | No |
| FAN04 | **Resolved** — complete handshake validation | `TestHandshakeUnknownResult`/`…IncompatibleMalformed`/`…InvalidIdentityText`/`…BootIDZero` | `internal/fanproto/client.go` | No |
| FAN05 | **Resolved** — full init via `initSession` (caps + config_rev + initial STATE, boot_id verified; ERROR_STATE ≠ disconnect) | `TestInitSession*` (5 tests) | `internal/fan/fan.go` | No |
| FAN06 | **Resolved** — atomic session invalidation (detach in the detection critical section) + stale-client isolation | `TestFetchStateDetectsRestart*`, `TestHandshakeRequiredInvalidates`, `TestObsoleteClientDisconnectDoesNotModifySession`, `TestStaleSnapshotRejected` | `internal/fan/fan.go` | No |
| FAN07 | **Resolved** — coherent SPEED validation (NotConnected → INVALID_REQUEST → OUT_OF_RANGE) | `TestSetSpeedRepresentation`, `TestSetFanSpeed*` (4 tests) | `internal/fanproto/control.go`, `internal/fan/control.go` | No |
| FAN08 | **Resolved** — parse failures classified as ProtocolError; external error numbers verified | `TestParseErrorsAreProtocolErrors`, `TestSwitchRead/WriteHandlersNotConnected` | `internal/fanproto/client.go`, `internal/alpaca_fan/switch_test.go` | No |
| FAN09 | **Resolved** — scripted port Close unblocks Read; t.Cleanup before handshake | — | `internal/fanproto/csv_test.go`, `internal/fan/fan_test.go` | No |
| FAN10 | **Resolved** — device-specific integration coverage + Alpaca bounds; RESET/BOOTLOADER have no gateway consumer (documented) | `TestSwitchBoundsDisconnected` + FAN01–FAN08 tests | `internal/alpaca_fan/switch_test.go` | No |
| FAN03-B | **Resolved** — capability ownership (`capsMu` + copy) and validation (manual_speed/speed/rpm from session caps) | `TestCapabilitiesReturnCopy`, `TestStateRpmRespectsCapabilities`, `TestStateSemanticValidation` | `internal/fanproto/{client,capabilities,state}.go` | No |
| FAN06-B | **Resolved** — FAN-specific `opMu` serialises the complete logical operation; queued requests cannot transmit after invalidation | `TestConcurrentBootIDMismatchBlocksQueuedWrite`, `TestConcurrentHandshakeRequiredBlocksQueuedWrite`, `TestRestartPreventsSubsequentTransmit`, `TestStaleSnapshotRejected` | `internal/fan/{fan,control}.go` | No |
| FAN11 | **Resolved** — `NewForTest` no longer hardcodes `boot_id`; seams documented and scope-justified | — | `internal/fan/fan.go` | No |
| FAN12 | **Resolved** — connected mirror asserts `ErrorNumber==0` + `Value==0` (valid zero) and `1027` (unavailable); bounds against a simulated session | `TestSwitchConnectedMirrorTemperature`, `TestSwitchConnectedBounds` | `internal/alpaca_fan/switch_test.go` | No |
| FAN10 | **Resolved** — no auto-retransmit (client + model); discovery/coexistence evidenced; RESET/BOOTLOADER documented | `TestNoRetransmitOnTimeout` | `internal/fanproto/csv_test.go` | No |
| PLAN01 | **Created** | `docs/audit/PROTO01_ACCESSORIES_IMPLEMENTATION.md` | — | No (plan only; implementation not authorized) |

### 24.5 Phase 2/3 review acceptance (FAN static acceptance, AMB implementation)

- **FAN static acceptance.** The Phase 2 FAN patch passed independent static
  review. Six residual observations were deferred to Phase 5 consolidation and
  are **not** claimed verified — FAN-R01 (concurrent invalidation tests can
  strengthen the queued-operation barrier), FAN-R02 (`NewForTest`/`SetInstance`
  remain test-oriented production APIs), FAN-R03 (`TestSwitchConnectedBounds`
  proves capability getters, not complete operational-session behaviour),
  FAN-R04 (Alpaca tests should restore the previous singleton), FAN-R05
  (explicit disconnect during a blocked operation needs focused verification),
  FAN-R06 (full mixed-fleet discovery pending). See the implementation report
  §4.9.
- **AMB (Phase 3) implementation** is recorded in the implementation report §5
  (AUD04 resolution, command coverage matrix, session lifecycle, external
  compatibility, tests, validation). Independent static acceptance is **not**
  claimed before the reviewer examines the patch; physical validation and owner
  acceptance remain pending.
- **AMB static review corrections (AMB-G01–G07)** — the owner accepted the AMB
  architecture and requested seven targeted corrections (session invalidation at
  every `Status()` stage, obsolete-snapshot/history/event isolation, environmental
  semantic validation, vibration semantic validation, orientation semantic
  validation, focused session regression coverage, and documentation correction).
  The corrections and their regression tests are tabulated in the implementation
  report §5.10; the global TTL caching/firmware-load architecture is deferred
  (§5.1.1) until AMB and EAF CSV migration are complete. Independent static
  acceptance of the corrected patch is **not** claimed before re-review.
- **AMB final gateway corrections (AMB-G01-B, AMB-G02-B, retry safety)** —
  `onSessionError` now disconnects on terminal transport closure (via
  `sessionDead`/`c.Done()`) as well as `HANDSHAKE_REQUIRED`, so a terminally
  closed session is detached immediately rather than waiting for `watch()`; the
  event-publication point (atomic `t.conn == c` check + history append under `mu`)
  was documented and required no code change; and vibration retry safety is
  covered by `TestNoRetransmitOnTimeout`. See the implementation report §5.11.
- **AMB static acceptance.** Phase 3 AMB CSV gateway integration passed
  independent static review and is accepted: AMB-G01–G07, AMB-G01-B and AMB-G02-B
  accepted; vibration no-retransmission accepted for the tested scenario. Two
  non-blocking residual observations were deferred to future consolidation —
  **AMB-R01** (strengthen coverage of terminal transport closure immediately after
  a successful response and before snapshot publication) and **AMB-R02**
  (strengthen `TestNoRetransmitOnTimeout` to assert the specific timeout
  classification). Physical validation and owner final product acceptance remain
  pending; AUD04 acquisition deduplication remains deferred to the global snapshot
  caching/firmware-load protection task. Gateway migration status: MOUNT, FAN and
  AMB on CSV with static acceptance completed; EAF remains on legacy JSON and its
  integration is deferred by owner instruction. See the implementation report
  §5.12.

### 24.2 AUD05 — parser extraction analysis

The device-independent parsing code lives in `internal/mountproto/parse.go`:

- `strictUint`/`strictInt`/`strictFloat`/`numericWidth` (`parse.go:245-323`) — the
  PROTO01 numeric grammar and the inclusive 24-byte bound.
- `textField`/`decodeText`/`validateText`/`hexVal` (`parse.go:369-463`) —
  percent-encoding and strict UTF-8 / control-byte / decoded-bound text rules.
- `parseState` (`parse.go:20-240`) — the typed parse accumulator. Its core
  (`f`/`i64`/`u32`/`u64`/`i32`/`u8`/`b`) is generic; the enum maps and
  `microsteps` are mount-specific and stay in `mountproto`.

Options and assessment:

| Option | DRY | KISS | Verdict |
|---|---|---|---|
| **Extract to `internal/proto`** | ✅ single source | ✅ no new package; `proto` already owns `csvParseUint`/`csvMaxNum` (`csv.go:402-414`) | **Recommended** |
| New `internal/csvparse` package | ✅ | ⚠️ new package for ~200 lines | acceptable alternative if `proto` must stay strictly transport-only |
| Accessory catalogs import `mountproto` | ⚠️ | ❌ creates an accessory→mount dependency | rejected (violates the package-relationship rule) |
| Duplicate into each catalog | ❌ | ✅ | rejected (grammar divergence risk) |

**Recommendation:** extract the numeric grammar and the percent/text helpers into
`internal/proto` (they are CSV wire grammar, the same tier as the framing code
already there). `mountproto` and the three accessory catalogs call the shared
helpers; the existing `parse_test.go` follows the moved symbols. This is a
proposed implementation-phase change; it is **not** authorized now.

### 24.3 AUD06 — transport guarantee coverage matrix

Each PROTO01 transport guarantee mapped to its covering test (from §10 inventory).

| Guarantee (PROTO01_COMMON) | Test | File:line |
|---|---|---|
| LF/CRLF/CR framing, NUL, over-long, fragmentation | `TestCSVLineScannerFragmented/MultipleAndCRLF/OversizeAndNul/RepeatedCR/CRNotLF/DeliversTruncatedPrefix` | `proto/csv_test.go:76,91,100,216,230,491` |
| Correlation keyed on `(cmd,id)` | `TestCSVRoundTripCorrelatesCmdAndID`, `…IgnoresWrongCmdAndID` | `proto/csv_test.go:140,421` |
| Non-blocking duplicate/stale discard | `TestCSVDispatchDuplicateDoesNotBlock` | `proto/csv_test.go:159` |
| Checked short write | `TestCSVShortWriteFails` | `proto/csv_test.go:183` |
| Transport error ≠ fabricated response | `TestCSVTransportErrorIsGoError` | `proto/csv_test.go:197` |
| Timeout | `TestCSVRoundTripTimeoutFailsClient` | `proto/csv_test.go:317` |
| Cancellation (pre-write / mid-write) | `TestCSVRoundTripCancellationBeforeWrite`, `…CancellationInterruptsBlockedWrite` | `proto/csv_test.go:244,449` |
| Blocked-write interruption | `TestCSVCloseInterruptsBlockedWrite`, `…TimeoutInterruptsBlockedWrite` | `proto/csv_test.go:260,437` |
| Request-id wraparound fails session | `TestCSVNextIDWraps` | `proto/csv_test.go:285` |
| Malformed result ≠ timeout; header width bound | `TestCSVMalformedResultIsNotTimeout`, `TestCSVParseLineHeaderWidthBound` | `proto/csv_test.go:301,506` |
| JSON + CSV coexistence | `TestCSVAndJSONClientsCoexist`, `TestCSVAndJSONSimulatedCoexist` | `proto/csv_test.go:331,395` |
| Handshake identity/version/arity/device | `TestHandshake*` (identity/incompatible/wrong-arity/unrecognized-device/wrong-device-type/bad-boot-id/bounded-fw) | `mountproto/csv_test.go:84-168` |
| `HANDSHAKE_REQUIRED` → fresh handshake | `TestHandshakeRequiredThenFreshHandshake` | `mountproto/csv_test.go:353` |
| `boot_id` restart detection | `TestFetchStateDetectsRestart` | `mount/session_test.go:165` |
| Session invalidation / stale-client guard | `TestOnSessionErrorDisconnectsOnHandshakeRequired`, `TestObsoleteClientDoesNotModifySession`, `TestFetchStateIgnoresObsoleteClient` | `mount/session_test.go:146,225,306` |
| One-in-flight + monotonic ids | `TestConcurrentMonotonicIDs`, `TestConcurrentConfigSetSerialisesReadModifyWrite` | `mountproto/concurrent_test.go:140,76` |
| Strict numeric grammar / ranges | `parse_test.go` (23 tests) | `mountproto/parse_test.go:14-280` |
| Result-code mapping | `TestResultErrorMapping`; `errors_test.go` | `mountproto/csv_test.go:315`; `alpaca_mount/errors_test.go` |

**Uncovered guarantees (gaps):** the incomplete-line 1 s idle abandon (§6.1) has
no gateway-side unit test — the gateway `csvLineScanner` deliberately has no
stuck-line timer because it only ever reads complete, LF-terminated responses; the
abandon semantics are firmware-side. DTR deassert/reconnect teardown (§8) is
hardware-only and not unit-testable. These are documented, not defects.

**Phase 1 additions (AUD06):** the exact 512-byte payload boundary and the
preservation of intermediate/trailing empty fields were previously untested; Phase
1 added `TestCSVLineScannerMaxLineBoundary` (512 accepted, 513 rejected/resynced)
and `TestCSVParseLinePreservesEmptyFields` to `internal/proto/csv_test.go`. Empty
fields remain the transport's responsibility to preserve, and each command
catalog's responsibility to reject where a field is mandatory (verified by the
MOUNT range tests, which still reject empty mandatory fields).

### 24.4 AUD07 — version compatibility clarification

The number `2` is overloaded and must **not** be used as a framing discriminator:

- **JSON accessory revision** `proto:2` (`internal/eafproto/client.go:13`) — the
  legacy accessory envelope version.
- **CSV PROTO01 wire-protocol version** `proto:2` (`internal/mountproto/cmd.go:29`)
  — the PROTO01 handshake version.

The FAN spec §5.1 documents this ("two different proto=2"); the MOUNT spec's
"CSV version 2, JSON revision 1" applies only to the **mount**, not to the
accessories (whose JSON was already at revision 2).

Consequences:

- Detection keys on **framing family** (CSV = LF-terminated HANDSHAKE; JSON =
  length-prefixed), never on `proto` alone — both report `2`. This is the AMB spec
  §13.3 deterministic sequence (CSV probe first; JSON probe only on "no CSV
  evidence"; close/reopen between framing switches).
- Within a framing family, `proto` is equality-only (no ranges, no negotiation).
- The new accessory CSV clients use `proto=2` in the CSV HANDSHAKE, independent of
  the legacy JSON `proto=2`, which is retired with the JSON client.
- **`firmware_version` is identity, not a protocol gate:** it is identity
  information reported by the handshake and must **not** be compared against a
  hardcoded release string as a protocol-compatibility requirement. Only `proto`
  (equality-only, per framing family) gates compatibility.

---

*End of Phase 2 (with AUD01–AUD08, REF01, REF02, and PLAN01 review resolutions).
No production code, tests, database schema, firmware, or specifications were
modified; nothing was committed.*

---

# EAF PROTO01 readiness verification (read-only firmware audit)

Conducted 2026-12-05 against the authoritative `~/Dev/eaf_firmware` repository —
**second pass**. The first pass (recorded at HEAD `a8ecda8`) found a JSON firmware
and a "finalized for owner approval" spec; both have since changed, so this pass
re-verifies §14/§16/§20 against the current source. No firmware, gateway, test,
specification or flashing-script change was made; nothing was committed or flashed.

## 25. Repository baseline

| Item | Value |
|---|---|
| Repository | `~/Dev/eaf_firmware` |
| Branch | `main` |
| HEAD commit (full SHA) | `a4cee986f35c85ed178b63568e537fdb39d9a3cb` ("CSV Implementation") |
| Working tree | clean (`git status --porcelain` empty) |
| Implemented protocol | CSV PROTO01 (`proto=2`, `device_type=1`, `device_id="eaf"`) — JSON removed |
| Firmware version | `"0.1.0"` via `EAF_FIRMWARE_VERSION` (`main/proto/proto_internal.h:15`) |
| Specification SHA-256 | `609e99969173d0bb2f7f201059ddd8352d44d4338da1c4f5a243183743f37eb6` |
| Specification approval status | header reads "implemented in the firmware, flashing scripts and host test suite" (no explicit owner-acceptance record) |
| CSV implementation status | **Implemented** (full `main/proto/` CSV layer; `proto_json.c` gone) |

The gateway reference snapshot was **re-synchronized this pass**: it was still the
`a8ecda8` "finalized for owner approval" revision, so it was re-copied from the
authoritative source and the SHA-256 re-verified identical (`609e999…` ==
`609e999…`). The manifest (`docs/reference/proto01/README.md`) now records the
`a4cee98` commit and the new digest. The current authoritative tree is clean.

## 26. Is the "draft" designation outdated?

**Yes.** The "draft" / "finalized for owner approval" label carried by the previous
snapshot is outdated: it described HEAD `a8ecda8`, which the current HEAD
`a4cee98` ("CSV Implementation") supersedes. Concrete evidence beyond the header:

- The spec header (line 3) now reads **"implemented in the firmware, flashing
  scripts and host test suite"**, and its §14 "Remaining decisions" are all
  resolved: F7/F8 "committed in the current firmware baseline", the
  `firmware_version` macro "introduced as `EAF_FIRMWARE_VERSION`", and the
  `fault` mapping now described as gateway-side ("the gateway maps … part of the
  separate `mount_panel` migration").
- `CLAUDE.md` "Current state" records the CSV protocol as implemented
  (`proto=2`, `device_id="eaf"`, handshake/capabilities/state/stop/move/reset/
  enable/bootloader handlers), with the **gateway** migration as the outstanding
  item — not the firmware.
- `main/proto/` contains the full CSV layer (`proto_csv.c`, `proto_line.c`,
  `proto_frame.c`, `proto_session.c`, `proto_dispatch.c`, `proto_capabilities.c`,
  `proto_state.c`, `proto_action.c`, `proto_operation.c`); `proto_json.c` no
  longer exists. `PROTO_MAX_LINE = 512` (`proto_line.h:21`), the stable command
  ids `0/1/2/10/17/18/21/22` and result codes `0–4/13/18/20/30/31`
  (`proto_csv.h`), the decimal-u32 `boot_id` (`proto_session.c`), and
  `local_buttons` bit 4 → `flags = 63` (`proto_capabilities.c`) are all present.
- The host, proto-unit and transport-unit suites described in `test/README.md`
  exist and pass (§28), and the firmware compiles at HEAD (§28).

**The one caveat — approval, distinct from implementation.** The header says
"implemented", not "owner-approved". Unlike MOUNT ("accepted by the owner"),
FAN ("D1–D19 approved") and AMB ("A–I approved"), the EAF repo carries **no
explicit owner-acceptance record** (no `PROTO01_validation_report.md`). The spec
lists a set of "Owner decisions applied" (§14) — `INTERNAL=4` common, STOP→ERROR
maps to `13`, `local_buttons=true` (`flags=63`), range errors → `18`, decimal
`boot_id`, MaxIncrement alignment, MoveTo absolute-destination, STATE `fault` as
a three-value code — but these are recorded as *applied* decisions, not an
owner-signed acceptance. The "draft" designation is therefore outdated, but an
explicit sign-off is still absent and must not be assumed.

## 27. Specification versus implementation consistency

The CSV catalog (§5) is now a description of the **implemented** firmware, not a
forward contract. Verified against `main/proto/` and `main/motors/`:

| Contract area | Spec | Firmware source | Status |
|---|---|---|---|
| Framing | positional CSV, `PROTO_MAX_LINE=512` | `proto_line.h:21`, `proto_frame.c` | **verified** |
| `boot_id` | decimal uint32 | `proto_session.c` (`esp_random()`, `%lu`) | **verified** |
| Result codes | `0–4` + `13/18/20/30/31` | `proto_csv.h:30-40` | **verified** |
| `expected_counter` | required on MOVE (int64) | `proto_action.c:107-143` (arity 4; both parse int64) | **verified** |
| Idempotency cache | 8-entry + handshake gate | `proto_session.c` (`PROTO_SEEN_IDS 8`) | **verified** |
| `local_buttons` | `flags` bit 4 = 1 → `63` | `proto_capabilities.c:12-15` | **verified** |
| Handshake identity | `proto=2`, `device_type=1`, `device_id="eaf"` | `proto_dispatch.c:42-46` | **verified** |
| STATE fields (9) | `boot_id,state,counter_steps,counter_valid,enabled,power,driver_ok,fault,op_status` | `proto_state.c:37-45` | **verified** |
| `fault` 0/1/2, latched precedence | §5.2 | `proto_state.c:12-20` | **verified** |
| MOVE precedence (arity→parse→cache→magnitude→error/busy/counter/disabled/limit) | §5.3 | `proto_action.c` + `motors_transition.c` | **verified** |
| Motor F8 (atomic `expected_counter`) | §9.1 | `motors_transition.c:11-48` | **verified** |
| Motor F7 (generation at reservation) | §9.2 | `motors_move.c:61-65` (`.generation = reservation.generation`) | **verified** |
| `EAF_FIRMWARE_VERSION` macro | §14 item 3 | `proto_internal.h:15` | **verified** |
| ENABLE strict boolean + ERROR_STATE on mutex unavailable | §5.5 | `proto_action.c:179-202`; `motors_enable.c:37-39` | **verified** |
| RESET/BOOTLOADER timer check (F6) | §5.7 | `proto_action.c:66-80` (shared `proto_arm_timer`) | **resolved in code** (spec still lists F6 — §29) |

The one genuine mismatch is **F6**: the code fixes it (both RESET and BOOTLOADER
go through `proto_arm_timer`, which checks `esp_timer_start_once`), but the spec
§5.7 and §14 still describe `handle_restart` as not checking it, with stale line
references — a documentation lag, not a firmware defect (§29).

## 28. Validation evidence (executed and recorded)

All documented host software targets were executed this pass (no flashing, no
physical motion):

| Target | Command | Result |
|---|---|---|
| Host motor regression | `make -f test/host/Makefile run` | **PASS** — 29 scenarios, "ALL TESTS PASSED" |
| Host motor regression (UBSan) | `make -f test/host/Makefile ubsan` | **PASS** — 29 scenarios |
| Protocol conformance | `make -C test/proto_unit test` | **PASS** — `test_proto` 89 checks, `test_dispatch` 110 checks, 0 failures |
| Protocol conformance (UBSan) | `make -C test/proto_unit ubsan` | **PASS** — same counts |
| USB transport conformance | `make -C test/transport_unit test` | **PASS** — 23 checks, 0 failures |
| USB transport (UBSan) | `make -C test/transport_unit ubsan` | **PASS** — 23 checks |
| Flashing workflow (host) | `python3 scripts/test_flash.py` | **PASS** — 17 tests, 0 failures/errors |
| Firmware compile | `. ~/.espressif/v6.0.1/esp-idf/export.sh && idf.py build` | **PASS** — `eaf_firmware.bin` 0x42ff0 bytes, 82% app partition free |

Toolchains: host `cc` = Apple clang 17.0.0 (clang-1700.6.4.2), `-std=c11`;
firmware = ESP-IDF v6.0.1 (xtensa-esp32s3). `test/proto_unit` compiles the
production `main/proto/*.c` and asserts the complete §5.9 wire vectors for all
eight commands; `test/transport_unit` compiles the real `main/usb_cdc/*.c`.

**Not executed / not present:**

- **Physical / hardware validation — no evidence.** Nothing was flashed or moved;
  the `test/README.md` "Remaining hardware validation checklist" (5 USB/power/
  button stimulus items covering multi-core timing) is explicitly deferred and
  is **not** claimed here.
- **Python CDC test client** — the CSV `scripts/flash.py`/`enter_download.py`
  exist, but no standalone Python CDC *test* client was exercised (only the
  flashing-workflow host suite). The gateway-side CDC suite is a Phase 4
  deliverable.

## 29. Documentation inconsistencies and remaining defects

- **Spec §14 "Confirmed defects" F6** — still lists `handle_restart` as not
  checking `esp_timer_start_once` (`proto_action.c:183-199` vs `:203-223`), and
  §5.7/§11 repeat it. The code now routes both RESET and BOOTLOADER through the
  shared `proto_arm_timer` (`proto_action.c:66-80`), which checks both
  `esp_timer_create` and `esp_timer_start_once`. **Code fixed, spec lagging** — a
  spec-only correction, not a firmware defect.
- **Gateway reference snapshot was stale** — it was the `a8ecda8` "finalized for
  owner approval" revision; re-copied this pass (§25). Its "draft" label and three
  open "Remaining decisions" no longer matched the firmware.
- **`CLAUDE.md` Project definition** still says "USB CDC-ACM communication with
  JSON messages" (`CLAUDE.md:18`) while its own "Current state" section says the
  firmware now speaks CSV. A one-line doc-only correction remains in the firmware
  repo (not touched here).
- **No owner-acceptance record** — unlike MOUNT/FAN/AMB, the EAF repo has no
  `PROTO01_validation_report.md`; the spec header records "implemented", not
  "owner-approved" (§26).
- **Gateway-only decisions outstanding** (not firmware defects): `fault` →
  `Status.Health` mapping (latched precedence) and the §10 functional corrections
  (optimistic position assignment, MoveTo absolute-destination retry,
  unsynchronized MoveBy read-modify-write, hardcoded MaxIncrement) are specified
  for the `mount_panel` migration and remain to be implemented.

## 30. Gateway integration readiness verdict

**READY WITH DOCUMENTATION CORRECTIONS.**

- **Software integration readiness: READY.** The EAF firmware speaks CSV PROTO01
  (JSON removed), the spec describes the implemented contract (command catalog,
  result codes, handshake, enums, idempotency, EAF-specific semantics), and the
  host/proto/transport/flash suites pass with the firmware compiling at HEAD.
  There is now a real CSV device and a stable, implemented contract for the
  gateway `Phase 4` client to target — the two blockers recorded in the previous
  pass ("firmware still JSON", "no CSV test suite") are gone.
- **Documentation corrections required:** (1) the gateway reference snapshot was
  stale and has been re-synced (§25); (2) the firmware spec §5.7/§14 still list F6
  as an open defect though the code is fixed — a spec-only correction for the
  owner; (3) the earlier §14/§16/§20/§21/§22 rows in this audit are superseded by
  this section.
- **Approval evidence:** the spec lists a set of applied owner decisions (§14) and
  its header now records implementation, but there is **no explicit
  owner-acceptance record** comparable to MOUNT/FAN/AMB. Owner sign-off is still
  recommended before Phase 4 ships; it is a governance step, not a technical
  blocker.
- **Physical product acceptance: NOT claimed.** No hardware validation has
  occurred and none is asserted; the deferred multi-core timing checklist in
  `test/README.md` remains open.

Distinction: *software integration readiness* (CSV firmware + implemented spec +
passing suites) is established; *physical product acceptance* (hardware motion,
multi-core timing, owner acceptance) is not, and is a separate later activity.

## 31. Required owner decisions

1. **Sign off the EAF spec** — record an explicit owner acceptance (the header
   currently says "implemented", not "approved"; no acceptance record exists). If
   accepted, also update the spec to remove the stale F6 "Confirmed defect" (§29).
2. **`fault` → `Status.Health` mapping** — confirm the gateway maps `fault`
   (`1` recoverable / `2` latched) to `Status.Health` with latched precedence
   (the spec already states this as the gateway behaviour; it is a gateway
   decision).
3. **Authorize Phase 4** — approve the start of the EAF gateway CSV migration
   against the implemented contract (new `eafproto` CSV catalog
   `0,1,2,10,17,18,21,22`, handshake detection `device_type==1 && device_id=="eaf"`,
   the §10 functional corrections, and the §6 Alpaca error mapping).

**Resolution (2026-12-05).** All three are now resolved: the owner approved
**D1** (the current EAF spec) and **D2** (the exact fault→Health mapping
`0→"ok"`, `1→"power"`, `2→"fault"`, firmware-authoritative latched precedence)
and authorized the Phase 4 EAF CSV integration, which is now implemented and
validated — see the implementation report §6.2 for the full record (command
matrix, EAF-G01–EAF-G11 resolution table, validation results, remaining
limitations). The firmware spec's stale F6 "Confirmed defect" remains a
firmware-repo doc item, outside this gateway migration.

The initial Phase 4 patch then passed static review with the accepted components
preserved, and the targeted corrections **EAF-G04-B** (STOP queue behaviour),
**EAF-G05-B** (capability representation policy), **EAF-G06-B** (MOVE session
invalidation), **EAF-G08-B** (terminal transport closure), **EAF-G09-B**
(overflow-safe arithmetic), **EAF-G10-B** (local/external error mapping) and
**EAF-G12** (regression coverage) were applied and validated — see the
implementation report §6.3 for the resolution table, exact test names and
results. Independent static review of the corrected patch and physical
validation remain pending.

A further final-closure pass then closed **EAF-G05-C** (complete external
representation validation — the lower/non-negative boundary) and **EAF-G08-C**
(known terminal closure at publication boundaries), corrected the STOP comment,
and re-verified the normative reference — see the implementation report §6.4 for
the resolution table and the residual non-blocking observations EAF-R01–EAF-R04.

**Static acceptance (final).** The final EAF correction patch has passed
independent static review and **Phase 4 EAF CSV gateway integration is
accepted**: EAF-G01–EAF-G12 accepted subject to the non-blocking residuals
EAF-R01–EAF-R05 (EAF-R05 is recorded in the implementation report §6.5),
EAF-G05-C and EAF-DOC01 closed, EAF-G08-C accepted, owner decisions D1 and D2
approved. All four gateway device models are on CSV with independent static
acceptance completed. Physical validation and final owner product acceptance
remain pending; see the implementation report §6.5.

No firmware, test, specification or flashing-script change was made by this pass;
nothing was committed or flashed.
