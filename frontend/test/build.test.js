'use strict';

// node:test coverage for the frontend build (frontend/build.js). It builds the real
// dist/index.html from the real src/ inputs and asserts each embedded source is present
// verbatim. This is the regression for the String.replace replacement-string defect:
// a replacement *string* interprets `$$` (and other `$` sequences), which previously
// corrupted the minified Alpine source (`` `$${n}` `` became `` `${n}` ``). A replacement
// *callback* returns the source untouched.
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const root = path.resolve(__dirname, '..');

test('build embeds every source input verbatim (dollar-sign sequences preserved)', () => {
    // Build fresh so the generated artifact is exercised, not a stale committed copy.
    execFileSync(process.execPath, ['build.js'], { cwd: root, stdio: 'ignore' });

    const read = (rel) => fs.readFileSync(path.join(root, rel), 'utf8');
    const alpine = read('src/alpine.min.js');
    const dist = read('dist/index.html');

    // The Alpine source is the known $ -sensitive input; assert it specifically.
    assert.ok(alpine.includes('$$'), 'Alpine source must contain a $ sequence to exercise the defect');
    assert.ok(dist.includes(alpine), 'Alpine source embedded with mangled $ sequences');

    // Every JS and HTML source is embedded verbatim: the shared modules, the components and
    // the tab partials (HTML + JS). This also verifies the include-marker substitution uses a
    // callback replacement, since the disconnect modal contains `$nextTick`/`$refs`.
    const sources = [
        'src/app-logic.js',
        'src/app.js',
        'src/style.css',
        'src/components/header.html',
        'src/components/navigation.html',
        'src/components/disconnect-modal.html',
        'src/tabs/mount.html',
        'src/tabs/pec.html',
        'src/tabs/settings.html',
        'src/tabs/focuser.html',
        'src/tabs/fan.html',
        'src/tabs/environment.html',
        'src/tabs/statistics.html',
        'src/tabs/tools.html',
        'src/tabs/mount.js',
        'src/tabs/pec.js',
        'src/tabs/settings.js',
        'src/tabs/focuser.js',
        'src/tabs/fan.js',
        'src/tabs/environment.js',
        'src/tabs/statistics.js',
        'src/tabs/tools.js',
    ];
    for (const rel of sources) {
        assert.ok(dist.includes(read(rel)), `${rel} embedded verbatim`);
    }
});

test('the assembled application script parses (no top-level redeclarations)', () => {
    // The same JS sources build.js inlines, in the same order. vm.Script parses (but does not
    // run) the concatenated script, catching a top-level redeclaration — e.g. `function
    // mountTab` in a tab file colliding with `const mountTab` in app.js — which the per-module
    // CommonJS require tests cannot see.
    const read = (rel) => fs.readFileSync(path.join(root, rel), 'utf8');
    const jsSources = [
        'src/app-logic.js',
        'src/tabs/mount.js',
        'src/tabs/pec.js',
        'src/tabs/settings.js',
        'src/tabs/focuser.js',
        'src/tabs/fan.js',
        'src/tabs/environment.js',
        'src/tabs/statistics.js',
        'src/tabs/tools.js',
        'src/app.js',
    ];
    const code = jsSources.map(read).join('\n');
    assert.doesNotThrow(() => { new vm.Script(code); });
});
