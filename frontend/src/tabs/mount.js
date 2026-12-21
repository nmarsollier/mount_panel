'use strict';

/* Mount tab: mount actions (HOME/STOW/UNSTOW/PARK/UNPARK/STOP), tracking and motion-policy
 * selection, the Move Axis / Manual Slew joysticks, and the mount admission predicates. Holds
 * the mount-tab UI state (speed ladder, tracking selector, slew degrees); the mount status and
 * flags it reads are shared state owned by app.js. A factory returns fresh state per component
 * instance, so instances never share mutable state. */
function mountTab() {
    const app = () => window.go.ui.App;

    return {
        slew: {degrees: 5},
        joySpeed: -1,        // index into moveSpeeds; set to fastest once fetched
        moveSpeeds: [],      // deg/s ladder, from capabilities
        // The manual-speed ladder is the gateway-owned deg/s ladder (mount.capabilities.go
        // moveAxisPresets): 2x/8x/32x/128x/256x/512x/1024x/2048x/4096x sidereal plus the
        // fixed 2/2.5/3/3.5/4 deg/s rates, filtered to HighVelocityDps. speedLabels
        // parallels moveAxisPresets index-for-index (presentation only); the actual deg/s
        // rate is moveSpeeds[i].
        speedLabels: ['2×', '8×', '32×', '128×', '256×', '2 °/s', '512×', '2.5 °/s', '3 °/s', '3.5 °/s', '4 °/s', '1024×', '2048×', '4096×'],
        selectedTracking: null,
        trackingOptions: ['none', 'sidereal', 'lunar', 'solar'],
        joyRates: {ra: 0, dec: 0},

        stop() {
            this.run(app().Stop());
        },
        home() {
            this.run(app().Home());
        },
        goToStow() {
            this.run(app().GoToStow());
        },
        unstow() {
            this.run(app().Unstow());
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

        /* Label for a MoveAxis ladder index (presentation only). */
        speedLabel(i) {
            return this.speedLabels[i] || '—';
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
    };
}

/* Browser: expose a global; node:test: CommonJS export (mirrors app-logic.js). */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = mountTab;
} else {
    globalThis.mountTab = mountTab;
}
