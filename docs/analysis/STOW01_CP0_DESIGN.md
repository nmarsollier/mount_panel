# STOW01 — Configurable Storage Position: CP0 design + CP1 implementation

**Status:** **Completed — owner-accepted and closed.** CP0 (design) approved → CP1 (implementation)
completed and independently reviewed → CP2 (physical validation and owner acceptance) completed.

**Authorization:** the owner approved the functional and architectural contract and authorized CP1
implementation. This is a gateway-only feature: no firmware or protocol change, no Alpaca contract
change.

---

## 1. Objective

Allow the operator to save a convenient mechanical storage position and later move the mount to it.
The position is established visually and needs no astronomical precision; it is a mechanical position,
not a celestial one. The feature belongs entirely to `mount_panel`.

## 2. Functional contract

### 2.1 SET STOW

- Located in Settings, next to SET HOME, within the existing "Set current position as" panel.
- Captures the current mechanical position of both axes directly from the firmware STATE response
  (`ra_deg`, `dec_deg`), stored exactly as reported — no microstep or celestial conversion.
- Persists the coordinates through the existing site/guide-rate configuration infrastructure.
- Overwrites the previous position without confirmation; does not initiate movement.
- Applies the SET HOME admission rule: confirmed rest, no active fault, not PARKED. There is no
  `position_uncertain` rejection (SET HOME has none).
- Does not modify HOME, PARK or SYNC.

### 2.2 GO TO STOW

- Located in the Actions panel.
- Reads the stored mechanical coordinates for the connected mount; defaults to (0,0) when none has
  been configured.
- Allowed from PARKED; issues UNPARK automatically when necessary.
- Terminates a maintained tracking session before the mechanical movement.
- Reuses the existing mechanical `SLEW_TO` command.
- Rejects active manual continuous motion, active finite positioning, active PulseGuide, ERROR and
  position uncertainty; preserves existing mechanical limits and motion admission rules.
- On arrival the mount is stationary, operational and without tracking; tracking is not resumed and
  the mount is not re-parked. The astronomical synchronization reference is preserved.

### 2.3 HOME independence

STOW is independent of HOME and PARK: SET HOME neither invalidates, clears nor modifies stored STOW
coordinates. STOW is a stored mechanical position, not a new operational state.

## 3. Persistence

- Reuses the existing `mount_panel/config.json` (see `internal/mount/config_file.go`), the same file
  used for latitude, longitude, elevation and guide rates.
- Stores STOW positions in a `map` keyed by the handshake `DeviceID` (profile id). Isolation is
  profile-level only: two mounts with the same `DeviceID` share one stored position within an
  installation. No physical-device registry or profile management is introduced.
- Uses the session-bound identity (`captureSession().caps.DeviceID`); a missing or empty identity is
  rejected. Coordinates and identity are captured from the same session.
- Uses nullable coordinates (`*float64`) so an explicit (0,0) is distinguishable from a missing or
  null field. Defaults to (0,0) only when the position was never configured — never silently when the
  persisted configuration is corrupt or unreadable.
- A `configLoadFailed` flag distinguishes a genuine configuration-load failure from a genuinely
  unconfigured position; only an explicit SET STOW clears it, so an unrelated site or guide-rate
  update never silently recovers an unavailable position. An invalid STOW entry is retained and
  rejected at access time rather than discarding an otherwise valid site and guide-rate.
- Preserves the existing `configMu`/`mu` lock ordering and the copy-on-write, persist-then-publish
  semantics: a failed persist never publishes the candidate map; updating one `DeviceID` preserves all
  other entries; updating site or guide rates preserves STOW entries.

## 4. Movement orchestration

GO TO STOW is one `opMu`-serialized composite:

1. Capture the session and mount identity.
2. Retrieve the stored position (or the (0,0) default).
3. Obtain a fresh STATE.
4. Reject inadmissible states.
5. If PARKED, issue UNPARK (invalidates STATE cache).
6. If maintained tracking is active, issue TRACKING_STOP (clears authorization, invalidates STATE).
7. Issue mechanical `SLEW_TO` with the stored coordinates (clears authorization, invalidates STATE).

The operation is non-transactional: an intermediate command that succeeds keeps its side effect even
when a later command fails. Firmware rejection is distinguished from communication failure, and a
physical state is never claimed that cannot be confirmed. No rollback, retry, cancellation mechanism
or new STOP semantics is introduced.

## 5. Implementation

| File | Change |
|---|---|
| `internal/mount/config_file.go` | `config.Stow` map + `StowAxisDeg` (nullable coordinates); `loadConfigFrom` retains STOW entries without failing the whole load on an invalid one; `currentConfig`/`updateConfig` publish STOW |
| `internal/mount/mount.go` | `stow` map + `configLoadFailed` field; `Init`/`NewForTest` seed it |
| `internal/mount/stow.go` | `SetStow` (capture, persist, clear `configLoadFailed`) and `GoToStow` (composite UNPARK/TRACKING_STOP/SLEW_TO) |
| `internal/ui/app.go` | `SetStow()` / `GoToStow()` Wails bindings |
| `frontend/src/index.html` | STOW next to HOME in Settings and Actions |
| `frontend/src/app.js` | `setStow()` / `goToStow()` handlers |
| `frontend/dist/index.html` | regenerated build output |

No firmware, protocol, Alpaca or database change.

## 6. Validation

Host-only validation executed (hardware-free): `go build ./...`, `go vet ./...`,
`go test ./...`, `go test -race ./...`, and `frontend/node --test` (69 tests) all pass. Physical
validation passed and is **owner-confirmed** (CP2).

## 7. Checkpoint status and next step

| Checkpoint | Status |
|---|---|
| CP0 — design | Approved (owner) |
| CP1 — implementation | Complete; R01 corrected and re-reviewed |
| CP2 — independent review, physical validation, owner acceptance | **Complete — owner accepted** |

### Independent review findings

- **R01 — Configuration failure recovery (resolved).** `updateConfig` originally cleared
  `configLoadFailed` after any successful write, so an unrelated site or guide-rate update could
  silently recover an unavailable STOW position (GO TO STOW would then default to (0,0)); and an
  invalid STOW entry failed the whole config load, discarding an otherwise valid site and guide-rate.
  **Resolution:** only an explicit SET STOW clears the flag; `loadConfigFrom` retains invalid STOW
  entries (site/guide-rate and valid entries survive) and `stowPositionLocked` rejects them at access
  time. Regression coverage added (`TestConfigLoadFailedNotRecoveredByUnrelatedUpdate`,
  `TestInvalidStowEntryPreservesSiteAndValidEntries`).

### Known limitations

- **R01.1 — Corrupted-configuration recovery granularity (known, non-blocking).** `configLoadFailed`
  is a global flag, not per-DeviceID. If a corrupted configuration is recovered by an explicit SET
  STOW for one device, positions previously stored for *other* DeviceIDs — which the corrupted file no
  longer contains — become genuinely unconfigured and default to (0,0); the same applies across a
  restart over a repaired-but-emptied file. This is accepted by the owner; no further recovery
  mechanism is introduced.

Owner acceptance and physical validation: **owner-confirmed** (physical validation passed).

**Next actionable step:** none — STOW01 is closed.

---

STOW01 is **owner-accepted and closed.**
