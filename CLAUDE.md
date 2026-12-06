# mount_panel Development Rules

Keep this file in a simple format so it can be read and edited quickly.

## Sibling projects (firmware)

This gateway talks to four ESP32-S3 devices over USB CDC-ACM. Each firmware lives
in its own local repo:

- **`~/Dev/mount_firmware`** — mount firmware (three profiles: NRM-HA, BFT, Monturita). Serial protocol
  spec in `docs/PROTO01_SPECIFICATION.md` (common rules in `docs/PROTO01_COMMON.md`),
  rules in `CLAUDE.md`.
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

## Project definition

- Desktop gateway and UI for the mount (the `mount_firmware` firmware), which
  builds three profiles: NRM-HA, BFT and Monturita.
- Replaces the HTTP/Alpaca server that currently runs inside the ESP32-S3.
- Talks to the mount and the three accessory controllers (focuser, fan,
  temperature/vibration) over a **USB CDC-ACM CSV serial protocol** and exposes
  **ASCOM Alpaca** (N.I.N.A., PHD2) + a **desktop UI (Wails)**.
- The protocol specs live in the firmware: `mount_firmware/docs/PROTO01_SPECIFICATION.md`
  (shared rules in `docs/PROTO01_COMMON.md`), and each accessory firmware's own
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
  (`csvfield`: numeric grammar, text percent-encoding), port opening/detection,
  and shared decimal-`boot_id` handling (`BootIDHex`). Knows nothing about the
  mount or accessory message contracts. The legacy JSON transport (`client.go`,
  `frame.go`) is unused by the four CSV clients and remains until the accessory
  Phase 7 cleanup.
- **mountproto/** — the mount message contract: the 6 families (`capabilities`,
  `state`, `config`, `control`, `action`, `query`) as typed CSV requests, plus
  mount port detection (handshake).
- **eafproto/** — the focuser message contract: typed CSV requests/responses,
  `device_type=1` (accessory). Port detection matches `device_id="eaf"`.
- **fanproto/** — the fan + mirror-temperature message contract: typed CSV
  requests/responses, `device_type=1`. Port detection matches `device_id="fan"`.
- **ambproto/** — the ambient/humidity/vibration message contract: typed CSV
  requests/responses, `device_type=1`. Port detection matches `device_id="amb"`.
- **mount/** — mount model: manages the connection (detection and hot-unplug
  detection; reconnection is **manual** — see E226) and translates high-level
  operations (slew, move axis, guide, track, park…) into `mountproto` calls. No
  state cache.
- **eaf/** — focuser model: manages its serial link and exposes focuser
  operations to the UI. No state cache.
- **fan/** — fan model: manages its serial link and exposes fan and
  mirror-temperature operations to the UI. No state cache.
- **amb/** — ambient/vibration model: manages its serial link and exposes
  ambient/humidity/dew/vibration readings to the UI. No state cache, except a
  rolling 2-minute vibration history (for the UI chart).
- **alpaca_mount/** — Alpaca REST server for the telescope: ITelescopeV4 endpoints
  (properties + methods) plus `management` and UDP discovery. Translates
  Alpaca → `mount` → `mountproto`. `Start()` builds the router and registers
  both the telescope and the accessory devices.
  - **alpaca_mount/server/** — shared GIN framework (engine singleton, response
    envelope, param parsing, error numbers, server identity).
- **alpaca_eaf/** — Alpaca REST server for the focuser: IFocuserV4 (→ `eaf` +
  `amb` + `fan`; the focuser Temperature is derived from the ambient and mirror
  sensors).
- **alpaca_amb/** — Alpaca REST server for the ambient controller:
  ObservingConditions V2 (→ `amb`).
- **alpaca_fan/** — Alpaca REST server for the fan controller: Switch V3
  (→ `fan` + `amb`).
- **ui/** — Wails binding (`App`): exposes `mount`, `eaf`, `fan` and `amb` to the
  desktop UI.
- **frontend/** — web assets (HTML/CSS/JS Alpine.js) served by Wails, which call
  `window.go.ui.App.*`.
- **tools/** — cross-cutting: `logx` (logger) and `env` (config).

## General rules

- **Functional style.** Package-level functions, no methods on structs unless
  there is real state to encapsulate. One file per use case.
- **No dependency injection.** Packages are imported and used directly.
- **No interface overuse.** Don't create interfaces just for testing or
  "best practices". Only when they implement the **strategy** pattern for real.
- **No swagger, no coverage.** There are Alpaca integration tests in
  `test/alpaca` (build tag `integration`), separate from the functional code.
- **GIN** for HTTP, following the pattern of the reference repo
  `nmarsollier/resourcesgo`: `engine` singleton in `server`, an
  `init<Endpoint>` that registers the route + a `get<X>`/`post<X>` handler per
  endpoint.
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
- **Config**: `env.Get()` singleton with values from environment variables and
  defaults.
- **Logging**: `tools/logx` with context and `correlation_id`, no `fmt.Println`.
- **JSON**: use `encoding/json` directly, no wrappers in `tools`.
- Comments inside `.go` files are written in **English**.
- Documentation (`.md` files) is written in **English**.
- Respect: DRY - YAGNI - KISS.
- Header documentation describes the business problem or use case the function
- Only comment code when it is hard for a human to understand.
- Before any change, read the current state of the file to modify.
- Never commit or push to GitHub without explicit authorization.

## Package relationships (dependencies)

- `alpaca_mount` → `mount` → `mountproto` → `proto`; `alpaca_mount` →
  `alpaca_eaf` + `alpaca_amb` + `alpaca_fan`. Each accessory server maps to
  its model: `alpaca_eaf` → `eaf` (+ `amb` + `fan`), `alpaca_amb` → `amb`,
  `alpaca_fan` → `fan` (+ `amb`), and each model maps to its own device
  protocol — `eaf` → `eafproto`, `fan` → `fanproto`, `amb` → `ambproto` — and
  those → `proto` (no reverse dependencies). All four Alpaca servers use
  `alpaca_mount/server` for the shared HTTP framework.
- `ui` → `mount`, `ui` → `eaf`, `ui` → `fan`, `ui` → `amb`.
- `proto` is self-contained: serial port, framing, request/response with `id`,
  and the disconnection signal.
- `tools/*` depends on no other package; the others may use `tools`.
