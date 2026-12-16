'use strict';

/* Fan tab: fan mode/speed controls. Fan state lives in the shared EAF snapshot (eaf.fan);
 * this mixin holds only the command handlers. */
function fanTab() {
    const app = () => window.go.ui.App;

    return {
        fanSetMode(mode) {
            this.run(app().FanSetMode(mode));
        },

        fanSetSpeed(pct) {
            const v = Math.max(1, Math.min(100, Math.round(pct)));
            this.run(app().FanSetSpeed(v));
        },
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = fanTab;
} else {
    globalThis.fanTab = fanTab;
}
