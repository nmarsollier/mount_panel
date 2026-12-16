'use strict';

/* Environment tab: ambient/humidity/vibration sensor availability and error presentation.
 * Reads the shared EAF snapshot (eaf); holds no local state. */
function environmentTab() {
    return {
        sensorOk(key) {
            return AppLogic.sensorOk(this.eaf, key);
        },

        sensorError() {
            return AppLogic.sensorError(this.eaf);
        },
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = environmentTab;
} else {
    globalThis.environmentTab = environmentTab;
}
