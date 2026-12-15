// Shell: tab router, keyboard shortcuts, clock and the sign-in form.
import {$, $$, icon, apply, api, on, closeMenu} from './core.js';
import * as dash from './dash.js';
import * as proc from './proc.js';
import * as files from './files.js';
import * as term from './term.js';
import * as set from './settings.js';

const TABS = {dash: ['Dashboard', 'dash', dash], proc: ['Processes', 'proc', proc], files: ['Files', 'files', files], term: ['Terminal', 'term', term], set: ['Settings', 'set', set]};
apply();
$('.logo').innerHTML = icon('host', 'lg');
$('.lockic').innerHTML = icon('lock', 'xl');
for (const a of $$('#tabs a')) { const [label, ic] = TABS[a.hash.slice(1)]; a.innerHTML = icon(ic) + `<span>${label}</span>`; }

const started = new Set();
let cur = null;
function route() {
  // A view transition cross-fades page snapshots, so the glass blur stays on during the fade.
  if (!cur || !document.startViewTransition || document.documentElement.classList.contains('still')) swap();
  else document.startViewTransition(swap);
}
function swap() {
  // Read the hash now, not when route() ran: a quick A->B->A must end on A.
  const h = TABS[location.hash.slice(1)] ? location.hash.slice(1) : 'dash';
  if (h === cur) return;
  closeMenu();
  if (cur) { TABS[cur][2].hide?.(); $('#' + cur).hidden = true; }
  cur = h;
  for (const a of $$('#tabs a')) { const on = a.hash === '#' + h; a.classList.toggle('on', on); a.setAttribute('aria-current', on ? 'page' : 'false'); }
  const el = $('#' + h); el.hidden = false;
  const mod = TABS[h][2];
  if (!started.has(h)) { started.add(h); mod.init(el); }
  mod.show?.();
  document.title = TABS[h][0] + ' · HomeServerManager';
}
addEventListener('hashchange', route);

addEventListener('keydown', e => {
  if (e.altKey && !e.ctrlKey && /^[1-5]$/.test(e.key)) { e.preventDefault(); location.hash = $$('#tabs a')[+e.key - 1].hash; return; }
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
on('open-term', () => { location.hash = '#term'; });

const tick = () => { $('#clock').textContent = new Date().toLocaleTimeString([], {hour: '2-digit', minute: '2-digit'}); };
tick(); setInterval(tick, 10e3);
api('/api/dashboard?since=' + Date.now()).then(d => { $('#host').textContent = d.now.host.name; }).catch(() => {});
route();
