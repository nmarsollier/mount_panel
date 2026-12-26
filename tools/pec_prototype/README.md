# PEC01-CP4.1 — isolated offline reconstruction prototype

Supervised, operator-controlled, offline prototype for the gateway-owned PEC learning algorithm (see
`docs/analysis/PEC01_CP4_DESIGN.md`). **Isolated from production code** — no gateway integration, no
new Go dependencies, no persistence, no activation. It reads PHD2 logs directly and validates
disturbance reconstruction, mathematical fitting and phase recovery before anything is wired into the
gateway.

The script is provided for **owner execution**; the author does not run it.

## Dependencies

Python 3.8+, `numpy` (required), `scipy` (recommended: Lomb–Scargle period discovery on irregularly
sampled frames, and phase-only fitting). Without `scipy` the periodogram falls back to an FFT on a
linear interpolation and phase recovery is skipped (both reported).

```sh
python3 -m pip install numpy scipy
```

## Owner-executable commands

Run from `tools/pec_prototype/`.

### 1. List sessions (one-based numbering)

```sh
python3 pec_analyze.py \
  --guide-log ~/Dev/mount_firmware/docs/analysis/PHD2_GuideLog_2026-12-23_215436.txt \
  --list --out segments.md
```

Session indices are **one-based**. The two clean unguided Guiding Assistant spans are sessions **5**
(23:57:15–00:18:33, West) and **8** (00:29:42–01:25:55, East) — CP1 §8.7.

### 2. Synthetic self-check (two sessions with a known phase shift)

```sh
python3 pec_analyze.py --synthetic --out synthetic_report.md
```

### 3. Real GuideLog analysis (independent continuous intervals)

```sh
python3 pec_analyze.py \
  --guide-log ~/Dev/mount_firmware/docs/analysis/PHD2_GuideLog_2026-12-23_215436.txt \
  --segments 5,8 --mode unguided \
  --out guide_report.md
```

Key options:

- `--segments 5,8` — one-based session indices. Omit to use all sessions.
- `--mode unguided|guided|all` — include only unguided (GA) frames, only guided frames, or all.
- `--gap-s 3` — inter-frame gap (s) that splits a continuous interval (in addition to explicit DROP
  breaks, guiding-mode transitions, meridian flips, and session boundaries).
- `--min-period 120 --max-period 1800` — fundamental period search range (s).
- `--min-cycles 2` — a fundamental is considered only if the span covers at least this many cycles.
- `--sig-threshold 0.15` — normalized-periodogram significance threshold.
- `--n-harmonics 5` — integer harmonics of the fundamental to include (k = 1…N, up to the firmware's 8).
- `--val-minutes 10` — common untouched validation window (min).
- `--pixel-scale`, `--guide-rate`, `--dec`, `--east-sign` — overrides (defaults read from the log).

## What it computes

1. **Segments** the log into sessions; an explicit **DROP** (star loss), a settling frame, a
   guiding-mode transition, a meridian flip, or a session boundary breaks the **continuous
   observation intervals**, which are analysed **independently** (the cumulative correction is reset
   per interval, never accumulated across a boundary).
2. **Reconstructs**, per interval, with relative timestamps (numerical stability):
   - `e` (mechanical-axis arc-sec) = `RARawDistance × pixel_scale / cos(dec)` — the residual is a
     **sky** measurement.
   - `c` (mechanical-axis arc-sec) = `RADuration/1000 × guide_rate × direction` — the guide rate is
     **already a mechanical-axis rate**, so **no** `cos(dec)` division (see Units).
   - `C_before` = cumulative correction before each frame (causal one-frame delay);
     `D_cmd = -C_before`, `D_res = e - C_before`.
3. **Fits a joint harmonic family** — a shared fundamental `T0` discovered from the periodogram (never
   hardcoded) plus integer harmonics `T0, T0/2, …, T0/N`, jointly with an offset and a **separate**
   linear-in-time drift term. Periods/amplitudes are `MAX_HARMONICS ≤ 8`.
4. **Cross-session phase recovery** freezes the train model's periods, amplitudes and relative phases,
   then compares **independent per-harmonic phase fitting** against a **single shared time-shift**
   (fundamental phase only, harmonics following `k·φ0`), both evaluated on a **common untouched**
   validation window.

## Observation convention (consistent, including the synthetic loop)

```
e(t) = D(t) + C(t)      D(t) = e(t) - C(t)
```

A frame's residual precedes the correction it requests; the correction contributes to the next
frame's residual, never retroactively to the residual that caused it.

## Units (mechanical axis — one `cos(dec)`, on the residual only)

The GuideLog reports the **residual** in sky pixels (`RARawDistance`); it is converted to
mechanical-axis arc-sec **once** via `÷ cos(dec)`. The **guide rate** ("RA Guide Speed = 7.5 a-s/s") is
**already a mechanical-axis rate** — the gateway stores `GuideRateRA` in deg/s (axis) and
`guideDirectionCorrection` returns ±that axis rate — so the correction displacement is
`guide_rate × duration` **without** any `cos(dec)` division. During unguided (Guiding Assistant) spans
`C = 0`, so `D = e` directly.

## Direct PE vs command-only reconstruction

- **Unguided (GA) intervals** carry no executed guide corrections: `C = 0`, so `D = e` is the **direct
  unguided PE measurement** (the cleanest validation target). `-C` is identically zero and is not used.
- **Guided intervals** carry correction demand: `-C` (command-only) and `e - C` (residual-aware) are
  reconstruction-feasibility proxies, not direct disturbance measurements.

## Validation and insufficient evidence

- Discovery and fitting run **per interval** (no cross-interval pooling); the fundamental must exceed
  `--sig-threshold` and the span must cover `--min-cycles` of it; at most `MAX_HARMONICS = 8`.
- The uncorrected and corrected periodic residuals use **identical detrending** (the joint fit's
  offset + drift).
- Phase recovery is compared on a **common** untouched validation window, with a detrended baseline on
  that same window.
- A flat signal, an insufficient span, no significant fundamental, or an insufficient validation
  window is reported explicitly — no model is forced; excluded settling/DROP frames are counted and
  reported and are **not** treated as zero disturbance.

## Limitations

1. **Mechanical RA position is not in the GuideLog** — phase origin is the sidereal angle
   `0.004178°/s · t` (free origin absorbed into phase). A slew/flip mid-interval breaks the
   linear-angle assumption; use `--segments`/`--gap-s` to isolate such spans.
2. **Sign convention** — East = `--east-sign` (default +1); affects only phase by π.
3. **Correction displacement is PHD2's *requested* correction** (not an executed-motion record);
   pulse-execution uncertainty is reported as the count of effective-duration-bounded pulses.
4. **Command-only `-C` vs residual-aware `e - C`** quantify the command-only approximation error; they
   do not validate pulse execution.
5. **Guided `e ≈ 0` ≠ zero disturbance**; only an unguided (`C = 0`) span with `e ≈ 0` evidences zero.
