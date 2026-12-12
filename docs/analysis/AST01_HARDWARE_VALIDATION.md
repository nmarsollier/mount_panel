# AST01 — Hardware validation procedures (owner-executed)

**Status:** operator procedure. These commands are for the **owner** to run against live firmware
(H300, BFT, Monturita). The assistant does not execute hardware-dependent tests.

## Prerequisites (every campaign)

1. `cd ~/Dev/mount_panel`.
2. Record the repository version: `git rev-parse HEAD`.
3. Record the profile identity: power on the mount; confirm `device_id` matches the expected profile
   (`H300`, `bft`, `monturita`).
4. Verify the personalized mechanical limits are intact: start the gateway (`go run .`) and read
   `GET /api/v1/telescope/0/axisrates` is not required; instead confirm limits via the UI **Limits**
   panel, or via `CONFIG_GET` in the CDC phase. **Never** run a test that weakens or clears limits.
5. Verify the existing mechanical reference is valid (power OK, `state ready`, no
   `position_uncertain`). **Do not redefine HOME as routine preparation** when the reference is
   already valid: `findhome` is ordinary *movement*, whereas SET-HOME is *reference mutation* and
   requires explicit operator approval plus a documented restoration step.
6. The Alpaca and CDC suites use the **same serial port, exclusively and sequentially** — stop the
   gateway (`go run .`) before the CDC suite, and vice versa.

## Profile geometry (authoritative)

| Profile | Geometry | Notes |
|---|---|---|
| H300 | German (ra_ref_offset 90°) | meridian flip |
| BFT | Fork (ra_ref_offset 0°) | no flip |
| Monturita | German (ra_ref_offset 90°) | meridian flip |

## Campaign 1 — AST01-specific live Alpaca tests (all three profiles)

Run the gateway first (in a terminal, keep it running):
```sh
go run .
```

Then, in another terminal (one profile at a time):
```sh
mkdir -p /tmp/ast01-logs
PROFILE=H300   # or BFT, Monturita
go test -count=1 -tags integration -run 'TestSync.*Live' ./test/alpaca/ -v 2>&1 | \
  tee /tmp/ast01-logs/${PROFILE}_ast01_$(date -u +%Y%m%dT%H%M%SZ).log
```

The eight AST01 live tests are `TestSyncCapabilitiesLive`, `TestSyncToCoordinatesLive`,
`TestSyncToTargetLive`, `TestSyncReplacesReferenceLive`, `TestSyncRejectedWhileParkedLive`,
`TestSyncPreservesTrackingLive`, `TestSyncCorrectedGotoLive`, `TestSyncCorrectedGotoDifferentTargetLive`.

- **Motion-capable:** `TestSyncCorrectedGotoLive` and `TestSyncCorrectedGotoDifferentTargetLive`
  issue GOTOs to offsets computed from the current position (kept small, but reachability is
  re-checked by the planner). `TestSyncRejectedWhileParkedLive` parks then unpark in cleanup.
- **Reference-mutating:** all sync tests establish a reference; each begins with `setupSiteTime`
  (UTC + site writes), which invalidates any prior session reference, so tests are isolated.
- **Timeout:** the complete Alpaca regression uses an explicit **30-minute global timeout**
  (`timeout 30m go test …`); the existing per-operation `operationDeadline` (90 s) and
  `homeDeadline` (300 s) are preserved and must not be raised to conceal a defect.

## Campaign 2 — complete existing Alpaca regression (all three profiles)

```sh
PROFILE=H300   # or BFT, Monturita
go test -count=1 -tags integration ./test/alpaca/ -v 2>&1 | \
  tee /tmp/ast01-logs/${PROFILE}_alpaca_full_$(date -u +%Y%m%dT%H%M%SZ).log
```

This reuses the ASTRO01 suite (motion, tracking, guiding, limits, session, meridian). It requires a
prepared mount (HOME established, position certain). Some cases are `t.Skip`ped when the firmware's
debug REST endpoints are absent.

## Campaign 3 — CDC direct-gateway tests (opt-in; real movement gated)

The CDC suite connects `mountproto` directly to the firmware (no gateway). It must **not** run while
the Alpaca suite/gateway holds the port.

```sh
# Without CDC_MOTION: real-movement tests skip via requireMotion; the remaining tests issue
# read-only STATE/CAPS/CONFIG requests (verified in setup_test.go: requireMotion + requireSafeState).
go test -count=1 -tags integration ./test/cdc/ -run 'Test' -v 2>&1 | \
  tee /tmp/ast01-logs/${PROFILE}_cdc_$(date -u +%Y%m%dT%H%M%SZ).log

# Real movement (opt-in): requires a prepared safe state; the suite self-skips unsafe states.
CDC_MOTION=1 go test -count=1 -tags integration ./test/cdc/ -run 'Test' -v 2>&1 | \
  tee /tmp/ast01-logs/${PROFILE}_cdc_motion_$(date -u +%Y%m%dT%H%M%SZ).log
```

Movement tests are gated by `CDC_MOTION=1`; `requireSafeState` refuses (skips) unless REST, no
maintained tracking, no manual/pulse component, position certain, power OK, and sufficient
operational-limit margin (`safeMarginDeg = 2°`). It **never** redefines HOME or recovers an unsafe
state automatically.

## Campaign 4 — operator-assisted lifecycle (manual, per profile)

These cannot be automated safely; run them by hand and record the outcome:

1. **Sync → corrected reporting:** slew to a bright star (AST06 target or manual coordinates),
   then `PUT /synctocoordinates` with the known star coordinates via the Alpaca client or a direct
   standard request; confirm `GET /rightascension`/`declination` match. **NINA and plate solving are
   prohibited here** (CP6 only).
2. **Corrected GOTO:** `PUT /slewtocoordinatesasync` to a nearby second target; confirm arrival and
   the reported coordinates.
3. **Tracking preservation:** enable tracking, sync, confirm tracking remains `true`.
4. **Invalidation:** `Reset`, power-cycle, or SET-HOME; confirm the reported coordinates revert to
   uncorrected (reference cleared).
5. **Meridian flip (H300/Monturita only):** slew across the meridian with an active reference and
   confirm the reported coordinates; record the residual (the documented single-point DEC-index
   limit) by comparing against the known target, without NINA.
6. **Physical reconnect (E02):** sync, disconnect from the UI, reconnect the same device; confirm the
   reported coordinates revert to uncorrected (the reference is session-scoped and not retained).
7. **Physical different device (E03):** connect a different physical mount (or re-flash a different
   profile); confirm no reference is inherited.
8. **Manual movement preservation (D14):** with an active reference, move an axis manually (UI
   joystick / MoveAxis), then stop; confirm the reference survives and corrected reporting resumes.

**SetHome/Reset restoration (reference-mutating):** before any `SetHome`/`Reset` test, record the
current mechanical reference; after, re-establish HOME by explicit operator action and re-sync. These
operations clear the synchronization reference by design (SetHome redefines the mechanical zero;
Reset reboots the firmware). Do not run them adjacent to motion tests.

## Safety and restoration

- **Immediate stop:** the UI **STOP** button / `PUT /abortslew` / a global STOP halts motion. The
  firmware's global STOP takes precedence over composite operations.
- **Restoration:** after any motion test, disable tracking and confirm `slewing == false`. HOME is
  never redefined automatically; SET-HOME is an explicit operator act.
- **Personalized limits:** never clear or widen them. If a test rejects an unreachable target, that is
  the expected behavior — do not adjust limits to make it pass.
- **MA09** is developed independently; do not change microstep configuration during these campaigns.

## Evidence collection

Each command above tee's to a unique timestamped log under `/tmp/ast01-logs/`. Preserve the **exit
status** of the test process (not tee) via `set -o pipefail` and `PIPESTATUS[0]`. Record the base
commit and the dirty working-tree state (AST01 is not yet committed):

```sh
git rev-parse HEAD > /tmp/ast01-logs/base_commit.txt
git status --short     > /tmp/ast01-logs/dirty_state.txt
```

Distinguish an assertion failure (a `--- FAIL` line) from a global timeout or an infrastructure
failure (no device, port busy). `-count=1` disables the test-result cache.

## Compile-only check (no hardware)

```sh
go test -c -tags integration -o /tmp/alpaca.test ./test/alpaca/
go test -c -tags integration -o /tmp/cdc.test ./test/cdc/
```

This compiles both integration packages without executing `TestMain` or touching hardware.
