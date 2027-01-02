'use strict';

/* Default (unavailable) MOUNT v6 motion telemetry. The authoritative status
 * replaces it; a failed acquisition falls back to it so stale telemetry is never
 * retained. A fresh object per call avoids shared mutable state across instances. */
function defaultMotion() {
    return {selected_policy: '', active_config: '', ra_limited_dps: 0, dec_limited_dps: 0, ra_exec_dps: 0, dec_exec_dps: 0};
}

/* Resolve one tab mixin. The browser build inlines each tab file before this one and exposes
 * it as a global (globalThis.<name>Tab); under node:test each is a CommonJS module. */
function tabMixin(name) {
    if (typeof module !== 'undefined' && module.exports) {
        return require('./tabs/' + name + '.js');
    }
    return globalThis[name + 'Tab'];
}

const createMountTab = tabMixin('mount');
const createPecTab = tabMixin('pec');
const createSettingsTab = tabMixin('settings');
const createFocuserTab = tabMixin('focuser');
const createFanTab = tabMixin('fan');
const createEnvironmentTab = tabMixin('environment');
const createStatisticsTab = tabMixin('statistics');
const createToolsTab = tabMixin('tools');

function mountApp() {
    // Wails exposes the Go App binding at window.go.<package>.<Struct>.
    const app = () => window.go.ui.App;

    /* Shared shell: reactive device/status state, device connections, status polling and tab
     * navigation. Tab-specific handlers and local UI state live in the tab mixins merged
     * below, so the whole object is a single Alpine component with one source of truth. */
    const shared = {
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
        mountTime: '--',
        serverTracking: 'none',
        isParked: false,
        isHome: false,
        operationId: 0,
        eaf: {detected: false, power: false, health: 'unknown',
              focuser: {counter_steps: 0, counter_valid: true, state: 'ready', is_moving: false, enabled: true, driver_ok: true},
              fan: {mode: 'off', power: false, speed: 0, rpm: null},
              mirror: {error: null, mirror_c: null},
              environment: {error: null, ambient_c: null, humidity_pct: null, dew_point_c: null},
              vibration: {error: null, rms_total: null, accel_peak_total: null, vel_rms_total: null, vel_peak_total: null, iso_zone: null},
              orientation: {error: null, pitch_deg: null, roll_deg: null, ax_g: null, ay_g: null, az_g: null}},
        mountMoving: false,
        pendingDisconnect: null,  // { device, label } while a disconnect confirmation is open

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
                    // settingsDraft/guideDraft live in the settings mixin.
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

                // selectedTracking/trackingOptions live in the mount mixin.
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

        /* Render a sensor reading with fixed decimals, or "—" when absent (null). */
        fmt(v, digits, suffix) {
            return AppLogic.fmt(v, digits, suffix);
        },

        /* Header location: decimal degrees rendered as degrees + decimal minutes with the
         * N/S (latitude) and E/W (longitude) hemisphere indicator. */
        formatLat(deg) {
            return AppLogic.formatLat(deg);
        },
        formatLon(deg) {
            return AppLogic.formatLon(deg);
        },

        /* Move to the first visible tab when the active one's device disconnects.
         * Statistics is available when any of the three accessory devices is
         * connected (its temperature chart aggregates all three); the vibration
         * chart inside it remains gated on AMB. Nina is always visible (first
         * tab), so the list is never empty. PEC is mount-owned, so it is only
         * shown while a mount is connected. */
        normalizeTab() {
            const visible = [];
            visible.push('tools');
            if (this.mountConnected) visible.push('principal', 'pec', 'settings');
            if (this.eaf.detected) visible.push('enfoque');
            if (this.eaf.fan_detected) visible.push('fan');
            if (this.eaf.amb_detected) visible.push('ambiente');
            if (this.eaf.detected || this.eaf.fan_detected || this.eaf.amb_detected) visible.push('vibraciones');
            if (!visible.includes(this.tab)) this.tab = visible[0];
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
            this.fetchDualScopeConfig();
            this.fetchPecStatus();
            this.fetchPecModels();
            this.fetchPecRuntime();
            setInterval(() => { this.fetchStatus(); this.fetchEAFStatus(); this.fetchMoveSpeeds(); this.fetchVibrationHistory(); this.fetchMovementHistory(); this.fetchTemperatureHistory(); this.fetchPecStatus(); this.fetchPecModels(); this.fetchPecRuntime(); }, 1000);
        },
    };

    return Object.assign(
        shared,
        createMountTab(),
        createPecTab(),
        createSettingsTab(),
        createFocuserTab(),
        createFanTab(),
        createEnvironmentTab(),
        createStatisticsTab(),
        createToolsTab(),
    );
}

/* CommonJS export for the node:test harness. In the browser build `module` is undefined, so
 * this is a no-op and the inline script behaves exactly as before. */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = { mountApp: mountApp };
}
