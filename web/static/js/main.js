// Shell: tab router, keyboard shortcuts, clock and the "no session" overlay.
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

on('unauth', () => { $('#unauth').hidden = false; });
on('open-term', () => { location.hash = '#term'; });

const tick = () => { $('#clock').textContent = new Date().toLocaleTimeString([], {hour: '2-digit', minute: '2-digit'}); };
tick(); setInterval(tick, 10e3);
api('/api/dashboard?since=' + Date.now()).then(d => { $('#host').textContent = d.now.host.name; }).catch(() => {});
route();
