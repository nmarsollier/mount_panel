# VALIDATION — Gateway validation summary

Current validation overview for `mount_panel`. Distinguishes validation
requirements from evidence, and host/unit validation from integrated firmware
communication validation. Detailed historical evidence is in the
`mount_firmware` audit (`docs/audit/ASTRO01_AUDIT.md`); this is the current
overview, not a duplicate.

## Validation methodology

Go unit/package-level regression plus race-enabled runs, protocol literal-wire
tests, PERF01 cache/session harness, configuration-persistence and SQLite event
tests, and Alpaca integration tests. Integrated firmware communication (CDC against
a live mount) is the owner-performed ASTRO01.7.5.5 step and is tracked separately.

## Go unit and package-level regression

- Commands: `go test ./internal/mountproto/...`, `go test ./internal/mount/...`,
  `go test ./internal/...`.
- Status: **validated** — the owner confirms the final regression run passes at
  ASTRO01.7.5.3. Package-specific race results are stated in the concurrency
  section below; no blanket package-by-package race pass is claimed.

## Protocol client validation

- Scope: literal-wire tests for all 17 MOUNT v5 commands, CAPS/STATE/CONFIG_GET
  decoding, handshake, MoveAxis authorization id, combined `MOVE_AXIS_RENEW`
  outcomes, result-code mapping, non-finite/invalid-axis rejection.
- Command: `go test ./internal/mountproto/...`.
- Status: **validated**.

## Astronomical mathematical validation

- Scope: the ASTRO01.6 Go geometry/planner pure-function tests (german/fork plans,
  guide-direction correction, horizontal, meridian flip). These are host
  mathematical validations, not physical.
- Status: **host-validated**; integrated activation is ASTRO01.7.6 (pending).

## PERF01 regression validation

- Scope: the recovered 38-function session/cache harness — shared STATE acquisition,
  mixed freshness, coalescing, selective invalidation, CAPS reuse, terminal closure,
  obsolete-session isolation.
- Command: `go test ./internal/mount/...`.
- Status: **validated** (restored at ASTRO01.7.5.3, K.3.65–K.3.66).

## Concurrency and race-enabled validation

- Command: `go test -race ./internal/...`.
- Status: the `mountproto` and `mount` packages pass normal and race-enabled
  regressions (owner-confirmed; no race-detector warnings in the supplied 7.5.3
  log). A blanket package-by-package race pass is **not** claimed from that log —
  the `events`/`mountaplaca` failures present at that point were corrected by
  E528/E529. The ASTRO01.7.5.4 concurrent-renewal/reconciliation scenarios and the
  AbortSlew concurrent-restoration guarantee are **not yet** implemented or
  validated.

## Configuration persistence validation

- Scope: JSON config round-trip, missing-file defaults, valid zero coordinates,
  incomplete site, invalid/malformed rejection, individual-update preservation,
  validation-before-commit, concurrent setters (no lost update), advancing UTC.
- Command: `go test ./internal/mount/ -run TestConfig` (config_file_test.go).
- Status: **validated** (temporary directories only; no operational config touched).

## SQLite event validation

- Scope: mount command/response/sensor payloads against the MOUNT v5 event schema
  (column/placeholder counts, bound-argument order).
- Command: `go test ./internal/events/...`.
- Status: **validated** (schema 2→3 drop-and-rebuild; no migration).

## Alpaca interface validation

- Scope: `mountaplaca` result-code mapping, disconnected-property regression
  (`ErrNotConnected`), error-number translation.
- Command: `go test ./internal/mountaplaca/...` and `go test -tags integration
  ./test/alpaca/...`.
- Status: **validated** at the unit level; end-to-end Alpaca against a live mount is
  the integrated step.

## Integrated firmware communication validation

- **Pending** (ASTRO01.7.5.5): build + unit test + CDC against a live mount, the
  gateway exercising the MOUNT v5 client (incompatible versions, reset/reconnect,
  malformed/fragmented/oversized lines, stale responses, same-ID collisions,
  unknown-outcome handling). This is distinct from the current development
  checkpoint.

## Known limitations

- The full PERF01 cache/session harness was recovered and adapted to v3; the
  astronomical-reconstruction consumers were replaced by non-astronomical STATE
  consumers where the requirement was cache behaviour, to avoid fabricating
  equatorial values.
- The AbortSlew concurrent-restoration safety is not fully guaranteed (recorded
  source-level interleaving; see the active ASTRO01.7.5.4 analysis).
- No integrated or physical validation is claimed by this overview.

## Current development checkpoint

- **ASTRO01.7.5.3** — closed as an owner-validated Go development checkpoint.
- **ASTRO01.7.5.4** — closed: the A3 session-lifecycle / authorization-renewal /
  reconciliation architecture is implemented and owner-confirmed Go-validated (build,
  vet, focused and full race-enabled regression, full regression). A race-enabled pass
  does not establish exhaustive concurrency correctness, and a Go pass does not establish
  physical CDC timing; those remain the ASTRO01.7.5.5 and physical-validation scope.
- **ASTRO01.7.5.5** — in progress (open). Owner-executed **non-hardware** validation
  (recorded, not claimed as integration/physical/historical equivalence):
  - `node --test` (Node v26.0.0): 25 passed, 0 failed, 0 skipped, 0 cancelled.
  - `go test -count=1 ./...`: all 16 test-bearing packages passed.
  - `go test -race -count=1 ./internal/...`: all 16 packages passed, no data races.
  - AMB / EAF / FAN suites passed.
  The frontend `node --test test/` invocation failed with `MODULE_NOT_FOUND` (test-runner
  invocation issue, not a product defect); the script is now `node --test` (auto-discovery).
  E535 was then **reproduced** by the owner (`npm test`: 27 tests, 2 E535 regressions failed),
  a narrowly-scoped production correction applied (`parseLocation` reads the canonical
  `elevation` field), and **owner-validated** (`npm test`: 27/27 passed). Both hardware
  integration suites also compile (`go test -c -tags integration` for `./test/alpaca/` and
  `./test/cdc/`). E532/E533/E534 and the
  owner-observed movement regressions remain open; real Wails-binding + settings-persistence
  integration and the Alpaca/CDC hardware and real-UI browser integration remain outstanding.

## References

- `docs/WORKFLOW.md` — canonical workflow (adopted).
- `docs/DEVELOPMENT.md` — build/test/run procedures.
- `mount_firmware/docs/audit/ASTRO01_AUDIT.md` — historical evidence (K.3.59–K.3.75).
- `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md` — wire contract.
