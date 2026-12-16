'use strict';

/* Statistics tab: vibration and temperature charts (inline SVG, no library) and the mount
 * movement strip. Holds the chart histories and hover state, and the fetchers that feed only
 * this tab. A factory returns fresh state per component instance. */
function statisticsTab() {
    const app = () => window.go.ui.App;

    return {
        vibHistory: { samples: [], stats: {} },
        moveHistory: { intervals: [] },
        tempHistory: { samples: [] },
        vibHover: null,
        tempHover: null,

        /* --- Vibration history --- */
        fetchVibrationHistory() {
            app().VibrationHistory().then(j => {
                if (j) this.vibHistory = j;
            }).catch(() => {
            });
        },

        /* --- Temperature history --- */
        fetchTemperatureHistory() {
            app().TemperatureHistory().then(j => {
                if (j) this.tempHistory = j;
            }).catch(() => {
            });
        },

        /* --- Mount movement history (chart overlay) --- */
        fetchMovementHistory() {
            app().MovementHistory().then(j => {
                if (j) this.moveHistory = j;
            }).catch(() => {
            });
        },

        /* --- Vibration chart (inline SVG, no library) --- */
        vibSamples() {
            return this.vibHistory.samples || [];
        },
        // Fixed geometry: viewBox 0 0 600 220; y maps 0..8 mm/s (ISO 10816
        // Class II boundaries at 1.12 / 2.8 / 7.1), x maps the last 5 min on
        // the shared time axis (same as the movement strip below).
        vibY(v) {
            const top = 12, bottom = 20, H = 220, yMax = 8;
            return top + (1 - Math.min(v, yMax) / yMax) * (H - top - bottom);
        },
        chartX(ts) {
            const W = 600, pad = 4, windowMs = 300000;
            const now = Date.now();
            return pad + (ts - (now - windowMs)) / windowMs * (W - 2 * pad);
        },
        vibPoints() {
            const samples = this.vibSamples();
            if (samples.length < 2) return '';
            return samples.map(s => `${this.chartX(s.ts_ms).toFixed(1)},${this.vibY(s.vel_rms).toFixed(1)}`).join(' ');
        },
        vibHoverAt(e) {
            const samples = this.vibSamples();
            if (samples.length < 2) return;
            const rect = e.currentTarget.getBoundingClientRect();
            const frac = (e.clientX - rect.left) / rect.width;
            const idx = Math.max(0, Math.min(samples.length - 1, Math.round(frac * (samples.length - 1))));
            this.vibHover = samples[idx];
        },
        vibHoverClear() {
            this.vibHover = null;
        },
        vibHoverText() {
            if (!this.vibHover) return '';
            const d = new Date(this.vibHover.ts_ms);
            const pad = n => String(n).padStart(2, '0');
            return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())} · ${this.vibHover.vel_rms.toFixed(3)} mm/s`;
        },
        moveBands() {
            const intervals = this.moveHistory.intervals || [];
            if (!intervals.length) return [];
            const W = 600, pad = 4;
            return intervals.map(iv => {
                let x1 = this.chartX(iv.start_ms);
                let x2 = this.chartX(iv.end_ms);
                x1 = Math.max(pad, Math.min(W - pad, x1));
                x2 = Math.max(pad, Math.min(W - pad, x2));
                // A very brief move (one sample) collapses to zero width; give
                // it a ~2px sliver so it is still visible.
                if (x2 - x1 < 2) x2 = Math.min(W - pad, x1 + 2);
                return { left: (x1 / W) * 100, width: ((x2 - x1) / W) * 100, start: iv.start_ms };
            }).filter(b => b.width > 0);
        },

        /* --- Temperature chart (inline SVG, no library) ---
         * Same 5-minute time axis as the vibration chart, but the y-axis is
         * auto-scaled to the data (ambient + mirror + focuser) with a small
         * padding and a 4°C minimum span so a flat trace does not bounce
         * around. */
        tempSamples() {
            return this.tempHistory.samples || [];
        },
        tempRange() {
            const samples = this.tempSamples();
            let lo = Infinity, hi = -Infinity;
            for (const s of samples) {
                if (s.ambient_c != null) { lo = Math.min(lo, s.ambient_c); hi = Math.max(hi, s.ambient_c); }
                if (s.mirror_c != null) { lo = Math.min(lo, s.mirror_c); hi = Math.max(hi, s.mirror_c); }
                if (s.eaf_c != null) { lo = Math.min(lo, s.eaf_c); hi = Math.max(hi, s.eaf_c); }
            }
            if (!isFinite(lo)) return { lo: 0, hi: 30 };
            const pad = Math.max(1, (hi - lo) * 0.1);
            lo -= pad; hi += pad;
            if (hi - lo < 4) { const mid = (lo + hi) / 2; lo = mid - 2; hi = mid + 2; }
            return { lo, hi };
        },
        tempY(v) {
            const r = this.tempRange();
            const top = 12, bottom = 20, H = 220;
            return top + (1 - (v - r.lo) / (r.hi - r.lo)) * (H - top - bottom);
        },
        niceStep(raw) {
            if (!isFinite(raw) || raw <= 0) return 1;
            const pow = Math.pow(10, Math.floor(Math.log10(raw)));
            const frac = raw / pow;
            let n = 1;
            if (frac > 1) n = 2;
            if (frac > 2) n = 5;
            if (frac > 5) n = 10;
            return n * pow;
        },
        tempTicks() {
            const r = this.tempRange();
            const step = this.niceStep((r.hi - r.lo) / 4);
            const ticks = [];
            for (let v = Math.ceil(r.lo / step) * step; v <= r.hi + 1e-9; v += step) {
                ticks.push({ v: Math.round(v * 10) / 10, y: this.tempY(v) });
            }
            return ticks;
        },
        /* One SVG path per source: contiguous runs of valid samples are joined
         * with L commands, and a null gap starts a new M segment, so a
         * disconnected or unavailable sensor is never bridged by an artificial
         * segment. Zero and negative values are valid and preserved. */
        tempPath(field) {
            const samples = this.tempSamples();
            let d = '';
            let penUp = true;
            for (const s of samples) {
                const v = s[field];
                if (v == null) { penUp = true; continue; }
                const x = this.chartX(s.ts_ms).toFixed(1);
                const y = this.tempY(v).toFixed(1);
                d += (penUp ? 'M' : 'L') + x + ' ' + y;
                penUp = false;
            }
            return d;
        },
        tempAmbientPath() { return this.tempPath('ambient_c'); },
        tempMirrorPath() { return this.tempPath('mirror_c'); },
        tempFocuserPath() { return this.tempPath('eaf_c'); },
        tempHoverAt(e) {
            const samples = this.tempSamples();
            if (samples.length < 2) return;
            const rect = e.currentTarget.getBoundingClientRect();
            const frac = (e.clientX - rect.left) / rect.width;
            const idx = Math.max(0, Math.min(samples.length - 1, Math.round(frac * (samples.length - 1))));
            this.tempHover = samples[idx];
        },
        tempHoverClear() { this.tempHover = null; },
        tempHoverText() {
            if (!this.tempHover) return '';
            const d = new Date(this.tempHover.ts_ms);
            const pad = n => String(n).padStart(2, '0');
            const t = `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
            const a = this.tempHover.ambient_c != null ? this.tempHover.ambient_c.toFixed(1) + '°' : '—';
            const m = this.tempHover.mirror_c != null ? this.tempHover.mirror_c.toFixed(1) + '°' : '—';
            const f = this.tempHover.eaf_c != null ? this.tempHover.eaf_c.toFixed(1) + '°' : '—';
            return `${t} · Ambient ${a} · Mirror ${m} · Focuser ${f}`;
        },
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = statisticsTab;
} else {
    globalThis.statisticsTab = statisticsTab;
}
