'use strict';

/* Tools tab: "Slew to Coordinates" — coordinate GOTO, the bright-star selector and the
 * Send-to-N.I.N.A. action. All of it is independent of the mount connection, so this tab
 * stays available whenever the app runs. */
function toolsTab() {
    const app = () => window.go.ui.App;

    return {
        slewTarget: {ra: '', dec: ''},
        brightStars: [],          // AST06 focusing-target recommendations
        selectedStar: '',
        selectedStarJ2000: null,  // { ra, dec } J2000 degrees of the selected star
        nina: { instances: [], selected: '', busy: false, lastError: '' },

        doSlewToCoordinates() {
            const raHours = AppLogic.parseRA(this.slewTarget.ra);
            const decDeg = AppLogic.parseDEC(this.slewTarget.dec);
            if (raHours == null || decDeg == null) return;
            // Normalize both fields before slewing (same rules as blur).
            this.normalizeSlewField('ra');
            this.normalizeSlewField('dec');
            this.run(app().SlewTo(raHours, decDeg));
        },

        /* SLEW is disabled while either coordinate field is invalid (or on error). */
        slewCoordValid() {
            return AppLogic.parseRA(this.slewTarget.ra) != null
                && AppLogic.parseDEC(this.slewTarget.dec) != null;
        },

        /* Normalize a valid sexagesimal field to colon-separated notation on blur;
         * decimal and invalid input are left as typed. */
        normalizeSlewField(field) {
            const normalize = field === 'ra' ? AppLogic.normalizeRA : AppLogic.normalizeDEC;
            const norm = normalize(this.slewTarget[field]);
            if (norm != null) this.slewTarget[field] = norm;
        },

        /* Populate the RA/DEC inputs from the selected bright star. Selecting a
         * star only fills coordinates; motion stays with the SLEW button. The
         * star's J2000 coordinates are captured for the Send-to-NINA action. */
        selectStar() {
            const s = this.brightStars.find(x => x.name === this.selectedStar);
            if (s) {
                this.slewTarget.ra = s.ra;
                this.slewTarget.dec = s.dec;
                this.selectedStarJ2000 = { ra: s.ra_j2000_deg, dec: s.dec_j2000_deg };
            } else {
                this.selectedStarJ2000 = null;
            }
        },

        /* Load the AST06 bright-star recommendations. Refreshing the list never
         * touches slewTarget or selectedStar, so manual coordinates are preserved. */
        fetchBrightStars() {
            app().BrightStars().then(list => {
                this.brightStars = list || [];
            }).catch(() => {
                this.brightStars = [];
            });
        },

        /* --- NINA framing send (NINA01) --- */
        /* Discover local N.I.N.A. instances on demand. Never background-polled;
         * the refresh control calls this even when the Send action is disabled. */
        fetchNina() {
            app().NinaDiscover().then(list => {
                this.nina.instances = list || [];
                if (this.nina.selected && !this.nina.instances.some(i => i.endpoint === this.nina.selected)) {
                    this.nina.selected = '';
                }
            }).catch(() => {
                this.nina.instances = [];
            });
        },

        ninaTarget() {
            return AppLogic.ninaTarget(this.nina.instances, this.nina.selected, this.selectedStarJ2000 != null);
        },

        ninaInstanceLabel(inst, all) {
            return AppLogic.ninaInstanceLabel(inst, all);
        },

        sendToNinaDisabled() {
            return this.nina.busy || !this.ninaTarget().endpoint;
        },

        /* Send the selected star's J2000 coordinates to the chosen instance's
         * Framing Assistant. The destination identity and coordinates are
         * captured before the async discovery, then re-verified against the
         * fresh list, so a selection change mid-flight or an endpoint reused by
         * a different instance can never redirect the send. This never moves the
         * mount, syncs or plate-solves. */
        sendToNina() {
            const target = this.ninaTarget();
            const star = this.selectedStarJ2000;
            if (!target.endpoint || !star) return;

            const chosen = this.nina.instances.find(i => i.endpoint === target.endpoint);
            const endpoint = target.endpoint;
            const cameraName = chosen ? chosen.camera_name : '';
            const profileName = chosen ? chosen.profile_name : '';
            const raDeg = star.ra;
            const decDeg = star.dec;

            this.nina.busy = true;
            this.nina.lastError = '';

            app().NinaDiscover().then(list => {
                this.nina.instances = list || [];
                const fresh = this.nina.instances.find(i => i.endpoint === endpoint);
                if (!fresh) {
                    this.nina.lastError = 'N.I.N.A. instance no longer available';
                    return;
                }
                if (fresh.camera_name !== cameraName || fresh.profile_name !== profileName) {
                    this.nina.lastError = 'N.I.N.A. instance changed — send aborted';
                    return;
                }
                return app().NinaSendFraming(endpoint, raDeg, decDeg);
            }).then(() => { this.nina.busy = false; })
              .catch(err => {
                  this.nina.busy = false;
                  this.nina.lastError = err ? String(err) : 'Send failed';
              });
        },

        gotoDisabled() {
            return AppLogic.gotoDisabled(this.flags, this.slewCoordValid());
        },
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = toolsTab;
} else {
    globalThis.toolsTab = toolsTab;
}
