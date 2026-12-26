// Shell: tab router, keyboard shortcuts, clock and the sign-in form.
import {$, $$, icon, apply, api, on, closeMenu} from './core.js';
import * as dash from './dash.js';
import * as proc from './proc.js';
import * as files from './files.js';
import * as term from './term.js';
import * as net from './net.js';
import * as set from './settings.js';

const TABS = {dash: ['Dashboard', 'dash', dash], proc: ['Processes', 'proc', proc], files: ['Files', 'files', files], term: ['Terminal', 'term', term], net: ['Network', 'lan', net], set: ['Settings', 'set', set]};
apply();
$('.logo').innerHTML = icon('host', 'lg');
$('.lockic').innerHTML = icon('lock', 'xl');
for (const a of $$('#tabs a')) { const [label, ic] = TABS[a.hash.slice(1)]; a.innerHTML = icon(ic) + `<span>${label}</span>`; }

const started = new Set();
const ORDER = Object.keys(TABS);
// Keep in step with the .pill transition in app.css.
const SLIDE = {duration: 420, easing: 'cubic-bezier(.32,.72,0,1)'};
const pill = document.createElement('i');
pill.className = 'pill';
pill.setAttribute('aria-hidden', 'true');
$('#tabs').prepend(pill);
let cur = null, slide = [];

// The pill under the current tab moves with transform and width, so it slides from tab to tab.
function place() {
  const a = $('#tabs a.on');
  if (a) { pill.style.width = a.offsetWidth + 'px'; pill.style.transform = `translateX(${a.offsetLeft}px)`; }
}
// On a resize (or the first layout) jump into place; the transition is only for tab changes.
new ResizeObserver(() => { pill.classList.remove('ready'); place(); requestAnimationFrame(() => pill.classList.add('ready')); }).observe($('#tabs'));

// End any running slide at once: only the current view stays shown.
function settle() {
  for (const a of slide) a.cancel();
  slide = [];
  for (const v of $$('#views > .view')) { v.classList.remove('out'); if (v.id !== cur) v.hidden = true; }
}

function route() {
  const h = TABS[location.hash.slice(1)] ? location.hash.slice(1) : 'dash';
  if (h === cur) return;
  // A change during a slide sends the half-arrived view out from where it is now, not from its resting place.
  const from = slide.length ? getComputedStyle($('#' + cur)).transform : 'none';
  settle();
  closeMenu();
  const old = cur;
  if (old) TABS[old][2].hide?.();
  cur = h;
  for (const a of $$('#tabs a')) { const on = a.hash === '#' + h; a.classList.toggle('on', on); a.setAttribute('aria-current', on ? 'page' : 'false'); }
  place();
  const el = $('#' + h); el.hidden = false;
  const mod = TABS[h][2];
  if (!started.has(h)) { started.add(h); mod.init(el); }
  mod.show?.();
  document.title = TABS[h][0] + ' · HomeServerManager';
  if (!old) return;
  const o = $('#' + old);
  // WAAPI ignores the CSS reduced-motion rules, so check them here.
  if (document.documentElement.classList.contains('still') || matchMedia('(prefers-reduced-motion: reduce)').matches) { o.hidden = true; return; }
  // Transform only: opacity on a view would turn off the backdrop blur of the panels inside it.
  const dir = ORDER.indexOf(h) > ORDER.indexOf(old) ? 1 : -1, off = d => `translateX(calc(${d} * (100% + 32px)))`;
  o.hidden = false; o.classList.add('out');
  slide = [el.animate([{transform: off(dir)}, {transform: 'none'}], SLIDE), o.animate([{transform: from}, {transform: off(-dir)}], SLIDE)];
  slide[1].onfinish = settle;
}
addEventListener('hashchange', route);

addEventListener('keydown', e => {
  if (e.altKey && !e.ctrlKey && /^[1-6]$/.test(e.key)) { e.preventDefault(); location.hash = $$('#tabs a')[+e.key - 1].hash; return; }
  TABS[cur]?.[2].keys?.(e);
});

// Any 401 shows the sign-in form over the page; a good sign-in reloads so every tab starts fresh with the new session.
on('unauth', () => {
  if (!$('#unauth').hidden) return;
  $('#unauth').hidden = false;
  $('#login input').focus();
});
$('#login').addEventListener('submit', async e => {
  e.preventDefault();
  const f = e.target, err = $('.err', f);
  f.querySelector('button').disabled = true;
  try {
    await api('/api/login', {method: 'POST', body: {user: f.elements.user.value.trim(), password: f.password.value}});
    location.reload();
  } catch (x) {
    err.textContent = x.message; err.hidden = false;
    f.password.select();
  } finally { f.querySelector('button').disabled = false; }
});
dash.links.then(h => { $('#login-links').innerHTML = h; });
on('open-term', () => { location.hash = '#term'; });

const tick = () => { $('#clock').textContent = new Date().toLocaleTimeString([], {hour: '2-digit', minute: '2-digit'}); };
tick(); setInterval(tick, 10e3);
api('/api/dashboard?since=' + Date.now()).then(d => { $('#host').textContent = d.now.host.name; }).catch(() => {});
route();
