// Processes: a table like KDE System Monitor's, with tree view, column chooser, signals and nice.
// Text from /proc is user-controlled, so it only goes through esc().
import {$, $$, esc, api, icon, bytes, rate, pct, level, menu, ask, fail, toast, clamp} from './core.js';

const STATES = {R: 'Running', S: 'Sleeping', D: 'Disk wait', T: 'Stopped', t: 'Traced', Z: 'Zombie', I: 'Idle', X: 'Dead'};
const COLS = [
  {k: 'name', t: 'Name', def: 1, v: p => p.name},
  {k: 'user', t: 'User', def: 1, v: p => p.user},
  {k: 'pid', t: 'PID', def: 1, num: 1, v: p => p.pid},
  {k: 'cpu', t: 'CPU', def: 1, num: 1, v: p => p.cpu, f: p => p.cpu.toFixed(1) + '%', bar: p => p.cpu},
  {k: 'rss', t: 'Memory', def: 1, num: 1, v: p => p.rss, f: p => bytes(p.rss), bar: (p, s) => s.memTotal ? p.rss / s.memTotal * 100 : 0},
  {k: 'shared', t: 'Shared', def: 0, num: 1, v: p => p.shared, f: p => bytes(p.shared)},
  {k: 'readBps', t: 'Read', def: 1, num: 1, v: p => p.readBps, f: p => rate(p.readBps)},
  {k: 'writeBps', t: 'Write', def: 1, num: 1, v: p => p.writeBps, f: p => rate(p.writeBps)},
  {k: 'state', t: 'Status', def: 1, v: p => p.state, f: p => STATES[p.state] || p.state},
  {k: 'threads', t: 'Threads', def: 0, num: 1, v: p => p.threads},
  {k: 'nice', t: 'Nice', def: 1, num: 1, v: p => p.nice},
  {k: 'start', t: 'Started', def: 0, num: 1, v: p => p.start, f: p => new Date(p.start * 1000).toLocaleString()},
  {k: 'ppid', t: 'Parent', def: 0, num: 1, v: p => p.ppid},
  {k: 'cmd', t: 'Command', def: 0, v: p => p.cmd || '', f: p => p.cmd || '(hidden)'},
];
const ACTIONS = [['TERM', 'Terminate', 'x', 'Ask the process to quit'], ['KILL', 'Kill', 'kill', 'Stop it at once; unsaved work is lost'],
  ['STOP', 'Pause', 'pause', ''], ['CONT', 'Continue', 'play', ''], ['HUP', 'Hang up', 'refresh', 'Often makes a daemon reload its settings'], ['INT', 'Interrupt', 'stop', 'Same as Ctrl+C']];

const st = Object.assign({scope: 'own', tree: false, sort: 'cpu', desc: true, cols: COLS.filter(c => c.def).map(c => c.k)}, JSON.parse(localStorage.getItem('hsm.proc') || '{}'));
const save = () => localStorage.setItem('hsm.proc', JSON.stringify(st));
let root, data = null, sel = null, q = '', paused = false, live = false, timer = 0, order = [];

export function init(el) {
  root = el;
  el.innerHTML = `<div class="proc">
    <div class="chips4" id="p-sum"></div>
    <div class="glass panel">
      <div class="toolbar">
        <label class="search">${icon('search')}<input class="input" id="p-q" placeholder="Filter by name, user or PID" title="Matches name, user, PID or command line" spellcheck="false"></label>
        <div class="seg" id="p-scope"><button data-s="own">${icon('user')}My processes</button><button data-s="all">All</button></div>
        <button class="btn" id="p-tree">${icon('tree')}Tree</button>
        <span class="sp"></span><span class="faint tnum" id="p-count"></span>
        <button class="btn" id="p-pause">${icon('pause')}<span>Pause</span></button>
        <button class="btn icon" id="p-cols" title="Columns">${icon('columns')}</button>
      </div>
      <div class="tbl-wrap scroll"><table class="table" id="p-tbl"><thead></thead><tbody></tbody></table></div>
      <div class="details" id="p-det"></div>
    </div></div>`;
  $('#p-q').addEventListener('input', e => { q = e.target.value.trim().toLowerCase(); render(); });
  $('#p-scope').addEventListener('click', e => { const b = e.target.closest('button'); if (b) { st.scope = b.dataset.s; save(); render(); } });
  $('#p-tree').addEventListener('click', () => { st.tree = !st.tree; save(); render(); });
  $('#p-pause').addEventListener('click', () => { paused = !paused; render(); if (!paused) poll(); });
  $('#p-cols').addEventListener('click', e => menu([{header: 'Columns'}, ...COLS.map(c => ({label: c.t, checked: st.cols.includes(c.k), disabled: c.k === 'name',
    run: () => { st.cols = COLS.map(x => x.k).filter(k => k === c.k ? !st.cols.includes(k) : st.cols.includes(k)); save(); render(); }}))], e.currentTarget));
  const tbl = $('#p-tbl');
  tbl.tHead.addEventListener('click', e => {
    const k = e.target.closest('th')?.dataset.k; if (!k) return;
    st.desc = st.sort === k ? !st.desc : !!COLS.find(c => c.k === k).num; st.sort = k; save(); render();
  });
  tbl.tBodies[0].addEventListener('click', e => { const tr = e.target.closest('tr'); if (tr) { sel = +tr.dataset.pid; render(); } });
  tbl.tBodies[0].addEventListener('contextmenu', e => {
    const tr = e.target.closest('tr'); if (!tr) return;
    e.preventDefault(); sel = +tr.dataset.pid; render(); rowMenu(e);
  });
  $('#p-det').addEventListener('click', e => {
    const b = e.target.closest('button'); if (!b || sel == null) return;
    if (b.dataset.sig) signal(sel, b.dataset.sig);
    if (b.id === 'p-setnice') act(sel, 'nice', {nice: clamp(+$('#p-nice').value, -20, 19)});
    if (b.id === 'p-more') rowMenu(b);
  });
  document.addEventListener('visibilitychange', () => { if (live && !document.hidden) poll(); });
}
export function show() { live = true; poll(); }
export function hide() { live = false; clearTimeout(timer); }

export function keys(e) {
  if (e.target.closest('input,textarea,dialog')) { if (e.key === 'Escape' && e.target.id === 'p-q') { e.target.value = ''; q = ''; render(); e.target.blur(); } return; }
  if ((e.ctrlKey && e.key === 'f') || e.key === '/') { e.preventDefault(); $('#p-q').focus(); return; }
  if (!data) return;
  const i = order.indexOf(sel);
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault(); sel = order[clamp(i + (e.key === 'ArrowDown' ? 1 : -1), 0, order.length - 1)]; render();
    $('#p-tbl tr.sel')?.scrollIntoView({block: 'nearest'});
  } else if (sel != null && e.key === 'Delete') { e.preventDefault(); signal(sel, e.shiftKey ? 'KILL' : 'TERM'); }
  else if (e.key === 'Escape') { sel = null; render(); }
  else if (e.key === ' ') { e.preventDefault(); $('#p-pause').click(); }
}

async function poll() {
  clearTimeout(timer);
  if (!live || document.hidden) return;
  if (!paused) try { data = await api('/api/processes'); render(); } catch (e) { if (!data) fail(e); }
  timer = setTimeout(poll, 2000);
}

const procOf = pid => data?.procs.find(p => p.pid === pid);
const sorter = list => {
  const c = COLS.find(c => c.k === st.sort) || COLS[0];
  return list.sort((a, b) => { const x = c.v(a), y = c.v(b); const r = typeof x === 'string' ? x.localeCompare(y) : x - y; return (st.desc ? -r : r) || a.pid - b.pid; });
};
// Tree: children sit under their parent; a process whose parent is filtered out becomes a root.
// g is the row's colour group, pg its parent's, k whether it has children shown.
// lines[j] is the group colour of the guide at level j+1 that runs on past this row (0: no guide there).
export function treeRows(list, sort = sorter) {
  const ids = new Set(list.map(p => p.pid)), kids = new Map(), roots = [];
  for (const p of list) if (ids.has(p.ppid) && p.ppid !== p.pid) (kids.get(p.ppid) || kids.set(p.ppid, []).get(p.ppid)).push(p); else roots.push(p);
  // a group is a root or a root's child that has children (one user's systemd holds nearly everything);
  // groups take the categorical colours in order, neighbours always differ, the 8th group reuses the 1st
  let n = 0;
  const grp = (p, d, g) => d <= 1 && kids.has(p.pid) ? n++ % 7 + 1 : g;
  const out = [], walk = (p, d, last, lines, g, pg) => {
    const k = sort(kids.get(p.pid) || []);
    out.push({p, d, last, lines, g, pg, k: k.length > 0});
    // a process with children always has a group (>= 1), so 0 never hides a real guide
    k.forEach((c, i) => walk(c, d + 1, i === k.length - 1, d ? [...lines, last ? 0 : pg] : [], grp(c, d + 1, g), g));
  };
  for (const r of sort(roots)) walk(r, 0, true, [], grp(r, 0, 0), 0);
  return out;
}
// guides: CSS lines across the full row height, so they join up between rows. Each vertical line runs down from the
// centre of the parent's icon. Geometry: td padding 10, .tw is d*IND wide, flex gap 8, icon 22 (see .pi in app.css).
const IND = 24, mid = d => 10 + d * IND + 8 + 11 - 1; // left edge of a 2 px line through the centre of a depth-d icon
const line = (x, g, cls = '') => `<i class="${cls}" style="left:${x}px${g ? `;--g:var(--s${g})` : ''}"></i>`;
const guides = ({d, last, lines, g, pg, k}) => {
  let h = '';
  for (let j = 1; j < d; j++) if (lines[j - 1]) h += line(mid(j - 1), lines[j - 1]);
  if (d) h += line(mid(d - 1), pg, last ? 'end' : '') + line(mid(d - 1), pg, 'h');
  if (k) h += line(mid(d), g, 'down');
  return h;
};

function render() {
  if (!data) return;
  const s = data.summary, memP = s.memTotal ? s.memUsed / s.memTotal * 100 : 0, loadP = s.load[0] / s.cores * 100;
  $('#p-sum').innerHTML = [
    ['cpu', 'CPU', pct(s.cpu, 1), s.cpu, `${s.cores} threads`],
    ['mem', 'Memory', bytes(s.memUsed), memP, `of ${bytes(s.memTotal)}`],
    ['chart', 'Load', s.load[0].toFixed(2), loadP, s.load.slice(1).map(x => x.toFixed(2)).join(' · ') + ' (5, 15 min)'],
    ['proc', 'Processes', String(s.procs), null, paused ? 'Paused' : 'Updated every 2 s'],
  ].map(([ic, t, v, p, sub]) => `<div class="glass sumc"><div class="sumc-h">${icon(ic)}<span>${t}</span></div><b class="tnum">${esc(v)}</b>
    ${p == null ? '' : `<div class="meter"><i class="${level(p, 75, 95) === 'good' ? '' : level(p, 75, 95)}" style="width:${clamp(p, 0, 100)}%"></i></div>`}<span class="faint">${esc(sub)}</span></div>`).join('');

  for (const b of $$('#p-scope button')) b.classList.toggle('on', b.dataset.s === st.scope);
  $('#p-tree').classList.toggle('on', st.tree);
  $('#p-pause').classList.toggle('on', paused);
  $('#p-pause').title = paused ? 'Resume' : 'Pause'; // phones hide the text
  $('#p-pause').innerHTML = icon(paused ? 'play' : 'pause') + `<span>${paused ? 'Resume' : 'Pause'}</span>`;

  const cols = COLS.filter(c => st.cols.includes(c.k));
  $('#p-tbl').tHead.innerHTML = '<tr>' + cols.map(c => `<th data-k="${c.k}" class="${c.num ? 'r' : ''} ${st.sort === c.k ? 'sorted' : ''}">${esc(c.t)}${st.sort === c.k ? icon(st.desc ? 'down' : 'up') : ''}</th>`).join('') + '</tr>';
  const list = data.procs.filter(p => (st.scope === 'all' || p.own) &&
    (!q || p.name.toLowerCase().includes(q) || p.user.toLowerCase().includes(q) || String(p.pid) === q || (p.cmd || '').toLowerCase().includes(q)));
  const rows = st.tree ? treeRows(list) : sorter(list).map(p => ({p, d: 0}));
  order = rows.map(r => r.p.pid);
  $('#p-count').textContent = `${list.length} of ${data.procs.length}`;
  $('#p-tbl').tBodies[0].innerHTML = rows.map(row => { const {p, d, g} = row; return (
    `<tr class="${p.own ? '' : 'foreign'} ${p.pid === sel ? 'sel' : ''}" data-pid="${p.pid}">` + cols.map((c, i) => {
      const val = esc(c.f ? c.f(p) : c.v(p));
      if (i === 0) return `<td class="nm"${g ? ` style="--g:var(--s${g})"` : ''}>${st.tree ? `<span class="tw" style="width:${d * IND}px">${guides(row)}</span>` : ''}<span class="pi${g ? ' grp' : ''}">${esc((p.name[0] || '?').toUpperCase())}</span>${val}</td>`;
      if (c.k === 'state') return `<td><span class="st st-${p.state === 't' ? 'T' : esc(p.state)}"></span>${val}</td>`;
      if (c.bar) { const b = c.bar(p, s); return `<td class="r heat" style="--h:${clamp(b, 0, 100)}">${val}</td>`; }
      return `<td class="${c.num ? 'r' : ''}">${val}</td>`;
    }).join('') + '</tr>'); }).join('');
  if (!rows.length) $('#p-tbl').tBodies[0].innerHTML = `<tr><td colspan="${cols.length}"><div class="empty">${icon('search', 'lg')}No processes match</div></td></tr>`;
  details();
}

function details() {
  const d = $('#p-det'), p = procOf(sel);
  if (p && ['p-nice', 'p-setnice'].includes(document.activeElement?.id) && d.dataset.pid === String(p.pid)) return; // a rebuild would drop the number being typed
  d.dataset.pid = p?.pid ?? '';
  if (!p) { d.innerHTML = `<span class="faint">${icon('info')} Select a process to send it a signal or change its priority. Right-click for more. Del terminates, Shift+Del kills.</span>`; return; }
  const dis = p.own ? '' : 'disabled title="Only your own processes"';
  d.innerHTML = `<div class="who"><span class="pi lg">${esc((p.name[0] || '?').toUpperCase())}</span><div class="ell"><b>${esc(p.name)}</b>
    <div class="faint ell mono" title="${esc(p.cmd || '')}">PID ${p.pid} · ${esc(p.user)} · ${esc(STATES[p.state] || p.state)}${p.cmd ? ' · ' + esc(p.cmd) : ''}</div></div></div>
    <span class="sp"></span>
    ${ACTIONS.slice(0, 4).map(([sig, label, ic, tip]) => `<button class="btn ${sig === 'KILL' ? 'danger' : ''}" data-sig="${sig}" ${dis} title="${esc(tip)}">${icon(ic)}${label}</button>`).join('')}
    <label class="nice">Nice <input class="input" type="number" id="p-nice" min="-20" max="19" value="${p.nice}" ${dis}></label>
    <button class="btn" id="p-setnice" ${dis}>Set</button>
    <button class="btn icon" id="p-more" title="More">${icon('dots')}</button>`;
}

function rowMenu(at) {
  const p = procOf(sel); if (!p) return;
  menu([{header: `${p.name} · ${p.pid}`},
    ...ACTIONS.map(([sig, label, ic]) => ({label, icon: ic, danger: sig === 'KILL', disabled: !p.own, key: sig === 'TERM' ? 'Del' : sig === 'KILL' ? 'Shift+Del' : '', run: () => signal(p.pid, sig)})),
    '-',
    {label: 'Lower priority (nice +5)', icon: 'down', disabled: !p.own || p.nice >= 19, run: () => act(p.pid, 'nice', {nice: Math.min(19, p.nice + 5)})},
    {label: 'Copy PID', icon: 'copy', run: () => copy(String(p.pid))},
    {label: 'Copy command', icon: 'copy', disabled: !p.cmd, run: () => copy(p.cmd)},
    {label: 'Show only this user', icon: 'user', run: () => { $('#p-q').value = p.user; q = p.user.toLowerCase(); st.scope = 'all'; render(); }},
  ], at);
}
const copy = s => navigator.clipboard.writeText(s).then(() => toast('Copied', 'ok', 1500), fail);

async function signal(pid, sig) {
  const p = procOf(pid);
  if (sig === 'KILL' && !await ask({title: `Kill ${p?.name ?? pid}?`, text: 'The process stops at once and cannot save its work.', ok: 'Kill', danger: true})) return;
  act(pid, 'signal', {signal: sig});
}

async function act(pid, kind, body) {
  try {
    await api(`/api/processes/${pid}/${kind}`, {method: 'POST', body});
    // the snapshot is up to 2 s old, so show the expected result now; the next poll confirms it
    const p = procOf(pid);
    if (p) { if (kind === 'nice') p.nice = body.nice; else if (body.signal === 'STOP') p.state = 'T'; else if (body.signal === 'CONT') p.state = 'S'; }
    toast(kind === 'nice' ? `Nice set to ${body.nice}` : `Sent ${body.signal} to ${p?.name ?? pid}`, 'ok', 2000);
    render();
  } catch (e) { fail(e); }
}
