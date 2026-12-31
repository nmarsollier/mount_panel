# mount_panel

Desktop gateway and UI for the [mount_firmware](https://github.com/nmarsollier/mount_firmware) mount.

It is the **desktop app** that replaces the HTTP/Alpaca server currently running
inside the ESP32-S3. It talks to the mount over a **USB CDC-ACM serial protocol**
and exposes **ASCOM Alpaca** (for N.I.N.A. and PHD2) plus a **desktop UI built
with Wails**.

---

## The idea

The ESP32-S3 chokes on the network (TCP/HTTP over USB-NCM): it is slow and hangs
on pointless operations. The solution is to take the network off the ESP and move
it to this app:

```
N.I.N.A. / PHD2 ──HTTP──▶ Alpaca REST (GIN) ──┐
                                               ├─▶ Mount ──▶ Proto ──▶ ESP32-S3
Desktop UI (Wails) ──bindings──▶ ui ───────────┘
```

- **The ESP** is the authority over the mount: it publishes its state and executes
  a handful of operations. It no longer knows anything about Alpaca, HTTP or
  ASCOM.
- **This app** is the integration: it translates that into Alpaca and the UI, and
  handles everything that is client-only.

The full protocol spec lives in the firmware:
[`docs/specifications/PROTO01_COMMON.md`](https://github.com/nmarsollier/mount_firmware/blob/main/docs/specifications/PROTO01_COMMON.md) and
[`docs/specifications/PROTO01_SPECIFICATION.md`](https://github.com/nmarsollier/mount_firmware/blob/main/docs/specifications/PROTO01_SPECIFICATION.md).

The central product documentation lives in `mount_firmware`: the product
architecture (`docs/PRODUCT_AND_ARCHITECTURE.md`), the architecture decision
records (`docs/adr/`) and the global ASTRO01 audit (`docs/audit/ASTRO01_AUDIT.md`).
The **global roadmap** is authoritative in this repository
([`docs/ROADMAP.md`](docs/ROADMAP.md)). When a requirement, decision or contract affects both
repositories, that authoritative documentation is mandatory reading; this README
documents only gateway-specific implementation.

Gateway-specific documentation: [`docs/README.md`](docs/README.md) (navigation),
[`docs/WORKFLOW.md`](docs/WORKFLOW.md) (workflow), [`docs/DEVELOPMENT.md`](docs/DEVELOPMENT.md)
(build/test), [`docs/VALIDATION.md`](docs/VALIDATION.md) (validation summary).

---

## The protocol it consumes

The mount speaks the **PROTO01 restricted CSV protocol** over USB CDC-ACM: one
LF-terminated line per message, `<cmd>,<id>[,<field>...]\n`, with numeric commands,
states and errors and a mandatory handshake on every connect.

| Family | Role |
| --- | --- |
| `capabilities` | identity + static capabilities (handshake + profile) |
| `state` | a coherent snapshot of the whole mount (position, motion, limits, reference) |
| `config` | read/edit persistent configuration (site, time, guide rates) |
| `control` | desired continuous-motion state (tracking + manual) |
| `action` | an operation with a beginning and an end (`stop`, `goto`, `guide`, `home`, `park`, `unpark`, `sync`†, `reset`, `move`, `limits`) |
| `query` | pier-side and auxiliary queries |

Each request carries a `u32` `id` echoed in the response; `boot_id` identifies
firmware reboots; `result` is the single status field. The normative wire contract
is the firmware's `docs/specifications/PROTO01_COMMON.md` / `docs/specifications/PROTO01_SPECIFICATION.md`
(mirrored byte-for-byte in [`docs/reference/proto01/`](docs/reference/proto01/README.md)).

---

## What this app exposes

### Alpaca (ITelescopeV4)

The app translates each Alpaca call into the protocol:

| Alpaca request | Resolution |
| --- | --- |
| RA, DEC, tracking, slewing, park, guiding | `state` fields |
| Capabilities (`can*`) | `capabilities` |
| `MoveAxis` | axis `control` |
| Change tracking | `control` |
| `PulseGuide` | `action: guide` |
| GoTo, home, park, unpark | the matching `action` |
| Target coordinates | app state until the GoTo runs |
| Client/transaction identifiers | managed only by this app |
| Alpaca errors | translation of internal errors |

### Desktop UI (Wails)

Manual mount control: a native window that reuses the firmware's Alpine.js SPA,
calling `mount` through **Wails bindings** (no HTTP). See the
[spec](#desktop-ui-spec-wails) below.

The Slew-to-Coordinates panel also offers **Send to NINA**, which sends the
selected bright star to the Framing Assistant of a local N.I.N.A. instance. That
instance must have the
[Advanced API V2](https://github.com/christian-photo/ninaAPI) plugin installed and
enabled (it serves the V2 API on port 1888 by default); without it, discovery
reports "No N.I.N.A. detected".

### App responsibilities

- **Connect to the ESP** (detection): enumerates serial ports and does a
  `capabilities` handshake to verify it is a mount. If the link drops, reconnection
  is **manual** (the operator re-connects from the UI); there is no automatic
  reconnection (see E226). Works on macOS and Windows.
- **Provide the time**: the gateway is the time source for its own astronomy (host
  clock plus an optional manual UTC offset); the firmware has no time configuration
  on the wire (D08). Details in the migration section.
- **Snapshot state cache (PERF01)**: STATE and CONFIG_GET reads go through
  session-owned snapshot caches with per-consumer freshness (the UI, the Alpaca
  operational properties and PulseGuiding each use their own maximum age), so
  concurrent consumers share one serial round-trip per freshness window.
- **UDP discovery** for Alpaca (port 32227), so clients can find the server.

---

## Migration: what leaves the ESP and who does it here

*Historical migration record (MOUNT v2 → v3).* The tables below describe the v2
firmware's init and the commands that migrated to the gateway; the v2 command names
(`CONFIG_UTC`, `LIMITS`, `MOVE`, `GOTO`, …) are historical. The current MOUNT v5
catalog is authoritative in
[`mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md`](https://github.com/nmarsollier/mount_firmware/blob/main/docs/specifications/PROTO01_SPECIFICATION.md).
Inventory of what the firmware currently initialises/exposes and what falls to the
Go gateway once `usb_net` (network) and `www` (SPA) are removed. The rule:
**everything network/client/UI migrates to Go; everything hardware/motors stays on
the ESP**.

### Firmware init today (`runtime_setup.c` + `main.c`)

| Current init | Stays or migrates? | Who does it afterwards |
| --- | --- | --- |
| `nvs_flash_init` (settings persistence) | stays | ESP (NVS) |
| `led_init`, `buzzer_init` | stays | ESP (GPIO/LEDC) |
| `mount_init` (loads settings) | stays | ESP |
| `power_init` (12 V ADC) | stays | ESP |
| `motors_init`, `motors_update_power` | stays | ESP |
| `usb_cdc_init` + `proto_init` | stays | ESP |
| `esp_netif_init` + `esp_event_loop` | **removed** | — (no network) |
| `usb_net_init` (NCM) | **removed** | — (replaced by CDC) |
| `sntp_start` | **migrates to Go** | Go sends `CONFIG_UTC` |
| `rest_server_start` (REST/UI) | **migrates to Go** | Go serves the UI |
| `rest_alpaca_server_start` (Alpaca) | **migrates to Go** | Go serves Alpaca |
| `udp_alpaca_start` (discovery) | **migrates to Go** | Go answers discovery |

### SNTP / time (detail)

Today `sntp/sntp_start.c` syncs the ESP clock via SNTP (NTP) over the network:
host DNS + `pool.ntp.org`, re-sync every 1 h, which enables `time_valid` (GOTO
requires a valid time).

Without the network, **the ESP has no time source**. The Go gateway provides it:

1. **On connect** (and on a new `boot_id`), it sends `CONFIG_UTC` with the current
   time.
2. **Periodically** (every ~1 h, like the firmware did) it re-sends `CONFIG_UTC`
   to correct the ESP RTC drift.

The time source in Go is the **host system clock** (macOS/Linux keep it synced via
NTP). No dedicated SNTP client is needed unless the host clock is untrusted; in
that case Go could run its own SNTP, but normally `time.Now().UTC()` is enough.

### New gateway responsibilities (things the firmware did that must be recreated)

| What | Status |
| --- | --- |
| Time (gateway-owned) | ✅ implemented (host clock + manual UTC offset, `internal/mount/time.go`) |
| Alpaca (ITelescopeV4) | ✅ implemented in `internal/alpacatelescope` |
| Desktop UI | ✅ implemented in `internal/ui` (Wails) |
| UDP discovery (32227) | ✅ implemented in `internal/alpaca` |
| Serial detection (manual reconnect) | ✅ implemented in `internal/proto` + `internal/mount` |
| **Reset/reboot** the ESP | ✅ `RESET` |
| **Set current position as** (home/limits) | ✅ `SET_HOME` / `CONFIG_LIMITS` |
| **Move N degrees relative** (Manual Slew) | ✅ `SLEW_TO` (absolute) |

Every desktop-UI command has a protocol equivalent. See the protocol at
[`mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md`](https://github.com/nmarsollier/mount_firmware/blob/main/docs/specifications/PROTO01_SPECIFICATION.md).

## Internal architecture (packages)

```
main.go                     # entry point: init mount + accessories + Alpaca + Wails
frontend/                   # embedded desktop UI (HTML/CSS/JS Alpine.js)
internal/
  proto/                    # shared CSV transport: framing, parsing, detection, boot_id
  mountproto/               # mount message contract (CSV)
  eafproto/                 # focuser message contract (CSV)
  fanproto/                 # fan + mirror-temperature message contract (CSV)
  ambproto/                 # ambient/humidity/vibration message contract (CSV)
  mount/                    # mount model (connection + operations + snapshot caches)
  eaf/                      # focuser model (connection + operations + snapshot cache)
  fan/                      # fan + mirror-temperature model (+ snapshot cache)
  amb/                      # ambient/humidity/vibration model (+ snapshot caches)
  statecache/               # demand-driven snapshot cache (maxAge freshness, coalescing, invalidation)
  database/                   # persistent SQLite audit log
  alpaca/                    # shared Alpaca infrastructure (GIN engine, envelope, params, management, discovery, inventory)
  alpacatelescope/               # Alpaca REST server (GIN): ITelescopeV4
  alpacafocuser/                 # Alpaca REST server (GIN): Focuser V4
  alpacaweather/                 # Alpaca REST server (GIN): ObservingConditions V2
  alpacaswitch/                 # Alpaca REST server (GIN): Switch V3
  ui/                       # Wails binding (App) → mount/eaf/fan/amb
test/alpaca/                # Alpaca integration tests (build tag `integration`)
```

**Functional** style: package-level functions, one file per use case, no
dependency injection. See [`CLAUDE.md`](CLAUDE.md).

---

## Prerequisites (fresh install)

Everything needed to compile and run from a clean machine. The app is a single
Go module (`go 1.25.0`) using Wails v2; every Go dependency is fetched by
`go build` from `go.mod`, so beyond a Go toolchain you only need the platform
pieces below.

Windows WinGet

```powershell
$progressPreference = 'silentlyContinue'
Install-PackageProvider -Name NuGet -Force | Out-Null
Install-Module -Name Microsoft.WinGet.Client -Force -Repository PSGallery | Out-Null
Repair-WinGetPackageManager -AllUsers
```

### Common

- **Go 1.25+** — required by `go.mod`.
  - macOS: `brew install go`
  - Windows: `winget install GoLang.Go` (or the installer from <https://go.dev/dl/>)
- **Node.js + npm** — only to rebuild `frontend/dist/index.html` from
  `frontend/` (`cd frontend && npm run build`). That file is committed, so a
  plain build does **not** need Node.
  - macOS: `brew install node`
  - Windows: `winget install OpenJS.NodeJS.LTS` (or <https://nodejs.org/>)

### macOS

Wails and the serial-port enumerator use **cgo** and link the macOS SDK, so you
need **Xcode Command Line Tools** (clang + the SDK frameworks: WebKit, Cocoa,
UniformTypeIdentifiers, IOKit):

```sh
xcode-select --install
```

Requires macOS 11+ (for the `UniformTypeIdentifiers` framework). The Makefile
already passes the extra `-framework UniformTypeIdentifiers` linker flag, so
nothing else is needed.

### Windows

**No C compiler is needed**: the WebView2, COM and serial-port dependencies are
all pure Go (Wails v2 loads WebView2 through the pure-Go `go-winloader`), so
`go build` works straight from a Go install.

The app needs the **WebView2 runtime** at *runtime* (not to compile):

- **Windows 11**: already installed.
- **Windows 10**: usually installed via Windows Update; otherwise install the
  "Evergreen" runtime from
  <https://developer.microsoft.com/microsoft-edge/webview2/>.

### Optional

- **Wails CLI** — not required (the Makefile builds with plain `go build`), but
  handy to check the environment:

  ```sh
  go install github.com/wailsapp/wails/v2/cmd/wails@latest
  wails doctor
  ```

- **go-winres** — only to regenerate the embedded Windows icon resource
  (`make winres`):

  ```sh
  go install github.com/tc-hib/go-winres@latest
  ```

---

## How to run

```sh
make build   # builds the desktop UI (Wails) + the Alpaca server into one binary
./mount_panel  # or `make run`
```

Wails needs the `production` build tag and, on macOS, the
`UniformTypeIdentifiers` framework — the `Makefile` wraps the exact command:

```sh
CGO_LDFLAGS="-framework UniformTypeIdentifiers" go build -tags production -o mount_panel .
```

On Windows, build a GUI executable without a console window (`make build-windows`):

```sh
go build -ldflags "-H=windowsgui" -tags production -o mount_panel.exe .
```

The Windows `.exe`, window and taskbar icon comes from `rsrc_windows_amd64.syso`
(a Windows resource embedded by `go build`). It is configured in
[`winres/winres.json`](winres/winres.json), whose source image is
[`winres/icon.png`](winres/icon.png) — a square transparent-background PNG, set at
resource ID 3 (the ID Wails loads for the title bar). To change the icon, replace
that PNG (keep it square so it is not distorted) and regenerate the resource with
`make winres` (requires `go install github.com/tc-hib/go-winres@latest`).

The app **starts even when the mount is not connected**: it detects the serial
port (enumerates the ports + `capabilities` handshake to verify it is a mount).
Reconnection after a drop is manual (re-connect from the UI). Works on macOS and
Windows.

Fixed runtime configuration (no environment overrides):

- The Alpaca HTTP server binds to `127.0.0.1` (loopback only) on port `11111`.
- All four serial devices (mount, EAF, fan, ambient) are auto-detected.
- The SQLite event log lives at the platform default path
  (`database.DefaultDBPath()`: the user config directory, falling back to
  `mount_panel.db`).

For development with hot-reload you can use `wails dev` (requires installing the
CLI: `go install github.com/wailsapp/wails/v2/cmd/wails@latest`).

## Tests

### Go unit tests (no hardware)

```sh
go test ./...            # run every internal-package test
go test -race ./...      # run with the race detector
go vet ./...             # static analysis (also compiles the tests)
```

### Frontend tests (no hardware)

The desktop UI logic lives in `frontend/` (plain Alpine.js, no build toolchain).
Tests run under `node:test`; the build is a Node script that inlines the sources
into `frontend/dist/index.html`.

```sh
cd frontend
npm test                 # node --test  (app-logic.test.js + build.test.js)
npm run build            # node build.js  → regenerate dist/index.html
```

On Windows, if PowerShell blocks the `npm` shim with an execution-policy error,
use `npm.cmd test` / `npm.cmd run build` instead (the `.cmd` shim bypasses the
PowerShell execution policy).

### Integration tests (require hardware / a running environment)

Both integration suites are behind the `integration` build tag, so `go test ./...`
does **not** run them.

- **Alpaca** (`test/alpaca`) — exercises the HTTP server end-to-end:

  ```sh
  go test -tags integration ./test/alpaca/
  ```

- **CDC** (`test/cdc`) — talks to the physical mount over USB CDC-ACM, so it
  requires the ESP32-S3 connected with the firmware flashed:

  ```sh
  go test -tags integration ./test/cdc/
  ```

### Quick reference

| What | Command | Hardware |
| --- | --- | --- |
| Go unit tests | `go test ./...` | No |
| Race detector | `go test -race ./...` | No |
| Static analysis | `go vet ./...` | No |
| Frontend tests | `cd frontend && npm test` | No |
| Frontend build | `cd frontend && npm run build` | No |
| Alpaca integration | `go test -tags integration ./test/alpaca/` | Environment |
| CDC integration | `go test -tags integration ./test/cdc/` | Yes (ESP32 USB) |
| Build the app | `make build` | No |

## Telescope identity

The gateway exposes a single **logical telescope** to Alpaca clients, independent of the
connected physical mount profile (H300, BFT or Monturita):

- `Name`: `NRM TELESCOPE`
- `UniqueID`: `nrm-telescope`

The physical mount identity (profile name and mechanical capabilities) is reported
separately via the mount's `CAPS`/`STATE`. The logical `UniqueID` changed from the former
`bft-telescope-001` to `nrm-telescope`, so existing Alpaca clients (N.I.N.A., PHD2) may
need to rediscover and reselect the telescope device once.

## Configurar ASCOM para que la tome

1. Mantener el panel abierto
2. Abrir **ASCOM Diagnostics** desde el menú Inicio de Windows.
3. Entrar en **Choose Device → Choose and Connect to Device (32-bit application)**.
4. Seleccionar el tipo **Telescope** y pulsar **Choose**.

## 2. Descubrir Mount Panel y crear el puente

1. En la ventana **ASCOM Telescope Chooser**, abrir el menú **Alpaca**, ubicado arriba, junto a **Trace**. No es una opción del desplegable de telescopios.
2. Activar **Enable Discovery**.
3. Esperar unos segundos y abrir la lista de telescopios.
4. Seleccionar la entrada nueva correspondiente a **Mount Panel**, que puede aparecer como **NEW ALPACA DEVICE…**.
5. Pulsar **OK** y aceptar el permiso de administrador para crear el driver.
6. Si hace falta, abrir **Properties** para revisar la configuración.

Si no aparece durante la búsqueda, usar la opción **Create** del menú **Alpaca** para crear y configurar manualmente un driver de tipo **Telescope**.

## 3. Revisar la configuración del puente

| Campo | Valor |
| --- | --- |
| HTTP Service Type | `http` |
| Remote Device Host Name or IP Address | `127.0.0.1` si Mount Panel corre en el mismo Windows; de lo contrario, la IP del equipo que lo ejecuta |
| Alpaca Port | El puerto HTTP real de Mount Panel; el predeterminado del código revisado es `11111` |
| Remote device number | `0` |
| Discovery Port | `32227` |
| Usuario y contraseña | Vacíos, salvo que se haya configurado autenticación mediante un servidor intermedio |

**Atención al puerto:** en la captura de configuración aparecía `12345`. Debe coincidir con el puerto donde escucha Mount Panel. Usar `11111` si se mantiene el valor predeterminado; si NINA conecta correctamente a otro puerto, usar ese mismo. El puerto HTTP y el puerto de descubrimiento son distintos.

Pulsar **OK** para guardar y confirmar también el selector ASCOM.

## 4. Seleccionar la montura en PHD2

1. Cerrar y volver a abrir PHD2 para actualizar la lista de drivers.
2. Abrir la conexión de equipos.
3. En la lista de monturas, seleccionar **Mount Panel (ASCOM)** o el nombre asignado al puente.
4. Conectar.

La configuración queda guardada. En las próximas sesiones, abrir Mount Panel, conectarlo a la montura y luego conectar PHD2 con ese driver.

## Si no funciona

- **No aparece en PHD2:** comprobar que se creó el driver en el selector ASCOM y reiniciar PHD2.
- **No aparece al descubrir dispositivos:** comprobar que Mount Panel está abierto y la montura no está en estado de error. El código revisado omite las respuestas de descubrimiento cuando la montura informa ese estado.
- **Aparece, pero no conecta:** revisar primero la dirección IP, el puerto HTTP y el número de dispositivo.
- **Mount Panel corre en otro equipo:** usar la IP de ese equipo; `127.0.0.1` siempre apunta al equipo donde se ejecuta el cliente.

## Referencias

- [Repositorio Mount Panel](https://github.com/nmarsollier/mount_panel)
- [ASCOM: Alpaca mediante el Chooser](https://ascom-standards.org/help/html/e3870a2f-582a-4ab4-b37f-e9b1c37a2030.htm)
- [ASCOM: uso del Chooser desde Diagnostics](https://download.ascom-standards.org/dev/WorkbenchReadMe.pdf)

Resumen del procedimiento utilizado en esta conversación. Los valores predeterminados corresponden al código revisado el 28 de octubre de 2026.
