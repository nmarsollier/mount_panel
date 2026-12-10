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

const root = path.resolve(__dirname, '..');

test('build embeds every source input verbatim (dollar-sign sequences preserved)', () => {
    // Build fresh so the generated artifact is exercised, not a stale committed copy.
    execFileSync(process.execPath, ['build.js'], { cwd: root, stdio: 'ignore' });

    const read = (rel) => fs.readFileSync(path.join(root, rel), 'utf8');
    const alpine = read('src/alpine.min.js');
    const appLogic = read('src/app-logic.js');
    const app = read('src/app.js');
    const css = read('src/style.css');
    const dist = read('dist/index.html');

    // The Alpine source is the known $ -sensitive input; assert it specifically.
    assert.ok(alpine.includes('$$'), 'Alpine source must contain a $ sequence to exercise the defect');
    assert.ok(dist.includes(alpine), 'Alpine source embedded with mangled $ sequences');
    assert.ok(dist.includes(appLogic), 'app-logic.js embedded verbatim');
    assert.ok(dist.includes(app), 'app.js embedded verbatim');
    assert.ok(dist.includes(css), 'style.css embedded verbatim');
});
