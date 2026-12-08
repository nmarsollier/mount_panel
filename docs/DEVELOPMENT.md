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
  events/       persistent SQLite audit log
  alpaca/       shared Alpaca HTTP framework (GIN)
  mountaplaca/ eafaplaca/ ambaplaca/ fanaplaca/   Alpaca REST servers
  ui/           Wails bindings
test/alpaca/    Alpaca integration tests (build tag `integration`)
```

## Gateway configuration

Fixed at build time (no runtime environment overrides): Alpaca binds
`127.0.0.1:11111`; all four serial devices auto-detect; the SQLite event log uses
`events.DefaultDBPath()`; the gateway-owned JSON configuration uses `configPath()`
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
go test ./internal/events/...
go test ./internal/mountaplaca/...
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

## Alpaca integration tests

```sh
go test -tags integration ./test/alpaca/...
```

## Firmware integration requirements

Integrated validation against a live mount is the owner-performed step
(ASTRO01.7.5.5). It requires the firmware flashed, the 12 V rail on, and a valid
HOME reference. See `mount_firmware/docs/DEVELOPMENT.md` and `test/README.md` there.

## Temporary test configuration and databases

- JSON configuration tests use temporary directories (the test `configFile` seam);
  they never touch the operational `config.json`.
- The SQLite event log is disposable: a `schemaVersion` bump drops and rebuilds the
  event tables (audit trail, not durable state). Before first start with a new
  schema, the owner deletes the obsolete `events.db`; no migration is provided.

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
