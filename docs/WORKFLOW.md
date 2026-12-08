# WORKFLOW — Gateway development workflow (adopts canonical)

## Authoritative shared workflow

The canonical development methodology for the combined product is
[`mount_firmware/docs/WORKFLOW.md`](https://github.com/nmarsollier/mount_firmware/blob/main/docs/WORKFLOW.md).
This document **adopts** that methodology and records only what is specific to
`mount_panel`; it does not maintain an independent duplicate.

## Applicability

The canonical workflow's participants (§1), authority hierarchy, development cycle,
execution restrictions, KISS/YAGNI/DRY, source-investigation requirements,
independent patch review, ADR/finding management, test governance, safety
governance, status terminology, documentation governance, context continuity,
reading order and directory responsibilities all apply to `mount_panel` unchanged.

## Repository-specific development procedures

- **Language:** Go. Package-level functions, no methods on structs unless there is
  real state to encapsulate. One file per use case.
- **No dependency injection** and no interfaces created only for testing — only
  where a real strategy pattern exists.
- **No swagger, no coverage.** Alpaca integration tests live in `test/alpaca`
  (build tag `integration`).
- **Logging:** standard-library `log.Printf` with a severity label and component
  name. Persistent auditing goes through the `events` package, not the logger.
- **Alpaca errors:** endpoints always respond HTTP 200; the error is in the body's
  `ErrorNumber`. HTTP status codes are not used for business errors.
- **Fixed configuration** (no runtime environment overrides): Alpaca binds
  `127.0.0.1:11111`; all four serial devices auto-detect; the SQLite event log uses
  `events.DefaultDBPath()`; the JSON configuration uses `configPath()`.

## Cross-repository documentation requirements

- A requirement, decision, contract or investigation that affects both repositories
  is authoritative in `mount_firmware`. When inspecting firmware behaviour is
  mandatory (protocol messages, device identity, session semantics, authorization
  renewal, reconciliation), read the `mount_firmware` central documentation, not a
  local copy.
- The protocol snapshots under `docs/reference/proto01/` are read-only, byte-for-byte
  mirrors; the authoritative specs are in `mount_firmware/docs/specifications/`.

## Conditions requiring inspection of the firmware repository

Inspect `mount_firmware` before implementing gateway changes to:

- The wire protocol (command catalog, framing, result codes, session lifecycle,
  `MOVE_AXIS`/`MOVE_AXIS_RENEW` authorization handling).
- Required gateway usage semantics (request sequencing, reconciliation, safety).
- Device identity, capabilities or state semantics.

## Local execution restrictions

The critical restrictions are stated directly in `CLAUDE.md` and are repeated for
emphasis: never commit or push without explicit owner authorization; never run the
build, tests, flashing or hardware operations on the assistant's own initiative;
the owner performs all execution and reviews patches independently.
