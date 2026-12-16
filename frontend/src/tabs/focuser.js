'use strict';

/* Focuser tab: focuser motor controls and the focuser/EAF status presentation. The EAF
 * snapshot (eaf) is shared state owned by app.js; this mixin reads it and holds only the
 * focus-step input. */
function focuserTab() {
    const app = () => window.go.ui.App;

    return {
        focusStep: 100,

        focusMoveDisabled() {
            return AppLogic.focusMoveDisabled(this.eaf);
        },

        focusEnableDisabled() {
            return AppLogic.focusEnableDisabled(this.eaf);
        },

        focusMove(dir) {
            const step = Math.max(1, Math.round(this.focusStep || 100));
            this.run(app().FocusMove(dir * step));
        },

        focusStop() {
            this.run(app().FocusStop());
        },

        focusToggleEnabled() {
            this.run(app().FocusSetEnabled(!this.eaf.focuser.enabled));
        },

        focuserHeaderState() {
            return AppLogic.focuserHeaderState(this.eaf);
        },

        /* The reference is re-established by ENABLE, which is offered only from
         * the voluntary-disabled state (see AppLogic.focusReferenceMissing). */
        focusReferenceMissing() {
            return AppLogic.focusReferenceMissing(this.eaf);
        },

        eafStatusText() {
            return AppLogic.eafStatusText(this.eaf);
        },

        eafStatusClass() {
            return AppLogic.eafStatusClass(this.eaf);
        },
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = focuserTab;
} else {
    globalThis.focuserTab = focuserTab;
}
