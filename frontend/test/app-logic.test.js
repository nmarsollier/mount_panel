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
        focuser: { counter_steps: 0, counter_valid: true, is_moving: false, enabled: true },
        fan: { mode: 'off', power: false, speed: 0, rpm: null },
        mirror: { error: null, mirror_c: null },
        environment: { error: null, ambient_c: null, humidity_pct: null, dew_point_c: null },
        vibration: { error: null, rms_total: null },
        orientation: {},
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

// ── slew target (GOTO input) validation ───────────────────────────────

function target(over) {
    return Object.assign(
        { ra: { h: 6, m: 0, s: 0 }, dec: { d: -60, m: 0, s: 0 }, speed: 4 }, over);
}

test('parseSlewTarget converts RA/DEC to hours/degrees', () => {
    assert.deepStrictEqual(
        AppLogic.parseSlewTarget(target({ ra: { h: 6, m: 30, s: 0 }, dec: { d: -60, m: 30, s: 0 } })),
        { raHours: 6.5, decDeg: -60.5, speed: 4 });
});

test('parseSlewTarget handles a positive DEC with minutes/seconds', () => {
    assert.deepStrictEqual(
        AppLogic.parseSlewTarget(target({ dec: { d: 10, m: 15, s: 0 } })),
        { raHours: 6, decDeg: 10.25, speed: 4 });
});

test('parseSlewTarget rejects out-of-range RA', () => {
    assert.strictEqual(AppLogic.parseSlewTarget(target({ ra: { h: 24, m: 0, s: 0 } })), null);
    assert.strictEqual(AppLogic.parseSlewTarget(target({ ra: { h: 6, m: 60, s: 0 } })), null);
    assert.strictEqual(AppLogic.parseSlewTarget(target({ ra: { h: 6, m: 0, s: 60 } })), null);
});

test('parseSlewTarget rejects out-of-range DEC', () => {
    assert.strictEqual(AppLogic.parseSlewTarget(target({ dec: { d: 181, m: 0, s: 0 } })), null);
    assert.strictEqual(AppLogic.parseSlewTarget(target({ dec: { d: 0, m: 60, s: 0 } })), null);
});

// ── astronomical status presentation ──────────────────────────────────

test('fmt renders the absent value as an em dash', () => {
    assert.strictEqual(AppLogic.fmt(null, 2, '°'), '—');
});

test('fmt renders fixed decimals with a suffix', () => {
    assert.strictEqual(AppLogic.fmt(1.2345, 2, '°'), '1.23°');
});

// ── movement control eligibility (TRACKING must not disable movement) ─

test('movement controls stay enabled during TRACKING (isError is the disable flag)', () => {
    // The joystick, slew, HOME/PARK/UNPARK and limit buttons are `:disabled="isError"`.
    // status "tracking" is a valid MoveAxis admission state (D28), so isError must be false.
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

// ── focuser / EAF event and error handling ────────────────────────────

test('eafStatusText reflects detection, fault, disabled and moving', () => {
    assert.strictEqual(AppLogic.eafStatusText(eaf({ detected: false })), 'Not detected — tap "EAF" above to connect');
    assert.strictEqual(AppLogic.eafStatusText(eaf({ health: 'fault' })), 'Fault — check the focuser driver');
    assert.strictEqual(AppLogic.eafStatusText(eaf({ focuser: { enabled: false } })), 'Disabled');
    assert.strictEqual(AppLogic.eafStatusText(eaf({ focuser: { is_moving: true, enabled: true } })), 'Moving');
    assert.strictEqual(AppLogic.eafStatusText(eaf()), 'Ok');
});

test('focusMoveDisabled gates on detection, fault, power, enable and motion', () => {
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ detected: false })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ health: 'fault' })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ power: false })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ focuser: { enabled: false } })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf({ focuser: { is_moving: true, enabled: true } })), true);
    assert.strictEqual(AppLogic.focusMoveDisabled(eaf()), false);
});

test('focusReferenceMissing only when detected and counter invalid', () => {
    assert.strictEqual(AppLogic.focusReferenceMissing(eaf({ focuser: { counter_valid: false } })), true);
    assert.strictEqual(AppLogic.focusReferenceMissing(eaf({ focuser: { counter_valid: true } })), false);
    assert.strictEqual(AppLogic.focusReferenceMissing(eaf({ detected: false, focuser: { counter_valid: false } })), false);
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
