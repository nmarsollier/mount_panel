# ASTRO01 — MOUNT v4 Gateway Migration (GO-CP0): analysis

**Status:** analysis and documentation. The corrected architecture is owner-approved. **GO-CP1
(MOUNT v4 protocol migration) is implemented and owner-validated** (see the "GO-CP1 implementation
record" at the end of this document); **GO-CP2 (`opMu` replaces A3) is implemented and owner-validated**
(see the "GO-CP2 implementation record"); **GO-CP3 (consumer simplification) is implemented and
owner-validated** (see the "GO-CP3 implementation record"); **GO-CP4 (regression consolidation) is
implemented and owner-validated** (see the "GO-CP4 implementation record"); **GO-CP5 (final audit and
integration readiness) is implemented, pending owner validation** (see the "GO-CP5 implementation
record").
This
document is the single ongoing analysis for the MOUNT v4 gateway migration; it supersedes the
planning portions of `ASTRO01_7_5_5_INTEGRATED_VALIDATION_ANALYSIS.md` §28 (the single-operation-lock
proposal) and `ASTRO01_COMMAND_SEMANTICS_REVIEW.md` where they concern the gateway implementation, and
is the design reference for the GO-CP1…GO-CP5 implementation checkpoints.

**Baseline.** The firmware CP1–CP6 are owner-accepted; the MOUNT v4 mechanical controller is complete
and its production C is frozen (`mount_firmware/docs/audit/ASTRO01_AUDIT.md` K.3.132–K.3.141). The gateway
(`~/Dev/mount_panel`) was at the ASTRO01.7.5.4 validated Go checkpoint speaking **MOUNT v3**; GO-CP1
has migrated it to **MOUNT v4** (`internal/mountproto/cmd.go` `ProtoVersion = 4`). Physical validation
and ASTRO01.7.7 (obsolete C astronomy cleanup) remain pending; ASTRO01.7.5.5 remains open.

---

## 1. Architectural boundaries (approved, not reopened)

- **Firmware owns:** mechanical command admission, mechanical state transitions, angular movement
  execution, component composition (base + manual + timed), limits and safety, authorization expiry,
  and the mechanical operation lifecycle.
- **Go owns:** astronomical transformation and planning, public operation intent, the Alpaca and Wails
  interfaces, protocol communication, session management, authorization renewal, and local
  configuration/persistence.

The gateway must **not** duplicate firmware business rules. In particular, MOUNT v4 makes the firmware
the single owner of safe mechanical transitions (SLEW_TO/SLEW_AND_TRACK from TRACKING; unified
TRACKING; TRACKING_STOP admission), so the gateway-side "close-then-move" and "check-then-command"
machinery that re-implements those transitions becomes redundant.

---

## 2. Current implementation inventory (source-verified)

### 2.1 Gateway A3 coordination (`internal/mount/`)

`Mount` struct (`mount.go:59-119`): `mu sync.RWMutex` (session/state), `configMu sync.Mutex`
(config read-modify-write-persist, order `configMu → mu`), `limitsMu sync.Mutex` (SetLimits
read-modify-write), `conn *mountproto.Client`, `connecting bool`, `movement`, `stateCache`,
`configCache`, `caps`, `intentEpoch atomic.Uint64`, `stopPendingCount int`, `authID [2]uint32`,
`renewal *renewalWorker`.

Optimistic-veto machinery (`motion_intent.go`):
- `captureMotionIntent` (`:23-41`) — captures `{conn, epoch, caps, caches}` under one `mu.RLock`,
  gating on `conn == nil` and `stopPendingCount > 0`.
- `admissionHook` (`:47-57`) / `motionHooks` (`:59-64`) — an `Admit` predicate re-run under transport
  `reqMu` before the write: `sessionDead(c)`, `current(c)`, `epoch unchanged`, `!stopPending()`.
- `beginInvalidation` (`:79-87`) — epoch++ (session-bound), used by `SetTracking(false)`, `Park`, `Reset`.
- `beginStop` (`:94-103`) / `finishStop` (`:113-119`) / `stopPending` (`:68-72`) — the global-STOP gate.
- `errIntentInvalidated` (`:15`) — the local admission veto.
- Authorization publication: `storeAuth` (`:128-145`), `clearAuth` (`:152-165`), `currentAuthIDs`
  (`:169-176`), `applyRenewalOutcome` (`:186-206`) — all session-bound (`m.conn == c`).
- `captureSession` (`mount.go:422-434`) — the same capture without the STOP gate (read/observation).

Renewal worker (`renewal.go`): one goroutine per session, `renewalCadence = 100 ms` re-anchored to
completion (not a fixed tick); `ensureRenewal` (`:30-45`), `kickRenewal` (`:50-62`), `renew`
(`:97-125`) issues one combined `MoveAxisRenew` with `Admit` (session/epoch/stop re-check) and
`OnResponse` (`applyRenewalOutcome`); `stop` (`:66-72`).

Transport serialization (`internal/proto/csv.go`): `reqMu` (`:49`) held across the whole `roundTrip`
(`:207-313`) — id allocation, framing, `admit`, audit, pending registration, write, response wait, and
`onResponse`. `pending` map (`:50-51`) under `pendingMu`; `nextID` atomic (`:52`). The `Admit` and
`OnResponse` hooks run **under `reqMu`** and re-acquire `mu`.

Session lifecycle (`mount.go`): `Connect` (`:181-202`), `tryConnect` (`:227-251`), `watch`
(`:216-224`), `disconnect` (`:256-279`). `disconnect` closes the client, then under `mu` (if still
current) nils `conn`, advances `intentEpoch`, resets `stopPendingCount`, zeroes `authID`, stops+nils
the renewal worker, and resets the caches — so session replacement is itself an invalidator, and stale
operations/workers are vetoed by their own `conn != c` / epoch checks.

### 2.2 Gateway protocol client (`internal/mountproto/`) — currently MOUNT v3

- `ProtoVersion = 3` (`cmd.go:26`); handshake send `client.go:46`; equality check `client.go:80`;
  incompatible-arity `client.go:54-63` (expects exactly 1 reported field).
- Command-id constants `cmd.go:4-23` (0–17, including `CmdTrackingStart = 6`, `CmdTrackingUpdate = 7`).
- `TrackingStart(ra, dec, maxExpectedDps)` `control.go:14` — **3 fields** (max_expected_velocity_dps).
- `TrackingUpdate(ra, dec)` `control.go:30` — 2 fields.
- `SlewAndTrack(ra, dec, tra, tdec, maxExpectedDps)` `action.go:25` — **5 fields**.
- `responseArity` map `cmd.go:68-87`; `MoveAxisRenew` per-axis `13` handling `control.go:97-107`.
- `parseState` (18 fields) `state.go:45-72`, `parseCaps` (15) `capabilities.go:53-85`, `parseConfig`
  (5) `config.go:29-43`.

### 2.3 Gateway consumers (`internal/mount/`, `mountaplaca/`, `ui/`)

Alpaca handlers and Wails bindings **delegate** to the mount model; none re-implement motion/state
logic. The model's operation entry points and their multi-command sequences are tabulated in §6.

---

## 3. Target architecture

One `opMu sync.Mutex` per mount. **Every actual firmware communication is serialized at the
device-operation layer under `opMu`**: public commands, authorization renewal, fresh STATE/CONFIG_GET/
CAPS acquisitions, and connection/session replacement. `opMu` is acquired once per logical device
operation for the command round-trip (session capture → write → response → outcome publication),
released before returning. Physical movement completion is never awaited under `opMu` (movement is
asynchronous; the gateway polls STATE through the PERF01 cache). `opMu` serializes whole logical
operations, which eliminates the "capture-outside / admit-inside" window that A3's epoch machinery was
built to close.

The layer placement: `opMu` lives in `internal/mount` (the device model), **above** the `mountproto`
transport and **below** the `mountaplaca`/`ui` public interfaces. A **valid cache hit** does not acquire
`opMu` and is served from the session-bound snapshot cache; only an **explicit fresh acquisition** (or a
cache miss) acquires `opMu` to issue the read round-trip (§4.2). Session and authorization identities
are captured **after** acquiring `opMu`, never from a pre-lock snapshot.

---

## 4. opMu locking and call hierarchy

### 4.1 Command-path inventory (who acquires `opMu`)

Every firmware round-trip is under `opMu`. Valid cache hits are the only path that does not acquire it.

| Path | `opMu` | Notes |
|---|---|---|
| `SlewTo`/`SlewToTarget`/`SlewToCoordinates` (GOTO) | yes | plan + (no close-first) + SLEW_TO/SLEW_AND_TRACK under one `opMu` |
| `FindHome` (HOME) | yes | SLEW_TO(0,0), no close-first (E533 resolved) |
| `MoveAxisBy` (relative) | yes | SLEW_TO, no close-first (E532 resolved); behaviour otherwise unchanged |
| `MoveAxis` / `MoveAxisSpeed` | yes | manual correction + `ensureRenewal` under `opMu` |
| `SetTracking` / `SetTrackingRate` | yes | unified TRACKING; idempotence now firmware-owned |
| `PulseGuide` | yes | |
| `AbortSlew` | yes | internal `…Locked` variants (no re-acquire); distinct intentions preserved (§6) |
| `Stop` | yes | invalidator serialized with motion |
| `Park` / `Unpark` | yes | |
| `SetHome` / `ConfigLimits` / `SetLimits` | yes | reference/limits mutation |
| `Reset` | yes | + disconnect |
| `MoveAxisRenew` (renewal worker) | **yes** | every firmware communication is serialized, renewal included |
| STATE / CONFIG_GET / CAPS — fresh acquisition (miss/stale) | **yes** | the read round-trip is a device operation |
| STATE / CONFIG_GET / CAPS — valid cache hit | **no** | served from the snapshot cache; never blocks on `opMu` |
| `Connect` / `Disconnect` | yes | session replacement is a whole-operation boundary |

**Nested public calls must not re-acquire `opMu`** (a non-reentrant mutex deadlocks). `AbortSlew`'s
internal `Stop`/`MoveAxis`/`TrackingStart` become private `…Locked` variants that assume the caller
holds `opMu`. Ownership rule: *one public entry point acquires `opMu` once; its internals use
`…Locked`.*

**Session and authorization capture after `opMu`.** Each opMu-protected operation reads `m.conn` and
`m.authID` under `mu` **after** acquiring `opMu`, then issues the request from those captured
identities. No request is issued from an identity captured before `opMu` was acquired, so a concurrent
session replacement cannot interleave between capture and transmit.

### 4.2 Lock responsibilities, ordering and lifecycle invariants

Three distinct responsibilities, three distinct locks (plus the existing config/limits locks):

1. **Operation serialization — `opMu`.** Serializes every wire round-trip (public commands, renewal,
   fresh reads, connect/disconnect). One logical device operation at a time.
2. **Transport integrity — `reqMu` (and `pendingMu`/`nextID` in `proto`).** id allocation, the
   `pending` response-routing map, framing, and the write/response-wait; plus serialization of the
   accessory device models (eaf/fan/amb) that have no `opMu`. For the mount, `opMu` subsumes `reqMu`'s
   *coordination* role; `reqMu` remains only for transport-internal thread safety between the
   round-trip goroutine and the independent read-loop goroutine. It is **not** a second coordination
   lock for the mount.
3. **Shared-data protection — `mu` (session/state), `configMu`, `limitsMu`.** Session identity
   (`m.conn`), capabilities, cache pointers, `authID`, the renewal worker pointer, and the config/limits
   read-modify-write state.

**Lock order (single total order, no cycle):**

- Normal command, renewal, fresh read: **`opMu → reqMu → mu`** — `opMu` acquired first; the transport
  round-trip acquires `reqMu`; session/auth reads and the outcome publication acquire `mu`.
- Connect/Disconnect and session-error teardown: **`opMu → mu`** — swap `m.conn`, stop+nil the renewal
  worker, reset caches under `mu`, all while holding `opMu` (no transport round-trip on this path except
  the handshake/close, which follow the `opMu → reqMu → mu` order).
- Cache hit: **no `opMu`** (a brief cache-internal read lock only).
- `configMu → mu` and `limitsMu` retain their existing order, nested under `opMu` for the config/limits
  mutation paths that also issue commands.

**Cache refresh and fresh-read design (recursion/coalescing safe).** The snapshot cache exposes two
paths: `get()` — a valid hit returns the cached snapshot without `opMu`; `getFresh()` — used on a miss
or an explicit fresh request, it acquires `opMu`, **re-checks freshness under the cache lock**
(double-checked locking), and if the snapshot is still stale issues the STATE/CONFIG_GET/CAPS
round-trip under `opMu`, updates the cache, then releases. Coalescing (PERF01 requirement 6) is
therefore preserved by `opMu` + double-check: the first `opMu` holder refreshes; every concurrent
holder blocks on `opMu`, re-checks, and returns the now-fresh snapshot without a second round-trip.
The cache's internal single-flight becomes redundant and may be removed. **No path waits under `opMu`
for a cache refresh or worker that itself requires `opMu`** — the refresh is performed *by* the `opMu`
holder, never awaited by it; the renewal worker *blocks on* `opMu`, but no `opMu` holder waits for the
worker.

**Lifecycle invariants.**

- Session and authorization identities are captured **after** `opMu` (never before); an obsolete worker
  therefore can neither issue a command nor publish an outcome against a replacement session, because
  it cannot acquire `opMu` until the replacement has swapped `m.conn`, and its captured `c` fails the
  `m.conn == c` check.
- `disconnect` (session replacement) runs under `opMu` and, together with the `m.conn == c` guard,
  isolates stale operations and workers.
- The authorization publication is a direct, session-bound write under `opMu` (not a transport hook);
  the `m.conn == c` check remains the obsolete-outcome guard.
- **Session-error teardown does not re-acquire `opMu`.** `onSessionError` is invoked from within an
  `opMu`-held command, so the `disconnect` it triggers must be a `disconnectLocked` variant (assumes
  `opMu` held) or the teardown must be deferred until after `opMu` is released; a public `Disconnect`
  is the only path that acquires `opMu` to swap the session. The background `watch` goroutine, which
  observes the transport's `Done` and calls `disconnect`, acquires `opMu` without holding `mu` — no
  inversion.

### 4.3 STOP, renewal timing, disconnect/reconnect, ambiguous failures

- **STOP**: a single serial command; the movement is autonomous, so the gateway enqueues `Stop` on
  `opMu`. During compound preparation the compound holds `opMu`, so STOP waits; during a blocked
  transport transaction it waits for `roundTrip` (bounded by the transport read timeout). There is **no
  STOP priority, no mutex-fairness guarantee, and no queue/epoch** — Go `sync.Mutex` does not guarantee
  FIFO acquisition, so STOP may wait behind queued operations; this is accepted (the firmware remains
  the safety authority and refuses motion on its own admission).
- **`opMu` hold duration is not bounded to milliseconds.** A compound operation (e.g. a GOTO that
  re-plans and re-observes before its final SLEW_AND_TRACK) holds `opMu` across every constituent
  round-trip, and each round-trip can block up to the transport read timeout (default 5 s; the
  handshake path uses 1.5 s). The worst-case `opMu` hold is therefore the compound's constituent
  round-trips plus their timeouts, **not** "a few ms". This is the cost of centralizing serialization
  and is accepted; it is not a latency guarantee.
- **Renewal**: the worker acquires `opMu` for each `MoveAxisRenew`, re-anchoring to `now+cadence` after
  completion, so contention delays (not bursts) the next renewal. The **experimental 100 ms cadence and
  the 250 ms firmware authorization lifetime are preserved as configuration, not as guarantees** — no
  claim is made that `opMu` serialization alone maintains either under load or transport latency; both
  remain to be measured.
- **Disconnect/reconnect**: `Connect`/`Disconnect` take `opMu`, swap `m.conn`, stop the worker; the
  session-identity check remains for the authorization publication.
- **Ambiguous failures**: an ambiguous (timeout) command result invalidates the cache (PERF01
  requirement 8) and, when it is `handshake_required`, tears the session down via `onSessionError` —
  unchanged; `opMu` does not add recovery beyond serialization.

### 4.4 A3 mechanisms to remove (redundant under `opMu`)

**Removed — the optimistic-veto machinery**, whose guarantee (no interleaving between a composite's
observation and its final command) is now provided by `opMu`: `intentEpoch`, `stopPendingCount`,
`beginInvalidation`, `beginStop`, `finishStop`, `stopPending`, `admissionHook`, `motionHooks`,
`errIntentInvalidated`, and the `captureMotionIntent` epoch/stop-pending gate (reduced to a client
capture under `opMu`). The `reconcileTrackingEnable` / `reconcileTrackingDisable` `INVALID_STATE`
re-read loops (`tracking.go:102-144`) disappear with the firmware-owned idempotence.

**Removed — the transport `Admit`/`OnResponse` hook plumbing.** The `Admit` predicate (epoch/stop gate)
is fully subsumed by `opMu`; the `OnResponse` authorization publication (`storeAuth`/`clearAuth`/
`applyRenewalOutcome`) becomes a **direct, session-bound write under `opMu`** (the `m.conn == c`
guard remains the obsolete-outcome check), not a transport hook. No redundant coordination mechanism
is retained.

**Retained:** `reqMu` (transport integrity + accessory serialization, §4.2), `mu` (state), the session
identity and `disconnect` reset contract, the authorization publication (as a direct write), the
renewal worker (now under `opMu`), `configMu`, `limitsMu`.

---

## 5. Protocol migration inventory (v3 → v4)

Firmware reference: `PROTO01_SPECIFICATION.md` (v4) and `main/proto/`. Gateway changes (all in
`internal/mountproto/`):

1. `ProtoVersion` 3 → 4 (`cmd.go:26`); handshake send `client.go:46`, equality `client.go:80`,
   mismatch message `client.go:63`.
2. Rename `CmdTrackingStart` (6) → `CmdTracking` (6); retire `CmdTrackingUpdate` (7) — remove the
   constant, its `responseArity` entry, its `commandFamily` entry (`audit.go`), and the `TrackingUpdate`
   builder (`control.go:30`).
3. `TrackingStart` → `Tracking(ra, dec)` (`control.go:14`): drop `maxExpectedDps` (3 fields → 2) and
   the `MaxExpectedDps` audit payload field.
4. `SlewAndTrack(ra, dec, tra, tdec)` (`action.go:25`): drop `maxExpectedDps` (5 → 4) and the payload
   field.
5. `responseArity` (`cmd.go:68-87`) and the error-arity special-case list (`client.go:163-170`) —
   unchanged unless v4 alters a response shape (it does not).
6. Result codes (`cmd.go:29-39`) and `resultNames` (`cmd.go:41-51`) — unchanged semantics; the
   `MoveAxisRenew` per-axis `13` handling (`control.go:97-107`) is unchanged.
7. `parseState`/`parseCaps`/`parseConfig` field sequences — unchanged (CAPS/STATE/CONFIG_GET layouts
   are unchanged).
8. Retired id 7: the mount model must not call `TrackingUpdate`; `SetTrackingRate` re-targets the
   unified `Tracking`.

**No v3 compatibility, fallback or translation.** The temporary v4-firmware / v3-gateway
incompatibility is intentional during development and must not be operationally deployed before
ASTRO01.7.6.

---

## 6. Consumer simplification inventory

MOUNT v4 moves the following multi-command sequences out of the gateway (firmware owns the
transition):

1. **`closeContinuousForFinite` + TRACKING_STOP/SLEW_AND_TRACK split** (`slew.go:38-63`, called at
   `slew.go:108`): GOTO collapses to a single `SlewTo`/`SlewAndTrack` (SLEW_TO/SLEW_AND_TRACK admitted
   from TRACKING). Removes the "TRACKING_STOP → fresh re-observe → SLEW_AND_TRACK/SLEW_TO" compound.
2. **`MoveAxisBy` (`move_relative.go:29`)** — E532: issues SLEW_TO without closing; becomes a plain
   `SlewTo` (firmware admits SLEW_TO from TRACKING).
3. **`FindHome` (`park.go:47`)** — E533: issues SLEW_TO(0,0) without closing; becomes a plain
   `SlewTo(0,0)`.
4. **`SetTracking` idempotence + reconciliation** (`tracking.go:44-77`, `reconcileTrackingDisable`
   `:102-120`, `reconcileTrackingEnable` `:127-144`): the fresh-`loadState` short-circuits and
   INVALID_STATE re-reads move into firmware admission (unified TRACKING idempotence).
5. **`SetTrackingRate`** (`tracking.go:183-189`): `TrackingUpdate` → unified `Tracking`.
6. **`SlewTo` double-plan / pre-validate-then-interrupt** (`slew.go:99-103`, `:115`): the firmware
   validates the destination before disturbing motion; the Go-side pre-plan and post-close re-plan
   collapse to one plan + one command.
7. **`AbortSlew` — the distinct intentions are preserved, not collapsed.** The approved behavior
   (`slew.go:150-261`) is retained and re-expressed under `opMu` + the v4 commands; it is **not**
   replaced by an unconditional TRACKING_STOP then TRACKING:
   - base-only maintained tracking → no motion command (no-op);
   - manual corrections → cancel the active manual axes (per-axis `MoveAxis(_,0)`) **without destroying
     the maintained base**;
   - timed guiding → the approved conditional STOP + tracking-restoration (`abortPreservingTracking`,
     safety-gated);
   - finite positioning → cancel positioning and any pending continuation, **without** implicit tracking
     restoration;
   - never restore tracking after LIMIT, FAULT, session replacement or uncertain position.
   The `TrackingStart` restore call becomes the unified `Tracking`; nothing else changes.
8. **Relative positioning (`MoveAxisBy`) is unchanged in behaviour.** E532 is resolved by dropping the
   close-first prerequisite (SLEW_TO is admitted from TRACKING), not by changing the relative→absolute
   transformation; the "relative SLEW preserves maintained tracking" question (§18.3) is **not** pursued
   unless a separate owner-approved decision supersedes it.

**Preserved (firmware-owned, not duplicated):** astronomical destination planning, reachability,
side-of-pier, site/time capture, and safety-intent handling (STOP, AbortSlew tracking preservation).
**Public property semantics (§5 of the owner decision):** `Slewing` is true during finite positioning
or while either manual MoveAxis component is active; maintained base tracking alone and PulseGuide
alone do not imply `Slewing`. `Tracking` remains derived from `tracking_maintained`.

---

## 7. Confirmed defects vs potential risks

- **E530 — obsolete-intent window (confirmed, remedied by A3, superseded by opMu).** Composite ops
  observe state then issue motion with no serialization. A3's epoch/admission closed it; `opMu` removes
  the need for the epoch entirely.
- **E531 — stale proto registry (confirmed, corrected; documentation only).** No gateway code change.
- **E532 — `MoveAxisBy` SLEW_TO without close (confirmed, open).** Resolved by GO-CP1 + GO-CP3 (SLEW_TO
  from TRACKING); no close-first needed.
- **E533 — `FindHome` SLEW_TO(0,0) without close (confirmed, open).** Same resolution.
- **E534 — public `Slewing` false during MoveAxis (confirmed, open; predicate established).** The
  predicate is **already decided** (not reopened): public `Slewing` is true during finite positioning
  (`State == "slewing"`) **or** while either manual MoveAxis component is active
  (`move_axis_ra_active || move_axis_dec_active`); maintained base tracking alone and PulseGuide alone
  do **not** imply `Slewing`. Root cause is the derivation `slewingState(s) = s.State == "slewing"`
  (`state.go:15-17`, `:183-189`); the fix is a **public-property derivation change** (a gateway-side
  predicate), not a firmware change, and is **not** implied by the mechanical command change. It is a
  distinct GO-CP3 work item with its own regression.

**Not assumed resolved by the migration:** E534's public `Slewing` predicate (a distinct GO-CP3 change,
not implied by the mechanical command change); the experimental 100 ms renewal interval and 250 ms
authorization lifetime (measured, not asserted); the owner-observed movement-during-tracking
regressions (joystick/GOTO/HOME) traced in 7.5.5 §21 — they become firmware-admitted paths under v4
and must be re-verified end-to-end, not assumed fixed. Relative positioning (`MoveAxisBy`) behaviour is
unchanged unless a separate owner-approved decision supersedes it.

---

## 8. Regression traceability (GOV-006)

- **Retain:** `mountproto` literal-wire tests (re-expressed for v4: TRACKING 2-arg, SLEW_AND_TRACK
  4-arg, retired id 7); the mount-model deterministic regressions (tracking idempotence, motion intent,
  abort slew, config/persistence, geometry); the PERF01 cache/session harness (coalescing, freshness,
  selective invalidation, obsolete-session isolation, terminal closure); the renewal/authorization
  regressions.
- **Re-express:** epoch/admission-specific tests become `opMu`-serialization tests.
- **Add (strictly required):** concurrent-identical-operation tests (two `MoveAxis`, two
  `SetTracking`, GOTO+STOP) asserting serialization and no interleaved wire writes — this is also the
  explicit regression that verifies `opMu` closes **E530** (a concurrent STOP/invalidator can no longer
  interleave a composite's observation and final command); E532/E533 command-sequence tests (single
  SLEW_TO, no TRACKING_STOP); the E534 public-`Slewing` regression
  (`Slewing == true` iff finite positioning or either manual axis active); v4 handshake (incompatible
  v3 rejection); AbortSlew intent-preservation cases (base-only no-op, manual-cancel-preserves-base,
  timed-guide conditional restore, finite-positioning cancel, never-restore-after-LIMIT/FAULT/replacement/
  uncertain).
- **Distinct responsibilities:** protocol (mountproto), mechanical (firmware host suite), astronomical
  (mount model geometry/planning), public API/UI (Alpaca + Wails). The historical functional
  integration coverage migrates into Go per the approved plan (7.5.5 §22), preserving GOV-006
  traceability.
- **Not proof of coverage:** a passing count is not business-rule coverage; each of the 60 mechanical
  baseline combinations maps to firmware host coverage (owner-accepted), while the gateway's
  protocol/admission rows map to mountproto + mount-model tests, and CDC/physical cells remain pending.

---

## 9. Implementation checkpoint plan (proposed GO-CP1…GO-CP5)

The proposed sequence is dependency-driven and each checkpoint is independently compilable and
testable:

- **GO-CP1 — Protocol migration (v3 → v4).** `internal/mountproto` + `internal/proto`: version 4,
  `Tracking` (id 6, 2-arg), retire id 7, `SlewAndTrack` (4-arg), drop `max_expected_velocity_dps`;
  update literal-wire fixtures and the handshake/incompatible tests. Includes the **indispensable
  consumer signature adjustments** needed to keep the tree compiling — the mount model's call sites for
  the changed builders (`TrackingStart`→`Tracking`, drop the `max_expected_dps` argument,
  `TrackingUpdate`→`Tracking`, `SlewAndTrack` 4-arg) — **without** the consumer redesign of GO-CP3 and
  **without** compatibility wrappers. Keeps A3 intact. *Each change carries its directly relevant
  regressions; this checkpoint is independently compilable and testable.*
- **GO-CP2 — Replace A3 with `opMu`.** Introduce `opMu` (public commands, renewal, fresh reads, and
  connect/disconnect all serialized; valid cache hits exempt); delete `intentEpoch`/`stopPendingCount`/
  `beginInvalidation`/`beginStop`/`finishStop`/`admissionHook`/`motionHooks`/`errIntentInvalidated` and
  the `captureMotionIntent` epoch gate; collapse the `OnResponse` authorization publication to a direct
  session-bound write under `opMu`; convert internal compound calls to `…Locked`; re-express the
  epoch/admission tests as serialization tests, and add the concurrent-serialization (E530) regression.
  `reqMu` is demoted to transport integrity. *Independent of GO-CP1 in principle; do after GO-CP1 to
  avoid overlapping edits.*
- **GO-CP3 — Consumer simplification + E532/E533/E534.** Remove `closeContinuousForFinite` and the
  SetTracking/SetTrackingRate reconciliation; `MoveAxisBy`/`FindHome` become single SLEW_TO (behaviour
  otherwise unchanged); fix the public `Slewing` derivation to the established predicate (E534:
  finite positioning or either manual axis active). Preserve AbortSlew's distinct intentions (§6).
  Depends on GO-CP1 (firmware owns transitions) and GO-CP2 (no epoch/admission to unwind). *Re-verify
  the §21 movement-during-tracking regressions end-to-end here; each defect carries its own regression.*
- **GO-CP4 — Integration coverage consolidation.** Migrate the historical functional integration
  coverage into Go; complete Alpaca + CDC + frontend coverage. GO-CP4 **consolidates** the
  already-written per-checkpoint correctness tests into integration form; it does **not** postpone
  essential correctness regressions — those are delivered in GO-CP1–GO-CP3.
- **GO-CP5 — Final acceptance.** Coordinated firmware+gateway activation readiness; physical/bench
  validation gating; owner full-regression execution; documentation consolidation (ASTRO01.7.6/7.7
  sequencing).

**Sequence evaluation (recommendation):** keep GO-CP1 → GO-CP2 → GO-CP3 → GO-CP4 → GO-CP5. GO-CP1
must precede GO-CP3 (consumer simplification depends on v4 admission); GO-CP2 should follow GO-CP1
(shared command-path edits) but its only hard dependency is the `opMu` design, so it could in principle
be parallelized only at the cost of merge churn — sequential is cheaper. GO-CP4 is a dedicated
integration-consolidation pass (its tests are written per checkpoint in GO-CP1–GO-CP3, then assembled
into the integration form); it is **not** a place to postpone correctness tests. **No adjustment to the
checkpoint count is required; the order is the recommendation.**

---

## 10. Dependencies, acceptance criteria, remaining prerequisites

- **Dependencies:** firmware v4 frozen (done); gateway at 7.5.4 (done); `opMu` design (this document).
  The E534 `Slewing` predicate is **established** (§7) and is not a dependency; relative positioning is
  unchanged and the §18.3 "relative SLEW preserves maintained tracking" question is **not** pursued
  unless separately owner-approved.
- **Acceptance criteria (per checkpoint):** compile + directly relevant focused tests green
  (incremental policy, NRM-HA firmware host default, no full suite until owner acceptance); each defect
  regression (E532/E533/E534, concurrent serialization closing E530) passes; GOV-006 traceability
  updated.
- **Remaining integration prerequisites:** ASTRO01.7.6 coordinated operational deployment is the only
  point at which the v4 gateway may be used against a live mount; physical validation (REF02 integral,
  MA04 drift, MA05 under-load, the continuous ceiling and authorization timing) remains pending and
  gates final acceptance; ASTRO01.7.7 (obsolete C astronomy cleanup) is a later stage and must not be
  done in GO-CP0…GO-CP5.
- **Explicit non-goals:** no v3 compatibility/fallback/translation; no queues/actors/schedulers/epochs/
  generic device abstractions; no firmware or accessory protocol changes; no premature astronomy
  removal.

---

## References

Authoritative cross-component documents live in `mount_firmware` (the central product documentation
home); the gateway's own analyses live here (`mount_panel/docs/`).

- `mount_firmware/docs/audit/ASTRO01_AUDIT.md` K.3.132–K.3.141 (firmware checkpoints, owner-accepted).
- `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md` (v4), `PROTO01_COMMON.md`, `PERF01.md`.
- `mount_firmware/docs/analysis/ASTRO01_COMMAND_SEMANTICS_REVIEW.md` §17 (normative v4 admission matrix).
- `mount_firmware/docs/analysis/ASTRO01_7_5_5_INTEGRATED_VALIDATION_ANALYSIS.md` §28 (opMu proposal),
  §20–§22 (E532/E533/E534).
- Gateway source: `internal/mount/` (model), `internal/mountproto/` (v4 client), `internal/proto/csv.go`
  (transport), `internal/mountaplaca/`, `internal/ui/`, `internal/statecache/`.

---

## GO-CP1 implementation record

**Status:** implemented and owner-validated. No A3 removal (opMu is GO-CP2); no consumer
redesign; no astronomical or accessory change.

**Protocol migration (`internal/mountproto/`).** `ProtoVersion` 3→4; `CmdTrackingStart` (id 6) renamed
`CmdTracking`, `CmdTrackingUpdate` (id 7) removed, all other ids preserved; `TrackingStart` replaced by
`Tracking(raVelocityDps, decVelocityDps)`; `TrackingUpdate` removed; `SlewAndTrack` reduced to four
parameters. `max_expected_velocity_dps` removed from both request builders and from the
`events.MountCommand` audit payload (`MaxExpectedDps` field deleted); the `event_mount_command`
table's `max_expected_dps` column is retained-but-never-written to avoid a schemaVersion bump and
audit-history loss (documented in `internal/events/schema.go`).

**Indispensable consumer adjustments (`internal/mount/`).** `slew.go` (SLEW_AND_TRACK call + the
AbortSlew `TrackingStart` restore → `Tracking`), `tracking.go` (SetTracking `TrackingStart` → `Tracking`;
SetTrackingRate `TrackingUpdate` → `Tracking`). The A3 epoch/admission machinery and the
close-continuous/reconciliation sequences are unchanged (GO-CP2/GO-CP3).

**Regression.** `internal/mountproto` wire-contract + handshake fixtures re-armed for v4 (proto 4,
TRACKING 2-arg, SLEW_AND_TRACK 4-arg, id 7 removed); `internal/mount` abort-slew and
tracking-idempotence fixtures re-armed for the 2-arg TRACKING wire format. Explicit MOUNT v3 rejection
coverage (`TestHandshakeIncompatibleProto` asserts a proto-2 firmware is refused and the gateway
reports proto 4).

**Executed (focused, gateway only).** `go build ./...` clean; `go test ./internal/mountproto/...
./internal/events/... ./internal/mount/...` all pass; `go test -race ./internal/mountproto/...
./internal/mount/...` all pass. No firmware host tests, no hardware/CDC, no frontend/accessory suites.

**Remaining dependencies.** GO-CP2 (opMu replaces A3) → GO-CP3 (consumer simplification + E532/E533/
E534) → GO-CP4 (integration consolidation) → GO-CP5 (acceptance). Operational deployment remains
deferred to the coordinated activation stage (ASTRO01.7.6).

---

## GO-CP2 implementation record

**Status:** implemented and owner-validated. `opMu` replaces A3; no consumer redesign (that is
GO-CP3), no astronomical or accessory change, no firmware change.

**Lock hierarchy.** One `opMu sync.Mutex` per mount (`internal/mount/mount.go`) serializes every
firmware round-trip — public commands, authorization renewal, fresh STATE/CONFIG_GET acquisitions and
connect/disconnect — as one logical device operation. Lock order (single total order, no cycle):
`opMu → reqMu → mu` for commands/renewal/fresh reads (the transport acquires `reqMu`, session/auth
reads and outcome publication acquire `mu`); `opMu → mu` for disconnect/session teardown; `configMu →
mu` and `limitsMu` retain their order, nested under `opMu` on the mutation paths that also issue
commands. A valid cache hit never acquires `opMu`. `reqMu` (`internal/proto/csv.go`) is demoted to
transport data-integrity (id allocation, pending map, framing, write/wait).

**Removed A3 mechanisms.** `intentEpoch`, `stopPendingCount`, `beginInvalidation`, `beginStop`,
`finishStop`, `stopPending`, `admissionHook`, `motionHooks`, `errIntentInvalidated`, the
`captureMotionIntent` epoch/stop gate, and the `reconcileTrackingEnable`/`reconcileTrackingDisable`
INVALID_STATE re-reads (`internal/mount/motion_intent.go`, `tracking.go`). The transport
`Admit`/`OnResponse` hook plumbing is removed: the authorization publication (`storeAuth`/`clearAuth`/
`applyRenewalOutcome`) is now a **direct, session-bound write under `opMu`** (the `m.conn == c` guard
remains the obsolete-outcome check), fed from `MoveAxis`'s returned transaction id and `MoveAxisRenew`'s
returned outcomes. The hook infrastructure is removed **completely**: the `mountproto.RequestHooks` type
and the `hooks ...RequestHooks` parameters on every command builder are gone, and the transport's
`RoundTripRequest` (with its `admit`/`onResponse` plumbing) is removed — `proto.CSVClient` now exposes
only `RoundTrip` and `RoundTripAudited` (audit-only). `Mount.stateConfig` (dead code) is removed.

**Lifecycle invariants.** Session and authorization identities are captured **after** `opMu`; an
obsolete worker cannot issue or publish against a replacement session because it cannot acquire `opMu`
until the replacement has swapped `m.conn`, and its captured client fails the `m.conn == c` check.
Session-error teardown does not re-acquire `opMu` (`onSessionError` → `disconnectLocked`); the
background `watch` goroutine and public `Disconnect` acquire `opMu` without holding `mu`. No path waits
under `opMu` for a cache refresh, worker or physical movement completion.

**Compound operations.** `SlewTo`, `AbortSlew`, `MoveAxisBy`, `PulseGuide`, `SetTracking`,
`SetTrackingRate` hold `opMu` across their whole sequence and read **fresh** STATE/CONFIG via
`loadStateLocked`/`loadConfigLocked` (bypassing the cache), so they never re-acquire `opMu`. The public
read path (`state`/`config`/`observe`) keeps the snapshot cache with a loader
(`loadState`/`loadConfig`) that acquires `opMu` on a miss; `statecache` itself is unchanged.
`closeContinuousForFinite` and the AbortSlew safety conditions are retained (consumer simplification is
GO-CP3).

**Retained.** `reqMu` (transport integrity), `mu` (state), the `m.conn == c` session-identity guard, the
authorization publication (as a direct write), the renewal worker (now acquiring `opMu` per renewal),
`configMu`, `limitsMu`, the 800 ms snapshot TTL, refresh coalescing, cache invalidation and session
isolation (PERF01). The experimental 100 ms renewal cadence and 250 ms firmware authorization lifetime
are preserved as configuration, not guarantees.

**Regression.** `motion_intent_test.go` re-expressed the authorization publication against the
direct-write API (storeAuth/clearAuth/applyRenewalOutcome) and added two deterministic concurrency
regressions: `TestStopSerializesBehindHeldOperation` (a global STOP queues behind a held operation) and
`TestAbortSlewSerializesBeforeGlobalStop` (the full AbortSlew tracking-restoration sequence — internal
STOP, post-stop STATE verification, restoration TRACKING — is serialized under `opMu`, so a concurrent
global STOP cannot interleave between the verified post-stop STATE and the TRACKING, and no obsolete
restoration occurs — the E530 guarantee). The A3-specific tests (epoch ownership, stop-pending gate,
admission predicate) were removed; `tracking_idempotence_test.go` dropped the reconciliation tests and
asserted the no-reconciliation wire (a genuinely-busy state surfaces its error directly).
`internal/mountproto` gained `TestHandshakeRejectsV3Proto` (a MOUNT v3 firmware answering the v4
handshake with result OK but proto 3 is refused), preserving the existing generic mismatch test.

**Executed (hardware-free).** `go build ./...` clean; `go vet ./...` clean; `go test ./...` all pass
(all test-bearing packages); `go test -race ./...` all pass, no data races. No firmware host tests, no
hardware/CDC, no real-device Alpaca integration.

---

## GO-CP3 implementation record

**Status:** implemented and owner-validated. Consumer simplification only: no firmware change, no
`opMu` redesign, no new mechanical business-rule layer, no astronomical change.

**Removed mechanical orchestration.** `closeContinuousForFinite` (the v3 "TRACKING_STOP → re-observe →
re-plan" close-first compound) is deleted; `SlewTo` is now one plan + one command. The plan runs once
(no pre-validate-then-interrupt, no post-close re-plan); an unreachable destination returns the existing
`ResultOutOfRange` "target unreachable" error with **no command issued**, so a rejected GOTO leaves the
maintained session intact. The command is selected from the maintained intent `trackingState(s)`:
`SlewAndTrack` (with the selected tracking rate) when maintained, else `SlewTo`.

**E532 / E533 — relative positioning and HOME.** Resolved: `MoveAxisBy` and `FindHome` are single
`SLEW_TO` (no close-first, no implicit tracking restoration), admitted directly by the firmware from
REST or TRACKING. Their behaviour (relative→absolute transformation; HOME as a mechanical-origin slew,
not an astronomical operation) is unchanged; the resolution is locked in by `TestMoveAxisBySingleSlewTo`
and `TestFindHomeSingleSlewTo`.

**E534 — public `Slewing` predicate.** The single derivation point `slewingState`
(`internal/mount/state.go`) now returns true for finite positioning (`State == "slewing"`) **or** an
active manual MoveAxis component (`move_axis_ra_active || move_axis_dec_active`); maintained base
tracking alone and PulseGuide alone do not imply slewing. `trackingState` remains derived from
`tracking_maintained`. One predicate serves `Slewing()`, `DeviceState().Slewing` and the `Status()`
movement-history `Moving` flag (whose documented intent is "slewing or moving an axis"). Locked in by
`TestSlewingPredicate`.

**Arrival-time prediction — remaining integration consideration.** Go predicts the mechanical
destination from its earlier STATE observation, while the firmware plans the executed trajectory from
the post-stop position after admitting the command; the single-plan (no close-first) therefore does
**not** guarantee that arrival prediction is unchanged or better. This is a remaining
integration-accuracy consideration to be verified in GO-CP5, not a claim. No speculative compensation is
added.

**`SetTracking` / `SetTrackingRate`.** Already simplified in GO-CP2 (unified TRACKING, no
reconciliation); no further change. The fresh-STATE short-circuits are public idempotence (avoid a
redundant/no-op command), not duplicated firmware admission, and are preserved; the "disable during a
finite slew is not silently satisfied" branch is retained. `TestSetTrackingRateDoesNotEstablishTracking`
and `TestSetTrackingRateHotUpdatesMaintained` lock in "changing stored tracking configuration does not
establish maintained tracking".

**Regression.** New `internal/mount/slew_test.go` (`TestSlewToFromRestUsesSlewTo`,
`TestSlewToFromMaintainedUsesSlewAndTrack`, `TestSlewToDuringManualMovementUsesSlewTo`,
`TestSlewToDuringPulseGuideUsesSlewAndTrack`, `TestSlewToUnreachableNoMotion` (from maintained
tracking), `TestFindHomeSingleSlewTo` (exact SLEW_TO(0,0) wire), `TestMoveAxisBySingleSlewTo` (during
tracking), `TestParkDuringMovementNoStop`, `TestSlewingPredicate`) plus the two tracking-rate tests;
existing AbortSlew, tracking-idempotence, cache and opMu-serialization regressions are preserved.

**Executed (hardware-free).** `go build ./...` clean; `go vet ./...` clean; `go test -count=1 ./...` all
pass; `go test -race -count=1 ./...` all pass, no data races; `go test -c -tags integration` compiles
`./test/alpaca/` and `./test/cdc/` (no real-device execution). No firmware host suites.

---

## GO-CP4 implementation record

**Status:** implemented and owner-validated. Test and documentation consolidation: one small,
owner-directed production correction (§7), plus regression traceability and gap-filling. No firmware
change, no `opMu` redesign, no unrelated refactor.

**§7 — local authorization invalidation after finite positioning.** The gateway's local `authID` was not
cleared after a successful finite-positioning admission (`SLEW_TO`/`SLEW_AND_TRACK`); the firmware safely
terminates the current motion (manual-cancel) and invalidates the manual authorization on admission
(termination matrix C.5), and the v3 `closeContinuousForFinite` had cleared it — GO-CP3's single-command
rewrite dropped that `clearAuth`. Fixed consistently across all three finite-positioning consumers:
`SlewTo` (SLEW_TO/SLEW_AND_TRACK), `MoveAxisBy` (SLEW_TO) and `FindHome` (SLEW_TO(0,0)) now call
`m.clearAuth(c)` after a successful command, preserving authorizations on rejection (which disturbs no
motion). Regressions seed `authID` and assert it is cleared on success and preserved on rejection
(`TestSlewToDuringManualMovementUsesSlewTo`, `TestSlewToDuringManualCorrectionUsesSlewAndTrack`,
`TestMoveAxisBySingleSlewTo`/`TestMoveAxisByRejectionPreservesAuth`,
`TestFindHomeSingleSlewTo`/`TestFindHomeRejectionPreservesAuth`).

**Historical regression traceability.** The firmware host/proto/proto_unit scenarios (audit K.4 and
`mount_firmware/test/{host,proto,proto_unit}`) are classified against their Go equivalents:

- **Retained (firmware-owned, not duplicated):** fine-positioning/RAMP/curve/step-generator, microstep and
  peak selection, slew-duration, executed-displacement and tracking-terminates-at-limit proofs
  (`test_trk.py`, `test_slew_completion.py`, …). The gateway re-verifies the *observable* outcome where it
  is exposed via Alpaca (`TestSlewSettleTimeHonest`, `TestTrackingKeepsRAStable`, `TestSlewSettleTimeHonest`).
- **Migrated (C/Python functional → Go Alpaca):** GOTO from REST/tracking/meridian, HOME/PARK/UNPARK,
  MoveAxis (both axes, reverse, limit, out-of-range), PulseGuide (admission, directions, rates),
  tracking enable/disable/rate, AbortSlew, SET_HOME, limits, reference uncertainty, invalid-request
  preservation — `test/alpaca/*` (~120 tests).
- **Migrated (→ Go unit):** the authorization/renewal/idempotence/serialization guarantees —
  `internal/mount/*_test.go` (storeAuth/clearAuth/applyRenewalOutcome, renewal, AbortSlew, tracking
  idempotence, E530/E534, opMu serialization) and `internal/mountproto/*_test.go` (v4 wire contract).
- **Covered by an equivalent regression:** fine-correction and double-rounding exact-origin cases remain
  firmware-host-owned (the gateway has no mechanical-resolution view); the gateway's HOME-arrival is the
  `TestFindHome*`/`TestHomeParkCelestialDistinct` observable subset.
- **Split across layers:** HOME exactness (host) vs HOME admission/rejection (Alpaca/CDC); tracking
  termination (host) vs public Tracking/Slewing semantics (Alpaca E534).
- **Superseded (approved business-rule change):** the v3 close-first GOTO, `TrackingStart`/`TrackingUpdate`,
  and the `Slewing`-during-MoveAxis=E534 predicate were replaced by the v4 unified admission and the
  established Slewing predicate — their former C/Python equivalents are obsolete.
- **Pending (hardware/bench, GO-CP5):** STOP-during-fine-correction, injected final-position-verification
  mismatch, real-device Alpaca/CDC execution, and the E530 regression-strengthening observation.

**Alpaca gap-fill.** Added `TestGotoDuringManualMovement` (GOTO during an active manual correction:
SLEW_AND_TRACK preserves the maintained base, the manual component is cancelled) and
`TestGotoDuringGuiding` (GOTO during an active timed correction preserves maintained tracking). Both
compile under `-tags integration`; execution is owner-side (GO-CP5).

**CDC / UI.** `test/cdc/` remains focused on transport/lifecycle (7 tests) and compiles; the frontend
pure-logic suite (`app-logic.test.js`, 27 tests) covers site parsing/persistence, status, joystick,
focuser/sensor and E535 — no new frontend framework, no UI/backend e2e added (that is owner-side).

**Executed (hardware-free).** `go build ./...` clean; `go vet ./...` clean; `go test -count=1 ./...` all
pass (17 test-bearing packages); `go test -race -count=1 ./...` all pass, no data races; `node --test`
(frontend) 27/27 pass; `go test -c -tags integration` compiles `./test/alpaca/` and `./test/cdc/`
(compiled-only). Firmware host suites and real-device integration are owner-side and not run here.

---

## GO-CP5 implementation record

**Status:** implemented, pending owner validation. Audit, regression-strengthening and integration-campaign
documentation only; no production change, no firmware change.

**§3 — Final architecture audit (source-verified).** The implementation matches the approved
architecture: mechanical business rules are firmware-owned (the gateway issues single commands and never
re-implements admission/termination); astronomical planning and public operation intent are Go-owned
(`internal/mount/geometry.go`, `slew.go`, `tracking.go`); the MOUNT v4 protocol (`internal/mountproto`,
`ProtoVersion = 4`) matches the authoritative specification; the A3 coordination infrastructure is fully
removed (`intentEpoch`, `stopPendingCount`, `Admit`/`OnResponse`, `RoundTripRequest` — none remain); every
firmware round-trip participates in `opMu` serialization and valid cache hits stay `opMu`-independent
(`loadState`/`loadConfig` loaders acquire `opMu`; `statecache` is unchanged); no recursive locking or
worker/cache-refresh deadlock (the `opMu → reqMu → mu` total order and `disconnectLocked`/`…Locked` paths
hold); renewal captures session+auth identities under `opMu` (`renewal.go`); obsolete sessions cannot
issue or publish (`m.conn == c` guard); PERF01 freshness/coalescing/invalidation/isolation are preserved
(`cache_test.go`); no redundant mechanical orchestration remains (`closeContinuousForFinite` removed);
E530/E532/E533/E534 match their recorded evidence; and all three finite-positioning consumers
(`SlewTo`/`MoveAxisBy`/`FindHome`) invalidate local manual authorizations on successful admission. No
substantive defect found; no cosmetic refactor proposed.

**§4 — Regression strengthening.** `TestAbortSlewSerializesBeforeGlobalStop` (the compound E530
regression) is now fully deterministic — the arbitrary `time.After` was removed; the gate holds
AbortSlew's `opMu` across the whole compound (internal STOP → post-stop STATE verification → restoration
TRACKING) and the exact wire `2,1 → 13,2 → 2,3 → 6,4 → 13,5` proves the concurrent global STOP cannot
interleave between the verified post-stop STATE and the restoration TRACKING, and that no obsolete
restoration occurs after the STOP. `TestStopSerializesBehindHeldOperation` (individual round-trip) is
retained as the lower-level case. `TestGotoDuringManualMovement` records its known limitation explicitly
(the manual component's liveness at the exact GOTO-admission instant is not established given the 250 ms
authorization lifetime); the maintained-tracking-preserved assertion is the meaningful coverage.

**§5 — Regression traceability (scenario level).** The historical C/Python functional scenarios are
accounted for as: **Executed and owner-validated** (firmware host/proto suites, owner-run); **Executed by
the agent (hardware-free Go)** (`internal/mount`, `internal/mountproto`, `internal/statecache` unit +
behavioral regressions, frontend `node --test`); **Compiled only** (`test/alpaca`, `test/cdc` under
`-tags integration`); **Pending real-device validation** (the Alpaca/CDC suites, Wails UI/backend);
**Superseded by approved business rules** (v3 close-first GOTO, `TrackingStart`/`TrackingUpdate`,
E534-old-Slewing, `max_expected_velocity_dps`); **Known limitations** (GOTO-during-manual liveness,
arrival-prediction accuracy, STOP-during-fine-correction, injected verification-mismatch). Historical
tests are preserved until their replacements are validated; passing unit tests alone are not claimed as
complete functional equivalence.

**§6 — Integration campaign (owner-executed, ordered).** Documented below as the normative sequence with
per-stage commands, prerequisites, profile/protocol expectations, motion/non-motion separation, safe
setup/cleanup, expected outcomes, abort criteria and acceptance evidence. Order: Monturita → NRM-HA →
BFT. Physical validation requirements (REF02, MA04, MA05, continuous velocity ceilings, authorization
timing, arrival-prediction accuracy) are preserved.

**Executed (hardware-free).** `go build ./...` clean; `go vet ./...` clean; `go test -count=1 ./...` all
pass (17 packages); `go test -race -count=1 ./...` all pass, no data races; `node --test` (frontend)
27/27; `go test -c -tags integration` compiles `./test/alpaca/` and `./test/cdc/` (compiled-only). No
firmware host suites, no hardware/serial/CDC/Alpaca execution.

### Integration campaign (owner-executed) — per-stage plan

The gateway is executed from `~/Dev/mount_panel`; the firmware from `~/Dev/mount_firmware`. Every stage
preserves HOME and `position_uncertain` (never `set_home` to correct drift or clear uncertainty), and a
stage that loses position certainty or fails a return-to-origin aborts the motion section. The CDC and
Alpaca stages must not run concurrently against the same serial port (CDC owns the port directly; the
gateway owns it via `Detect`).

1. **Build + flash MOUNT v4 firmware (Monturita first).** `cd ~/Dev/mount_firmware && make flash` (one
   ESP32 connected; profile selected by `NRM_TEST_PROFILE`/build config). Expected: `device_type=0`,
   `proto=4`, the profile's `device_id`. Abort on bootloader/write failure.
2. **Firmware Python CDC communication tests.** `make -C test test-proto` (or `test/proto` client)
   against the flashed profile — non-motion framing/handshake/idempotency/session conformance. No HOME
   redefinition; abort on `position_uncertain`.
3. **Firmware Python CDC motion tests (supervised).** `make -C test test-cdc NRM_TEST_PROFILE=…` — the
   mechanical modules with HOME-preservation rules throughout; abort on lost position certainty or a
   failed return-to-origin.
4. **Go CDC transport/session/renewal.** `cd ~/Dev/mount_panel && go test -tags integration -run '…'
   ./test/cdc/` against the single connected device (gateway stopped). Covers handshake/CAPS/STATE/
   CONFIG_GET, session replacement, independent-axis authorization, STOP, reconnect.
5. **Go Alpaca functional integration.** `cd ~/Dev/mount_panel && go test -tags integration ./test/alpaca/`
   with the gateway serving on `127.0.0.1:11111`; covers GOTO/MoveAxis/PulseGuide/tracking/HOME/PARK/
   SET_HOME/limits/reference/AbortSlew/DeviceState per the suite. Non-motion (property/limits) and motion
   (GOTO/MoveAxis) tests are separated; run non-motion first.
6. **Real Wails UI/backend.** Launch the desktop UI and exercise site settings, connection, joystick
   (direction/speed/release), tracking, HOME/PARK/STOP, control enablement, status and error presentation.

Acceptance evidence: per-stage pass counts, exact wire/property observations, and the preserved
HOME/`position_uncertain` state across the whole campaign. Failure criteria: any safety precondition
violation, lost position certainty, or an unresolved confirmed defect — stop and report, do not re-home
or clear uncertainty to proceed.

### Owner-executed firmware CDC validation + Go fixture correction

The owner executed the firmware Python CDC validation across all three profiles (NRM-HA, BFT, Monturita):
**129 passed, 7 intentional skips, zero failures per profile** — the MOUNT v4 firmware's CDC protocol and
motion behaviour are owner-validated. The first Go CDC communication run exposed one stale v3 assertion:
`TestHandshakeCaps` asserted `proto = 3`; corrected to `proto = 4`. The `test/cdc/` and `test/alpaca/`
fixtures were then reviewed against the v4 contract: no remaining obsolete command/wire expectations were
found; stale "A3"/"MOUNT v3" comment references were corrected (`test/cdc/setup_test.go`,
`test/cdc/renewal_test.go`, `test/alpaca/limits_test.go`, `test/alpaca/session_test.go`). Production code
was not changed and no assertion was weakened. The corrected integration suites are recompiled
(`go test -c -tags integration`) for owner execution.

### Alpaca UTC fixture investigation and correction

The owner's first full Alpaca integration execution on Monturita exposed a common UTC rejection:
`PUT utcdate → ErrorNumber=1025, "invalid UTC 2026-09-28T02:00:00"`. Investigation (source + contract)
established this as a **fixture defect, not a production defect**: the shared fixture sent a bare ISO 8601
timestamp (`2026-09-28T02:00:00`) without the required `Z` UTC designator, while the gateway's `utcLayout`
(`"2006-01-02T15:04:05Z"`) and the already-passing `testUTC = "2020-01-01T00:00:00Z"` both require `Z`.
The ASCOM Alpaca UTCDate contract requires the `Z`; the gateway's strict parse (rejecting a non-UTC
timestamp as invalid value 1025) is correct.

Corrected centrally: `setupUTC` / `setupUTCPlus4h` constants (with `Z`) replace the ~11 duplicated no-`Z`
literals across `setup_test.go`, `cfg_test.go`, `got_sites_test.go`, `mer_test.go`, `ref_test.go` and
`stp_test.go`. The deterministic astronomical epoch is preserved (not replaced with the host clock), and
the invalid-date rejection test (`not-a-date`) is unchanged. The Go CDC campaign (communication + motion)
had already passed on NRM-HA, BFT and Monturita; the firmware CDC campaign remains 129 passed / 7
intentional skips per profile.

### Monturita integration — final corrections

The full Monturita Alpaca integration suite completed in 527.095 s with two failures, both diagnosed and
corrected (or classified) without production change.

**Finding 1 — obsolete FindHome admission expectation (`TestFindHomeMidGoto`).** Under MOUNT v4,
`FindHome` is `SLEW_TO(0,0)`, and finite positioning is rejected during SLEWING. The regression was
corrected to verify: FindHome during an active finite positioning operation is rejected (1035
INVALID_OPERATION); the original GOTO is undisturbed by the rejection; AbortSlew terminates it; a
subsequent FindHome succeeds; and HOME does not restore tracking. Production `FindHome` is unchanged
(no implicit STOP/AbortSlew).

**Finding 2 — snapshot invalidation during cleanup (`TestGotoDuringManualMovement`).** The cleanup's
`atpark` read returned `ErrSnapshotInvalidated` (E288, Alpaca 1025). Source evidence: `readState` returns
`ErrSnapshotInvalidated` when `statecache.Get` observes a generation change during a read while the
session stays valid, and `readErrorNumber` maps it to 1025 (the approved E288 mutation-invalidation
distinction — deliberately not a false 1027 disconnection). The renewal worker (started by `MoveAxis` and
still running during cleanup) is the trigger — tests without MoveAxis pass. Classification: **expected
session invalidation (E288), not a production concurrency defect** — opMu serialization, snapshot
publication and invalidation are all correct. The transient condition is retriable: the next read
self-heals with a fresh acquisition. Recorded as a remaining semantic consideration (not a confirmed
defect): a normal connected single-read Alpaca query surfaces a transient cache invalidation as "invalid
value" (1025); whether to add a bounded internal retry is an owner decision (production frozen).
`TestMutationInvalidationNotDisconnected` was strengthened to document the E288 retriable contract.

### Recurrent PERF01 snapshot invalidation — confirmed root cause + proposed correction

**Evidence.** The latest Monturita run (527.113 s) had one failure — `TestMoveTwoAxesDuringMaintainedTracking`
cleanup `atpark` read returned `ErrSnapshotInvalidated` (1025); the prior two scenarios (`TestFindHomeMidGoto`,
`TestGotoDuringManualMovement`) now pass. This is a recurrent cross-scenario failure, not a GOTO-specific one.

**Confirmed root cause (source-verified).** `opMu` serializes only the firmware round-trip, not the complete
cache acquisition/publication lifecycle. The exact sequence:

1. `readState` calls `statecache.Get` with `loadState` as the loader.
2. `Get` captures `l.gen = generation` under the cache mutex, marks the loader active, and releases the cache
   mutex — **before** `loadState` acquires `opMu`.
3. `loadState` acquires `opMu` (the round-trip).
4. A command (e.g. `MoveAxis`, `SetTracking(false)`, `AbortSlew`) runs under `opMu` and calls `invalidateState`,
   which bumps the cache generation.
5. `loadState` releases `opMu`; `Get` commits and sees `l.gen != generation` → `ErrInvalidated` →
   `readState` maps it to `ErrSnapshotInvalidated` (session valid) → Alpaca 1025.

The race window is the gap between step 2 (generation captured, cache mutex released) and step 3 (`opMu.Lock`),
and the gap between step 5 (`opMu.Unlock`) and the commit. `invalidateState` runs under `opMu`, but the cache
generation capture and publication run outside `opMu`, so the two can interleave. The `statecache` itself is
correct (its `TestInvalidationDuringAcquisition` covers this) — the gap is in the mount's read-path design.

**Implemented correction (owner-approved increment).** Adopted the GO-CP0 §4.2 `getFresh` design for the
public read path. `statecache.Cache` gained a minimal `Peek` method (return the cached value when fresh,
without a loader). `readState`/`readConfig` now: (1) take a valid-cache-hit fast path (no `opMu`); (2) on a
miss, acquire `opMu` for the whole acquisition lifecycle — revalidate the session, re-check freshness under
`opMu` (double-checked locking), run `loadStateLocked`/`loadConfigLocked`, and publish — all before releasing
`opMu`. This moves the generation capture and the publication under `opMu`, eliminating both race windows
while preserving valid-cache-hit independence and PERF01 coalescing. The now-redundant public `loadState` /
`loadConfig` wrappers were removed. No new mutex/scheduler/epoch/retry was introduced; `statecache`'s
generation protection is unchanged; accessory behaviour is unchanged.

**Regression coverage.** `TestReadSucceedsDespiteCommandInvalidation` (a gated command holds `opMu`; a
concurrent `Slewing` read deterministically succeeds with a fresh snapshot — no `ErrSnapshotInvalidated`) and
`TestCacheHitIndependentOfOpMu` (a valid cache hit completes while a command holds `opMu`). `statecache`'s
standalone `TestInvalidationDuringAcquisition` is preserved. The earlier transient `-race` failure in
`TestMoveAxisSpeedPartialSuccessFirstAxis` was traced to the scheduling-yield loop in the (now-removed)
reproduction test, not to the renewal worker; with the deterministic synchronization it does not reproduce
(full `-race` suite stable across repeated runs).

**Additional observations.** (1) The run was initially rejected because the mechanical reference was uncertain
(`position_uncertain`) — a separate, pre-existing precondition, not the snapshot invalidation. (2) The stale
`TestSlewingDuringMoveAxis` comment claiming Slewing reports False during MoveAxis was corrected (E534 fixed
that in GO-CP3). (3) Recorded future requirement (not implemented): ASTRO01.7.7 removes the manual date/time
update button from Settings and its obsolete UI/Wails/Go consumers while preserving the public Alpaca UTCDate
contract.

### Wails functional validation — GOTO tracking preservation

**Evidence.** Firmware Host + standard CDC, Go CDC, and Alpaca integration passed across all three
profiles; K.3.151 (PERF01 read-path) is owner-validated. Manual Wails validation: all functionality passed
except one observed behavior — a GOTO while sidereal tracking is active did not preserve tracking after
positioning. `TestGotoPreservesTracking`, `TestGotoPreservesTrackingRate`, `TestGotoWithoutTrackingStaysOff`
(all Alpaca) pass.

**Source trace.** Alpaca GOTO (`putSlewToCoordinatesAsync` → `mount.SlewToCoordinates` → `mount.SlewTo`) and
Wails GOTO (`doSlewToCoordinates` → `ui.App.SlewTo` → `mount.SlewTo`) converge on the **same** `mount.SlewTo`,
which selects `SlewAndTrack` when `trackingState(s)` and `SlewTo` otherwise. The astronomical GOTO is correct
and identical for both consumers.

**Root cause (confirmed from source + owner clarification).** The "Movement" tab has two distinct slew
operations: "Slew to Coordinates" (`doSlewToCoordinates` → `mount.SlewTo` → `SLEW_AND_TRACK`/`SLEW_TO`,
preserves tracking) and the **"Manual Slew"** relative ◀▶ nudge (`doSlew` → `mount.MoveAxisBy` → `SLEW_TO`,
does **not** preserve tracking). The owner confirmed "GOTO" refers to the **"Manual Slew"** section. `MoveAxisBy`
issues `c.SlewTo(ra, dec)` with no `trackingState(s)` check — the E532 design (GO-CP0 §6 point 8: "relative
SLEW preserves maintained tracking" is deferred pending an owner decision). `FindHome` (`SLEW_TO(0,0)`)
correctly does not restore tracking.

**Implemented correction (owner-approved, K.3.152).** `MoveAxisBy` now preserves maintained tracking by
reusing the same decision as `SlewTo`: when `trackingState(s)` it issues
`SlewAndTrack(dest, currentTrackingRaRateDps(), 0)`; otherwise `SlewTo(dest)`. The relative mechanical
destination calculation, authorization clearing (on success) / preservation (on rejection), session
handling and snapshot invalidation are unchanged; no preliminary STOP/TRACKING_STOP is introduced. This
supersedes the GO-CP0 §6 point 8 deferral. `FindHome` and the astronomical `SlewTo` are unchanged; no
firmware, protocol or frontend change.

**Regression coverage.** `TestMoveAxisByPreservesMaintainedTracking` (+ DEC variant), `TestMoveAxisByWithoutTrackingStaysOff`,
`TestMoveAxisByManualOnlyUsesSlewTo`, `TestMoveAxisByPreservesTrackingRate` (sidereal/lunar/solar) and
`TestMoveAxisByRejectionPreservesAuth`; `TestFindHomeSingleSlewTo`/`TestFindHomeRejectionPreservesAuth` remain
(FindHome still terminates tracking without restoration).
