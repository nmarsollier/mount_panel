const fs = require('fs');
const path = require('path');

const src = path.resolve(__dirname, 'src');
const dist = path.resolve(__dirname, 'dist');

if (!fs.existsSync(dist)) fs.mkdirSync(dist, {recursive: true});

const read = (rel) => fs.readFileSync(path.join(src, rel), 'utf8');

const alpine = read('alpine.min.js');
const template = read('index.html');
const css = read('style.css');
// app-logic.js is inlined first (exposes AppLogic); the tab mixins follow (expose their
// globals); app.js last (references both). Order matches the tab bar.
const appLogic = read('app-logic.js');
const tabJs = ['mount', 'pec', 'settings', 'focuser', 'fan', 'environment', 'statistics', 'tools']
    .map((name) => read(`tabs/${name}.js`))
    .join('\n');
const js = read('app.js');

// HTML partials, substituted by their include markers. A callback replacement (not a string)
// keeps `$` sequences in the partials untouched (see build.test.js).
const partials = {
    HEADER: read('components/header.html'),
    NAVIGATION: read('components/navigation.html'),
    TAB_MOUNT: read('tabs/mount.html'),
    TAB_PEC: read('tabs/pec.html'),
    TAB_SETTINGS: read('tabs/settings.html'),
    TAB_FOCUSER: read('tabs/focuser.html'),
    TAB_FAN: read('tabs/fan.html'),
    TAB_ENVIRONMENT: read('tabs/environment.html'),
    TAB_STATISTICS: read('tabs/statistics.html'),
    TAB_TOOLS: read('tabs/tools.html'),
    DISCONNECT_MODAL: read('components/disconnect-modal.html'),
};

let out = template;
for (const [name, partial] of Object.entries(partials)) {
    out = out.replace(`<!--INCLUDE_${name}-->`, () => partial);
}
out = out
    .replace('<!--INLINE_ALPINE-->', () => `<script>${alpine}</script>`)
    .replace('<!--INLINE_CSS-->', () => `<style>${css}</style>`)
    .replace('<!--INLINE_JS-->', () => `<script>${appLogic}\n${tabJs}\n${js}</script>`);

fs.writeFileSync(path.join(dist, 'index.html'), out, 'utf8');
console.log('Built dist/index.html (' + out.length + ' bytes)');
