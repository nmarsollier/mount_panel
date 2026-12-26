#!/usr/bin/env python3
"""
PEC01-CP4.1 — isolated offline PEC reconstruction and periodic-model prototype.

Supervised, operator-controlled, offline. Segments a PHD2 GuideLog into independent
sessions and further into **continuous observation intervals** (a session change, a
guiding-mode transition, a meridian flip, an explicit DROP/star-loss event, or a settling
gap breaks the interval). Each interval is reconstructed and fitted independently.

Model: a **joint harmonic family** with a shared fundamental period discovered from the
observations (never hardcoded) and integer harmonics:
    y(t) = offset + drift·t + Σ_k A_k sin(2π k t / T0 + ψ_k)
The mean-rate drift is kept separate from the periodic correction.

Phase recovery: freeze learned periods, amplitudes and relative phases, and compare
(a) an independent per-harmonic phase fit against (b) a single shared time-shift (the
fundamental phase only, harmonics following k·φ0), both evaluated on a common untouched
validation window.

Observation convention (CP4 §2), consistent everywhere including the synthetic loop:
    e(t) = D(t) + C(t)        D(t) = e(t) - C(t)

Units: the GuideLog reports the residual in **sky** pixels (× pixel_scale / cos(dec) →
mechanical-axis arc-sec), but the RA guide speed ("7.5 a-s/s") is **already a mechanical
axis rate** (deg/s in the gateway, displayed in arc-sec/s) — so the correction displacement
is `guide_rate × duration` **without** a cos(dec) division. cos(dec) is applied once, to the
residual only. During unguided (Guiding Assistant) spans C = 0, so D = e directly.

Design-only, isolated from production code. The author does not execute this script; the
owner runs it. Dependencies: Python 3.8+, numpy; scipy optional (Lomb-Scargle + phase fit).
"""

import argparse
import csv
import io
import math
import os
import re
import sys
from dataclasses import dataclass, field
from datetime import datetime

import numpy as np

try:
    from scipy.signal import lombscargle
    from scipy.optimize import least_squares
    HAVE_SCIPY = True
except Exception:  # pragma: no cover
    HAVE_SCIPY = False

SIDEREAL_RATE_DEG_S = 360.0 / 86164.0905   # mechanical RA axis rate (deg/s), sidereal
MAX_HARMONICS = 8                           # firmware PEC component capacity (CP2)
DEFAULT_PIXEL_SCALE = 4.98                  # arc-sec/px (sky)
DEFAULT_GUIDE_RATE = 7.5                    # PHD2 RA guide speed, mechanical axis arc-sec/s
DEFAULT_DEC_DEG = -5.0
DEFAULT_GAP_S = 3.0                         # inter-frame gap (s) that splits an interval


@dataclass
class Frame:
    t: float
    ra_raw_px: float
    ra_duration_ms: float
    ra_dir: str
    snr: float
    error_code: int
    guiding_enabled: bool
    settling: bool
    is_drop: bool = False


@dataclass
class Segment:
    idx: int
    begins: str
    t0: float
    dec_deg: float
    pier_side: str
    frames: list = field(default_factory=list)
    n_drops: int = 0
    n_settling: int = 0

    def n_guided(self):
        return sum(1 for f in self.frames if f.guiding_enabled and not f.is_drop)

    def n_unguided(self):
        return sum(1 for f in self.frames if not f.guiding_enabled and not f.is_drop)


def parse_guide_log(text):
    header = {"pixel_scale": None, "guide_rate": None}
    segments = []
    cur = None
    frame_header_seen = False
    fieldnames = None
    in_settling = False
    guiding_enabled = True

    for line in text.splitlines():
        s = line.strip()
        if not s:
            continue
        m = re.search(r"Pixel scale = ([\d.]+) arc-sec/px", s)
        if m:
            header["pixel_scale"] = float(m.group(1))
        m = re.search(r"RA Guide Speed = ([\d.]+) a-s/s", s)
        if m:
            header["guide_rate"] = float(m.group(1))

        if s.startswith("Guiding Begins at "):
            ts = s[len("Guiding Begins at "):]
            try:
                t0 = datetime.strptime(ts, "%Y-%m-%d %H:%M:%S").timestamp()
            except ValueError:
                t0 = float(len(segments)) * 1e6
            cur = Segment(idx=len(segments), begins=ts, t0=t0, dec_deg=DEFAULT_DEC_DEG,
                          pier_side="Unknown")
            segments.append(cur)
            frame_header_seen = False
            fieldnames = None
            in_settling = False
            guiding_enabled = True
            continue

        if s.startswith("Guiding Ends at "):
            cur = None
            frame_header_seen = False
            fieldnames = None
            continue

        if cur is not None:
            m = re.search(r"RA = [\d.]+ hr, Dec = ([\-\d.]+) deg, .*Pier side = (\w+)", s)
            if m:
                cur.dec_deg = float(m.group(1))
                cur.pier_side = m.group(2)
            if "MountGuidingEnabled = false" in s:
                guiding_enabled = False
            if "MountGuidingEnabled = true" in s:
                guiding_enabled = True
            if "SETTLING STATE CHANGE, Settling started" in s:
                in_settling = True
                cur.n_settling += 1
            if "SETTLING STATE CHANGE, Settling complete" in s:
                in_settling = False

        if s.startswith("Frame,Time,"):
            frame_header_seen = True
            fieldnames = next(csv.reader(io.StringIO(s)))
            continue

        if not frame_header_seen or cur is None or not s[0].isdigit():
            continue

        row = next(csv.reader(io.StringIO(s)))
        mount = (row[2] if len(row) > 2 else "").strip()
        if mount == "DROP":
            cur.n_drops += 1
            # An explicit DROP is a discontinuity: record it as a sentinel so the
            # interval builder breaks on it even if the time gap is small.
            try:
                cur.frames.append(Frame(t=float(row[1]), ra_raw_px=0.0, ra_duration_ms=0.0,
                                        ra_dir="", snr=float("nan"), error_code=0,
                                        guiding_enabled=guiding_enabled,
                                        settling=in_settling, is_drop=True))
            except (ValueError, IndexError):
                pass
            continue
        if mount != "Mount" or len(row) < len(fieldnames):
            continue
        rec = dict(zip(fieldnames, row))
        try:
            f = Frame(
                t=float(rec["Time"]),
                ra_raw_px=float(rec["RARawDistance"]),
                ra_duration_ms=_int_or_zero(rec["RADuration"]),
                ra_dir=rec["RADirection"].strip().upper(),
                snr=_float_or_nan(rec.get("SNR", "")),
                error_code=_int_or_zero(rec.get("ErrorCode", "")),
                guiding_enabled=guiding_enabled,
                settling=in_settling,
            )
        except (KeyError, ValueError):
            continue
        cur.frames.append(f)

    return header, [seg for seg in segments if seg.frames]


def _int_or_zero(v):
    s = (v or "").strip()
    return int(float(s)) if s else 0


def _float_or_nan(v):
    s = (v or "").strip()
    return float(s) if s else float("nan")


# ─────────────────────────────────────────────────────────────────────────────
# Continuous intervals
# ─────────────────────────────────────────────────────────────────────────────

def build_intervals(sel, pixel_scale, guide_rate, east_sign, gap_s):
    intervals = []
    cur = []
    n_settling = 0
    n_drops = 0

    def flush():
        nonlocal cur
        if cur:
            intervals.append(_make_interval(cur, pixel_scale, guide_rate, east_sign))
            cur = []

    for s, f in sel:
        if f.is_drop:
            n_drops += 1
            flush()
            continue
        if f.settling:
            n_settling += 1
            flush()
            continue
        if cur:
            s0, f0 = cur[-1]
            gap = (s.t0 + f.t) - (s0.t0 + f0.t)
            if (s is not s0 or f.guiding_enabled != f0.guiding_enabled
                    or s.pier_side != s0.pier_side or gap > gap_s):
                flush()
        cur.append((s, f))
    flush()
    return intervals, n_settling, n_drops


def _make_interval(cur, pixel_scale, guide_rate, east_sign):
    s0, f0 = cur[0]
    t0_abs = s0.t0 + f0.t
    n = len(cur)
    t = np.empty(n); e = np.empty(n); c = np.empty(n)
    bounded = 0
    for i, (s, f) in enumerate(cur):
        cos_dec = math.cos(math.radians(s.dec_deg))
        t[i] = (s.t0 + f.t) - t0_abs
        e[i] = f.ra_raw_px * pixel_scale / cos_dec          # sky residual → axis arc-sec
        dur = f.ra_duration_ms
        if dur > 0 and i + 1 < n:
            gap_ms = (cur[i + 1][1].t - f.t) * 1000.0
            if dur > gap_ms:
                dur = gap_ms; bounded += 1
        sign = east_sign if f.ra_dir == "E" else (-east_sign if f.ra_dir == "W" else 0.0)
        # guide_rate is already a mechanical-axis rate: NO cos(dec) division here.
        c[i] = (dur / 1000.0) * guide_rate * sign if f.guiding_enabled else 0.0
    C_before = np.empty(n); C_before[0] = 0.0; C_before[1:] = np.cumsum(c)[:-1]
    return {"t": t, "e": e, "c": c, "C_before": C_before,
            "D_cmd": -C_before, "D_res": e - C_before,
            "t0_abs": t0_abs, "n": n, "bounded": bounded,
            "dec": s0.dec_deg, "pier": s0.pier_side,
            "unguided": not f0.guiding_enabled}


# ─────────────────────────────────────────────────────────────────────────────
# Joint harmonic-family model
# ─────────────────────────────────────────────────────────────────────────────

def discover_fundamental(t, y, min_s, max_s, min_cycles, sig_threshold):
    """Return the fundamental period T0 (seconds): the longest significant periodogram
    peak that the span covers for at least min_cycles. None if none is significant.
    The signal is linearly detrended first (mean drift is not a periodic component)."""
    span_s = float(t[-1] - t[0])
    y = y - np.polyval(np.polyfit(t, y, 1), t)
    if np.std(y) < 1e-12 or span_s < 60.0:
        return None
    if HAVE_SCIPY:
        periods = np.geomspace(min_s, max_s, 4000)
        power = lombscargle(t, y, 2.0 * math.pi / periods, normalize=True)
    else:
        tt = np.linspace(t.min(), t.max(), max(2048, len(t)))
        yy = np.interp(tt, t, y) - np.mean(y)
        freqs = np.fft.rfftfreq(len(tt), d=tt[1] - tt[0])[1:]
        power = np.abs(np.fft.rfft(yy))[1:]
        periods = 1.0 / freqs
        keep = (periods >= min_s) & (periods <= max_s) & np.isfinite(periods)
        periods, power = periods[keep], power[keep]
        if power.max() > 0:
            power = power / power.max()
    peaks = [periods[i] for i in range(1, len(power) - 1)
             if power[i] >= power[i - 1] and power[i] >= power[i + 1]
             and power[i] >= sig_threshold]
    peaks = [p for p in peaks if span_s >= min_cycles * p]
    return max(peaks) if peaks else None


def refine_fundamental(t, y, T0, n_harmonics, min_cycles=None, frac=0.05, n_pts=40):
    """Refine the discovered fundamental via a local joint-harmonic-fit search on the
    given (training) data only. Candidates violating the min_cycles span constraint are
    skipped (enforced after refinement)."""
    span = float(t[-1] - t[0])
    best = None
    for dT in np.linspace(-frac * T0, frac * T0, n_pts):
        cand = T0 + dT
        if min_cycles is not None and span < min_cycles * cand:
            continue
        f = harmonic_fit(t, y, cand, n_harmonics)
        if best is None or f["rms"] < best["rms"]:
            best = {"T0": cand, "rms": f["rms"]}
    return best["T0"] if best is not None else T0


def harmonic_design(t, T0, n_harmonics):
    cols = [np.ones_like(t), t]
    for k in range(1, n_harmonics + 1):
        w = 2.0 * math.pi * k / T0
        cols.append(np.sin(w * t))
        cols.append(np.cos(w * t))
    return np.column_stack(cols)


def harmonic_fit(t, y, T0, n_harmonics):
    A = harmonic_design(t, T0, n_harmonics)
    coef, *_ = np.linalg.lstsq(A, y, rcond=None)
    offset, drift = coef[0], coef[1]
    comps = []
    for k in range(1, n_harmonics + 1):
        s = coef[2 + 2 * (k - 1)]; cc = coef[3 + 2 * (k - 1)]
        amp = math.hypot(s, cc); phase = math.atan2(cc, s)
        comps.append({"k": k, "period_s": T0 / k, "amplitude": amp, "phase": phase})
    rel_phases = [c["phase"] - c["k"] * comps[0]["phase"] for c in comps]
    pred = A @ coef
    return {"T0": T0, "offset": offset, "drift": drift, "components": comps,
            "rel_phases": rel_phases, "coef": coef, "predicted": pred,
            "residual": y - pred,
            "rms_uncorrected": residual_rms(y - (offset + drift * t)),
            "rms": residual_rms(y - pred)}


def harmonic_model(t, offset, drift, T0, amps, phases):
    out = np.full_like(t, offset) + drift * t
    for k, A, ph in zip(range(1, len(amps) + 1), amps, phases):
        out += A * np.sin(2.0 * math.pi * k * t / T0 + ph)
    return out


def residual_rms(y):
    return float(np.sqrt(np.mean(np.square(y))))


# ─────────────────────────────────────────────────────────────────────────────
# Phase recovery: independent vs shared time-shift
# ─────────────────────────────────────────────────────────────────────────────

def phase_fit_independent(t, y, T0, amps, x0_phases):
    if not HAVE_SCIPY:
        raise RuntimeError("requires scipy")

    def resid(theta):
        off, dr = theta[0], theta[1]
        return harmonic_model(t, off, dr, T0, amps, theta[2:]) - y

    x0 = np.concatenate([[0.0, 0.0], x0_phases])
    sol = least_squares(resid, x0)
    return sol.x[0], sol.x[1], list(sol.x[2:])


def phase_fit_shared(t, y, T0, amps, rel_phases, n_grid=720):
    """Shared time-shift: harmonics follow k·φ0 + δ_k (δ_k frozen). A global search over
    one complete fundamental cycle (offset+drift as nuisance per candidate), then local
    refinement of the best candidate."""
    if not HAVE_SCIPY:
        raise RuntimeError("requires scipy")
    Amat = np.column_stack([np.ones_like(t), t])
    best = None
    for phi0 in np.linspace(0.0, 2.0 * math.pi, n_grid, endpoint=False):
        s = np.zeros_like(t)
        for k, A, d in zip(range(1, len(amps) + 1), amps, rel_phases):
            s += A * np.sin(2.0 * math.pi * k * t / T0 + k * phi0 + d)
        coef, *_ = np.linalg.lstsq(Amat, y - s, rcond=None)
        rms = residual_rms((y - s) - Amat @ coef)
        if best is None or rms < best["rms"]:
            best = {"phi0": phi0, "offset": coef[0], "drift": coef[1], "rms": rms}

    def resid(theta):
        off, dr, phi0 = theta[0], theta[1], theta[2]
        phases = [k * phi0 + d for k, d in zip(range(1, len(amps) + 1), rel_phases)]
        return harmonic_model(t, off, dr, T0, amps, phases) - y

    sol = least_squares(resid, [best["offset"], best["drift"], best["phi0"]])
    return sol.x[0], sol.x[1], sol.x[2]


def phase_recovery_compare(prefix, common_window, fit):
    """Fit phase on the prefix; evaluate the periodic prediction on the validation window.
    Detrend y and y − predicted_periodic independently with the SAME linear operator
    (offset + linear drift) over the validation window; report the periodic RMS. Never
    fits phase, period or amplitude on validation data."""
    tp, yp = prefix
    tw, yw = common_window
    T0 = fit["T0"]
    amps = [c["amplitude"] for c in fit["components"]]
    rel = fit["rel_phases"]
    out = {}
    V = np.column_stack([np.ones_like(tw), tw])

    def detrend(sig):
        # Independent linear projection (offset + drift), fit to this signal, not reused.
        coef, *_ = np.linalg.lstsq(V, sig, rcond=None)
        return residual_rms(sig - (coef[0] + coef[1] * tw))

    def periodic_pred(phases):
        s = np.zeros_like(tw)
        for k, A, ph in zip(range(1, len(amps) + 1), amps, phases):
            s += A * np.sin(2.0 * math.pi * k * tw / T0 + ph)
        return s

    out["uncorrected_periodic_rms"] = detrend(yw)
    try:
        off, dr, phases = phase_fit_independent(tp, yp, T0, amps,
                                                [c["phase"] for c in fit["components"]])
        out["independent_periodic_rms"] = detrend(yw - periodic_pred(phases))
    except RuntimeError:
        out["independent_periodic_rms"] = None
    try:
        off, dr, phi0 = phase_fit_shared(tp, yp, T0, amps, rel)
        phases = [k * phi0 + d for k, d in zip(range(1, len(amps) + 1), rel)]
        out["shared_periodic_rms"] = detrend(yw - periodic_pred(phases))
        out["shared_phi0"] = phi0
    except RuntimeError:
        out["shared_periodic_rms"] = None
        out["shared_phi0"] = None
    return out


# ─────────────────────────────────────────────────────────────────────────────
# Synthetic (two sessions with a known phase shift)
# ─────────────────────────────────────────────────────────────────────────────

def make_synthetic_session(n, dt, T0, amps, phases, drift_per_s, duty, deadband,
                           aggress, noise, seed):
    rng = np.random.default_rng(seed)
    t = np.arange(n) * dt
    D_true = np.full(n, drift_per_s * t)
    for k, A, ph in zip(range(1, len(amps) + 1), amps, phases):
        D_true += A * np.sin(2.0 * math.pi * k * t / T0 + ph)
    C_before = np.zeros(n); c = np.zeros(n); e = np.zeros(n)
    gate = max(1, int(1.0 / duty))
    for i in range(n):
        e_raw = D_true[i] + C_before[i]
        c_i = -e_raw * aggress if (abs(e_raw) > deadband and (i % gate == 0)) else 0.0
        c[i] = c_i
        if i + 1 < n:
            C_before[i + 1] = C_before[i] + c_i
        e[i] = D_true[i] + C_before[i] + rng.normal(0.0, noise)
    return t, e, c, C_before, -C_before, e - C_before, D_true


def make_synthetic(n=6000, dt=1.32, T0=856.0, amps=(16.0, 8.0, 0.0, 4.0, 0.0),
                   phases=(0.3, 0.9, 0.0, 1.6, 0.0), phase_shift=0.8):
    """Two synthetic sessions sharing T0/amplitudes, with a known fundamental phase
    shift between them (session 2 = session 1 shifted by phase_shift in φ0)."""
    s1 = make_synthetic_session(n, dt, T0, amps, phases, 0.02, 0.15, 0.5, 0.9, 0.6, seed=1)
    phases2 = [ph + k * phase_shift for k, ph in zip(range(1, len(phases) + 1), phases)]
    s2 = make_synthetic_session(n, dt, T0, amps, phases2, 0.02, 0.15, 0.5, 0.9, 0.6, seed=2)
    return s1, s2


# ─────────────────────────────────────────────────────────────────────────────
# Report
# ─────────────────────────────────────────────────────────────────────────────

def fmt_ts(epoch):
    return datetime.fromtimestamp(epoch).strftime("%H:%M:%S")


def render_harmonic_fit(title, fit):
    out = [f"### {title}", ""]
    if fit is None:
        out.append("**Insufficient evidence:** no significant fundamental period.")
        out.append("")
        return out
    out.append(f"- fundamental T0 = {fit['T0']:.1f} s ({fit['T0'] * SIDEREAL_RATE_DEG_S:.4f} axis °).")
    out.append("| k | period (s) | amplitude (axis ″) | phase (rad) | rel phase (rad) |")
    out.append("|---|---|---|---|---|")
    for c, rel in zip(fit["components"], fit["rel_phases"]):
        out.append(f"| {c['k']} | {c['period_s']:.1f} | {c['amplitude']:.2f} | "
                   f"{c['phase']:.3f} | {rel:.3f} |")
    out.append("")
    out.append(f"- offset = {fit['offset']:.3f} ″; drift = {fit['drift'] * 60:.3f} ″/min (separate).")
    out.append(f"- residual RMS (identical detrending): uncorrected periodic = "
               f"{fit['rms_uncorrected']:.2f} ″; post-fit = {fit['rms']:.2f} ″ "
               f"({100 * (1 - fit['rms'] / fit['rms_uncorrected']):.1f}% reduction).")
    out.append("")
    return out


def main(argv):
    ap = argparse.ArgumentParser(description="PEC01-CP4.1 offline reconstruction prototype")
    ap.add_argument("--guide-log")
    ap.add_argument("--synthetic", action="store_true")
    ap.add_argument("--out", default="pec_report.md")
    ap.add_argument("--segments", help="one-based session indices (comma-separated)")
    ap.add_argument("--list", action="store_true")
    ap.add_argument("--mode", choices=["all", "guided", "unguided"], default="all")
    ap.add_argument("--min-period", type=float, default=120.0)
    ap.add_argument("--max-period", type=float, default=1800.0)
    ap.add_argument("--min-cycles", type=float, default=2.0)
    ap.add_argument("--sig-threshold", type=float, default=0.15)
    ap.add_argument("--n-harmonics", type=int, default=5,
                    help="integer harmonics to include (k = 1..N, capped at 8)")
    ap.add_argument("--val-minutes", type=float, default=10.0,
                    help="common untouched validation window (min)")
    ap.add_argument("--gap-s", type=float, default=DEFAULT_GAP_S)
    ap.add_argument("--pixel-scale", type=float, default=DEFAULT_PIXEL_SCALE)
    ap.add_argument("--guide-rate", type=float, default=DEFAULT_GUIDE_RATE)
    ap.add_argument("--dec", type=float, default=DEFAULT_DEC_DEG)
    ap.add_argument("--east-sign", type=float, default=1.0)
    args = ap.parse_args(argv)
    args.n_harmonics = min(args.n_harmonics, MAX_HARMONICS)

    out = ["# PEC01-CP4.1 — offline reconstruction report", "",
           f"scipy: {'available' if HAVE_SCIPY else 'NOT available (FFT fallback; phase recovery skipped)'}",
           f"Model: joint harmonic family, shared fundamental T0 (discovered) + integer harmonics. "
           f"Convention e = D + C; D = e − C.",
           ""]

    if args.synthetic:
        out.append("## 0. Synthetic self-check (two sessions, known phase shift)")
        out.append("")
        s1, s2 = make_synthetic()
        t1, e1, c1, Cb1, Dc1, Dr1, Dt1 = s1
        t2, e2, c2, Cb2, Dc2, Dr2, Dt2 = s2

        # Session 1 (train): discover + refine the fundamental INDEPENDENTLY per signal.
        tr = t1 <= t1[0] + 0.6 * (t1[-1] - t1[0])
        out.append("### Fundamental discovery (independent per signal)")
        out.append("")
        out.append("| signal | discovered (s) | refined (s) |")
        out.append("|---|---|---|")
        models = {}
        for label, sig in (("command-only −C", Dc1), ("residual-aware e−C", Dr1)):
            T0 = discover_fundamental(t1[tr], sig[tr], args.min_period, args.max_period,
                                      args.min_cycles, args.sig_threshold)
            refined = refine_fundamental(t1[tr], sig[tr], T0, args.n_harmonics) if T0 else None
            models[label] = refined
            out.append(f"| {label} | {T0:.1f} | {refined:.1f} |" if T0 else
                       f"| {label} | not discovered | — |")
        out.append("")

        # Recovery vs ground truth using each signal's OWN refined fundamental.
        out.append("### Harmonic recovery vs ground truth (harmonics 1/2/4 injected)")
        out.append("")
        out.append("| signal | harmonic | recovered amp (″) | known amp (″) |")
        out.append("|---|---|---|---|")
        for label, sig in (("command-only −C", Dc1), ("residual-aware e−C", Dr1)):
            T0 = models[label]
            if T0 is None:
                continue
            f = harmonic_fit(t1[tr], sig[tr], T0, args.n_harmonics)
            for k, A in ((1, 16.0), (2, 8.0), (4, 4.0)):
                c0 = f["components"][k - 1]
                out.append(f"| {label} | {k} | {c0['amplitude']:.2f} | {A:.1f} |")
        out.append("")

        # Cross-session phase recovery (residual-aware frozen model).
        T0_res = models["residual-aware e−C"]
        if T0_res is not None and HAVE_SCIPY:
            f1 = harmonic_fit(t1[tr], Dr1[tr], T0_res, args.n_harmonics)
            psi1 = f1["components"][0]["phase"]  # learned session-1 fundamental phase
            out.append("### Cross-session phase recovery (known fundamental shift 0.80 rad)")
            out.append("")
            j_start = int(np.searchsorted(t2, t2[-1] - args.val_minutes * 60.0))
            tw = t2[j_start:]; yw = Dr2[j_start:]
            out.append("| prefix (min) | uncorrected periodic (″) | independent periodic (″) | shared periodic (″) | recovered shift (rad) | wrapped error (rad) |")
            out.append("|---|---|---|---|---|---|")
            for mins in (1, 2, 3, 5, 10):
                i_end = int(np.searchsorted(t2, mins * 60.0))
                if i_end >= j_start:
                    out.append(f"| {mins} | overlapping | — | — | — | — |")
                    continue
                tp = t2[:i_end]; yp = Dr2[:i_end]
                if len(tp) < 5 or len(tw) < 5:
                    out.append(f"| {mins} | insufficient | — | — | — | — |")
                    continue
                r = phase_recovery_compare((tp, yp), (tw, yw), f1)
                ind = f"{r['independent_periodic_rms']:.2f}" if r["independent_periodic_rms"] is not None else "—"
                shr = f"{r['shared_periodic_rms']:.2f}" if r["shared_periodic_rms"] is not None else "—"
                if r["shared_phi0"] is not None:
                    shift = r["shared_phi0"] - psi1
                    err = ((shift - 0.80 + math.pi) % (2.0 * math.pi)) - math.pi
                    shift_s, err_s = f"{shift:.3f}", f"{err:.3f}"
                else:
                    shift_s = err_s = "—"
                out.append(f"| {mins} | {r['uncorrected_periodic_rms']:.2f} | {ind} | {shr} | {shift_s} | {err_s} |")
            out.append("")
            out.append("- 'recovered shift' = shared φ0 − learned session-1 fundamental phase; "
                       "'wrapped error' = recovered shift − 0.80 rad, wrapped to [−π, π).")
            out.append("")
    else:
        if not args.guide_log or not os.path.exists(args.guide_log):
            ap.error("--guide-log is required (or pass --synthetic)")
        with open(args.guide_log, "r", encoding="utf-8", errors="replace") as fh:
            text = fh.read()
        header, segments = parse_guide_log(text)
        pixel_scale = header["pixel_scale"] or args.pixel_scale
        guide_rate = header["guide_rate"] or args.guide_rate

        if args.list:
            out.append("## Sessions (one-based)")
            out.append("")
            out.append("| # | begins | frames | guided | unguided | drops | settling | dec | pier |")
            out.append("|---|---|---|---|---|---|---|---|---|")
            for s in segments:
                out.append(f"| {s.idx + 1} | {s.begins} | {len(s.frames)} | {s.n_guided()} | "
                           f"{s.n_unguided()} | {s.n_drops} | {s.n_settling} | {s.dec_deg} | "
                           f"{s.pier_side} |")
            out.append("")
        else:
            sel = segments
            if args.segments:
                want = {int(x) for x in args.segments.split(",") if x.strip()}
                sel = [s for s in segments if (s.idx + 1) in want]
            pairs = []
            for s in sel:
                for f in s.frames:
                    if args.mode == "guided" and not f.guiding_enabled:
                        continue
                    if args.mode == "unguided" and f.guiding_enabled:
                        continue
                    pairs.append((s, f))
            if not pairs:
                ap.error("no frames selected")
            intervals, n_settling, n_drops = build_intervals(pairs, pixel_scale, guide_rate,
                                                             args.east_sign, args.gap_s)

            out.append("## Continuous intervals (independent)")
            out.append("")
            out.append(f"- Intervals = {len(intervals)}; settling excluded = {n_settling}; "
                       f"DROP breaks = {n_drops}.")
            out.append("")
            out.append("| # | t0 | n | span (s) | mode | dec | pier |")
            out.append("|---|---|---|---|---|---|---|")
            for k, it in enumerate(intervals):
                mode = "unguided (direct PE)" if it["unguided"] else "guided (command-only)"
                out.append(f"| {k + 1} | {fmt_ts(it['t0_abs'])} | {it['n']} | "
                           f"{it['t'][-1] - it['t'][0]:.0f} | {mode} | {it['dec']:.2f} | {it['pier']} |")
            out.append("")

            for k, it in enumerate(intervals):
                # For unguided (GA) intervals only direct PE (D_res = e) exists; -C = 0.
                # For guided intervals, both -C (command-only) and e-C are feasible.
                sig = it["D_res"] if it["unguided"] else it["D_cmd"]
                out.append(f"## Interval {k + 1} ({fmt_ts(it['t0_abs'])}, "
                           f"{'unguided direct PE' if it['unguided'] else 'guided command-only'})")
                out.append("")
                T0 = discover_fundamental(it["t"], sig, args.min_period, args.max_period,
                                          args.min_cycles, args.sig_threshold)
                if T0 is not None:
                    T0 = refine_fundamental(it["t"], sig, T0, args.n_harmonics)
                fit = harmonic_fit(it["t"], sig, T0, args.n_harmonics) if T0 else None
                out += render_harmonic_fit("periodic model", fit)
                if not it["unguided"]:
                    T0r = discover_fundamental(it["t"], it["D_res"], args.min_period,
                                               args.max_period, args.min_cycles,
                                               args.sig_threshold)
                    if T0r is not None:
                        T0r = refine_fundamental(it["t"], it["D_res"], T0r, args.n_harmonics)
                    fitr = harmonic_fit(it["t"], it["D_res"], T0r, args.n_harmonics) if T0r else None
                    out += render_harmonic_fit("residual-aware reference (D̂ = e − C)", fitr)

            # Cross-session phase recovery on the longest fitted interval vs each other.
            if HAVE_SCIPY and len(intervals) >= 2:
                train = max(intervals, key=lambda it: it["n"])
                tsig = train["D_res"] if train["unguided"] else train["D_cmd"]
                T0t = discover_fundamental(train["t"], tsig, args.min_period, args.max_period,
                                           args.min_cycles, args.sig_threshold)
                if T0t is not None:
                    T0t = refine_fundamental(train["t"], tsig, T0t, args.n_harmonics)
                ftrain = harmonic_fit(train["t"], tsig, T0t, args.n_harmonics) if T0t else None
                if ftrain:
                    out.append("## Cross-session phase recovery (frozen train model)")
                    out.append("")
                    out.append("| test interval | prefix (min) | uncorrected periodic (″) | independent periodic (″) | shared periodic (″) | shared φ0 (rad) |")
                    out.append("|---|---|---|---|---|---|")
                    for k, it in enumerate(intervals):
                        if it is train:
                            continue
                        ysig = it["D_res"] if it["unguided"] else it["D_cmd"]
                        j_start = int(np.searchsorted(it["t"], it["t"][-1] - args.val_minutes * 60.0))
                        tw = it["t"][j_start:]; yw = ysig[j_start:]
                        for mins in (1, 2, 3, 5, 10):
                            i_end = int(np.searchsorted(it["t"], mins * 60.0))
                            if i_end >= j_start:  # strictly disjoint required
                                out.append(f"| {k + 1} | {mins} | overlapping | — | — | — |")
                                continue
                            if i_end < 5 or len(tw) < 5:
                                out.append(f"| {k + 1} | {mins} | insufficient | — | — | — |")
                                continue
                            r = phase_recovery_compare((it["t"][:i_end], ysig[:i_end]),
                                                       (tw, yw), ftrain)
                            ind = f"{r['independent_periodic_rms']:.2f}" if r["independent_periodic_rms"] is not None else "—"
                            shr = f"{r['shared_periodic_rms']:.2f}" if r["shared_periodic_rms"] is not None else "—"
                            phi = f"{r['shared_phi0']:.3f}" if r["shared_phi0"] is not None else "—"
                            out.append(f"| {k + 1} | {mins} | {r['uncorrected_periodic_rms']:.2f} | {ind} | {shr} | {phi} |")
                    out.append("")

            # Within-session held-out validation of the longest interval: disjoint train /
            # phase-recovery-prefix / validation windows, same pier side and load.
            if HAVE_SCIPY and intervals:
                longest = max(intervals, key=lambda it: it["n"])
                if longest["n"] > 120:
                    ysig = longest["D_res"] if longest["unguided"] else longest["D_cmd"]
                    t_cut = longest["t"][0] + 0.6 * (longest["t"][-1] - longest["t"][0])
                    i_cut = int(np.searchsorted(longest["t"], t_cut))
                    T0w = discover_fundamental(longest["t"][:i_cut], ysig[:i_cut],
                                               args.min_period, args.max_period,
                                               args.min_cycles, args.sig_threshold)
                    if T0w is not None:
                        T0w = refine_fundamental(longest["t"][:i_cut], ysig[:i_cut], T0w,
                                                args.n_harmonics, args.min_cycles)
                        fw = harmonic_fit(longest["t"][:i_cut], ysig[:i_cut], T0w, args.n_harmonics)
                        j_start = int(np.searchsorted(longest["t"], longest["t"][-1] - args.val_minutes * 60.0))
                        tw = longest["t"][j_start:]; yw = ysig[j_start:]
                        out.append("## Within-session held-out validation (longest interval)")
                        out.append("")
                        out.append(f"- Train: first 50% ({i_cut} frames); phase-recovery prefix: middle; "
                                   f"validation: last {args.val_minutes:.0f} min. Same pier/load.")
                        out.append("")
                        out.append("| prefix (min) | uncorrected periodic (″) | independent periodic (″) | shared periodic (″) |")
                        out.append("|---|---|---|---|")
                        for mins in (1, 2, 3, 5, 10):
                            i_end = int(np.searchsorted(longest["t"], t_cut + mins * 60.0))
                            if i_end >= j_start:
                                out.append(f"| {mins} | overlapping | — | — |")
                                continue
                            r = phase_recovery_compare((longest["t"][i_cut:i_end], ysig[i_cut:i_end]),
                                                       (tw, yw), fw)
                            ind = f"{r['independent_periodic_rms']:.2f}" if r["independent_periodic_rms"] is not None else "—"
                            shr = f"{r['shared_periodic_rms']:.2f}" if r["shared_periodic_rms"] is not None else "—"
                            out.append(f"| {mins} | {r['uncorrected_periodic_rms']:.2f} | {ind} | {shr} |")
                        out.append("")

            out_dir = os.path.dirname(os.path.abspath(args.out)) or "."
            for k, it in enumerate(intervals):
                np.savetxt(os.path.join(out_dir, f"reconstructed_{k + 1}.csv"),
                           np.column_stack([it["t"], it["e"], it["c"], it["C_before"],
                                            it["D_cmd"], it["D_res"]]),
                           header="t_rel_s,e_axis_arcsec,c_axis_arcsec,C_before_axis_arcsec,D_cmd,D_res",
                           delimiter=",", comments="")

    with open(args.out, "w", encoding="utf-8") as fh:
        fh.write("\n".join(out) + "\n")
    print(f"report written to {args.out}")


if __name__ == "__main__":
    main(sys.argv[1:])
