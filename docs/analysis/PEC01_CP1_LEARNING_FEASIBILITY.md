# PEC01-CP1 — Historical Learning Feasibility

**Status:** CP1 — investigation only. **No production code, firmware, protocol, database-schema or
normative-contract change is authorized.** SQL, builds, tests, Git and hardware operations are
**not** executed by the assistant; the read-only extraction commands below are provided for the
**owner** to execute.
**Initiative:** PEC01 (proposed identifier). CP0 (`mount_firmware/docs/analysis/PEC01_CP0_DESIGN.md`)
is approved as the preliminary architectural investigation; the coordinator-level firmware execution
direction is accepted provisionally, with final implementation decisions deferred until CP1 evidence
is available.
**Owner of this work:** `mount_panel` (learning/model/phase/confidence are gateway-owned).
**Date:** 2026-12-26.

---

## 1. Objective

Determine whether the existing `mount_panel` event history and PHD2 observations provide sufficient
evidence to: (a) construct a **repeatable** periodic-error compensation model, (b) recover its phase
**rapidly**, and (c) estimate its **potential effectiveness** as a partial predictive correction.

The deliverable records the **extraction methodology**, **input datasets**, the **analysis framework
and decision criteria**, and **recommendations for CP2**. Data-driven results (actual periods,
amplitudes, repeatability, phase-recovery times) are produced by owner-executed extraction and
recorded in the designated result sections; the assistant cannot execute SQL and therefore does not
fabricate evidence.

---

## 2. Input datasets

### 2.1 The audit database (primary correction source)

- **Location:** `internal/database/dbpath.go:10-16` → `os.UserConfigDir()/mount_panel/events.db`
  (macOS `~/Library/Application Support/mount_panel/events.db`; Linux `~/.config/mount_panel/events.db`).
- **Engine:** SQLite, WAL (`journal_mode=WAL`), `synchronous=NORMAL`, one writer connection. An
  external reader may open it concurrently (WAL) with a busy timeout.
- **Schema (verified, `internal/database/schema.go`):**

  - `events(id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, event_type TEXT NOT NULL, source TEXT NOT
    NULL, subject TEXT, correlation_id TEXT)` — `ts` is wall-clock Unix milliseconds; `id` is the
    enqueue-order rowid (reliable ordering; may differ slightly from `ts` under concurrency). Index:
    `idx_events_ts_type (ts, event_type)`.
  - `event_alpaca_command(event_id PK, method, path, query)` — PulseGuide direction/duration appear
    only inside `query` (form-encoded text).
  - `event_alpaca_response(event_id PK, status, error_number, error_message, client_transaction_id,
    server_transaction_id, value)`.
  - `event_mount_command(event_id PK, family, msg_id, ra_min, ra_max, dec_min, dec_max, ra_deg,
    dec_deg, ra_velocity_dps, dec_velocity_dps, max_expected_dps, axis, velocity_dps, duration_ms,
    ra_auth_id, dec_auth_id, policy)`. `msg_id` = the per-connection wire request id. A **PulseGuide**
    is `family='action'` with `axis` + `velocity_dps` + `duration_ms` populated (the only action
    command that populates those three).
  - `event_mount_response(event_id PK, family, msg_id, ok, error, boot_id, proto, device_type,
    device_id, name, firmware_version, capabilities_json, state, ra_deg, dec_deg, tracking_maintained,
    move_axis_ra_active, move_axis_dec_active, pulse_guide_ra_active, pulse_guide_dec_active, at_home,
    position_uncertain, power, operation_id, positioning_completed, termination_reason, config_rev,
    ra_velocity_dps, dec_velocity_dps, selected_policy, active_config, ra_limited_dps, dec_limited_dps,
    ra_exec_dps, dec_exec_dps, ra_min, ra_max, dec_min, dec_max)`. **`boot_id`/`device_id`/`name` are
    populated only on CAPS rows** (`family='capabilities'`); STATE rows leave them NULL.
  - `event_sensor_mount(event_id PK, status, power, ra, dec, lst, pier_side, time, is_home,
    settings_lat, settings_lon, settings_elevation, ra_axis_deg, dec_axis_deg, ra_speed, dec_speed,
    guiding, limits_ra_min, limits_ra_max, limits_dec_min, limits_dec_max)` — one row per Web-UI
    `Status()` poll (~1 Hz), only while the UI polls.

### 2.2 PHD2 GuideLogs (independent measurement source)

PHD2 writes GuideLogs (per-frame guiding error, correction, SNR, star-lost) and, during the Guiding
Assistant, unguided PE measurements. These are **not** in the audit DB; they are text files in PHD2's
log directory (owner-located). They are used **off-line only** — no new runtime integration.

---

## 3. Extraction methodology (corrected SQL)

### 3.1 Correcting the CP0 queries (cross-connection pairing)

The CP0 illustrative queries joined `mount.command` ↔ `mount.response` on `(family, msg_id)` alone.
That is **incorrect across connections**: `msg_id` restarts at 1 on every reconnect
(`internal/proto/csv.go:92-100`), so a command from connection *N* can falsely match a response from
connection *N+1* with the same `msg_id`.

The fix is **segment-scoped pairing**: every successful connection attempt issues exactly one CAPS
command (`tryConnect` → `c.Caps()`, `internal/mount/mount.go:304`). The CAPS commands therefore
partition all mount events into connection **segments**; within a segment `msg_id` is unique and
monotonic. A command is paired with its response only when both are in the **same segment** and the
response `id` is greater than the command `id`.

Each query below is self-contained and read-only. Run via `sqlite3` CLI in read-only mode with a
busy timeout:

```sh
sqlite3 -cmd ".timeout 5000" "file:$DB?mode=ro&immutable=1" < extract.sql
```

(`immutable=1` requires the DB be idle while reading; if the gateway is running, use `mode=ro` only
and rely on WAL. Replace `$DB` with the absolute path.)

### 3.2 S1 — Session/connection markers (profile + boot identity)

```sql
SELECT e.id AS caps_resp_id, e.ts AS connect_ts_ms,
       r.msg_id, r.device_id, r.name, r.boot_id, r.proto, r.firmware_version
FROM events e
JOIN event_mount_response r ON r.event_id = e.id
WHERE e.source = 'mount' AND r.family = 'capabilities'
ORDER BY e.id;
```

Each row is one connection attempt with the mount profile (`device_id`: `H300`/`bft`/`monturita`) and
the boot identity (`boot_id`). Gaps in `e.id` between rows delimit a connection's lifetime.

### 3.3 S2 — STATE telemetry stream, segment- and session-attributed

```sql
WITH cap_cmd AS (
  SELECT e.id FROM events e
  JOIN event_mount_command mc ON mc.event_id = e.id
  WHERE e.source = 'mount' AND mc.family = 'capabilities'
),
seg AS (
  SELECT e.id, (SELECT COUNT(*) FROM cap_cmd c WHERE c.id <= e.id) AS seg
  FROM events e WHERE e.source = 'mount'
)
SELECT e.id, e.ts, s.seg,
       (SELECT r.device_id FROM events ec
          JOIN event_mount_response r ON r.event_id = ec.id AND r.family='capabilities'
          JOIN seg s2 ON s2.id = ec.id
          WHERE ec.source='mount' AND s2.seg = s.seg ORDER BY ec.id LIMIT 1) AS device_id,
       (SELECT r.boot_id FROM events ec
          JOIN event_mount_response r ON r.event_id = ec.id AND r.family='capabilities'
          JOIN seg s2 ON s2.id = ec.id
          WHERE ec.source='mount' AND s2.seg = s.seg ORDER BY ec.id LIMIT 1) AS boot_id,
       r.state, r.ra_deg, r.dec_deg, r.tracking_maintained,
       r.move_axis_ra_active, r.move_axis_dec_active,
       r.pulse_guide_ra_active, r.pulse_guide_dec_active,
       r.at_home, r.position_uncertain, r.termination_reason, r.config_rev,
       r.ra_velocity_dps, r.dec_velocity_dps,
       r.ra_limited_dps, r.dec_limited_dps, r.ra_exec_dps, r.dec_exec_dps
FROM events e
JOIN seg s ON s.id = e.id
JOIN event_mount_response r ON r.event_id = e.id AND r.family = 'state'
WHERE e.ts BETWEEN :start_ms AND :end_ms
ORDER BY e.id;
```

This is the position/velocity/tracking-state backbone. `tracking_maintained` distinguishes maintained
tracking from a manual-only session; `ra_deg` is the executed mechanical RA (6 decimals);
`ra_velocity_dps` is the admitted commanded reference (includes the timed guide); `ra_limited_dps` /
`ra_exec_dps` are the limited target and instantaneous executed velocity.

### 3.4 S4 — Accepted PulseGuide requests with ACK + preceding mechanical state

```sql
WITH cap_cmd AS (
  SELECT e.id FROM events e
  JOIN event_mount_command mc ON mc.event_id = e.id
  WHERE e.source = 'mount' AND mc.family = 'capabilities'
),
seg AS (
  SELECT e.id, (SELECT COUNT(*) FROM cap_cmd c WHERE c.id <= e.id) AS seg
  FROM events e WHERE e.source = 'mount'
),
pulse AS (
  SELECT e.id, s.seg, e.ts, mc.msg_id, mc.axis, mc.velocity_dps, mc.duration_ms
  FROM events e
  JOIN seg s ON s.id = e.id
  JOIN event_mount_command mc ON mc.event_id = e.id
  WHERE e.source = 'mount' AND mc.family = 'action'
    AND mc.axis IS NOT NULL AND mc.duration_ms IS NOT NULL
    AND e.ts BETWEEN :start_ms AND :end_ms
),
prev_state AS (
  SELECT p.id,
         (SELECT er.id FROM events er
            JOIN event_mount_response r ON r.event_id = er.id AND r.family='state'
            JOIN seg sr ON sr.id = er.id
            WHERE er.source='mount' AND er.id < p.id AND sr.seg = p.seg
            ORDER BY er.id DESC LIMIT 1) AS state_id
  FROM pulse p
)
SELECT p.ts AS cmd_ts, p.seg, p.msg_id, p.axis, p.velocity_dps, p.duration_ms,
       (SELECT er.ts FROM events er
          JOIN event_mount_response r ON r.event_id = er.id AND r.family='action' AND r.msg_id = p.msg_id
          JOIN seg sr ON sr.id = er.id
          WHERE er.source='mount' AND er.id > p.id AND sr.seg = p.seg
          ORDER BY er.id LIMIT 1) AS ack_ts,
       (SELECT r.ok FROM events er
          JOIN event_mount_response r ON r.event_id = er.id AND r.family='action' AND r.msg_id = p.msg_id
          JOIN seg sr ON sr.id = er.id
          WHERE er.source='mount' AND er.id > p.id AND sr.seg = p.seg
          ORDER BY er.id LIMIT 1) AS ok,
       (SELECT r.error FROM events er
          JOIN event_mount_response r ON r.event_id = er.id AND r.family='action' AND r.msg_id = p.msg_id
          JOIN seg sr ON sr.id = er.id
          WHERE er.source='mount' AND er.id > p.id AND sr.seg = p.seg
          ORDER BY er.id LIMIT 1) AS error,
       ps.state_id, es.ts AS state_ts, r.ra_deg AS state_ra_deg, r.dec_deg AS state_dec_deg,
       r.tracking_maintained, r.pulse_guide_ra_active, r.pulse_guide_dec_active,
       r.ra_velocity_dps AS state_ra_velocity_dps
FROM pulse p
LEFT JOIN prev_state ps ON ps.id = p.id
LEFT JOIN events es ON es.id = ps.state_id
LEFT JOIN event_mount_response r ON r.event_id = ps.state_id
ORDER BY p.ts, p.id;
```

**Timestamps and duration uncertainty.** `cmd_ts` is the command enqueue timestamp (before the serial
write); `ack_ts` is the ACK receipt timestamp (the response); `ack_ts − cmd_ts` is the round-trip
latency, and a NULL `ack_ts`/`ok` means the response was never received (transport failure — the
pulse's execution is **unknown**, not confirmed). `state_ts` is the preceding STATE's timestamp and
`state_ra_deg` the executed mechanical RA at that time. `duration_ms` is the **requested** duration;
the **effective** duration must be bounded in the analysis script as
`min(duration_ms, next_pulse_ts − cmd_ts, tracking_end − cmd_ts)` to account for replacement (D19) and
interruption, and this uncertainty is carried into the displacement estimate (§4.2).

### 3.5 S5 — Requested Alpaca corrections (direction/duration cross-check)

```sql
SELECT e.ts, ac.path, ac.query
FROM events e
JOIN event_alpaca_command ac ON ac.event_id = e.id
WHERE ac.path LIKE '%pulseguide%'
  AND e.ts BETWEEN :start_ms AND :end_ms
ORDER BY e.ts, e.id;
```

Cross-checks the accepted pulse against the originally requested `Direction`/`Duration`.

### 3.6 S6 — Sensor telemetry (position + guiding cross-check, optional)

```sql
SELECT e.ts, sm.ra_axis_deg, sm.dec_axis_deg, sm.guiding, sm.status, sm.pier_side
FROM events e
JOIN event_sensor_mount sm ON sm.event_id = e.id
WHERE e.ts BETWEEN :start_ms AND :end_ms
ORDER BY e.ts, e.id;
```

---

## 4. Reconstruction of the signed correction-demand signal

Produced from S4 (+ S5) by an owner-run analysis script; the steps are fixed.

1. **Accept/reject.** Keep only `ok=1` pulses; mark `ok IS NULL` as *unknown execution* (excluded or
   down-weighted). Map `axis=0`→RA, `axis=1`→DEC; initial scope is RA-only.
2. **Effective duration (overlap/replacement).** The audit stores the *requested* `duration_ms`; the
   firmware replaces a prior correction on the same axis (D19), so the effective duration is
   `t_eff_i = min(duration_ms_i, t_{i+1,same axis} − t_i, t_tracking_end − t_i)`. Any pulse whose
   effective duration is materially shorter than requested is flagged as *replaced/interrupted*.
3. **Signed displacement.** `δ_i = velocity_dps_i · (t_eff_i / 1000)` [deg], signed by
   `velocity_dps_i`.
4. **Normalize by observation time.** The correction **rate** over a window `[t_a,t_b]` is
   `v̂ = Σ δ_i / (t_b − t_a)` [deg/s]. This is the correction-demand signal.
5. **Missing vs confirmed zero.** An interval with no accepted pulses is **missing evidence**, not a
   confirmed zero correction — PHD2 has a minimum-move/deadband. Confirm a zero only from GuideLog
   frames showing near-zero measured error with guiding active.
6. **Exclude unreliable intervals.** Drop (or mask) windows where S2 shows: `tracking_maintained=0`,
   a slew/finite-positioning state, `position_uncertain=1`, `move_axis_*_active=1` (manual
   movement/dithering), or a guide-rate change; and dithering if identifiable (regular
   MoveAxis/PulseGuide bursts from a dither, if distinguishable).

---

## 5. Candidate periodicity analysis

1. **Independent frequency discovery.** Fold the RA correction-demand signal onto mechanical RA
   phase `θ = ra_deg` (from the per-pulse `prev_state`). Compute a periodogram / Lomb–Scargle over a
   broad grid of **axis-degree periods** (e.g. 0.05°–360°), **not** restricted to the expected
   mechanical frequencies. Report all significant peaks with a significance criterion.
2. **Compare to candidates** (candidate frequencies only, not confirmed sources — CP0 R06):

   | Component | Axis-deg period | H300 (303:1) | BFT (500:1) |
   |---|---|---|---|
   | Motor revolution | `360 / R_total` | 1.188° | 0.72° |
   | Wave generator (1×) | `360 / R_harmonic` | 3.564° | 3.6° |
   | Wave generator (2nd harmonic) | `180 / R_harmonic` | 1.782° | 1.8° |

   Report which observed peaks match a candidate and which are unexplained (coupler, pulley,
   non-mechanical, seeing).
3. **Separate mean drift.** Fit and remove a linear trend from the *accumulated* correction over time
   (constant RA rate error / polar drift). The residual is the periodic component; the removed mean is
   the **mean tracking-rate correction**, kept conceptually separate from PEC (a zero-mean periodic
   model).
4. **Amplitude / phase / uncertainty.** For each significant period, least-squares fit
   `E_k(θ) = A_k sin(2πθ/P_k + ψ_k)`; report `A_k` (arcsec), `ψ_k`, and the 1-σ uncertainty from the
   residual RMS and the number of observed cycles.

---

## 6. Validation against PHD2 GuideLogs

1. **Locate and parse.** Parse the GuideLog version header and the per-frame columns (timestamps,
   RA/DEC error in pixels, SNR, star-lost; correction if present). Convert pixel error to arcsec via
   the logged pixel scale and orientation.
2. **Synchronize.** Align by wall-clock time (GuideLog timestamp vs `events.ts`) and by mechanical
   phase (mount RA position at that time from S2/S4). Prefer phase alignment for folding.
3. **Distinguish the three quantities:**
   - **Measured guiding residual** — the GuideLog per-frame error (what PHD2 measured).
   - **Accumulated correction displacement** — the gateway audit (`Σ δ_i`).
   - **Estimated uncorrected disturbance** — the reconstructed model.
   Check the identity `residual ≈ uncorrected disturbance − applied correction`; a systematic mismatch
   indicates a sign/unit/calibration error or an unmodeled component.
4. **Unguided Guiding Assistant intervals.** Where a GA run exists (PHD2 corrections disabled), treat
   the measured drift as **direct** PE evidence, independent of the correction proxy.
5. **Calibration / sign / unit consistency.** Record pixel scale, camera orientation, and the RA/DEC
   sign convention; map to the gateway's `guideDirectionCorrection` convention (`guide_direction.go`:
   East = negative RA velocity). Re-derive `ra_deg` sign consistently before folding.

---

## 7. Learning-speed evaluation

1. **Train/validate split.** Fit candidate models on a subset of cycles/sessions; evaluate on held-out
   cycles/sessions **not used for fitting**. Report in-fit and out-of-fit residual RMS.
2. **Phase-recovery accuracy vs duration.** For observation windows of **1, 2, 3, 5, 10 minutes**
   (where sufficient evidence exists), fit amplitude+phase on the window and report the phase error
   against the full-session estimate — a phase-recovery curve, not a single number.
3. **Partial-correction benefit.** For gains `g ∈ {0.25, 0.5, 0.75, 1.0}`, compute the residual RMS of
   `E(θ) − g·D̂(θ)` vs the uncorrected RMS (`g=0`), and report the fractional reduction. A measurable
   reduction at `g<1` supports partial predictive correction.
4. **Explicit insufficient-evidence outcomes.** Per component, if fewer than a stated minimum of
   independent cycles are observed, or the SNR is below a stated floor, or repeatability fails, record
   **insufficient evidence** rather than forcing a model.

---

## 8. Initial experimental evidence (PHD2 logs)

Two historical H300 logs were provided in `mount_firmware/docs/analysis/` and analyzed directly
(read-only; files unchanged):

- `PHD2_GuideLog_2026-12-23_215436.txt` (785 KB, 9227 lines) — **primary** measurement source.
- `PHD2_DebugLog_2026-12-23_215436.txt` (119 MB) — **supplementary** diagnostic source.

PHD2 version 2.6.14 [Windows], log version 2.5. **Mount = "NRM TELESCOPE (ASCOM)"** (the H300
profile). The frame header (GuideLog line 86) is
`Frame,Time,mount,dx,dy,RARawDistance,DECRawDistance,RAGuideDistance,DECGuideDistance,RADuration,
RADirection,DECDuration,DECDirection,XStep,YStep,StarMass,SNR,ErrorCode`.

### 8.1 Calibration and units

- **Pixel scale = 4.98 arc-sec/px**, focal length 120 mm, binning 1, pixel 2.9 µm, camera
  G3M662M, gain 10, exposure **1000 ms** (1 s). Guide-frame cadence ≈ 1.32 s.
- **RA/Dec guide speed = 7.5 arc-sec/s.**
- Two calibrations: Cal#1 21:58:56 (step 1400 ms, distance 25 px, "Assume orthogonal axes = no");
  Cal#2 23:55:04 ("Assume orthogonal axes = yes", **"Last Cal Issue = Rates"** — a calibration-quality
  warning that the effective guide rates changed).
- **Camera orientation:** West side `xAngle = -79.8°, yAngle = 10.2°`; East side (post-flip)
  `xAngle = 100.2°, yAngle = -169.8°`.
- **Unit note (verified):** the `RARawDistance`/`DECRawDistance` columns are in **pixels** (the
  projection of the `dx,dy` pixel error onto the RA/DEC axes), not arc-seconds — multiply by 4.98 to
  get arc-sec. This reconciles the log with the GA's own arc-sec numbers.

### 8.2 Session timeline and guided/unguided classification

| Session | Wall-clock | Pier side | Content | Usable for learning? |
|---|---|---|---|---|
| 1 | 22:01:15–22:14:13 | West | guided start; `MountGuidingEnabled=false` at ~22:01:25; **heavy star loss** from ~22:05 | **No** (star loss) |
| 2 | 22:14:16–~23:52 | West | `MountGuidingEnabled=false` at ~22:14; no GA result | **No** (interrupted, no GA) |
| 3–4 | 23:52:08–23:54:58 | West | brief guiding | No (too short) |
| 5 | 23:57:15–00:18:33 | **West** | **GA #1**: unguided 1161 s, 881 samples, 0 star-loss | **Yes — primary unguided (West)** |
| 6–7 | 00:18:33–00:24:48 | West | guided, ~4.6 min | Yes (guided cross-check) |
| 8 | 00:29:42–01:25:55 | **East** | **GA #2**: unguided 3354 s, 2549 samples, 0 star-loss | **Yes — primary unguided (East)** |
| 9 | 01:25:56–01:25:58 | East | teardown | No |

The pier flip is confirmed by the DebugLog: `Guiding starts on opposite side of pier: calibration
data side is West, current side is East` (00:29:42). The two GA intervals are the clean, unguided
**direct** PE measurements.

### 8.3 Tracking drift (mean-rate component, separate from PEC)

Linear detrend of the unguided RA/DEC distance (pixels → arc-sec via 4.98):

| Interval | RA drift | Dec drift | PA error (GA) |
|---|---|---|---|
| GA #1 (West, 19.3 min) | +1.39 ″/min (short-window artifact; GA reports +2.97) | +0.53 ″/min | 2.0 arc-min |
| GA #2 (East, 55.9 min) | +2.79 ″/min (GA reports +2.69) | +0.06 ″/min | 0.2 arc-min |

RA drift ≈ **+2.7–3.0 ″/min** is a persistent positive mean tracking-rate error (over a 1 h session
≈ 160–180 ″). The Dec drift and PA error dropped from GA#1 to GA#2 because the operator improved
polar alignment between the two runs. This **mean-rate drift is the component PEC must NOT absorb** —
it is a separate gateway tracking-rate concern (CP0 §5 / D29 separation).

### 8.4 Periodic components — reconciled with the joint harmonic fit

The first-pass unconstrained single-sinusoid periodogram located the candidate periods at
≈851.5 / 423.5 / 214.6 s, but over-attributed amplitude to each single-sinusoid fit because the
harmonics are not mutually orthogonal over a finite window. The independent review's **joint harmonic
fit** (forcing exact integer harmonics of one fundamental) is authoritative:

| Component | Period | Axis-deg period | Notes |
|---|---|---|---|
| fundamental (1× wave-generator) | ≈856–857 s | ≈3.58° | |
| 2nd harmonic (2× wave-generator) | ≈428 s | ≈1.79° | |
| 4th harmonic (4× wave-generator) | ≈214 s | ≈0.90° | |

**Combined modeled periodic error ≈ 63–64 ″ peak-to-peak** (the earlier "30–35 ″" under-counted by
summing single-sinusoid peak amplitudes instead of the fitted combined waveform). In-sample fit
residuals: detrended RA RMS reduces from **16.59 ″ → 3.58 ″ (West)** and **18.58 ″ → 5.24 ″ (East)**.
These are **in-sample fitting results, not demonstrated predictive compensation**. The harmonic
frequencies are consistent across both pier sides, but **relative phase and amplitude repeatability
must not be assumed**. The motor-revolution period (≈284 s) is not significant in this data.

**Interpretation of the PHD2 GA fields (reconciled — interpretation only, NOT source-verified):**

The exact semantics of PHD2's GA "RA Peak" field are **not source-verified** (its computation is not
established from the PHD2 source here). The following is an *interpretation*, consistent with the
observed numbers but not a verified claim:

- GA "RA Peak" (4.75–5.94 ″) appears to be a single dominant frequency-bin peak, which **under-reports**
  the combined multi-harmonic periodic amplitude relative to the joint fit.
- GA "RA Peak-Peak" (77–205 ″) is the full raw range **including** the ≈2.7–3.0 ″/min mean drift.
- The joint-fit **≈63–64 ″ periodic-only peak-to-peak** sits between the two: larger than the
  single-bin "Peak", smaller than the drift-inflated "Peak-Peak".

Until the GA field semantics are verified against the PHD2 source (or a documented reference), the
authoritative periodic amplitude is the independent joint harmonic fit, not the GA summary fields.

### 8.5 Guiding interruptions and measurement quality

- **GA intervals are clean:** 0 star-lost (`DROP`) frames in either GA interval; SNR ≈ 779–840 (very
  high); single star (MultiStar disabled during GA).
- **Sessions 1–2 were heavily interrupted** by star loss (`Star lost — mass changed / low mass / low
  SNR / low HFD`) from ≈22:05 — these intervals are **excluded** from learning.
- The high-pass noise floor (GA "HPF-RMS") is 0.81–0.85 ″, i.e. the periodic signal (≈63–64 ″ p-p) is
  ~40–70× the seeing noise — a very favorable SNR for model fitting.

### 8.6 Phase-recovery time (retrospective in-sample estimate)

The following is a **retrospective in-sample** estimate: the dominant ≈214 s component is fit on
sliding windows *within the same session* and compared to that session's full fit (amplitude also
re-fit, so these are upper bounds on phase error):

| Window | Median phase error | Median amplitude error |
|---|---|---|
| 60 s | 32.3° | 12.7 ″ |
| 120 s | 15.6° | 8.3 ″ |
| 180 s | 13.7° | 6.1 ″ |
| 300 s | 13.7° | 3.9 ″ |
| 600 s | 10.6° | 2.6 ″ |

A phase error of ~15° at gain 1 leaves an RMS residual ≈ `A·δ/√2 ≈ 17·0.26/1.41 ≈ 3.2 ″` vs the
uncorrected ≈ 12 ″ RMS, **once period and amplitude are fixed from history**. Longer components
(≈857 s ≈ 14 min) need proportionally more time to phase-lock.

**This is not a predictive claim.** It measures how quickly a *known* period/amplitude locks phase
against fresh observations in the same session. Independent predictive validation — fit on one
session, apply to a held-out session — is the CP2 gate and requires additional nights; it is not
demonstrated by this single-session data.

### 8.7 Usable intervals — conclusion

- **Primary usable:** GA #1 (West, 19.3 min) and GA #2 (East, 55.9 min) — unguided, clean, direct RA
  measurement. These are sufficient to construct a candidate RA periodic model and to demonstrate
  that a large, repeatable, wave-generator-locked periodic error exists.
- **Secondary usable:** the guided intervals (sessions 5/6/7 and the guided portions of 8) carry both
  the measured error (`RARawDistance`) and the issued corrections (`RADuration`/`RADirection`), so
  they can validate the correction-demand → disturbance reconstruction (§4) against ground truth.
- **Excluded:** sessions 1–4 and 9 (star loss, interruption, or too short).

**CP1 objective answer:** the existing PHD2 observations **are sufficient** to construct a candidate
periodic model (≈856–857 s fundamental + 428/214 s harmonics, ≈63–64 ″ p-p combined) and to estimate
its effectiveness. Cross-session/cross-night **repeatability is not yet established** (single mount,
one night) — this remains a prerequisite for *trusting and automatically activating* a learned model,
but **not** a prerequisite for designing the firmware execution mechanism (CP2).

---

## 9. Limitations

- **Audit log (correction proxy).** The audit DB reconstructs PHD2's *correction series*, not the
  measured error (CP0 R05); pulse effective duration is estimated (§4.2); wall-clock-only timestamps;
  no autonomous telemetry cadence; the DB is disposable/lossy and never the durable store for the
  model.
- **GuideLog (direct measurement) — units and calibration.** `RARawDistance`/`DECRawDistance` are in
  **pixels** (scale 4.98 ″/px); Cal#2 carries a "Rates" calibration warning; the camera orientation
  differs per pier side (xAngle −79.8° West vs +100.2° East). Any phase-domain fold must therefore use
  the mechanical RA from the audit DB (owner SQL, §3) as the phase reference, not the log's wall-clock
  alone.
- **Single mount, single night.** Evidence is one H300 on 2026-12-23 across two pier sides. Amplitude
  and phase are not yet shown to repeat across nights, and the pier-side/load differences (GA#1 vs
  GA#2) are observed but not separable from a single session.
- **GA summary vs independent fit.** PHD2's own "RA Peak" (4.75–5.94 ″) under-reports the periodic
  amplitude relative to the independent detrended periodogram (≈15–17 ″ peak per harmonic); the
  periodogram is the authoritative amplitude for the model.
- **Mean-drift separation.** The +2.7–3.0 ″/min RA drift is a real mean-rate component that must be
  kept out of the (zero-mean) PEC model; its source (rate error vs differential refraction vs flexure)
  is not identified by this data.

---

## 10. Recommendations for CP2

- **Component set is now evidence-backed.** Use the observed wave-generator harmonic series
  (fundamental ≈856–857 s, harmonics ≈428 s and ≈214 s; i.e. ≈3.58°/1.79°/0.90° of axis angle), not
  the motor period (≈284 s), which is insignificant in this data. This validates CP0 R06's candidate
  decomposition and the axis-degree period representation.
- **Model amplitude scale.** The combined periodic component is ≈63–64 ″ peak-to-peak — far larger
  than CP0's assumption. The firmware offset model and the protocol amplitude representation must
  accommodate this scale (in angular units, never canonical steps).
- **Keep the mean rate separate.** The +2.7–3.0 ″/min RA drift is a distinct mean tracking-rate
  correction; CP2 must keep the PEC model zero-mean.
- **Observability.** Decide the minimum observability for the applied PEC contribution, informed by how
  well `ra_limited`/`ra_exec` track the correction in the (audit-DB) data — still pending the owner's
  §3 SQL extraction.
- **Repeatability gates trust, not design.** Cross-session repeatability is a prerequisite for
  *trusting and automatically activating* a learned model, but **not** for designing the firmware
  execution mechanism — CP2 proceeds in parallel; additional sessions remain required before
  automatic activation is authorized.

**Decisions deferred to CP2 (unchanged, not resolved by CP1):**

1. Causal delivery of interval-averaged corrections under variable coordinator timing.
2. Actual withdrawal of the active offset during ineligible states.
3. Sufficient observability of the applied PEC contribution.
4. Protocol and telemetry design.
5. Numerical activation thresholds, gain and adaptation rates.

---

## 11. Authorization status

- **Authorized now:** this investigation methodology and its read-only extraction commands, for
  **owner** execution; and read-only analysis of the provided PHD2 GuideLog/DebugLog (§8, files left
  unchanged).
- **Not authorized:** production code, firmware, protocol, database-schema or normative-contract
  changes; SQL/build/test/Git/hardware execution by the assistant.
- **Next action:** owner executes the §3 SQL extraction to correlate the correction-demand series with
  mechanical RA (the remaining evidence source), gathers additional sessions to establish
  cross-night repeatability (§10), and returns the results for independent review. No CP2 work begins
  before that review.
