/* Default (unavailable) MOUNT v6 motion telemetry. The authoritative status
 * replaces it; a failed acquisition falls back to it so stale telemetry is never
 * retained. A fresh object per call avoids shared mutable state across instances. */
function defaultMotion() {
    return {selected_policy: '', active_config: '', ra_limited_dps: 0, dec_limited_dps: 0, ra_exec_dps: 0, dec_exec_dps: 0};
}

function mountApp() {
    // Wails exposes the Go App binding at window.go.<package>.<Struct>.
    const app = () => window.go.ui.App;

    return {
        tab: null,
        status: {ra: '--:--:--', dec: '--:--:--'},
        mountName: '',
        lst: '--:--:--',
        pierSide: '--',
        isError: false,
        isDisconnected: false,
        isPositionUncertain: false,
        mountState: '--',
        flags: {},
        mountConnected: false,
        hasPower: true,
        debug: {},
        // MOUNT v6 Fine/High motion telemetry (Status.Motion) and the effective
        // mechanical capabilities (Status.Capabilities), both read-only firmware
        // observations refreshed through the existing status poll.
        motion: defaultMotion(),
        caps: {},
        serverSettings: {lat: 0, lon: 0, elevation: 0, guide_rate_ra: 0, guide_rate_dec: 0},
        settingsDraft: {lat: 0, lon: 0, elevation: 0},
        settingsDirty: false,
        guideDraft: {ra: 0, dec: 0},
        guideDirty: false,
        mountTime: '--',
        slew: {degrees: 5},
        joySpeed: -1,        // index into moveSpeeds; set to fastest once fetched
        moveSpeeds: [],      // deg/s ladder, from capabilities
        // The manual-speed ladder is the gateway-owned 2x/8x/32x/128x/256x/512x/
        // 1024x/2048x/4096x sidereal preset (mount.capabilities.go moveAxisPresets),
        // filtered to HighVelocityDps, so ladder index i always maps to the i-th
        // multiplier below (presentation only).
        speedMultipliers: [2, 8, 32, 128, 256, 512, 1024, 2048, 4096],
        slewTarget: {ra: '', dec: ''},
        serverTracking: 'none',
        isParked: false,
        isHome: false,
        operationId: 0,
        selectedTracking: null,
        trackingOptions: ['none', 'sidereal', 'lunar', 'solar'],
        joyRates: {ra: 0, dec: 0},
        eaf: {detected: false, power: false, health: 'unknown',
              focuser: {counter_steps: 0, counter_valid: true, state: 'ready', is_moving: false, enabled: true, driver_ok: true},
              fan: {mode: 'off', power: false, speed: 0, rpm: null},
              mirror: {error: null, mirror_c: null},
              environment: {error: null, ambient_c: null, humidity_pct: null, dew_point_c: null},
              vibration: {error: null, rms_total: null, accel_peak_total: null, vel_rms_total: null, vel_peak_total: null, iso_zone: null},
              orientation: {error: null, pitch_deg: null, roll_deg: null, ax_g: null, ay_g: null, az_g: null}},
        focusStep: 100,
        vibHistory: { samples: [], stats: {} },
        moveHistory: { intervals: [] },
        tempHistory: { samples: [] },
        mountMoving: false,
        vibHover: null,
        tempHover: null,
        pendingDisconnect: null,  // { device, label } while a disconnect confirmation is open
        brightStars: [],          // AST06 focusing-target recommendations
        selectedStar: '',
        selectedStarJ2000: null,  // { ra, dec } J2000 degrees of the selected star
        nina: { instances: [], selected: '', busy: false, lastError: '' },

        /* Run a binding promise and refresh status. */
        run(promise) {
            return promise
                .then(() => this.fetchStatus())
                .then(() => this.fetchEAFStatus())
                .catch(() => {});
        },

        fetchStatus() {
            app().Status().then(j => {
                const hdr = AppLogic.statusHeader(j);
                this.status = {ra: hdr.ra, dec: hdr.dec};
                this.mountName = j.name || '';
                this.lst = hdr.lst;
                this.pierSide = j.pier_side || '--';
                this.mountTime = j.time || '--';
                this.serverTracking = j.tracking || 'none';
                const flags = AppLogic.statusFlags(j);
                this.mountState = j.status || '--';
                this.flags = flags;
                this.isParked = flags.isParked;
                this.isHome = j.is_home === true;
                this.operationId = j.operation_id || 0;
                this.isError = flags.isError;
                this.isDisconnected = flags.isDisconnected;
                this.isPositionUncertain = flags.isPositionUncertain;
                this.mountConnected = flags.mountConnected;
                this.hasPower = flags.hasPower;
                // "slewing" only: the mount reports a nonzero speed while
                // sidereal tracking, which is not a movement event.
                this.mountMoving = flags.mountMoving;
                this.debug = j.debug || {};
                this.motion = j.motion || defaultMotion();
                this.caps = j.capabilities || {};

                const s = j.settings;
                if (s) {
                    this.serverSettings = {
                        lat: s.lat != null ? s.lat : 0,
                        lon: s.lon != null ? s.lon : 0,
                        elevation: s.elevation != null ? s.elevation : 0,
                        guide_rate_ra: s.guide_rate_ra != null ? s.guide_rate_ra : 0,
                        guide_rate_dec: s.guide_rate_dec != null ? s.guide_rate_dec : 0,
                    };
                    // Only overwrite the draft when the user is not editing.
                    if (!this.settingsDirty) {
                        this.settingsDraft = {
                            lat: this.serverSettings.lat,
                            lon: this.serverSettings.lon,
                            elevation: this.serverSettings.elevation,
                        };
                    }
                    if (!this.guideDirty) {
                        this.guideDraft = {
                            ra: this.serverSettings.guide_rate_ra,
                            dec: this.serverSettings.guide_rate_dec,
                        };
                    }
                }

                if (this.selectedTracking === null) {
                    const idx = this.trackingOptions.indexOf(j.tracking);
                    this.selectedTracking = idx >= 0 ? idx : 0;
                }
                this.normalizeTab();
            }).catch(() => {
                // A failed status acquisition must not retain stale motion telemetry:
                // reset to the unavailable defaults (mirrors fetchEAFStatus clearing
                // detection). The policy selector is disabled until a valid policy
                // is observed again.
                this.motion = defaultMotion();
            });
        },

        stop() {
            this.run(app().Stop());
        },
        home() {
            this.run(app().Home());
        },
        setStow() {
            this.run(app().SetStow());
        },
        goToStow() {
            this.run(app().GoToStow());
        },
        unstow() {
            this.run(app().Unstow());
        },

        /* Header chips toggle the connection: connect when down (immediate),
         * disconnect when up (requires confirmation identifying the device, UI01). */
        toggleMount() {
            if (this.mountConnected) {
                this.confirmDisconnect('mount', 'Mount');
            } else {
                this.run(app().ConnectMount());
            }
        },
        toggleEAF() {
            if (this.eaf.detected) {
                this.confirmDisconnect('eaf', 'EAF');
            } else {
                this.run(app().ConnectEAF());
            }
        },
        toggleFan() {
            if (this.eaf.fan_detected) {
                this.confirmDisconnect('fan', 'Fan');
            } else {
                this.run(app().ConnectFan());
            }
        },
        toggleAmb() {
            if (this.eaf.amb_detected) {
                this.confirmDisconnect('amb', 'AMB');
            } else {
                this.run(app().ConnectAmb());
            }
        },

        /* Open the disconnect confirmation for a device. */
        confirmDisconnect(device, label) {
            this.pendingDisconnect = { device, label };
        },

        /* Dismiss the confirmation without disconnecting (safe default). */
        cancelDisconnect() {
            this.pendingDisconnect = null;
        },

        /* Confirm the pending disconnect. */
        doDisconnect() {
            const p = this.pendingDisconnect;
            this.pendingDisconnect = null;
            if (!p) return;
            switch (p.device) {
                case 'mount':
                    this.run(app().DisconnectMount());
                    break;
                case 'eaf':
                    this.run(app().DisconnectEAF());
                    break;
                case 'fan':
                    this.run(app().DisconnectFan());
                    break;
                case 'amb':
                    this.run(app().DisconnectAmb());
                    break;
            }
        },
        park() {
            this.run(app().Park());
        },
        unpark() {
            this.run(app().Unpark());
        },

        setTracking() {
            this.run(app().SetTracking(this.trackingOptions[this.selectedTracking]));
        },

        /* Fine/High startup-policy selection (MOUNT v6 SELECT_CONFIG). The select
         * reflects the authoritative Status.Motion.selected_policy; a change sends the
         * policy command and re-reads status, so the display always tracks firmware
         * state (a failed or rejected command leaves the authoritative value unchanged
         * and the select reverts). */
        policyValue() {
            if (this.motion.selected_policy === 'fine') return 0;
            if (this.motion.selected_policy === 'high') return 1;
            return ''; // unknown policy → the "—" placeholder, never a confirmed Fine
        },

        selectPolicy(v) {
            this.run(app().SelectPolicy(parseInt(v, 10)));
        },

        policyDisabled() {
            // Disabled while disconnected or when the authoritative policy is unknown.
            // Usable during ordinary active motion (a change affects only the next
            // session startup).
            return this.flags.isDisconnected || !this.motion.selected_policy;
        },

        activeConfigLabel() {
            return AppLogic.activeConfigLabel(this.motion.active_config);
        },

        setLimit(action) {
            this.run(app().SetLimit(action));
        },

        // --- Joystick (continuous move) ---
        joyStart(axis, dir) {
            const dps = AppLogic.joyDps(this.moveSpeeds, this.joySpeed);
            this.joyRates[axis] = AppLogic.joyRate(dir, dps);
            app().MoveAxisSpeed(this.joyRates.ra, this.joyRates.dec)
                .catch(() => {});
        },

        joyStop(axis) {
            this.joyRates[axis] = 0;
            app().MoveAxisSpeed(this.joyRates.ra, this.joyRates.dec)
                .catch(() => {});
        },

        doSlew(axis, dir) {
            const axisName = axis === 'ra' ? 'ra' : 'dec';
            const deg = Math.min(180, Math.max(1, Math.round(Math.abs(this.slew.degrees || 5))));
            this.run(app().MoveAxisBy(axisName, dir * deg));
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

        /* --- Focuser (EAF: focuser + fan) --- */
        fetchEAFStatus() {
            app().EAFStatus().then(j => {
                if (j) this.eaf = j;
                this.normalizeTab();
            }).catch(() => {
                // A failed acquisition must not leave a stale snapshot looking
                // operational: mark the focuser undetected until the next poll.
                this.eaf.detected = false;
                this.normalizeTab();
            });
        },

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

        /* Load the MoveAxis speed ladder from the mount capabilities. */
        fetchMoveSpeeds() {
            app().MoveAxisSpeeds().then(speeds => {
                if (speeds && speeds.length) {
                    this.moveSpeeds = speeds;
                    if (this.joySpeed < 0 || this.joySpeed >= speeds.length) {
                        this.joySpeed = speeds.length - 1;
                    }
                }
            }).catch(() => {
            });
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

        /* Sidereal-multiplier label for a MoveAxis ladder index (presentation only). */
        speedLabel(i) {
            const m = this.speedMultipliers[i];
            return m ? m + '×' : '—';
        },

        /* Move to the first visible tab when the active one's device disconnects,
         * or clear the tab entirely when nothing is connected so no section shows.
         * Statistics is available when any of the three accessory devices is
         * connected (its temperature chart aggregates all three); the vibration
         * chart inside it remains gated on AMB. */
        normalizeTab() {
            const visible = [];
            if (this.mountConnected) visible.push('principal', 'settings');
            if (this.eaf.detected) visible.push('enfoque');
            if (this.eaf.fan_detected) visible.push('fan');
            if (this.eaf.amb_detected) visible.push('ambiente');
            if (this.eaf.detected || this.eaf.fan_detected || this.eaf.amb_detected) visible.push('vibraciones');
            if (!visible.length) {
                this.tab = null;
                return;
            }
            if (!visible.includes(this.tab)) this.tab = visible[0];
        },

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

        fanSetMode(mode) {
            this.run(app().FanSetMode(mode));
        },

        fanSetSpeed(pct) {
            const v = Math.max(1, Math.min(100, Math.round(pct)));
            this.run(app().FanSetSpeed(v));
        },

        /* Render a sensor reading with fixed decimals, or "—" when absent (null). */
        fmt(v, digits, suffix) {
            return AppLogic.fmt(v, digits, suffix);
        },

        fatalMessage() {
            return AppLogic.fatalMessage(this.hasPower);
        },

        disconnectedMessage() {
            return AppLogic.disconnectedMessage();
        },

        mountStatusText() {
            return AppLogic.mountStatusText({
                isError: this.isError,
                isDisconnected: this.isDisconnected,
                isPositionUncertain: this.isPositionUncertain,
                hasPower: this.hasPower,
            });
        },

        mountStatusClass() {
            return AppLogic.mountStatusClass({
                isError: this.isError,
                isDisconnected: this.isDisconnected,
                isPositionUncertain: this.isPositionUncertain,
            });
        },

        trackingSetDisabled() {
            return AppLogic.trackingSetDisabled(this.flags, this.selectedTracking);
        },

        /* State-dependent mount-action enablement (see AppLogic predicates). */
        homeDisabled() {
            return AppLogic.homeDisabled(this.flags);
        },

        stowDisabled() {
            return AppLogic.goToStowDisabled(this.flags);
        },

        unstowDisabled() {
            return AppLogic.unstowDisabled(this.flags, this.isHome, this.operationId);
        },

        parkDisabled() {
            return AppLogic.parkDisabled(this.flags);
        },

        unparkDisabled() {
            return AppLogic.unparkDisabled(this.flags);
        },

        stopDisabled() {
            return AppLogic.stopDisabled(this.flags);
        },

        joystickDisabled() {
            return AppLogic.moveAxisDisabled(this.flags);
        },

        slewDisabled() {
            return AppLogic.slewRelativeDisabled(this.flags);
        },

        gotoDisabled() {
            return AppLogic.gotoDisabled(this.flags, this.slewCoordValid());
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

        eafStatusText() {
            return AppLogic.eafStatusText(this.eaf);
        },

        eafStatusClass() {
            return AppLogic.eafStatusClass(this.eaf);
        },

        sensorOk(key) {
            return AppLogic.sensorOk(this.eaf, key);
        },

        sensorError() {
            return AppLogic.sensorError(this.eaf);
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

        init() {
            this.fetchStatus();
            this.fetchEAFStatus();
            this.fetchMoveSpeeds();
            this.fetchVibrationHistory();
            this.fetchMovementHistory();
            this.fetchTemperatureHistory();
            this.fetchBrightStars();
            this.fetchNina();
            setInterval(() => { this.fetchStatus(); this.fetchEAFStatus(); this.fetchMoveSpeeds(); this.fetchVibrationHistory(); this.fetchMovementHistory(); this.fetchTemperatureHistory(); }, 1000);
        }
    }
}

/* CommonJS export for the node:test harness. In the browser build `module` is undefined, so
 * this is a no-op and the inline script behaves exactly as before. */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = { mountApp: mountApp };
}
