# ASTRO01.8 — Phase 2: Regression Consolidation and Validation Readiness

**Status:** Phase 2 preparatory work — NOT validated as a campaign, NOT accepted.
**Type:** defect correction, coverage review, documentation reconciliation, and
Stage A/B/C/D campaign preparation.
**Reference date:** 2026-12-10.
**Repositories:** `~/Dev/mount_firmware` (audit + doc corrections only) and
`~/Dev/mount_panel` (test corrections + validation).

Precondition: ASTRO01.7.7 is formally owner-accepted and closed (audit K.3.164);
ASTRO01.8 is the active checkpoint. No Stage A/B/C/D work, Git operation, flash,
hardware test, physical movement, or production redesign was performed.

---

## 1. Corrected CDC integration test

`mount_panel/test/cdc/client_test.go` `TestHandshakeCaps`:

- Replaced the stale literal `ident.Proto != 4` with the canonical
  `mountproto.ProtoVersion` constant (== 5) and updated the failure message to report the
  constant, so the test can never drift from the protocol the client actually speaks.
- Extended the CAPS assertions with the firmware-reported effective manual capability
  (`MaxManualDps`): the generic contract bound (`0 ≤ max_manual_dps ≤ max_continuous_dps`)
  plus the independent physical expectation `== 2.0` for the three current profiles. The
  comment records the generic-vs-profile distinction; no production mechanical parameter is
  duplicated (the value is an independent test expectation, not a production constant).

## 2. Historical astronomical test disposition matrix

The twelve files excluded by `test/proto/conftest.py` `collect_ignore` remain preserved on
disk for traceability; none is reactivated, and no astronomy is restored in C. Each file's
assertions were classified by reading them (not by filename).

Legend: **Valid** = still-valid astronomical requirement; **Ref** = independent mathematical
reference value; **Hist-IF** = historical firmware interface (no longer on the wire); **Superseded**
= superseded architectural decision; **Covered** = already covered by Go/Alpaca/host.

| File | Representative assertions | Classification | Current Go / Alpaca / host coverage |
|---|---|---|---|
| `test_cfg.py` | site/time set + echo, sidereal-time coherence, invalid UTC, site-change-during-motion, atomic guide-rate rejection | Hist-IF (`config_set`, `CONFIG_UTC`) + Valid | `config_file_test.go` (site/guide-rate, atomic validation-before-commit); `geometry_test.go::TestTimeFoundationMatchesFirmware`/`TestLSTLongitudeShift`; Alpaca `cfg_test.go::TestSetSite`/`TestSetUTCDate`/`TestSiderealTimeCoherent`/`TestChangeSiteDuringMotion` |
| `test_got.py` | goto reaches destination, goto-to-current, goto-during-goto | Valid | Alpaca `got_test.go` (all three); Go `slew_test.go` (wire sequence), `geometry_plan_test.go` (plan) |
| `test_got_flip.py` | HA=±4h → pierEast/pierWest flip; invalid side rejected; interrupted flip keeps position exact | Valid + Ref (`ra=(lst∓4h)%24` pier-side mapping) | Go `geometry_test.go::TestGermanMeridianFlipPolicyMatrix`/`TestGermanMeridianFlipExplicitSide`/`TestGermanLimitFallbackAndRejection`/`TestGermanRegressionHaMinus15`; interrupted-flip position accounting = firmware host `test_finite_positioning.py`/`test_slew_and_track.py` |
| `test_got_guide.py` | pulse-guide during goto rejected | Valid | Alpaca `got_guide_test.go::TestPulseGuideDuringGoto`; firmware host guide admission matrix |
| `test_got_limits.py` | goto beyond DEC limit rejected, returns-to-valid, exact-DEC-limit | Valid | Alpaca `got_limits_test.go`; Go `geometry_test.go::TestGermanDecLimitBoundaries`/`TestGermanRaLimitBoundaries` |
| `test_got_meridian.py` | fork no-flip pierUnknown, min-travel crossing, same object across meridian | Valid (fork) | Go `geometry_test.go::TestForkForwardMatchesOracle`/`TestForkForwardKnownPoints`, `geometry_plan_test.go::TestFork*` |
| `test_got_seq.py` | consecutive gotos, N.I.N.A. goto-then-correct, goto-from-home, correct-at-limit, correct-across-meridian | Valid | Alpaca `got_seq_test.go` (all); Go `slew_test.go`, `geometry_plan_test.go` |
| `test_got_sites.py` | same goto across sites | Valid | Alpaca `got_sites_test.go` (three sites); Go `horizontal_test.go` |
| `test_got_speed.py` | goto duration / small-goto time via `oracle.goto_time` | Ref (`goto_time` slew model); firmware-owned | Host `test_curve_math.py` (analytic durations); Go `geometry_plan_test.go::TestSlewDuration`/`TestSlewDurationAsymmetric`; Alpaca `got_speed_test.go` is `t.Skip` (firmware-owned, by design) |
| `test_got_time.py` | goto duration matches ramp / short-goto duration | Ref + firmware-owned | as `test_got_speed.py`; Alpaca `got_time_test.go` is `t.Skip` |
| `test_got_tracking.py` | goto preserves tracking / without-tracking stays off / preserves rate / stop cancels resume | Valid | Alpaca `got_tracking_test.go` (all four); Go `slew_test.go::TestSlewToFromMaintainedUsesSlewAndTrack`/`TestMoveAxisByPreservesTrackingRate`, `tracking_idempotence_test.go` |
| `test_mer.py` | `STATE.pier_side` east/west; flip same object; flip preserves tracking | Hist-IF (`STATE.pier_side`, `STATE.tracking`) + Superseded (D32 removed both) + Valid | Go `state_test.go::TestSideOfPierGatesOnPositionUncertain`/`TestStatusPierSideSafeguard`, `tracking_guide_test.go::TestPierSideFromDecAxis`; Alpaca `mer_test.go` |

**Conclusion (§3 of the Phase 2 scope).** No genuine missing Go astronomical regression was
found: every still-valid astronomical expectation in the historical files maps to existing Go
geometry/plan/tracking/horizontal coverage, an Alpaca integration scenario, or a firmware host
admission test. The historical `config_set`/`control(tracking=…)`/`STATE.pier_side`/`STATE.tracking`
interfaces are superseded (D08/D32/D34) and intentionally not reactivated. No new Go astronomical
test was added (doing so would duplicate already-covered scenarios under different names).

## 3. Lock-ordering review (`opMu → reqMu → mu`)

**Static review (production, read from source).**

Locks: `Mount.opMu` (`mount.go:62`, firmware-operation serialization), `Mount.mu`
(`mount.go:63`, state RWMutex), `Mount.configMu` (`mount.go:68`, config persist;
documented order `configMu → mu`), `Mount.limitsMu` (`mount.go:116`, SetLimits
read-modify-write), `CSVClient.reqMu` (`proto/csv.go:49`, transport round-trip).

Acquisition paths observed (all consistent with `opMu → reqMu → mu`):

1. `opMu → mu` — `Connect`, `Disconnect`, `disconnectLocked`, `loadStateLocked`, `clearAuth`,
   `captureSession`.
2. `opMu → reqMu` — every firmware round-trip under `opMu` (`c.State/Caps/ConfigGet/SlewTo/…`).
3. `opMu → reqMu → mu` — `loadStateLocked`: `current()` (µ.RLock, released) → `c.State()`
   (`reqMu`) → `m.mu.Lock()` (then released) → optional `disconnectLocked`.
4. `opMu → limitsMu → reqMu → mu` — `SetLimits` → `setLimitFromCurrent`/`clearLimitsToDefault` →
   `loadStateLocked`/`loadConfigLocked`.
5. `configMu → mu` — `SetSite*`/`SetGuideRate*` → `currentConfig`/`updateConfig`.
6. `reqMu` leaf — `roundTrip` (`proto/csv.go:194-289`) never calls into `mount`.
7. `mu` leaf — `IsConnected`, `Connected`, `SiteLatitude`, … never acquire `opMu`/`reqMu`.

**Reverse-path check — no reverse acquisition exists:**

- `reqMu` is acquired only inside `roundTrip`, a pure transport function with no `mount` callback
  ⇒ no `reqMu → opMu` / `reqMu → mu`.
- `mu` is a leaf RWMutex; the only code executed under a held `mu.Lock` is `resetCaches`
  (statecache internal locks) ⇒ no `mu → opMu` / `mu → reqMu`.
- `configMu` setters perform no firmware round-trip (site/time/guide are gateway-owned, D08/D34)
  ⇒ no `configMu → opMu` / `configMu → reqMu`.
- `opMu` and `configMu` are never held together by one path (`SlewTo` reads site under `mu`, not
  `configMu`) ⇒ no `opMu ↔ configMu` cycle.
- `limitsMu` is acquired only while `opMu` is already held (inside `SetLimits`) ⇒ no `limitsMu → opMu`.
- `SetTrackingRate` and `SlewToTarget` acquire `mu`, release it, then acquire `opMu` — sequential,
  not nested ⇒ no ordering violation.

**Conclusion.** The established `opMu → reqMu → mu` ordering holds with the documented extensions
`opMu → limitsMu` and `configMu → mu`. No reverse path and no lock cycle was found. No production
lock-order defect; no correction required.

**Evidence distinction (as required):**
- **Static lock-order review** — this analysis (read from source; no reverse path).
- **Race detection** — `go test -race -count=1 ./...` passes (no data race).
- **Deadlock-regression evidence** — behavioral serialization tests
  (`TestStopSerializesBehindHeldOperation`, `TestAbortSlewSerializesBeforeGlobalStop`,
  `TestCacheHitIndependentOfOpMu`, `TestReadSucceedsDespiteCommandInvalidation`).

No source-text mutex-name test was added (per the instruction not to add brittle tests).

## 4. Accepted coverage boundaries — dispositions

- **Zero manual capability** — retained: synthetic firmware/gateway/Alpaca unit coverage
  (`manual_capability_test.go`), protocol `test_effective_manual.py` (firmware host). No current
  physical profile reports zero; no production override/diagnostic hook was added.
- **Accessory CDC coverage** — retained: accessory unit + Alpaca integration. No accessory CDC
  framework was added. Physical accessory availability is recorded as an integration prerequisite
  (§11), now owner-confirmed available.
- **Compound operation coverage** — reviewed the safety-relevant combinations of
  tracking × manual × timed × finite × STOP × PARK × LIMIT. They are covered by the firmware host
  admission matrices (`test_tracking_start`, `test_unified_tracking`, `test_finite_positioning`,
  `test_control_operations`, `test_slew_and_track`, `test_move_axis_guide_interaction`,
  `test_move_axis_authorization`) and the gateway `abort_slew_test.go`/`slew_test.go`/
  `motion_intent_test.go`/`tracking_idempotence_test.go` suites. **No important accepted invariant
  was found lacking coverage, so no additional compound test was added.**

## 5. Numeric representation regression

Inspected `internal/mountproto/parse.go` (`f64` = `FormatFloat(v,'f',-1,64)` minimal outbound) and
the response parsers (`ps.Float` via `proto.StrictFloat`). The existing `TestCapabilitiesParsing`,
`TestStateParsing`, `TestConfigGetParsing` parse literal 6- and 9-decimal strings with exact float
assertions, so the representation contract was established only implicitly and without a non-round
9-decimal `max_manual_dps` case.

Added `internal/mountproto/precision_test.go::TestFixedDecimalRepresentation` (unit, hardware-free):
it pins the PROTO01 §11 contract — six-decimal positions/limits/acceleration, nine-decimal
velocities — to independent literal wire strings, including a below-unity non-round nine-decimal
effective manual capability (`0.010000000` → `0.01`), a six-decimal limit boundary
(`-179.999999`), and the nine-decimal sidereal velocity (`0.004178074`). No serializer redesign, no
grammar change.

## 6. Corrected audit and current documentation

**Audit (`mount_firmware/docs/audit/ASTRO01_AUDIT.md`):**
- **K.3.164** — the "Carried observations" item (2) now records only established facts (one failure
  observed; name/traceback not retained; three subsequent complete runs passed; no
  timeout/tolerance/retry/skip modified; cause and CLEAN-CP5.3 relationship unknown). The earlier
  "known timing-dependent characteristic" characterization is explicitly withdrawn. Added a
  **validation-campaign distinction**: K.3.141–K.3.152 is the historical **MOUNT v4** campaign; the
  accepted baseline is **MOUNT v5** (`proto=5`, sixteen-field CAPS), software-validated only; MOUNT
  v5 hardware/physical validation is not complete (pending Stage B/C/D).
- **K.3.163** — appended an explicit **correction** withdrawing the "pre-existing/timing-dependent
  rather than CLEAN-CP5.3-related" assessment and restating only the established facts. Historical
  text preserved.

**Documentation reconciliation (active stale references corrected):**
- `mount_panel/docs/VALIDATION.md` — "18 MOUNT v3 commands" → "17 MOUNT v5 commands"; "MOUNT v3
  event schema" → "MOUNT v5 event schema"; "MOUNT v3 client" → "MOUNT v5 client".
- `mount_panel/docs/DEVELOPMENT.md` — "MOUNT v3 firmware" → "MOUNT v5 firmware" (×2).
- `mount_panel/README.md` — replaced the incorrect "No state cache" responsibility with the
  PERF01 snapshot-cache description; "current MOUNT v3 catalog" → "current MOUNT v5 catalog".
- `mount_firmware/docs/VALIDATION.md` — "migrated to MOUNT v3" → "now on MOUNT v5"; "MOUNT v3
  client" → "MOUNT v5 client".
- `mount_panel/test/alpaca/session_test.go`, `limits_test.go` — "MOUNT v4 retains CONFIG_LIMITS"
  → "MOUNT v5 retains CONFIG_LIMITS" (id 4 unchanged across v4→v5).

**Preserved:** the README historical migration record (MOUNT v2→v3), the GO-CP0 "MOUNT v4" analysis
document, the `mountproto` v4-rejection tests and `events/schema.go` "MOUNT v4" migration comments
(intentional). The Phase 1 planning document was reconciled: ASTRO01.7.7 closed, ASTRO01.8 active,
all hardware available, no historical certified physical baseline, Stage A/B/C/D pending.

## 7. Final log-preservation procedure

Use the documented Makefile entry points only — they already select the profile for **both** the
compiled library and the Python harness and run `unittest` with `-v`:

```sh
# one profile (verbose, correct profile library):
make -C test test-host NRM_TEST_PROFILE=H300
make -C test test-host NRM_TEST_PROFILE=bft
make -C test test-host NRM_TEST_PROFILE=monturita
# or all three (each clean-then-test, per-profile library):
make -C test/host test-all
```

Do **not** invoke `python3 -m unittest` directly, which could load the wrong profile library.

Capture (owner-executed; a successful rerun must not erase a prior failure). Requires **Bash**
(`PIPESTATUS` is Bash-specific; `zsh` is not sufficient). The test command's status and the
`tee`/log-capture status are captured **independently** and both written into the log; a
test-passing-but-capture-failing run still reports failure.

```bash
#!/usr/bin/env bash
set -o pipefail
profile=H300
stamp=$(date -u +%Y%m%dT%H%M%SZ)
log="host_${profile}_${stamp}.log"
{
  echo "cmd: make -C test test-host NRM_TEST_PROFILE=${profile}"
  echo "profile: ${profile}"
  echo "commit: $(git -C ~/Dev/mount_firmware rev-parse HEAD 2>/dev/null || echo unknown)"
  date -u
} | tee "$log"

make -C test test-host NRM_TEST_PROFILE="${profile}" 2>&1 | tee -a "$log"
rc=("${PIPESTATUS[@]}")            # rc[0] = test command, rc[1] = tee — captured IMMEDIATELY
echo "test_exit=${rc[0]} tee_exit=${rc[1]}" | tee -a "$log"

date -u | tee -a "$log"

# Propagate the TEST command's status; a log-capture failure is itself a failure.
if (( rc[0] != 0 )); then exit "${rc[0]}"; fi
if (( rc[1] != 0 )); then exit "${rc[1]}"; fi
exit 0
```

The `${PIPESTATUS[@]}` array captures the test command's exit status and the `tee` exit status the
instant the pipeline returns; both are written into the log (`test_exit`/`tee_exit`) and the final
`exit` propagates the test status (or the tee status, if log capture itself failed). Each log
preserves: exact command, profile, commit id, full stdout+stderr, start/end timestamps, test counts
and skips (already `-v`), the original process exit status and any failure traceback, under a
unique timestamped filename. No automatic retry, no timeout/tolerance relaxation, no skip is
introduced to obtain a green result. On any failure, re-run the single test in isolation and the
full class a bounded number of times (as in the CLEAN-CP1.2 investigation) to classify intermittent
vs deterministic — without weakening the expectations, and without overwriting the earlier failure
log.

## 8. Updated requirements-to-tests traceability matrix (increments)

Additions since the Phase 1 matrix:

| Requirement / invariant | New / changed coverage | Class |
|---|---|---|
| Handshake protocol version (MOUNT v5) at the hardware layer | `test/cdc/client_test.go::TestHandshakeCaps` now asserts `mountproto.ProtoVersion` (was stale `want 4`) | HW |
| Effective manual capability at the hardware layer | `TestHandshakeCaps` now asserts `0 ≤ max_manual_dps ≤ max_continuous_dps` and `== 2.0` for the physical profiles | HW |
| Six-/nine-decimal representation | `internal/mountproto/precision_test.go::TestFixedDecimalRepresentation` (positions/limits/accel 6-decimal; velocities incl. `max_manual_dps` 9-decimal; non-round boundary) | D |
| `opMu → reqMu → mu` lock ordering | static review (no reverse path) + race detection + `TestStopSerializesBehindHeldOperation`/`TestAbortSlewSerializesBeforeGlobalStop`/`TestCacheHitIndependentOfOpMu` | I (no brittle text test, per policy) |

The full Phase 1 matrix remains valid; the confirmed defect (§9.1 of Phase 1) is now fixed.

## 9. Exact Phase 2 validation results (agent-executed, hardware-free)

```
go build ./...                          → OK
go vet ./...                            → OK
go test -count=1 ./...                  → ok (18 packages)
go test -race -count=1 ./...            → ok (18 packages, no data races)
go vet -tags integration ./test/...     → OK (integration tests compile, not executed)
```

Focused: `go test -count=1 -run 'TestFixedDecimalRepresentation|TestCapabilitiesParsing|TestStateParsing'
./internal/mountproto/` → ok. Integration compile-only (binaries to `/tmp`, never executed):

```
go test -c -tags integration -o /tmp/mount_panel_test_build/alpaca.test ./test/alpaca/  → compiled
go test -c -tags integration -o /tmp/mount_panel_test_build/cdc.test    ./test/cdc/     → compiled
```

**Renewal-fixture ordering defect — independently confirmed, corrected, stress-validated.** The
independent reviewer confirmed the logical ordering race in `commandPort.Write`
(`internal/mount/motion_intent_test.go`): `renewSeen` was signalled before `p.written` was appended,
so `waitRenew` could return and `renewIDs(p.sent())` could read the sent log before the renewal line
was recorded, causing intermittent `TestMoveAxisSpeedPartialSuccess{FirstAxis,SecondAxis}`
"no renewal request observed" failures under `-race`. The minimal correction moves the non-blocking
`renewSeen` notification to **after** the request history and response are appended and `p.mu` is
released, preserving the non-blocking send. Production code, production locks, renewal timing, test
deadlines, retries, sleeps, tolerances and assertions are untouched.

Stress-validation (deliberate campaign, not an auto-retry):
```
go test -race -count=50 -run '^TestMoveAxisSpeedPartialSuccess(FirstAxis|SecondAxis)$' ./internal/mount/  → ok
go test -race -count=1 ./internal/mount/                                                                  → ok
```
A finite number of green repetitions does not mathematically prove the absence of every concurrency
defect; it is reported as evidence only.

No hardware, no CDC/Alpaca execution, no Git, no firmware build/test.

## 10. Definitive Stage A/B/C/D execution commands and acceptance gates

**Stage A — hardware-free regression (owner).** Gate: none. The integration suites are compiled
only (`go test -c`) — `test/alpaca` defines `TestMain` (preflight) that performs HTTP even with
`-run '^$'`, so `-run '^$'` is not hardware-free and is not used:

```
idf.py -B build/H300      -D MOUNT_PROFILE=H300      build   # + bft, monturita
make -C test test-host NRM_TEST_PROFILE=H300                   # + bft, monturita
make -C test test-proto                                       # proto_unit C + Python client checks
go build ./... && go vet ./... && go test -count=1 ./... && go test -race -count=1 ./...
go vet -tags integration ./test/...
mkdir -p /tmp/mount_panel_test_build
go test -c -tags integration -o /tmp/mount_panel_test_build/alpaca.test ./test/alpaca/
go test -c -tags integration -o /tmp/mount_panel_test_build/cdc.test    ./test/cdc/
cd frontend && npm test && npm run build
make build                                                   # hardware-free Wails production build
```

Gate: all green, per-profile host counts + per-run logs per §7; no tolerance/timeout/retry/skip
change. The two `*.test` binaries are compiled but **never executed**.

**Stage B — hardware CDC (owner).** Gate: H300 `lim_H300` prerequisite (§11) + HOME established +
REST + position-certain + within limits. **Classification:** the *Python* CDC campaign is
**motion-capable end-to-end**, because `conftest.py` installs the module-scoped autouse fixture
`_home_each_module`, which calls `home_to_origin` → `slew_to(0.0, 0.0)` before each module — even
for modules whose assertions appear read-only. `CDC_MOTION=1` gates only the *Go* CDC movement
tests, not this Python fixture. The *Go* CDC communication tests (`TestHandshakeCaps`,
`TestStateConfig`, `TestSessionReconnect`) are read-only (no `slew_to`, no STOP), but the Go motion
tests (`renewal_test.go`) are motion-capable and gated by `CDC_MOTION=1`.

```
# per profile, explicit profile + serial port; no port sharing across the three campaigns
make -C test test-cdc NRM_TEST_PROFILE=H300 SERIAL=/dev/cu.usbmodemXXXX     # + bft, monturita
# Go CDC — read-only communication (fails on missing/mismatch via CDC_REQUIRE=1):
CDC_REQUIRE=1 NRM_TEST_PROFILE=H300 go test -tags integration -count=1 -v ./test/cdc/ -run 'TestHandshakeCaps|TestStateConfig|TestSessionReconnect'
# Go CDC — motion (opt-in):
CDC_REQUIRE=1 CDC_MOTION=1 NRM_TEST_PROFILE=H300 go test -tags integration -count=1 -v ./test/cdc/ -run 'MoveAxis|Stop'
```

Gate: communication green; motion green with every motion test exercised; no HOME redefinition; no
unsafe-state pass; `CDC_REQUIRE=1` makes a missing/mismatched device **fail** rather than skip. The
Python CDC client, the direct Go CDC client and the running gateway must never share one serial
port — run them in separate phases, one port owner at a time.

**Stage C — hardware-backed Alpaca (owner).** Gate: `go run .` bridge owns the port; Stage B done.
**Classification:** the Alpaca suite is **state-modifying and motion-capable** through its fixtures:
`newTestClient` issues `connected=true` + `tracking=false` on setup and `AbortSlew` + `tracking=false`
+ conditional `UNPARK` on cleanup, so even "read-only-looking" tests touch state and can issue
motion-terminating commands. Individual read-only tests (`TestDiscoverFromNewClient`,
`TestIdentityVersionCapabilities`, `TestOperationalPropertiesParseable`, …) are state-modifying via
the fixture; motion-producing tests are the GOTO/HOME/PARK/tracking/PulseGuide/MoveAxis scenarios.

```
go test -tags integration -count=1 -v ./test/alpaca/
```

plus the four accessory Alpaca devices when accessory hardware is present. Gate: NRM identity
(`TestDiscoverFromNewClient`), capability publication, E534 (`TestSlewingDuringMoveAxis`) green.


**Stage D — physical validation (owner; establishes the initial baseline).** No historical
certified baseline exists, so Stage D records *measurements* (numeric), *observations*
(qualitative) and *assessments* (operator judgement) with method/instrument/environment/uncertainty
per observation — for all three mounts and three accessories. Acceptance criteria are those already
in the mechanical/safety specs (REF-001, SAFE-001/002, MRES-005/006, FUNC-001/004/005); no arbitrary
physical tolerance is invented. Measurements needing additional owner guidance or instrumentation
are listed in §11, not resolved by this document.

## 11. Outstanding hardware prerequisites and owner decisions

**Prerequisites (mandatory, unchanged):**
- **H300 `lim_H300`:** restore customized operational limits, verify `CONFIG_GET`, verify
  mechanical reference + position certainty, confirm physical safety — before any H300 motion.
- All motion: HOME established by operator, REST, position-certain, within limits with margin;
  global STOP available; no HOME redefinition to conceal drift.

**Owner decisions / guidance still needed:**
1. **Equivalence reference** — confirm whether the deferred astronomical v2 pytest files remain the
   astronomical acceptance reference (their expectations are now re-expressed as Go/Alpaca
   assertions, §2), or are retired.
2. **Physical measurement guidance** — which Stage D measurements require additional
   instrumentation (encoder/bench/camera) or acceptance thresholds beyond the existing mechanical
   specs; the initial physical baseline's method/instrument/environment template.
3. **Deferral/prioritization** — the order of the REF02 integral, MA04 drift, MA05 under-load and
   experimental-ceiling physical items across the three available mounts.
4. **Accessory physical validation** — the physical scenarios (beyond unit + Alpaca integration)
   expected for EAF/FAN/AMB under the same initial-baseline regime.
5. **Renewal-fixture ordering defect — resolved.** The `commandPort.Write` ordering race was
   independently confirmed, corrected, and stress-validated (see §9). No further owner action.

**Hardware availability (owner-confirmed):** H300, BFT, Monturita, EAF, AMB, FAN all available. No
deferral required. Availability does **not** constitute authorization to execute hardware commands
or physical movement — all physical operations remain owner-controlled.

---

**Stop condition.** Phase 2 is complete (defect correction, coverage review, doc/audit
reconciliation, campaign preparation). Do not mark ASTRO01.8 accepted or closed, and do not execute
Stage A/B/C/D, Git operations, flashing, hardware CDC/Alpaca tests, or physical movement. Await
independent review before the integral acceptance campaign.
