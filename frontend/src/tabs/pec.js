'use strict';

/* PEC tab: supervised periodic-error-correction (CP4.2.1 capture; CP4.2.2b model
 * management). Three functional sections: Learning (implemented), Learned Model
 * (Evaluate / Accept / Discard), and Compensation and Safety (later checkpoint). */
function pecTab() {
    const app = () => window.go.ui.App;

    /* Normalize a candidate FitResult or an accepted AcceptedModel to one display
     * shape. Both carry the model (gain + components + pier side), the fundamental,
     * the RMS metrics and the gain figures; the candidate wraps coverage and
     * carries insufficient-evidence reasons, the accepted record carries the
     * learning timestamp and identity. */
    function norm(m) {
        if (!m) return null;
        const model = m.model || {};
        const cov = m.coverage || {};
        return {
            pier: model.pier_side || '',
            fundamental_deg: m.fundamental_deg || 0,
            observations: cov.observations != null ? cov.observations : (m.observations || 0),
            span_deg: cov.span_deg != null ? cov.span_deg : (m.span_deg || 0),
            cycles: cov.cycles != null ? cov.cycles : (m.cycles || 0),
            mean_drift_per_deg: m.mean_drift_per_deg || 0,
            training_rms: m.training_rms || 0,
            held_out_base_rms: m.held_out_base_rms || 0,
            held_out_rms: m.held_out_rms || 0,
            improvement: m.improvement || 0,
            envelope: m.envelope || 0,
            max_gain: m.max_gain || 0,
            components: model.components || [],
            reasons: m.reasons || [],
            learned_at_ms: m.learned_at_ms || 0,
            suitable: (m.reasons || []).length === 0 && (model.components || []).length > 0,
        };
    }

    return {
        pec: {
            status: { state: 'idle', observations: 0, intervals: 0, span_sec: 0, pier_side: '' },
            models: { device_id: '', candidate: {}, accepted: {} },
            runtime: { authorized: false, state: 'disabled', gain: 0.5, phase_confidence: 0, improvement: 0, firmware_active: 'unknown', withdrawal_reason: '', recovery_obs: 0, recovery_span_sec: 0, error: '' },
            busy: false, // a model operation (evaluate/accept/discard) is in flight
            seq: 0,      // stale-response guard: bumped per operation
            error: '',
        },

        fetchPecStatus() {
            app().PecStatus().then(s => {
                if (s) this.pec.status = s;
            }).catch(() => {});
        },

        fetchPecModels() {
            const seq = this.pec.seq;
            app().PecModels().then(m => {
                if (seq !== this.pec.seq) return; // a newer operation superseded this poll
                if (m) this.pec.models = m;
            }).catch(() => {});
        },

        fetchPecRuntime() {
            app().PecRuntime().then(r => {
                if (r) this.pec.runtime = r;
            }).catch(() => {});
        },

        pecRunning() {
            return this.pec.status.state === 'learning' || this.pec.status.state === 'paused';
        },
        pecLearning() {
            return this.pec.status.state === 'learning';
        },
        pecPaused() {
            return this.pec.status.state === 'paused';
        },

        /* Run a lifecycle action, surface its error, and refresh the status. */
        pecRun(action, name) {
            this.pec.error = '';
            action().then(() => this.fetchPecStatus())
                .catch(err => {
                    this.pec.error = err ? String(err) : name + ' failed';
                });
        },

        pecStart() { this.pecRun(() => app().StartPecLearning(), 'Start'); },
        pecPause() { this.pecRun(() => app().PausePecLearning(), 'Pause'); },
        pecResume() { this.pecRun(() => app().ResumePecLearning(), 'Resume'); },
        pecStop() { this.pecRun(() => app().StopPecLearning(), 'Stop'); },

        pecExport() {
            this.pec.error = '';
            app().ExportPecSession().then(csv => {
                const blob = new Blob([csv], { type: 'text/csv' });
                const url = URL.createObjectURL(blob);
                const a = document.createElement('a');
                a.href = url;
                a.download = 'pec_session.csv';
                document.body.appendChild(a);
                a.click();
                document.body.removeChild(a);
                URL.revokeObjectURL(url);
            }).catch(err => {
                this.pec.error = err ? String(err) : 'Export failed';
            });
        },

        /* --- Learned Model (CP4.2.2b) --- */

        /* Begin a model operation: bump the stale-response guard and mark busy so
         * conflicting Evaluate/Accept/Discard actions are disabled until it settles. */
        pecBegin() {
            this.pec.error = '';
            this.pec.seq++;
            this.pec.busy = true;
            return this.pec.seq;
        },

        /* Settle a model operation at its outcome: bump the guard again (so a
         * background poll that began while the operation was in flight cannot
         * overwrite its newer result) and clear busy. Returns false when a later
         * operation has already superseded this one. */
        pecSettle(seq, err) {
            if (seq !== this.pec.seq) return false;
            this.pec.seq++;
            this.pec.busy = false;
            if (err) this.pec.error = err;
            return true;
        },

        pecEvaluate() {
            const seq = this.pecBegin();
            app().EvaluatePec()
                .then(m => { if (this.pecSettle(seq, null) && m) this.pec.models = m; })
                .catch(err => { this.pecSettle(seq, err ? String(err) : 'Evaluation failed'); });
        },

        pecAccept(side) {
            const seq = this.pecBegin();
            app().AcceptPec(side)
                .then(() => { if (this.pecSettle(seq, null)) return this.fetchPecModels(); })
                .catch(err => { this.pecSettle(seq, err ? String(err) : 'Accept failed'); });
        },

        pecDiscard() {
            const seq = this.pecBegin();
            app().DiscardPec()
                .then(() => { if (this.pecSettle(seq, null)) return this.fetchPecModels(); })
                .catch(err => { this.pecSettle(seq, err ? String(err) : 'Discard failed'); });
        },

        /* --- Compensation and Safety (CP4.2.3b) --- */

        /* Run a runtime action, surface its error, and refresh the runtime status. */
        pecRuntimeRun(action, name) {
            this.pec.error = '';
            action()
                .then(() => this.fetchPecRuntime())
                .catch(err => { this.pec.error = err ? String(err) : name + ' failed'; });
        },

        pecEnable() { this.pecRuntimeRun(() => app().EnablePec(), 'Enable'); },
        pecDisable() { this.pecRuntimeRun(() => app().DisablePec(), 'Disable'); },

        pecSetGain() {
            const g = parseFloat(this.pec.runtime.gain);
            this.pecRuntimeRun(() => app().SetPecGain(g), 'Set gain');
        },

        pecAuthorized() {
            return this.pec.runtime.authorized === true;
        },
        pecRecovering() {
            return this.pec.runtime.state === 'recovering';
        },
        pecSuspended() {
            return this.pec.runtime.state === 'suspended';
        },
        pecActive() {
            return this.pec.runtime.state === 'active';
        },
        pecDisableAvailable() {
            // Disable must remain operable while authorized AND in unresolved/faulted
            // states (to drive the withdrawal to a confirmed-idle outcome).
            return this.pec.runtime.authorized === true ||
                this.pec.runtime.state === 'withdrawing' ||
                this.pec.runtime.state === 'faulted';
        },

        /* Candidate entries (one per pier side). */
        pecCandidates() {
            const cand = this.pec.models.candidate || {};
            return Object.keys(cand)
                .map(side => ({ side, data: norm(cand[side]) }))
                .sort((a, b) => (a.side < b.side ? -1 : 1));
        },

        /* Accepted entries (one per pier side). */
        pecAccepted() {
            const acc = this.pec.models.accepted || {};
            return Object.keys(acc)
                .map(side => ({ side, data: norm(acc[side]) }))
                .sort((a, b) => (a.side < b.side ? -1 : 1));
        },

        pecHasCandidate() {
            return this.pecCandidates().length > 0;
        },

        /* Formatted learning date for an accepted model, or empty for a candidate. */
        pecLearnedAt(n) {
            if (!n || !n.learned_at_ms) return '';
            const d = new Date(n.learned_at_ms);
            return 'learned ' + d.toLocaleDateString();
        },

        pecAcceptable(side) {
            const cand = (this.pec.models.candidate || {})[side];
            return !!cand && norm(cand).suitable;
        },

        /* Sample the learned periodic curve over one fundamental period. Returns the
         * samples and the exact plotted Y bounds (lo/hi) so the SVG polyline and the
         * amplitude label share one scale. */
        pecCurve(n) {
            const comps = n ? n.components : [];
            const fund = n ? n.fundamental_deg : 0;
            if (!comps.length || !(fund > 0)) return null;
            const N = 160;
            let lo = Infinity, hi = -Infinity;
            const ys = new Array(N + 1);
            for (let i = 0; i <= N; i++) {
                const th = fund * i / N;
                let y = 0;
                for (const c of comps) {
                    y += c.amplitude_arcsec * Math.sin(2 * Math.PI * th / c.period_deg + c.phase_rad);
                }
                ys[i] = y;
                if (y < lo) lo = y;
                if (y > hi) hi = y;
            }
            if (!isFinite(lo) || !isFinite(hi)) { lo = -1; hi = 1; }
            if (hi - lo < 1) { const mid = (lo + hi) / 2; lo = mid - 0.5; hi = mid + 0.5; }
            return { ys, lo, hi };
        },

        /* The learned periodic curve as SVG polyline points. */
        pecCurvePoints(n) {
            const c = this.pecCurve(n);
            if (!c) return '';
            const W = 600, H = 160, pad = 10;
            return c.ys.map((y, i) => {
                const x = pad + (W - 2 * pad) * i / (c.ys.length - 1);
                const yy = pad + (H - 2 * pad) * (1 - (y - c.lo) / (c.hi - c.lo));
                return x.toFixed(1) + ',' + yy.toFixed(1);
            }).join(' ');
        },

        /* The plotted Y-axis span in arcseconds, exactly matching the plotted bounds
         * (not the sum of harmonic amplitudes, which is only an envelope). */
        pecPeakToPeak(n) {
            const c = this.pecCurve(n);
            if (!c) return 0;
            return c.hi - c.lo;
        },
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = pecTab;
} else {
    globalThis.pecTab = pecTab;
}
