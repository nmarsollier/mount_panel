'use strict';

/* Settings tab: location/guide-rate drafts and persistence, the "set current position as"
 * reference/limit controls, and their admission predicates. The drafts are initialized and
 * kept in sync with the shared server settings by app.js's fetchStatus. */
function settingsTab() {
    const app = () => window.go.ui.App;

    return {
        settingsDraft: {lat: 0, lon: 0, elevation: 0},
        settingsDirty: false,
        guideDraft: {ra: 0, dec: 0},
        guideDirty: false,

        setStow() {
            this.run(app().SetStow());
        },

        setLimit(action) {
            this.run(app().SetLimit(action));
        },

        /* Read and validate the location draft; null when invalid. */
        locationDraft() {
            return AppLogic.parseLocation(this.settingsDraft);
        },

        updateSettings() {
            const loc = this.locationDraft();
            if (!loc) return;
            this.run(
                app().SetLocation(loc.lat, loc.lon, loc.elev)
                    .then(() => { this.settingsDirty = false; })
            );
        },

        /* Read and validate the guide-rate draft (sidereal fractions); null when invalid. */
        guideRateDraft() {
            return AppLogic.parseGuideRates(this.guideDraft);
        },

        updateGuideRates() {
            const g = this.guideRateDraft();
            if (!g) return;
            this.run(
                app().SetGuideRates(g.ra, g.dec)
                    .then(() => { this.guideDirty = false; })
            );
        },

        setHomeDisabled() {
            return AppLogic.setHomeDisabled(this.flags);
        },

        setStowDisabled() {
            return AppLogic.setStowDisabled(this.flags);
        },

        limitsDisabled() {
            return AppLogic.limitsDisabled(this.flags);
        },
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = settingsTab;
} else {
    globalThis.settingsTab = settingsTab;
}
