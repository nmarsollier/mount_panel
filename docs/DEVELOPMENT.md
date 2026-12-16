# DEVELOPMENT — Gateway development guide

Repository-specific development environment and procedures for `mount_panel` (Go
gateway + Wails UI). The canonical workflow is `docs/WORKFLOW.md`.

## Go toolchain requirements

- Go 1.25+ (per `go.mod`).
- macOS: `brew install go`; requires Xcode Command Line Tools (WebKit, Cocoa,
  UniformTypeIdentifiers, IOKit) for the Wails/serial cgo build.
- Windows: `winget install GoLang.Go`; no C compiler needed.
- Node.js + npm — only to rebuild `frontend/dist/index.html` (committed; a plain
  build does not need Node).

## Dependencies

All Go dependencies are fetched by `go build` from `go.mod`/`go.sum`. Wails v2.

## Repository and package organization

```
internal/
  proto/        shared CSV transport (framing, correlation, detection, boot_id)
  mountproto/   mount message contract (typed CSV)
  eafproto/ fanproto/ ambproto/   accessory contracts
  mount/ eaf/ fan/ amb/   device models (connection, operations, snapshot caches)
  statecache/   demand-driven snapshot cache (PERF01)
  database/       persistent SQLite audit log
  alpaca/       shared Alpaca HTTP framework (GIN)
  alpacatelescope/ alpacafocuser/ alpacaweather/ alpacaswitch/   Alpaca REST servers
  ui/           Wails bindings
test/alpaca/    Alpaca integration tests (build tag `integration`)
```

## Gateway configuration

Fixed at build time (no runtime environment overrides): Alpaca binds
`127.0.0.1:11111`; all four serial devices auto-detect; the SQLite event log uses
`database.DefaultDBPath()`; the gateway-owned JSON configuration uses `configPath()`
(`$(os.UserConfigDir)/mount_panel/config.json`).

## Build

```sh
make build
# equivalently:
CGO_LDFLAGS="-framework UniformTypeIdentifiers" go build -tags production -o mount_panel .
```

Windows (GUI executable, no console):

```sh
go build -ldflags "-H=windowsgui" -tags production -o mount_panel.exe .
```

## Local execution

```sh
./mount_panel      # or: make run
```

The app starts even when the mount is not connected; it detects the serial port and
performs the HANDSHAKE (protocol version + device identity) followed by CAPS
(capabilities) acquisition to verify it is a mount. Reconnection after a drop is
manual.

## Unit and package-level tests

```sh
go test ./internal/mountproto/...
go test ./internal/mount/...
go test ./internal/database/...
go test ./internal/alpacatelescope/...
go test ./internal/...             # all packages
```

## Protocol client tests

```sh
go test ./internal/mountproto/...  # literal-wire contract tests (v3)
```

## Race-enabled tests

```sh
go test -race ./internal/...
```

## Frontend unit tests (node:test, no dependency)

The extracted pure frontend helpers (`frontend/src/app-logic.js`) and the real `mountApp`
handlers (`frontend/src/app.js`, exported via a CommonJS guard) are tested with Node's built-in
`node:test` (Node 18+; no `npm install` required):

```sh
cd frontend
npm test            # node --test (auto-discovers test/**/*.test.js)
npm run build       # node build.js → regenerate dist/index.html (the embedded UI asset)
```

`frontend/dist/index.html` is the asset embedded by `go build` (`//go:embed all:frontend/dist`), so
run `npm run build` after any `frontend/src` change and before the Go build. On Windows, if
PowerShell blocks the `npm` shim with an execution-policy error, use `npm.cmd test` /
`npm.cmd run build` instead (the `.cmd` shim bypasses the PowerShell execution policy).

## Integration test compilation (no hardware execution)

Compile the integration suites (and vet them) without running any hardware scenario.
The `go test -c` form compiles the test binaries to temporary paths outside the
repository and does **not** run them — `test/alpaca` defines `TestMain` (preflight),
which performs HTTP even with `-run '^$'`, so `go test -run '^$'` is not hardware-free:

```sh
go vet -tags integration ./test/...
mkdir -p /tmp/mount_panel_test_build
go test -c -tags integration -o /tmp/mount_panel_test_build/alpaca.test ./test/alpaca/
go test -c -tags integration -o /tmp/mount_panel_test_build/cdc.test    ./test/cdc/
# do NOT execute alpaca.test / cdc.test — they require a live gateway + mount
```

## Alpaca integration tests

```sh
go test -tags integration ./test/alpaca/...
```

`TestSlewingDuringMoveAxis` is the executable E534 regression: it asserts the ASCOM `Slewing`
contract and is **expected to fail** until the production correction is authorized and applied
(the gateway reports `Slewing` = False during MoveAxis). Its tracking-only, finite-slew and
PulseGuide assertions pass regardless; the MoveAxis assertions are the red signal.

## Direct CDC integration tests

`test/cdc/` connects the production `mountproto` client and `mount` model (including
the A3 renewal worker) directly to a live MOUNT v5 firmware over USB CDC-ACM. It must
**not** run concurrently with the Alpaca integration suite (which runs `go run .` and
owns the serial port) — run the two suites in separate phases.

Environment variables:

- `CDC_MOTION=1` — enable the real-movement scenarios (renewal, independent axes, STOP);
  without it, only communication-only tests run.
- `CDC_REQUIRE=1` — a missing/mismatched device **fails** the run (explicitly requested
  hardware validation) instead of skipping.
- `NRM_TEST_PROFILE=H300|bft|monturita` — require the connected device to match the
  profile (reuses the firmware convention; the profile name equals the `device_id`).

Communication-only (no movement; a missing mount skips):

```sh
go test -tags integration -count=1 -v ./test/cdc/
```

Explicitly requested hardware validation (fails if absent/mismatched):

```sh
CDC_REQUIRE=1 NRM_TEST_PROFILE=H300 go test -tags integration -count=1 -v ./test/cdc/
```

Real-movement scenarios (opt-in; requires a prepared, safe mechanical state — HOME
established by explicit operator action, REST, certain position, within limits):

```sh
CDC_MOTION=1 go test -tags integration -count=1 -v ./test/cdc/ -run 'MoveAxis|Stop'
```

Strict motion validation (explicitly requested hardware validation): combining
`CDC_REQUIRE=1` with `CDC_MOTION=1` and an expected `NRM_TEST_PROFILE` makes unmet motion
prerequisites **fail** (rather than skip) and fails on a missing or mismatched device:

```sh
CDC_REQUIRE=1 CDC_MOTION=1 NRM_TEST_PROFILE=H300 \
  go test -tags integration -count=1 -v ./test/cdc/ -run 'MoveAxis|Stop'
```

Movement tests never redefine HOME, never reset position uncertainty, never restore
movement and never change persistent configuration. A test that finds an unsafe state
(position-uncertain / parked / error / active component / insufficient limit margin /
non-valid power / non-finite position-or-limit) **skips** in optional execution, but
**fails without issuing movement** under `CDC_REQUIRE=1`; it never auto-recovers the state.
The cleanup attempts an explicit STOP and confirms REST with no maintained tracking, manual
or pulse-guide component, reporting any failure as requiring operator intervention.

`-count=1` disables Go's test-result cache so real-hardware runs are always re-executed;
`-v` prints every executed and skipped test so the owner can distinguish what ran from
what was skipped. Skipped hardware scenarios are **not** successful physical validation.

## Firmware integration requirements

Integrated validation against a live mount is the owner-performed step
(ASTRO01.7.5.5). It requires the firmware flashed, the 12 V rail on, and a valid
HOME reference. See `mount_firmware/docs/DEVELOPMENT.md` and `test/README.md` there.

## Hardware integration execution procedure (staged, owner-performed)

The five stages below go from lowest to highest risk. Run them **in order**, each only after
the previous is green. Both integration suites compile (`go test -c -tags integration`) and
are run **separately** because the gateway (`go run .`) and the direct CDC suite both need the
serial port — never run them concurrently.

### Prerequisites (verify before any hardware stage)

- **Hardware/firmware:** one ESP32-S3 mount powered (12 V rail for the TMC drivers, 5.5 V
  logic); MOUNT v5 firmware flashed (`make flash` in `mount_firmware`); USB CDC-ACM on the
  native SoC port (`/dev/cu.usbmodem*`, VID 0x303A), not the CH343 console UART.
- **Profile selection:** the connected device must match its build. `device_id` ↔ build:
  `H300` (German), `bft` (fork), `monturita` (German). Use
  `NRM_TEST_PROFILE=H300|bft|monturita` to make a mismatch fail.
- **Serial port ownership:** one process owns the port. Alpaca stage → stop the gateway when
  done; CDC stage → ensure `go run .` is not running.
- **Initial mechanical conditions:** HOME established by explicit operator action; REST (not
  parked/error); `position_uncertain` false; axes within the operational limit envelope with
  margin; valid power. The suites never redefine HOME, never reset position uncertainty, and
  never auto-recover an unsafe state.
- **Observer site configuration:** the astronomical Alpaca scenarios require a configured site
  and time (`SiteLatitude`/`SiteLongitude`/`UTCDate`). The suite sets a known site
  (lat −32.89, lon −68.83, UTC 2026-09-28T02:00:00); the operator should confirm the live site
  is configured when running the full sequence.
- **Configuration and database isolation:** JSON config tests use temporary directories (the
  `configFile` seam) and never touch the operational `config.json`
  (`os.UserConfigDir()/mount_panel/config.json`). The SQLite event log is disposable (no
  migration; delete a stale `events.db` before a schema-version start).
- **Motion safety and cleanup:** every motion test registers a cleanup (AbortSlew / STOP +
  confirm REST with no tracking/manual/pulse component) and re-establishes a pole-away,
  limit-away position; cumulative manual travel is bounded to a few degrees. The firmware
  limit envelope is the final safety net.

### Stage 1 — CDC communication without motion

No movement; a missing/mismatched mount skips (use `CDC_REQUIRE=1` to fail instead).

```sh
go test -tags integration -count=1 -v ./test/cdc/
# strict:  CDC_REQUIRE=1 NRM_TEST_PROFILE=H300 go test -tags integration -count=1 -v ./test/cdc/
```

### Stage 2 — CDC motion and renewal

Real-movement scenarios (MoveAxis authorization renewal, independent axes, STOP) are opt-in.

```sh
CDC_MOTION=1 go test -tags integration -count=1 -v ./test/cdc/ -run 'MoveAxis|Stop'
# strict:  CDC_REQUIRE=1 CDC_MOTION=1 NRM_TEST_PROFILE=H300 go test -tags integration -count=1 -v ./test/cdc/ -run 'MoveAxis|Stop'
```

### Stage 3 — Alpaca functional integration

Start the gateway (`go run .`, owns the serial port, listens on `http://localhost:11111`), then
in another terminal (optionally `ALPACA_BASE` to a different host):

```sh
go test -tags integration -count=1 -v ./test/alpaca/
```

`TestSlewingDuringMoveAxis` is the executable **E534** regression and is **expected to fail**
until the production correction is applied; its tracking-only/finite-slew/PulseGuide
assertions pass regardless.

### Stage 4 — Focused GOTO-during-tracking and manual-axis regressions

```sh
go test -tags integration -count=1 -v ./test/alpaca/ \
  -run 'GotoFromRest|GotoToCurrentPosition|GotoPreservesTracking|GotoPreservesTrackingRate|GotoStopCancelsTrackingResume|GotoWithoutTrackingStaysOff|MoveAxisDuringMaintainedTracking|MoveTwoAxesDuringMaintainedTracking'
```

These assert coordinate progression / operation completion (arrival, celestial drift, selective
cancellation), not just command success, and do not issue an external STOP before the operation.

### Stage 5 — Complete applicable regression suite

After the focused regressions, run the whole Alpaca suite (Stage 3) and the whole CDC suite
(Stages 1–2), then the firmware host suite (unchanged, authoritative for the ramp/limit
contracts):

```sh
cd ~/Dev/mount_firmware && make -C test/host test
```

### Mandatory vs optional, and remaining skipped scenarios

- **Mandatory (non-hardware):** `npm test` (27/27), `go test -count=1 ./...` (16 packages),
  `go test -race -count=1 ./internal/...`, and the accessory (AMB/EAF/FAN) suites.
- **Optional-by-flag:** CDC motion (`CDC_MOTION=1`), strict hardware presence
  (`CDC_REQUIRE=1`), firmware limit modification (`--allow-limit-modification`, dev mounts).
- **Skipped Alpaca scenarios (each justified in the analysis §22.9/§22.13):** exact/near
  DEC-limit boundary (profile-specific, limit not exposed via Alpaca), GOTO duration/speed ramp
  (firmware-owned), MoveAxis/tracking-at-limit and global STOP (firmware-owned), runtime limit
  change and the removed v2 debug REST endpoints. The real-UI browser E2E remains deferred.

## Temporary test configuration and databases

- JSON configuration tests use temporary directories (the test `configFile` seam);
  they never touch the operational `config.json`.
- The SQLite event log is versioned via `schemaVersion`. A schema change that
  reshapes tables drops and rebuilds the event tables (audit trail, not durable
  state); the v3→v4 transition (EAF DS18B20 temperature columns) is an
  **additive** migration that preserves all existing rows — see
  `internal/database/schema.go` `migrateV3toV4`.

## Diagnostic procedures

- `internal/proto` correlation and framing are exercised by
  `internal/proto/*_test.go` with scripted/delayed/queue fake ports.
- The mount model cache/session harness (`internal/mount/{cache,session,state}_test.go`)
  asserts acquisition counts, freshness, coalescing, invalidation and
  obsolete-session isolation (PERF01).

## Development restrictions

See `CLAUDE.md` and `docs/WORKFLOW.md`. Never commit or push without authorization;
the owner runs builds, tests, flashing and hardware operations and reviews patches
independently.

## References

- `docs/WORKFLOW.md` — canonical workflow (adopted).
- `docs/audit/PERF01_DESIGN.md` — gateway cache design/implementation.
- `docs/reference/proto01/README.md` — protocol mirror manifest and sync rules.
- `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md` — authoritative wire contract.
