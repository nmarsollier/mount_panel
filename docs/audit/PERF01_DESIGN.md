# PERF01 — Shared State Cache — Technical Design

**Status:** **implemented** in `mount_panel/internal/statecache`. (Historical
pre-implementation status, preserved: "technical design, corrected per owner review
(D01–D04, E239–E248). No implementation yet.")
**Scope:** `mount_panel`, all four device clients (MOUNT, EAF, FAN, AMB).
**Reference:** the canonical PERF01 contract is
[`mount_firmware/docs/specifications/PERF01.md`](https://github.com/nmarsollier/mount_firmware/blob/main/docs/specifications/PERF01.md);
this document is the canonical gateway design, and the implementation is
`mount_panel/internal/statecache`. Read `CLAUDE.md` in both repositories before reviewing.

The proposed architecture — a single reusable `Cache[T]`, the eight dynamic cache
instances, the approved freshness matrix, the invalidation matrix, and owner
decisions D01–D04 — is accepted. This revision resolves the concurrency contract
in full.

---

## 1. Purpose and non-goals

**Purpose.** Cache each device's state/config snapshot for a bounded freshness so
that concurrent or high-frequency consumers (the UI polling at ~1 Hz, N.I.N.A.
and PHD2 polling Alpaca properties) share a single CDC round-trip per freshness
window instead of one round-trip per property read.

**Non-goals (deferred until justified).** Adaptive polling, position
extrapolation, telemetry streaming, transport prioritization, background refresh
goroutines, and any caching inside `proto.CSVClient`. The firmware remains the
authority over deterministic motion and physical safety; the cache only reduces
redundant reads of the same snapshot.

**Principles.** KISS (one generic type, one rule per device), YAGNI (no metrics
framework, no DI, no strategy interfaces, no event-dispatching or callback
framework), DRY (one `Cache[T]`, not four hand-rolled caches).

---

## 2. Actual consumer audit

Every current acquisition in the gateway, mapped to the proposed freshness and
cache instance. "Fresh" in the *current* column means a wire read on every call.

### 2.1 MOUNT (model `internal/mount`, consumers `internal/alpaca_mount`, `internal/ui`)

| # | Source (file:func) | Consumer | Firmware command | Current acquisition | Proposed freshness | Cache instance | Invalidation | Audit / history |
|---|---|---|---|---|---|---|---|---|
| M1 | `state.go:RightAscension` | Alpaca `rightascension` | STATE | fresh | 100 ms | MOUNT STATE | §4.4 | none |
| M2 | `state.go:Declination` | Alpaca `declination` | STATE | fresh | 100 ms | MOUNT STATE | §4.4 | none |
| M3 | `state.go:SideOfPier` | Alpaca `sideofpier` | STATE | fresh | 100 ms | MOUNT STATE | §4.4 | none |
| M4 | `state.go:Slewing` | Alpaca `slewing` | STATE | fresh | 100 ms | MOUNT STATE | §4.4 | none |
| M5 | `state.go:Tracking` | Alpaca `tracking` | STATE | fresh | 100 ms | MOUNT STATE | §4.4 | none |
| M6 | `state.go:AtPark` | Alpaca `atpark` | STATE | fresh | 100 ms | MOUNT STATE | §4.4 | none |
| M7 | `state.go:AtHome` | Alpaca `athome` | STATE | fresh | 100 ms | MOUNT STATE | §4.4 | none |
| M8 | `state.go:IsPulseGuiding` | Alpaca `ispulseguiding` | STATE | fresh | 50 ms | MOUNT STATE | §4.4 | none |
| M9 | `astronomy.go:Altitude` | Alpaca `altitude` | STATE + CONFIG_GET | fresh | 100 ms / 1000 ms | MOUNT STATE + CONFIG | §4.4 | none |
| M10 | `astronomy.go:Azimuth` | Alpaca `azimuth` | STATE + CONFIG_GET | fresh | 100 ms / 1000 ms | MOUNT STATE + CONFIG | §4.4 | none |
| M11 | `astronomy.go:SiderealTime` | Alpaca `siderealtime` | STATE | fresh | 100 ms | MOUNT STATE | §4.4 | none |
| M12 | `device_state.go:DeviceState` | Alpaca `devicestate` | STATE + CONFIG_GET | fresh (one STATE + one CONFIG) | 100 ms / 1000 ms | MOUNT STATE + CONFIG | §4.4 | none |
| M13 | `state.go:IsError` (via `capabilities.go:notError`) | Alpaca `can*` | STATE | fresh | 100 ms | MOUNT STATE | §4.4 | none |
| M14 | `status.go:Status` | UI `App.Status` | STATE + CONFIG_GET | fresh | 800 ms / 1000 ms | MOUNT STATE + CONFIG | §4.4 | movement sample + `SensorMount` audit event |
| M15 | `site.go:SiteLatitude/Longitude/Elevation` | Alpaca `sitelatitude` etc. | CONFIG_GET | fresh | 1000 ms | MOUNT CONFIG | §4.4 | none |
| M16 | `config.go:GuideRateRA/Dec` | Alpaca `guiderate*` | CONFIG_GET | fresh | 1000 ms | MOUNT CONFIG | §4.4 | none |
| M17 | `time.go:UTCDate` | Alpaca `utcdate` | CONFIG_GET | fresh | fresh (0 ms) | MOUNT CONFIG | §4.4 | none |
| M18 | `capabilities.go:MoveAxisSpeeds/Min/Max/MoveAxisMax` | UI joystick + Alpaca `axisrates` | CAPABILITIES | fresh | session lifetime | MOUNT CAPABILITIES (session) | session | none |
| M19 | `mount.go:MeridianFlip/Name` | UI + Alpaca `alignmentmode` | CAPABILITIES | stored at connect | session lifetime | (already cached) | session | none |
| M20 | `state.go:DestinationSideOfPier` | Alpaca `destinationsideofpier` | QUERY_SIDE | fresh | uncached | — | — | none |
| M21 | `slew.go:AbortSlew` (pre-stop read) | command prerequisite | STATE | fresh | fresh (0 ms) | MOUNT STATE (bypass) | n/a | none |

### 2.2 EAF (model `internal/eaf`, consumers `internal/alpaca_eaf`, `internal/ui`)

| # | Source (file:func) | Consumer | Firmware command | Current acquisition | Proposed freshness | Cache instance | Invalidation | Audit / history |
|---|---|---|---|---|---|---|---|---|
| E1 | `position.go:IsMoving` | Alpaca `ismoving` | STATE | fresh | 100 ms | EAF STATE | §4.4 | none |
| E2 | `position.go:Position` | Alpaca `position` | STATE (cached `e.position`) | last STATE read, no wire | 100 ms | EAF STATE | §4.4 | none |
| E3 | `status.go:Status` | UI `App.EAFStatus` | STATE | fresh | 800 ms | EAF STATE | §4.4 | `SensorEAF` audit event |
| E4 | `focuser.go:moveWith` → `stateLocked` | MOVE counter validation | STATE | fresh | fresh (0 ms) | EAF STATE (bypass) | n/a | none |
| E5 | `position.go:MaxStep/MaxIncrement` | Alpaca `maxstep`/`maxincrement` | CAPABILITIES | stored at connect | session lifetime | (already cached) | session | none |

### 2.3 FAN (model `internal/fan`, consumers `internal/alpaca_fan`, `internal/alpaca_eaf`, `internal/ui`)

| # | Source (file:func) | Consumer | Firmware command | Current acquisition | Proposed freshness | Cache instance | Invalidation | Audit / history |
|---|---|---|---|---|---|---|---|---|
| F1 | `status.go:Status` | UI `App.EAFStatus` | STATE | fresh | 800 ms (fixed) | FAN STATE | session only | `SensorFan` audit event |
| F2 | `mirror.go:MirrorTemperature` | Alpaca Switch ch.3 + focuser Temperature | STATE | fresh | 800 ms (fixed) | FAN STATE | session only | none |
| F3 | `control.go:FanMode/FanPower/FanSpeed/FanManualSpeed/FanRPM` | Alpaca Switch ch.0/1/2 | STATE | fresh | 800 ms (fixed) | FAN STATE | session only | none |
| F4 | `fan.go:SpeedMin/SpeedMax/RpmMin/RpmMax` | Alpaca Switch bounds | CAPABILITIES | stored at connect | session lifetime | (already cached) | session | none |

### 2.4 AMB (model `internal/amb`, consumers `internal/alpaca_amb`, `internal/alpaca_fan`, `internal/alpaca_eaf`, `internal/ui`)

| # | Source (file:func) | Consumer | Firmware command | Current acquisition | Proposed freshness | Cache instance | Invalidation | Audit / history |
|---|---|---|---|---|---|---|---|---|
| A1 | `status.go:Status` (device stage) | UI `App.EAFStatus` | STATE_DEVICE | fresh | 800 ms (fixed) | AMB STATE_DEVICE | session only | `SensorAmb` audit event |
| A2 | `status.go:Status` (environment stage) | UI | STATE_ENVIRONMENT | fresh | 800 ms (fixed) | AMB STATE_ENVIRONMENT | session only | " |
| A3 | `status.go:Status` (vibration stage) | UI | STATE_VIBRATION | fresh (read-and-reset) | 800 ms (fixed) | AMB STATE_VIBRATION | session only | **one history sample per valid acquisition** |
| A4 | `status.go:Status` (orientation stage) | UI | STATE_ORIENTATION | fresh | 800 ms (fixed) | AMB STATE_ORIENTATION | session only | " |
| A5 | `environment.go:AmbientTemperature/Humidity/DewPoint` | Alpaca OC + Switch ch.4 + focuser Temperature | STATE_ENVIRONMENT | fresh | 800 ms (fixed) | AMB STATE_ENVIRONMENT | session only | none |
| A6 | `observingconditions.go:putRefresh` | Alpaca `refresh` | — (firmware does not implement) | no-op | respects 800 ms | — | does not invalidate | none |

**Ownership of side effects (D01).** The audit `Sensor*` events (M14, E3, F1, A1–A4)
and the MOUNT movement sample (M14) are **UI-poll observations**: they stay on
every `Status()` call, using the cached snapshot, so their cadence (~1 Hz) and the
movement-history behaviour are unchanged. A cached observation is a *re-presentation*
of an earlier acquisition, distinct from a fresh acquisition. The AMB vibration
history sample (A3) is the single **exactly-once-per-valid-acquisition** side
effect, owned by the AMB `Status()` path (see §4.7), never by an arbitrary cache
consumer.

---

## 3. Approved freshness matrix

| Device | Consumer | Freshness |
|---|---|---|
| MOUNT | UI state (`Status`) | 800 ms |
| MOUNT | Alpaca operational state and coordinates | 100 ms |
| MOUNT | `IsPulseGuiding` | 50 ms |
| MOUNT | Configuration (site, guide rates) | 1000 ms |
| MOUNT | Critical operation prerequisites (`AbortSlew` pre-read) | fresh |
| MOUNT | `UTCDate` | fresh |
| MOUNT | Capabilities | session lifetime |
| MOUNT | `DestinationSideOfPier` | uncached |
| MOUNT | External Tracking | deferred to MA08 |
| EAF | UI state (`Status`) | 800 ms |
| EAF | Alpaca `Position` and `IsMoving` | 100 ms |
| EAF | Movement prerequisites / counter validation | fresh |
| EAF | Capabilities | session lifetime |
| FAN | All operational state (incl. mirror temperature) | 800 ms fixed |
| FAN | Fresh initialization | fresh at connect |
| FAN | After commands / ambiguous outcomes | **do not invalidate** |
| AMB | Every operational state (env, health, vibration, orientation) | 800 ms fixed |
| AMB | Fresh initialization | fresh at connect |
| AMB | Shorter acquisition interval | **not permitted** |
| AMB | `Refresh` | respects 800 ms; does not invalidate |
| AMB | `STATE_VIBRATION` read-and-reset | preserve exactly-once sample |

---

## 4. Proposed implementation

### 4.1 `internal/statecache` — a minimal generic cache

One reusable type, independent of CDC, CSV, Alpaca and device semantics. The
device layer owns cache instances, freshness policies and invalidation decisions;
`proto.CSVClient` is untouched.

```go
// Package statecache provides a minimal single-value cache with freshness (TTL)
// enforcement, concurrent-acquisition coalescing, and generation-based
// invalidation. It is transport- and device-agnostic.
package statecache

// ErrInvalidated is returned when an acquisition completed but was invalidated
// by a generation change (an Invalidate, or a session change that called
// Invalidate) while the loader was running. The value was neither stored nor
// returned as a success.
var ErrInvalidated = errors.New("state cache invalidated")

// Snapshot is an immutable value plus the acquisition metadata that belongs to
// that exact value. The value and its timestamp are always returned together so
// a consumer can never read a timestamp that corresponds to a different value.
type Snapshot[T any] struct {
	Value      T
	AcquiredAt time.Time // monotonic; when the CDC acquisition completed
	Fresh      bool      // true when this Get performed and published a fresh acquisition
}

// Cache stores one snapshot value with its acquisition time.
type Cache[T any] struct{ /* mu, generation, value, acquiredAt, loading, done */ }

// New returns an empty cache.
func New[T any]() *Cache[T]

// Get returns a snapshot whose value is no older than maxAge, or acquires one.
// maxAge <= 0 forces a fresh acquisition (never a cache hit, never a reuse of an
// in-flight acquisition). Fresh reports whether the loader ran and was published
// for this call. See §4.2 for the exact concurrency contract.
func (c *Cache[T]) Get(ctx context.Context, maxAge time.Duration,
	loader func(ctx context.Context) (T, error)) (Snapshot[T], error)

// Invalidate drops the cached value and bumps the generation, so a stale
// in-flight acquisition can be neither stored nor returned (see §4.2).
func (c *Cache[T]) Invalidate()
```

There is **no** independent `AcquiredAt()` accessor: retrieving a timestamp
separately from the value it describes is exactly the race E242 forbids. The
timestamp travels inside `Snapshot`.

**Implementation.** The cache lives in `internal/statecache/cache.go` (unit tests
in `cache_test.go`) as a single `Cache[T]`/`Snapshot[T]` pair. Each acquisition
allocates its own `loadResult`, which carries the outcome (value/error/timestamp)
to the consumers waiting on that specific acquisition, so a waiter never reads a
later acquisition's result. `generation` is a `uint64` bumped only by
`Invalidate`. No device integration has been made yet.

### 4.2 Concurrency contract (E245, E246, E248, E249, E251, E252, E254, E255, E256)

The cache has one internal `sync.Mutex` (`mu`), a `generation uint64` counter, the
stored value with its `acquiredAt`, and a `loading` flag with a completion channel
for **at most one active loader**. These are the only synchronization the cache
adds; it introduces no background goroutine and no retry.

**Generation is invalidation-only.** `generation` is incremented solely by
`Invalidate()`. A fresh read (`maxAge <= 0`) is **not** an invalidation and never
changes the generation, so a valid in-flight acquisition is never discarded merely
because another consumer asked for fresher information.

**At most one active loader.** The cache never runs more than one loader at a
time. A caller that finds no active loader and no usable cached value becomes the
loader; every other concurrent caller waits for that loader to finish (honouring
`ctx`), then revalidates.

**`Get(maxAge > 0)`.**
1. Cache hit: if a value is present and `time.Since(acquiredAt) <= maxAge`, return
   `Snapshot{value, acquiredAt, Fresh:false}` — no wire read.
2. If a loader is active, wait for it (honouring `ctx`), then **revalidate**: re-run
   the hit check under `mu` against the current state. Because `Invalidate()` bumps
   the generation and clears the stored value, a value still present under `mu` is
   by construction from the current generation; the caller then re-applies **its
   own** `maxAge`. Reuse the value only if it is still present and within that
   `maxAge`; otherwise loop to start a new acquisition. A waiting consumer thus
   revalidates **both the generation and its freshness requirement** before
   receiving a successful result (E245), and never receives a snapshot older than
   its own `maxAge` (E248).
3. Otherwise become the loader: capture `generation`, release `mu`, run the loader
   (wire read, no lock held — `reqMu` serializes the wire), then commit.

**`Get(maxAge <= 0)` — fresh.** Never a cache hit. If a loader is active, wait for
it to complete, then run **its own** new acquisition — it never reuses an
in-flight result. This keeps a critical prerequisite ordered after any earlier
acquisition (and after any command, via `reqMu`), so it observes the latest state.

**Commit (E246, E254).** Re-acquire `mu`, mark the loader done and wake waiters,
then check generation validity **before** the ordinary loader outcome:
- `generation` changed since the load started → store nothing, return
  `ErrInvalidated` — regardless of whether the loader succeeded or failed;
- otherwise, loader error → store nothing, return the loader's error;
- otherwise → store `value` + `acquiredAt = time.Now()`, return
  `Snapshot{value, acquiredAt, Fresh:true}`.

The cache never retries a load. An invalidated result is discarded and surfaced as
`ErrInvalidated`; the **next explicit `Get`** starts a fresh acquisition.
Device-level recovery — the loaders' own session checks and `onSessionError` — is
preserved and is what ultimately surfaces session loss (`HANDSHAKE_REQUIRED`,
`boot_id` change, disconnect); the cache never invents success. The no-replay rule
is essential for AMB `STATE_VIBRATION`, whose loader has read-and-reset side
effects that must never be replayed automatically.

**Shared acquisition outcome (E249, E251, E255).** A consumer waiting on an
in-flight acquisition receives that acquisition's outcome, and never starts a
loader of its own; only a new explicit `Get` may initiate a new acquisition. The
cases are distinct:

- **Loader failure** — the error propagates to **every** waiting consumer,
  including explicit fresh (`maxAge <= 0`) requests (E255).
- **Invalidated** (at commit or after publication) — `ErrInvalidated` reaches every
  affected consumer.
- **Successful and still valid** — a positive-maxAge consumer reuses the value only
  when it satisfies its own `maxAge`; an explicit fresh consumer performs its own
  acquisition.
- **Successful but insufficiently fresh** — a further acquisition is permitted
  within the valid generation. The generation is revalidated and the further
  acquisition is started without releasing `mu`, so an invalidation cannot slip in
  and cause an acquisition in a new generation (E254). When that further
  acquisition must wait behind another loader, the validated generation is
  preserved across the entire `Get` invocation and re-checked on every loop
  iteration, so an invalidation is surfaced as `ErrInvalidated` rather than
  silently entering a later generation (E256).

**Command/invalidation ordering (E243).** Cache hits bypass the serialized CDC
transport, so `proto.CSVClient.reqMu` alone does not order cached reads against
state-mutating commands. Consistency is linearized by the cache `mu` +
`generation`:
- `Invalidate()` and the hit/miss/store all run under `mu`, so a hit linearizes
  strictly before or after an invalidation.
- A mutating method calls `Invalidate()` after the command's wire round trip and
  `onSessionError`, before returning; a subsequent `Get` misses and performs a
  fresh read that `reqMu` orders after the command.
- A read that started before the command and finished after it is discarded by the
  generation check and returned as `ErrInvalidated`, never as a pre-command
  success.

Existing device locks are reused, not duplicated: EAF/FAN/AMB `opMu` still
serialises whole operations (command vs. read), and the mount's `mu` still guards
session identity; the cache `mu` guards only the cache.

**Snapshot immutability and timestamps (E242/E248).** `T` is a pointer to an
immutable parsed response; consumers treat it as read-only and the loader returns
a fresh object. `AcquiredAt` is `time.Now()` after the loader returns, compared
with `time.Since` (monotonic). It denotes **CDC acquisition completion** — when
the gateway finished the wire read — not the physical sensor measurement instant,
and it does not imply a physical telemetry latency guarantee. High-precision
temporal requirements are deferred to MA08.

**Context cancellation (E252).** `Get` checks `ctx.Err()` before acquiring the
cache lock and again after waking from a shared acquisition, so an already
cancelled context cannot start a loader, cannot continue into another acquisition
after waiting, and cannot return a cached or coalesced result without that check.
A waiter cancelled while waiting returns `ctx.Err()`; the loader honours its own
`ctx` (`CSVClient.RoundTrip` already does). A successful acquisition is not
silently discarded merely because the requesting consumer's context is cancelled
after the acquisition completes (E250). No background goroutines, callbacks or a
separate acquisition-context framework are introduced.

### 4.3 Device layer owns the policy

The loaders wrap the existing model fetch methods, which already do `getConn` →
wire call → `onSessionError` → session-identity re-check. The cache only replaces
"call the wire every time" with "call the wire when the snapshot is stale"; the
session-identity re-check remains the loader's job and is the independent barrier
that, together with the generation, prevents an invalidated result from being
published.

### 4.4 Invalidation matrix (E239, D02)

- **Session invalidation (all devices).** On disconnect, `boot_id` change, or
  `HANDSHAKE_REQUIRED` — the existing `disconnect`/`detachLocked`/`onSessionError`
  paths — every cache of that device is `Invalidate()`d. This is the one shared
  rule for MOUNT, EAF, FAN and AMB.
- **MOUNT.** `CONFIG_SITE`, `CONFIG_GUIDE` and `CONFIG_UTC` invalidate **both**
  MOUNT STATE and MOUNT CONFIG: STATE carries `config_rev` and
  configuration-dependent fields (limits, guide rates), so a config write changes
  the STATE snapshot too. State-mutating commands (`goto`, `stop`, `guide`,
  `home`, `park`, `unpark`, `limits`, `move`, `move_axis`, `move_axis_both`,
  `tracking`) invalidate MOUNT STATE. **`RESET` invalidates the entire session**
  (it reboots the firmware; a new `boot_id` follows).
- **EAF.** `MOVE`, `STOP`, `ENABLE` invalidate EAF STATE; **`RESET`** invalidates
  the entire session.
- **FAN and AMB.** Operational commands (`SetFanMode`/`SetFanSpeed`; the AMB
  model issues no state-mutating command — `SetAveragePeriod` is Go-local, not a
  CDC write) **do not** invalidate state. Their state is invalidated only by
  session loss.
- **Ambiguous outcomes.** MOUNT and EAF invalidate the affected snapshots even
  when a state-mutating command returns an ambiguous outcome (a timeout where it
  is unknown whether the command executed), so a cached read can never present a
  possibly-pre-command snapshot.
- **Preserved contracts.** MOUNT's atomic `CONFIG_SITE`/`CONFIG_GUIDE`/
  `MOVE_AXIS_BOTH` writes and EAF's `COUNTER_CHANGED` reconciliation are
  untouched — they already use fresh reads and remain fresh-acquisition paths.

### 4.5 Acquisition timestamps

Exposed only inside `Snapshot`. `AcquiredAt` is the CDC acquisition completion
time (monotonic), not the physical sensor measurement instant; it never backs a
physical telemetry latency claim (E248). The AMB vibration history keeps its own
per-sample `TsMs` (wall-clock, set when the sample is appended). `AcquiredAt`
exists so a future consumer (e.g. `TimeSinceLastUpdate`) can derive CDC freshness
without a new mechanism.

### 4.6 Cache instances

| Cache | Type parameter | Freshness | Invalidated by |
|---|---|---|---|
| MOUNT STATE | `*mountproto.StateResponse` | consumer (50/100/800 ms, fresh) | state-mutating cmds, config writes, `RESET`, session |
| MOUNT CONFIG | `*mountproto.ConfigResponse` | consumer (1000 ms, fresh) | config writes, `RESET`, session |
| MOUNT CAPABILITIES | (session struct, not a `Cache`) | session lifetime | session |
| EAF STATE | `*eafproto.StateResponse` | consumer (100/800 ms, fresh) | `MOVE`/`STOP`/`ENABLE`/`RESET`, session |
| FAN STATE | `*fanproto.StateResponse` | fixed 800 ms | session |
| AMB STATE_DEVICE | `*ambproto.DeviceResponse` | fixed 800 ms | session |
| AMB STATE_ENVIRONMENT | `*ambproto.EnvironmentResponse` | fixed 800 ms | session |
| AMB STATE_VIBRATION | `*ambproto.VibrationResponse` | fixed 800 ms | session |
| AMB STATE_ORIENTATION | `*ambproto.OrientationResponse` | fixed 800 ms | session |

**MOUNT CAPABILITIES (D04).** The complete `CapabilitiesResponse` is stored at
connection time (extending the already-stored `name`/`meridianFlip`) and reused
throughout the session, so `MoveAxisSpeeds`/`MoveAxisMax` read it without a wire
round trip. EAF/FAN already store their limits at connect.

### 4.7 FAN and AMB fixed freshness and acquisition side effects (E244, E247)

- **Fixed policy at the boundary.** FAN and AMB model methods call their caches
  with a package-private `fixedFreshness = 800ms`; no consumer can request a
  shorter interval. There is no `Get(..., 50ms, ...)` path into FAN/AMB. `Refresh`
  is a no-op that neither invalidates nor bypasses the 800 ms policy (A6).
- **Exactly-once vibration publication (E247).** The vibration history sample is
  appended by the AMB `Status()` path — never by the cache, never by an arbitrary
  consumer, and with no event-dispatching or callback framework. The append is
  gated on **both**:
  1. the `STATE_VIBRATION` `Snapshot.Fresh` is true (the read ran and was
     published this poll), and
  2. the existing session-current check at the publication point (`t.conn == c`
     under `mu`, AMB-G02-B).
  `Fresh` alone is not proof that an append is still valid: a session may have
  been invalidated between the vibration read and the append, and the
  publication-point check is the barrier that rejects it.
- **Concurrent reads / cancellation / invalidation.** All four AMB stages are read
  under the existing `opMu`, so `STATE_VIBRATION` has exactly one reader per
  logical poll — there is no concurrent vibration consumer, hence no duplicate
  publication. A caller cancelled while waiting (before its acquisition completes)
  returns `ctx.Err()` with no append. A session invalidation invalidates every AMB
  cache and clears `conn`, so the publication-point check fails and nothing is
  appended or published (AMB-G01). A valid sample is retained if a later
  independent orientation read fails recoverably (D02), because the append depends
  only on the vibration read's validity and the session-current check, not on the
  orientation read.
- **Cancellation after success (E250).** Once `STATE_VIBRATION` is successfully
  acquired (the loader returned and the value was published to the cache), the
  firmware has already reset its accumulators. A requesting consumer cancelled
  after that point must not silently discard the sample: the sample is appended if
  the session remains valid, regardless of the caller's later cancellation. Caller
  cancellation aborts only an acquisition that has not yet completed; it never
  un-publishes a sample whose read already consumed the firmware window.
- **Lifecycle and interval.** The existing `detachLocked` history-clear on
  disconnect is preserved; the 800 ms minimum operational acquisition interval
  holds because a cache hit performs no read and no append.

---

## 5. Integration plan (implementation order)

The approved order is **FAN, then AMB, then EAF, then MOUNT**.

1. Add `internal/statecache` (`Cache[T]` + unit tests) — self-contained (done).
2. Wire FAN: add the FAN STATE cache with fixed 800 ms, session-only invalidation
   (done — PERF01.4.1).
3. Wire AMB: add the four AMB caches with fixed 800 ms, preserve the vibration
   publication ownership (§4.7), session-only invalidation.
4. Wire EAF: add the EAF STATE cache, route E1/E2/E3, keep E4 fresh, add
   MOVE/STOP/ENABLE/RESET invalidation.
5. Wire MOUNT: add MOUNT STATE/CONFIG caches, route M1–M17 through them, store the
   full capabilities at connect (M18/D04), add the §4.4 invalidation to the
   mutating paths.
6. Leave `proto.CSVClient` and all external Alpaca/UI contracts unchanged.

Each step is independently reviewable and reversible; no step changes the wire,
the firmware, or an external endpoint.

---

## 6. Regression test plan

No test changes are made in this design stage; the plan guides the later
implementation stage. All existing permanent regression tests must keep passing.

**`internal/statecache`:**
- TTL hit/miss at the exact boundary; `maxAge <= 0` always acquires (never a hit).
- Coalescing: N concurrent `maxAge > 0` `Get`s → one loader call, and every waiter
  is served within its own `maxAge`.
- Fresh request concurrent with an in-flight acquisition waits for it to complete,
  then performs its own new acquisition (two loader calls, in order), without
  discarding the first (valid) result.
- Invalidation while an acquisition is in flight: the result is neither stored nor
  returned as success; `ErrInvalidated` is returned; the next explicit `Get`
  starts a fresh acquisition (no automatic replay).
- Rejection of invalidated results: no consumer (the loader or a waiter) receives
  a discarded value; waiters revalidate generation and `maxAge` before any
  success.
- A coalesced consumer never receives a snapshot older than its own `maxAge`.
- `Snapshot` value + `AcquiredAt` + `Fresh` are consistent (no independent
  timestamp); monotonic `AcquiredAt`.
- Context cancellation of a waiting caller.

**Per-device:**
- Mixed consumer freshness: the same cache serves 50/100/800/1000 ms consumers
  with a single store.
- Command completion followed by a cached state read observes post-command state
  (invalidation ordering).
- MOUNT: `CONFIG_SITE`/`CONFIG_GUIDE`/`CONFIG_UTC` invalidate **both** STATE and
  CONFIG; `RESET` invalidates the whole session; `DestinationSideOfPier` stays
  uncached; capabilities are session-cached.
- EAF: `Position`/`IsMoving` within 100 ms; MOVE counter validation stays fresh;
  `COUNTER_CHANGED` reconciliation unaffected; MOVE/STOP/ENABLE/RESET invalidate.
- FAN: fixed 800 ms; `SetFanMode`/`SetFanSpeed` preserve cached state (no
  invalidation).
- AMB: fixed 800 ms (no shorter path); `Refresh` preserves the fixed interval and
  does not invalidate; `STATE_VIBRATION` appends exactly one sample per valid
  acquisition and none on a cache hit; no duplicate publication by concurrent
  consumers; no publication from an invalidated session; a valid sample survives
  a later orientation failure.
- Session: disconnect / `boot_id` change / `HANDSHAKE_REQUIRED` invalidate every
  cache of the device and never repopulate via a stale in-flight response.
- Existing suites: `go test ./internal/...` and the `integration`-tagged
  `test/alpaca` suite must remain green (owner-run on hardware).

---

## 7. Performance validation plan

Measured with the existing audit infrastructure; no permanent metrics subsystem.

- **CDC request counts before/after.** Count `proto.CSVClient.RoundTrip` calls per
  device over a fixed interval during an identical UI+Alpaca workload.
- **Cache hits/misses.** A temporary `Cache.Get` counter (hit vs miss), removed
  after validation.
- **Concurrent refresh coalescing.** N concurrent `Get`s → one loader call
  (also a unit test).
- **UI polling request counts.** Record `STATE`/`CONFIG_GET`/accessory read counts
  per minute; expect a reduction toward the poll rate.
- **Alpaca property polling request counts.** Script a N.I.N.A.-like property poll
  (RA/Dec/Slewing/Tracking/IsPulseGuiding) and compare round trips against the
  uncached baseline.
- **Command response latency.** Compare a mutating command's round trip before and
  after; the cache must not hold a lock across the wire, so latency stays flat.
- **Vibration acquisition intervals.** Verify `STATE_VIBRATION` reads stay ≥800 ms
  apart and the history gains exactly one sample per read.
- **Session invalidation correctness.** Disconnect/reconnect and confirm no stale
  snapshot is served after invalidation.

All measurements are done by the owner on hardware, per the project rules.

---

## 8. Resolved owner decisions

- **D01 — Side-effect ownership.** Audit `Sensor*` events and the MOUNT movement
  sample remain per UI poll (cached observations, cadence preserved); they are
  distinguished from actual firmware acquisitions. The vibration history holds
  exactly one sample per valid acquisition.
- **D02 — Vibration sample retention.** A valid vibration sample is retained if a
  subsequent independent orientation acquisition fails; samples are never
  published from an invalidated session; the existing history lifecycle (clear on
  disconnect) is preserved.
- **D03 — EAF Position.** Uses the shared EAF STATE snapshot with a 100 ms maximum
  age (no separate position-only read).
- **D04 — MOUNT capabilities.** The complete `CapabilitiesResponse` is stored at
  connection time and reused throughout the session.

No open owner decisions remain for the design.

---

## 9. FAN integration record (PERF01.4.1)

The generic `internal/statecache` is now integrated into the FAN model only. No
AMB, EAF or MOUNT integration has been made.

**Files and consumers modified.**

- `internal/fan/fan.go` — added `state *statecache.Cache[*fanproto.StateResponse]`
  and `fixedFreshness = 800ms`; `fetchState` now reads through the cache;
  `loadState` is the cache loader (fresh STATE under `opMu`, with boot_id restart
  detection); `disconnect` invalidates the cache when the current session is
  actually detached.
- Consumers unchanged — `Status`, `MirrorTemperature`, `FanMode`, `FanPower`,
  `FanSpeed`, `FanManualSpeed` and `FanRPM` all read through `fetchState`, so they
  now share one cached snapshot. The Alpaca Switch handlers (`alpaca_fan`), the
  Web UI (`ui`) and the EAF temperature derivation (`alpaca_eaf`) reuse the same
  snapshot without change.

**Session lifecycle integration.**

- Fresh STATE acquisition during `initSession` (unchanged); the cache is populated
  lazily by the first consumer read (E260: no cache-seeding API).
- Cache invalidation on every actual session loss — USB drop, manual disconnect,
  `HANDSHAKE_REQUIRED`, and boot_id change — each routes through `disconnect`,
  which invalidates only when the current session is actually detached, so an
  obsolete client can never invalidate a replacement session.
- FAN operational commands (`SetFanMode`/`SetFanSpeed`) do **not** invalidate the
  cache; their effects become visible at the next normal refresh. A recoverable
  command error (e.g. `ERROR_STATE`) likewise preserves the cache while the
  session remains valid.

**Session-error propagation (verified).** A session loss detected inside the STATE
loader (boot_id change or `HANDSHAKE_REQUIRED`) surfaces as
`statecache.ErrInvalidated`: the loader invalidates the cache through
`disconnect`, and the generic cache's commit reports the generation change. The
external mapping is verified against the source:

- **Alpaca Switch reads** — `internal/alpaca_fan/switch.go` `getSwitch` and
  `getSwitchValue` map any error from `switchValue` to
  `server.ErrNotConnected` (1027). `switchValue` returns the FAN model error
  from `fan.Get().FanPower`/`FanSpeed`/`FanRPM`/`MirrorTemperature` (which surface
  `ErrInvalidated` through `fetchState`). So `ErrInvalidated` → **1027 (not
  connected)**.
- **Web UI status** — `internal/fan/status.go` `Status` ignores the `fetchState`
  error and returns `Detected=false` (the "disconnected" view).

`ErrInvalidated`, `errNotConnected` and `HANDSHAKE_REQUIRED` therefore all produce
the established not-connected external result; no production change was required.
A `HANDSHAKE_REQUIRED` on a command (not during a loader) returns the raw
`HANDSHAKE_REQUIRED` (the write handlers map command errors to `ErrInvalidValue`,
1025 — a pre-existing behaviour outside the READ path that `ErrInvalidated`
affects).

**Ambiguous command outcomes (E258).** A genuinely ambiguous outcome — a command
whose ACK is lost — is a transport timeout. `proto.CSVClient.roundTrip` treats a
timeout as fatal (`fail` → `Close`), so it necessarily invalidates the transport
session and is therefore a session loss, not a command-preserving case. No
artificial "ambiguous outcome that preserves the cache" exists for FAN; the
recoverable command-error path is covered by the `ERROR_STATE` test.

**Regression coverage added** (`internal/fan/fan_test.go`): shared snapshot
across properties (including Web `Status` and the EAF `MirrorTemperature`
derivation), fixed 800 ms freshness, concurrent coalescing (each consumer's value
and error asserted), expired-snapshot renewal, `SET_MODE`/`SET_SPEED`/recoverable
command-error cache preservation, session-loss invalidation, reconnect non-reuse,
in-flight invalidation, and recoverable-error propagation. Test execution results
are pending the owner's manual run.

**Pending manual validation (owner, on hardware).** Confirm that a `HANDSHAKE_REQUIRED`
or restart observed through the cache still reads as not-connected to N.I.N.A./PHD2
and the Web UI, and that FAN command effects appear at the next UI refresh.

**Owner-confirmed.** The FAN integration regression tests pass (owner confirmation
at the start of PERF01.4.2).

---

## 10. AMB integration record (PERF01.4.2)

The generic `internal/statecache` is now integrated into the AMB model. No EAF or
MOUNT integration has been made; FAN remains accepted.

**Files and consumers modified.**

- `internal/amb/amb.go` — added four typed caches (`stateDevice`,
  `stateEnvironment`, `stateVibration`, `stateOrientation`) and
  `fixedFreshness = 800ms`; four cache loaders (`loadDevice`, `loadEnvironment`,
  `loadVibration`, `loadOrientation`) each acquire `opMu`; `fetchEnvironment` reads
  through the cache; `disconnect` invalidates all four caches when the current
  session is actually detached.
- `internal/amb/status.go` — `Status` now reads the four caches (short-circuiting
  on a session loss); the vibration history publication moved into the
  `loadVibration` loader; `stageError` removed.
- Consumers unchanged — `Status` (Web UI), `AmbientTemperature`/`Humidity`/
  `DewPoint` (Alpaca ObservingConditions, Switch channel 4, and the EAF
  temperature derivation) all read through the shared caches.

**Fixed freshness.** Every operational consumer uses the fixed 800 ms maximum age
through the four independent caches; no consumer exposes a configurable `maxAge`
and no getter bypasses the cache. The four STATE commands remain independent
acquisitions (not combined). Session initialization (`initSession`) stays a fresh
`STATE_DEVICE` read; the caches populate lazily.

**Vibration read-and-reset (E247, E250).** The history sample is appended in the
`loadVibration` loader — the valid-acquisition path — gated on `Snapshot.Fresh`
(the loader runs only on a miss) and the session-current check (`t.conn == c`
under `mu`). Exactly one sample per valid acquisition; none on a cache hit; no
duplicate from concurrent consumers (the cache coalesces); no publication from an
invalidated session; a valid sample survives a later orientation failure; a
successful acquisition is not discarded because a consumer is cancelled afterward.

**Session lifecycle (E268, E269).** The four cache instances are
**session-owned**: on every actual session loss (manual disconnect, transport
loss, reconnect, restart, boot_id mismatch, `HANDSHAKE_REQUIRED`) the previous
instances are **invalidated** (so any pending acquisition in them is discarded)
and then **replaced** with fresh empty instances (via `resetCaches` under `mu`).
An obsolete consumer that captured the previous instances never registers an
acquisition in the replacement session's cache generation, and an obsolete client
never invalidates or repopulates a replacement session.

**Aggregate session consistency (E261, E265).** `Status` captures the session
client and its four cache instances together under `mu`, binds **all four**
loaders to that single client, then re-checks `current(c)` after the reads, before
assembling and recording the aggregate. An obsolete `Status` invocation therefore
never runs `STATE_VIBRATION` or `STATE_ORIENTATION` against a replacement session
— it never consumes a replacement session's vibration window or history — and a
replacement between stages or immediately before publication discards the
aggregate.

**Pending-loader session binding (E262, E266).** Each acquisition captures its
applicable session (client **and** cache instance) **before entering `Cache.Get`**,
binds the loader to that client, and re-verifies `current(c)` after acquiring
`opMu` and before the CDC request; the post-acquisition session check is
preserved, and a cached result is also re-verified against the captured session
after `Cache.Get`. An acquisition originating in an obsolete session never runs a
command (or the read-and-reset `STATE_VIBRATION`) against a replacement session,
and never modifies its history.

**Acquisition diagnostics (E264).** Each loader logs its acquisition error once
via `logx.Warn` (the former `stageError` messages); because the loaders run only
on a cache miss, the log is not duplicated for cache hits.

**Device-layer error contract (E270).** `fetchEnvironment` translates a
`statecache.ErrInvalidated` arising from a session loss into `errNotConnected`, so
the environment getters preserve the established not-connected contract while the
generic cache still reports `ErrInvalidated` internally.

**Partial-status contract (E271).** A recoverable command error (e.g. `INTERNAL`)
leaves that `Status` stage absent — the command error is logged, not surfaced as a
sensor-reported error field. The corrected orientation test asserts the stage is
absent while environment/vibration data and the single vibration sample remain,
and that no extra acquisition runs.

**Layer-consistent test expectations (E272).** Session-loss invalidation observed
through the device API (`Humidity`/`fetchEnvironment`) is asserted as the
device-layer `errNotConnected`, not the cache's `ErrInvalidated` (which is
translated at the boundary per E270). `TestSessionDetachInvalidatesAndReplacesCaches`
now expects `errNotConnected` and still verifies cache replacement.

**Refresh.** Alpaca `Refresh` remains a no-op: it neither invalidates a cache, nor
forces a CDC acquisition, nor bypasses the 800 ms policy. `TimeSinceLastUpdate` is
unchanged (it does not claim physical sensor freshness from CDC acquisition
completion). Cancellation of an AMB consumer is not exposed by the current API —
`Status`/`fetchEnvironment` use `context.Background()` — so the approved
acquisition-side-effect contract (E250) is preserved at the cache level rather
than through a consumer `ctx`.

**Regression coverage added** (`internal/amb/amb_test.go`): fixed 800 ms freshness
and renewal across all four caches, shared environment snapshot, exactly-one
vibration sample (none on a cache hit), a valid vibration sample surviving an
independent recoverable orientation error, concurrent Status coalescing (with the
health value asserted), a loader bound to a replaced session rejecting the
replacement without transmitting, session detachment invalidating the previous
cache instances and replacing them with distinct instances, session-loss
invalidation of all caches through the actual lifecycle, reconnect non-reuse, and
recoverable error propagation. The
prior `TestOverlappingStatusSerialize` became `TestConcurrentStatusCoalesce` (opMu
whole-cycle serialization is now the cache's coalescing). The existing
`TestClientReplacementDuringStatus` and `TestStaleSnapshotRejected` cover session
replacement during a stage and obsolete-client isolation. Test execution results
are pending the owner's manual run.

**Pending manual validation (owner, on hardware).** Confirm that a session loss
observed through the cache still reads as not-connected, that vibration history
gains exactly one sample per UI refresh, and that the four cached snapshots remain
consistent in N.I.N.A./PHD2 and the Web UI.

**Owner-confirmed.** The AMB integration regression tests pass (owner confirmation
at the start of PERF01.4.3), including the E270–E272 error-translation and
layer-consistency corrections.

---

## 11. EAF integration record (PERF01.4.3)

The generic `internal/statecache` is now integrated into the EAF model. No MOUNT
integration has been made; FAN and AMB remain accepted.

**Files and consumers modified.**

- `internal/eaf/eaf.go` — added one typed, session-owned STATE cache
  (`stateCache *statecache.Cache[*eafproto.StateResponse]`), `uiFreshness = 800ms`
  and `alpacaFreshness = 100ms`; `loadState` is the cache loader (fresh STATE under
  `opMu`, bound to the captured client); `state(maxAge)` reads through the cache;
  `invalidateState(c)` invalidates the cache only when the client that executed the
  command is still the current session (E273); `disconnect`/`detachLocked` invalidate
  and replace the cache on actual session loss. The former `position` / `positionValid`
  fields were removed: `Position()` and `PositionValid()` now derive from the shared
  STATE snapshot, so there is a single authoritative representation.
- `internal/eaf/position.go` — `Position`, `PositionValid` and `IsMoving` read
  through `state(alpacaFreshness)`; `Position` still maps an unrepresentable counter
  to `ErrPositionRange` (EAF-G10-B). Added `StateSnapshot()`, the single shared
  acquisition behind the aggregate DeviceState response (E275).
- `internal/eaf/status.go` — `Status` reads through `state(uiFreshness)`.
- `internal/eaf/focuser.go` — `moveWith` keeps its fresh `stateLocked` prerequisite
  (bypassing the cache) and invalidates (bound to its client) after a MOVE attempt;
  `Stop` and `SetEnabled` invalidate (bound to their client) after their command.
- `internal/alpaca_eaf/common.go` — `getDeviceState` obtains one `StateSnapshot()` and
  derives `IsMoving` and `Position` from it (E275); the temperature derivation is
  unchanged.

**Consumer → freshness mapping (audit).**

| Consumer | Model method | Freshness |
|---|---|---|
| Web UI `App.EAFStatus` | `Status()` | 800 ms (`uiFreshness`) |
| Alpaca `position` / `ismoving` / `devicestate` | `Position()` / `IsMoving()` | 100 ms (`alpacaFreshness`) |
| Informational `PositionValid` | `PositionValid()` | 100 ms (`alpacaFreshness`) |
| `MoveTo` / `MoveBy` prerequisites + counter validation | `stateLocked` (in `moveWith`) | fresh (bypasses the cache) |
| `COUNTER_CHANGED` recovery | `stateLocked` (retry loop) | fresh |
| Session initialization | `initSession` → `c.State()` | fresh |
| Capabilities / limits | `minCounter` / `maxCounter` stored at connect | session lifetime |

`alpaca_eaf` `getDeviceState` obtains one `StateSnapshot()` and derives `IsMoving`
(`st.State == "busy"`) and `Position` (with the same integer-representation check as
`Position()`) from it, so the aggregate is consistent even if the snapshot expires or
is invalidated between the two properties (E275); no separate device-state cache is
introduced.

**Movement synchronization and invalidation ordering.** `moveWith` still serialises
the whole logical operation under `opMu` (acquire session, fresh STATE, validate
counter, transmit MOVE, reconcile COUNTER_CHANGED within the bound). It reads STATE
through `stateLocked` directly — never `state()` — so a valid cached snapshot cannot
bypass the fresh prerequisite, and the loader (`loadState`, which also acquires
`opMu`) is not re-entered. `invalidateState(c)` runs under `opMu` after the command's
wire round-trip and before returning, so a subsequent `state()` misses and reads
post-command state ordered after the command by `proto.CSVClient.reqMu`.
COUNTER_CHANGED invalidates before the recovery loop re-reads fresh STATE.

**Session-bound command invalidation (E273).** `invalidateState(c)` takes the client
that executed the command and invalidates the cache only while that client is still
the current session (checked and invalidated atomically under `e.mu`). An obsolete
MOVE/STOP/ENABLE whose session has since been detached therefore never invalidates a
replacement session's cache — the detach already invalidated and replaced the old
instance, and the obsolete command skips. Invalidation still happens under `opMu`
before the command becomes externally observable.

**Session cache ownership.** The single STATE cache is session-owned: on every actual
session loss (manual disconnect, transport failure, `HANDSHAKE_REQUIRED`, boot_id
change, firmware restart) `detachLocked` invalidates the previous instance and
replaces it with a fresh empty one (`resetCache`), so an obsolete consumer can never
reuse, repopulate or invalidate a replacement session's cache. `state()` captures the
client and cache instance together under `e.mu`, binds the loader to that client, and
re-checks `current(c)` (and `sessionDead(c)`) after `Cache.Get`.

**Error translation (E274).** `state()` distinguishes the two causes of a
`statecache.ErrInvalidated`:

- **Session loss** — `disconnect`/`detachLocked` invalidated and replaced the cache, so
  the captured client is no longer current. `state()` returns `ErrNotConnected`, and
  `alpaca_eaf.readErrorNumber` maps it to 1027 (not connected). This preserves the
  established not-connected contract for `HANDSHAKE_REQUIRED`, boot_id change, terminal
  closure and manual disconnect.
- **Mutation invalidation** — `invalidateState(c)` invalidated the snapshot after a
  MOVE/STOP/ENABLE while the session stayed valid. `state()` returns `ErrCounterChanged`
  (an existing operational error mapped to 1025, never 1027), so a concurrent read
  invalidated by a normal command does not falsely report a disconnection. No automatic
  retry and no new public error contract are introduced.

**Why `ErrCounterChanged` is the appropriate existing error (E274).** Of the EAF
errors, only `ErrPositionRange` and `ErrCounterChanged` map to 1025 in
`alpaca_eaf.readErrorNumber`; every other read error maps to 1027 (not connected).
`ErrPositionRange` means "out of range", which is wrong for "the snapshot changed under
the reader". `ErrCounterChanged` is the closest existing semantic. It is a plain Go
error (`errors.New`), distinct from the firmware's `*eafproto.Error{ResultCounterChanged}`
— the only value `isCounterChanged` (used by `moveWith`'s recovery loop) matches — so
reusing it for snapshot invalidation can never trigger COUNTER_CHANGED recovery. The
write path (`errorNumber`) is unaffected: it only sees MOVE/STOP/ENABLE errors, which do
not flow through `state()`.

A recoverable STATE error (e.g. `INTERNAL`, `ERROR_STATE`) is not an invalidation and
propagates with its specific `*eafproto.Error` code while the session remains current.
Command errors on MOVE/STOP/ENABLE keep returning the raw `*eafproto.Error` (the write
path does not go through the cache).

**EAF-G08-C preservation.** The old `Position()`/`PositionValid()` rejected a
terminally-closed transport even when the position was locally cached. `state()`
preserves this: it returns `ErrNotConnected` when `sessionDead(c)` is true, both
before the cache read and on the cache-hit path, so a dead transport is never exposed
as operational in the window before the asynchronous watcher detaches it.

**Temperature consumers.** Unchanged — `alpaca_eaf.reportedTemperature` still derives
the focuser temperature from `amb.AmbientTemperature()` and `fan.MirrorTemperature()`
(their already-implemented fixed 800 ms snapshots); no new temperature cache is
introduced and no AMB vibration acquisition is triggered.

**Regression coverage added** (`internal/eaf/eaf_test.go`): shared Position/IsMoving
snapshot, mixed 100 ms / 800 ms consumer freshness (including expired-snapshot
renewal), concurrent acquisition coalescing with correct values, fresh movement
prerequisite despite a valid cached snapshot, MOVE/STOP/ENABLE invalidation,
recoverable-command-error invalidation, recoverable STATE error propagation,
in-flight acquisition invalidation (session loss → `ErrNotConnected`), session
detachment cache replacement, reconnect non-reuse, obsolete-loader session isolation,
obsolete-command invalidation skipping a replacement session (E273),
mutation-only invalidation surfacing `ErrCounterChanged` instead of a false
`ErrNotConnected` (E274), and a pending acquisition serialized behind a real STOP
command observing fresh post-command state (E276/E277). The serialized test accepts
the two valid outcomes of the first read — completed before invalidation (busy, no
error) or invalidated before publication (`ErrCounterChanged`) — because the STATE
loader releases `opMu` before `Cache.Get` finishes publishing (E277); it rejects
`ErrNotConnected` and any other error. The `alpaca_eaf` tests additionally
cover the aggregate `getDeviceState` deriving `IsMoving` and `Position` from a single
snapshot (E275), and the existing counter-validation and COUNTER_CHANGED-recovery tests
and `TestGetPositionConnected`/`TestGetPositionUnrepresentableCounter` were updated to
script STATE instead of relying on the removed connect-time position seed.

**Owner-confirmed results (owner run).** The AMB race detector validation passed
(`go test -race -count=20 ./internal/amb`). The EAF and `alpaca_eaf` regression suites
were executed: E273–E277 pass, and two fixture defects were reported and corrected
(E278, E279 below); a re-run is pending.

**E278 — `TestEnableInvalidatesState` fixture.** The post-`ENABLE(false)` STATE
response placed the changed bit in `counter_valid` instead of `enabled`. The
authoritative STATE field order is `boot_id, state, counter_steps, counter_valid,
enabled, power, driver_ok, fault, op_status` (`eafproto.parseState`), so `enabled` is
field 4. The fixture was corrected to `2,3,0,12345,0,100000,1,0,1,1,0,0` so `enabled`
transitions 1→0 while the other fields stay unchanged. The assertions are preserved
unchanged: `Enabled` true→false, exactly two STATE acquisitions, and the wire sequence
`2,1` / `21,2,0` / `2,3`.

**E279 — `TestGetDeviceStateSharedSnapshot` fixture.** The test installed zero-value
`&amb.Amb{}` and `&fan.Fan{}`, which bypass the cache initialization of the device
constructors; `fan.fetchState` reads through its `state` cache without a nil-conn
early-return, so a nil `state` cache panicked. The fixtures now use the existing
`amb.NewForTest(nil, 0)` and `fan.NewForTest(nil, 0, 0, 0, 0, 0)` (disconnected but
properly initialized), and singleton restoration via `t.Cleanup` is preserved. The
assertions are unchanged: a successful aggregate response, correct `Position`/`IsMoving`,
one EAF STATE acquisition, and no temperature entry (no fan/amb wire acquisition, both
being disconnected).

**Pending manual validation (owner, on hardware).** Historical: the EAF and `alpaca_eaf`
regression re-run confirmed E278/E279 resolved (owner-confirmed below). Still pending on
hardware: confirm that a session loss observed through the cache reads as not-connected to
N.I.N.A./PHD2 and the Web UI, that MOVE/STOP/ENABLE effects appear at the next read, and that
Position/IsMoving stay within the 100 ms freshness budget under the UI+Alpaca polling
workload.

**Owner-confirmed.** The EAF integration regression tests pass, including E278–E279
(owner confirmation at the start of PERF01.4.4).

---

## 12. MOUNT integration record (PERF01.4.4)

The generic `internal/statecache` is now integrated into the MOUNT model only. FAN,
AMB and EAF remain accepted.

**Files and consumers modified.**

- `internal/mount/mount.go` — added two typed, session-owned caches
  (`stateCache *statecache.Cache[*mountproto.StateResponse]`,
  `configCache *statecache.Cache[*mountproto.ConfigResponse]`) and a session-lifetime
  `caps *mountproto.CapabilitiesResponse`; `loadState`/`loadConfig` are the cache
  loaders (fresh reads bound to the captured client, with boot_id restart detection on
  STATE); `state(maxAge)`/`config(maxAge)` read through the caches; `capsForRead`
  serves the stored capabilities; `resetCaches` invalidates and replaces both caches on
  detach; `invalidateState`/`invalidateStateAndConfig`/`invalidateAction` invalidate the
  affected caches after commands, bound to the originating client.
- `internal/mount/state.go`, `astronomy.go`, `device_state.go`, `status.go`,
  `config.go`, `time.go`, `capabilities.go`, `site.go` — consumers now read through
  `state(...)`/`config(...)`/`capsForRead()`; `UTCDate` stays fresh (`config(0)`).
- `internal/alpaca_mount/properties.go`, `common.go` — the read handlers now map the
  device error through `mountErrorNumber` (previously hard-coded 1027), so a firmware
  domain error, a protocol error, or a mutation-invalidated snapshot maps to its
  specific code while only an actual session loss maps to 1027.

**Final freshness mapping.**

| Consumer | Freshness |
|---|---|
| Web UI `Status` | 800 ms STATE + 1000 ms CONFIG_GET |
| Alpaca RA/Dec/Alt/Az/SiderealTime/SideOfPier/Slewing/Tracking/AtHome/AtPark/DeviceState/`IsError` | 100 ms STATE |
| Alpaca `IsPulseGuiding` | 50 ms STATE |
| `AbortSlew` tracking prerequisite | fresh STATE (`fetchState`) |
| Site/guide-rate getters | 1000 ms CONFIG_GET |
| `UTCDate` | fresh CONFIG_GET (`config(0)`) |
| Capabilities / `MoveAxisSpeeds`/`MoveAxisMax` | session lifetime (stored `caps`) |
| `DestinationSideOfPier` | uncached QUERY_SIDE |

**Command invalidation matrix.**

- **STATE only** — `goto`, `stop`, `guide`, `home`, `park`, `unpark`, `move`,
  `limits`, `tracking`, `move_axis`, `move_axis_both` (routed through `action`/`control`).
- **STATE and CONFIG_GET** — `config_site`, `config_guide`, `config_utc` (routed through
  `configWrite`, `SetUTCDate`, `provideTime`): STATE carries `config_rev` and
  config-dependent fields.
- **RESET** — invalidates the whole session (`disconnect`, which also discards `caps`).

Invalidation runs after the command's wire round-trip and before it becomes externally
observable, bound to the originating client (`e.conn == c`), so an obsolete command
never invalidates a replacement session's caches. An ambiguous motion outcome keeps the
existing transport behavior (a lost response is a transport failure, never replayed).

**STATE and CONFIG_GET ownership and session lifecycle.** Both caches are session-owned:
on every actual session loss (manual disconnect, transport failure,
`HANDSHAKE_REQUIRED`, boot_id change, firmware restart, `RESET`, reconnection)
`disconnect` invalidates and replaces both instances and discards `caps`. `state()`/
`config()` capture the client and cache instance together under `m.mu`, bind the loader
to that client, verify `current(c)` before transmitting and before returning a snapshot,
so obsolete consumers cannot transmit against, reuse, or invalidate a replacement
session.

**Critical read and synchronization strategy.** The MOUNT model has no `opMu` (unlike
EAF/FAN/AMB): wire requests are serialized by the transport's `reqMu`, config
read-modify-write by `mountproto.Client.configMu`, and session identity by `m.mu`. The
cache loaders therefore do not acquire an operation lock; they reuse the transport
serialization and re-check `current(c)` around the wire read. Critical prerequisites
(`AbortSlew`) read fresh state through `fetchState` → `loadState`, never the cache, so a
cache hit cannot bypass them. There is no lock inversion: `m.mu` may order into `cache
mu` (via `invalidate`/`resetCaches`), but `cache.Get` releases `cache.mu` before running
the loader, which takes `m.mu`.

**Error translation.** `state()`/`config()` distinguish the two causes of a
`statecache.ErrInvalidated`: a normal mutation in a live session returns the internal
sentinel `mount.ErrSnapshotInvalidated`, while an actual session loss returns
`errNotConnected` (1027). The read handlers map through `alpaca_mount.readErrorNumber`,
which preserves the established read contract — every read error is 1027 — except the
specifically approved mutation-invalidation distinction (`ErrSnapshotInvalidated` →
1025, E288). A genuine firmware `INVALID_REQUEST`, a protocol failure and a transport
failure all preserve their previous 1027 mapping. The write path keeps `mountErrorNumber`
(unchanged). No new public Alpaca error number or wire result code, no generic cache
error leaks, no automatic retry.

**Regression coverage added** (`internal/mount/cache_test.go`): STATE sharing across
consumers, mixed 100/800 ms STATE freshness, CONFIG_GET sharing (1000 ms), fresh
`UTCDate`, session-lifetime CAPS reuse, `Stop` invalidating STATE only, configuration
write invalidating both caches, `DeviceState` from one STATE + one CONFIG, `AbortSlew`
fresh prerequisite, mutation invalidation surfacing `ResultInvalidRequest` instead of a
false disconnection, session loss invalidating/replacing both caches, and `RESET`
invalidating the session. The existing `session_test.go`/`state_test.go` fixtures were
updated to initialize the caches/caps via the new `NewForTest`/inline caches.

**Pending manual validation (owner, on hardware).** Run `go test ./internal/mount/...`
and `go test ./internal/alpaca_mount/...`, then confirm on hardware that the UI and
Alpaca consumers stay within their freshness budgets, that MOVE/STOP/GOTO/… effects
appear at the next read, and that a session loss still reads as not-connected while a
mutation-invalidated read does not.

**Owner review corrections (E280–E285).**

- **E280 — aggregate session consistency.** `Status`, `DeviceState`, `Altitude` and
  `Azimuth` previously captured STATE and CONFIG_GET independently, so a session
  replacement between the two reads could mix snapshots from two sessions. They now bind
  both acquisitions to one captured session: `captureSession` captures the client and
  both cache instances together under `m.mu`; `readState`/`readConfig` read a cache bound
  to that client; `stateConfig` returns both snapshots bound to one session (strict, for
  `DeviceState`/`Altitude`/`Azimuth`); `Status` re-checks `current(c)` before publication
  and discards the aggregate on a session change. No composite operation performs a
  subsequent acquisition against a replacement session.
- **E281 — terminal transport closure.** A terminally closed transport can remain
  attached (`m.conn == c`) in the window before `watch()` detaches it. `readState`/
  `readConfig`/`capsForRead` now check `sessionDead(c)` before the acquisition and before
  returning a cached result, so a cache hit on a dead transport reads as not-connected,
  never as operational.
- **E282 — LIMITS invalidation.** Verified against `PROTO01_SPECIFICATION.md` §5.18:
  `LIMITS` returns `19,<id>,0` with no `config_rev` and no `CONFIG_GET` fields, and the
  spec only increments `config_rev` on `CONFIG_SITE`/`CONFIG_GUIDE`/`CONFIG_UTC`. LIMITS
  is therefore a **STATE-only** mutation; the implementation (via `invalidateAction`)
  follows the approved §4.4 policy. No change.
- **E283 — Alpaca error mapping compatibility.** The read handlers now map through
  `readErrorNumber`, which preserves the established read contract (every read error →
  1027) except the approved mutation-invalidation distinction (the `mount`
  `ErrSnapshotInvalidated` sentinel → 1025, refined further by E288). This is narrower
  than the earlier `mountErrorNumber` unification: firmware domain errors and protocol
  failures on reads remain 1027 (unchanged), while `getDestinationSideOfPier` keeps its
  pre-existing `mountErrorNumber` mapping.
- **E284 — regression fixtures and coverage.** Corrected request-id and response
  fixtures (response helpers with explicit ids), scripted the `Status` CONFIG_GET read,
  used distinct tracking states in `TestAbortSlewPrerequisiteFresh`, replaced the
  white-box dual-invalidation test with a real `SetUTCDate` mutation, and added coverage
  for 50 ms `IsPulseGuiding` freshness, concurrent coalescing, fresh read-modify-write
  (`SetSiteLatitude`), uncached `QUERY_SIDE`, obsolete-command invalidation isolation,
  terminal closure with cached STATE/CONFIG/CAPS, and `readErrorNumber` mapping
  (`TestReadErrorNumber`). `TestSessionLossInvalidatesBothCaches` also asserts a pending
  acquisition is rejected.
- **E285 — SetUTCDate session lifecycle (corrected).** `SetUTCDate` now calls
  `onSessionError` (so `HANDSHAKE_REQUIRED` detaches the session) and sets `manualUTC`
  only while the originating client is still current (`m.conn == c`), so an obsolete
  successful UTC command cannot modify a replacement session's override. Classified as a
  pre-existing defect correction; UTC cadence, clock source, manual-override semantics
  and the time-sync architecture are unchanged.

**Final corrections (E286–E288).**

- **E286 — terminal closure during invalidation.** The `ErrInvalidated` branches of
  `readState`/`readConfig` now classify a mutation with `current(c) && !sessionDead(c)`;
  a terminally closed (but still attached) transport is a session loss, not a mutation.
- **E287 — aggregate session metadata and publication.** `captureSession` now also
  captures `meridianFlip` and `name` under the same `m.mu` read, so a snapshot is always
  interpreted with its own session's metadata. `SideOfPier`, `DeviceState` and `Status`
  use the captured flip/name; `movementAppend` is bound to the producing client and never
  modifies a replacement session's history; the audit event cadence is unchanged.
- **E288 — exact read error compatibility.** The mutation-invalidation error is now the
  internal sentinel `mount.ErrSnapshotInvalidated` (not a `*mountproto.Error{
  ResultInvalidRequest}`), so `readErrorNumber` maps local snapshot invalidation → 1025
  while a genuine firmware `INVALID_REQUEST` keeps its historical 1027. `TestReadErrorNumber`
  distinguishes the two.

**Final Status consistency (E289).**

- **E289 — terminal transport closure during aggregate Status.** `Status` previously
  checked only `current(c)` after the STATE and CONFIG_GET acquisitions; a successful STATE
  followed by a terminal transport failure during CONFIG_GET left the closed client
  temporarily attached (`current(c)` true), so the aggregate could publish operational
  information and movement history from a dead session. `Status` now discards the aggregate
  when `!current(c) || sessionDead(c)`, which also runs before `movementAppend`/audit, so an
  invalid aggregate cannot publish movement history as current. A recoverable CONFIG_GET
  error keeps the existing partial-status behaviour (STATE published, config omitted).
  Added `TestStatusTerminalClosureDuringConfig` and
  `TestSetUTCDateObsoleteDoesNotSetManualUTC`.

**Owner-reported regression results (PERF01.4.4).** The owner ran
`go test -count=1 -v ./internal/mount ./internal/alpaca_mount`: the Alpaca MOUNT
tests passed, and the new MOUNT cache tests passed except `TestAbortSlewPrerequisiteFresh`
(a fixture expectation); the MOUNT suite then aborted on a nil-pointer panic in an
existing session test. The two root causes are recorded below (E290, E291). The full
MOUNT suite has not yet passed end-to-end — its execution was interrupted by the panic.

**E290 — incorrect STOP wire expectation.** `TestAbortSlewPrerequisiteFresh` expected
`10,3` for the STOP, but the authoritative `STOP` encoding carries its `scope` argument:
`10,3,0` (`mountproto.Action` "stop" → `CmdStop` with scope "all" = 0). The exact wire
assertion was corrected to `2,1` / `2,2` / `10,3,0`, preserving the distinct cached and
fresh tracking states and the assertion that AbortSlew uses fresh tracking information.
No production STOP or AbortSlew change.

**E291 — uninitialized cache instances in test fixtures.** The existing session tests
constructed `&Mount{…}` without the STATE/CONFIG_GET caches, so
`TestOnSessionErrorDisconnectsOnHandshakeRequired` panicked in `resetCaches` →
`statecache.Cache.Invalidate` (nil receiver). All MOUNT session fixtures
(`TestOnSessionError*`, `TestObsoleteClientDoesNotModifySession`,
`TestFetchStateIgnoresObsoleteClient`) now initialize the caches explicitly (the
partially-initialized conditions under test are unchanged); `TestFetchStateDetectsRestart`,
`TestMoveAxisMaxUsesMoveMaxDps`, `TestDisconnectClearsTransientState`, and the
`state_test.go` fixtures already carried the caches. `TestDestinationSideOfPierForkDoesNotQuery`
is a valid zero-conn fork fixture that never touches the caches. No production nil-handling
was added.

**Historical (resolved).** The earlier pending MOUNT regression re-run was completed: the
owner confirmed the full MOUNT regression suite passes after E290–E291 (recorded below).
No pending MOUNT-regression action remains.

**Owner-confirmed.** The MOUNT regression suite passes after E290–E291, and the Alpaca
MOUNT regression suite passed. **PERF01.4 is complete.** All four device cache integrations
(FAN, AMB, EAF, MOUNT) are accepted. Physical validation and performance measurement remain
pending (PERF01.5 / PERF01.6).

---

## 13. PERF01.5 — Functional validation and performance measurement plan

Status: **planning only.** No measurement has been executed; every scenario below is
pending. This section is the owner-executable validation and measurement plan, not a record
of results. Final consolidation belongs to PERF01.6.

### 13.1 Existing validation infrastructure (audit)

- **Alpaca integration suite** — `test/alpaca` (build tag `integration`), a faithful port of
  the firmware's original pytest Alpaca suite. It drives the running bridge over HTTP
  (`ALPACA_BASE`, default `http://localhost:11111`) and covers the **telescope** device:
  GOTO arrival/sequence/speed/limits/meridian, tracking, guide, HOME, PARK, time source,
  session resilience, concurrency, the V4 interface and the manual/limits/ref assertions.
  Run with `go test -tags=integration ./test/alpaca` against `go run .`. It does **not**
  exercise the focuser/fan/ambient Alpaca devices.
- **CDC protocol test utilities** — `internal/*proto/*_test.go` + `csv_test.go` (scripted
  serial ports) are the deterministic wire-level unit tests already used by PERF01.4; they
  do not run against hardware.
- **Firmware CDC functional suite** — `mount_firmware/test/proto` (outside this repo),
  run against the real firmware on NRM-HA/BFT/Monturita (QA-002/QA-004/QA-005). It is the
  existing pre-gateway hardware validation procedure to reuse for physical checks.
- **Diagnostic logging** — `tools/logx` structured logs (correlation id), per-controller.
- **Traffic observation** — `internal/events` is an append-only SQLite audit log
  (`events.db`, path from `env.DBPath`, default user config dir). It records:
  - `alpaca.command` / `alpaca.response` — every Alpaca request/response across **all four**
    Alpaca servers (shared GIN middleware), correlated by `correlation_id` (UUID), with
    method, path, query, status, error number and transaction ids.
  - `mount.command` / `mount.response` — every **mount** CDC command with its `family`
    (capabilities/state/config/control/action/query), `msg_id`, and typed detail columns
    (action name, config fields, tracking/manual fields). The raw numeric CSV `cmd` is not
    stored; the `family` plus the typed detail columns distinguish the specific command
    (e.g. `action` name; config field presence; tracking vs manual rates).
  - `sensor.reading` — one event per Web UI `Status()` poll per device (mount/eaf/fan/amb).
- **Web UI diagnostics** — sensor status, movement history (mount), vibration history (amb),
  temperature history; no CDC request counter.
- **Performance measurement scripts** — none exist.

**Observability boundaries (E292).** PERF01 preserves UI audit cadence independently of
cache hits and physical acquisitions, so the five concepts must not be conflated:

1. **UI observation** — a `sensor.reading` event (the Web UI's ~1 Hz poll, re-presenting a
   possibly-cached snapshot). It is **not** an acquisition.
2. **Alpaca request** — an `alpaca.command` event (a client's property/method call).
3. **Actual CDC request** — a `mount.command` event (a wire round-trip). Directly observable
   **for the mount only**.
4. **Successful CDC acquisition** — a `mount.response` with `ok=1` (a completed wire read).
5. **Cache reuse** — a read served from a snapshot issues **no** CDC request. It is
   observed per-property, not as a global count: for a controlled workload with a known
   request→acquisition mapping (one property → one STATE read, or an aggregate → one STATE +
   one CONFIG read), the reduction is the difference between the expected uncached CDC
   count and the observed mount CDC count. A naive "Alpaca total − CDC total" is **not** a
   cache-hit ratio, because different properties, aggregates, UI observations, configuration
   reads and mutations have different CDC requirements (E298). Report actual traffic
   reduction for equivalent workloads only.

**What can actually be measured today** (without new instrumentation):

- **Mount CDC request count by specific command** — `event_mount_command`, split by `family`
  and the typed columns (§13.3). This is the primary PERF01 signal.
- **Mount successful/failed acquisitions** — `event_mount_response.ok`.
- **Mount CAPS reuse** — `capabilities` appears once per session.
- **Alpaca request count and approximate latency** — `alpaca.command` count; latency ≈ the
  `ts` difference between a correlated `alpaca.command`/`alpaca.response` pair
  (millisecond-resolution enqueue time — approximate, not a precise timing instrument).
- **UI observation cadence** — `sensor.reading` event rate per device (an observation, not an
  acquisition).

**What cannot currently be measured** (without new instrumentation):

- **Direct EAF/FAN/AMB CDC request counts** — the accessory protos use `RoundTrip`, not the
  audited `RoundTripAudited`, so they are absent from the audit log. They are **not** derivable
  from `sensor.reading` (an observation, not an acquisition). Any accessory CDC count requires
  the temporary instrumentation in §13.6.
- Sub-millisecond latency (the audit `ts` is millisecond-resolution enqueue time).
- Physical axis/position truth (out of scope — the firmware owns physical authority).

### 13.2 Physical functional validation checklist

Reuse the firmware CDC functional suite (`mount_firmware/test/proto`) and the Alpaca
integration suite (`go test -tags=integration ./test/alpaca`) before/alongside the manual
checks. Apply the firmware QA-002 criteria: three profiles (NRM-HA, BFT, Monturita), record
failures/omissions/intermittency, do not redefine HOME or repeatedly write flash without
opt-in, and never confuse a host/synthetic result with mechanical validation. This checklist
is **electronic (gateway) validation** — mechanical validation under real load remains the
firmware's separate responsibility (QA-004/QA-005) and is not re-validated here. PERF01
modifies the gateway, not firmware motion behavior.

**MOUNT** (per profile NRM-HA / BFT / Monturita):

- Connection + session initialization: handshake, capabilities, boot identity; Web UI shows
  the mount name and state. Reconnection after an unplug is **manual** (UI Connect); the
  gateway detects hot-unplug but does not auto-reconnect.
- Web UI status + configuration: STATE and CONFIG_GET fields populate; settings reflect the
  firmware; disconnect shows the "disconnected" view without a false reading.
- Alpaca coordinate/state getters: `rightascension`, `declination`, `altitude`, `azimuth`,
  `siderealtime`, `sideofpier`, `slewing`, `tracking`, `atpark`, `athome`, `devicestate` —
  values sane, not-connected (1027) when unplugged.
- Tracking transitions: `tracking=true/false`, `trackingrate`, `selectedtrackingrate`;
  state reflects the change on the next read.
- MoveAxis and STOP: `moveaxis`, manual rate zero-stops, `abortslew`, `stop`; STOP halts
  motion; `AbortSlew` preserves/restores the prior tracking mode.
- GOTO: `slewtocoordinatesasync` arrival within tolerance; `targetra/targetdec` set/get.
- HOME and PARK: `findhome`/`park`/`unpark`; `athome`/`atpark` reflect state; the exact-HOME
  and `position_uncertain` latching (SAFE-002) are preserved.
- PulseGuide + IsPulseGuiding: `pulseguide` in four directions; `ispulseguiding` reflects an
  active pulse.
- Site/UTC/guide rates: `sitelatitude/longitude/elevation`, `utcdate`, `guiderate*`
  round-trip. `axisrates` reports the **MoveAxis motion-rate range** `[0, move_max]` — it is
  not a mechanical position limit; mechanical/operational limits are the firmware-authoritative
  `ra_min/ra_max/dec_min/dec_max` in the STATE snapshot and capabilities (visible in the UI
  status, not as an Alpaca limits property).
- Configuration read-modify-write: a single-field `sitelatitude` write preserves the other
  site fields (RMW), config_rev increments, STATE reflects the new config_rev.
- Explicit disconnect/reconnect: unplug and replug; the gateway re-detects on the owner's
  manual Connect and re-handshakes; no stale snapshot or stale capability is served.
- Explicit RESET (the `reset` command → firmware reboot) vs an external restart: `RESET`
  invalidates the whole session (boot_id change on the next read); an external power-cycle
  likewise surfaces as a boot_id change; both recover on the owner's manual Connect.
- Session recovery: `HANDSHAKE_REQUIRED`/transport loss surfaces as not-connected; a fresh
  manual Connect restores operation.

**EAF** (electronic; no MaxStep/MaxIncrement is part of the MOUNT vocabulary):

- Position and IsMoving through Alpaca focuser (`position`, `ismoving`); `maxstep`/
  `maxincrement` report the focuser limits (EAF-specific, not used for MOUNT).
- Absolute motion (Alpaca `move` → `MoveTo`); relative motion (Web UI `MoveBy` — internal,
  not an ASCOM Focuser endpoint).
- STOP (Alpaca `halt` → `Stop`); ENABLE (Web UI `SetEnabled` — internal).
- Position reference validity (`counter_valid`): surfaced through the move error contract
  (`ErrNoReference` → invalid operation) and the UI status; there is no distinct Alpaca
  Focuser "position valid" property.
- Counter validation (COUNTER_CHANGED reconciliation) and no stale position after a command
  (state invalidation).
- Temperature source: the focuser `Temperature` derives from ambient + mirror sensors; a
  missing sensor omits it (no fabricated value).
- Disconnect/reconnect: manual.

**FAN** (electronic):

- Fan state and control (mode/power/speed/manual-speed); PWM and RPM reporting.
- Mirror temperature.
- Shared snapshot consumers (UI status + Alpaca Switch + EAF temperature derive) stay
  consistent; fixed 800 ms freshness (no sub-800 ms acquisition).
- Disconnect/reconnect: manual.

**AMB** (electronic):

- Environment readings (ambient °C, humidity %, dew point).
- Orientation (pitch/roll, gravity vector).
- Vibration (RMS/peak accel, velocity, ISO zone); history appends **one sample per
  successful, valid STATE_VIBRATION acquisition that carries a velocity measurement**, and
  **none on a cache hit**; a valid sample survives a later recoverable orientation error.
  There is no guaranteed periodic acquisition frequency — acquisition is demand-driven under
  the fixed 800 ms freshness.
- Shared environment consumers (Alpaca ObservingConditions, Switch ch.4, EAF temperature)
  stay consistent; fixed 800 ms freshness.
- `refresh` remains a no-op (does not invalidate or force acquisition).
- Disconnect/reconnect: manual.

Only actually-supported functionality is listed; no new hardware command is implied.

### 13.3 Performance measurement methodology

**Baseline (E295).** The pre-PERF01 baseline is the committed `HEAD` (`bc5aed4`), which
contains the completed CSV migration (mount + EAF + FAN + AMB) but none of the PERF01 cache
changes (those are uncommitted in the working tree). No previously-recorded measurement
exists. To run the baseline without disturbing the working tree, use a **separate git
worktree** (do not stash or reset):

```sh
git worktree add ../mount_panel_baseline bc5aed4
(cd ../mount_panel_baseline && go run .)   # baseline
# ... later, from the PERF01 working tree: go run .
git worktree remove ../mount_panel_baseline   # after validation
```

The assistant will not create the worktree, stash, reset, or commit. No measured improvement
is claimed before this before/after comparison is recorded.

**Equivalent conditions.** Keep the firmware version, hardware, profile (NRM-HA/BFT/
Monturita), site/guide/UTC configuration and the connected accessory set identical across
the baseline and PERF01 runs; record each run's `start_ms`/`end_ms` so the two windows are
independently identifiable in the audit log. **E297 (resolved):** the previously reported
MOUNT connection failure was an environment/version compatibility incident — an outdated or
incompatible flashed firmware — now confirmed resolved; it was not a PERF01 regression and
required no production correction. Firmware must be flashed to the matching version before
measurement.

**Proposed workload parameters (experimental, not acceptance thresholds):** 10 s warm-up,
60 s measured interval, three repetitions per scenario; synthetic Alpaca polling at 5 and
10 cycles/second against an identical property set; identical firmware, hardware, profile and
configuration for baseline and PERF01; sequential baseline-then-PERF01 execution. Record,
per run: duration, device profile, firmware version, gateway commit/state, client request
frequency, the **achieved** request frequency (the workload may not sustain the requested
rate — record it), active consumers, and any error counts. Report median, p95 and maximum
latency, and separate synthetic from real N.I.N.A./PHD2 results.

**Standalone workload utility.** `test/perf/alpaca_poll.py` (standard library only) is the
synthetic polling workload for §13.4 scenarios: configurable `--base`, `--device`,
`--preset state|config|pulse` (or `--properties`), `--rate`, `--warmup`, `--duration`,
`--clients`, `--timeout`, `--out`. It issues read-only GETs, records monotonic per-request
latency, classifies ok/http/transport/alpaca/malformed errors, reports the **achieved** rate
and median/p95/max latency, and writes a self-describing CSV whose `start_ms`/`end_ms`
(unix ms) match the audit `ts` window. It never issues movement or mutation commands. See
§13.8 for exact commands and lifecycle. A plain `curl` loop is a minimal alternative for
request counting and **can** report per-request latency via `-w '%{time_total}'`; it does not
classify Alpaca application errors or aggregate percentiles as conveniently.

**Owner-executable queries (bounded to a run, E294/E306).** The `ts` (unix ms) lives on the
shared `events` table only; the specialized tables link to it via `events.id = <detail>.event_id`.
Scope every query to `[<start_ms>, <end_ms>]`; substitute the literal timestamps. Wait ~1 s
after the run ends (events are written asynchronously — §13.1) or shut the app down cleanly
first (`Close` flushes). The `ts` is enqueue time (ms); latency is approximate.

```sql
-- mount CDC command count, by family (specific command via the typed columns)
SELECT mc.family, COUNT(*) FROM event_mount_command mc
JOIN events e ON e.id = mc.event_id
WHERE e.ts BETWEEN <start_ms> AND <end_ms> GROUP BY mc.family;

-- STATE reads (family 'state' is a single command)
SELECT COUNT(*) FROM event_mount_command mc
JOIN events e ON e.id = mc.event_id
WHERE mc.family='state' AND e.ts BETWEEN <start_ms> AND <end_ms>;

-- CAPABILITIES commands (family 'capabilities'); issued once per connect attempt, so this
-- counts connect attempts, not independently-established successful sessions (E300)
SELECT COUNT(*) FROM event_mount_command mc
JOIN events e ON e.id = mc.event_id
WHERE mc.family='capabilities' AND e.ts BETWEEN <start_ms> AND <end_ms>;

-- CONFIG_GET (read): a config command with no config fields set
SELECT COUNT(*) FROM event_mount_command mc
JOIN events e ON e.id = mc.event_id
WHERE mc.family='config'
  AND mc.lat IS NULL AND mc.lon IS NULL AND mc.elevation IS NULL
  AND mc.guide_rate_ra IS NULL AND mc.guide_rate_dec IS NULL AND mc.utc IS NULL
  AND e.ts BETWEEN <start_ms> AND <end_ms>;

-- config mutations (any config field set: site / guide / utc)
SELECT COUNT(*) FROM event_mount_command mc
JOIN events e ON e.id = mc.event_id
WHERE mc.family='config'
  AND (mc.lat IS NOT NULL OR mc.lon IS NOT NULL OR mc.elevation IS NOT NULL
       OR mc.guide_rate_ra IS NOT NULL OR mc.guide_rate_dec IS NOT NULL OR mc.utc IS NOT NULL)
  AND e.ts BETWEEN <start_ms> AND <end_ms>;

-- action commands by name (goto/stop/guide/home/park/unpark/move/limits/reset)
SELECT mc.action, COUNT(*) FROM event_mount_command mc
JOIN events e ON e.id = mc.event_id
WHERE mc.family='action' AND e.ts BETWEEN <start_ms> AND <end_ms> GROUP BY mc.action;

-- control commands: tracking vs manual rates
SELECT COUNT(*) FROM event_mount_command mc
JOIN events e ON e.id = mc.event_id
WHERE mc.family='control' AND mc.tracking IS NOT NULL
  AND e.ts BETWEEN <start_ms> AND <end_ms>;
SELECT COUNT(*) FROM event_mount_command mc
JOIN events e ON e.id = mc.event_id
WHERE mc.family='control' AND (mc.manual_ra_dps IS NOT NULL OR mc.manual_dec_dps IS NOT NULL)
  AND e.ts BETWEEN <start_ms> AND <end_ms>;

-- successful vs failed mount operations, split into read acquisitions vs mutation
-- responses. In the response table a CONFIG_GET (read) is the only config-family
-- response whose config columns are populated; CONFIG_SITE/GUIDE/UTC responses carry
-- no config fields, so they are mutations (E305). (The command table is the inverse:
-- a CONFIG_GET command carries no config fields, a mutation does.)
SELECT
  CASE
    WHEN mr.family IN ('state','capabilities','query') THEN 'read'
    WHEN mr.family='config' AND (mr.lat IS NOT NULL OR mr.lon IS NOT NULL
          OR mr.elevation IS NOT NULL OR mr.guide_rate_ra IS NOT NULL
          OR mr.guide_rate_dec IS NOT NULL OR mr.utc IS NOT NULL OR mr.config_rev IS NOT NULL)
          THEN 'read'
    WHEN mr.family='config' THEN 'mutation'
    ELSE 'mutation'
  END AS kind, mr.ok, COUNT(*)
FROM event_mount_response mr
JOIN events e ON e.id = mr.event_id
WHERE e.ts BETWEEN <start_ms> AND <end_ms>
GROUP BY kind, mr.ok;

-- Alpaca request count (events has ts directly)
SELECT COUNT(*) FROM events
WHERE event_type='alpaca.command' AND ts BETWEEN <start_ms> AND <end_ms>;

-- successful vs failed Alpaca responses
SELECT (ar.error_number=0) AS ok, COUNT(*) FROM event_alpaca_response ar
JOIN events e ON e.id = ar.event_id
WHERE e.ts BETWEEN <start_ms> AND <end_ms> GROUP BY ok;

-- Alpaca request latency (ms), approximate: correlated command/response ts delta on events
-- (median/p95/max are computed by the owner from the dumped latencies, e.g. sort/awk)
SELECT (r.ts - c.ts) AS latency_ms
FROM events c JOIN events r ON r.correlation_id = c.correlation_id
WHERE c.event_type='alpaca.command' AND r.event_type='alpaca.response'
  AND c.ts BETWEEN <start_ms> AND <end_ms>;

-- UI observation cadence (NOT an acquisition count; events has ts directly)
SELECT source, COUNT(*) FROM events
WHERE event_type='sensor.reading' AND ts BETWEEN <start_ms> AND <end_ms> GROUP BY source;
```

**Measurement limitations (E294).**

- The raw numeric CSV `cmd` is not stored; the specific mount command is recovered from
  `family` + the typed detail columns. `family='config'` alone cannot distinguish `CONFIG_GET`
  from a mutation — the queries above use field presence.
- A mount command→response latency join (`mount_command` × `mount_response` on `msg_id`) is
  approximate and only valid within a single session: `msg_id` restarts at 1 on each connect.
- A session boundary is not recorded (the handshake is not audited). A `capabilities` count
  records **connect attempts**, not independently-established successful sessions: a connect
  can fail after CAPS (boot_id mismatch, transport failure during initialization), so a
  successful session is confirmed only by the full connect sequence (CAPS + STATE + UTC
  write), not by the CAPS count alone (E300).
- The audit is written **asynchronously** (100 ms flush / 256-event batch); `ts` is the enqueue
  time, not the wire time, and a query immediately after a run may miss trailing events.
- The event log has **no automatic retention** — it grows unbounded; always scope by `ts`.
- The audit `Record` send is **blocking** (bounded 8192-entry channel): it does not drop
  events, but under extreme sustained load it can back-pressure the caller and inflate latency.

### 13.4 Integrated workload scenarios

Mark each as **synthetic** (controlled) or **real** (N.I.N.A./PHD2). Preserve the existing
UI ~1 Hz cadence; do not add periodic polling to the gateway.

| Scenario | Consumers | Purpose |
|---|---|---|
| Web UI only | Wails UI polling | baseline UI **observation** cadence |
| Alpaca only (synthetic) | one client polling a fixed property set at 5/10 Hz | mount redundant-read reduction vs baseline |
| Web UI + Alpaca | both | shared-snapshot behaviour across consumer classes |
| Multiple concurrent Alpaca consumers | 2–4 clients, same/different properties | coalescing under concurrency |
| Read traffic + mutations | poll loop plus MOVE/STOP/GOTO/site writes | post-command invalidation + command latency under load |
| N.I.N.A. + PHD2 | real applications, where available | real-world traffic; do not attribute PHD2 RMS to caching |
| Multiple connected accessories | mount + EAF + FAN + AMB | cross-device shared-snapshot and isolation (functional; accessory CDC counts are not directly measured) |

### 13.5 Acceptance criteria

- No functional regressions (Alpaca + UI + firmware CDC suites).
- No movement or safety regressions (STOP/HOME/PARK/limits/position-uncertainty, SAFE-002).
- No stale-session reuse (disconnect/reconnect/boot change never serves a previous snapshot).
- Correct post-mutation invalidation (a read after MOVE/STOP/GOTO/config write observes
  post-command state).
- Fresh critical prerequisites (AbortSlew tracking read; config read-modify-write).
- Reduced redundant **mount** CDC traffic vs baseline (observed, not theoretical; no threshold
  is asserted without the measured baseline).
- No significant command-latency degradation attributable to caching.
- No duplicate AMB vibration history samples on cache hits (one sample per valid, fresh
  STATE_VIBRATION acquisition that carries a velocity measurement).
- No unintended cache or memory growth: the snapshot caches are single-value (bounded) and the
  movement/vibration histories are bounded rolling windows. The SQLite audit log grows
  **persistently** with no automatic retention — that is expected pre-existing audit growth, not
  a cache/memory regression; always scope audit queries by `ts`.

Observed results, theoretical expectations and unresolved measurements are kept separate in
the results table; none are filled in yet.

### 13.6 Instrumentation decision

Do **not** implement instrumentation yet. The existing `events` audit already covers the mount
CDC and all Alpaca traffic, which is sufficient for the primary PERF01 comparison (mount
STATE/CONFIG_GET/CAPABILITIES reduction).

The one gap is **direct accessory (EAF/FAN/AMB) CDC command counting** (their protos do not
audit, and `sensor.reading` is an observation, not an acquisition). If the owner requires a
direct accessory CDC count, the minimum temporary mechanism is a small counter/audit hook in
each accessory proto's `request` (mirroring the mount's `RoundTripAudited` audit hook), gated
or removed after validation. This is **not** implemented and **requires owner approval** before
any production change. It is unnecessary if the mount-level comparison is accepted as the
PERF01 performance signal.

### 13.7 Results table (pending)

All rows are unexecuted; fill them only with owner-recorded observations.

| Metric | Baseline (pre-PERF01) | After (PERF01) | Scenario | Status |
|---|---|---|---|---|
| measurement duration (monotonic, s) | — | — | Alpaca only | pending |
| Alpaca attempted / successful requests | — | — | Alpaca only | pending |
| mount STATE CDC count / interval | — | — | Alpaca only | pending |
| mount CONFIG_GET CDC count / interval | — | — | Alpaca only | pending |
| mount CAPABILITIES (connect attempts) | — | — | any | pending |
| **STATE acquisitions per successful Alpaca request** | — | — | STATE-only | pending |
| Alpaca ok latency (median/p95/max ms) | — | — | Alpaca only | pending |
| command latency under read load (ms) | — | — | read+mutate | pending |
| mount failed reads vs failed mutations | — | — | any | pending |
| amb vibration samples (per valid acquisition) | — | — | UI only | pending |

**Remaining validation (owner).** Execute §13.2 per profile, then §13.4 scenarios with
before/after measurement per §13.3, and record results in §13.7. Do not mark PERF01 complete;
physical validation and performance measurement remain PERF01.5 work, with consolidation in
PERF01.6.

### 13.8 Standalone workload utility (`test/perf/alpaca_poll.py`)

A self-contained, standard-library-only Python utility for the synthetic read-only polling
scenarios. It is a **test utility**, not production instrumentation; it will be removed (or
left under `test/`) after validation — it is not part of the gateway binary.

**Behavior (E301–E303).** Workload scheduling and duration use the **monotonic** clock; the
deadline is checked before each request and an in-flight request completes (no cancellation,
no backlog). Per-request `ts_ms` uses the **wall clock** (unix ms) for SQLite audit
correlation; the reported `duration_s` is the monotonic measurement elapsed time. Warm-up
reuses the same clients/rate/properties and preserves each client's monotonic transaction id
across both phases; warm-up requests are discarded. The p95 uses the nearest-rank convention.
A decoded response must be a JSON object with an integer `ErrorNumber` and, on success, a
`Value`; malformed responses are classified, never fatal. Successful-request latency is
reported separately from failed-request latency. `--rate`, `--timeout`, `--warmup` and
`--duration` are validated (finite, positive/≥0).

**Recorded per run (E304):** `start_ms`/`end_ms` (measurement window), monotonic `duration_s`,
attempted and successful request counts, attempted and successful rates, error counts by
category, and ok/failed latency statistics. CDC counts/rates are extracted from the audit by
the owner (§13.3), not by the utility. For controlled **STATE-only** experiments the
normalized metric is **mount STATE acquisitions per successful Alpaca request** (extracted
as `state` CDC count ÷ ok request count over the same window) — a controlled-workload
reduction signal, **not** an exact cache-hit ratio for general integrated workloads. Raw
counts and rates are always preserved.

**Default experimental parameters** (matching §13.3): 10 s warm-up, 60 s measured duration,
5 cycles/second, 1 concurrent client, the MOUNT STATE property set
(`rightascension declination siderealtime sideofpier slewing tracking athome atpark`). A
"cycle" is one pass over the property set.

**Exact owner-executable commands:**

```sh
# MOUNT STATE consumers (100 ms freshness) — the default experiment
python3 test/perf/alpaca_poll.py --base http://localhost:11111 --preset state \
  --rate 5 --duration 60 --out state_5hz.csv

# CONFIG_GET consumers (1000 ms freshness) — a separate experiment
python3 test/perf/alpaca_poll.py --preset config --rate 5 --duration 60 --out config_5hz.csv

# IsPulseGuiding consumer (50 ms freshness) — a separate experiment
python3 test/perf/alpaca_poll.py --preset pulse --rate 5 --duration 60 --out pulse_5hz.csv

# 10 Hz and multi-client variants
python3 test/perf/alpaca_poll.py --preset state --rate 10 --duration 60 --out state_10hz.csv
python3 test/perf/alpaca_poll.py --preset state --rate 5 --clients 4 --duration 60 --out state_5hz_4c.csv
```

**Baseline execution (E305).** `test/perf/alpaca_poll.py` is **absent from the pre-PERF01
baseline** (`bc5aed4`), so the owner must use the **same external script copy** against both
gateway instances — e.g. run it from the working tree, pointed at the baseline gateway's URL,
or copy it next to the baseline worktree. Run each gateway with an **independent audit
database location** (`env.DBPath`) so the two measurement windows are cleanly separated, and
give each run a **distinct `--out` CSV filename** (e.g. `baseline_state_5hz.csv` vs
`perf01_state_5hz.csv`). Keep firmware, hardware, profile, configuration, accessory set and
`--base` port identical across the two runs; record each run's printed `start_ms`/`end_ms`,
then scope the §13.3 SQL to those windows.

**Lifecycle.** This utility is a validation aid with no production dependency and no gateway
integration. It is not executed by the assistant and is not part of the build. If the owner
decides a synthetic polling utility is no longer needed, it can be deleted under `test/` with
no effect on the gateway.

### 13.9 Physical smoke results (owner-confirmed)

The owner executed five synthetic read-only polling workloads against the PERF01 gateway
connected to physical MOUNT hardware; all five completed **without errors** (0 errors). Each
run measured ~10 s with a 2 s warm-up. These are **smoke measurements**, not the formal 60 s
three-repetition baseline comparison, and the Web UI was running (additional traffic is
consistent with existing UI polling — the runs are **not** isolated Alpaca-only experiments).

| Workload | Successful requests | CDC STATE | CDC CONFIG | Median (ms) | P95 (ms) | Max (ms) |
|---|---:|---:|---:|---:|---:|---:|
| STATE, 5 Hz, 1 client | 400 | 50 | 10 | 0.640 | 4.618 | 5.202 |
| STATE, 10 Hz, 1 client | 800 | 68 | 10 | 0.613 | 3.496 | 5.215 |
| STATE, 5 Hz, 4 clients | 1600 | 50 | 9 | 1.038 | 4.328 | 8.085 |
| CONFIG, 5 Hz, 1 client | 250 | 10 | 10 | 0.662 | 1.824 | 2.429 |
| PULSE, 20 Hz, 1 client | 200 | 111 | 10 | 3.358 | 4.455 | 5.082 |

Total successful requests: **3250**; errors: **0**. Observed command intervals (ms):
STATE 5 Hz min 195 / avg 200.06 / max 206; STATE 10 Hz min 102 / avg 146.37 / max 201;
STATE 4 clients min 195 / avg 200.08 / max 205; CONFIG min 1003 / avg 1004 / max 1005;
PULSE min 53 / avg 89.99 / max 103. The owner also verified that **no mount command events**
were recorded during an idle interval with the UI closed and no Alpaca workload (no background
refresh). These observations are consistent with the expected cache coalescing (STATE ~8
requests per acquisition at 5 Hz across the 8-property set; CONFIG 1000 ms; PULSE 50 ms), but
**no exact cache-hit ratio or baseline improvement is claimed** until the formal §13.10
comparison is recorded.

### 13.10 Baseline comparison procedure (owner-executable)

Only **one gateway instance may access the physical mount at a time** — run the baseline and
PERF01 gateways sequentially, never concurrently against the same serial link.

**Baseline suitability.** `bc5aed4` is the pre-PERF01 baseline: it contains the completed CSV
migration (mount + EAF + FAN + AMB) and none of the PERF01 cache changes (those are
uncommitted in the working tree). Verify with `git log --oneline -1 bc5aed4` and
`git diff --stat bc5aed4` (expect only the PERF01 files changed).

**Worktree (do not stash or reset).**

```sh
git worktree add ../mount_panel_baseline bc5aed4
```

**Equivalent conditions.** Same firmware version, mount profile (NRM-HA / BFT / Monturita),
hardware, site/UTC/guide configuration, and accessory set for both runs; no other Alpaca
clients or the Web UI during the measured interval (close the UI, or run it identically for
both and note it as a non-isolated workload).

**Independent audit database.** Give each gateway its own `events.db` (via `env.DBPath`) so the
two windows never share a log — e.g. `baseline_events.db` and `perf01_events.db`. Record the
path used for each run.

**Same external polling utility.** `test/perf/alpaca_poll.py` is absent from `bc5aed4`; use the
**same script copy** against both gateways (run it from the working tree, pointed at the
baseline gateway's `--base` URL).

**Build and launch.** For each of baseline and PERF01, in its own directory:

```sh
# baseline (in ../mount_panel_baseline)
go run .          # starts the gateway + Alpaca server on the default port
# PERF01 (in the working tree)
go run .
```

**Formal measurement.** For each scenario (§13.4) run three repetitions with identical
parameters (default: 60 s measured, 10 s warm-up, 5 Hz, 1 client) and record each run's:
achieved attempted/successful rates, error counts, ok/failed latency statistics, CDC
STATE/CONFIG counts, and the normalized STATE-acquisitions-per-successful-request rate. Use
distinct `--out` filenames (e.g. `baseline_state_5hz_r1.csv`, `perf01_state_5hz_r1.csv`).

**Returning to the current PERF01 gateway.** After the baseline runs:

```sh
# stop the baseline gateway, then
git worktree remove ../mount_panel_baseline
# the PERF01 working tree is unchanged and can be relaunched with `go run .`
```

All measurement is owner-executed; the assistant does not run, build, or benchmark.

### 13.11 Performance validation acceptance and remaining validation

**PERF01.5.3 — performance validation accepted (owner-confirmed).** The owner accepts the
available experimental evidence as sufficient to validate the PERF01 performance objectives;
the remaining formal repetitions and baseline workloads are **intentionally waived** (not
executed, not "passed").

**Baseline measurements** (pre-PERF01 commit `bc5aed4`):

| Workload | Successful requests | CDC STATE | CDC CONFIG | CDC CAPS | Median ms | P95 ms | Max ms |
|---|---:|---:|---:|---:|---:|---:|---:|
| STATE, 5 Hz, 1 client | 400 | 410 | 10 | 10 | 3.423 | 4.427 | 4.970 |
| STATE, 10 Hz, 1 client | 800 | 810 | 10 | 10 | 3.412 | 4.259 | 9.931 |
| STATE, 5 Hz, 4 clients | 1600 | not measured | not measured | not measured | 10.024 | 10.323 | 20.627 |

All workloads completed without errors. Baseline STATE command intervals: 5 Hz min 3 ms /
avg 24.02 ms / max 181 ms; 10 Hz min 2 ms / avg 12.27 ms / max 85 ms.

**Comparison against the §13.9 PERF01 measurements** (owner-recorded):

- STATE 5 Hz total CDC: 430 → 60 commands (**86.05 %** reduction).
- STATE 10 Hz total CDC: 830 → 78 commands (**90.60 %** reduction).
- STATE 5 Hz median latency: **−81.30 %**.
- STATE 10 Hz median latency: **−82.03 %**.
- Four concurrent clients: median latency **−89.65 %**, P95 **−58.07 %**.
- No periodic CAPS commands were observed in the corresponding PERF01 workloads (session-
  lifetime CAPS reuse, D04).

**Limitations (preserved):** short synthetic measurement windows; additional traffic
consistent with UI polling (not isolated); no exhaustive statistical characterization; no
measured baseline CDC counts for the four-client workload; no baseline CONFIG or PULSE
workloads. The evidence supports the intended performance improvement; it does **not**
establish universal performance guarantees. Baseline CDC counts are not extrapolated to
unmeasured workloads.

**Remaining physical functional validation (PERF01.5.2) — concise checklist.** Reuse the
detailed §13.2 checklist and the existing Alpaca/CDC procedures; focus on the PERF01-specific,
externally-observable behaviours rather than repeating the accepted unit tests or the
synthetic measurements:

- **MOUNT** (per profile NRM-HA / BFT / Monturita): connect + UI/Alpaca status; a command
  (MOVE/STOP/GOTO/TRACKING/site/UTC/guide) is reflected on the **next** read (post-command
  invalidation, no stale snapshot); explicit disconnect → manual reconnect, firmware restart /
  `RESET` / boot_id change never serves a previous snapshot; `AbortSlew` restores the prior
  tracking; config single-field writes preserve the other fields (read-modify-write);
  HOME/PARK/limits/`position_uncertain` (SAFE-002) contracts unchanged.
- **EAF**: Position/IsMoving; absolute (`move`) and relative (UI `MoveBy`) motion; STOP/ENABLE;
  position after a command is fresh (no stale counter); COUNTER_CHANGED reconciliation; the
  derived Temperature omits a missing sensor; manual reconnect.
- **FAN**: state/control, PWM/RPM, mirror temperature stay consistent across UI/Alpaca/EAF
  consumers (shared snapshot); fixed 800 ms freshness; manual reconnect.
- **AMB**: environment/orientation/vibration readings; vibration history gains one sample per
  valid `STATE_VIBRATION` acquisition (none on a cache hit); `refresh` remains a no-op; manual
  reconnect.

**Remaining integrated validation (PERF01.5.4) — concise checklist.** Against real consumers
where available, no new instrumentation:

- **N.I.N.A.** — connect, slew/goto, plate-solve, tracking, park, and a session-loss recovery
  (unplug/replug) reading as not-connected then recovering.
- **PHD2** — calibration and pulse-guide response; do not attribute PHD2 RMS to caching.
- **Multiple accessories** — MOUNT + EAF + FAN + AMB simultaneously, confirming cross-device
  shared-snapshot behaviour and isolation (no stale value, no false disconnection).

Keep PERF01 open until the remaining PERF01.5.2 / PERF01.5.4 validation and the PERF01.6
documentation consolidation are complete.

