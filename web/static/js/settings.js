// Settings tab: every option writes straight to S through set(); other tabs listen for 'settings'.
import {$, $$, esc, icon, on, api, ask, toast, fail, S, set, reset, fileURL, WALLS, ACCENTS} from './core.js';

// Each row: [key, label, description, control]. Controls: seg [[value, label]...], range {min, max, step, unit}, 'switch', text {ph}.
const GROUPS = [
  ['Appearance', 'sun', [
    ['theme', 'Theme', 'Auto follows the system setting.', {seg: [['auto', 'Auto'], ['light', 'Light'], ['dark', 'Dark']]}],
    ['accent', 'Accent colour', 'Buttons, selection and focus rings.', 'accent'],
  ]],
  ['Wallpaper and glass', 'wall', [
    ['wall', 'Wallpaper', '', 'walls'],
    ['wallUp', 'Upload a picture', 'From this device, up to 25 MiB. It is kept on the server and shows on every browser that picks Image.', 'upload'],
    ['wallImg', 'Or use a file on the server', 'A path in your home folder, e.g. Pictures/bg.jpg; clear it to show the uploaded picture. Right-click an image in Files for "Use as wallpaper".', {text: {ph: 'Pictures/wallpaper.jpg'}}],
    ['bgBlur', 'Wallpaper blur', '', {min: 0, max: 40, step: 10, unit: 'px'}],
    ['bgDim', 'Wallpaper darkness', 'Darkens the wallpaper behind the panels.', {min: 0, max: 80, step: 20, unit: '%'}],
    ['panelA', 'Panel opacity', 'How solid the glass panels are.', {min: 15, max: 95, step: 20, unit: '%'}],
    ['panelBlur', 'Panel blur', 'Frosted-glass strength.', {min: 0, max: 48, step: 12, unit: 'px'}],
    ['solid', 'Solid panels', 'Turns off transparency; faster on weak GPUs.', 'switch'],
    ['still', 'Reduce motion', 'Turns off animations and transitions.', 'switch'],
  ]],
  ['Dashboard', 'dash', [
    ['dashRefresh', 'Refresh every', '', {seg: [[1, '1 s'], [2, '2 s'], [5, '5 s'], [10, '10 s']]}],
    ['dashRange', 'Default history', 'Time span the charts open with.', {seg: [[300, '5 min'], [900, '15 min'], [3600, '1 h']]}],
    ['tempUnit', 'Temperature unit', '', {seg: [['C', '°C'], ['F', '°F']]}],
    ['hideVirtual', 'Hide virtual network interfaces', 'Leaves interfaces with no network card behind them (loopback, Docker, VPN) out of the network list.', 'switch'],
  ]],
  ['Files', 'files', [
    ['filesView', 'View', '', {seg: [['list', 'List'], ['grid', 'Icons']]}],
    ['filesHidden', 'Show hidden files', 'Names that start with a dot. Ctrl+H toggles it.', 'switch'],
    ['filesPane', 'Information panel', 'Preview and details of the selection. F11 toggles it.', 'switch'],
  ]],
  ['Terminal', 'term', [
    ['termFont', 'Font size', 'Ctrl+= and Ctrl+- change it in the terminal.', {min: 9, max: 28, step: 1, unit: 'px'}],
    ['termFamily', 'Font', 'Fonts that are not installed fall back to the system monospace font.', {seg: [['mono', 'System'], ['jetbrains', 'JetBrains'], ['fira', 'Fira'], ['cascadia', 'Cascadia'], ['courier', 'Courier']]}],
    ['termCursor', 'Cursor', '', {seg: [['block', 'Block'], ['underline', 'Underline'], ['bar', 'Bar']]}],
    ['termBlink', 'Blinking cursor', '', 'switch'],
    ['termScroll', 'Scrollback', 'Lines kept per terminal in this browser.', {seg: [[1000, '1k'], [5000, '5k'], [20000, '20k'], [100000, '100k']]}],
    ['termTheme', 'Colours', 'Auto follows the app theme.', {seg: [['auto', 'Auto'], ['dark', 'Dark'], ['light', 'Light']]}],
  ]],
];

let root, home = '';

function control(k, c) {
  if (c === 'switch') return `<input type="checkbox" class="switch" data-k="${k}" aria-label="${k}">`;
  if (c === 'upload') return `<button class="btn" id="s-wallpick">${icon('upload')}Choose picture…</button><input type="file" id="s-wallfile" accept="image/*" hidden>`;
  if (c === 'accent') return `<div class="swatches">${ACCENTS.map(a => `<button class="sw" data-k="accent" data-v="${a}" style="background:${a};color:${a}" aria-label="Accent ${a}"></button>`).join('')}<input type="color" data-k="accent" aria-label="Custom accent"></div>`;
  if (c.seg) return `<div class="seg" role="group">${c.seg.map(([v, l]) => `<button data-k="${k}" data-v="${v}">${esc(l)}</button>`).join('')}</div>`;
  if (c.text) return `<input class="input" data-k="${k}" spellcheck="false" placeholder="${esc(c.text.ph)}">`;
  return `<input type="range" data-k="${k}" min="${c.min}" max="${c.max}" step="${c.step}" data-unit="${c.unit}"><output data-o="${k}"></output>`;
}

function render() {
  const walls = Object.keys(WALLS).map(w => `<button class="wl" data-k="wall" data-v="${w}"><i style="background:${WALLS[w]}"></i><span>${w[0].toUpperCase() + w.slice(1)}</span></button>`).join('') +
    `<button class="wl" data-k="wall" data-v="image" style="background:var(--fill-2)"><span>${icon('image')} Image</span></button>`;
  root.innerHTML = `<div class="set-in"><h1>Settings</h1>` + GROUPS.map(([title, ic, rows]) =>
    `<section class="glass card grp"><div class="card-h"><h3>${icon(ic)}${title}</h3></div>` + rows.map(([k, label, desc, c]) =>
      c === 'walls' ? `<div class="walls">${walls}</div>` :
      `<div class="opt" data-row="${k}"><div><div>${label}</div>${desc ? `<div class="dim">${esc(desc)}</div>` : ''}</div>${control(k, c)}</div>`).join('') + `</section>`).join('') +
    `<section class="glass card grp"><div class="card-h"><h3>${icon('info')}About</h3></div>
      <div class="about">
        <div><b>HomeServerManager</b>: a personal dashboard, file manager and terminal for a home server. GPL-3.0.</div>
        <div>Settings live in this browser only (localStorage), so each device keeps its own look.</div>
        <div>The terminal uses <a href="https://github.com/xtermjs/xterm.js" target="_blank" rel="noopener">xterm.js</a> 6.0.0 with its fit and web-links add-ons, bundled in <code>vendor/xterm</code> under the MIT licence.</div>
        <div><a href="https://github.com/DaraSamii/HomeServerManager" target="_blank" rel="noopener">Source code on GitHub</a></div>
        <div style="margin-top:8px;display:flex;gap:8px;flex-wrap:wrap"><button class="btn" id="s-logout">${icon('lock')}Log out</button><button class="btn danger" id="s-reset">${icon('restore')}Reset all settings</button></div>
      </div></section></div>`;
  sync();
}

// sync copies S into the controls without rebuilding them, so a dragged slider keeps focus.
function sync() {
  for (const b of $$('button[data-k]', root)) b.classList.toggle('on', String(S[b.dataset.k]) === b.dataset.v);
  for (const i of $$('input[data-k]', root)) {
    const v = S[i.dataset.k];
    if (i.type === 'checkbox') i.checked = !!v;
    else if (document.activeElement !== i) i.value = v;
    if (i.type === 'range') {
      if (+i.value !== v) return set(i.dataset.k, +i.value); // a value saved before the slider had 5 steps: snap it, and set() runs sync again
      $(`output[data-o="${i.dataset.k}"]`, root).textContent = v + i.dataset.unit;
      i.style.setProperty('--p', (v - i.min) / (i.max - i.min) * 100 + '%'); // filled part of the track in Chrome
    }
  }
  for (const k of ['wallUp', 'wallImg']) $(`[data-row="${k}"]`, root).hidden = S.wall !== 'image';
}

// value converts a control's string back to the type of the default, so S keeps numbers as numbers.
const value = (k, s) => typeof S[k] === 'number' ? +s : s;

async function upload(input) {
  const f = input.files[0];
  input.value = '';
  if (!f) return;
  try {
    const r = await fetch('/api/wallpaper', {method: 'PUT', headers: {'Content-Type': 'application/octet-stream'}, body: f});
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || r.statusText);
    set('wallImg', ''); set('wallUp', Date.now()); set('wall', 'image');
    toast('Wallpaper uploaded', 'ok', 1500);
  } catch (e) { fail(e); }
}

export function init(el) {
  root = el; el.classList.add('set');
  render();
  el.addEventListener('click', async e => {
    if (e.target.closest('#s-reset')) {
      if (await ask({title: 'Reset all settings?', text: 'Theme, wallpaper, glass, column, sort and card choices go back to their defaults on this browser. The page reloads.', ok: 'Reset', danger: true})) reset();
      return;
    }
    if (e.target.closest('#s-logout')) {
      try { await api('/api/logout', {method: 'POST'}); location.reload(); } catch (x) { fail(x); }
      return;
    }
    if (e.target.closest('#s-wallpick')) return $('#s-wallfile', root).click();
    const b = e.target.closest('button[data-k]');
    if (b) set(b.dataset.k, value(b.dataset.k, b.dataset.v));
  });
  el.addEventListener('input', e => {
    const i = e.target.closest('input[data-k]');
    if (!i || i.type === 'text') return;
    set(i.dataset.k, i.type === 'checkbox' ? i.checked : value(i.dataset.k, i.value));
  });
  api('/api/files/places').then(j => { home = j.home || ''; }, () => {});
  el.addEventListener('change', e => {
    if (e.target.id === 's-wallfile') return upload(e.target);
    const i = e.target.closest('input.input[data-k]');
    if (!i) return;
    // Paths are relative to home; accept ~/x and the full /home/user/x as typed or pasted.
    let v = i.value.trim().replace(/^~\/?/, '');
    if (home && (v + '/').startsWith(home + '/')) v = v.slice(home.length + 1);
    set(i.dataset.k, v);
    if (i.dataset.k === 'wallImg' && v) fetch(fileURL(v, true), {method: 'HEAD'}).then(r => { if (!r.ok) toast(`No picture at ~/${v}`, 'error', 5000); }, () => {});
  });
  on('settings', sync);
}
