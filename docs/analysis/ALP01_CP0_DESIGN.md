# ALP01 CP0 — Logical Alpaca Device Architecture (design)

**Status:** CP0 design accepted for progression; **CP1 (structural package migration), CP2
(common-infrastructure independence), CP3 (unified logical Switch), CP4.1 (common Alpaca HTTP
protocol compliance), CP4.2 (discovery, management and server lifecycle compliance), CP4.3 (common
device interface compliance), CP4.4 (Telescope interface compliance) and CP4.5 (Focuser interface
compliance) are complete** and awaiting independent review plus owner decisions (connection
lifecycle, UniqueID, optical properties, SiteElevation). The four adapter packages carry their target
names, the common infrastructure lives in `internal/alpaca`, the composition point is `main`, and
`alpacaswitch` exposes the owner-approved seven-channel ISwitchV3 device. §1–§2 below remain the
pre-CP1/pre-CP2 snapshots and are retained for the record. The persistent compliance register is
[`ALP01_COMPLIANCE_AUDIT.md`](ALP01_COMPLIANCE_AUDIT.md).

**Owner authorization.** The owner has approved the proposed Alpaca architectural restructuring:
the complete package-naming convention, common-infrastructure independence, and the unified
logical Switch device. ALP01 is the active development initiative.

**Scope of this checkpoint.** CP0 is inventory and design. It does **not** modify production
code, rename packages, touch firmware/protocols/frontend, implement tests, run builds/regression,
communicate with hardware, or perform Git operations. Every "current" statement below is a source
fact read from the repository at CP0 time; every "proposed"/"target" statement is a design decision
for review, not yet implemented.

---

## 1. Current architecture (source findings)

### 1.1 Package inventory

The gateway is a Wails desktop app (`main.go`) that serves Alpaca over loopback HTTP
(`127.0.0.1:11111`) alongside a GUI. The Go packages are:

| Package | Responsibility (source) |
|---|---|
| `proto` | Shared CSV serial transport: framing, `(cmd,id)` correlation, strict field grammar (`csvfield`), response accumulation (`parse.go`), CDC detection (`detect.go`), port opening, decimal `boot_id`. Device-agnostic. |
| `mountproto` / `eafproto` / `fanproto` / `ambproto` | The device message contracts (typed CSV) and handshakes. |
| `mount` / `eaf` / `fan` / `amb` | Physical device models: connection management (detect + hot-unplug), high-level operations, session-owned snapshot caches (PERF01). |
| `statecache` | Demand-driven snapshot cache (per-consumer `maxAge`, coalescing, generation invalidation). No dependencies. |
| `database` | Append-only SQLite audit log (Alpaca command/response, mount command/response, sensor readings). No dependencies. |
| `alpaca` | Shared Alpaca HTTP framework: GIN engine singleton, response envelope, param parsing, error numbers, server identity constants, request/response audit middleware. |
| `mountaplaca` | **Telescope adapter (ITelescopeV4)** *and* the composition root: HTTP server start, management endpoints, UDP discovery, `configureddevices` aggregation, and registration of the other three adapters. |
| `eafaplaca` | Focuser adapter (IFocuserV4). |
| `fanaplaca` | Switch adapter (ISwitchV3) — currently the FAN controller's switch surface. |
| `ambaplaca` | ObservingConditions adapter (V2). |
| `ui` | Wails bindings (`App`) exposing the four models. |
| `frontend` | Web assets (HTML/CSS/JS Alpine.js). |
| `deviceconn` | Remembered serial-port persistence (USB01). |

### 1.2 Current dependency graph

```
main ──────────────► database, mount, eaf, fan, amb, mountaplaca, ui

mountaplaca ───────► alpaca, mount, mountproto, gin,
                     eafaplaca, ambaplaca, fanaplaca     ◄── adapter→adapter edges

eafaplaca ─────────► alpaca, eaf, eafproto, amb, fan, gin
fanaplaca ─────────► alpaca, fan, amb, eaf, gin
ambaplaca ─────────► alpaca, amb, gin

mount   ───────────► mountproto, proto, statecache, deviceconn, database
eaf     ───────────► eafproto,   proto, statecache, deviceconn
fan     ───────────► fanproto,   proto, statecache, deviceconn
amb     ───────────► ambproto,   proto, statecache, deviceconn
mountproto/eafproto/fanproto/ambproto ──► proto
ui      ───────────► mount, eaf, fan, amb
```

### 1.3 Where each responsibility actually lives (source findings)

| Responsibility | Actual location today | Notes |
|---|---|---|
| HTTP engine singleton | `alpaca` (`engine.go`) | Already common. |
| HTTP server `Start()` / `Run` | `mountaplaca` (`router.go`) | Composition root inside a device adapter. |
| Management endpoints (`apiversions`, `description`, `configureddevices`) | `mountaplaca` (`management.go`) | Common concern inside the telescope adapter. |
| UDP discovery (32227) | `mountaplaca` (`discovery.go`) | **Depends on `mount`**: suppresses the response while the mount is in the error state. |
| `configureddevices` aggregation | `mountaplaca` (`device.go`) | The telescope adapter imports the other three adapters to assemble the inventory. |
| Request parsing / response envelope / transaction ids / error numbers | `alpaca` | Already common. |
| Audit middleware | `alpaca` (`middleware.go`) | Already common. |
| Telescope routes + handlers | `mountaplaca` | Device adapter. |
| Focuser / Switch / ObservingConditions routes + handlers | `eafaplaca` / `fanaplaca` / `ambaplaca` | Device adapters. |

Key structural findings:

1. **`mountaplaca` is both a device adapter and the composition root.** It imports the three
   accessory adapters (`eafaplaca`, `ambaplaca`, `fanaplaca`) to register their routes and to
   assemble `configuredDevices`. A device adapter should not own the global server and should not
   depend on sibling adapters.
2. **UDP discovery is coupled to the mount's operational state.** `discoveryLoop` returns without
   answering when `mount.Get().IsError()` is true. This violates the CP0 requirement that a
   physical-device failure must not suppress discovery of the complete Alpaca server.
3. **The four adapters duplicate the "common device" handlers** (`getDescription`, `getDriverInfo`,
   `getDriverVersion`, `getInterfaceVersion`, `getName`, `getSupportedActions`, and the legacy
   `commandblind/bool/string` + `action` stubs). The duplication is small and each adapter's
   `name`/`description`/`interfaceVersion` differs, so consolidation is optional (YAGNI) — flagged,
   not mandated.

---

## 2. Target architecture (proposed)

Alpaca packages represent **logical astronomical device types**, not physical firmware devices.
The target package organization is:

```
internal/alpaca           (unchanged name; expanded responsibility — the common layer)
internal/alpacatelescope  (was mountaplaca)
internal/alpacafocuser    (was eafaplaca)
internal/alpacaswitch     (was fanaplaca)
internal/alpacaweather    (was ambaplaca)
```

Physical models (`mount`, `eaf`, `fan`, `amb`) and protocol packages (`mountproto`, `eafproto`,
`fanproto`, `ambproto`, `proto`) are preserved unchanged. No compatibility aliases, duplicate
packages, or parallel implementations are introduced.

### 2.1 Target dependency graph

```
main ──────────────► database, mount, eaf, fan, amb,
                     alpaca, alpacatelescope, alpacafocuser, alpacaswitch, alpacaweather, ui

alpaca ────────────► gin, database          ◄── common layer; imports NO model and NO adapter
alpacatelescope ───► alpaca, mount, mountproto, gin
alpacafocuser ─────► alpaca, eaf, eafproto, amb, fan, gin
alpacaswitch ──────► alpaca, fan, amb, eaf, gin
alpacaweather ─────► alpaca, amb, gin

mount/eaf/fan/amb, mountproto/eafproto/fanproto/ambproto, proto, statecache, database, deviceconn ── unchanged
ui ────────────────► mount, eaf, fan, amb
```

Properties of the target graph:

- **No adapter imports another adapter.** The adapter→adapter edges
  (`mountaplaca → eafaplaca/ambaplaca/fanaplaca`) are eliminated; only the composition point
  (`main`) knows all four adapters.
- **`alpaca` depends on no device model and no device adapter.** It holds only `gin` and `database`.
- **No import cycles.** Because the adapters import `alpaca` but `alpaca` never imports them back,
  the one potential cycle (common layer ← adapter, common layer → adapter) is structurally
  impossible.

### 2.2 Logical device responsibilities

| Logical device | Package | Physical provider(s) | Standard interface |
|---|---|---|---|
| Telescope | `alpacatelescope` | `mount` | ITelescopeV4 |
| Focuser | `alpacafocuser` | `eaf` (+ `amb` + `fan` for temperature aggregation) | IFocuserV4 |
| Weather | `alpacaweather` | `amb` | ObservingConditions V2 |
| Switch | `alpacaswitch` | `fan` (+ `amb` + `eaf`, and any other applicable provider) | ISwitchV3 |

A physical firmware may feed several logical devices (e.g. `fan` feeds Switch mirror-temperature
and Focuser temperature aggregation); several firmwares may feed one logical device (the Switch).
The physical models remain the single source of hardware state, connection and cache authority —
the adapters never open their own connections or duplicate sensor acquisitions.

---

## 3. Package migration inventory (proposed)

| Current package | Target package | What moves / changes |
|---|---|---|
| `internal/mountaplaca` | `internal/alpacatelescope` | Telescope routes + handlers + identity stay; `Start()`, `initManagement`, `startDiscovery`, `configuredDevices()` move out (see §4). |
| `internal/eafaplaca` | `internal/alpacafocuser` | Rename only (also fixes the "aplaca" spelling). |
| `internal/fanaplaca` | `internal/alpacaswitch` | Rename + the unified-switch expansion (CP3). |
| `internal/ambaplaca` | `internal/alpacaweather` | Rename only; externally still `ObservingConditions`. |
| `internal/alpaca` | `internal/alpaca` (unchanged) | Gains management handlers, discovery (de-coupled), a device registry, and the serve primitive. |

File-level migration follows the repository's one-file-per-use-case convention; each `.go` file's
package clause and its importers change together in a single CP1 commit.

---

## 4. Common infrastructure relocation (proposed)

The common `alpaca` layer owns the shared communication infrastructure and must not depend on the
operational state of `mount`/`eaf`/`fan`/`amb`. It already owns the engine, envelope, params,
transaction ids, error numbers, and audit middleware. CP2 relocates the remaining pieces and
removes the mount dependency.

### 4.1 Relocation table

| Concern | Today | After CP2 |
|---|---|---|
| HTTP server `Start`/`Run` | `mountaplaca.Start` | `alpaca.Run(engine)` (serve primitive; composition stays in `main`). |
| Management handlers (`apiversions`, `description`, `configureddevices`) | `mountaplaca` | `alpaca.InitManagement(engine)`. |
| UDP discovery | `mountaplaca.discoveryLoop` | `alpaca` discovery; **the mount error-state suppression is removed** — discovery always answers. |
| Device inventory aggregation | `mountaplaca.configuredDevices` | `alpaca` device registry: each adapter's `Init` calls `alpaca.RegisterDevice(DeviceInfo{…})`; `configureddevices` reads the registry. |
| Device identity type `DeviceInfo` | `alpaca` (already) | unchanged. |

### 4.2 Composition point

The composition point is `main` (the only place that legitimately knows all four logical devices).
No plugin framework, service container, or dynamic registration is introduced — a plain
package-level registry (`RegisterDevice` + `ConfiguredDevices`) is the simplest mechanism for four
known device types. Each adapter's `Init(engine *gin.Engine)` both registers its routes and calls
`alpaca.RegisterDevice` with its own identity, so identity stays co-located with the adapter that
owns it.

Target bootstrap (illustrative):

```go
engine := alpaca.Router()
alpaca.InitManagement(engine)     // apiversions / description / configureddevices
alpacatelescope.Init(engine)      // registers ITelescopeV4 routes + RegisterDevice(...)
alpacafocuser.Init(engine)        // registers IFocuserV4   + RegisterDevice(...)
alpacaswitch.Init(engine)         // registers ISwitchV3    + RegisterDevice(...)
alpacaweather.Init(engine)        // registers OC V2       + RegisterDevice(...)
go alpaca.Run(engine)             // start discovery + serve
```

Consequences guaranteed by this shape:

- A physical device failure (e.g. the mount is unplugged or in an error state) cannot suppress
  discovery or `configureddevices`: those endpoints read only the registry and fixed constants.
- The gateway remains discoverable and exposes its complete logical inventory even when every
  physical provider is unavailable.

---

## 5. Complete Switch inventory (source findings)

### 5.1 Currently exposed channels (`fanaplaca`, `maxSwitch = 6`)

| Id | Name (Alpaca) | Provider | Semantics | Type | R/W | Min | Max | Step | Physical operation |
|---|---|---|---|---|---|---|---|---|---|
| 0 | Fan Power | `fan` | relay on = mode ≠ OFF | boolean | R/W | 0 | 1 | 1 | `SetFanMode("off"\|"manual")` (write true→manual, false→off) |
| 1 | Fan Speed | `fan` | effective PWM speed | numeric % | R/W | `SpeedMin` | `SpeedMax` (100) | 1 | `setFanSpeed` (forces MANUAL, then `SetFanSpeed`) |
| 2 | Fan RPM | `fan` | tachometer/estimate | numeric | R/O | 0 | `RpmMax` | 1 | — |
| 3 | Mirror Temperature | `fan` | mirror DS18B20 | numeric °C | R/O | −50 | 100 | 0.1 | — |
| 4 | Ambient Temperature | `amb` | SHT31 | numeric °C | R/O | −50 | 100 | 0.1 | — |
| 5 | Focuser Temperature | `eaf` | focuser DS18B20 | numeric °C | R/O | −55 | 125 | 0.1 | — |

Source details (facts, not proposals):

- Channel 0 "Fan Power" reads `fan.FanPower()` (`STATE.Power`, i.e. relay = mode ≠ OFF) and
  writes only `off`/`manual`. **The `auto` mode is unreachable over Alpaca today.**
- Channel 1 "Fan Speed" write (`setFanSpeed`) first forces `manual`, then sets speed — matching the
  firmware rule that speed is remembered (not applied) in AUTO/OFF.
- Channel bounds for speed/RPM derive from the fan's cached CAPABILITIES (`SpeedMin/Max`,
  `RpmMin/Max`), not hardcoded (FAN spec D6).
- `getSwitch` reports `value != 0` (boolean view); `getSwitchValue` reports the numeric value.
- `setSwitchName` accepts a name but does not persist it.
- The async members (`CanAsync`=false) return 1024 for `setasync`/`setasyncvalue`/
  `statechangecomplete`, but `cancelasync` validates the Id and returns OK — inconsistent.

### 5.2 Identified switch-capable hardware not currently exposed

| Capability | Provider | Source | Notes |
|---|---|---|---|
| FAN operating **mode** (off/auto/manual) | `fan` | `fanproto` mode enum {0,1,2}; `fan.SetFanMode`/`FanMode` | Not an Alpaca channel today; only the degraded bool "Fan Power" projects it. |
| Focuser driver **enable** (TMC2209 EN) | `eaf` | `eafproto` `CapFlags.Enable`; `eaf.SetEnabled` | A real writable boolean capability; no Alpaca surface today. |

No other switch capabilities were found in the firmware repositories' message contracts or the
gateway models. Vibration/orientation/humidity/dew are sensor readings, not switches.

---

## 6. Proposed unified Switch channel table (proposed — requires owner approval)

The unified logical Switch device keeps a **stable** `MaxSwitch`, identifiers, names, descriptions,
semantics, and capability bounds, independent of physical device availability (§8).

Proposed table (`MaxSwitch = 6`; channel 0 semantics migrate, channels 1–5 preserved):

| Id | Name (Alpaca) | Provider | Semantics | Type | R/W | Min | Max | Step |
|---|---|---|---|---|---|---|---|---|
| 0 | Fan Mode | `fan` | operating mode | numeric | R/W | 0 | 2 | 1 |
| 1 | Fan Speed | `fan` | effective PWM speed | numeric % | R/W | `SpeedMin` | `SpeedMax` | 1 |
| 2 | Fan RPM | `fan` | tachometer/estimate | numeric | R/O | 0 | `RpmMax` | 1 |
| 3 | Mirror Temperature | `fan` | mirror DS18B20 | numeric °C | R/O | −50 | 100 | 0.1 |
| 4 | Ambient Temperature | `amb` | SHT31 | numeric °C | R/O | −50 | 100 | 0.1 |
| 5 | Focuser Temperature | `eaf` | focuser DS18B20 | numeric °C | R/O | −55 | 125 | 0.1 |

Identifier migration (explicit):

- **Channel 0 changes meaning**: from boolean "Fan Power" to numeric "Fan Mode" (0=off, 1=auto,
  2=manual). This is an externally observable change; any saved NINA channel reference to the
  boolean "Fan Power" must be updated by the user. (Alternative below.)
- Channels 1–5 keep their identifiers, names, descriptions, and bounds.

Alternative for review (preserve the boolean channel): keep "Fan Power" as a **read-only** derived
channel (`mode != off`) at a new id and add "Fan Mode" as a writable channel, giving `MaxSwitch = 7`.
The recommendation is the 6-channel table above — it removes the redundant/ambiguous writable
"Fan Power" control (§7) and avoids a growing surface.

Decision deferred: whether to also expose the focuser driver **enable** as a writable boolean
channel (would add a 7th channel). Recommendation: defer (YAGNI; no identified client need; it is a
diagnostic/driver control, not a normal operational switch).

---

## 7. FAN three-state representation (proposed — requires owner approval)

**Actual FAN contract** (from `fanproto` and `fan`):

- Three mutually exclusive operating states, one authoritative `mode` field:
  `off` (wire 0), `auto` (wire 1), `manual` (wire 2) — `fanproto/cmd.go`.
- `Power` (relay) is derived: on = mode ≠ OFF.
- Transition rules (FAN spec §6.4/§6.5, mirrored in `fanproto/parseState`):
  - `SetMode(mode)` sets the mode directly.
  - `SetSpeed(speed)` applies immediately in MANUAL; in AUTO/OFF it is remembered only
    (`manual_speed`). The gateway's switch speed-write forces MANUAL first, then sets speed.
  - OFF ⇒ speed=0, rpm=0. AUTO ⇒ speed ∈ {1,100} (firmware hysteresis), rpm within capability
    bounds. MANUAL ⇒ speed == manual_speed, rpm within capability bounds.
- Readback: `STATE` returns `mode`, `power`, `speed` (effective), `manual_speed`, `rpm`.

**Representation.** A single numeric mode control, 0–2 with step 1:

- `0` = off, `1` = auto, `2` = manual.

This is compatible with the FAN contract (the mode is the single source of truth) and with the
ISwitchV3 standard (a numeric channel with `MinSwitchValue=0`, `MaxSwitchValue=2`, `SwitchStep=1`).
It replaces the boolean "Fan Power" control, which could only express off vs manual and therefore
could not reach `auto`.

- "Fan Speed" (channel 1) stays writable as a convenience; a write implies MANUAL and is reflected
  by the mode readback. This preserves the existing FAN business rules unchanged — no new
  transition, no mode is reachable that the firmware cannot already produce.
- No redundant independent writable control remains that can represent a contradictory state: the
  mode channel is authoritative, and the speed write is a defined transition into MANUAL, not an
  independent competing state.

**NINA usability.** NINA's Switch panel renders each channel with its `MinSwitchValue` /
`MaxSwitchValue` / `SwitchStep` and the channel name/description. A 0–2 step-1 numeric channel is
presented as a numeric/slider control; the three states' meanings (off/auto/manual) are conveyed
through `GetSwitchName` + `GetSwitchDescription`, since ISwitchV3 has no per-value labels.
Definitive confirmation of how NINA renders a 3-value numeric switch is deferred to CP7
(NINA interoperability). If the owner prefers named buttons over a numeric control, the fallback is
three boolean channels (one per mode) — but that reintroduces mutually-redundant writable controls,
so it is not recommended.

---

## 8. Physical-provider availability strategy (proposed)

The unified Switch device maintains a stable inventory and distinguishes four concepts internally:

| Concept | Source | Standard surface |
|---|---|---|
| Logical device connection | `alpacaswitch` (`Connected`) | ISwitchV3 `Connected` (client-controlled) |
| Physical provider availability | `fan.IsConnected()` / `amb.IsConnected()` / `eaf.IsConnected()` | not a standard per-channel property |
| Channel writability | configured (control vs sensor) | `CanWrite(id)` (static) |
| Actual channel value | model readback (STATE snapshot) | `GetSwitchValue(id)` / `GetSwitch(id)` |

Behavior rules:

- **Stable inventory.** `MaxSwitch`, ids, names, descriptions, and min/max/step never change with
  physical connection state. No channel is added, removed, or reordered at runtime.
- **Provider unavailable — reads.** A read for a channel whose provider is down returns an Alpaca
  error (`NotConnected`, 1031) — never a fabricated OFF or 0. The model already returns
  `errNotConnected` on a broken link; `alpacaswitch` maps it to 1031.
- **Provider unavailable — writes.** Writes to a down provider's channels are rejected (1031);
  nothing is transmitted, and nothing is replayed later. On recovery, actual values are restored
  by normal readback; no queued write is auto-executed.
- **Partial availability.** A missing provider only disables *its* channels; the other providers'
  channels stay fully operational. The logical Switch device as a whole is never reported
  disconnected because one provider is absent — `Connected` is the client's logical link, not a
  hardware aggregate.
- **`CanWrite` is not an availability flag.** Per the ISwitchV3 contract, `CanWrite(id)` reports
  whether a channel *can be written to* (a static capability: a sensor is read-only). It is kept
  stable (channels 0–1 writable, 2–5 read-only) and is not flipped by live availability — doing so
  would misuse a normative member.

**Client limitation (documented separately from the gateway guarantee).** ISwitchV3 has no
per-channel "enabled/available" property, so the gateway cannot make NINA render an individual
channel as disabled through the standard interface. The observable "unavailable" signal is NINA's
rendering of the per-channel 1031 error returned on a read of a down provider's channel. Exact NINA
rendering of that error (tooltip vs. red value vs. greyed control) is a client behavior to confirm
in CP7, and is a client limitation, not a gateway defect. The gateway's guarantee is: correct
errors, stable inventory, and no fabricated values.

---

## 9. Device identity and compatibility (analysis)

Current external identity (source constants) and the CP1 impact:

| Logical device | DeviceName | DeviceType | DeviceNumber | UniqueID | Interface version today |
|---|---|---|---|---|---|
| Telescope | `NRM TELESCOPE` | `Telescope` | 0 | `nrm-telescope` | 4 (`alpaca.InterfaceVersion`) |
| Focuser | `NRM FOCUSER` | `Focuser` | 0 | `nrm-focuser` | 4 (`alpaca.InterfaceVersion`) |
| Switch | `NRM SWITCH` | `Switch` | 0 | `nrm-switch` | 3 (hardcoded in `getInterfaceVersion`) |
| ObservingConditions | `NRM WEATHER` | `ObservingConditions` | 0 | `nrm-weather` | 2 (hardcoded) |

- **Package renaming must not change external identity.** `mountaplaca→alpacatelescope`,
  `eafaplaca→alpacafocuser`, `ambaplaca→alpacaweather`, `fanaplaca→alpacaswitch` are internal-only;
  the `DeviceName`/`DeviceType`/`DeviceNumber`/`UniqueID` constants are preserved verbatim (except
  where the owner approves an identity change — see decisions below).
- **Final identity (CP3 amendment).** The owner approved the final logical identities with simplified
  names and UniqueIDs: `NRM TELESCOPE` / `nrm-telescope`, `NRM FOCUSER` / `nrm-focuser`,
  `NRM WEATHER` / `nrm-weather`, `NRM SWITCH` / `nrm-switch`. The `-001` instance suffix was removed
  (the gateway exposes exactly one logical device per type), and the `DeviceName` dropped the
  `"NRM - "` separator for `"NRM "`. The owner accepts that existing NINA equipment profiles may need
  device reselection because of the changes, and no legacy aliases are provided.
- **Interface-version inconsistency (source finding).** Telescope/Focuser report interface version
  from `alpaca.InterfaceVersion` (4); Switch hardcodes 3; ObservingConditions hardcodes 2. The
  Switch value 3 is correct for ISwitchV3 and OC 2 is correct for ObservingConditions V2, so the
  inconsistency is only that the shared constant (4) is not the right value for the accessory
  adapters. This is a minor cleanup, not an external behavior bug (each reports its own correct
  version). Flagged for CP4.
- **Network policy.** The gateway remains loopback-only (`127.0.0.1:11111`); no change.

Any externally observable identity or channel-numbering change (channel 0 semantics, any rename of
`DeviceName`/`UniqueID`, any `MaxSwitch` change) requires owner approval.

---

## 10. Existing compliance backlog (disposition)

**Note on the "35 Alpaca audit findings".** The CP0 brief references "the previous 35 Alpaca audit
findings" as an existing register. A thorough search of `mount_panel/docs`, `mount_panel/internal`,
`mount_firmware/docs` (including the ASTRO01 audit and the GO-CP0/7.5.5 analyses) found **no
committed artifact enumerating 35 Alpaca compliance findings**; the ASTRO01 audit records five
deferred CLEAN-CP5 findings and the accessory audits record PROTO01 findings, but no 35-item
Alpaca compliance register. **Open item for the owner (Decision D-1):** supply the authoritative
35-findings register, or authorize a reconstructed backlog. Until then, the structural findings in
this document (§1.3, §10.1) are the explicit compliance backlog, classified below.

### 10.1 Source-derived compliance backlog

| # | Finding (source) | Affected package (now → target) | Class | Addressed by | Separate correction needed? |
|---|---|---|---|---|---|
| C-1 | `mountaplaca` is both adapter and composition root; imports sibling adapters | `mountaplaca` → `alpacatelescope` | structural | CP1+CP2 | No |
| C-2 | UDP discovery depends on `mount` error state (suppresses discovery) | `mountaplaca` → `alpaca` | structural + behavioral | CP2 | No (removal is the fix) |
| C-3 | Management + discovery + `configureddevices` in a device adapter | `mountaplaca` → `alpaca` | structural | CP2 | No |
| C-4 | "aplaca" spelling in four package names | all four adapters | structural | CP1 | No |
| C-5 | FAN three-state mode not exposed; "Fan Power" bool cannot reach `auto` | `fanaplaca` → `alpacaswitch` | functional | CP3 | No |
| C-6 | "Fan Power" + "Fan Speed" are two independent writable controls with overlapping/ambiguous state | `fanaplaca` → `alpacaswitch` | functional | CP3 | No |
| C-7 | Switch read errors all map to 1031; temperature-unavailable (fan `ErrUnavailable`) is 1031, while eaf/amb map the same class to 1024 | `fanaplaca` → `alpacaswitch` | normative | — | Yes (CP4) |
| C-8 | Switch async `cancelasync` returns OK despite `CanAsync`=false (inconsistent with `setasync`/`statechangecomplete`=1024) | `fanaplaca` → `alpacaswitch` | normative | — | Yes (CP4) |
| C-9 | `setSwitchName` accepts but does not persist the alias | `fanaplaca` → `alpacaswitch` | normative | — | Yes (CP4) |
| C-10 | Error-number comments drift: `NotConnected` documented as 1027 in several comments while the constant is 1031 (0x407) | `mountaplaca`, `ambaplaca`, `eafaplaca` | documentation | — | Yes (CP4, comment-only) |
| C-11 | Temperature-unavailable surfaced as 1024 (NotImplemented) — a defensible but non-obvious choice; needs a normative decision | `eafaplaca`, `ambaplaca` | normative | — | Yes (CP4) |
| C-12 | ObservingConditions `TimeSinceLastUpdate` always 0 and `putRefresh` is a no-op | `ambaplaca` → `alpacaweather` | normative | — | Yes (CP4) |
| C-13 | Interface-version reported from a shared telescope constant in some adapters vs hardcoded in others | all adapters | minor cleanup | — | Yes (CP4) |
| C-14 | "Common device" handlers duplicated across the four adapters | all adapters | DRY (optional) | CP2 (optional) | Optional — YAGNI |

Each finding's final normative disposition (and any new items from the owner's authoritative
register) is confirmed in CP4; the structural restructuring (CP1–CP3) and the normative corrections
(CP4) remain separate implementation stages — CP0–CP3 implement none of the CP4 corrections.

---

## 11. Implementation checkpoints and acceptance gates

| CP | Scope | Entry criteria | Exit criteria (acceptance gate) |
|---|---|---|---|
| **CP1** | Package restructuring + naming migration (`mountaplaca→alpacatelescope`, `eafaplaca→alpacafocuser`, `fanaplaca→alpacaswitch`, `ambaplaca→alpacaweather`) | CP0 approved | `go build ./...` + `go vet ./...` clean; `go test ./...` green; external Alpaca identity unchanged (identity constants preserved); no behavior change; owner review |
| **CP2** | Common infrastructure independence (relocate management/discovery/registry/serve to `alpaca`; remove mount discovery dependency; composition point in `main`) | CP1 accepted | `go build`/`vet`/`test` green; `configureddevices` and discovery respond with no physical device connected; no adapter→adapter imports; owner review |
| **CP3** | Unified Switch device + approved FAN mode representation (channel 0 → "Fan Mode"; stable inventory + availability strategy) | CP2 accepted; FAN representation + channel table owner-approved | `go build`/`vet`/`test` (+ race) green; switch channels return errors (never fabricated values) when a provider is down; other providers remain usable; owner review |
| **CP4** | Alpaca standards compliance corrections (the CP4-class backlog items + the owner's authoritative register) | CP3 accepted | each finding dispositioned; `go test`/`-race` green; owner review |
| **CP5** | Automated acceptance coverage and regression (Alpaca-first integration tests for the unified switch, availability, identity) | CP4 accepted | regression suite green; owner review |
| **CP6** | Official ConformU validation + controlled physical integration | CP5 accepted | ConformU report clean/reviewed; physical integration owner-confirmed |
| **CP7** | NINA interoperability | CP6 accepted | NINA binds the four logical devices; switch mode control usable; per-channel unavailability rendering confirmed |
| **CP8** | Formal closure (documentation reconciliation, ROADMAP/ADRs updated, backlog disposition finalized) | CP7 accepted | owner acceptance |

Validation policy (from the gateway rules): the agent runs the hardware-free `go build ./...`,
`go vet ./...`, `go test ./...`, `go test -race ./...` (and `node --test` when frontend changes are
involved) after implementation and before checkpoint delivery, without repeating unchanged suites.
The owner executes the complete regression suites at checkpoint acceptance and final integration.
Structural validation (CP1/CP2) is separated from behavioral change (CP3+) — the full regression
suite is reserved for the relevant validation checkpoints, not repeated on every small structural
iteration.

---

## 12. Decisions — owner approvals and deferred items

D-1 (the authoritative 35-findings register) was **resolved** in CP1: the owner supplied the
register, recorded in [`ALP01_COMPLIANCE_AUDIT.md`](ALP01_COMPLIANCE_AUDIT.md).

The owner **approved** the following CP3 decisions, which supersede the corresponding CP0 deferred
proposals and are now implemented:

| Id | Approved decision | Implemented |
|---|---|---|
| D-2 | **Fan Mode** as a discrete numeric channel 0–2 (0=OFF, 1=AUTO, 2=MANUAL), replacing the boolean "Fan Power" | channel 0 |
| D-3 | **Manual Fan Speed** as the configured `manual_speed` (not the effective `speed`), independent of mode with no implicit mode change | channel 1 |
| D-4 | **Focuser Enable** (TMC2209 EN) as writable Switch channel ID 6, reusing the existing EAF model | channel 6 |
| D-5 | **Final logical identities** (supersedes the earlier proposals): `NRM TELESCOPE` / `nrm-telescope`, `NRM FOCUSER` / `nrm-focuser`, `NRM WEATHER` / `nrm-weather`, `NRM SWITCH` / `nrm-switch`; the `-001` instance suffix and the `"NRM - "` name separator were removed | identity constants |

The owner accepts that existing NINA equipment profiles may require device reselection because of
the UniqueID/name changes.

Remaining deferred decisions (not implemented in CP3):

| Id | Deferred decision | Where |
|---|---|---|
| D-7 | Final unavailable-provider error mapping (currently 1024 for unavailable measurements) is subject to normative verification | ALP34, CP4 |
| D-8 | NINA per-channel visual disabling is not promised until actual client behavior is confirmed | ALP30, CP7 |
| D-9 | Whether to consolidate the duplicated "common device" handlers into `alpaca` (ALP40) | CP2/CP4 |

---

## 13. Non-goals and preserved behavior

- No firmware, protocol, or frontend change; no STOW01 or unrelated roadmap work.
- Preserve firmware safety authority, CDC contracts, AST01 sync, MA09 microstepping, HOME/PARK/UNPARK
  semantics, EAF external-power detection + fault propagation + DS18B20, temperature aggregation,
  historical statistics and SQLite persistence, and the existing frontend behavior.
- Do not redesign the physical device engines; the physical models remain the single source of
  hardware state, connection and cache authority.
