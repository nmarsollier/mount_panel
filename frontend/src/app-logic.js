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

/* Validate the RA/DEC slew target and convert to RA hours + DEC degrees; null when invalid. */
function parseSlewTarget(t) {
    const rh = t.ra.h, rm = t.ra.m, rs = t.ra.s;
    const dd = t.dec.d, dm = t.dec.m, ds = t.dec.s;

    if (isNaN(rh) || rh < 0 || rh > 23 || isNaN(rm) || rm < 0 || rm > 59 || isNaN(rs) || rs < 0 || rs >= 60) {
        console.warn('Invalid RA — H: 0–23, M: 0–59, S: 0–59.999');
        return null;
    }
    if (isNaN(dd) || dd < -180 || dd > 180 || isNaN(dm) || dm < 0 || dm > 59 || isNaN(ds) || ds < 0 || ds >= 60) {
        console.warn('Invalid DEC — D: −180…+180, M: 0–59, S: 0–59.999');
        return null;
    }

    const raHours = rh + rm / 60 + rs / 3600;
    const absDec = Math.abs(dd) + dm / 60 + ds / 3600;
    const decDeg = dd < 0 ? -absDec : absDec;
    return { raHours: raHours, decDeg: decDeg, speed: t.speed };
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

/* Movement-control eligibility: error/disconnected/power gate the mount, not TRACKING. */
function mountStatusText(state) {
    if (state.isError) return fatalMessage(state.hasPower);
    if (state.isDisconnected) return disconnectedMessage();
    return 'Ok';
}

function mountStatusClass(state) {
    return (state.isError || state.isDisconnected) ? 'status-error' : 'status-ok';
}

/* Movement-control eligibility flags derived from the Status payload. The joystick, slew,
 * HOME/PARK/UNPARK and limit buttons are `:disabled="isError"`, so they remain enabled during
 * TRACKING (a valid MoveAxis admission state in v3, D28) and are disabled only on error. */
function statusFlags(j) {
    return {
        isParked: j.status === 'parked',
        isError: j.status === 'error',
        isDisconnected: j.status === 'disconnected',
        mountConnected: j.status !== 'disconnected',
        hasPower: j.power !== false,
        mountMoving: j.status === 'slewing',
    };
}

/* RA/DEC/LST header display with the "--:--:--" absent-value fallback. */
function statusHeader(j) {
    return {
        ra: j.ra || '--:--:--',
        dec: j.dec || '--:--:--',
        lst: j.lst || '--:--:--',
    };
}

function eafStatusText(eaf) {
    if (!eaf.detected) return 'Not detected — tap "EAF" above to connect';
    if (eaf.health === 'fault') return 'Fault — check the focuser driver';
    if (!eaf.focuser.enabled) return 'Disabled';
    if (eaf.focuser.is_moving) return 'Moving';
    return 'Ok';
}

function eafStatusClass(eaf) {
    if (!eaf.detected || eaf.health === 'fault') return 'status-error';
    if (!eaf.focuser.enabled) return 'status-warn';
    return 'status-ok';
}

function focusMoveDisabled(eaf) {
    if (!eaf.detected) return true;
    if (eaf.health === 'fault') return true;
    if (!eaf.power) return true;
    if (!eaf.focuser.enabled) return true;
    if (eaf.focuser.is_moving) return true;
    return false;
}

function focuserHeaderState(eaf) {
    if (!eaf.detected) return '—';
    if (eaf.health === 'fault') return 'Fault';
    if (!eaf.focuser.enabled) return 'Disabled';
    if (eaf.focuser.is_moving) return 'Moving';
    return 'Ok';
}

/* The firmware reports counter_valid=false after a disable, power loss or reboot. */
function focusReferenceMissing(eaf) {
    return eaf.detected && eaf.focuser.counter_valid === false;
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

const AppLogic = {
    parseLocation: parseLocation,
    parseSlewTarget: parseSlewTarget,
    fmt: fmt,
    fatalMessage: fatalMessage,
    disconnectedMessage: disconnectedMessage,
    mountStatusText: mountStatusText,
    mountStatusClass: mountStatusClass,
    statusFlags: statusFlags,
    statusHeader: statusHeader,
    eafStatusText: eafStatusText,
    eafStatusClass: eafStatusClass,
    focusMoveDisabled: focusMoveDisabled,
    focuserHeaderState: focuserHeaderState,
    focusReferenceMissing: focusReferenceMissing,
    sensorOk: sensorOk,
    sensorError: sensorError,
    joyDps: joyDps,
    joyRate: joyRate,
};

/* Browser build: expose a global; node:test: CommonJS export. */
if (typeof module !== 'undefined' && module.exports) {
    module.exports = AppLogic;
} else {
    globalThis.AppLogic = AppLogic;
}
