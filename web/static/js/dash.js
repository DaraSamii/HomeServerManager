// Dashboard: live status, donuts, history charts and detail cards. Polls only while the tab and the page are visible.
import {$, $$, esc, api, icon, S, set, on, bytes, rate, dur, pct, temp, level, date, LineChart, donut, menu} from './core.js';

// [id, title, icon, grid span class]
const CARDS = [
  ['overview', 'Overview', 'chart', 'w9'],
  ['health', 'Status', 'info', 'w3 r2'],
  ['cpuHist', 'CPU usage', 'cpu', 'w9'],
  ['memHist', 'Memory and swap', 'mem', 'w4'],
  ['tempHist', 'CPU temperature', 'temp', 'w4'],
  ['netHist', 'Network traffic', 'net', 'w4'],
  ['memory', 'Memory', 'mem', 'w3'],
  ['power', 'Power', 'power', 'w3'],
  ['cores', 'CPU threads', 'cpu', 'w6'],
  ['sensors', 'Sensors', 'temp', 'w8'],
  ['ioHist', 'Disk activity', 'disk', 'w4'],
  ['storage', 'Storage', 'disk', 'w8'],
  ['ifaces', 'Network connections', 'net', 'w4'],
  ['top', 'Top processes', 'proc', 'w12'],
];
// Plain names for network interfaces; the kernel name stays visible under them.
const NETS = [[/^(docker\d|br-[0-9a-f]{12}$)/, 'Docker network'], [/^veth/, 'Container'], [/^(wg|tun|tailscale|ppp|zt)/, 'VPN'], [/^virbr/, 'Virtual machines']];
// percent as df counts it: blocks reserved for root are neither used nor free
export const diskP = d => d && d.used + d.free ? d.used / (d.used + d.free) * 100 : 0;
export const fullest = disks => [...disks].sort((a, b) => diskP(b) - diskP(a)).slice(0, 3);
export const netName = x => x.wifi ? 'Wi-Fi' : !x.virtual ? (/^ww/.test(x.name) ? 'Mobile data' : 'LAN') : NETS.find(([re]) => re.test(x.name))?.[1] ?? 'Virtual network';
const RANGES = [[300, '5 min'], [900, '15 min'], [3600, '1 hour']];
const st = Object.assign({folded: [], hidden: []}, JSON.parse(localStorage.getItem('hsm.dash') || '{}'));
const save = () => localStorage.setItem('hsm.dash', JSON.stringify(st));

// Buttons that open other pages; main.js shows them below the sign-in form too. The server lets only http and https through.
export const links = api('/api/links').then(ls => ls.map(l => `<a class="btn" href="${esc(l.url)}">${icon('external')}${esc(l.name)}</a>`).join('')).catch(() => '');

let root, hist = [], now = null, top = null, timer = 0, live = false, charts = {}, failed = 0;

export function init(el) {
  root = el;
  el.innerHTML = `<div class="dash scroll">
    <header class="dash-h">
      <div class="hero"><div class="hero-ic">${icon('host', 'lg')}</div>
        <div><h1 id="d-name">–</h1><div class="dim" id="d-sub"></div></div></div>
      <div class="hero-stats" id="d-stats"></div>
      <span class="sp"></span>
      <span class="live" id="d-live" title="Updates every ${S.dashRefresh} s"><i></i><span>Live</span></span>
      <div class="seg" id="d-range">${RANGES.map(([s, l]) => `<button data-s="${s}">${l}</button>`).join('')}</div>
      <nav class="links" id="d-links" aria-label="Other pages on this server"></nav>
      <button class="btn" id="d-cust">${icon('sliders')}Customize</button>
    </header>
    <div class="dash-grid">${CARDS.map(card).join('')}</div>
  </div>`;

  const pctFmt = v => Math.round(v) + '%';
  charts.cpuHist = new LineChart($('#b-cpuHist .plot'), {series: [{key: 'cpu', name: 'CPU busy', color: '--s1'}], fmt: pctFmt, fixed: [0, 100], area: true});
  charts.memHist = new LineChart($('#b-memHist .plot'), {series: [{key: 'mem', name: 'Memory', color: '--s1'}, {key: 'swap', name: 'Swap', color: '--s2'}], fmt: pctFmt, fixed: [0, 100]});
  charts.tempHist = new LineChart($('#b-tempHist .plot'), {series: [{key: 'temp', name: 'CPU', color: '--s2'}], fmt: v => temp(v), area: true, floor: null});
  charts.netHist = new LineChart($('#b-netHist .plot'), {series: [{key: 'rx', name: 'Download', color: '--s1'}, {key: 'tx', name: 'Upload', color: '--s3'}], fmt: (v, ax) => ax ? bytes(v, 0) + '/s' : rate(v), unit: 1024});
  charts.ioHist = new LineChart($('#b-ioHist .plot'), {series: [{key: 'rd', name: 'Read', color: '--s1'}, {key: 'wr', name: 'Write', color: '--s2'}], fmt: (v, ax) => ax ? bytes(v, 0) + '/s' : rate(v), unit: 1024});

  $('#d-range').addEventListener('click', e => { const b = e.target.closest('button'); if (b) { set('dashRange', +b.dataset.s); layout(); } });
  $('#d-cust').addEventListener('click', e => menu([{header: 'Show cards'},
    ...CARDS.map(([id, t]) => ({label: t, checked: !st.hidden.includes(id), run: () => toggle('hidden', id)})),
    '-', {label: 'Unfold all', icon: 'down', run: () => { st.folded = []; save(); layout(); }},
    {label: 'Show all cards', icon: 'eye', run: () => { st.hidden = []; save(); layout(); }}], e.currentTarget));
  $('.dash-grid', el).addEventListener('click', e => {
    const h = e.target.closest('.card-h'); if (!h || e.target.closest('a,.card-x')) return;
    toggle('folded', h.parentElement.dataset.id);
  });
  $('.dash-grid', el).addEventListener('click', e => { const a = e.target.closest('[data-go]'); if (a) location.hash = a.dataset.go; });
  on('settings', k => { if (['theme', 'accent', 'tempUnit', '*'].includes(k)) { drawCharts(); render(); } if (k === 'hideVirtual') render(); if (k === 'dashRefresh' || k === '*') $('#d-live').title = `Updates every ${S.dashRefresh} s`; if (k === 'dashRange') layout(); });
  document.addEventListener('visibilitychange', () => { if (live && !document.hidden) poll(); });
  layout();
  links.then(h => { $('#d-links').innerHTML = h; });
}

export function show() { live = true; poll(); }
export function hide() { live = false; clearTimeout(timer); }

function card([id, title, ic, w]) {
  const chart = id.endsWith('Hist');
  return `<section class="card glass ${w}" data-id="${id}">
    <div class="card-h" title="Click to fold"><h3>${icon(ic)}${title}</h3><span class="sp"></span><span class="meta tnum" id="m-${id}"></span>${icon('down', 'fold')}</div>
    <div class="card-b" id="b-${id}">${chart ? '<div class="legend"></div><div class="plot"></div><div class="xtra"></div>' : ''}</div></section>`;
}

function toggle(list, id) {
  const a = st[list], i = a.indexOf(id);
  if (i < 0) a.push(id); else a.splice(i, 1);
  save(); layout();
}

function layout() {
  for (const c of $$('.dash-grid > .card', root)) {
    c.hidden = st.hidden.includes(c.dataset.id);
    c.classList.toggle('folded', st.folded.includes(c.dataset.id));
  }
  for (const b of $$('#d-range button', root)) b.classList.toggle('on', +b.dataset.s === S.dashRange);
  drawCharts();
}

async function poll() {
  clearTimeout(timer);
  if (!live || document.hidden) return;
  try {
    const d = await api('/api/dashboard?since=' + (hist.length ? hist[hist.length - 1].t : 0));
    now = d.now; top = d.top; failed = 0;
    hist.push(...(d.history || []));
    const cut = (hist.length ? hist[hist.length - 1].t : 0) - 3600e3;
    if (hist[0]?.t < cut) hist = hist.filter(p => p.t >= cut);
    render(); drawCharts();
  } catch (e) { failed++; }
  $('#d-live', root).classList.toggle('off', failed > 0);
  $('#d-live span', root).textContent = failed ? 'Offline' : 'Live';
  timer = setTimeout(poll, S.dashRefresh * 1000 * (failed ? 2 : 1));
}

function drawCharts() {
  const span = S.dashRange * 1000;
  for (const [id, c] of Object.entries(charts)) {
    c.set(hist, span);
    const last = hist[hist.length - 1];
    $(`#b-${id} .legend`, root).innerHTML = c.series.map(s => `<span><i style="background:var(${s.color})"></i>${esc(s.name)} <b>${last ? esc(c.fmt(last[s.key])) : '–'}</b></span>`).join('');
  }
  const t = hist.filter(p => p.t >= (hist.at(-1)?.t ?? 0) - span);
  if (t.length && now) {
    const avg = k => t.reduce((a, p) => a + p[k], 0) / t.length, peak = k => Math.max(...t.map(p => p[k]));
    setMeta('cpuHist', `avg ${pct(avg('cpu'))} · peak ${pct(peak('cpu'))}`);
    setMeta('memHist', `peak ${pct(peak('mem'))}`);
    setMeta('tempHist', now.cpuTemp ? `peak ${temp(peak('temp'))}` : '');
    setMeta('netHist', `peak ${rate(peak('rx'))} down`);
    setMeta('ioHist', `peak ${rate(Math.max(peak('rd'), peak('wr')))}`);
  }
}
const setMeta = (id, s) => { const m = $('#m-' + id, root); if (m) m.textContent = s; };
const body = id => $('#b-' + id, root);

// stat: a row with icon, label, value and a meter coloured by thresholds; the status word travels with the colour.
const meter = (v, warn = 75, crit = 90) => `<div class="meter"><i class="${level(v, warn, crit) === 'good' ? '' : level(v, warn, crit)}" style="width:${Math.min(100, Math.max(0, v))}%"></i></div>`;
const STATUS = {good: ['Normal', 'check'], warning: ['High', 'warn'], critical: ['Critical', 'warn']};
const badge = (lv, text) => `<span class="badge ${lv}">${icon(STATUS[lv][1])}${esc(text ?? STATUS[lv][0])}</span>`;

function render() {
  if (!now) return;
  const n = now, h = n.host, c = n.cpu, m = n.mem;
  const memP = m.total ? m.used / m.total * 100 : 0, swapP = m.swapTotal ? m.swapUsed / m.swapTotal * 100 : 0;
  const rootDisk = n.disks.find(d => d.mount === '/') || n.disks[0];
  const homeDisk = n.disks.find(d => d.mount === '/home') || rootDisk;

  $('#d-name', root).textContent = h.name;
  $('#d-sub', root).textContent = `${h.os} · Linux ${h.kernel}`;
  $('#d-stats', root).innerHTML = [
    ['clock', 'Up', dur(h.uptime), 'Booted ' + date(h.boot * 1000)],
    ['cpu', 'Load', n.load[0].toFixed(2), `1, 5, 15 min: ${n.load.map(x => x.toFixed(2)).join(', ')}`],
    ['proc', 'Threads', n.tasks[1], `${n.tasks[0]} running of ${n.tasks[1]} threads`],
  ].map(([ic, l, v, t]) => `<div class="hs" title="${esc(t)}">${icon(ic)}<span class="faint">${l}</span><b class="tnum">${esc(v)}</b></div>`).join('');

  // Overview: one donut per resource, legend beneath with values.
  const ring = (title, segs, center, sub, legend, go) => `<div class="ov" ${go ? `data-go="${go}"` : ''}><div class="ov-t">${title}</div>${donut(segs, center, sub)}
    <div class="legend col">${legend.map(([col, name, val]) => `<span><i style="background:var(${col})"></i>${esc(name)}<b>${esc(val)}</b></span>`).join('')}</div></div>`;
  body('overview').innerHTML = `<div class="ovs">` +
    ring('CPU', [{v: c.user, color: '--s1', title: 'User'}, {v: c.system, color: '--s2', title: 'System'}, {v: c.iowait, color: '--s3', title: 'I/O wait'}, {v: c.steal, color: '--s4', title: 'Steal'}],
      pct(c.busy), `${c.perCore.length} threads`, [['--s1', 'User', pct(c.user, 1)], ['--s2', 'System', pct(c.system, 1)], ['--s3', 'I/O wait', pct(c.iowait, 1)]], '#proc') +
    // the kernel gives cache back when a program needs it, so Available, not MemFree, is what is left
    ring('Memory', [{v: memP, color: '--s1', title: 'Used'}],
      pct(memP), bytes(m.total), [['--s1', 'Used', bytes(m.used)], ['--fill-3', 'Available', bytes(m.available)]]) +
    ring('Swap', [{v: swapP, color: '--s2', title: 'Used'}], m.swapTotal ? pct(swapP) : 'Off', m.swapTotal ? bytes(m.swapTotal) : '',
      [['--s2', 'Used', bytes(m.swapUsed)], ['--fill-3', 'Free', bytes(m.swapTotal - m.swapUsed)]]) +
    ring(homeDisk?.mount === '/home' ? 'Home disk' : 'Disk', [{v: diskP(homeDisk), color: '--s3', title: 'Used'}], pct(diskP(homeDisk)), homeDisk ? bytes(homeDisk.total) : '',
      [['--s3', 'Used', bytes(homeDisk?.used)], ['--fill-3', 'Free', bytes(homeDisk?.free)]], '#files') + `</div>`;

  // Status: plain-language lines, each with a status badge.
  const checks = [
    ['cpu', 'CPU', level(c.busy, 75, 95), `${pct(c.busy)} busy, load ${n.load[0].toFixed(2)} on ${c.perCore.length} threads`],
    ['mem', 'Memory', level(memP, 80, 95), `${bytes(m.used)} of ${bytes(m.total)} used`],
    ['swap', 'Swap', m.swapTotal ? level(swapP, 50, 85) : 'good', m.swapTotal ? `${bytes(m.swapUsed)} of ${bytes(m.swapTotal)} used` : 'No swap configured'],
    ...fullest(n.disks).map(d => ['disk', 'Disk ' + d.mount, level(diskP(d), 85, 95), `${bytes(d.free)} free of ${bytes(d.total)}`]),
    ['temp', 'Temperature', n.cpuTemp ? tempLevel(n.cpuTemp, cpuCrit()) : 'good', n.cpuTemp ? `CPU at ${temp(n.cpuTemp)}` : 'No CPU sensor found'],
  ];
  const worst = checks.some(x => x[2] === 'critical') ? 'critical' : checks.some(x => x[2] === 'warning') ? 'warning' : 'good';
  body('health').innerHTML = `<div class="hl-sum ${worst}">${icon(STATUS[worst][1], 'lg')}<div><b>${worst === 'good' ? 'All systems normal' : worst === 'warning' ? 'Needs attention' : 'Critical'}</b>
    <div class="dim">${checks.filter(x => x[2] !== 'good').length || 'No'} issue${checks.filter(x => x[2] !== 'good').length === 1 ? '' : 's'} · updated ${new Date(n.time).toLocaleTimeString()}</div></div></div>
    <ul class="hl">${checks.map(([ic, name, lv, text]) => `<li>${icon(ic === 'swap' ? 'swap' : ic)}<div><b>${esc(name)}</b><div class="dim">${esc(text)}</div></div>${badge(lv)}</li>`).join('')}</ul>`;

  // CPU cores
  setMeta('cores', `${c.mhz ? (c.mhz / 1000).toFixed(2) + ' GHz' : ''}`);
  body('cores').innerHTML = `<div class="dim ell" title="${esc(c.model)}">${esc(c.model)}</div>
    <div class="cores">${c.perCore.map((v, i) => `<div class="core" title="CPU ${i}: ${pct(v, 1)}"><div class="cbar"><i class="${level(v, 75, 95) === 'good' ? '' : level(v, 75, 95)}" style="height:${Math.max(2, v)}%"></i></div><span>${i}</span></div>`).join('')}</div>
    <div class="kv3"><div><span class="label">User</span><b>${pct(c.user, 1)}</b></div><div><span class="label">System</span><b>${pct(c.system, 1)}</b></div>
    <div><span class="label">I/O wait</span><b>${pct(c.iowait, 1)}</b></div><div><span class="label">Load 1/5/15</span><b>${n.load.map(x => x.toFixed(2)).join(' ')}</b></div></div>`;

  // Memory
  setMeta('memory', bytes(m.total));
  body('memory').innerHTML = stack([[m.used, '--s1', 'Used'], [m.available, null, 'Available']], m.total) +
    tiles([['Used', pct(memP), bytes(m.used), memP], ['Available', bytes(m.available), 'free + cache'], ['Cache', bytes(m.cache), 'part of available'],
      ['Swap', m.swapTotal ? pct(swapP) : 'Off', m.swapTotal ? `${bytes(m.swapUsed)} of ${bytes(m.swapTotal)}` : '', m.swapTotal ? swapP : null]], 'pair');

  // Power
  body('power').innerHTML = n.battery?.length ? n.battery.map(b => {
    const lv = b.percent <= 10 ? 'critical' : b.percent <= 20 ? 'warning' : 'good', w = Math.abs(b.watts || 0);
    // time left from energy and draw; only when the battery reports both
    const left = w >= .05 && b.wh ? b.status === 'Discharging' ? ['Time left', dur(b.wh / w * 3600)] : b.status === 'Charging' && b.fullWh ? ['Until full', dur(Math.max(0, b.fullWh - b.wh) / w * 3600)] : null : null;
    setMeta('power', b.ac ? 'On AC power' : 'On battery');
    return `<div class="bat"><div class="batt"><i class="${lv === 'good' ? '' : lv}" style="width:${b.percent}%"></i></div><b class="tnum big">${Math.round(b.percent)}%</b>${badge(lv, b.status)}</div>
      ${tiles([left,
        b.wh && ['Energy', b.wh.toFixed(1) + ' Wh', b.fullWh ? `of ${b.fullWh.toFixed(1)} Wh` : ''],
        b.fullWh && b.designWh && ['Health', pct(b.fullWh / b.designWh * 100), `of ${b.designWh.toFixed(0)} Wh design`]])}`;
  }).join('') : `<div class="empty sm">${icon('power', 'lg')}<span>No battery. Running on mains power.</span></div>`;

  // Storage
  setMeta('storage', n.disks.length + ' mounts');
  body('storage').innerHTML = `<div class="list">${n.disks.map(d => {
    const p = diskP(d), lv = level(p, 85, 95);
    return `<div class="li"><div class="li-ic">${icon('disk')}</div><div class="li-m"><div class="row2"><b class="ell">${esc(d.mount)}</b><span class="tnum dim">${bytes(d.used)} / ${bytes(d.total)}</span></div>
      ${meter(p, 85, 95)}<div class="row2 faint"><span class="ell">${esc(d.dev)} · ${esc(d.fs)}</span><span>${lv === 'good' ? bytes(d.free) + ' free' : STATUS[lv][0] + ': ' + bytes(d.free) + ' free'}</span></div></div></div>`;
  }).join('') || '<div class="empty sm">No disks</div>'}</div>`;

  // Disk activity: per-device rates now and totals since boot, under the chart
  const span = hist.filter(p => p.t >= (hist.at(-1)?.t ?? 0) - S.dashRange * 1000), rl = RANGES.find(r => r[0] === S.dashRange)?.[1] || '';
  const avg = k => span.reduce((a, p) => a + p[k], 0) / (span.length || 1), pk = k => Math.max(0, ...span.map(p => p[k]));
  $('#b-ioHist .xtra', root).innerHTML = `<div class="label">Last ${esc(rl)}</div>${tiles([['Read', rate(avg('rd')), 'average · peak ' + rate(pk('rd'))], ['Write', rate(avg('wr')), 'average · peak ' + rate(pk('wr'))]], 'pair')}` +
    (n.diskIO.length ? `<div class="label">Devices</div><div class="list">${n.diskIO.map(io => `<div class="li"><div class="li-ic">${icon('disk')}</div><div class="li-m">
    <div class="row2"><b class="ell">${esc(io.name)}</b><span class="tnum">read ${rate(io.in)} · write ${rate(io.out)}</span></div>
    <div class="row2 faint"><span>Since boot</span><span class="tnum">read ${bytes(io.inTotal)} · written ${bytes(io.outTotal)}</span></div></div></div>`).join('')}</div>` : '');

  // Network
  const nets = n.net.filter(x => !(S.hideVirtual && x.virtual));
  setMeta('ifaces', `${nets.length} shown`);
  body('ifaces').innerHTML = `<div class="list">${nets.map(x => `<div class="li"><div class="li-ic">${icon(x.virtual ? 'link' : x.wifi ? 'net' : 'lan')}</div><div class="li-m">
    <div class="row2"><b class="ell">${netName(x)}</b><span class="tnum">↓ ${rate(x.in)} · ↑ ${rate(x.out)}</span></div>
    <div class="row2 faint"><span class="ell" title="${esc(x.name)}">${esc(x.name)}</span><span class="tnum">total ↓ ${bytes(x.inTotal)} · ↑ ${bytes(x.outTotal)}</span></div></div></div>`).join('') || '<div class="empty sm">No connections</div>'}</div>`;

  // Sensors: grouped by device; CPU cores as a heat grid, the rest as rows with a bar. Colour runs good -> warning -> critical.
  setMeta('sensors', n.temps.length ? n.temps.length + ' sensors' : '');
  const groups = new Map();
  for (const t of [...n.temps].sort((a, b) => rank(a.chip) - rank(b.chip))) { const g = group(t.chip); if (!groups.has(g[0])) groups.set(g[0], [g, []]); groups.get(g[0])[1].push(t); }
  const tip = t => esc([name(t), what(t), `${t.chip} "${t.label}"`, t.crit ? 'critical at ' + temp(t.crit) : ''].filter(Boolean).join(' · '));
  const flag = t => tempLevel(t.c, t.crit) === 'good' ? '' : icon('warn');
  const srow = t => `<div class="srow" title="${tip(t)}"><span class="ell">${esc(name(t))}</span><span class="sbar"><i style="width:${heatPos(t) * 100}%;background:${heat(t)}"></i></span><b class="tv tnum ${tempLevel(t.c, t.crit)}">${flag(t)}${temp(t.c)}</b></div>`;
  const tile = t => `<div class="hc" title="${tip(t)}" style="--h:${heat(t)}"><span>${esc(t.cpus ? 'CPU ' + t.cpus.join(', ') : t.label)}</span><b class="tv tnum">${flag(t)}${temp(t.c)}</b></div>`;
  body('sensors').innerHTML = n.temps.length ? `<div class="sgs">${[...groups.values()].map(([[gname, ic], ts]) => {
    // Core tiles sort by the logical CPU number the CPU card uses, so "CPU 3" here is bar 3 there.
    const cores = ts.filter(t => /^Core \d+$/.test(t.label)).sort((a, b) => (a.cpus?.[0] ?? a.label.slice(5)) - (b.cpus?.[0] ?? b.label.slice(5))), rest = ts.filter(t => !cores.includes(t));
    const kinds = [...new Set(cores.map(t => t.kind || ''))];
    const hot = ts.reduce((a, t) => t.c > a.c ? t : a);
    return `<div class="sg${cores.length ? ' wide' : ''}"><div class="sg-h">${icon(ic)}<b>${esc(gname)}</b><span class="sp"></span><span class="faint">hottest</span><b class="tnum ${tempLevel(hot.c, hot.crit)}">${flag(hot)}${temp(hot.c)}</b></div>
      ${rest.map(srow).join('')}
      ${kinds.map(k => `${kinds.length > 1 || k ? `<div class="label">${esc(KINDS[k] || 'Cores')}</div>` : ''}<div class="cores-t">${cores.filter(t => (t.kind || '') === k).map(tile).join('')}</div>`).join('')}</div>`;
  }).join('')}</div>` : `<div class="empty sm">${icon('temp', 'lg')}<span>No temperature sensors found</span></div>`;

  // Top processes
  // tp: one ranked table showing both CPU and memory; the column it is sorted by is the bold one
  const tp = (title, list, by) => `<table class="tops"><thead><tr><th>${title}</th><th class="${by === 'cpu' ? 'on' : ''}" title="Percent of one core, so a busy process can pass 100%">CPU</th><th class="${by === 'mem' ? 'on' : ''}">Memory</th></tr></thead><tbody>${list.map((p, i) => `<tr title="${esc(p.name)} · ${esc(p.user)} · PID ${p.pid}${p.cmd ? ' · ' + esc(p.cmd) : ''}">
    <td class="ell"><span class="rk">${i + 1}</span><b>${esc(p.name)}</b> <span class="faint">${esc(p.user)} · ${p.pid}</span></td><td class="tnum${by === 'cpu' ? ' on' : ''}">${pct(p.cpu, 1)}</td><td class="tnum${by === 'mem' ? ' on' : ''}">${bytes(p.rss)}</td></tr>`).join('')}</tbody></table>`;
  body('top').innerHTML = top ? `<div class="tops2"><div>${tp('By CPU', top.cpu, 'cpu')}</div><div>${tp('By memory', top.mem, 'mem')}</div></div>
    <a class="more" data-go="#proc">Open Processes ${icon('fwd')}</a>` : '';
}

// without a CPU sensor, cpuTemp is the hottest reading of all
const cpuCrit = () => { const at = now.temps.filter(t => t.c === now.cpuTemp); return (at.find(t => group(t.chip)[0] === 'CPU') ?? at[0])?.crit; };
const tempLevel = (c, crit) => crit ? level(c, crit - 15, crit - 5) : level(c, 80, 95);
// heat: the status colour blended by temperature, so it reaches pure warning/critical exactly where tempLevel does (30 °C is cool).
const heat = t => {
  const warn = t.crit ? t.crit - 15 : 80, crit = t.crit ? t.crit - 5 : 95;
  if (t.c < warn) return `color-mix(in oklab, var(--warning) ${Math.round(Math.max(0, (t.c - 30) / (warn - 30)) * 100)}%, var(--good))`;
  return `color-mix(in oklab, var(--critical) ${Math.round(Math.min(1, (t.c - warn) / (crit - warn)) * 100)}%, var(--warning))`;
};
const heatPos = t => Math.min(1, Math.max(.03, t.c / (t.crit || 100)));
const GROUPS = [[/^(coretemp|k10temp|zenpower|cpu_thermal|soc_thermal)/, 'CPU', 'cpu'], [/^(nvme|drivetemp)/, 'Storage', 'disk'], [/^(amdgpu|nouveau|radeon|i915|xe)/, 'GPU', 'chart'],
  [/^(iwlwifi|ath|mt7|rtw)/, 'Wi-Fi', 'net'], [/^(acpitz|pch_|thinkpad|dell|asus|it87|nct)/, 'Motherboard', 'host']];
const rank = chip => { const i = GROUPS.findIndex(([re]) => re.test(chip)); return i < 0 ? GROUPS.length : i; };
// Plain names for the labels drivers report. The backend numbers unlabelled inputs ("1"); those show the device instead.
const LABELS = [[/^coretemp|^k10temp/, /^(Package id \d+|Tctl|Tdie)$/, 'Whole CPU (package)'], [/^nvme/, /^Composite$/, 'Drive (overall)'],
  [/^nvme/, /^Sensor (\d+)$/, 'Drive sensor $1']];
const NAMES = [[/^acpitz/, 'Firmware sensor'], [/^iwlwifi|^ath|^mt7|^rtw/, 'Wi-Fi card'], [/^pch_/, 'Chipset']];
// what: one line for the tooltip on where a reading comes from (as the Linux drivers describe them)
const WHAT = [[/^coretemp/, /^Package/, 'hottest point of the whole CPU chip'], [/^coretemp/, /^Core/, 'one physical core; the driver names it by hardware core id, which has gaps'],
  [/^nvme/, /^Composite/, 'the drive\'s own summary temperature'], [/^nvme/, /^Sensor/, 'an extra sensor inside the drive; the maker decides where it sits'],
  [/^acpitz/, /./, 'a temperature the motherboard firmware (ACPI) reports; often near the CPU or chipset'], [/^iwlwifi/, /./, 'the Wi-Fi card']];
const KINDS = {P: 'Performance cores', E: 'Efficient cores', 'LP-E': 'Low-power efficient cores'};
const name = t => {
  const l = LABELS.find(([c, re]) => c.test(t.chip) && re.test(t.label));
  if (l) return t.label.replace(l[1], l[2]);
  return /^\d+$/.test(t.label) ? (NAMES.find(([re]) => re.test(t.chip))?.[1] ?? t.chip) + (t.label === '1' ? '' : ' ' + t.label) : t.label;
};
const what = t => (t.cpus ? `${t.kind ? t.kind + '-core ' : ''}${t.label} runs CPU ${t.cpus.join(', ')}; ` : '') + (WHAT.find(([c, re]) => c.test(t.chip) && re.test(t.label))?.[2] ?? '');
const group = chip => { const g = GROUPS.find(([re]) => re.test(chip)); return g ? [g[1], g[2]] : [chip, 'temp']; };
// tiles: label above value, so they sit close together; optional sub-line and meter.
const tiles = (list, cls = '') => `<div class="kv3 ${cls}">${list.filter(Boolean).map(([k, v, sub, p]) => `<div><span class="label">${esc(k)}</span><b>${esc(v)}</b>${sub ? `<span class="faint">${esc(sub)}</span>` : ''}${p != null ? meter(p, 80, 95) : ''}</div>`).join('')}</div>`;
// stack: one horizontal bar split into parts, 2 px gaps between them, with a legend that carries the values.
const stack = (parts, total) => `<div class="stack">${parts.filter(p => p[0] > 0 && p[1]).map(([v, col, name]) => `<i style="flex:${v / total};background:var(${col})" title="${esc(name)}: ${bytes(v)}"></i>`).join('')}</div>
  <div class="legend">${parts.map(([v, col, name]) => `<span><i style="background:${col ? `var(${col})` : 'var(--fill-3)'}"></i>${esc(name)} <b>${bytes(v)}</b></span>`).join('')}</div>`;
