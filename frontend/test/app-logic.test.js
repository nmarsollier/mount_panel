'use strict';

// node:test coverage for the extracted pure frontend logic (frontend/src/app-logic.js).
// No browser, DOM, Wails binding or dependencies are required: the functions under test are
// the exact production helpers app.js delegates to, so these assert the real behaviour.
const { test } = require('node:test');
const assert = require('node:assert/strict');

const AppLogic = require('../src/app-logic.js');

/* Minimal EAF state fixture matching the shape app.js reads. */
function eaf(overrides) {
    return Object.assign({
        detected: true,
        power: true,
        health: 'ok',
        amb_detected: true,
        fan_detected: true,
        focuser: { counter_steps: 0, counter_valid: true, state: 'ready', is_moving: false, enabled: true, driver_ok: true },
        fan: { mode: 'off', power: false, speed: 0, rpm: null },
        mirror: { error: null, mirror_c: null },
        environment: { error: null, ambient_c: null, humidity_pct: null, dew_point_c: null },
        vibration: { error: null, rms_total: null },
        orientation: {},
    }, overrides);
}

/* A complete focuser view with the authoritative fields, for overriding one
 * field while keeping the others at their defaults. */
function focuser(overrides) {
    return Object.assign({
        counter_steps: 0,
        counter_valid: true,
        state: 'ready',
        is_moving: false,
        enabled: true,
        driver_ok: true,
    }, overrides);
}

// ── settings validation ───────────────────────────────────────────────

// The canonical production field is `elevation` (settings form, draft init, server settings and
// the SetLocation binding); parseLocation reads it directly (no alias or fallback field).

test('parseLocation accepts a valid numeric draft', () => {
    assert.deepStrictEqual(
        AppLogic.parseLocation({ lat: '-32.89', lon: '-68.83', elevation: '800' }),
        { lat: -32.89, lon: -68.83, elev: 800 });
});

test('parseLocation accepts an explicit valid-zero elevation', () => {
    assert.deepStrictEqual(
        AppLogic.parseLocation({ lat: 0, lon: 0, elevation: 0 }),
        { lat: 0, lon: 0, elev: 0 });
});

test('parseLocation rejects any non-numeric field', () => {
    assert.strictEqual(AppLogic.parseLocation({ lat: 'x', lon: '0', elevation: '0' }), null);
    assert.strictEqual(AppLogic.parseLocation({ lat: '0', lon: '', elevation: '0' }), null);
    assert.strictEqual(AppLogic.parseLocation({ lat: '0', lon: '0', elevation: 'abc' }), null);
});

test('parseLocation rejects a missing elevation field', () => {
    // d.elevation is undefined → parseFloat(undefined) is NaN → invalid.
    assert.strictEqual(AppLogic.parseLocation({ lat: '0', lon: '0' }), null);
});

test('parseGuideRates accepts valid sidereal fractions', () => {
    assert.deepStrictEqual(AppLogic.parseGuideRates({ ra: '0.5', dec: '1' }), { ra: 0.5, dec: 1 });
    assert.deepStrictEqual(AppLogic.parseGuideRates({ ra: 0, dec: 0 }), { ra: 0, dec: 0 });
});

test('parseGuideRates rejects non-numeric or negative fields', () => {
    assert.strictEqual(AppLogic.parseGuideRates({ ra: 'x', dec: '0.5' }), null);
    assert.strictEqual(AppLogic.parseGuideRates({ ra: '0.5', dec: '' }), null);
    assert.strictEqual(AppLogic.parseGuideRates({ ra: '-0.5', dec: '0.5' }), null);
    assert.strictEqual(AppLogic.parseGuideRates({ ra: '0.5', dec: '-1' }), null);
    assert.strictEqual(AppLogic.parseGuideRates({ ra: '0.5' }), null);
});

// ── slew target (GOTO input) validation ───────────────────────────────

// The single-field grammar: decimal (a single number) or sexagesimal with
// colon / period / whitespace separators (see the CP0 design grammar).
const close = (a, b) => assert.ok(Math.abs(a - b) < 1e-9, `${a} ≈ ${b}`);

test('parseRA accepts decimal hours and colon sexagesimal', () => {
    assert.strictEqual(AppLogic.parseRA('6.5'), 6.5);
    assert.strictEqual(AppLogic.parseRA('6'), 6);
    assert.strictEqual(AppLogic.parseRA('06:30:00'), 6.5);
    assert.strictEqual(AppLogic.parseRA('06:30'), 6.5);
    assert.strictEqual(AppLogic.parseRA('00:00:00'), 0);
    close(AppLogic.parseRA('06:30:15'), 6 + 30 / 60 + 15 / 3600);
    close(AppLogic.parseRA('23:59:59.999'), 23 + 59 / 60 + 59.999 / 3600);
});

test('parseRA accepts period and whitespace separators (period disambiguation)', () => {
    close(AppLogic.parseRA('05.35.17'), 5 + 35 / 60 + 17 / 3600);
    close(AppLogic.parseRA('05 35 17'), 5 + 35 / 60 + 17 / 3600);
    close(AppLogic.parseRA('5  35  17'), 5 + 35 / 60 + 17 / 3600);
    close(AppLogic.parseRA('05.35:17'), 5 + 35 / 60 + 17 / 3600);
    assert.strictEqual(AppLogic.parseRA('5.5'), 5.5);   // single period → decimal
    assert.strictEqual(AppLogic.parseRA('5.35'), 5.35); // single period → decimal, not 5h35m
    close(AppLogic.parseRA('05.35.17.25'), 5 + 35 / 60 + 17.25 / 3600);
    close(AppLogic.parseRA('05:35:17.25'), 5 + 35 / 60 + 17.25 / 3600);
});

test('parseRA rejects out-of-range, signed and malformed input', () => {
    assert.strictEqual(AppLogic.parseRA('24'), null);
    assert.strictEqual(AppLogic.parseRA('24:00:00'), null);
    assert.strictEqual(AppLogic.parseRA('-6'), null);
    assert.strictEqual(AppLogic.parseRA('-6:30'), null);
    assert.strictEqual(AppLogic.parseRA('6:60'), null);
    assert.strictEqual(AppLogic.parseRA('6:30:60'), null);
    assert.strictEqual(AppLogic.parseRA('6:30:00:00'), null);
    assert.strictEqual(AppLogic.parseRA('6.5.'), null);
    assert.strictEqual(AppLogic.parseRA('1.2.3.4.5'), null);
    assert.strictEqual(AppLogic.parseRA(''), null);
    assert.strictEqual(AppLogic.parseRA('abc'), null);
});

test('parseDEC accepts decimal degrees and signed sexagesimal', () => {
    assert.strictEqual(AppLogic.parseDEC('-60.5'), -60.5);
    assert.strictEqual(AppLogic.parseDEC('+10.25'), 10.25);
    assert.strictEqual(AppLogic.parseDEC('0'), 0);
    assert.strictEqual(AppLogic.parseDEC('-60:30:00'), -60.5);
    assert.strictEqual(AppLogic.parseDEC('+10:15'), 10.25);
    close(AppLogic.parseDEC('-0:30:00'), -0.5);
    close(AppLogic.parseDEC('-60:30:15'), -(60 + 30 / 60 + 15 / 3600));
});

test('parseDEC accepts period/whitespace separators and fractional seconds', () => {
    close(AppLogic.parseDEC('-05.23.28'), -(5 + 23 / 60 + 28 / 3600));
    close(AppLogic.parseDEC('-00 23 28'), -(0 + 23 / 60 + 28 / 3600));
    assert.strictEqual(AppLogic.parseDEC('5.5'), 5.5);  // single period → decimal
    assert.strictEqual(AppLogic.parseDEC('-5.5'), -5.5);
    close(AppLogic.parseDEC('-5.23.28.5'), -(5 + 23 / 60 + 28.5 / 3600));
});

test('coordinate parser rejects repeated/malformed punctuation separators', () => {
    assert.strictEqual(AppLogic.parseRA('05::35:17'), null);
    assert.strictEqual(AppLogic.parseRA('05..35.17'), null);
    assert.strictEqual(AppLogic.parseRA('05:.:35:17'), null);
    assert.strictEqual(AppLogic.parseRA('05 . . 35'), null);
    assert.strictEqual(AppLogic.parseDEC('-05::23:28'), null);
    assert.strictEqual(AppLogic.parseDEC('-05..23.28'), null);
    assert.strictEqual(AppLogic.parseDEC('05:.:35:17'), null);
});

test('coordinate parser accepts optional whitespace around a single punctuation separator', () => {
    close(AppLogic.parseRA('05 : 35 : 17'), 5 + 35 / 60 + 17 / 3600);
    close(AppLogic.parseRA('05: 35: 17'), 5 + 35 / 60 + 17 / 3600);
    close(AppLogic.parseDEC('-05 : 23 : 28'), -(5 + 23 / 60 + 28 / 3600));
    assert.strictEqual(AppLogic.normalizeRA('05 : 35 : 17'), '05:35:17');
});

test('parseDEC enforces the ±90 range and zero min/sec at the poles', () => {
    assert.strictEqual(AppLogic.parseDEC('90'), 90);
    assert.strictEqual(AppLogic.parseDEC('-90'), -90);
    assert.strictEqual(AppLogic.parseDEC('90:00:00'), 90);
    assert.strictEqual(AppLogic.parseDEC('-90:00:00'), -90);
    assert.strictEqual(AppLogic.parseDEC('90:00:01'), null); // seconds at the pole
    assert.strictEqual(AppLogic.parseDEC('90:30:00'), null); // minutes at the pole
    assert.strictEqual(AppLogic.parseDEC('91'), null);
    assert.strictEqual(AppLogic.parseDEC('-91'), null);
    assert.strictEqual(AppLogic.parseDEC('90.5'), null);
    assert.strictEqual(AppLogic.parseDEC('180'), null);
    assert.strictEqual(AppLogic.parseDEC('-180'), null);
    assert.strictEqual(AppLogic.parseDEC('0:60'), null);
    assert.strictEqual(AppLogic.parseDEC('0:30:60'), null);
    assert.strictEqual(AppLogic.parseDEC(''), null);
    assert.strictEqual(AppLogic.parseDEC('abc'), null);
});

// ── coordinate normalization ──────────────────────────────────────────

test('normalizeRA canonicalizes valid sexagesimal to colon notation', () => {
    assert.strictEqual(AppLogic.normalizeRA('5  35  17'), '05:35:17');
    assert.strictEqual(AppLogic.normalizeRA('05.35.17'), '05:35:17');
    assert.strictEqual(AppLogic.normalizeRA('05 35 17'), '05:35:17');
    assert.strictEqual(AppLogic.normalizeRA('05.35:17'), '05:35:17');
    assert.strictEqual(AppLogic.normalizeRA('05:35:17.25'), '05:35:17.25');
    assert.strictEqual(AppLogic.normalizeRA('05.35.17.25'), '05:35:17.25');
});

test('normalizeDEC preserves the sign (incl. negative zero) and fractional seconds', () => {
    assert.strictEqual(AppLogic.normalizeDEC('-05.23.28'), '-05:23:28');
    assert.strictEqual(AppLogic.normalizeDEC('-00 23 28'), '-00:23:28');
    assert.strictEqual(AppLogic.normalizeDEC('5 35 17'), '05:35:17');
    assert.strictEqual(AppLogic.normalizeDEC('05:35:17.25'), '05:35:17.25');
});

test('normalize leaves decimal and invalid input untouched (returns null)', () => {
    assert.strictEqual(AppLogic.normalizeRA('5.5'), null);       // decimal preserved
    assert.strictEqual(AppLogic.normalizeDEC('-5.5'), null);     // decimal preserved
    assert.strictEqual(AppLogic.normalizeRA('24:00:00'), null);  // out-of-range not repaired
    assert.strictEqual(AppLogic.normalizeDEC('91:00:00'), null);
    assert.strictEqual(AppLogic.normalizeRA(''), null);
});

// ── astronomical status presentation ──────────────────────────────────

test('fmt renders the absent value as an em dash', () => {
    assert.strictEqual(AppLogic.fmt(null, 2, '°'), '—');
});

test('fmt renders fixed decimals with a suffix', () => {
    assert.strictEqual(AppLogic.fmt(1.2345, 2, '°'), '1.23°');
});

// ── movement control eligibility (TRACKING must not disable movement) ─

test('movement controls stay enabled during TRACKING (a valid MoveAxis/SLEW admission state)', () => {
    // TRACKING admits MoveAxis and finite positioning, so it must not read as error or as
    // "slewing" (the finite-positioning flag); the joystick/slew/HOME remain enabled there.
    assert.strictEqual(AppLogic.statusFlags({ status: 'tracking', power: true }).isError, false);
    assert.strictEqual(AppLogic.statusFlags({ status: 'tracking', power: true }).mountMoving, false);
});

test('movement controls are disabled on error, enabled otherwise', () => {
    assert.strictEqual(AppLogic.statusFlags({ status: 'error', power: true }).isError, true);
    assert.strictEqual(AppLogic.statusFlags({ status: 'ready', power: true }).isError, false);
    assert.strictEqual(AppLogic.statusFlags({ status: 'parked', power: true }).isParked, true);
    assert.strictEqual(AppLogic.statusFlags({ status: 'disconnected' }).isDisconnected, true);
    assert.strictEqual(AppLogic.statusFlags({ status: 'disconnected' }).mountConnected, false);
});

test('statusFlags derives hasPower and mountMoving from the payload', () => {
    assert.strictEqual(AppLogic.statusFlags({ status: 'ready', power: false }).hasPower, false);
    assert.strictEqual(AppLogic.statusFlags({ status: 'ready', power: true }).hasPower, true);
    assert.strictEqual(AppLogic.statusFlags({ status: 'slewing', power: true }).mountMoving, true);
});

test('statusHeader falls back to the absent-value marker for RA/DEC/LST', () => {
    assert.deepStrictEqual(
        AppLogic.statusHeader({ ra: '06:00:00', dec: '-60:00:00', lst: '02:00:00' }),
        { ra: '06:00:00', dec: '-60:00:00', lst: '02:00:00' });
    assert.deepStrictEqual(
        AppLogic.statusHeader({}),
        { ra: '--:--:--', dec: '--:--:--', lst: '--:--:--' });
    assert.deepStrictEqual(
        AppLogic.statusHeader({ ra: null, dec: '', lst: undefined }),
        { ra: '--:--:--', dec: '--:--:--', lst: '--:--:--' });
});

test('mount status reports the fatal message on error (powered)', () => {
    assert.strictEqual(
        AppLogic.mountStatusText({ isError: true, isDisconnected: false, hasPower: true }),
        'Mount error — reboot required. Mount will not accept movement commands.');
});

test('mount status reports the unpowered message on error without power', () => {
    assert.strictEqual(
        AppLogic.mountStatusText({ isError: true, isDisconnected: false, hasPower: false }),
        'Motors unpowered — turn on the 12V switch. Movement is disabled.');
});

test('mount status reports the disconnect message', () => {
    assert.strictEqual(
        AppLogic.mountStatusText({ isError: false, isDisconnected: true, hasPower: true }),
        'Mount not connected — plug in and power the mount, then click "Mount" above to connect.');
    assert.strictEqual(
        AppLogic.mountStatusClass({ isError: false, isDisconnected: true }),
        'status-error');
});

test('mount status reports the position-uncertain message and warning class', () => {
    const state = { isError: false, isDisconnected: false, isPositionUncertain: true, hasPower: true };
    assert.strictEqual(
        AppLogic.mountStatusText(state),
        'Position uncertain — the mechanical reference is not established. Set Home first.');
    assert.strictEqual(AppLogic.mountStatusClass(state), 'status-warn');
    // A ready mount with a valid reference stays Ok.
    assert.strictEqual(
        AppLogic.mountStatusText({ isError: false, isDisconnected: false, isPositionUncertain: false, hasPower: true }),
        'Ok');
    assert.strictEqual(
        AppLogic.mountStatusClass({ isError: false, isDisconnected: false, isPositionUncertain: false }),
        'status-ok');
});

test('statusFlags derives isPositionUncertain from the payload', () => {
    assert.strictEqual(AppLogic.statusFlags({ status: 'ready', power: true, position_uncertain: true }).isPositionUncertain, true);
    assert.strictEqual(AppLogic.statusFlags({ status: 'ready', power: true, position_uncertain: false }).isPositionUncertain, false);
    assert.strictEqual(AppLogic.statusFlags({ status: 'ready', power: true }).isPositionUncertain, false);
});

test('mount status keeps the error outranking the reference warning but shows both', () => {
    const state = { isError: true, isDisconnected: false, isPositionUncertain: true, hasPower: true };
    assert.strictEqual(
        AppLogic.mountStatusText(state),
        'Mount error — reboot required. Mount will not accept movement commands. Position uncertain.');
    // The class stays error, never downgraded to the warning class.
    assert.strictEqual(AppLogic.mountStatusClass(state), 'status-error');
    // Unpowered error + uncertain reference preserves the power message too.
    assert.strictEqual(
        AppLogic.mountStatusText({ isError: true, isDisconnected: false, isPositionUncertain: true, hasPower: false }),
        'Motors unpowered — turn on the 12V switch. Movement is disabled. Position uncertain.');
});

test('tracking set control is gated on error/slewing and, for start, on parked/uncertain', () => {
    // Error blocks regardless of mode.
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'error' }), 1), true);
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'error' }), 0), true);
    // SLEWING rejects both start and stop.
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'slewing' }), 1), true);
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'slewing' }), 0), true);
    // Starting tracking (index != 0) needs a valid reference and a non-parked state.
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'ready', position_uncertain: true }), 1), true);
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'parked' }), 1), true);
    // Stopping (0) is a safety no-op: allowed while uncertain and while parked.
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'ready', position_uncertain: true }), 0), false);
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'parked' }), 0), false);
    // Valid reference and Ok allow both; TRACKING allows start (an update).
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'ready' }), 1), false);
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'ready' }), 0), false);
    assert.strictEqual(AppLogic.trackingSetDisabled(mflags({ status: 'tracking' }), 1), false);
});

// ── State-dependent mount-action admission ────────────────────────────

/* A mount Status-derived flags fixture (defaults: ready, powered, referenced, idle). */
function mflags(overrides) {
    return AppLogic.statusFlags(Object.assign({
        status: 'ready',
        power: true,
        position_uncertain: false,
        debug: { guiding: false },
        move_axis_active: false,
    }, overrides));
}

test('statusFlags derives the raw state and the movement component flags', () => {
    const f = AppLogic.statusFlags({
        status: 'tracking', power: true, position_uncertain: false,
        debug: { guiding: true }, move_axis_active: true,
    });
    assert.strictEqual(f.state, 'tracking');
    assert.strictEqual(f.isTracking, true);
    assert.strictEqual(f.isReady, false);
    assert.strictEqual(f.isGuiding, true);
    assert.strictEqual(f.isMoveAxisActive, true);
    assert.strictEqual(f.mountConnected, true);
    assert.strictEqual(f.isDisconnected, false);
});

test('per-state admission matrix matches the firmware rules', () => {
    // predicate -> { ready, slewing, tracking, parked, error } disabled values.
    const matrix = {
        homeDisabled: [false, true, false, true, true],
        goToStowDisabled: [false, true, false, false, true],
        parkDisabled: [false, false, false, true, true],
        unparkDisabled: [true, true, true, false, true],
        stopDisabled: [false, false, false, false, false],
        moveAxisDisabled: [false, true, false, true, true],
        slewRelativeDisabled: [false, true, false, true, true],
        setHomeDisabled: [false, true, true, true, true],
        setStowDisabled: [false, true, true, true, true],
        limitsDisabled: [false, true, true, true, true],
    };
    const states = ['ready', 'slewing', 'tracking', 'parked', 'error'];
    for (const [pred, expected] of Object.entries(matrix)) {
        states.forEach((state, i) => {
            assert.strictEqual(AppLogic[pred](mflags({ status: state })), expected[i],
                `${pred} in ${state} must be ${expected[i] ? 'disabled' : 'enabled'}`);
        });
    }
});

test('HOME and relative slew are gated on position uncertainty; manual jog is not', () => {
    const uncertain = mflags({ status: 'ready', position_uncertain: true });
    assert.strictEqual(AppLogic.homeDisabled(uncertain), true);
    assert.strictEqual(AppLogic.slewRelativeDisabled(uncertain), true);
    // Manual continuous motion needs no mechanical reference.
    assert.strictEqual(AppLogic.moveAxisDisabled(uncertain), false);
});

test('GO TO STOW blocks active manual motion and pulse guide', () => {
    assert.strictEqual(AppLogic.goToStowDisabled(mflags({ status: 'ready', debug: { guiding: true } })), true);
    assert.strictEqual(AppLogic.goToStowDisabled(mflags({ status: 'tracking', move_axis_active: true })), true);
    // Maintained tracking at rest is admitted.
    assert.strictEqual(AppLogic.goToStowDisabled(mflags({ status: 'tracking' })), false);
});

test('UNSTOW is offered only at rest at the startup (at_home) reference', () => {
    const ready = AppLogic.statusFlags({ status: 'ready', power: true });
    assert.strictEqual(AppLogic.unstowDisabled(ready, true, 0), false);   // ready + at_home + op 0
    assert.strictEqual(AppLogic.unstowDisabled(ready, false, 0), true);   // not at the startup reference
    assert.strictEqual(AppLogic.unstowDisabled(ready, true, 5), true);    // movement already occurred
    const slewing = AppLogic.statusFlags({ status: 'slewing', power: true });
    assert.strictEqual(AppLogic.unstowDisabled(slewing, true, 0), true);  // not at rest
    const disconnected = AppLogic.statusFlags({ status: 'disconnected' });
    assert.strictEqual(AppLogic.unstowDisabled(disconnected, true, 0), true);
});

test('STOP stays enabled during ERROR and disabled only when disconnected', () => {
    assert.strictEqual(AppLogic.stopDisabled(mflags({ status: 'error' })), false);
    assert.strictEqual(AppLogic.stopDisabled(mflags({ status: 'slewing' })), false);
    assert.strictEqual(AppLogic.stopDisabled(AppLogic.statusFlags({ status: 'disconnected' })), true);
});

test('GOTO additionally requires valid coordinates', () => {
    const f = mflags({ status: 'ready' });
    assert.strictEqual(AppLogic.gotoDisabled(f, true), false);
    assert.strictEqual(AppLogic.gotoDisabled(f, false), true);
    assert.strictEqual(AppLogic.gotoDisabled(mflags({ status: 'slewing' }), true), true);
});

// ── joystick handling ─────────────────────────────────────────────────

test('joyDps maps the ladder index to a deg/s setpoint with a zero fallback', () => {
    assert.strictEqual(AppLogic.joyDps([0.5, 1.0, 2.0], 2), 2.0);
    assert.strictEqual(AppLogic.joyDps([0.5, 1.0, 2.0], -1), 0);
    assert.strictEqual(AppLogic.joyDps([], 0), 0);
});

test('joyRate applies the direction sign', () => {
    assert.strictEqual(AppLogic.joyRate(1, 2.0), 2.0);
    assert.strictEqual(AppLogic.joyRate(-1, 2.0), -2.0);
});

// ── mountApp handlers (actual production, mocked Wails binding) ──────

// Instantiate the real mountApp() with a mocked window.go.ui.App. Returns the instance and a
// `calls` map recording every binding invocation as an array of argument tuples.
function mountAppHarness(bindings) {
    const calls = {};
    const app = {};
    for (const name of Object.keys(bindings)) {
        calls[name] = [];
        app[name] = (...args) => {
            calls[name].push(args);
            return (bindings[name] || (() => Promise.resolve()))(...args);
        };
    }
    global.window = { go: { ui: { App: app } } };
    global.AppLogic = AppLogic; // app.js resolves the bare AppLogic from the global scope
    const { mountApp } = require('../src/app.js');
    return { mount: mountApp(), calls };
}

test('mountApp composes shared state with every tab mixin', () => {
    const a = mountAppHarness({}).mount;
    // Shared shell: state, polling, connections, navigation.
    assert.strictEqual(typeof a.run, 'function');
    assert.strictEqual(typeof a.fetchStatus, 'function');
    assert.strictEqual(typeof a.fetchEAFStatus, 'function');
    assert.strictEqual(typeof a.normalizeTab, 'function');
    assert.strictEqual(a.tab, null);
    assert.strictEqual(a.mountConnected, false);
    // Each tab contributes its handlers and local state.
    assert.strictEqual(typeof a.home, 'function');                 // mount
    assert.deepStrictEqual(a.trackingOptions, ['none', 'sidereal', 'lunar', 'solar']);
    assert.strictEqual(typeof a.updateSettings, 'function');       // settings
    assert.strictEqual(typeof a.focusMove, 'function');            // focuser
    assert.strictEqual(typeof a.fanSetMode, 'function');           // fan
    assert.strictEqual(typeof a.sensorOk, 'function');             // environment
    assert.strictEqual(typeof a.vibPoints, 'function');            // statistics
    assert.deepStrictEqual(a.moveHistory, { intervals: [] });
    assert.strictEqual(typeof a.sendToNina, 'function');           // tools
    assert.strictEqual(typeof a.gotoDisabled, 'function');
});

test('joyStart/joyStop invoke the Wails MoveAxisSpeed binding with the computed rates', () => {
    const h = mountAppHarness({ MoveAxisSpeed: () => Promise.resolve() });
    const a = h.mount;
    a.moveSpeeds = [0.5, 1.0, 2.0];
    a.joySpeed = 2; // 2.0 °/s (joyRates defaults to {ra:0, dec:0})

    a.joyStart('ra', 1);
    assert.deepStrictEqual(a.joyRates, { ra: 2.0, dec: 0 });
    assert.deepStrictEqual(h.calls.MoveAxisSpeed, [[2.0, 0]]);

    a.joyStart('dec', -1);
    assert.deepStrictEqual(a.joyRates, { ra: 2.0, dec: -2.0 });
    assert.deepStrictEqual(h.calls.MoveAxisSpeed, [[2.0, 0], [2.0, -2.0]]);

    a.joyStop('ra'); // release RA only: DEC keeps its rate
    assert.deepStrictEqual(a.joyRates, { ra: 0, dec: -2.0 });
    assert.deepStrictEqual(h.calls.MoveAxisSpeed, [[2.0, 0], [2.0, -2.0], [0, -2.0]]);

    a.joyStop('dec'); // release DEC
    assert.deepStrictEqual(a.joyRates, { ra: 0, dec: 0 });
    assert.deepStrictEqual(h.calls.MoveAxisSpeed, [[2.0, 0], [2.0, -2.0], [0, -2.0], [0, 0]]);
});

// ── E535 regression (settings draft ↔ save-location handler) ─────────

// A flush of the promise chain (SetLocation → settingsDirty=false → fetchStatus → fetchEAFStatus)
// so the post-save state is observable in the async test.
const flush = () => new Promise(resolve => setImmediate(resolve));

test('E535 regression: a valid settings draft must parse and save via the handler', async () => {
    const h = mountAppHarness({
        SetLocation: () => Promise.resolve(),
        Status: () => Promise.resolve({}),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;

    // The production form binds settingsDraft.elevation (index.html); the save handler
    // updateSettings() reads it through locationDraft() → parseLocation().
    a.settingsDraft = { lat: -32.89, lon: -68.83, elevation: 800 };
    a.settingsDirty = true;

    // E535 regression guard: parseLocation must read the canonical `elevation` field, so a
    // valid draft parses and the save reaches the binding. (It previously read `d.elev`, so a
    // valid draft returned null and the save never ran.)
    assert.notStrictEqual(a.locationDraft(), null, 'E535: a valid elevation draft must parse');
    a.updateSettings();
    await flush();
    assert.strictEqual(h.calls.SetLocation.length, 1, 'E535: SetLocation must be invoked once');
    assert.deepStrictEqual(h.calls.SetLocation[0], [-32.89, -68.83, 800], 'E535: SetLocation arguments');
    assert.strictEqual(a.settingsDirty, false, 'E535: settingsDirty must clear after a save');
});

test('E535 regression: a valid-zero draft must also parse and save', async () => {
    const h = mountAppHarness({
        SetLocation: () => Promise.resolve(),
        Status: () => Promise.resolve({}),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;
    a.settingsDraft = { lat: 0, lon: 0, elevation: 0 };
    a.settingsDirty = true;

    assert.notStrictEqual(a.locationDraft(), null, 'E535: a valid-zero elevation draft must parse');
    a.updateSettings();
    await flush();
    assert.strictEqual(h.calls.SetLocation.length, 1, 'E535: valid-zero SetLocation must be invoked');
    assert.deepStrictEqual(h.calls.SetLocation[0], [0, 0, 0], 'E535: valid-zero SetLocation arguments');
    assert.strictEqual(a.settingsDirty, false, 'E535: settingsDirty must clear after a save');
});

// ── Slew to Coordinates: single validation/movement path (UI04.1) ─────

test('slewCoordValid is true only when both fields parse', () => {
    const h = mountAppHarness({});
    const a = h.mount;
    a.slewTarget = { ra: '06:30:00', dec: '-60:30:00' };
    assert.strictEqual(a.slewCoordValid(), true);
    a.slewTarget = { ra: '24:00:00', dec: '0' };
    assert.strictEqual(a.slewCoordValid(), false);
    a.slewTarget = { ra: '6.5', dec: '181' };
    assert.strictEqual(a.slewCoordValid(), false);
});

test('doSlewToCoordinates invokes SlewTo with RA hours and DEC degrees', async () => {
    const h = mountAppHarness({
        SlewTo: () => Promise.resolve(),
        Status: () => Promise.resolve({}),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;
    a.slewTarget = { ra: '06:30:00', dec: '-60:30:00' };
    a.doSlewToCoordinates();
    await flush();
    assert.strictEqual(h.calls.SlewTo.length, 1);
    assert.deepStrictEqual(h.calls.SlewTo[0], [6.5, -60.5]);
});

test('doSlewToCoordinates does not slew on invalid coordinates', async () => {
    const h = mountAppHarness({
        SlewTo: () => Promise.resolve(),
        Status: () => Promise.resolve({}),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;
    a.slewTarget = { ra: '24:00:00', dec: '0' };
    a.doSlewToCoordinates();
    await flush();
    assert.strictEqual(h.calls.SlewTo.length, 0);
});

test('normalizeSlewField normalizes sexagesimal and leaves decimal/invalid', () => {
    const h = mountAppHarness({});
    const a = h.mount;
    a.slewTarget = { ra: '5 35 17', dec: '-00 23 28' };
    a.normalizeSlewField('ra');
    a.normalizeSlewField('dec');
    assert.strictEqual(a.slewTarget.ra, '05:35:17');
    assert.strictEqual(a.slewTarget.dec, '-00:23:28');
    a.slewTarget = { ra: '5.5', dec: '91:00:00' };
    a.normalizeSlewField('ra');
    a.normalizeSlewField('dec');
    assert.strictEqual(a.slewTarget.ra, '5.5');        // decimal preserved
    assert.strictEqual(a.slewTarget.dec, '91:00:00');  // out-of-range not repaired
});

test('doSlewToCoordinates normalizes both fields before slewing', async () => {
    const h = mountAppHarness({
        SlewTo: () => Promise.resolve(),
        Status: () => Promise.resolve({}),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;
    a.slewTarget = { ra: '5 35 17', dec: '-60 30 00' };
    a.doSlewToCoordinates();
    await flush();
    assert.strictEqual(h.calls.SlewTo.length, 1);
    assert.deepStrictEqual(h.calls.SlewTo[0], [5 + 35 / 60 + 17 / 3600, -(60 + 30 / 60)]);
    assert.strictEqual(a.slewTarget.ra, '05:35:17');
    assert.strictEqual(a.slewTarget.dec, '-60:30:00');
});

// ── UI01: disconnect confirmation ─────────────────────────────────────

test('UI01: disconnect requires confirmation; connect is immediate', () => {
    const h = mountAppHarness({
        ConnectMount: () => Promise.resolve(),
        DisconnectMount: () => Promise.resolve(),
        Status: () => Promise.resolve({}),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;

    // Connected: toggle opens the confirmation and does not disconnect yet.
    a.mountConnected = true;
    a.toggleMount();
    assert.deepStrictEqual(a.pendingDisconnect, { device: 'mount', label: 'Mount' });
    assert.strictEqual(h.calls.DisconnectMount.length, 0);

    // Cancel clears the confirmation without disconnecting.
    a.cancelDisconnect();
    assert.strictEqual(a.pendingDisconnect, null);
    assert.strictEqual(h.calls.DisconnectMount.length, 0);

    // Confirm performs the disconnect and clears the confirmation.
    a.toggleMount();
    a.doDisconnect();
    assert.strictEqual(a.pendingDisconnect, null);
    assert.strictEqual(h.calls.DisconnectMount.length, 1);

    // Disconnected: toggle connects immediately, no confirmation.
    a.mountConnected = false;
    a.toggleMount();
    assert.strictEqual(a.pendingDisconnect, null);
    assert.strictEqual(h.calls.ConnectMount.length, 1);
});

// ── AST06: bright-star selector ───────────────────────────────────────

const sirius = { name: 'Sirius', ra: '06:45:08.92', dec: '-16:42:58.00', mag: -1.46, alt: 62.4, side: 'W' };

test('AST06: selecting a star populates coordinates without initiating motion', () => {
    const h = mountAppHarness({
        SlewTo: () => Promise.resolve(),
        Status: () => Promise.resolve({}),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;
    a.brightStars = [sirius];
    a.selectedStar = 'Sirius';

    a.selectStar();
    assert.strictEqual(a.slewTarget.ra, '06:45:08.92');
    assert.strictEqual(a.slewTarget.dec, '-16:42:58.00');
    assert.strictEqual(h.calls.SlewTo.length, 0); // selecting never moves
});

test('AST06: refreshing the list preserves manually entered coordinates', async () => {
    const h = mountAppHarness({
        BrightStars: () => Promise.resolve([sirius]),
        Status: () => Promise.resolve({}),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;
    a.slewTarget = { ra: '05:00:00', dec: '-20:00:00' }; // manually entered

    a.fetchBrightStars();
    await flush();
    assert.strictEqual(a.brightStars.length, 1);
    assert.strictEqual(a.slewTarget.ra, '05:00:00');  // preserved
    assert.strictEqual(a.slewTarget.dec, '-20:00:00');
    assert.strictEqual(a.selectedStar, '');           // no auto-selection
});

// ── focuser / EAF event and error handling ────────────────────────────

test('eafStatusText reflects detection, fault, disabled and moving', () => {
    assert.strictEqual(AppLogic.eafStatusText(eaf({ detected: false })), 'Not detected — tap "EAF" above to connect');
    assert.strictEqual(AppLogic.eafStatusText(eaf({ health: 'fault' })), 'Fault — check the focuser driver');
    assert.strictEqual(AppLogic.eafStatusText(eaf({ focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) })), 'Disabled');
    assert.strictEqual(AppLogic.eafStatusText(eaf({ focuser: focuser({ state: 'busy', is_moving: true }) })), 'Moving');
    assert.strictEqual(AppLogic.eafStatusText(eaf()), 'Ok');
});

test('focusMoveDisabled gates on detection, fault, power, disable and motion', () => {
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ detected: false })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ health: 'fault' })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ power: false })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ focuser: focuser({ state: 'busy', is_moving: true }) })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf()), false);
});

test('focusReferenceMissing only in the voluntary-disabled state', () => {
    // counter_valid=false alone is not enough: a power fault also invalidates the
    // reference but must not recommend the (unavailable) ENABLE recovery.
    assert.strictEqual(AppLogic.focusReferenceMissing(eaf({ focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) })), true);
    assert.strictEqual(AppLogic.focusReferenceMissing(eaf({ focuser: focuser({ state: 'ready', counter_valid: false }) })), false);
    assert.strictEqual(AppLogic.focusReferenceMissing(eaf({ power: false, focuser: focuser({ state: 'error', counter_valid: false }) })), false);
    assert.strictEqual(AppLogic.focusReferenceMissing(eaf({ detected: false, focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) })), false);
});

test('sensorOk keys map to the correct availability conditions', () => {
    // Availability requires the value to be present (not null), except vibration which is
    // ok when the error is absent.
    assert.strictEqual(AppLogic.sensorOk(eaf({ environment: { ambient_c: 20.0 } }), 'ambiente'), true);
    assert.strictEqual(AppLogic.sensorOk(eaf(), 'ambiente'), false); // ambient_c null
    assert.strictEqual(AppLogic.sensorOk(eaf({ mirror: { mirror_c: 15.0 } }), 'espejo'), true);
    assert.strictEqual(AppLogic.sensorOk(eaf(), 'espejo'), false);   // mirror_c null
    assert.strictEqual(AppLogic.sensorOk(eaf(), 'vibracion'), true); // error null
    assert.strictEqual(AppLogic.sensorOk(eaf({ vibration: { error: 'x' } }), 'vibracion'), false);
    assert.strictEqual(AppLogic.sensorOk(eaf(), 'unknown'), false);
});

test('sensorError joins the environment and vibration errors', () => {
    assert.strictEqual(AppLogic.sensorError(eaf({ amb_detected: false })), 'Not detected — tap "AMB" above to connect');
    assert.strictEqual(
        AppLogic.sensorError(eaf({ environment: { error: 'env-err' }, vibration: { error: 'vib-err' } })),
        'env-err · vib-err');
    assert.strictEqual(AppLogic.sensorError(eaf()), '');
});

// ── Temperature chart path generation (R01: M/L segments, no bridge) ────────

// Count the M and L command letters in an SVG path data string. Coordinates are
// numeric (digits, '.', '-'), so the command letters are the only alphabetic
// characters and can be counted directly.
function pathCommands(d) {
    return {
        m: (d.match(/M/g) || []).length,
        l: (d.match(/L/g) || []).length,
    };
}

// A fresh mountApp instance with a fixed temperature window for path tests.
function tempPathHarness(samples) {
    const h = mountAppHarness({});
    const a = h.mount;
    a.tempHistory = { samples };
    return a;
}

function sample(ageMs, values) {
    return Object.assign({ ts_ms: Date.now() - ageMs }, values);
}

test('tempPath joins contiguous valid samples with L commands', () => {
    const a = tempPathHarness([
        sample(4000, { ambient_c: 18 }),
        sample(3000, { ambient_c: 19 }),
        sample(2000, { ambient_c: 20 }),
    ]);
    const cmd = pathCommands(a.tempPath('ambient_c'));
    assert.strictEqual(cmd.m, 1, 'one contiguous segment → one M');
    assert.strictEqual(cmd.l, 2, 'three valid samples → two L');
});

test('tempPath starts a new segment after a null gap', () => {
    const a = tempPathHarness([
        sample(4000, { ambient_c: 18 }),
        sample(3000, { ambient_c: null }),
        sample(2000, { ambient_c: 20 }),
    ]);
    const cmd = pathCommands(a.tempPath('ambient_c'));
    assert.strictEqual(cmd.m, 2, 'a null gap breaks the segment into two M commands');
    assert.strictEqual(cmd.l, 0, 'two single-point segments have no L commands');
});

test('tempPath handles multiple gaps', () => {
    const a = tempPathHarness([
        sample(6000, { ambient_c: 18 }),
        sample(5000, { ambient_c: 19 }), // segment 1: M L
        sample(4000, { ambient_c: null }), // gap
        sample(3000, { ambient_c: 20 }), // segment 2: M
        sample(2000, { ambient_c: null }), // gap
        sample(1000, { ambient_c: null }), // gap
        sample(0, { ambient_c: 21 }), // segment 3: M
    ]);
    const cmd = pathCommands(a.tempPath('ambient_c'));
    assert.strictEqual(cmd.m, 3, 'three contiguous runs → three M commands');
    assert.strictEqual(cmd.l, 1, 'only the first two-point run contributes an L');
});

test('tempPath preserves zero and negative values', () => {
    const a = tempPathHarness([
        sample(3000, { ambient_c: 0 }),
        sample(2000, { ambient_c: -5 }),
    ]);
    const d = a.tempPath('ambient_c');
    const cmd = pathCommands(d);
    assert.strictEqual(cmd.m, 1, 'zero and negative are valid, contiguous samples');
    assert.strictEqual(cmd.l, 1, 'two valid samples join with an L');
    assert.ok(!d.includes('NaN') && !d.includes('undefined'), 'coordinates must be finite');
});

test('tempPath returns an empty path when every sample is null', () => {
    const a = tempPathHarness([
        sample(2000, { ambient_c: null }),
        sample(1000, { ambient_c: null }),
    ]);
    assert.strictEqual(a.tempPath('ambient_c'), '');
});

// ── Focuser operational state (frontend correction) ─────────────────────────

// Assert the five frontend functions agree for one eaf state.
function assertFocuser(eafState, expected) {
    assert.strictEqual(AppLogic.eafStatusText(eafState), expected.text);
    assert.strictEqual(AppLogic.eafStatusClass(eafState), expected.cls);
    assert.strictEqual(AppLogic.focuserHeaderState(eafState), expected.header);
    assert.strictEqual(AppLogic.focusMoveDisabled(eafState), expected.moveDisabled);
    assert.strictEqual(AppLogic.focusEnableDisabled(eafState), expected.enableDisabled);
}

test('focuser operational state: normal', () => {
    assertFocuser(eaf(), {
        text: 'Ok', cls: 'status-ok', header: 'Ok', moveDisabled: false, enableDisabled: false,
    });
});

test('focuser operational state: connected with power=false', () => {
    assertFocuser(eaf({ power: false }), {
        text: 'Power / driver unavailable — check the 12 V supply', cls: 'status-error', header: 'Power',
        moveDisabled: true, enableDisabled: false, // enabled=true → DISABLE remains available
    });
});

test('focuser operational state: startup without external power', () => {
    // The authoritative state=error (from a power loss at startup) drives the
    // classification; the power rail corroborates it.
    assertFocuser(eaf({ power: false, focuser: focuser({ state: 'error' }) }), {
        text: 'Power / driver unavailable — check the 12 V supply', cls: 'status-error', header: 'Power',
        moveDisabled: true, enableDisabled: false,
    });
});

test('focuser operational state: connected with health="power"', () => {
    assertFocuser(eaf({ health: 'power' }), {
        text: 'Power / driver unavailable — check the 12 V supply', cls: 'status-error', header: 'Power',
        moveDisabled: true, enableDisabled: false,
    });
});

test('focuser operational state: startup with unavailable driver', () => {
    assertFocuser(eaf({ focuser: focuser({ driver_ok: false }) }), {
        text: 'Power / driver unavailable — check the 12 V supply', cls: 'status-error', header: 'Power',
        moveDisabled: true, enableDisabled: false,
    });
});

test('focuser operational state: firmware error state (failed operation)', () => {
    // A failed operation leaves the motor in state=error; the UI reports the
    // recoverable power fault and blocks movement.
    assertFocuser(eaf({ focuser: focuser({ state: 'error', driver_ok: true }) }), {
        text: 'Power / driver unavailable — check the 12 V supply', cls: 'status-error', header: 'Power',
        moveDisabled: true, enableDisabled: false,
    });
});

test('focuser operational state: latched motor fault', () => {
    assertFocuser(eaf({ health: 'fault' }), {
        text: 'Fault — check the focuser driver', cls: 'status-error', header: 'Fault',
        moveDisabled: true, enableDisabled: false,
    });
});

test('focuser operational state: latched fault outranks the authoritative error', () => {
    // state=error plus a latched fault reports the reboot-only fault, not power.
    assertFocuser(eaf({ health: 'fault', focuser: focuser({ state: 'error' }) }), {
        text: 'Fault — check the focuser driver', cls: 'status-error', header: 'Fault',
        moveDisabled: true, enableDisabled: false,
    });
});

test('focuser operational state: disabled motor with valid power', () => {
    assertFocuser(eaf({ focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) }), {
        text: 'Disabled', cls: 'status-warn', header: 'Disabled',
        moveDisabled: true, enableDisabled: false, // ENABLE is legitimately available
    });
});

test('focuser operational state: invalid position reference is not operational OK', () => {
    // A ready motor with no position reference must not report Ok.
    const st = eaf({ focuser: focuser({ counter_valid: false }) });
    assert.strictEqual(AppLogic.focuserState(st), 'reference');
    assert.strictEqual(AppLogic.focusMoveDisabled(st), true);
    assert.strictEqual(AppLogic.focusEnableDisabled(st), false); // enabled=true → DISABLE available
});

test('focuser operational state: power restoration', () => {
    // Fault state first, then the same fields restored.
    const faulted = eaf({ power: false, health: 'power' });
    assert.strictEqual(AppLogic.focuserState(faulted), 'power');
    const recovered = eaf({ power: true, health: 'ok', focuser: focuser({ driver_ok: true, counter_valid: true }) });
    assertFocuser(recovered, {
        text: 'Ok', cls: 'status-ok', header: 'Ok', moveDisabled: false, enableDisabled: false,
    });
});

test('focuser operational state: independent thermal sensor fault', () => {
    // A DS18B20 fault alone must not disable the motor.
    assertFocuser(eaf({ focuser: focuser({ sensor_fault: true }) }), {
        text: 'Ok', cls: 'status-ok', header: 'Ok', moveDisabled: false, enableDisabled: false,
    });
});

test('focuser operational state: simultaneous motor and thermal faults', () => {
    // Both reported independently: the motor fault drives the status; the thermal
    // fault is a separate field.
    const st = eaf({ power: false, health: 'power', focuser: focuser({ sensor_fault: true }) });
    assert.strictEqual(AppLogic.focuserState(st), 'power');
    assert.strictEqual(AppLogic.focusMoveDisabled(st), true);
    assert.strictEqual(st.focuser.sensor_fault, true);
});

test('focuser ENABLE is blocked while the motor hardware is unavailable', () => {
    // enabled=false and the motor in error → ENABLE must not be offered.
    const st = eaf({ power: false, health: 'power', focuser: focuser({ state: 'error', enabled: false }) });
    assert.strictEqual(AppLogic.focusEnableDisabled(st), true);
    // Voluntary disable with valid power → ENABLE is offered (recovery is supported).
    const disabled = eaf({ focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) });
    assert.strictEqual(AppLogic.focusEnableDisabled(disabled), false);
    // DISABLE remains available even during a fault (enabled=true).
    const faultedEnabled = eaf({ power: false, health: 'power' });
    assert.strictEqual(AppLogic.focusEnableDisabled(faultedEnabled), false);
});

test('transitional snapshots: ENABLE and reference recovery follow the centralized state', () => {
    // A transitional snapshot reporting state=disabled together with a fault
    // signal is not a genuine voluntary disable: ENABLE is not offered and the
    // ENABLE-based reference-recovery banner is hidden.
    const cases = [
        ['power=false', eaf({ power: false, focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) })],
        ['health=power', eaf({ health: 'power', focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) })],
        ['health=fault', eaf({ health: 'fault', focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) })],
        ['driver_ok=false', eaf({ focuser: focuser({ state: 'disabled', enabled: false, driver_ok: false }) })],
    ];
    for (const [name, st] of cases) {
        assert.strictEqual(AppLogic.focusEnableDisabled(st), true, `${name}: ENABLE must be blocked`);
        assert.strictEqual(AppLogic.focusReferenceMissing(st), false, `${name}: no reference-recovery banner`);
    }
});

test('transitional snapshots: genuine voluntary disable offers ENABLE and reference recovery', () => {
    const st = eaf({ focuser: focuser({ state: 'disabled', enabled: false, counter_valid: false }) });
    assert.strictEqual(AppLogic.focusEnableDisabled(st), false);
    assert.strictEqual(AppLogic.focusReferenceMissing(st), true);
});

test('R05: a failed status acquisition does not keep a stale operational snapshot', async () => {
    const h = mountAppHarness({
        EAFStatus: () => Promise.reject(new Error('bridge down')),
        Status: () => Promise.resolve({}),
    });
    const a = h.mount;
    // Seed an operational snapshot; the next acquisition fails.
    a.eaf = {
        detected: true, power: true, health: 'ok',
        focuser: { counter_steps: 0, counter_valid: true, state: 'ready', is_moving: false, enabled: true, driver_ok: true },
    };
    a.fetchEAFStatus();
    await flush();
    assert.strictEqual(a.eaf.detected, false, 'a failed acquisition must mark the focuser undetected');
    assert.strictEqual(AppLogic.focuserState(a.eaf), 'disconnected');
});

// ── Fine/High policy + active configuration presentation (MOUNT v6) ──────

test('activeConfigLabel maps the firmware vocabulary', () => {
    assert.strictEqual(AppLogic.activeConfigLabel('fine'), 'Fine');
    assert.strictEqual(AppLogic.activeConfigLabel('high'), 'High');
    // "none" (at rest) renders as the absent-value marker: no active configuration.
    assert.strictEqual(AppLogic.activeConfigLabel('none'), '—');
    assert.strictEqual(AppLogic.activeConfigLabel(''), '—');
});

test('selected policy and active configuration stay distinct', () => {
    // Selecting High while a Fine session is active reports the policy (High) via the
    // selector value and the active configuration (Fine) independently — never conflated.
    const h = mountAppHarness({});
    const a = h.mount;
    a.motion = {selected_policy: 'high', active_config: 'fine'};
    assert.strictEqual(a.policyValue(), 1);            // selected: High
    assert.strictEqual(a.activeConfigLabel(), 'Fine'); // active: Fine
});

test('policyValue maps the authoritative selected policy, unknown stays unknown', () => {
    const h = mountAppHarness({});
    const a = h.mount;
    a.motion.selected_policy = 'fine';
    assert.strictEqual(a.policyValue(), 0);
    a.motion.selected_policy = 'high';
    assert.strictEqual(a.policyValue(), 1);
    // An unknown/unavailable policy is never presented as a confirmed Fine (0).
    a.motion.selected_policy = '';
    assert.strictEqual(a.policyValue(), '');
    a.motion.selected_policy = 'bogus';
    assert.strictEqual(a.policyValue(), '');
});

test('selectPolicy invokes the SelectPolicy binding with the parsed policy value', async () => {
    const h = mountAppHarness({
        SelectPolicy: () => Promise.resolve(),
        Status: () => Promise.resolve({}),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;
    a.selectPolicy(1);
    await flush();
    assert.strictEqual(h.calls.SelectPolicy.length, 1);
    assert.deepStrictEqual(h.calls.SelectPolicy[0], [1]);

    a.selectPolicy('0');
    await flush();
    assert.strictEqual(h.calls.SelectPolicy.length, 2);
    assert.deepStrictEqual(h.calls.SelectPolicy[1], [0]);
});

test('policy selector is disabled when disconnected or the policy is unavailable', () => {
    const h = mountAppHarness({});
    const a = h.mount;
    a.motion.selected_policy = 'fine';
    a.flags = AppLogic.statusFlags({ status: 'ready', power: true });
    assert.strictEqual(a.policyDisabled(), false);
    // The selector remains usable during active motion (tracking).
    a.flags = AppLogic.statusFlags({ status: 'tracking', power: true });
    assert.strictEqual(a.policyDisabled(), false);
    a.flags = AppLogic.statusFlags({ status: 'disconnected' });
    assert.strictEqual(a.policyDisabled(), true);
    // An authoritative policy unavailable also disables the selector.
    a.flags = AppLogic.statusFlags({ status: 'ready', power: true });
    a.motion.selected_policy = '';
    assert.strictEqual(a.policyDisabled(), true);
});

test('a failed status acquisition resets motion telemetry to unavailable', async () => {
    const h = mountAppHarness({
        Status: () => Promise.reject(new Error('bridge down')),
        EAFStatus: () => Promise.resolve({}),
    });
    const a = h.mount;
    a.motion = {selected_policy: 'high', active_config: 'fine', ra_limited_dps: 0.004, dec_limited_dps: 0, ra_exec_dps: 0.003, dec_exec_dps: 0};

    a.fetchStatus();
    await flush();
    assert.strictEqual(a.motion.selected_policy, '');
    assert.strictEqual(a.motion.active_config, '');
    assert.strictEqual(a.motion.ra_limited_dps, 0);
    assert.strictEqual(a.motion.ra_exec_dps, 0);
});

// ── NINA framing send (NINA01) ────────────────────────────────────────

const ninaInstance = (endpoint, camera_name = '') => ({ endpoint, camera_name, profile_name: '', connected: !!camera_name });

test('ninaTarget resolves disabled/direct/select/no-star', () => {
    assert.deepStrictEqual(AppLogic.ninaTarget([], '', true), { mode: 'disabled', endpoint: null });
    assert.deepStrictEqual(
        AppLogic.ninaTarget([ninaInstance('http://127.0.0.1:1888')], '', true),
        { mode: 'direct', endpoint: 'http://127.0.0.1:1888' });

    const two = [ninaInstance('http://127.0.0.1:1888'), ninaInstance('http://127.0.0.1:1889')];
    assert.deepStrictEqual(AppLogic.ninaTarget(two, '', true), { mode: 'select', endpoint: null });
    assert.deepStrictEqual(AppLogic.ninaTarget(two, 'http://127.0.0.1:1889', true), { mode: 'select', endpoint: 'http://127.0.0.1:1889' });
    assert.deepStrictEqual(AppLogic.ninaTarget(two, 'http://127.0.0.1:1890', true), { mode: 'select', endpoint: null });

    assert.deepStrictEqual(AppLogic.ninaTarget([ninaInstance('http://127.0.0.1:1888')], '', false), { mode: 'no-star', endpoint: null });
});

test('ninaInstanceLabel uses the connected camera name and falls back to profile then endpoint', () => {
    assert.strictEqual(
        AppLogic.ninaInstanceLabel({ endpoint: 'http://127.0.0.1:1888', camera_name: 'ASI2600', profile_name: 'P' }, []),
        'ASI2600');
    assert.strictEqual(
        AppLogic.ninaInstanceLabel({ endpoint: 'http://127.0.0.1:1888', camera_name: '', profile_name: 'P' }, []),
        'P @ http://127.0.0.1:1888');
    assert.strictEqual(
        AppLogic.ninaInstanceLabel({ endpoint: 'http://127.0.0.1:1888', camera_name: '', profile_name: '' }, []),
        'http://127.0.0.1:1888');
});

test('ninaInstanceLabel disambiguates duplicate labels with the endpoint', () => {
    const dup = [
        { endpoint: 'http://127.0.0.1:1888', camera_name: 'ASI2600', profile_name: '' },
        { endpoint: 'http://127.0.0.1:1889', camera_name: 'ASI2600', profile_name: '' },
    ];
    assert.strictEqual(AppLogic.ninaInstanceLabel(dup[0], dup), 'ASI2600 — http://127.0.0.1:1888');
    assert.strictEqual(AppLogic.ninaInstanceLabel(dup[1], dup), 'ASI2600 — http://127.0.0.1:1889');
});

test('NINA: selectStar captures the J2000 coordinates without initiating motion', () => {
    const h = mountAppHarness({});
    const a = h.mount;
    const s = { name: 'Sirius', ra: '06:45:08.92', dec: '-16:42:58.00', mag: -1.46, alt: 62.4, side: 'W', ra_j2000_deg: 101.2871667, dec_j2000_deg: -16.71611 };
    a.brightStars = [s];
    a.selectedStar = 'Sirius';

    a.selectStar();
    assert.deepStrictEqual(a.selectedStarJ2000, { ra: 101.2871667, dec: -16.71611 });
    assert.deepStrictEqual(a.slewTarget, { ra: '06:45:08.92', dec: '-16:42:58.00' });
});

test('NINA: sendToNina re-discovers and sends J2000 coordinates to the resolved instance', async () => {
    const h = mountAppHarness({
        NinaDiscover: () => Promise.resolve([ninaInstance('http://127.0.0.1:1888', 'ASI2600')]),
        NinaSendFraming: () => Promise.resolve(),
    });
    const a = h.mount;
    a.nina.instances = [ninaInstance('http://127.0.0.1:1888', 'ASI2600')];
    a.selectedStarJ2000 = { ra: 101.2871667, dec: -16.71611 };

    assert.strictEqual(a.sendToNinaDisabled(), false);
    a.sendToNina();
    await flush();
    assert.strictEqual(h.calls.NinaSendFraming.length, 1);
    assert.deepStrictEqual(h.calls.NinaSendFraming[0], ['http://127.0.0.1:1888', 101.2871667, -16.71611]);
    assert.strictEqual(a.nina.busy, false);
});

test('NINA: sendToNina does not send when the endpoint is no longer a N.I.N.A. instance', async () => {
    const h = mountAppHarness({
        NinaDiscover: () => Promise.resolve([]),
        NinaSendFraming: () => Promise.resolve(),
    });
    const a = h.mount;
    a.nina.instances = [ninaInstance('http://127.0.0.1:1888', 'ASI2600')];
    a.selectedStarJ2000 = { ra: 10, dec: -20 };

    a.sendToNina();
    await flush();
    assert.strictEqual(h.calls.NinaSendFraming.length, 0);
    assert.strictEqual(a.nina.busy, false);
    assert.strictEqual(a.nina.lastError, 'N.I.N.A. instance no longer available');
});

test('NINA: sendToNina surfaces a failure without disturbing the mount', async () => {
    const h = mountAppHarness({
        NinaDiscover: () => Promise.resolve([ninaInstance('http://127.0.0.1:1888', 'ASI2600')]),
        NinaSendFraming: () => Promise.reject(new Error('boom')),
    });
    const a = h.mount;
    a.nina.instances = [ninaInstance('http://127.0.0.1:1888', 'ASI2600')];
    a.selectedStarJ2000 = { ra: 10, dec: -20 };

    a.sendToNina();
    await flush();
    assert.strictEqual(a.nina.busy, false);
    assert.ok(a.nina.lastError.includes('boom'));
});

test('NINA: sendToNina aborts when the endpoint is reused by a different camera', async () => {
    const h = mountAppHarness({
        NinaDiscover: () => Promise.resolve([ninaInstance('http://127.0.0.1:1888', 'CAM-B')]),
        NinaSendFraming: () => Promise.resolve(),
    });
    const a = h.mount;
    a.nina.instances = [ninaInstance('http://127.0.0.1:1888', 'CAM-A')];
    a.selectedStarJ2000 = { ra: 10, dec: -20 };

    a.sendToNina();
    await flush();
    assert.strictEqual(h.calls.NinaSendFraming.length, 0);
    assert.strictEqual(a.nina.busy, false);
    assert.strictEqual(a.nina.lastError, 'N.I.N.A. instance changed — send aborted');
});

test('NINA: sendToNina does not fall back to another instance when the destination disappears', async () => {
    const h = mountAppHarness({
        NinaDiscover: () => Promise.resolve([ninaInstance('http://127.0.0.1:1889', 'OTHER')]),
        NinaSendFraming: () => Promise.resolve(),
    });
    const a = h.mount;
    a.nina.instances = [
        ninaInstance('http://127.0.0.1:1888', 'ASI2600'),
        ninaInstance('http://127.0.0.1:1889', 'OTHER'),
    ];
    a.nina.selected = 'http://127.0.0.1:1888';
    a.selectedStarJ2000 = { ra: 10, dec: -20 };

    a.sendToNina();
    await flush();
    assert.strictEqual(h.calls.NinaSendFraming.length, 0);
    assert.strictEqual(a.nina.busy, false);
    assert.strictEqual(a.nina.lastError, 'N.I.N.A. instance no longer available');
});

test('NINA: sendToNina sends the originally captured coordinates if the star changes during discovery', async () => {
    const h = mountAppHarness({
        NinaDiscover: () => Promise.resolve([ninaInstance('http://127.0.0.1:1888', 'ASI2600')]),
        NinaSendFraming: () => Promise.resolve(),
    });
    const a = h.mount;
    a.nina.instances = [ninaInstance('http://127.0.0.1:1888', 'ASI2600')];
    a.selectedStarJ2000 = { ra: 10, dec: -20 };

    a.sendToNina();
    a.selectedStarJ2000 = { ra: 99, dec: -99 }; // selection changes mid-discovery

    await flush();
    assert.strictEqual(h.calls.NinaSendFraming.length, 1);
    assert.deepStrictEqual(h.calls.NinaSendFraming[0], ['http://127.0.0.1:1888', 10, -20]);
});

test('NINA: the send action is disabled with no star or no instance', () => {
    const h = mountAppHarness({ NinaSendFraming: () => Promise.resolve() });
    const a = h.mount;

    a.nina.instances = [];
    a.selectedStarJ2000 = null;
    assert.strictEqual(a.sendToNinaDisabled(), true);

    a.nina.instances = [ninaInstance('http://127.0.0.1:1888', 'ASI2600')];
    assert.strictEqual(a.sendToNinaDisabled(), true); // still no star

    a.selectedStarJ2000 = { ra: 10, dec: -20 };
    assert.strictEqual(a.sendToNinaDisabled(), false);
});

test('NINA: fetchNina refreshes the list and drops a stale selection', async () => {
    const h = mountAppHarness({
        NinaDiscover: () => Promise.resolve([ninaInstance('http://127.0.0.1:1889', 'B')]),
    });
    const a = h.mount;
    a.nina.selected = 'http://127.0.0.1:1888'; // stale endpoint

    a.fetchNina();
    await flush();
    assert.strictEqual(a.nina.instances.length, 1);
    assert.strictEqual(a.nina.selected, '');
});

// ── Dual Scope Alignment (NINA02) ────────────────────────────────────

test('formatRADegrees renders J2000 RA degrees as sexagesimal', () => {
    assert.strictEqual(AppLogic.formatRADegrees(83.8201), '05:35:16.82');
    assert.strictEqual(AppLogic.formatRADegrees(0), '00:00:00.00');
    assert.strictEqual(AppLogic.formatRADegrees(null), '--:--:--');
    assert.strictEqual(AppLogic.formatRADegrees(NaN), '--:--:--');
});

test('formatDecDegrees renders J2000 Dec degrees as signed sexagesimal', () => {
    assert.strictEqual(AppLogic.formatDecDegrees(-5.3876), '-05:23:15.36');
    assert.strictEqual(AppLogic.formatDecDegrees(5.3876), '+05:23:15.36');
    assert.strictEqual(AppLogic.formatDecDegrees(null), '--:--:--');
});

// ── Header location presentation (decimal degrees → degrees + decimal minutes) ──

test('formatLat renders decimal degrees as degrees + decimal minutes with the N/S hemisphere', () => {
    assert.strictEqual(AppLogic.formatLat(-32.88883333), '32° 53.33′ S');
    assert.strictEqual(AppLogic.formatLat(32.88883333), '32° 53.33′ N');
    assert.strictEqual(AppLogic.formatLat(0), '0° 00.00′ N');
    assert.strictEqual(AppLogic.formatLat(null), '—');
    assert.strictEqual(AppLogic.formatLat(NaN), '—');
});

test('formatLon renders decimal degrees as degrees + decimal minutes with the E/W hemisphere', () => {
    assert.strictEqual(AppLogic.formatLon(-68.84166667), '68° 50.50′ W');
    assert.strictEqual(AppLogic.formatLon(68.84166667), '68° 50.50′ E');
    assert.strictEqual(AppLogic.formatLon(0), '0° 00.00′ E');
    assert.strictEqual(AppLogic.formatLon(null), '—');
});

test('formatLat/formatLon carry minutes to the next degree at 60.00', () => {
    assert.strictEqual(AppLogic.formatLat(-32.99999999), '33° 00.00′ S');
    assert.strictEqual(AppLogic.formatLon(-179.99999999), '180° 00.00′ W');
    assert.strictEqual(AppLogic.formatLat(89.9999999), '90° 00.00′ N');
});

test('formatLat/formatLon pad minutes to two digits', () => {
    assert.strictEqual(AppLogic.formatLat(-32.08333333), '32° 05.00′ S');
    assert.strictEqual(AppLogic.formatLon(-68.00833333), '68° 00.50′ W');
});

test('distinctInstances requires two selected, distinct endpoints', () => {
    assert.strictEqual(AppLogic.distinctInstances('a', 'b'), true);
    assert.strictEqual(AppLogic.distinctInstances('a', 'a'), false);
    assert.strictEqual(AppLogic.distinctInstances('', 'b'), false);
    assert.strictEqual(AppLogic.distinctInstances('a', ''), false);
});

test('formatRADegrees carries seconds and wraps hours', () => {
    // 3.74999985° = 0.24999999h = 14m 59.99964s -> rounds to 15m, not 14m 60s.
    assert.strictEqual(AppLogic.formatRADegrees(3.74999985), '00:15:00.00');
    // 360° = 24h wraps to 00h.
    assert.strictEqual(AppLogic.formatRADegrees(360), '00:00:00.00');
});

test('formatDecDegrees carries seconds without reaching 60', () => {
    // 0.24999999° = 14' 59.99996" -> rounds to 15', not 14' 60".
    assert.strictEqual(AppLogic.formatDecDegrees(0.24999999), '+00:15:00.00');
    assert.strictEqual(AppLogic.formatDecDegrees(-0.24999999), '-00:15:00.00');
});

test('formatRADegrees and parseRA round-trip to within one centisecond', () => {
    for (const deg of [0, 83.8201, 359.999, 180, 12.345678]) {
        const hours = AppLogic.parseRA(AppLogic.formatRADegrees(deg));
        assert.ok(hours != null, `parseRA of ${deg} was null`);
        assert.ok(Math.abs(hours * 15 - deg) < 0.001, `${deg} -> ${hours * 15}`);
    }
});

test('formatDecDegrees and parseDEC round-trip to within one centiarcsec', () => {
    for (const deg of [0, -5.3876, 89.999, -89.999, 45.123456]) {
        const dec = AppLogic.parseDEC(AppLogic.formatDecDegrees(deg));
        assert.ok(dec != null, `parseDEC of ${deg} was null`);
        assert.ok(Math.abs(dec - deg) < 0.001, `${deg} -> ${dec}`);
    }
});

test('instrumentMatches requires the camera and the profile identity', () => {
    const inst = (o) => Object.assign({ endpoint: 'e', profile_id: '', profile_name: '', camera_name: '' }, o);
    assert.strictEqual(AppLogic.instrumentMatches(
        { profile_id: 'a', camera_name: 'C1' }, inst({ profile_id: 'a', camera_name: 'C1' })), true);
    assert.strictEqual(AppLogic.instrumentMatches(
        { profile_id: 'a', camera_name: 'C1' }, inst({ profile_id: 'a', camera_name: 'C2' })), false);
    assert.strictEqual(AppLogic.instrumentMatches(
        { profile_name: 'P', camera_name: 'C1' }, inst({ profile_name: 'P', camera_name: 'C1' })), true);
    assert.strictEqual(AppLogic.instrumentMatches(
        { profile_name: 'P', camera_name: 'C1' }, inst({ profile_name: 'P', camera_name: 'C2' })), false);
});

test('dualScopeRestore selects only a unique identity match', () => {
    const inst = (endpoint, profile_id, camera_name) => ({ endpoint, profile_id, profile_name: '', camera_name });
    const main = { profile_id: 'a', profile_name: '', camera_name: 'C1' };
    const guide = { profile_id: 'b', profile_name: '', camera_name: 'C2' };
    const r = AppLogic.dualScopeRestore(main, guide, [
        inst('http://e1', 'a', 'C1'),
        inst('http://e2', 'b', 'C2'),
        inst('http://e3', 'c', 'C3'),
    ]);
    assert.deepStrictEqual(r, { main: 'http://e1', guide: 'http://e2' });
});

test('dualScopeRestore leaves an ambiguous or absent match null', () => {
    const inst = (endpoint, profile_id, camera_name) => ({ endpoint, profile_id, profile_name: '', camera_name });
    const main = { profile_id: 'a', profile_name: '', camera_name: 'C1' };
    const ambiguous = AppLogic.dualScopeRestore(main, null, [
        inst('http://e1', 'a', 'C1'),
        inst('http://e2', 'a', 'C1'), // duplicate identity
    ]);
    assert.strictEqual(ambiguous.main, null);

    const absent = AppLogic.dualScopeRestore({ profile_id: 'x', profile_name: '', camera_name: 'C9' }, null, [
        inst('http://e1', 'a', 'C1'),
    ]);
    assert.strictEqual(absent.main, null);
});

test('dualScopeSearchError maps to concise user-facing messages', () => {
    assert.strictEqual(AppLogic.dualScopeSearchError(new Error('dual_scope: object "x" not found')), 'Object not found');
    assert.strictEqual(AppLogic.dualScopeSearchError(new Error('dual_scope: object "x" is ambiguous')), 'Ambiguous object name');
    assert.strictEqual(AppLogic.dualScopeSearchError(new Error('dual_scope: object name required')), 'Enter an object name');
    assert.strictEqual(AppLogic.dualScopeSearchError(new Error('boom')), 'Search failed');
});

test('NINA02: search failure reports an inline error and clears it on re-search', async () => {
    const h = mountAppHarness({
        ResolveObject: () => Promise.reject(new Error('dual_scope: object "nope" not found')),
    });
    const a = h.mount;
    a.dualScope.query = 'nope';
    a.searchDualScopeObject();
    await flush();
    assert.strictEqual(a.dualScope.searchError, 'Object not found');
    assert.strictEqual(a.dualScope.lastError, ''); // calibration/save/send errors untouched

    a.dualScope.query = 'm42';
    a.searchDualScopeObject();
    assert.strictEqual(a.dualScope.searchError, ''); // cleared when starting another search
});

test('NINA02: calibrateDualScope invokes DualScopeCalibrate with distinct endpoints', async () => {
    const h = mountAppHarness({
        DualScopeCalibrate: (main, guide) => Promise.resolve({ main, guide, angular_offset_deg: 0.05, theta_m: 10 }),
    });
    const a = h.mount;
    a.dualScope.main = 'http://127.0.0.1:1888';
    a.dualScope.guide = 'http://127.0.0.1:1889';
    assert.strictEqual(a.dualScopeCalibrateDisabled(), false);
    a.calibrateDualScope();
    await flush();
    assert.strictEqual(h.calls.DualScopeCalibrate.length, 1);
    assert.deepStrictEqual(h.calls.DualScopeCalibrate[0], ['http://127.0.0.1:1888', 'http://127.0.0.1:1889']);
    assert.ok(a.dualScope.calibration);
});

test('NINA02: calibrate is disabled when the two instances are not distinct', () => {
    const a = mountAppHarness({}).mount;
    a.dualScope.main = 'http://127.0.0.1:1888';
    a.dualScope.guide = 'http://127.0.0.1:1888';
    assert.strictEqual(a.dualScopeCalibrateDisabled(), true);
});

test('NINA02: parseDualScopeOriginal converts RA hours to degrees', () => {
    const a = mountAppHarness({}).mount;
    a.dualScope.originalRA = '06:00:00';
    a.dualScope.originalDec = '-30:00:00';
    assert.deepStrictEqual(a.parseDualScopeOriginal(), { raDeg: 90.0, decDeg: -30.0 });

    a.dualScope.originalRA = '';
    assert.strictEqual(a.parseDualScopeOriginal(), null);
});

test('NINA02: search resolves an object and send forwards adjusted J2000 coordinates', async () => {
    const cal = { offset: { dx: 0, dy: 0, dz: 1 }, theta_m: 0 };
    const h = mountAppHarness({
        ResolveObject: (q) => Promise.resolve({ name: q, ra_deg: 90.0, dec_deg: -30.0 }),
        DualScopeAdjust: (c, ra, dec) => Promise.resolve({
            original_ra_deg: ra, original_dec_deg: dec,
            adjusted_ra_deg: 91.0, adjusted_dec_deg: -31.0,
            offset: { dx: 0, dy: 0, dz: 1 },
            flipped: false, flip_known: true,
        }),
        DualScopeSendAdjusted: () => Promise.resolve(),
    });
    const a = h.mount;
    a.dualScope.guide = 'http://127.0.0.1:1889';
    a.dualScope.calibration = cal;
    a.dualScope.query = 'M42';

    a.searchDualScopeObject();
    await flush();
    assert.ok(a.dualScope.object);
    assert.strictEqual(a.dualScope.originalRA, '06:00:00.00');
    assert.ok(a.dualScope.adjustment);
    assert.strictEqual(a.dualScopeSendDisabled(), false);

    a.sendAdjustedToGuidescope();
    await flush();
    assert.strictEqual(h.calls.DualScopeSendAdjusted.length, 1);
    assert.deepStrictEqual(h.calls.DualScopeSendAdjusted[0], [cal, 'http://127.0.0.1:1889', 90.0, -30.0, false, true]);
});

test('NINA02: send is disabled when the flip determination is unknown', async () => {
    const h = mountAppHarness({
        DualScopeAdjust: () => Promise.resolve({
            original_ra_deg: 90.0, original_dec_deg: -30.0,
            adjusted_ra_deg: 91.0, adjusted_dec_deg: -31.0,
            offset: { dx: 0, dy: 0, dz: 1 },
            flipped: false, flip_known: false,
        }),
    });
    const a = h.mount;
    a.dualScope.guide = 'http://127.0.0.1:1889';
    a.dualScope.calibration = { offset: { dx: 0, dy: 0, dz: 1 }, theta_m: 0 };
    a.dualScope.originalRA = '06:00:00';
    a.dualScope.originalDec = '-30:00:00';

    a.computeDualScopeAdjustment();
    await flush();
    assert.ok(a.dualScope.adjustment);
    assert.strictEqual(a.dualScopeSendDisabled(), true);
});

test('NINA02: a stale adjustment response is discarded when the input changes', async () => {
    let resolveFirst, resolveSecond;
    const first = new Promise(r => { resolveFirst = r; });
    const second = new Promise(r => { resolveSecond = r; });
    let call = 0;
    const h = mountAppHarness({
        DualScopeAdjust: () => (++call === 1 ? first : second),
    });
    const a = h.mount;
    a.dualScope.calibration = { offset: { dx: 0, dy: 0, dz: 1 }, theta_m: 0 };
    a.dualScope.originalRA = '06:00:00';
    a.dualScope.originalDec = '-30:00:00';

    a.computeDualScopeAdjustment();          // token 1, in flight
    a.dualScope.originalRA = '07:00:00';
    a.computeDualScopeAdjustment();          // token 2, invalidates token 1
    assert.strictEqual(a.dualScope.adjustment, null);

    resolveFirst({ adjusted_ra_deg: 1, adjusted_dec_deg: 1 }); // stale
    await flush();
    assert.strictEqual(a.dualScope.adjustment, null);          // discarded

    resolveSecond({ adjusted_ra_deg: 2, adjusted_dec_deg: 2 }); // current
    await flush();
    assert.ok(a.dualScope.adjustment);
    assert.strictEqual(a.dualScope.adjustment.adjusted_ra_deg, 2);
});

test('NINA02: fetchDualScopeConfig restores the saved calibration', async () => {
    const cal = { offset: { dx: 0, dy: 0, dz: 1 }, theta_m: 0 };
    const h = mountAppHarness({
        DualScopeConfig: () => Promise.resolve(cal),
    });
    const a = h.mount;
    a.fetchDualScopeConfig();
    await flush();
    assert.deepStrictEqual(a.dualScope.calibration, cal);
});

test('NINA02: fetchDualScopeConfig leaves calibration null when none is saved', async () => {
    const h = mountAppHarness({
        DualScopeConfig: () => Promise.resolve(null),
    });
    const a = h.mount;
    a.fetchDualScopeConfig();
    await flush();
    assert.strictEqual(a.dualScope.calibration, null);
});
