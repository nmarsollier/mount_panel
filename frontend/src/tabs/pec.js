'use strict';

/* PEC tab: supervised periodic-error-correction learning (CP4.2.1 — capture only).
 * Three functional sections: Learning (implemented), Learned Model, and
 * Compensation and Safety (later checkpoints). */
function pecTab() {
    const app = () => window.go.ui.App;

    return {
        pec: {
            status: { state: 'idle', observations: 0, intervals: 0, span_sec: 0, pier_side: '' },
            error: '',
        },

        fetchPecStatus() {
            app().PecStatus().then(s => {
                if (s) this.pec.status = s;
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
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = pecTab;
} else {
    globalThis.pecTab = pecTab;
}
