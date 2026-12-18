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

        /* Dual Scope Alignment (NINA02): main/guidescope instance selection, the
         * single persisted calibration, object search and adjusted coordinates. */
        dualScope: {
            main: '', guide: '',        // selected instance endpoints
            query: '',                  // object search input
            originalRA: '', originalDec: '', // editable J2000 (RA hours, DEC degrees)
            busy: false, lastError: '', searchError: '', adjustToken: 0,
            calibration: null, object: null, adjustment: null,
        },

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
                const eps = this.nina.instances.map(i => i.endpoint);
                if (this.dualScope.main && !eps.includes(this.dualScope.main)) this.dualScope.main = '';
                if (this.dualScope.guide && !eps.includes(this.dualScope.guide)) this.dualScope.guide = '';
                this.restoreDualScopeSelections();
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

        /* --- Dual Scope Alignment (NINA02) --- */
        /* Restore the single saved calibration on startup, reporting a load error
         * clearly rather than silently ignoring it. */
        fetchDualScopeConfig() {
            app().DualScopeConfig().then(cal => {
                if (cal) this.dualScope.calibration = cal;
                this.restoreDualScopeSelections();
            }).catch(err => {
                this.dualScope.lastError = err ? String(err) : 'Failed to load configuration';
            });
        },

        /* Re-select the main/guidescope instances by their saved identities when a
         * unique match is discovered. An ambiguous or absent match is never chosen. */
        restoreDualScopeSelections() {
            const cal = this.dualScope.calibration;
            if (!cal) return;
            const restored = AppLogic.dualScopeRestore(cal.main, cal.guide, this.nina.instances);
            if (!this.dualScope.main && restored.main) this.dualScope.main = restored.main;
            if (!this.dualScope.guide && restored.guide) this.dualScope.guide = restored.guide;
        },

        dualScopeCalibrateDisabled() {
            return this.dualScope.busy || !AppLogic.distinctInstances(this.dualScope.main, this.dualScope.guide);
        },

        /* Capture + plate-solve both instruments and compute the optical offset.
         * Never moves the mount or syncs. */
        calibrateDualScope() {
            if (!AppLogic.distinctInstances(this.dualScope.main, this.dualScope.guide)) return;
            this.dualScope.busy = true;
            this.dualScope.lastError = '';
            app().DualScopeCalibrate(this.dualScope.main, this.dualScope.guide)
                .then(cal => {
                    this.dualScope.calibration = cal;
                    this.computeDualScopeAdjustment();
                })
                .catch(err => { this.dualScope.lastError = err ? String(err) : 'Calibration failed'; })
                .then(() => { this.dualScope.busy = false; });
        },

        /* Persist the current calibration, overwriting any existing one. */
        saveDualScopeConfig() {
            const cal = this.dualScope.calibration;
            if (!cal) return;
            this.dualScope.busy = true;
            this.dualScope.lastError = '';
            app().DualScopeSaveConfig(cal)
                .catch(err => { this.dualScope.lastError = err ? String(err) : 'Save failed'; })
                .then(() => { this.dualScope.busy = false; });
        },

        /* Resolve an object name to J2000 coordinates via the embedded OpenNGC
         * catalog and populate the editable Original RA/DEC inputs. */
        searchDualScopeObject() {
            const q = (this.dualScope.query || '').trim();
            if (!q) return;
            this.dualScope.busy = true;
            this.dualScope.searchError = '';
            app().ResolveObject(q)
                .then(obj => {
                    this.dualScope.object = obj;
                    this.dualScope.originalRA = AppLogic.formatRADegrees(obj.ra_deg);
                    this.dualScope.originalDec = AppLogic.formatDecDegrees(obj.dec_deg);
                    this.computeDualScopeAdjustment();
                })
                .catch(err => {
                    this.dualScope.object = null;
                    this.dualScope.searchError = AppLogic.dualScopeSearchError(err);
                })
                .then(() => { this.dualScope.busy = false; });
        },

        /* Parse the editable Original RA/DEC (RA hours, DEC degrees) into J2000
         * degrees, or null when invalid. */
        parseDualScopeOriginal() {
            const raHours = AppLogic.parseRA(this.dualScope.originalRA);
            const decDeg = AppLogic.parseDEC(this.dualScope.originalDec);
            if (raHours == null || decDeg == null) return null;
            return { raDeg: raHours * 15, decDeg: decDeg };
        },

        /* Normalize a valid sexagesimal Original field on blur. */
        normalizeDualScopeField(field) {
            const key = field === 'ra' ? 'originalRA' : 'originalDec';
            const normalize = field === 'ra' ? AppLogic.normalizeRA : AppLogic.normalizeDEC;
            const norm = normalize(this.dualScope[key]);
            if (norm != null) this.dualScope[key] = norm;
        },

        /* Recompute the adjusted coordinates from the current calibration and
         * Original coordinates. Each call invalidates any prior adjustment and
         * discards stale async responses. */
        computeDualScopeAdjustment() {
            const cal = this.dualScope.calibration;
            const parsed = this.parseDualScopeOriginal();
            const token = ++this.dualScope.adjustToken; // invalidate any in-flight adjustment
            this.dualScope.adjustment = null;
            if (!cal || !parsed) return;
            app().DualScopeAdjust(cal, parsed.raDeg, parsed.decDeg)
                .then(adj => {
                    if (token === this.dualScope.adjustToken) this.dualScope.adjustment = adj;
                })
                .catch(err => {
                    if (token !== this.dualScope.adjustToken) return;
                    this.dualScope.adjustment = null;
                    this.dualScope.lastError = err ? String(err) : 'Adjust failed';
                });
        },

        dualScopeSendDisabled() {
            return this.dualScope.busy || !this.dualScope.calibration || !this.dualScope.adjustment
                || !this.dualScope.adjustment.flip_known || !this.dualScope.guide;
        },

        /* Send the adjusted J2000 coordinates to the guidescope's Framing
         * Assistant. The flip decision is taken from the displayed adjustment so
         * the sent coordinates always match the displayed Adjusted values; the Go
         * binding refuses to send when the flip is unknown (coordinates only —
         * never motion, solve, sync or sequence). */
        sendAdjustedToGuidescope() {
            const cal = this.dualScope.calibration;
            const parsed = this.parseDualScopeOriginal();
            const guide = this.dualScope.guide;
            const adj = this.dualScope.adjustment;
            if (!adj || !cal || !parsed || !guide) return;
            this.dualScope.busy = true;
            this.dualScope.lastError = '';
            app().DualScopeSendAdjusted(cal, guide, parsed.raDeg, parsed.decDeg, adj.flipped, adj.flip_known)
                .catch(err => { this.dualScope.lastError = err ? String(err) : 'Send failed'; })
                .then(() => { this.dualScope.busy = false; });
        },

        fmtRA(deg) { return AppLogic.formatRADegrees(deg); },
        fmtDec(deg) { return AppLogic.formatDecDegrees(deg); },
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = toolsTab;
} else {
    globalThis.toolsTab = toolsTab;
}
