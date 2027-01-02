/*
 * AppLogic — pure presentation/validation helpers shared by app.js and the node:test suite.
 *
 * Behavior-preserving extraction from app.js (ASTRO01.7.5.5): the functions below are the
 * exact logic previously inlined in the Alpine `mountApp()` data object, moved verbatim so
 * they can be exercised by `node:test` without a browser, DOM or Wails binding. They take
 * their inputs as arguments and have no `this`, no `window`, no `app()` calls and no
 * dependencies. The Wails bindings, event handling and side effects remain in app.js.
 *
 * In the browser build (build.js) this file is inlined before app.js and exposes a global;
 * under node:test it is `require`d as a CommonJS module.
 */
'use strict';

/* Read and validate the location draft; null when invalid. The canonical field is
 * `elevation` (settings form, draft init, server settings and the SetLocation binding). */
function parseLocation(d) {
    const lat = parseFloat(d.lat), lon = parseFloat(d.lon), elev = parseFloat(d.elevation);
    if (isNaN(lat) || isNaN(lon) || isNaN(elev)) {
        console.warn('Location fields must be valid numbers');
        return null;
    }
    return { lat: lat, lon: lon, elev: elev };
}

/* Read and validate the guide-rate draft (sidereal fractions, e.g. 0.5 = half the
 * sidereal rate); null when invalid. The server persists the deg/s equivalent, so
 * this only checks the inputs are non-negative numbers. */
function parseGuideRates(d) {
    const ra = parseFloat(d.ra), dec = parseFloat(d.dec);
    if (isNaN(ra) || isNaN(dec) || ra < 0 || dec < 0) {
        console.warn('Guide rates must be non-negative numbers');
        return null;
    }
    return { ra: ra, dec: dec };
}

/* Tokenize a coordinate field into {sign, whole, min, sec, secFrac, decimal}
 * or null. Accepts decimal (a single number) or sexagesimal — 2–3 components
 * separated by a single colon, a single period, or one or more whitespace
 * characters, with optional whitespace around a single punctuation separator.
 * Repeated or malformed punctuation (`::`, `..`, `:.`) is rejected. A period is
 * a decimal point only where a fractional-seconds component is expected. */
function coordParts(text) {
    if (typeof text !== 'string') return null;
    const t = text.trim();
    if (!t) return null;

    // Decimal: a single number with at most one decimal point and no separators.
    const dec = /^([+-]?)(\d+(?:\.\d+)?)$/.exec(t);
    if (dec) {
        return { sign: dec[1], whole: dec[2], decimal: true };
    }

    // Sexagesimal: whole sep min [sep sec] [.frac], where sep is a single
    // punctuation (with optional surrounding whitespace) or whitespace only.
    const sex = /^([+-]?)(\d+)(?:\s*[:.]\s*|\s+)(\d+)(?:(?:\s*[:.]\s*|\s+)(\d+))?(?:\.(\d+))?$/.exec(t);
    if (!sex) return null;
    return {
        sign: sex[1],
        whole: sex[2],
        min: sex[3],
        sec: sex[4],
        secFrac: sex[5],
        decimal: false,
    };
}

/* Parse a single RA text field (hours); null when empty, malformed or out of
 * range. RA is in [0, 24) and is never silently wrapped (RA 24 is invalid). */
function parseRA(s) {
    const p = coordParts(s);
    if (!p || p.sign === '-') return null;
    if (p.decimal) {
        const h = parseFloat(p.whole);
        if (h >= 24) return null;
        return h;
    }
    const h = parseInt(p.whole, 10);
    const m = parseInt(p.min, 10);
    const sec = p.sec == null ? 0 : parseFloat(p.sec + (p.secFrac ? '.' + p.secFrac : ''));
    if (h >= 24 || m >= 60 || sec >= 60) return null;
    return h + m / 60 + sec / 3600;
}

/* Parse a single DEC text field (degrees); null when empty, malformed or out of
 * range. Signed; magnitude ≤ 90 (so minutes/seconds must be zero at the poles). */
function parseDEC(s) {
    const p = coordParts(s);
    if (!p) return null;
    if (p.decimal) {
        const d = parseFloat(p.whole);
        if (d > 90) return null;
        return p.sign === '-' ? -d : d;
    }
    const d = parseInt(p.whole, 10);
    const m = parseInt(p.min, 10);
    const sec = p.sec == null ? 0 : parseFloat(p.sec + (p.secFrac ? '.' + p.secFrac : ''));
    if (m >= 60 || sec >= 60) return null;
    const abs = d + m / 60 + sec / 3600;
    if (abs > 90) return null;
    return p.sign === '-' ? -abs : abs;
}

/* Canonical colon-separated form of a valid sexagesimal field (whole/min/sec
 * zero-padded to two digits, sign and fractional seconds preserved), or null
 * when the field is not valid sexagesimal (decimal and invalid input are left
 * untouched). */
function normalizeRA(s) {
    const p = coordParts(s);
    if (!p || p.decimal || parseRA(s) == null) return null;
    const sec = p.sec == null ? '00' : p.sec.padStart(2, '0') + (p.secFrac ? '.' + p.secFrac : '');
    return p.whole.padStart(2, '0') + ':' + p.min.padStart(2, '0') + ':' + sec;
}

function normalizeDEC(s) {
    const p = coordParts(s);
    if (!p || p.decimal || parseDEC(s) == null) return null;
    const sec = p.sec == null ? '00' : p.sec.padStart(2, '0') + (p.secFrac ? '.' + p.secFrac : '');
    return p.sign + p.whole.padStart(2, '0') + ':' + p.min.padStart(2, '0') + ':' + sec;
}

/* Render a sensor reading with fixed decimals, or "—" when absent (null). */
function fmt(v, digits, suffix) {
    if (v == null) return '—';
    return v.toFixed(digits) + suffix;
}

function fatalMessage(hasPower) {
    if (!hasPower) {
        return 'Motors unpowered — turn on the 12V switch. Movement is disabled.';
    }
    return 'Mount error — reboot required. Mount will not accept movement commands.';
}

function disconnectedMessage() {
    return 'Mount not connected — plug in and power the mount, then click "Mount" above to connect.';
}

function positionUncertainMessage() {
    return 'Position uncertain — the mechanical reference is not established. Set Home first.';
}

/* Movement-control eligibility: error/disconnected/power gate the mount, not TRACKING.
 * An uncertain mechanical reference is reported distinctly (CP5-R02/R03): the mount is
 * connected and ready, but absolute positioning cannot be trusted until the reference is
 * established. */
function mountStatusText(state) {
    if (state.isError) {
        // A real firmware error outranks the reference warning, but the reference
        // uncertainty must remain visible alongside it (CP5-R03-R01/R02).
        const msg = fatalMessage(state.hasPower);
        return state.isPositionUncertain ? msg + ' Position uncertain.' : msg;
    }
    if (state.isDisconnected) return disconnectedMessage();
    if (state.isPositionUncertain) return positionUncertainMessage();
    return 'Ok';
}

function mountStatusClass(state) {
    if (state.isError || state.isDisconnected) return 'status-error';
    if (state.isPositionUncertain) return 'status-warn';
    return 'status-ok';
}

/* Movement-control eligibility flags derived from the Status payload. `state` is the raw
 * firmware state (or "disconnected", the gateway-synthesized absent value); the per-state
 * booleans, the reference validity, the pulse-guide and manual-motion component flags are the
 * inputs the admission predicates below consume. Existing consumers keep reading isParked /
 * isError / isDisconnected / isPositionUncertain / mountConnected / hasPower / mountMoving. */
function statusFlags(j) {
    const state = j.status || 'disconnected';
    return {
        state: state,
        isReady: state === 'ready',
        isSlewing: state === 'slewing',
        isTracking: state === 'tracking',
        isParked: state === 'parked',
        isError: state === 'error',
        isDisconnected: state === 'disconnected',
        isPositionUncertain: j.position_uncertain === true,
        mountConnected: state !== 'disconnected',
        hasPower: j.power !== false,
        mountMoving: state === 'slewing',
        isGuiding: !!(j.debug && j.debug.guiding),
        isMoveAxisActive: j.move_axis_active === true,
    };
}

/* Whether the Tracking "Set" control is disabled. Stopping tracking (index 0 = "none") is a
 * safety operation: it is a no-op in REST/PARKED and is refused only during SLEWING/ERROR.
 * Starting/updating tracking (a TRACKING command) requires REST or TRACKING with a valid
 * reference, so PARKED, SLEWING and an uncertain reference disable it (CP5-R03-R01/R03). */
function trackingSetDisabled(flags, selectedTracking) {
    if (flags.isError || flags.isSlewing) return true;
    if (selectedTracking !== 0) return flags.isParked || flags.isPositionUncertain;
    return false;
}

/* ── State-dependent mount-action admission ─────────────────────────────
 * Each predicate returns true when the button must be DISABLED. They mirror the
 * firmware/gateway admission rules (motors_motion_task.c, motors_reference.c,
 * motors_park.c, motors_unpark.c, ASTRO01_AUDIT §C.4/C.6). The backend and firmware
 * stay the final authority: these only stop the UI offering an operation the mount
 * will reject, and never redefine the operation itself. */

/* HOME (SLEW_TO to the origin): REST or TRACKING with a valid reference. */
function homeDisabled(flags) {
    return !((flags.isReady || flags.isTracking) && !flags.isPositionUncertain);
}

/* GO TO STOW (stow.go): ready/tracking/parked, not moving (finite or manual), not
 * guiding, valid reference. Maintained tracking at rest is admitted. */
function goToStowDisabled(flags) {
    if (flags.isError || flags.isPositionUncertain) return true;
    if (flags.isSlewing || flags.isMoveAxisActive || flags.isGuiding) return true;
    return false;
}

/* UNSTOW (stow.go): offered only while the mount is at rest at the startup (0,0)
 * reference and no principal movement has been admitted this boot (operation_id
 * 0). Mirrors the backend admission (ready + at_home + operation_id == 0). */
function unstowDisabled(flags, isHome, operationID) {
    return !flags.isReady || !isHome || operationID !== 0;
}

/* PARK: REST / SLEWING / TRACKING (already-parked is hidden in the UI). */
function parkDisabled(flags) {
    return !(flags.isReady || flags.isSlewing || flags.isTracking);
}

/* UNPARK: PARKED only. */
function unparkDisabled(flags) {
    return !flags.isParked;
}

/* STOP: any state including ERROR (the fault-recovery control). */
function stopDisabled(flags) {
    return flags.isDisconnected;
}

/* Joystick (MOVE_AXIS): REST or TRACKING. Manual jog needs no mechanical reference,
 * so position uncertainty does not gate it (unlike finite positioning). */
function moveAxisDisabled(flags) {
    return !(flags.isReady || flags.isTracking);
}

/* Manual slew (MoveAxisBy → SLEW_TO/SLEW_AND_TRACK): REST or TRACKING + reference. */
function slewRelativeDisabled(flags) {
    return !((flags.isReady || flags.isTracking) && !flags.isPositionUncertain);
}

/* GOTO (SlewToCoordinates): REST or TRACKING + reference + valid coordinates. */
function gotoDisabled(flags, coordsValid) {
    return !((flags.isReady || flags.isTracking) && !flags.isPositionUncertain && coordsValid);
}

/* SET HOME (SET_HOME): REST only, no active fault. It clears the reference, so an
 * uncertain reference does not gate it. */
function setHomeDisabled(flags) {
    return !flags.isReady;
}

/* SET STOW: identical to SET HOME (both require confirmed rest). */
function setStowDisabled(flags) {
    return !flags.isReady;
}

/* CONFIG_LIMITS (set-from-current and clear): REST only. */
function limitsDisabled(flags) {
    return !flags.isReady;
}

/* RA/DEC/LST header display with the "--:--:--" absent-value fallback. */
function statusHeader(j) {
    return {
        ra: j.ra || '--:--:--',
        dec: j.dec || '--:--:--',
        lst: j.lst || '--:--:--',
    };
}

/* Centralized classification of the focuser's operational condition, derived
 * from the firmware-authoritative motor state (focuser.state) together with the
 * connection (detected), the fault code (health), the power rail and the driver
 * availability. Every presentation and control-admission function below routes
 * through this single decision so the fault rules live in one place. The state
 * enum is the single source for the motor's readiness; the remaining signals
 * corroborate it because a STATE snapshot is not acquired under one firmware
 * lock, so a transitional snapshot may still report the motor ready. 'power'
 * covers both an unavailable external rail and an unavailable driver (the
 * firmware reports state=error for either); 'disabled' is the voluntary
 * EN-release state; 'reference' is a ready motor whose position reference is not
 * established. */
function focuserState(eaf) {
    if (!eaf.detected) return 'disconnected';
    // A latched driver fault outranks a recoverable one (D2).
    if (eaf.health === 'fault') return 'fault';
    if (eaf.focuser.state === 'error' || eaf.health === 'power'
        || eaf.power === false || eaf.focuser.driver_ok === false) {
        return 'power';                                          // recoverable power/driver fault
    }
    if (eaf.focuser.state === 'disabled') return 'disabled';     // voluntary motor disable
    if (eaf.focuser.state === 'busy') return 'moving';
    if (eaf.focuser.counter_valid === false) return 'reference'; // ready but no position reference
    return 'ok';
}

function eafStatusText(eaf) {
    switch (focuserState(eaf)) {
        case 'disconnected': return 'Not detected — tap "EAF" above to connect';
        case 'fault': return 'Fault — check the focuser driver';
        case 'power': return 'Power / driver unavailable — check the 12 V supply';
        case 'disabled': return 'Disabled';
        case 'reference': return 'No position reference';
        case 'moving': return 'Moving';
        default: return 'Ok';
    }
}

function eafStatusClass(eaf) {
    switch (focuserState(eaf)) {
        case 'disconnected':
        case 'fault':
        case 'power':
            return 'status-error';
        case 'disabled':
        case 'reference':
            return 'status-warn';
        default:
            return 'status-ok';
    }
}

function focuserHeaderState(eaf) {
    switch (focuserState(eaf)) {
        case 'disconnected': return '—';
        case 'fault': return 'Fault';
        case 'power': return 'Power';
        case 'disabled': return 'Disabled';
        case 'reference': return 'No reference';
        case 'moving': return 'Moving';
        default: return 'Ok';
    }
}

/* Movement admission: any non-operational state blocks motion, so a move is
 * never offered while the motor is not ready or the reference is unknown. */
function focusMoveDisabled(eaf) {
    return focuserState(eaf) !== 'ok';
}

/* The ENABLE/DISABLE toggle: DISABLE is always available (a safe operation),
 * while ENABLE — the enable *intent* — is offered only from the genuine
 * voluntary-disabled operational state (focuserState === 'disabled'). A
 * transitional snapshot that reports state=disabled together with a power or
 * driver fault is not a real disable, so ENABLE must not be offered. */
function focusEnableDisabled(eaf) {
    if (!eaf.detected) return true;
    if (eaf.focuser.enabled) return false; // the button shows DISABLE → safe
    return focuserState(eaf) !== 'disabled';
}

/* The reference is re-established by ENABLE, which is offered only from the
 * voluntary-disabled operational state. During a power or driver fault the
 * recovery action is different (restore power / reboot), so the banner must not
 * recommend an unavailable ENABLE there. */
function focusReferenceMissing(eaf) {
    return focuserState(eaf) === 'disabled';
}

function sensorOk(eaf, key) {
    if (key === 'ambiente') return eaf.amb_detected && eaf.environment.ambient_c != null;
    if (key === 'espejo') return eaf.fan_detected && eaf.mirror.mirror_c != null;
    if (key === 'vibracion') return eaf.amb_detected && eaf.vibration.error == null;
    return false;
}

function sensorError(eaf) {
    if (!eaf.amb_detected) {
        return 'Not detected — tap "AMB" above to connect';
    }
    const errs = [];
    if (eaf.environment.error) errs.push(eaf.environment.error);
    if (eaf.vibration.error) errs.push(eaf.vibration.error);
    return errs.join(' · ');
}

/* Joystick rate selection: the speed ladder index maps to a deg/s setpoint. */
function joyDps(moveSpeeds, joySpeed) {
    return moveSpeeds[joySpeed] || 0;
}

function joyRate(dir, dps) {
    return dir * dps;
}

/* Active-configuration presentation label (MOUNT v6). The active configuration
 * is read-only firmware state; the selected startup policy is rendered by the
 * interactive selector, not this helper. "none" (at rest) and the absent value
 * both render as the em dash, matching the application's "no value" convention. */
function activeConfigLabel(v) {
    if (v === 'fine') return 'Fine';
    if (v === 'high') return 'High';
    return '—';
}

/* ── NINA framing send (NINA01) ────────────────────────────────────────
 * Pure helpers for the Send-to-NINA action: target resolution and instance
 * labeling. Discovery and the HTTP request live in the Go binding; these only
 * decide what to enable and how to present it. */

/* Resolve the NINA send target from the discovered instances, the selected
 * destination endpoint and whether a star is selected. endpoint is null when
 * the action must be disabled. */
function ninaTarget(instances, selected, hasStar) {
    if (!hasStar) return { mode: 'no-star', endpoint: null };
    if (!instances || instances.length === 0) return { mode: 'disabled', endpoint: null };
    if (instances.length === 1) return { mode: 'direct', endpoint: instances[0].endpoint };
    if (selected && instances.some(i => i.endpoint === selected)) {
        return { mode: 'select', endpoint: selected };
    }
    return { mode: 'select', endpoint: null };
}

/* Base label for one instance: connected camera name, else profile @ endpoint,
 * else the bare endpoint. */
function ninaBaseLabel(inst) {
    if (inst.camera_name) return inst.camera_name;
    if (inst.profile_name) return inst.profile_name + ' @ ' + inst.endpoint;
    return inst.endpoint;
}

/* Instance label with duplicate-name disambiguation: when another instance
 * yields the same base label, append the endpoint. */
function ninaInstanceLabel(inst, all) {
    const base = ninaBaseLabel(inst);
    const clash = (all || []).some(o => o !== inst && ninaBaseLabel(o) === base);
    return clash ? base + ' — ' + inst.endpoint : base;
}

/* ── Dual Scope Alignment (NINA02) ────────────────────────────────────
 * Pure display/validation helpers for the Dual Scope panel. The transform,
 * calibration, profile persistence and object resolution all live in Go; these
 * only format values and decide what the UI offers. */

/* Render J2000 RA in degrees as sexagesimal "HH:MM:SS.ss". Integer centiseconds
 * of time with proper carry: seconds never reach 60.00 and hours never reach 24. */
function formatRADegrees(deg) {
    if (deg == null || isNaN(deg)) return '--:--:--';
    let cs = Math.round(deg / 15 * 360000);
    const h = Math.floor(cs / 360000); cs -= h * 360000;
    const m = Math.floor(cs / 6000);   cs -= m * 6000;
    const s = cs / 100;
    return pad2(h % 24) + ':' + pad2(m) + ':' + s.toFixed(2).padStart(5, '0');
}

/* Render J2000 Dec in degrees as sexagesimal "±DD:MM:SS.ss" (same carry rules). */
function formatDecDegrees(deg) {
    if (deg == null || isNaN(deg)) return '--:--:--';
    const sign = deg < 0 ? '-' : '+';
    let cs = Math.round(Math.abs(deg) * 360000); // centi-arcseconds
    const d = Math.floor(cs / 360000); cs -= d * 360000;
    const m = Math.floor(cs / 6000);   cs -= m * 6000;
    const s = cs / 100;
    return sign + pad2(d) + ':' + pad2(m) + ':' + s.toFixed(2).padStart(5, '0');
}

/* Render a signed decimal-degree geographic coordinate as "DD° MM.mm′ H", where H is the
 * hemisphere letter (N/S for latitude, E/W for longitude). Integer degrees plus decimal
 * minutes to two places, with proper carry so the minutes never read 60.00. */
function formatGeoCoord(deg, pos, neg) {
    if (deg == null || isNaN(deg)) return '—';
    const hemi = deg < 0 ? neg : pos;
    const total = Math.round(Math.abs(deg) * 6000); // hundredths of an arc-minute
    const d = Math.floor(total / 6000);
    const m = total % 6000;                          // 0..5999 hundredths of a minute
    return d + '° ' + pad2(Math.floor(m / 100)) + '.' + pad2(m % 100) + '′ ' + hemi;
}

function formatLat(deg) { return formatGeoCoord(deg, 'N', 'S'); }
function formatLon(deg) { return formatGeoCoord(deg, 'E', 'W'); }

function pad2(n) {
    return String(n).padStart(2, '0');
}

/* Two dual-scope instance selections must both be present and distinct. */
function distinctInstances(main, guide) {
    return !!main && !!guide && main !== guide;
}

/* Mirror of the Go dual_scope identity match: the camera is the physical optical
 * configuration and must match whenever both are known; the stable profile ID
 * (else the profile name) must match too. */
function instrumentMatches(instrument, instance) {
    if (instrument.camera_name && instance.camera_name !== instrument.camera_name) {
        return false;
    }
    if (instrument.profile_id) {
        return instance.profile_id === instrument.profile_id;
    }
    return instrument.profile_name && instance.profile_name === instrument.profile_name;
}

/* Map a saved instrument identity to a uniquely-matching discovered instance's
 * endpoint, or null when there is no match or the match is ambiguous. */
function dualScopeRestore(mainInstrument, guideInstrument, instances) {
    const resolve = (instrument) => {
        if (!instrument) return null;
        const hits = (instances || []).filter(i => instrumentMatches(instrument, i));
        return hits.length === 1 ? hits[0].endpoint : null;
    };
    return { main: resolve(mainInstrument), guide: resolve(guideInstrument) };
}

/* Map an object-search error to a concise, user-facing message. */
function dualScopeSearchError(err) {
    const msg = err ? String(err) : '';
    if (msg.indexOf('not found') !== -1) return 'Object not found';
    if (msg.indexOf('ambiguous') !== -1) return 'Ambiguous object name';
    if (msg.indexOf('name required') !== -1) return 'Enter an object name';
    return 'Search failed';
}

const AppLogic = {
    parseLocation: parseLocation,
    parseGuideRates: parseGuideRates,
    parseRA: parseRA,
    parseDEC: parseDEC,
    normalizeRA: normalizeRA,
    normalizeDEC: normalizeDEC,
    fmt: fmt,
    fatalMessage: fatalMessage,
    disconnectedMessage: disconnectedMessage,
    mountStatusText: mountStatusText,
    mountStatusClass: mountStatusClass,
    statusFlags: statusFlags,
    statusHeader: statusHeader,
    trackingSetDisabled: trackingSetDisabled,
    homeDisabled: homeDisabled,
    goToStowDisabled: goToStowDisabled,
    unstowDisabled: unstowDisabled,
    parkDisabled: parkDisabled,
    unparkDisabled: unparkDisabled,
    stopDisabled: stopDisabled,
    moveAxisDisabled: moveAxisDisabled,
    slewRelativeDisabled: slewRelativeDisabled,
    gotoDisabled: gotoDisabled,
    setHomeDisabled: setHomeDisabled,
    setStowDisabled: setStowDisabled,
    limitsDisabled: limitsDisabled,
    eafStatusText: eafStatusText,
    eafStatusClass: eafStatusClass,
    focuserState: focuserState,
    focusMoveDisabled: focusMoveDisabled,
    focusEnableDisabled: focusEnableDisabled,
    focuserHeaderState: focuserHeaderState,
    focusReferenceMissing: focusReferenceMissing,
    sensorOk: sensorOk,
    sensorError: sensorError,
    joyDps: joyDps,
    joyRate: joyRate,
    activeConfigLabel: activeConfigLabel,
    ninaTarget: ninaTarget,
    ninaInstanceLabel: ninaInstanceLabel,
    formatRADegrees: formatRADegrees,
    formatDecDegrees: formatDecDegrees,
    formatLat: formatLat,
    formatLon: formatLon,
    distinctInstances: distinctInstances,
    instrumentMatches: instrumentMatches,
    dualScopeRestore: dualScopeRestore,
    dualScopeSearchError: dualScopeSearchError,
};

/* Browser build: expose a global; node:test: CommonJS export. */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = AppLogic;
} else {
    globalThis.AppLogic = AppLogic;
}
