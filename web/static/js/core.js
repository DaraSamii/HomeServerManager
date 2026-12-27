// Shared helpers: DOM, API, formatting, icons, toasts, menus, dialogs, settings and charts.
// Text from the server (file names, process names, sensor labels) is user-controlled: it only goes through esc() or textContent.

export const $ = (s, r = document) => r.querySelector(s);
export const $$ = (s, r = document) => [...r.querySelectorAll(s)];
export const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
export const bus = new EventTarget();
export const emit = (type, detail) => bus.dispatchEvent(new CustomEvent(type, {detail}));
export const on = (type, fn) => bus.addEventListener(type, e => fn(e.detail));
export const clamp = (x, a, b) => Math.max(a, Math.min(b, x));

// ---------- API ----------
export async function api(path, {method = 'GET', body} = {}) {
  const opt = {method, headers: {}};
  if (method !== 'GET') { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body ?? {}); }
  let r;
  try { r = await fetch(path, opt); } catch { throw Object.assign(new Error('Server unreachable'), {status: 0}); }
  if (r.status === 401) emit('unauth');
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(j.error || r.statusText || 'Request failed'), {status: r.status});
  return j;
}

// ---------- formatting ----------
export function bytes(n, d) {
  if (n == null || isNaN(n)) return '–';
  if (Math.round(n) < 1024) return Math.round(n) + ' B';
  const u = ['KiB','MiB','GiB','TiB','PiB']; let i = -1;
  do { n /= 1024; i++; } while (n >= 1023.5 && i < u.length - 1);
  return n.toFixed(d ?? (n < 99.95 ? 1 : 0)) + ' ' + u[i];
}
export const rate = n => n < 0 || n == null ? '–' : n < 1 ? '0 B/s' : bytes(n) + '/s';
export function dur(s) {
  s = Math.floor(s); const d = Math.floor(s / 86400), h = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60);
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : m ? `${m}m` : `${s}s`;
}
export const pct = (n, d = 0) => (n ?? 0).toFixed(d) + '%';
export const time = ms => new Date(ms).toLocaleTimeString([], {hour: '2-digit', minute: '2-digit'});
export const date = ms => new Date(ms).toLocaleString([], {year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit'});
export const temp = c => S.tempUnit === 'F' ? Math.round(c * 9 / 5 + 32) + '°F' : Math.round(c) + '°C';
// level maps a value to a reserved status colour; callers always show a label or icon next to it.
export const level = (v, warn, crit) => v >= crit ? 'critical' : v >= warn ? 'warning' : 'good';

// ---------- icons (simple stroke drawings, 24x24) ----------
const P = {
  dash: '<rect x="3" y="3" width="7" height="9" rx="2"/><rect x="14" y="3" width="7" height="5" rx="2"/><rect x="14" y="12" width="7" height="9" rx="2"/><rect x="3" y="16" width="7" height="5" rx="2"/>',
  proc: '<path d="M3 12h4l3-8 4 16 3-8h4"/>',
  files: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  term: '<rect x="3" y="4" width="18" height="16" rx="3"/><path d="m7 9 3 3-3 3M13 15h4"/>',
  set: '<path d="M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M20 18h0"/><circle cx="16" cy="6" r="2"/><circle cx="10" cy="12" r="2"/><circle cx="18" cy="18" r="2"/>',
  cpu: '<rect x="6" y="6" width="12" height="12" rx="2"/><rect x="9.5" y="9.5" width="5" height="5" rx="1"/><path d="M9 2v3M15 2v3M9 19v3M15 19v3M2 9h3M2 15h3M19 9h3M19 15h3"/>',
  mem: '<rect x="2" y="7" width="20" height="10" rx="2"/><path d="M6 11v2M10 11v2M14 11v2M18 11v2M5 17v3M19 17v3"/>',
  disk: '<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M3 14h18"/><circle cx="17" cy="17" r=".8"/>',
  lan: '<rect x="9" y="3" width="6" height="5" rx="1"/><rect x="3" y="16" width="6" height="5" rx="1"/><rect x="15" y="16" width="6" height="5" rx="1"/><path d="M12 8v4M6 16v-4h12v4"/>',
  net: '<path d="M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0M2 9a15 15 0 0 1 20 0"/><circle cx="12" cy="19.5" r=".8"/>',
  temp: '<path d="M14 14.8V5a2 2 0 0 0-4 0v9.8a4 4 0 1 0 4 0z"/><path d="M12 11v6"/>',
  power: '<rect x="2" y="7" width="17" height="10" rx="2"/><path d="M22 11v2M10.5 9l-2 3h3l-2 3"/>',
  host: '<rect x="3" y="3" width="18" height="7" rx="2"/><rect x="3" y="14" width="18" height="7" rx="2"/><path d="M7 6.5h.01M7 17.5h.01"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  chart: '<path d="M3 3v18h18"/><path d="m7 15 4-5 3 3 5-6"/>',
  home: '<path d="M3 11 12 4l9 7"/><path d="M5 10v10h14V10"/>',
  desktop: '<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>',
  doc: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M9 13h6M9 17h4"/>',
  download: '<path d="M12 4v11M7 10l5 5 5-5M5 20h14"/>',
  upload: '<path d="M12 20V9M7 14l5-5 5 5M5 4h14"/>',
  music: '<path d="M9 18V5l11-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="17" cy="16" r="3"/>',
  image: '<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="m21 16-5-5-9 9"/>',
  video: '<rect x="2" y="5" width="15" height="14" rx="2"/><path d="m17 10 5-3v10l-5-3"/>',
  public: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>',
  templates: '<rect x="4" y="3" width="16" height="18" rx="2"/><path d="M8 8h8M8 12h8M8 16h5"/>',
  trash: '<path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"/>',
  file: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/>',
  code: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M10 12l-2 2 2 2M14 12l2 2-2 2"/>',
  archive: '<rect x="3" y="4" width="18" height="5" rx="1"/><path d="M5 9v10a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V9M10 13h4"/>',
  link: '<path d="M10 14a4 4 0 0 0 6 0l3-3a4 4 0 0 0-6-6l-1 1"/><path d="M14 10a4 4 0 0 0-6 0l-3 3a4 4 0 0 0 6 6l1-1"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  minus: '<path d="M5 12h14"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/>',
  eye: '<path d="M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>',
  eyeoff: '<path d="M3 3l18 18M10.6 5.1A10 10 0 0 1 12 5c6 0 10 7 10 7a17 17 0 0 1-3 3.7M6.6 6.6A17 17 0 0 0 2 12s4 7 10 7a10 10 0 0 0 4.4-1"/><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2"/>',
  list: '<path d="M8 6h13M8 12h13M8 18h13M3.5 6h.01M3.5 12h.01M3.5 18h.01"/>',
  grid: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
  back: '<path d="m15 18-6-6 6-6"/>',
  fwd: '<path d="m9 18 6-6-6-6"/>',
  up: '<path d="m18 15-6-6-6 6"/>',
  down: '<path d="m6 9 6 6 6-6"/>',
  refresh: '<path d="M20 11a8 8 0 1 0-2.3 5.7M20 4v7h-7"/>',
  x: '<path d="M18 6 6 18M6 6l12 12"/>',
  shield: '<path d="M12 3 5 6v5c0 5 3 8 7 10 4-2 7-5 7-10V6z"/><path d="m9 12 2 2 4-4"/>',
  check: '<path d="m5 12 5 5 9-10"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>',
  warn: '<path d="M12 3 2 20h20z"/><path d="M12 10v4M12 17h.01"/>',
  copy: '<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h8"/>',
  cut: '<circle cx="6" cy="18" r="3"/><circle cx="18" cy="18" r="3"/><path d="M8 16 19 4M16 16 5 4"/>',
  paste: '<rect x="5" y="4" width="14" height="17" rx="2"/><path d="M9 4V3h6v1M9 11h6M9 15h4"/>',
  edit: '<path d="M4 20h4L19 9l-4-4L4 16z"/><path d="m14 6 4 4"/>',
  restore: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/>',
  pause: '<rect x="6" y="5" width="4" height="14" rx="1"/><rect x="14" y="5" width="4" height="14" rx="1"/>',
  play: '<path d="M7 5v14l11-7z"/>',
  stop: '<rect x="5" y="5" width="14" height="14" rx="2"/>',
  kill: '<path d="M8 3h8l5 5v8l-5 5H8l-5-5V8z"/><path d="m9 9 6 6M15 9l-6 6"/>',
  tree: '<path d="M5 4v16M5 8h6M5 16h6"/><rect x="11" y="5" width="9" height="6" rx="1.5"/><rect x="11" y="13" width="9" height="6" rx="1.5"/>',
  columns: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16M15 4v16"/>',
  sidebar: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M15 4v16"/>',
  external: '<path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  moon: '<path d="M20 14A8 8 0 1 1 10 4a7 7 0 0 0 10 10z"/>',
  dots: '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>',
  sliders: '<path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/>',
  lock: '<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>',
  wall: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m3 16 5-5 4 4 3-3 6 6"/>',
  zoomin: '<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4M8 11h6M11 8v6"/>',
  zoomout: '<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4M8 11h6"/>',
  swap: '<path d="M7 4v16M7 20l-3-3M7 20l3-3M17 20V4M17 4l-3 3M17 4l3 3"/>',
  save: '<path d="M5 3h11l3 3v13a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2z"/><path d="M8 3v5h7V3M8 21v-7h8v7"/>',
  wrap: '<path d="M4 6h16M4 12h13a3 3 0 0 1 0 6h-4M4 18h5"/><path d="m15 16-2 2 2 2"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
};
// What a terminal gets when Ctrl is held with a character: Ctrl+C is 3. Others pass unchanged.
export const ctrlChar = c => /^[@-_a-z ]$/.test(c) ? String.fromCharCode(c.charCodeAt(0) & 31) : c;
// The last lines of an xterm buffer as text; a line the terminal wrapped at its edge is one line again.
export function bufferText(buf, max = 1000) {
  const out = [];
  for (let i = Math.max(0, buf.length - max); i < buf.length; i++) {
    const l = buf.getLine(i), t = l.translateToString(!buf.getLine(i + 1)?.isWrapped);
    if (l.isWrapped && out.length) out[out.length - 1] += t; else out.push(t);
  }
  return out.join('\n').trimEnd();
}
export const icon = (n, cls = '') => `<svg class="ic ${cls}" viewBox="0 0 24 24" aria-hidden="true">${P[n] || P.file}</svg>`;

// ---------- toasts ----------
export function toast(msg, kind = 'info', ms = 3500) {
  const t = document.createElement('div');
  t.className = 'toast ' + kind; t.setAttribute('role', kind === 'error' ? 'alert' : 'status');
  t.innerHTML = icon(kind === 'error' ? 'warn' : kind === 'ok' ? 'check' : 'info') + `<span class="msg">${esc(msg)}</span>`;
  $('#toasts').append(t);
  const close = () => { t.classList.add('out'); setTimeout(() => t.remove(), 250); };
  if (ms) setTimeout(close, ms);
  return {el: t, close, set: m => { $('.msg', t).textContent = m; }};
}
export const fail = e => toast(e.message || String(e), 'error', 6000);

// ---------- menu ----------
// items: {label, icon, key, danger, disabled, checked, run} | '-' | {header}
let openMenu = null;
export function closeMenu() { openMenu?.remove(); openMenu = null; }
export function menu(items, at) {
  closeMenu();
  const m = document.createElement('div');
  m.className = 'menu'; m.setAttribute('role', 'menu');
  const acts = [];
  for (const it of items.filter(Boolean)) {
    if (it === '-') { m.append(document.createElement('hr')); continue; }
    if (it.header) { const h = document.createElement('div'); h.className = 'mh'; h.textContent = it.header; m.append(h); continue; }
    const b = document.createElement('button');
    b.className = 'mi' + (it.danger ? ' danger' : ''); b.setAttribute('role', 'menuitem'); b.disabled = !!it.disabled;
    b.innerHTML = (it.checked !== undefined ? `<span class="chk">${it.checked ? '✓' : ''}</span>` : it.icon ? icon(it.icon) : '<span class="ic"></span>') +
      `<span>${esc(it.label)}</span>` + (it.key ? `<span class="k">${esc(it.key)}</span>` : '');
    b.onclick = e => { e.stopPropagation(); closeMenu(); it.run?.(); };
    m.append(b); if (!it.disabled) acts.push(b);
  }
  document.body.append(m);
  // at: a MouseEvent (opens at the pointer) or an element (opens under it)
  let x, y;
  if (at instanceof Element) { const r = at.getBoundingClientRect(); x = r.left; y = r.bottom + 6; }
  else { x = at.clientX; y = at.clientY; }
  const w = m.offsetWidth, h = m.offsetHeight;
  const fx = x + w > innerWidth - 8, fy = y + h > innerHeight - 8;
  m.style.left = (fx ? Math.max(8, x - w) : x) + 'px';
  m.style.top = (fy ? Math.max(8, y - h - (at instanceof Element ? at.offsetHeight + 12 : 0)) : y) + 'px';
  m.style.transformOrigin = `${fx ? 'right' : 'left'} ${fy ? 'bottom' : 'top'}`;
  let i = -1;
  const focus = n => { acts[i]?.classList.remove('act'); i = (n + acts.length) % acts.length; acts[i]?.classList.add('act'); acts[i]?.focus(); };
  m.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown') { e.preventDefault(); focus(i + 1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); focus(i - 1); }
    else if (e.key === 'Escape') { e.preventDefault(); closeMenu(); }
    else if (e.key === 'Tab') { e.preventDefault(); focus(i + (e.shiftKey ? -1 : 1)); }
  });
  m.addEventListener('mousemove', e => { const b = e.target.closest('.mi'); if (b) { acts[i]?.classList.remove('act'); i = acts.indexOf(b); } });
  // keyboard-opened menus focus the first item; a right-click has detail 0 in Chrome, so ask pointerType ('' = keyboard) first
  if (!(at instanceof MouseEvent) || (at.pointerType ?? (at.detail ? 'mouse' : '')) === '') focus(0);
  else { m.tabIndex = -1; m.focus(); }
  openMenu = m;
  return m;
}
addEventListener('mousedown', e => { if (openMenu && !openMenu.contains(e.target)) closeMenu(); }, true);
addEventListener('blur', closeMenu);
addEventListener('resize', closeMenu);

// ---------- dialogs ----------
// ask shows a modal; with `value` it has a text field and resolves to its text, else to true. Cancel resolves to null.
export function ask({title, text = '', value, ok = 'OK', danger = false, select}) {
  return new Promise(res => {
    const d = document.createElement('dialog');
    d.innerHTML = `<h2>${esc(title)}</h2>${text ? `<p>${esc(text)}</p>` : ''}` +
      (value !== undefined ? `<input class="input" spellcheck="false" value="${esc(value)}">` : '') +
      `<div class="acts"><button class="btn" value="c">Cancel</button><button class="btn ${danger ? 'danger solid-danger' : 'primary'}" value="ok">${esc(ok)}</button></div>`;
    document.body.append(d);
    const inp = $('input', d);
    const done = v => { d.close(); d.remove(); res(v); };
    d.addEventListener('click', e => { if (e.target === d) done(null); const b = e.target.closest('button'); if (b) done(b.value === 'ok' ? (inp ? inp.value : true) : null); });
    d.addEventListener('cancel', e => { e.preventDefault(); done(null); });
    inp?.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); done(inp.value); } });
    d.showModal();
    if (inp) { inp.focus(); const dot = select ? inp.value.lastIndexOf('.') : -1; inp.setSelectionRange(0, dot > 0 ? dot : inp.value.length); }
    else $(danger ? 'button[value=c]' : 'button[value=ok]', d).focus(); // a stray Enter must not confirm a destructive action
  });
}

// ---------- settings ----------
export const DEFAULTS = {
  theme: 'auto', accent: '#0a84ff', wall: 'aurora', wallImg: '', wallUp: 0, bgBlur: 0, bgDim: 20, panelA: 55, panelBlur: 24, solid: false, still: false,
  dashRefresh: 2, dashRange: 900, tempUnit: 'C', hideVirtual: true,
  filesView: 'list', filesHidden: false, filesPane: true,
  termFont: 14, termFamily: 'mono', termCursor: 'block', termBlink: true, termScroll: 5000, termTheme: 'auto',
};
export const WALLS = {
  aurora: 'radial-gradient(1200px 700px at 15% 10%,#ff7eb3 0,transparent 60%),radial-gradient(1000px 700px at 85% 20%,#4facfe 0,transparent 60%),radial-gradient(900px 800px at 60% 100%,#7b2ff7 0,transparent 60%),#1b1b3a',
  dusk: 'radial-gradient(1100px 700px at 20% 0%,#ff9a5a 0,transparent 60%),radial-gradient(1000px 800px at 90% 90%,#6a3093 0,transparent 60%),linear-gradient(160deg,#2b1055,#7597de)',
  ocean: 'radial-gradient(1000px 700px at 80% 10%,#00c6ff 0,transparent 55%),radial-gradient(900px 800px at 10% 90%,#0072ff 0,transparent 60%),#06142e',
  forest: 'radial-gradient(1000px 700px at 20% 20%,#5ee7a3 0,transparent 55%),radial-gradient(900px 800px at 90% 80%,#0f9b8e 0,transparent 60%),#0b2a24',
  graphite: 'radial-gradient(1000px 700px at 30% 10%,#5b5f6b 0,transparent 60%),radial-gradient(900px 700px at 80% 90%,#2d2f36 0,transparent 60%),#16171b',
  paper: 'radial-gradient(1000px 700px at 20% 10%,#ffd6e0 0,transparent 60%),radial-gradient(900px 800px at 90% 80%,#c9e4ff 0,transparent 60%),#eef0f6',
};
export const ACCENTS = ['#0a84ff', '#5e5ce6', '#bf5af2', '#ff375f', '#ff9f0a', '#30d158', '#64d2ff', '#8e8e93'];
export const S = Object.assign({}, DEFAULTS, JSON.parse(localStorage.getItem('hsm.settings') || '{}'));
export function set(k, v) { S[k] = v; localStorage.setItem('hsm.settings', JSON.stringify(S)); apply(); emit('settings', k); }
// each tab keeps its own hsm.* state in memory, so a reload is the simplest way to drop it all
export function reset() { for (const k of Object.keys(localStorage)) if (k.startsWith('hsm.')) localStorage.removeItem(k); location.reload(); }
export const fileURL = (p, inline) => '/api/files/download?path=' + encodeURIComponent(p) + (inline ? '&inline=1' : '');
const darkQ = matchMedia('(prefers-color-scheme: dark)');
export const isDark = () => S.theme === 'dark' || (S.theme === 'auto' && darkQ.matches);
export function apply() {
  const h = document.documentElement, st = h.style;
  h.dataset.theme = isDark() ? 'dark' : 'light';
  $('meta[name=theme-color]').content = getComputedStyle(h).getPropertyValue('--solid').trim(); // the phone's status bar
  // Text drawn straight on the wallpaper follows the wallpaper's tone, not the theme.
  h.dataset.wall = S.wall === 'paper' ? 'light' : 'dark';
  st.setProperty('--accent', S.accent);
  st.setProperty('--bg-blur', S.bgBlur + 'px');
  st.setProperty('--bg-dim', S.bgDim / 100);
  st.setProperty('--panel-a', S.panelA / 100);
  st.setProperty('--panel-blur', S.panelBlur + 'px');
  h.classList.toggle('solid', S.solid);
  h.classList.toggle('still', S.still);
  const w = $('#wall');
  // An image path from Files wins over the uploaded picture; wallUp is the upload time, so a new upload skips the cache.
  const img = S.wall !== 'image' ? '' : S.wallImg ? fileURL(S.wallImg, true) : S.wallUp ? '/api/wallpaper?v=' + S.wallUp : '';
  if (w) w.style.background = img ? `center/cover no-repeat url("${img}"), #222` : WALLS[S.wall] || WALLS.aurora;
}
darkQ.addEventListener('change', () => { apply(); emit('settings', 'theme'); });

// ---------- charts ----------
const css = name => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
const tipEl = () => $('#tip') || Object.assign(document.body.appendChild(document.createElement('div')), {id: 'tip', className: 'tip', hidden: true});

// niceStep rounds a tick step up to 1, 2 or 5 times a power of ten; with unit 1024 it counts in whole B/KiB/MiB/GiB.
export function niceStep(v, unit = 1) {
  if (!(v > 0) || (unit !== 1 && v < 1)) return 1; // no fractional bytes
  const u = unit === 1 ? 1 : unit ** Math.max(0, Math.floor(Math.log(v) / Math.log(unit)));
  const x = v / u, p = 10 ** Math.floor(Math.log10(x)), f = x / p;
  return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * p * u;
}

// axis picks round y ticks [lo, hi] by step: fixed ranges split in 4, auto ranges get about 3 steps with headroom.
export function axis(vals, {fixed, floor, unit = 1}) {
  if (fixed) return {lo: fixed[0], hi: fixed[1], step: (fixed[1] - fixed[0]) / 4};
  const mx = Math.max(0, ...vals), mn = vals.length ? Math.min(...vals) : 0;
  if (floor === null) {
    const step = niceStep(Math.max(mx - mn, 10) / 3); // at least 10 units, so a 1 °C wobble is not drawn as a spike
    return {lo: Math.floor((mn - step / 2) / step) * step, hi: Math.ceil((mx + step / 2) / step) * step, step};
  }
  const step = niceStep(mx / 3, unit);
  return {lo: floor, hi: Math.max(step, Math.ceil(mx * 1.05 / step) * step), step};
}

// LineChart draws time series on a canvas: 2 px lines, recessive grid, crosshair and tooltip on hover.
// series: [{key, name, color: '--s1'}]; fmt formats y values; fixed: [min, max] or null for an auto range from 0
// (floor: null fits the range to the data); unit: 1024 puts byte axes on whole KiB/MiB steps.
export class LineChart {
  constructor(el, {series, fmt, fixed = null, area = false, floor = 0, unit = 1}) {
    Object.assign(this, {el, series, fmt, fixed, area, floor, unit, data: [], span: 900e3, hover: -1});
    el.classList.add('chart');
    this.cv = document.createElement('canvas'); el.append(this.cv);
    this.ro = new ResizeObserver(() => this.draw()); this.ro.observe(el);
    this.cv.addEventListener('pointermove', e => { this.mx = e.offsetX; this.draw(); this.tip(e); });
    this.cv.addEventListener('pointerleave', () => { this.mx = null; tipEl().hidden = true; this.draw(); });
  }
  set(data, span) { this.data = data; this.span = span; this.draw(); }
  scale() {
    const now = this.data.length ? this.data[this.data.length - 1].t : Date.now(), t0 = now - this.span;
    const pts = this.data.filter(p => p.t >= t0);
    return {now, t0, pts, ...axis(pts.flatMap(p => this.series.map(s => p[s.key])), this)};
  }
  draw() {
    const W = this.el.clientWidth, H = this.el.clientHeight; if (!W || !H) return;
    const dpr = devicePixelRatio || 1, cv = this.cv;
    if (cv.width !== W * dpr || cv.height !== H * dpr) { cv.width = W * dpr; cv.height = H * dpr; cv.style.width = W + 'px'; cv.style.height = H + 'px'; }
    const g = cv.getContext('2d'); g.setTransform(dpr, 0, 0, dpr, 0, 0); g.clearRect(0, 0, W, H);
    const {now, t0, pts, lo, hi, step} = this.s = this.scale();
    g.font = '11px ' + css('--font'); g.textBaseline = 'middle';
    const ticks = []; for (let v = lo; v <= hi + step / 2; v += step) ticks.push([v, this.fmt(v, true)]);
    // the gutter fits the widest y label, so "150 KiB/s" is not clipped to "50 KiB/s"
    const L = Math.ceil(Math.max(...ticks.map(([, s]) => g.measureText(s).width))) + 12, R = 8, T = 6, B = 20, pw = W - L - R, ph = H - T - B;
    const X = t => L + (t - t0) / this.span * pw, Y = v => T + ph - (clamp(v, lo, hi) - lo) / (hi - lo) * ph;
    Object.assign(this, {X, L, pw});
    // grid and y labels
    g.strokeStyle = css('--line'); g.fillStyle = css('--text-3'); g.lineWidth = 1;
    for (const [v, s] of ticks) {
      const y = Math.round(Y(v)) + .5;
      g.beginPath(); g.moveTo(L, y); g.lineTo(W - R, y); g.stroke();
      g.textAlign = 'right'; g.fillText(s, L - 6, y);
    }
    // x labels: 4 ticks
    g.textAlign = 'center';
    for (let i = 0; i <= 3; i++) { const t = t0 + this.span * i / 3; g.fillText(time(t), clamp(X(t), L + 18, W - R - 18), H - 8); }
    if (pts.length < 2) { g.fillText('Collecting data…', L + pw / 2, T + ph / 2); return; }
    // the server keeps history only since it started: mark the part of the range it has not collected yet
    const x0 = X(pts[0].t);
    if (x0 - L > 40) {
      g.fillStyle = css('--fill'); g.fillRect(L, T, x0 - L, ph);
      g.fillStyle = css('--text-3'); g.fillText('No data yet', L + (x0 - L) / 2, T + ph / 2);
    }
    // lines; a gap over 3 samples (e.g. the server was down) breaks the line
    for (const s of this.series) {
      const col = css(s.color);
      g.beginPath(); let prev = null;
      for (const p of pts) { const x = X(p.t), y = Y(p[s.key]); if (!prev || p.t - prev.t > 6500) g.moveTo(x, y); else g.lineTo(x, y); prev = p; }
      g.strokeStyle = col; g.lineWidth = 2; g.lineJoin = 'round'; g.stroke();
      if (this.area && this.series.length === 1) {
        g.lineTo(X(pts[pts.length - 1].t), Y(lo)); g.lineTo(X(pts[0].t), Y(lo)); g.closePath();
        const gr = g.createLinearGradient(0, T, 0, T + ph); gr.addColorStop(0, col + '55'); gr.addColorStop(1, col + '00');
        g.fillStyle = gr; g.fill();
      }
    }
    // crosshair
    if (this.mx != null && this.mx >= L) {
      const t = t0 + (this.mx - L) / pw * this.span;
      let best = pts[0]; for (const p of pts) if (Math.abs(p.t - t) < Math.abs(best.t - t)) best = p;
      this.hp = best; const x = Math.round(X(best.t)) + .5;
      g.strokeStyle = css('--text-3'); g.lineWidth = 1; g.setLineDash([3, 3]); g.beginPath(); g.moveTo(x, T); g.lineTo(x, T + ph); g.stroke(); g.setLineDash([]);
      for (const s of this.series) {
        g.beginPath(); g.arc(x, Y(best[s.key]), 4, 0, 7); g.fillStyle = css(s.color); g.fill();
        g.lineWidth = 2; g.strokeStyle = css('--solid'); g.stroke();
      }
    } else this.hp = null;
  }
  tip(e) {
    const t = tipEl(), p = this.hp;
    if (!p) { t.hidden = true; return; }
    t.innerHTML = `<div class="t">${esc(new Date(p.t).toLocaleTimeString())}</div>` +
      this.series.map(s => `<div class="row"><i class="dot" style="background:var(${s.color})"></i>${esc(s.name)}<b>${esc(this.fmt(p[s.key]))}</b></div>`).join('');
    t.hidden = false;
    const w = t.offsetWidth;
    t.style.left = (e.clientX + 14 + w > innerWidth ? e.clientX - w - 14 : e.clientX + 14) + 'px';
    t.style.top = (e.clientY + 14) + 'px';
  }
}

// donut returns an SVG ring; segs: [{v, color}] in percent of the whole. Segments are separated by a 2 px gap.
export function donut(segs, center, sub) {
  const r = 42, C = 2 * Math.PI * r; let off = 0;
  const arcs = segs.filter(s => s.v > 0.2).map(s => {
    const len = Math.max(0, s.v / 100 * C - 2.5);
    const a = `<circle r="${r}" cx="50" cy="50" fill="none" stroke="var(${s.color})" stroke-width="11" stroke-linecap="butt"
      stroke-dasharray="${len} ${C - len}" stroke-dashoffset="${-off}" transform="rotate(-90 50 50)"><title>${esc(s.title || '')}</title></circle>`;
    off += s.v / 100 * C; return a;
  }).join('');
  return `<svg viewBox="0 0 100 100" class="donut"><circle r="${r}" cx="50" cy="50" fill="none" stroke="var(--fill-2)" stroke-width="11"/>${arcs}
    <text x="50" y="${sub ? 49 : 54}" text-anchor="middle" class="dv">${esc(center)}</text>${sub ? `<text x="50" y="64" text-anchor="middle" class="ds">${esc(sub)}</text>` : ''}</svg>`;
}
