# USB01 — Persistent serial-port discovery optimization: CP0 design

**Status:** CP0 design (approved) → **CP1 implemented** → **final validation complete**. The owner
has reported successful functional validation ("everything appears to work correctly"). Formal
closure remains pending independent review of this delivery. Not marked accepted or closed.

**Authorization:** the owner has approved USB01. Scope is strictly a discovery-order optimization
plus a persistent per-device port preference. No firmware, protocol, backend motion logic or
unrelated frontend change is authorized.

---

## 1. Current connection architecture (source-verified)

### 1.1 Discovery is one shared, generic mechanism

All four logical devices connect through a single generic entry point:

- `internal/proto/detect.go:55` — `Detect[T any](label, none, probe)`. It enumerates CDC ports via
  `CandidatePorts()` (`detect.go:17`), and for each candidate: `ClaimPort` (`ports.go:23`),
  `OpenPort` (`port.go:6`), `NewCSVClient` (`csv.go:65`), then `probe(base)` — the device's typed
  client wrapping its handshake. On success the client owns the port and the timeout is switched to
  `DefaultTimeout`; on failure the client is closed and the next candidate is tried.
- `internal/proto/ports.go:11` — `DetectMu` serialises scans across devices; `ClaimPort`/`ReleasePort`
  maintain the shared port-ownership map so a port already owned (or being probed) by another device
  is skipped.
- The four wrappers (`internal/mountproto/detect.go:12`, `internal/eafproto/detect.go:12`,
  `internal/fanproto/detect.go:12`, `internal/ambproto/detect.go:12`) differ only in label, the
  "none found" error, and the handshake probe.

### 1.2 Identity is re-validated on every connect

Each handshake validates the full identity, so a remembered port that now holds a different device
fails cleanly and falls through to the next candidate:

- Mount (`internal/mountproto/client.go:45`): `device_type == 0`, `device_id ∈ {H300,bft,monturita}`,
  `proto == ProtoVersion`, plus `firmware_version`/`boot_id`.
- EAF (`internal/eafproto/client.go:47`): `device_type == 1`, `device_id == "eaf"`, `proto`, `boot_id`.
- Fan and Amb: analogous (`fanproto/client.go:47`, `ambproto/client.go:41`).

### 1.3 The "successful connection" boundary is the model, not the handshake

- Mount: `Mount.tryConnect()` (`internal/mount/mount.go:231`) = `mountproto.Detect()` (handshake)
  **+ `c.Caps()`**, then `m.conn = c` and `log "...connected on %s", c.PortName()` (`mount.go:253`).
- EAF/Fan/Amb: `tryConnect()` = `<proto>.Detect()` **+ `initSession()`** (caps/state/boot agreement),
  then `log "...connected on %s", c.PortName()` (`eaf/eaf.go:153`, `fan/fan.go:152`, `amb/amb.go:160`).

`c.PortName()` (`internal/proto/csv.go:78`) exposes the connected port name on every client.

### 1.4 Existing persistence

- `internal/mount/config_file.go` — the gateway-owned astronomical config (`configPath()` →
  `os.UserConfigDir()/mount_panel/config.json`, `config_file.go:27`), a JSON struct with site +
  guide-rate fields, loaded by `loadConfigFrom` (`:51`) and written atomically by `saveConfigTo`
  (`:104`, temp-file + rename). This is **mount-owned** and has **no serial-port field**.
- The accessory packages (`eaf`, `fan`, `amb`) have **no persistence of their own** and must not
  gain a dependency on the `mount` package.

---

## 2. Final discovery algorithm

`Detect[T](label, none, preferred, probe)` performs, in order (no separate connection path):

1. **Direct remembered-port attempt** (before any enumeration): if `preferred` is non-empty, probe it
   through the shared `tryCandidate` (claim → open → handshake). Success returns immediately, without
   enumerating. The remembered port is used **as persisted** — it is not rewritten to a canonical
   name, so a persisted dial-in `/dev/tty.X` opens that same endpoint.
2. **Fallback enumeration**: if the direct attempt fails (or there is no preference), enumerate
   `CandidatePorts()` and probe each candidate, skipping the already-tried `preferred` so no
   candidate is probed twice.

`tryCandidate` is the single claim/open/handshake path, shared by the direct attempt and the fallback.
Ownership, the handshake, timeouts and cleanup are unchanged; the handshake still re-validates device
identity on every connect. No retry loop or additional timeout is introduced.

## 3. Persistence design

A new minimal package `internal/ports` (single small JSON file, no new subsystem):

- File: `os.UserConfigDir()/mount_panel/ports.json` (same directory as the existing config and
  event DB; consistent with `configPath()`).
- Shape (one field per logical device; all optional):

  ```json
  { "mount": "/dev/cu.usbmodem…", "eaf": "…", "fan": "…", "amb": "…" }
  ```

- API:
  - `ports.Remembered(device string) string` — returns the remembered port or `""`.
  - `ports.Remember(device, port string) error` — load-modify-save of the single file under one
    package `sync.Mutex` (avoids lost updates when two devices connect concurrently).
- Reuses the `config_file.go` atomic-write pattern (temp file + rename) and its error/logging
  conventions. A missing file → no preference (normal discovery). Malformed file → warn and treat
  as no preference (never fatal). Stale/absent port → harmless.
- **No schema change** to the mount astronomical config; the accessory packages keep zero coupling
  to `mount`.

## 4. Persistence boundary (models)

- Mount `tryConnect()`: after `Caps()` succeeds and `m.conn` is set, `ports.Remember("mount",
  c.PortName())`; on error, `log.Printf("WARN Mount: persist port: %v", err)` and continue (the
  connection already succeeded).
- EAF/Fan/Amb `tryConnect()`: after `initSession()` succeeds, `ports.Remember("eaf"|"fan"|"amb",
  c.PortName())` with the same warn-and-continue handling.
- `Remember` is called **only** after the existing connection path considers the connection
  established, so an unsuccessful attempt never overwrites a previous preference. `Disconnect`
  does not touch the preference.

## 5. Files and functions to modify

| Change | Files |
|---|---|
| New | `internal/ports/ports.go`, `internal/ports/ports_test.go` |
| `Detect` + `preferredFirst` + test seams | `internal/proto/detect.go` |
| Thread `preferred` through | `internal/mountproto/detect.go`, `internal/eafproto/detect.go`, `internal/fanproto/detect.go`, `internal/ambproto/detect.go` |
| Read preference, pass it, persist on success | `internal/mount/mount.go`, `internal/eaf/eaf.go`, `internal/fan/fan.go`, `internal/amb/amb.go` |
| Regression tests | `internal/proto/detect_test.go` (+ reuse `scriptedCSVPort`/`fakePort` from `csv_test.go`) |

## 6. Concurrency and lifecycle assessment

- Detection is already serialised by `DetectMu`; the preferred-port reorder does not change that.
- Persistence load-modify-save is serialised by one package mutex, so two devices connecting at
  once cannot clobber each other's key.
- Persist happens under the model's existing connect lifecycle (after `conn`/session established),
  so a partial or failed connect never persists.
- Stale/missing preferences and persistence failures are all non-fatal and preserve today's
  discovery and connection-failure behaviour.

## 7. Regression plan (no hardware)

- `preferredFirst` unit tests: empty preference = identity; present preferred moved to front once;
  absent/stale preferred = unchanged; no duplicate candidate.
- `internal/ports` unit tests (temp-file path injection): first read empty; save→load round-trip;
  independent keys; malformed/missing file; concurrent load-modify-save under the mutex.
- `Detect`-level tests via a minimal seam: introduce package-level var hooks `candidatePorts` and
  `openPort` (the existing `SetInstance` "minimum test seam" idiom, not DI), reuse the
  `scriptedCSVPort` fake to answer the handshake per-port, and cover: remembered port probed first;
  wrong device_id / incompatible proto / handshake failure at the remembered port falls through;
  successful fallback persists the fallback port; all-fail preserves the prior preference; no
  double-probe of a failed candidate; behaviour with no preference is unchanged.
- Model-level: normal `Disconnect` does not clear the preference; a persistence error does not fail
  an otherwise-successful connection (mount/eaf via their existing `NewForTest`-style seams).

## 8. Architectural concerns

- The remembered port is strictly a discovery hint; the handshake still enforces identity, protocol
  compatibility and ownership — §6 of the requirement is satisfied by construction.
- A small new package is chosen over extending `mount`'s config because the accessory models must
  not import `mount`. This is a persistence file, not a new database or config subsystem.
- Only the discovery order changes; no firmware, wire-protocol, ownership, session, PERF01 or
  motion-intent behaviour is touched.

## 9. Implementation plan

- **USB01-CP1** (after approval): implement `internal/ports`, the `preferredFirst` + `Detect`
  reorder + minimal seams, the four `Xproto.Detect` wrappers, and the four model persistence
  points, plus the regression tests above. Run `go build ./...`, `go vet ./...`, `go test ./...`.
- **USB01-CP2**: software validation + owner hardware acceptance instructions; update ROADMAP and
  initiative documentation per evidence; do not mark accepted/closed before owner acceptance.

## 10. CP1 review corrections and startup investigation (R01–R05)

**R01 — discovery diagnostics.** `Detect` now logs one `[USB01] <device>: discovery start:
remembered port X / no remembered port, candidates [...]` line per attempt, after acquiring
`DetectMu` and enumerating, plus reworded distinct messages for each outcome: absent →
`not in candidates`, owned → `owned by another device`, open-fail → `open failed: <err>`,
handshake-fail → `remembered port failed, scanning` (+ the existing `probe <port>: <err>` detail),
fallback success → the model logs `connected on <port> via discovery`.

**Startup vs manual.** Each model now records the trigger with `[USB01] <device>: startup|manual
connection attempt`, via `connect("startup")` (called by `Init`'s `go …connectStartup()`) vs
`connect("manual")` (`Connect`, the UI path). The discovery diagnostic and the trigger line together
distinguish a failed startup enumeration from a later manual retry.

**R02 — no unnecessary writes.** `rememberAt` now skips `writeFile` when the freshly-read value
already equals the connected port (compared under the package mutex, never a stale loaded value).

**R03 — startup investigation.** Source-verified, no behaviour change:

- All four models had **one automatic startup connection attempt** (`Init()` → `go inst.Connect()`),
  **one serial enumeration per discovery** (`Detect` → `candidatePorts()` once), and **manual
  retry** (`App.ConnectX` → `model.Connect()`). These pre-date USB01 and are unchanged.
- **Enumeration** (`go.bug.st/serial v1.8.0`, `serial_darwin.go`): `devFolder="/dev"`,
  `osPortFilter = ^(cu|tty)\..*`. So `GetPortsList()` returns **both** `/dev/cu.*` and `/dev/tty.*`
  (dial-out/dial-in aliases of the same physical CDC device), and the gateway's `IsCdcName`
  (`detect.go`) keeps both (`usbmodem` matches both spellings).
- **Ownership is literal-name**: `ClaimPort` keys on the exact `/dev/…` string, so `cu.usbmodemX`
  and `tty.usbmodemX` are distinct ownership entries; the remembered preference is a literal name.
- **Likely cause of the observed startup EAF failure**: at `Init` time the macOS USB CDC device may
  not yet be enumerated, so the startup discovery sees an empty/incomplete candidate list and fails;
  the later manual attempt succeeds because the device has since appeared. This is a timing
  hypothesis, not a confirmed root cause. Per instruction, no retry, delay, polling, reconnection
  or alias-handling change was introduced.

**R04 — regression completeness.** Compared CP0 §7 against the tests and added the focused gaps:
`TestRememberAtSkipsUnchangedWrite` (R02), `TestDetectLogsRememberedPortNotInCandidates` +
discovery-start assertions, and `TestDetectSkipsOwnedRememberedPort`. Model-level "persist only on
success / disconnect-preserves-preference" is guaranteed by construction (no `Clear` API; `Disconnect`
does not touch `ports`) and is not unit-testable via the `NewForTest` seam, which bypasses
`tryConnect`.

**R05 — documentation.** ROADMAP now records the completed `extract_maths` → `main` merge/push and
the USB01 status (implemented, pending review and owner hardware acceptance; not accepted/closed).

## 11. R06/R07 discovery simplification (testing deferred to final validation)

**R06 — direct remembered-port attempt.** `Detect` now attempts the remembered port directly —
through the shared `tryCandidate` (claim → open → handshake) — **before** any serial enumeration,
and enumerates only when that direct attempt fails. The fallback scan skips the already-tried
preferred port, so a failed candidate is never probed twice. Logging distinguishes: `trying
remembered port X directly`, the failure reason (`owned by another device` / `open failed` /
`rejected by handshake`), `remembered port failed, enumerating`, `fallback discovery, candidates
[…]` (or `discovery start: no remembered port, candidates […]`), and the connection origin at the
model (`connected … via remembered port` / `via discovery`). DetectMu serialization, ownership,
handshake, timeout and cleanup are unchanged; the shared `tryCandidate` is the single probe path.

**R07 — macOS serial aliases.** Added `proto.CanonicalPort`, which maps a macOS/BSD dial-in alias
(`/dev/tty.X`) to its callout pair (`/dev/cu.X`) and returns non-macOS names unchanged. `CandidatePorts`
de-duplicates by canonical identity (so the `cu`/`tty` pair of one device is probed once, preferring
`cu`); `ClaimPort`/`ReleasePort` key ownership by canonical identity; `ports.Remembered` returns the
canonical name (a persisted `tty` alias resolves to its `cu` pair for both detection and the
connection-origin comparison). Distinct suffixes and Linux/Windows names are unaffected.

**R08 — startup policy unchanged.** No startup retries, delays, periodic discovery, background
reconnection, or device-specific workarounds were introduced. The direct-attempt and alias handling
may change behaviour, but no claim is made that they resolve delayed OS enumeration without hardware
evidence.

**Deferred regression cases (final ticket validation):**
1. Update `TestDetectLogsRememberedPortPaths` to the R06 messages.
2. Replace `TestDetectLogsRememberedPortNotInCandidates` with a direct-attempt-before-enumeration
   assertion (the "not in candidates" case no longer exists).
3. Add `CanonicalPort` unit tests (tty→cu; non-macOS no-op; distinct suffixes).
4. Add `CandidatePorts` de-duplication coverage (cu/tty pair collapses to cu).
5. Add ownership-canonicalisation coverage (`ClaimPort("tty.X")` and `ClaimPort("cu.X")` share one
   physical identity).
6. Add no-double-probe coverage (direct attempt + fallback skips the preferred port).
7. `preferredFirst`/`TestPreferredFirst` are no longer used by `Detect` and are candidates for
   removal, subject to owner approval.

## 12. Final validation and closure record

**Owner-reported validation.** The owner completed functional validation and reports the
implementation appears to work correctly. The independent static review accepts the essential
implementation (direct remembered-port probing, shared `tryCandidate`, persistent preferences, and
canonical serial-port ownership). Formal closure remains pending independent review of this delivery.

**Observed EAF startup incident (preserved).** During validation, re-plugging the EAF produced a
transient USB identity: at startup the EAF's normal port `/dev/cu.usbmodem4` was absent and a
different CDC device `/dev/cu.usbmodem5C4C1869141` was present, whose handshake timed out; ~36 s
later the EAF re-enumerated back to `/dev/cu.usbmodem4` (new `boot` id) and connected via the
remembered port. This is **observed behavior** — the device re-enumerates while its firmware boots.
The underlying OS-level cause (why a bootloader/partial enumeration precedes the settled callout, and
its exact duration) is **unconfirmed**. Per the standing policy, no startup retry, delay, polling or
automatic reconnection was introduced.

**Alias canonicalization correction (final).** `canonicalPort` (unexported) is now the pure
`/dev/tty.X → /dev/cu.X` identity used only for ownership (`ClaimPort`/`ReleasePort`).
`CandidatePorts` de-duplicates by physical identity but prefers the callout **only when it is
actually enumerated**, so a lone `/dev/tty.X` endpoint is kept rather than discarded as a nonexistent
`/dev/cu.X`. The remembered port is persisted and returned **as-is** (no canonicalization), so a
persisted dial-in alias opens that same endpoint. `preferredFirst` and its test were removed
(superseded by the direct attempt).

**Final validation (executed once).** `go build ./...`, `go vet ./...`, `go test ./...`,
`go test -race ./...` all pass; frontend `node --test` passes 41/41.

**UI01 (distinct scope).** The cumulative patch also includes UI01 device-disconnection confirmation
(frontend only). Its ROADMAP status is "implemented, owner validation pending"; it is not
owner-accepted.
