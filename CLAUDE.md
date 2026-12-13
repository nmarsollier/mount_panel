# mount_panel Development Rules

Keep this file in a simple format so it can be read and edited quickly.

## Sibling projects (firmware)

This gateway talks to four ESP32-S3 devices over USB CDC-ACM. Each firmware lives
in its own local repo:

- **`~/Dev/mount_firmware`** — mount firmware (three profiles: H300, BFT, Monturita). Serial protocol
  spec in `docs/specifications/PROTO01_SPECIFICATION.md` (common rules in `docs/specifications/PROTO01_COMMON.md`),
  rules in `CLAUDE.md`. It is also the **central product documentation** home for the
  firmware-owned documentation: the global ASTRO01 audit (`docs/audit/ASTRO01_AUDIT.md`),
  the PROTO01 protocol specifications (`docs/specifications/PROTO01_*`), the MA09 specification
  (`docs/specifications/MA09_SPECIFICATION.md`) and the mechanical/electronic references live
  there. The **shared product documentation** — the global roadmap (`docs/ROADMAP.md`), the
  product architecture (`docs/PRODUCT_AND_ARCHITECTURE.md`), the ADRs (`docs/adr/`) and the
  PERF01 contract (`docs/specifications/PERF01.md`) — is authoritative in this repository
  (relocated from `mount_firmware` as part of ASTRO01.9). When a
  requirement, decision, contract or investigation affects both repositories, its authoritative
  documentation is in the repository that owns it (shared docs here; firmware docs in `mount_firmware`).
- **`~/Dev/eaf_firmware`** — focuser firmware (`device_id="eaf"`). Serial protocol
  spec in `docs/PROTO01_SPECIFICATION.md`.
- **`~/Dev/fan_firmware`** — primary-mirror fan + mirror temperature firmware
  (`device_id="fan"`).
- **`~/Dev/amb_firmware`** — ambient temperature/humidity + vibration firmware
  (`device_id="amb"`).

The three accessory firmwares speak CSV (`device_type=1`, the numeric accessory
value; the mount reports `device_type=0`) and are told apart by their
`device_id`. Protocol versions are device-specific and are defined in each
firmware's own `docs/PROTO01_SPECIFICATION.md`. When firmware references are
needed — the exact message formats or what each device exposes — look there.

## Documentation

Documentation lives under `docs/` (see `docs/README.md` for navigation). The **shared product
documentation** — the canonical workflow (`docs/WORKFLOW.md`), the global roadmap
(`docs/ROADMAP.md`), the product architecture (`docs/PRODUCT_AND_ARCHITECTURE.md`), the ADRs
(`docs/adr/`) and the PERF01 contract (`docs/specifications/PERF01.md`) — is authoritative here.
Gateway-specific docs are `docs/DEVELOPMENT.md` and `docs/VALIDATION.md`. The firmware-owned
documentation (the ASTRO01 audit, the PROTO01 protocol, MA09, mechanical references) is
authoritative in `mount_firmware`; when a requirement affects both repositories or inspection of
firmware behaviour is mandatory, read the relevant central documentation.

**Placement is by component ownership, not the working directory.** Gateway-specific analyses and
design records (e.g. the GO-CP migration analysis under `docs/analysis/`) live in this repository's
`docs/`; the **shared product documentation** — the global roadmap, the product architecture, the
ADRs and the PERF01 contract — lives in this repository's `docs/`; the **firmware-owned**
documentation — the ASTRO01 audit and the protocol specifications — lives in
`mount_firmware/docs/`. Place or move documentation by who
owns it, regardless of the current working directory.

**Persistent roadmap task context.** Every planned task listed in `docs/ROADMAP.md` must maintain a
corresponding reference document under `docs/analysis/` — created during the initial analysis and
updated incrementally throughout the task, so work can resume from a fresh session. This does not
apply to minor bug fixes or small localized changes. See `docs/WORKFLOW.md` §13.1.

## Project definition

- Desktop gateway and UI for the mount (the `mount_firmware` firmware), which
  builds three profiles: H300, BFT and Monturita.
- Replaces the HTTP/Alpaca server that currently runs inside the ESP32-S3.
- Talks to the mount and the three accessory controllers (focuser, fan,
  temperature/vibration) over a **USB CDC-ACM CSV serial protocol** and exposes
  **ASCOM Alpaca** (N.I.N.A., PHD2) + a **desktop UI (Wails)**.
- The protocol specs live in the firmware: `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md`
  (shared rules in `docs/specifications/PROTO01_COMMON.md`), and each accessory firmware's own
  `docs/PROTO01_SPECIFICATION.md`; all are mirrored in `docs/reference/proto01/` here.

## Architecture

Layers, from the outside in:

```
N.I.N.A. / PHD2 ──HTTP──▶ Alpaca REST (GIN) ──┐
                                               ├─▶ Mount ──▶ MountProto ──┐
Desktop UI (Wails) ──bindings──▶ ui ───────────┘                          ├─▶ Proto (serial CDC)
                            ui ──▶ EAF  ──▶ EAFProto ─────────────────────┘
                            ui ──▶ Fan  ──▶ FanProto ─────────────────────┘
                            ui ──▶ Amb ──▶ AmbProto ─────────────────────┘
```

- **proto/** — shared serial transport: CSV line framing and a request/response
  correlator by `id` (`proto.CSVClient`), shared strict field validation
  (`csvfield`: numeric grammar, text percent-encoding), a shared response-field
  accumulator (`parse.go`: `ParseState`), shared CDC device detection
  (`detect.go`: `Detect` — serialized scan, atomic port claiming, handshake
  timeout), port opening, and shared decimal-`boot_id` handling (`BootIDHex`).
  Knows nothing about the mount or accessory message contracts. CSV is the only
  supported serial transport.
- **mountproto/** — the mount message contract: the 6 families (`capabilities`,
  `state`, `config`, `control`, `action`, `query`) as typed CSV requests, plus
  the mount handshake (device identity validation).
- **eafproto/** — the focuser message contract: typed CSV requests/responses,
  `device_type=1` (accessory); the handshake validates `device_id="eaf"`. STATE
  carries the DS18B20 temperature (`temp_valid`, `temp_c`, `sensor_fault`).
- **fanproto/** — the fan + mirror-temperature message contract: typed CSV
  requests/responses, `device_type=1`; the handshake validates `device_id="fan"`.
- **ambproto/** — the ambient/humidity/vibration message contract: typed CSV
  requests/responses, `device_type=1`; the handshake validates `device_id="amb"`.
- **mount/** — mount model: manages the connection (detection and hot-unplug
  detection; reconnection is **manual** — see E226) and translates high-level
  operations (slew, move axis, guide, track, park…) into `mountproto` calls.
  STATE and CONFIG reads go through session-owned snapshot caches with
  per-consumer freshness (PERF01).
- **eaf/** — focuser model: manages its serial link and exposes focuser
  operations to the UI. STATE reads go through a session-owned snapshot cache
  (PERF01); Position derives from the firmware STATE.
- **fan/** — fan model: manages its serial link and exposes fan and
  mirror-temperature operations to the UI. STATE reads go through a shared
  snapshot cache with a fixed freshness (PERF01).
- **amb/** — ambient/vibration model: manages its serial link and exposes
  ambient/humidity/dew/vibration readings to the UI. Four STATE snapshot caches
  with a fixed freshness (PERF01), plus a rolling 2-minute vibration history
  (for the UI chart).
- **statecache/** — demand-driven snapshot cache: per-consumer freshness
  (`maxAge`), concurrent-acquisition coalescing, and generation-based
  invalidation. Transport- and device-agnostic.
- **database/** — persistent append-only SQLite audit log (Alpaca command/response,
  mount command/response, and sensor readings), written asynchronously.
- **alpaca/** — shared Alpaca infrastructure: GIN engine singleton, response
  envelope, param parsing, error numbers, server identity, management endpoints,
  UDP discovery, the configured-device inventory, and HTTP server startup.
- **alpacatelescope/** — Alpaca REST server for the telescope: ITelescopeV4 endpoints
  (properties + methods). Translates Alpaca → `mount` → `mountproto`. `Init`
  registers the telescope routes; `Devices` exposes the telescope identity.
- **alpacafocuser/** — Alpaca REST server for the focuser: IFocuserV4 (→ `eaf` +
  `amb` + `fan`; the focuser Temperature is the average of the valid ambient,
  mirror and focuser DS18B20 readings).
- **alpacaweather/** — Alpaca REST server for the ambient controller:
  ObservingConditions V2 (→ `amb`).
- **alpacaswitch/** — unified Alpaca Switch server (ISwitchV3) consolidating the
  FAN, AMB and EAF switch capabilities into one logical device (→ `fan` + `amb` +
  `eaf`; seven channels: Fan Mode, Manual Fan Speed, Fan RPM, Mirror/Ambient/
  Focuser temperature, Focuser Enable).
- **ui/** — Wails binding (`App`): exposes `mount`, `eaf`, `fan` and `amb` to the
  desktop UI.
- **frontend/** — web assets (HTML/CSS/JS Alpine.js) served by Wails, which call
  `window.go.ui.App.*`.

## General rules

- **Architectural consistency:** architectural consistency takes precedence over local
  implementation convenience. Existing inconsistencies must not be treated as valid
  architectural precedents. Follow the canonical architecture and report deviations rather
  than perpetuating them.
- **Functional style.** Package-level functions, no methods on structs unless
  there is real state to encapsulate. One file per use case.
- **No dependency injection.** Packages are imported and used directly.
- **No interface overuse.** Don't create interfaces just for testing or
  "best practices". Only when they implement the **strategy** pattern for real.
- **No swagger, no coverage.** There are Alpaca integration tests in
  `test/alpaca` (build tag `integration`), separate from the functional code.
- **Validation during implementation.** The agent is authorized to run complete
  hardware-free Go build and regression validation — `go build ./...`,
  `go vet ./...`, `go test ./...`, `go test -race ./...`, plus frontend
  `node --test` when frontend changes are involved — and should run them when
  appropriate after implementation and before checkpoint delivery, without
  repeating suites whose sources have not changed. The incremental restriction
  (compile only the affected components, run only the directly relevant tests)
  remains in effect for **firmware C** only. The owner executes the complete
  regression suites at checkpoint acceptance and final integration; owner
  acceptance remains mandatory for checkpoint closure. Authoritative policy:
  `mount_firmware/docs/VALIDATION.md`.
- **GIN** for HTTP, following the pattern of the reference repo
  `nmarsollier/resourcesgo`: `engine` singleton in `alpaca`, an
  `Init`/`init<Endpoint>` that registers the routes + a `get<X>`/`post<X>`
  handler per endpoint.
- **Never commit or push** without explicit authorization.
- Commit only when the feature is verified and compiling.
- The source code (`.go` files) is the single source of truth.

## Code conventions

- **Language**: Go (not C++/Rust).
- **Naming**: `PascalCase` for exported types/structs, `camelCase` for functions
  and variables, `snake_case` for files.
- **One file per use case** (e.g. `find_by_id.go`, `create.go`), as in
  `resourcesgo`.
- **Alpaca errors**: endpoints always respond HTTP 200; the error goes in the
  body's `ErrorNumber` (`1024` = not implemented, `1025` = invalid value). HTTP
  status codes are not used for business errors.
- **Config**: fixed defaults — the Alpaca HTTP server binds `127.0.0.1:11111`
  (`alpaca.Host` / `alpaca.Port`), all four serial devices auto-detect, and the
  SQLite event log uses `database.DefaultDBPath()`. No runtime environment
  configuration.
- **Logging**: standard-library `log.Printf` with a severity label and component
  name (e.g. `log.Printf("WARN Mount: …")`). Persistent auditing lives in the
  `database` package, not in the logger.
- **JSON**: use `encoding/json` directly, no wrappers.
- Comments inside `.go` files are written in **English**.
- Documentation (`.md` files) is written in **English**.
- Respect: DRY - YAGNI - KISS.
- Header documentation describes the business problem or use case the function
- Only comment code when it is hard for a human to understand.
- Before any change, read the current state of the file to modify.
- Never commit or push to GitHub without explicit authorization.

## Package relationships (dependencies)

- `main` is the composition point: it registers the four logical adapters
  (`alpacatelescope`, `alpacafocuser`, `alpacaswitch`, `alpacaweather`) and assembles
  their device descriptors for `alpaca`. `alpacatelescope` → `mount` → `mountproto` →
  `proto`; each accessory server maps to its model — `alpacafocuser` → `eaf` (+ `amb` +
  `fan`), `alpacaweather` → `amb`, `alpacaswitch` → `fan` (+ `amb` + `eaf`) — and each
  model maps to its own device protocol — `eaf` → `eafproto`, `fan` → `fanproto`,
  `amb` → `ambproto` — and those → `proto` (no reverse dependencies). No logical adapter
  imports another. All four servers use `alpaca` for the shared HTTP infrastructure, and
  `alpaca` imports no physical model and no logical adapter.
- `ui` → `mount`, `ui` → `eaf`, `ui` → `fan`, `ui` → `amb`.
- `proto` is self-contained: serial port, framing, request/response with `id`,
  and the disconnection signal.
- `mount`, `eaf`, `fan` and `amb` → `statecache` (snapshot caching); `mountproto`
  and `alpaca` → `database` (audit). `statecache` and `database` depend on no other
  package.
