// Terminal: tabs of server-side shells. Output streams over SSE (base64), input goes up in batched POSTs.
// Sessions live on the server, so a reload reattaches to them and the replay buffer redraws the screen.
import {$, $$, esc, api, icon, fail, toast, ask, menu, on, S, set, isDark, ctrlChar, bufferText} from './core.js';
import {Terminal} from '../vendor/xterm/xterm.js';
import {FitAddon} from '../vendor/xterm/addon-fit.js';
import {WebLinksAddon} from '../vendor/xterm/addon-web-links.js';

const THEMES = {
  dark: {background: 'rgba(0,0,0,0)', foreground: '#e6e6e6', cursor: '#ffffff', cursorAccent: '#000000', selectionBackground: 'rgba(120,160,255,.35)',
    black: '#1e1e1e', red: '#ff5f57', green: '#30d158', yellow: '#ffd60a', blue: '#4ea1ff', magenta: '#bf5af2', cyan: '#64d2ff', white: '#d0d0d0',
    brightBlack: '#808080', brightRed: '#ff8a80', brightGreen: '#6ee787', brightYellow: '#ffe066', brightBlue: '#82b6ff', brightMagenta: '#d68cff', brightCyan: '#9be7ff', brightWhite: '#ffffff'},
  light: {background: 'rgba(0,0,0,0)', foreground: '#1d1d1f', cursor: '#1d1d1f', cursorAccent: '#ffffff', selectionBackground: 'rgba(10,132,255,.25)',
    black: '#1d1d1f', red: '#c4221b', green: '#1a7f37', yellow: '#8a6d00', blue: '#0a5fd6', magenta: '#8e3fc4', cyan: '#0b7a8f', white: '#6e6e73',
    brightBlack: '#5a5a5f', brightRed: '#e0352b', brightGreen: '#23963f', brightYellow: '#a37f00', brightBlue: '#1f74ea', brightMagenta: '#a24ed8', brightCyan: '#0e8ca3', brightWhite: '#3a3a3c'},
};
const FAMILIES = {mono: () => getComputedStyle(document.documentElement).getPropertyValue('--mono').trim() || 'monospace',
  jetbrains: () => '"JetBrains Mono", monospace', fira: () => '"Fira Code", monospace', cascadia: () => '"Cascadia Code", monospace', courier: () => '"Courier New", monospace'};

const TOOLS = [
  ['t-copy', 'copy', 'Copy selection (Ctrl+Shift+C)', () => copy()],
  ['t-paste', 'paste', 'Paste (Ctrl+Shift+V)', () => paste()],
  ['t-clear', 'refresh', 'Clear scrollback', () => { cur?.term.clear(); cur?.term.focus(); }],
  ['t-zo', 'zoomout', 'Smaller text (Ctrl+-)', () => set('termFont', Math.max(9, S.termFont - 1))],
  ['t-zi', 'zoomin', 'Larger text (Ctrl+=)', () => set('termFont', Math.min(28, S.termFont + 1))],
];

let ctrl = false; // the on-screen Ctrl key is waiting for the next character
let root, cur = null, pendingCwd = null, ready = false;
const tabs = new Map(); // id -> session

// "Open terminal here" may fire before init; keep the folder and open it once the tab exists.
on('open-term', cwd => { if (ready) open(cwd); else pendingCwd = cwd; });
on('settings', k => { if (k === '*' || k?.startsWith('term') || k === 'theme') for (const s of tabs.values()) style(s); });
// xterm does not scroll on touch, so a one-finger drag moves the scrollback line by line.
// Full-screen programs (less, vim) have no scrollback: they get one wheel event per line instead.
// shortcut: no momentum after the finger lifts, add it if long scrollbacks feel slow.
function touchScroll(term) {
  const el = term.element, screen = $('.xterm-screen', el);
  let y = null;
  el.addEventListener('touchstart', e => { y = e.touches.length === 1 ? e.touches[0].clientY : null; }, {passive: true});
  el.addEventListener('touchmove', e => {
    if (y === null || e.touches.length !== 1) return;
    const t = e.touches[0], h = screen.clientHeight / term.rows, n = Math.trunc((y - t.clientY) / h);
    if (!n) return;
    y -= n * h;
    if (term.buffer.active.type === 'normal') { term.scrollLines(n); return; }
    for (let i = 0; i < Math.abs(n); i++) screen.dispatchEvent(new WheelEvent('wheel', {deltaY: Math.sign(n), deltaMode: 1, clientX: t.clientX, clientY: t.clientY, bubbles: true, cancelable: true}));
  }, {passive: true});
}

matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => { for (const s of tabs.values()) style(s); });

export function init(el) {
  root = el;
  el.innerHTML = `<div class="tm glass">
    <div class="tm-tabs"><div id="t-tabs" style="display:contents"></div>
      <button class="btn icon ghost" id="t-new" title="New terminal (Alt+Shift+T)">${icon('plus')}</button><span class="sp"></span>
      ${TOOLS.map(([id, ic, title]) => `<button class="btn icon ghost" id="${id}" title="${title}">${icon(ic)}</button>`).join('')}
      <button class="btn icon ghost" id="t-more" title="More actions">${icon('dots')}</button>
    </div>
    <div class="tm-body" id="t-body"></div>
    <div class="tm-keys" id="t-keys" role="toolbar" aria-label="Terminal keys"><button class="btn" data-k="esc">Esc</button><button class="btn" data-k="tab">Tab</button><button class="btn" data-k="ctrl" aria-pressed="false">Ctrl</button><button class="btn" data-k="break" aria-label="Line break without running the command">↵</button>
      ${[['D', 'back', 'Left'], ['B', 'down', 'Down'], ['A', 'up', 'Up'], ['C', 'fwd', 'Right']].map(([k, ic, t]) => `<button class="btn" data-k="${k}" aria-label="${t}">${icon(ic)}</button>`).join('')}
      ${[['\x03', '^C', 'Ctrl+C, stop the program'], ['paste', 'Paste', 'Paste'], ['|', '|', 'Pipe'], ['/', '/', 'Slash'], ['-', '-', 'Dash'], ['~', '~', 'Tilde'], ['H', 'Home', 'Start of line'], ['F', 'End', 'End of line']]
    .map(([k, t, label]) => `<button class="btn" data-k="${k}" aria-label="${label}">${t}</button>`).join('')}</div></div>`;
  $('#t-new').onclick = () => open('.');
  for (const [id, , , run] of TOOLS) $('#' + id).onclick = run;
  $('#t-more').onclick = e => menu(TOOLS.map(([, ic, title, run]) => ({label: title.replace(/ \(.*/, ''), icon: ic, run})), e.currentTarget);
  $('#t-keys').addEventListener('mousedown', e => e.preventDefault()); // keep the focus, and so the phone's keyboard
  $('#t-keys').onclick = e => { const k = e.target.closest('button')?.dataset.k; if (k && cur) press(k); };
  $('#t-tabs').addEventListener('click', e => {
    const t = e.target.closest('.tt'); if (!t) return;
    if (e.target.closest('.x')) close(tabs.get(t.dataset.id)); else focus(tabs.get(t.dataset.id));
  });
  $('#t-tabs').addEventListener('auxclick', e => { const t = e.target.closest('.tt'); if (t && e.button === 1) close(tabs.get(t.dataset.id)); });
  new ResizeObserver(() => cur && fit(cur)).observe($('#t-body'));
  attach();
}

export function show() { if (cur) requestAnimationFrame(() => { fit(cur); cur.term.focus(); }); }

async function attach() {
  try {
    const list = await api('/api/term');
    for (const info of list || []) add(info);
  } catch (e) { fail(e); }
  ready = true;
  if (pendingCwd != null) { const c = pendingCwd; pendingCwd = null; open(c); }
  else if (!tabs.size) open('.');
  else focus([...tabs.values()].pop());
  empty();
}

async function open(cwd) {
  try {
    const info = await api('/api/term', {method: 'POST', body: {cwd: cwd || '.', cols: cur?.term.cols || 100, rows: cur?.term.rows || 30}});
    focus(add(info));
  } catch (e) { fail(e); }
  empty();
}

function add(info) {
  const box = document.createElement('div'); box.hidden = true;
  $('#t-body').append(box);
  const term = new Terminal({allowTransparency: true, scrollback: S.termScroll, cursorStyle: S.termCursor, cursorBlink: S.termBlink, fontSize: S.termFont,
    fontFamily: (FAMILIES[S.termFamily] || FAMILIES.mono)(), theme: theme(), macOptionIsMeta: true, rightClickSelectsWord: true});
  const fitter = new FitAddon();
  term.loadAddon(fitter);
  term.loadAddon(new WebLinksAddon((e, uri) => window.open(uri, '_blank', 'noopener')));
  term.open(box);
  touchScroll(term);
  const tab = document.createElement('div');
  tab.className = 'tt'; tab.dataset.id = info.id; tab.title = info.cwd;
  tab.innerHTML = `${icon('term')}<span class="ell">${esc(info.cwd.split('/').pop() || '/')}</span><button class="x" title="Close (Alt+Shift+W)">${icon('x')}</button>`;
  $('#t-tabs').append(tab);
  const s = {id: info.id, cwd: info.cwd, term, fitter, box, tab, dead: false, q: [], sending: false, es: null, rt: 0};
  tabs.set(info.id, s);
  term.onData(d => { if (ctrl && d.length === 1) { d = ctrlChar(d); setCtrl(false); } send(s, d); });
  term.onBinary(d => send(s, d));
  term.onTitleChange(t => { if (t) $('span', tab).textContent = t; tab.title = t || s.cwd; });
  term.onResize(({cols, rows}) => { clearTimeout(s.rt); s.rt = setTimeout(() => !s.dead && api(`/api/term/${s.id}/resize`, {method: 'POST', body: {cols, rows}}).catch(() => {}), 150); });
  term.attachCustomKeyEventHandler(e => keyFilter(e));
  stream(s);
  return s;
}

// The server replays its buffer to every new stream, so a reconnect clears the screen first instead of drawing twice.
function stream(s) {
  s.es?.close();
  const es = s.es = new EventSource(`/api/term/${s.id}/stream`);
  let first = true;
  es.onmessage = e => {
    if (first) { first = false; s.term.reset(); }
    const bin = atob(e.data), u8 = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i);
    s.term.write(u8);
  };
  es.addEventListener('exit', () => { es.close(); dead(s); });
  es.onerror = () => {
    es.close();
    if (s.dead || !tabs.has(s.id)) return;
    setTimeout(async () => { // still there? reattach; gone? the shell ended while we were away
      try { const list = await api('/api/term'); list.some(x => x.id === s.id) ? stream(s) : dead(s); } catch { setTimeout(() => !s.dead && stream(s), 3000); }
    }, 1000);
  };
}

function dead(s) {
  if (s.dead) return;
  s.dead = true; s.tab.classList.add('dead');
  s.term.write('\r\n\x1b[2m[process exited — press Enter to close this tab]\x1b[0m\r\n');
}

// Keystrokes go out one request at a time; whatever is typed meanwhile is joined into the next request, so order is kept.
async function send(s, d) {
  if (s.dead) { if (d === '\r') close(s); return; }
  s.q.push(d);
  if (s.sending) return;
  s.sending = true;
  while (s.q.length) {
    const data = s.q.join(''); s.q = [];
    try { await api(`/api/term/${s.id}/input`, {method: 'POST', body: {data}}); }
    catch (e) { if (e.status === 404) dead(s); else fail(e); s.q = []; }
  }
  s.sending = false;
}

// The key row for touch screens, whose keyboards have none of these keys.
function setCtrl(v) { ctrl = v; const b = $('#t-keys [data-k="ctrl"]'); b.classList.toggle('on', v); b.setAttribute('aria-pressed', v); }
function press(k) {
  if (k === 'ctrl') { setCtrl(!ctrl); cur.term.focus(); return; }
  if (k === 'paste') { setCtrl(false); paste(); return; }
  if (k === 'break') { setCtrl(false); lineBreak(); return; }
  if (/^[^A-Z]$/.test(k)) { cur.term.input(k); setCtrl(false); return; } // a plain character
  if (k === 'esc' || k === 'tab') setCtrl(false);
  cur.term.input(k === 'esc' ? '\x1b' : k === 'tab' ? '\t' : ctrl ? '\x1b[1;5' + k : (cur.term.modes.applicationCursorKeysMode ? '\x1bO' : '\x1b[') + k);
  setCtrl(false);
}

// A pasted line break is text to the shell, so it does not run the command. Esc+Enter is for programs that do not take marked pastes.
function lineBreak() { if (cur.term.modes.bracketedPasteMode) cur.term.paste('\n'); else cur.term.input('\x1b\r'); }

function focus(s) {
  if (!s) return;
  cur = s;
  for (const x of tabs.values()) { x.box.hidden = x !== s; x.tab.classList.toggle('on', x === s); }
  requestAnimationFrame(() => { fit(s); s.term.focus(); });
}

async function close(s) {
  if (!s) return;
  if (!s.dead && !await ask({title: 'Close this terminal?', text: 'The shell and any program running in it will be stopped.', ok: 'Close', danger: true})) return;
  s.dead = true; s.es?.close();
  api(`/api/term/${s.id}`, {method: 'DELETE', body: {}}).catch(() => {});
  s.term.dispose(); s.box.remove(); s.tab.remove(); tabs.delete(s.id);
  if (cur === s) { cur = null; focus([...tabs.values()].pop()); }
  empty();
}

function empty() {
  let e = $('#t-empty');
  if (tabs.size) { e?.remove(); return; }
  if (e) return;
  e = document.createElement('div'); e.id = 't-empty'; e.className = 'empty';
  e.innerHTML = `${icon('term', 'xl')}<div>No terminals open</div><button class="btn primary">${icon('plus')}New terminal</button>`;
  $('button', e).onclick = () => open('.');
  $('#t-body').append(e);
}

function fit(s) { if (!s.box.hidden && s.box.clientWidth) try { s.fitter.fit(); } catch {} }
function theme() { return THEMES[S.termTheme === 'auto' ? (isDark() ? 'dark' : 'light') : S.termTheme] || THEMES.dark; }
function style(s) {
  Object.assign(s.term.options, {fontSize: S.termFont, fontFamily: (FAMILIES[S.termFamily] || FAMILIES.mono)(), cursorStyle: S.termCursor,
    cursorBlink: S.termBlink, scrollback: S.termScroll, theme: theme()});
  fit(s);
}

async function copy() {
  const t = cur?.term.getSelection();
  if (!t && cur && matchMedia('(pointer:coarse)').matches) return pickText();
  if (!t) return toast('Select text in the terminal first', 'info', 1500);
  try { await navigator.clipboard.writeText(t); toast('Copied', 'ok', 1200); } catch { fail(new Error('The browser blocked clipboard access; use Ctrl+Shift+C inside the terminal')); }
  cur.term.focus();
}
// A finger drag scrolls the terminal, so touch screens select from a plain-text copy of the output.
function pickText() {
  const d = document.createElement('dialog');
  d.innerHTML = '<h2>Terminal text</h2><p>Hold a word to select it, or copy everything.</p><pre class="tm-text" tabindex="0"></pre><div class="acts"><button class="btn" value="c">Close</button><button class="btn primary" value="all">Copy all</button></div>';
  const pre = $('pre', d); pre.textContent = bufferText(cur.term.buffer.active);
  document.body.append(d);
  d.addEventListener('close', () => d.remove());
  $('[value=c]', d).onclick = () => d.close();
  $('[value=all]', d).onclick = async () => {
    try { await navigator.clipboard.writeText(pre.textContent); toast('Copied', 'ok', 1200); d.close(); } catch { fail(new Error('The browser blocked clipboard access; select the text and copy it instead')); }
  };
  d.showModal(); pre.scrollTop = pre.scrollHeight;
}
async function paste() {
  if (!cur) return;
  try { cur.term.paste(await navigator.clipboard.readText()); } catch { toast('The browser blocked clipboard reading; press Ctrl+Shift+V or Ctrl+V in the terminal', 'info'); }
  cur.term.focus();
}

// App shortcuts use Alt+Shift because the browser keeps Ctrl+Shift+T/W for itself; everything else goes to the shell.
function appKey(e) {
  if (!e.altKey || !e.shiftKey || e.ctrlKey) return false;
  const k = e.code;
  if (k === 'KeyT') open('.');
  else if (k === 'KeyW') close(cur);
  else if (k === 'ArrowRight' || k === 'ArrowLeft') { const l = [...tabs.values()], i = l.indexOf(cur); focus(l[(i + (k === 'ArrowRight' ? 1 : -1) + l.length) % l.length]); }
  else return false;
  e.preventDefault(); return true;
}
function keyFilter(e) {
  if (e.type !== 'keydown') return true;
  if (appKey(e)) return false;
  if (e.ctrlKey && !e.altKey && (e.key === '=' || e.key === '+' || e.key === '-')) { e.preventDefault(); set('termFont', Math.min(28, Math.max(9, S.termFont + (e.key === '-' ? -1 : 1)))); return false; }
  if (e.key === 'Enter' && e.shiftKey && !e.ctrlKey && !e.altKey && !e.isComposing) { e.preventDefault(); lineBreak(); return false; }
  if (e.ctrlKey && e.shiftKey && e.code === 'KeyC') { e.preventDefault(); copy(); return false; }
  if (e.ctrlKey && e.shiftKey && e.code === 'KeyV') return false; // the browser's own paste event reaches xterm
  return !(e.altKey && !e.shiftKey && /^Digit[1-5]$/.test(e.code)); // Alt+1..5 switch app tabs
}

export function keys(e) {
  if (e.target.closest?.('.xterm, input, dialog')) return;
  appKey(e);
}
