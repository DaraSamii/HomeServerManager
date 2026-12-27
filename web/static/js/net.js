// Network: firewall, open ports, links and VPN. Read-only: this page has no action that changes the server.
// Program names, rule comments and VPN endpoints come from outside, so they only go through esc().
import {$, $$, esc, api, icon, bytes, dur, fail} from './core.js';
import {netName} from './dash.js';

const FW = {active: ['good', 'check', 'On'], inactive: ['critical', 'warn', 'Off'], unknown: ['warning', 'warn', 'Unknown']};
const ACTIVE = 180; // seconds since the last handshake; WireGuard has no "connected" state to read
// Programs with a well-known job: [program or service name, name, icon, what it is for, runs in the background].
const KNOWN = [
  [/^sshd?$/, 'Remote login (SSH)', 'term', 'Opens a terminal on this server and copies files to and from it.'],
  [/^[sn]mbd$/, 'Shared folders (Samba)', 'folder', 'Shows this server\'s shared folders in the file manager of other computers.'],
  [/^homeservermanag/, 'This dashboard', 'dash', 'The page you are looking at.'],
  [/^casaos/, 'CasaOS', 'home', 'Web page for managing a home server and its apps.'],
  [/^(caddy|nginx|apache2|httpd|traefik|haproxy|lighttpd)$/, 'Web server', 'public', 'Answers web browsers, and passes requests on to the web apps behind it.'],
  [/^(dnsmasq|unbound|named|systemd-resolve|pihole-FTL)/, 'Name lookup (DNS)', 'search', 'Turns names such as example.org into addresses.'],
  [/^(postgres|mysqld|mariadbd|redis-server|mongod)$/, 'Database', 'disk', 'Stores the data of other apps.'],
  [/^cups/, 'Printing', 'doc', 'Accepts print jobs.'],
  [/^avahi-daemon$/, 'Device discovery', 'search', 'Lets devices on the home network find this server by name.', true],
  [/^(dhclient|dhcpcd|NetworkManager|systemd-network)/, 'Address from the router (DHCP)', 'lan', 'Asks the router for this server\'s address.', true],
  [/^docker-proxy$/, 'App in Docker', 'archive', 'Passes traffic on to an app that runs in a container.'],
];
const WHO = {anyone: ['Anyone', 'warning', 'public'], home: ['Home network', 's1', 'home'], vpn: ['VPN devices', 's7', 'link']}; // name, colour, icon
const who = w => WHO[w]?.[0] ?? w;
let data = null, live = false, timer = 0, hot = null;
let tips = new Map(); // row key -> what its hover card says

const none = text => `<div class="empty sm">${esc(text)}</div>`;
// note() stores the hover card of an element, tip() shows it. Wide screens also show the main facts in the row (.nmore).
const note = (key, title, text, facts = []) => {
  tips.set(key, `<b>${esc(title)}</b>${text ? `<p>${esc(text)}</p>` : ''}${facts.filter(f => f[1]).map(([k, v]) => `<div class="fact"><span>${esc(k)}</span><span>${esc(v)}</span></div>`).join('')}`);
  return `data-k="${esc(key)}"`;
};
const chip = (ic, title, value, kind, sub, text, facts) => `<button class="glass sumc" ${note('sum ' + title, title, text, facts)}><span class="sumc-h">${icon(ic)}${title}</span><b class="tnum ${kind}">${esc(value)}</b><span class="faint ell">${esc(sub || '')}</span></button>`;
const card = (cls, ic, title, id) => `<section class="glass card ${cls}"><div class="card-h">${icon(ic)}<h3>${title}</h3><span class="sp"></span><span id="${id}-m"></span></div><div class="card-b" id="${id}"></div></section>`;
const more = cells => `<span class="nmore">${cells.map(c => `<span class="ell${c ? '' : ' e'}">${esc(c || '')}</span>`).join('')}</span>`;
const row = (attrs, ic, color, name, state, cls = '', cells = []) => `<button class="nrow ${cls}" style="--c:var(--${color || 'text-2'})" ${attrs}><span class="nic">${icon(ic)}</span><span class="ell">${esc(name)}</span>${more(cells)}<span class="nst tnum">${state}</span></button>`;
// table lists rows whose cells line up under these headings; a narrow card shows them as a second line instead.
const table = (heads, body, cls = '') => `<div class="nlist ntab ${cls}" style="--n:${heads.length - 2}"><div class="nrow nhead" aria-hidden="true"><span></span><span>${heads[0]}</span>${more(heads.slice(1, -1))}<span class="nst">${heads.at(-1)}</span></div>${body}</div>`;
const dot = (color, text) => `<i class="dot" style="background:var(--${color})"></i>${esc(text)}`;
const group = (attrs, ic, color, title, body) => `<div class="ngrp" style="--c:var(--${color || 'text-2'})"><button class="ngrp-h" ${attrs}>${icon(ic)}${esc(title)}</button>${body}</div>`;
const fold = (id, title, body) => `<details id="${id}"><summary data-k="${id}">${esc(title)}</summary><div class="ncols">${body}</div></details>`;
const active = (p, now) => p.handshake > 0 && now - p.handshake < ACTIVE;
const stamp = t => new Date(t * 1000).toLocaleString([], {day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit'});
const span = s => s < 60 ? 'under a minute' : dur(s);
const uniq = a => [...new Set(a)];

// holder is the device that has an address now: the router can give the address of a device that left to another one.
export const holder = (devices, ip) => devices.filter(d => d.ip === ip).sort((a, b) => b.last - a.last)[0];
const portList = s => ['tcp', 'udp'].map(t => [t, uniq(s.ports.filter(p => p.proto === t).map(p => p.port)).sort((a, b) => a - b).join(', ')]).filter(x => x[1]).map(([t, l]) => `${l} (${t.toUpperCase()})`).join(', ');

// what says which service holds a port. A signed-in user can give a program any name, so theirs get no known name.
function what(p, vpn) {
  if (p.proto === 'udp' && !p.program && vpn.some(t => t.port === p.port)) return ['VPN (WireGuard)', 'link', 'VPN devices connect to this server here.']; // held by the kernel
  if (p.user) return [p.unit || p.program, 'user', `Started by the user ${p.user}, not by the system.`];
  const names = [...p.program.split(', '), p.unit];
  const k = KNOWN.find(([re]) => names.some(n => re.test(n)));
  if (k) return [k[1], k[2], k[3] + (p.container ? ' Runs in a container.' : ''), k[4]];
  if (p.about && p.about !== p.unit + '.service') return [p.about, 'set', 'System service. This page has no description for it.'];
  return [p.unit || p.program || 'Unknown program', p.container ? 'archive' : 'code', p.container ? 'Runs in a container.' : 'This page does not know what it is for.'];
}

// services merges ports that belong to the same service and have the same audience, the most exposed first.
export function services({ports, links, vpn}) {
  const out = new Map();
  for (const p of ports) {
    const [name, ic, text, bg = false] = what(p, vpn);
    const only = p.scope !== 'some' ? [] : uniq(p.addrs.map(a => a.replace(/%.*/, '')).map(a => {
      const l = links.find(l => l.addrs.some(x => x.split('/')[0] === a));
      return l ? `${netName(l)} address ${a}` : a;
    }));
    const key = JSON.stringify([name, p.reach, p.scope === 'local', only]);
    const s = out.get(key) ?? {name, ic, text, bg, only, reach: p.reach, local: p.scope === 'local', ports: [], from: []};
    s.ports.push(p);
    s.from = uniq([...s.from, p.program, p.unit && p.unit !== p.program && `service ${p.unit}`].filter(Boolean));
    out.set(key, s);
  }
  const rank = s => s.local ? 4 : s.reach.includes('anyone') ? 0 : s.reach.includes('home') ? 1 : s.reach.length ? 2 : 3;
  return [...out.values()].sort((a, b) => rank(a) - rank(b) || a.ports[0].port - b.ports[0].port);
}

// sentences puts firewall rules into words. ufw lists IPv4 and IPv6 apart; rules that read the same become one.
export function sentences(rules, svcs) {
  const out = new Map();
  for (const [i, r] of rules.entries()) {
    const raw = `${r.to} ${r.action} ${r.dir} ${r.from}`, ok = r.action === 'ALLOW' || r.action === 'LIMIT';
    let text = raw, target = raw, note = '', hits = [];
    if (r.who && r.dir === 'FWD') {
      target = r.dest === 'anyone' ? 'Other networks' : who(r.dest);
      text = `${who(r.who)} ${ok ? 'can' : 'cannot'} go through this server to ${r.dest === 'anyone' ? 'other networks' : target}`;
    } else if (r.who) {
      const spec = r.ports.split(',').map(x => x.split(':').map(Number));
      const hit = svcs.filter(s => s.ports.some(p => (!r.proto || r.proto === p.proto) && spec.some(([a, b = a]) => a <= p.port && p.port <= b)));
      const names = uniq(hit.filter(s => !s.local).map(s => s.name));
      target = !r.ports ? `${ok ? 'every' : 'any'} ${r.proto ? r.proto + ' ' : ''}port` : names.length && names.length < 4 ? names.join(', ') : `port ${r.ports.replaceAll(',', ', ').replaceAll(':', ' to ')}`;
      hits = r.ports ? hit : svcs.filter(s => !r.proto || s.ports.some(p => p.proto === r.proto));
      text = `${who(r.who)} ${ok ? 'can' : 'cannot'} use ${target}`;
      if (r.ports && !names.length) note = 'not in use';
      if (r.action === 'LIMIT') note = 'limited';
    }
    const key = JSON.stringify([text, r.action, r.comment]);
    const s = out.get(key) ?? {ok, text, note, who: r.who, target: target[0].toUpperCase() + target.slice(1), nr: i + 1, comment: r.comment, raw: [], hits, spec: r.who && r.ports ? `port ${r.ports.replaceAll(',', ', ').replaceAll(':', ' to ')}${r.proto ? ` (${r.proto.toUpperCase()})` : ''}` : ''};
    if (text !== raw) s.raw.push(raw);
    out.set(key, s);
  }
  return [...out.values()];
}

// changeText puts one change into words. name looks up what the page calls a device now.
export function changeText({kind, key, name, on}, lookup = () => '') {
  const port = key.replace(/^(\w+) (\d+)$/, (_, proto, nr) => `Port ${nr}${proto === 'udp' ? ' (UDP)' : ''}`), what = lookup(key) || name || key;
  return {
    port: [`${port} ${on ? 'opened' : 'closed'}`, 'public'],
    vpn: [`VPN device ${what} ${on ? 'added' : 'removed'}`, 'link'],
    rule: [`Firewall rule ${on ? 'added' : 'removed'}`, 'lock'],
    firewall: [`Firewall turned ${on ? 'on' : 'off'}`, on ? 'lock' : 'warn'],
    device: [`New at home: ${what}`, 'home'],
  }[kind] ?? [`${kind} ${key}`, 'info'];
}

export function init(el) {
  el.innerHTML = `<div class="dash scroll netp">
    <div class="chips4 chips6" id="n-sum"></div>
    <div class="faint" id="n-stale" role="status" hidden></div>
    <div class="dash-grid">
      ${card('w12', 'public', 'Who can reach what', 'n-ports')}
      ${card('w6', 'link', 'VPN devices', 'n-vpn')}${card('w6', 'lan', 'Connections', 'n-links')}
      ${card('w6', 'home', 'Devices at home', 'n-home')}${card('w6', 'clock', 'What changed', 'n-chg')}
      ${card('w12', 'chart', 'VPN use, last 14 days', 'n-use')}
      ${card('w12', 'lock', 'Firewall rules', 'n-fw')}
    </div></div>`;
  document.body.insertAdjacentHTML('beforeend', '<div class="tip ntip" id="n-tip" role="tooltip" hidden></div>');
  // Mouse: hover. Keyboard: focus. Touch: a double tap opens the card, a single tap closes it.
  const at = e => e.target.closest('[data-k]');
  let touch = false, tapped = null, tapTime = 0;
  el.addEventListener('pointerdown', e => { touch = e.pointerType === 'touch'; }, true);
  el.addEventListener('pointerover', e => { if (e.pointerType !== 'touch') tip(at(e)); });
  el.addEventListener('focusin', e => { if (e.target.matches(':focus-visible')) tip(at(e)); });
  el.addEventListener('click', e => {
    const key = at(e)?.dataset.k, twice = key && key === tapped && e.timeStamp - tapTime < 400;
    tip(!touch || twice ? at(e) : null);
    [tapped, tapTime] = twice ? [null, 0] : [key, e.timeStamp];
  });
  el.addEventListener('pointerleave', () => tip(null));
  el.addEventListener('focusout', () => tip(null));
  el.addEventListener('scroll', () => tip(null), true);
  document.addEventListener('keydown', e => { if (e.key === 'Escape') tip(null); });
  document.addEventListener('visibilitychange', () => { if (live && !document.hidden) poll(); });
}
export function show() { live = true; poll(); }
export function hide() { live = false; clearTimeout(timer); tip(null); }

// tip shows the hover card of a row below it, or above it if there is no room.
function tip(row) {
  const t = $('#n-tip'), html = row && tips.get(row.dataset.k);
  hot?.removeAttribute('aria-describedby');
  hot = html ? row : null;
  t.hidden = !hot;
  if (!hot) return;
  hot.setAttribute('aria-describedby', 'n-tip');
  t.innerHTML = html;
  const r = hot.getBoundingClientRect(), below = r.bottom + 6 + t.offsetHeight <= innerHeight - 8;
  t.style.left = Math.max(8, Math.min(r.left, innerWidth - t.offsetWidth - 8)) + 'px';
  t.style.top = Math.max(8, below ? r.bottom + 6 : r.top - 6 - t.offsetHeight) + 'px';
}

async function poll() {
  clearTimeout(timer);
  if (!live || document.hidden) return;
  try {
    data = await api('/api/network');
    render();
    $('#n-stale').hidden = true;
  } catch (e) {
    if (!data) fail(e);
    else { $('#n-stale').textContent = `Could not update: ${e.message}. This is the state from ${new Date(data.now * 1000).toLocaleTimeString()}.`; $('#n-stale').hidden = false; }
  }
  clearTimeout(timer); // a second poll may have started while this one waited
  if (live) timer = setTimeout(poll, 10e3);
}

// put replaces a card only if it changed. Open folds stay open, and the focus stays on its row.
const shown = {};
function put(sel, html) {
  if (shown[sel] === html) return;
  shown[sel] = html;
  const el = $(sel), open = $$('details[open]', el).map(d => d.id), focus = el.contains(document.activeElement) && document.activeElement.dataset.k;
  el.innerHTML = html;
  for (const id of open) if ($('#' + id)) $('#' + id).open = true;
  if (focus) $(`[data-k="${CSS.escape(focus)}"]`, el)?.focus({preventScroll: true});
}

function linkItem(l) {
  const gw = data.gateways.find(g => g.dev === l.name), tun = data.vpn.some(t => t.name === l.name), name = tun ? 'VPN' : netName(l);
  const text = gw ? `Carries the internet traffic${gw.gateway ? `, through the router ${gw.gateway}` : ''}.`
    : tun ? 'VPN devices reach this server over this link.'
    : !l.virtual ? (l.up ? 'Connected, but the internet traffic does not use it.' : 'Not connected. The server does not use it now.')
    : {'Docker network': 'Private network between apps in Docker.', Container: 'Joins one container to its Docker network.', 'Virtual machines': 'Private network for virtual machines.'}[name] ?? 'Made by software, not a physical connection.';
  const main = l.addrs.filter(a => !/^fe80:/i.test(a)).map(a => a.split('/')[0]);
  const speed = l.speed && (l.speed >= 1000 ? l.speed / 1000 + ' Gbit/s' : l.speed + ' Mbit/s');
  return row(note('link ' + l.name, name, text, [['Address', l.addrs.filter(a => main.includes(a.split('/')[0])).join(', ')], ['Local only', l.addrs.filter(a => /^fe80:/i.test(a)).join(', ')], ['Speed', speed], ['Device', l.name], ['Router', gw?.gateway], ['Name lookup', gw && data.dns.join(', ')],
    ['VPN port', tun && String(data.vpn.find(t => t.name === l.name).port || '')], ['VPN devices', tun && String(data.vpn.find(t => t.name === l.name).peers.length)]]),
    tun ? 'link' : l.virtual ? 'archive' : l.wifi ? 'net' : 'lan', !l.up ? '' : tun ? 's7' : l.virtual ? '' : 's1', name, l.up ? dot('good', gw ? 'Internet' : 'Up') : dot('text-3', 'Down'), l.up ? '' : 'off', [main.join(', '), speed, l.name]);
}

function render() {
  const {firewall: fw, links, vpn, gateways, dns, now} = data;
  const [kind, ic, state] = FW[fw.state] || FW.unknown, known = fw.state !== 'unknown', last = hot?.dataset.k;
  const svcs = services(data), quiet = s => s.local || (s.bg && known && !s.reach.includes('anyone'));
  const out = svcs.filter(s => !quiet(s)), rest = svcs.filter(quiet);
  const open = uniq(out.filter(s => s.reach.includes('anyone')).map(s => s.name));
  const peers = vpn.flatMap(t => t.peers).sort((a, b) => b.handshake - a.handshake), on = peers.filter(p => active(p, now));
  const vpnIP = p => p.allowed.replace(/\/(32|128)\b/g, ''), peerName = p => p.name || vpnIP(p);
  const gw = gateways[0], gwLink = gw && links.find(l => l.name === gw.dev);
  const def = /^(deny|reject) \(incoming/.test(fw.defaults) ? 'Blocks incoming traffic unless a rule allows it.' : fw.defaults ? 'Lets incoming traffic in unless a rule blocks it.' : '';
  const {certs, internet: net, use, devices, blocked, blockedErr, changes, bypasses} = data;
  const cert = certs.filter(c => !c.err).sort((a, b) => a.until - b.until)[0], days = cert && Math.floor((cert.until - now) / 86400);
  const tries = blocked.reduce((n, b) => n + b.count, 0), down = net.state === 'offline';
  const rules = sentences(fw.rules, svcs), policy = d => fw.defaults.match(new RegExp(`(\\w+) \\(${d}`))?.[1];
  const policies = [['Incoming', policy('incoming')], ['Outgoing', policy('outgoing')], ['Passing through', policy('routed')], ['Log', fw.logging], ['Rules', String(fw.rules.length)]];
  const peerState = p => active(p, now) ? 'Connected' : p.handshake ? `${dur(Math.max(0, now - p.handshake))} ago` : 'Never';
  const top5 = [...blocked].sort((a, b) => b.count - a.count).slice(0, 5);
  const sum = p => (use[p.key] || []).reduce((a, b) => a + b, 0);
  tips = new Map();
  put('#n-sum', chip('lock', 'Firewall', state, kind, fw.state !== 'active' ? '' : /^(deny|reject) \(incoming/.test(fw.defaults) ? 'Blocks by default' : fw.defaults ? 'Allows by default' : '', fw.state === 'active' ? def : fw.err || 'Nothing is blocked: ufw is turned off.', fw.state === 'active' ? policies : [])
    + chip('public', 'Open to anyone', data.portsErr || !known ? '–' : open.length || 'None', open.length ? 'warning' : '', data.portsErr || !known ? '' : open.join(', ') || 'All services limited', data.portsErr || (known ? open.length ? 'Every device that can reach this server can use these.' : 'Every service is limited to some devices.' : 'The firewall state is unknown.'),
      known ? out.filter(s => s.reach.includes('anyone')).map(s => [s.name, portList(s)]) : [])
    + chip('net', 'Internet', !gw ? 'None' : down ? 'Offline' : net.state ? 'Online' : gwLink ? netName(gwLink) : gw.dev, !gw || down ? 'critical' : '', gw && [net.state === 'online' && net.ms && `${net.ms} ms`, gwLink && `over ${netName(gwLink)}`].filter(Boolean).join(', '),
      !gw ? 'This server has no IPv4 way out.' : net.state ? 'Checked once a minute.' : 'Not checked.',
      [['Over', gwLink && netName(gwLink)], ['Delay', net.ms && `${net.ms} ms`], ['Router', gw?.gateway], ['Name lookup', dns.join(', ')], ...net.outages.slice(0, 5).map((o, i) => [i ? ' ' : 'Outages', `${stamp(o.from)}, ${o.to ? span(o.to - o.from) : 'still down'}`])])
    + chip('link', 'VPN devices', data.vpnErr ? '–' : `${on.length} of ${peers.length}`, '', data.vpnErr ? '' : on.map(peerName).join(', ') || 'None connected', data.vpnErr || (on.length ? 'Connected now, of all devices that are set up.' : 'None connected now'), peers.map(p => [peerName(p), peerState(p)]))
    + chip('shield', 'Certificate', cert ? (days < 0 ? 'Expired' : `${days} day${days === 1 ? '' : 's'}`) : '–', days < 7 ? 'critical' : days < 21 ? 'warning' : '', cert ? `${days < 0 ? 'Ended' : 'Until'} ${stamp(cert.until)}` : '',
      certs.length ? 'Until the HTTPS certificate runs out. After that, browsers show a warning.' : 'No HTTPS certificate to check here.', certs.map(c => [c.name, c.err || stamp(c.until)]))
    + chip('x', 'Blocked, 24 h', blockedErr ? '–' : (tries >= 5000 ? '5000+' : tries) || 'None', '', blocked.length ? `From ${blocked.length} address${blocked.length === 1 ? '' : 'es'}` : '', blockedErr || 'Tries that the firewall turned away and wrote to its log. It does not log every one.', [['Addresses', blocked.length && String(blocked.length)], ['Last try', blocked.length && stamp(Math.max(...blocked.map(b => b.last)))], ...top5.map((b, i) => [i ? ' ' : 'Most from', `${b.from}, ${b.count}×`])]));

  const aud = s => !known ? 'Unknown' : s.reach.map(who).join(' + ') || 'Blocked by firewall';
  const svc = s => {
    const nums = uniq(s.ports.map(p => p.port)).sort((a, b) => a - b), about = rules.filter(r => r.hits.includes(s) && !s.local);
    const tried = blocked.filter(b => s.ports.some(p => b.ports.includes(`${p.proto} ${p.port}`))).length;
    return row(note(`svc ${s.name} ${s.reach} ${s.only} ${s.local}`, s.name, s.text, [['Who', s.local ? 'Only this server itself' : aud(s)], ['Port', portList(s)], ['Listens on', s.only.join(', ') || (s.local ? uniq(s.ports.flatMap(p => p.addrs)).join(', ') : 'Every address of this server')], ['Program', s.from.join(', ')], ['Run by', s.ports[0].user ? `User ${s.ports[0].user}` : s.ports[0].container && 'A container'],
      ...about.map((r, i) => [i ? ' ' : 'Firewall', r.text]), ['Turned away', tried && `${tried} address${tried === 1 ? '' : 'es'} in 24 hours`]]),
      s.ic, s.local || !known ? '' : WHO[s.reach[0]]?.[1] ?? (s.reach.length ? 's3' : ''), s.name, nums.slice(0, 2).join(', ') + (nums.length > 2 ? ` +${nums.length - 2}` : ''), '', [uniq(s.ports.map(p => p.program).filter(Boolean)).join(', '), uniq(s.ports.map(p => p.proto.toUpperCase())).join(' + '), s.ports[0].user && `user ${s.ports[0].user}`]);
  };
  const about = s => !known ? 'The firewall state is unknown, so this page cannot say who gets in.' : !s.reach.length ? 'These programs wait for connections, but the firewall lets nobody in.'
    : s.reach.includes('anyone') ? 'Every device that can reach this server. People on the internet are included only if the router passes the port on, which this page cannot see.'
    : 'The firewall lets these devices in. The program may still ask for a password.';
  const past = bypasses.length ? group(note('bypass', 'Docker goes around the firewall', 'Docker opens the ports of its containers itself, before ufw looks at the traffic. The firewall rules do not protect these.'), 'warn', 'critical', 'Open despite the firewall',
    `<div class="ncols">${bypasses.map(b => row(note(`bypass ${b.container} ${b.proto} ${b.port} ${b.addr}`, b.container, b.filtered ? 'Docker has rules of its own here (DOCKER-USER), which may block it. This page cannot tell.' : 'Every device that can reach this server can use it. To limit it, publish the port on 127.0.0.1 only.',
      [['Port', `${b.port} (${b.proto.toUpperCase()})`], ['Only on', b.addr], ['ufw allows', b.reach.map(who).join(' + ') || 'Nobody']]), 'archive', 'critical', b.container, `${b.filtered ? 'maybe ' : ''}${esc(b.port)}`, '', [b.proto.toUpperCase(), b.addr ? `on ${b.addr}` : 'on every address'])).join('')}</div>`) : '';
  put('#n-ports', past + (data.portsErr ? none(data.portsErr) : (out.length ? `<div class="ncols">${[...Map.groupBy(out, aud)].map(([title, l]) =>
    group(note('aud ' + title, title, about(l[0]), l.map(s => [s.name, portList(s)])), !known ? 'warn' : l[0].reach.length ? WHO[l[0].reach[0]]?.[2] ?? 'user' : 'lock', !known ? 'warning' : l[0].reach.length ? WHO[l[0].reach[0]]?.[1] ?? 's3' : '', title, l.map(svc).join(''))).join('')}</div>` : none('No service is offered to other devices'))
    + (rest.length ? fold('n-local', `${rest.length} more, internal or in the background`, rest.map(svc).join('')) : '')));

  put('#n-vpn', data.vpnErr ? none(data.vpnErr) : !vpn.length ? none('No WireGuard VPN on this server') : !peers.length ? none('No device is set up') : table(['Device', 'VPN address', 'From', 'Downloaded', 'Uploaded', 'Last contact'], peers.map(p => {
    const up = active(p, now), ago = p.handshake ? dur(Math.max(0, now - p.handshake)) + ' ago' : '';
    return row(note('peer ' + p.key, peerName(p), up ? `Connected from ${p.home ? 'the home network' : 'outside the home network'}.` : ago ? `Last seen ${ago}.` : 'Not seen since the VPN started.',
      [['VPN address', vpnIP(p)], [up ? 'Connects from' : 'Last address', p.endpoint], ['Last contact', p.handshake && stamp(p.handshake)], ['Downloaded', p.handshake && `${bytes(p.tx)} since the VPN started`], ['Uploaded', p.handshake && `${bytes(p.rx)} since the VPN started`],
        ['Today', sum(p) && bytes(use[p.key].at(-1))], ['14 days', sum(p) && bytes(sum(p))], ['Public key', `${p.key}…`]]),
    'user', up ? 's7' : '', peerName(p), up ? dot('good', 'Connected') : dot('text-3', ago || 'Never'), up ? '' : 'off', [vpnIP(p) !== peerName(p) && vpnIP(p), p.handshake && (p.home ? 'Home' : 'Outside'), p.handshake && `↓ ${bytes(p.tx)}`, p.handshake && `↑ ${bytes(p.rx)}`]);
  }).join('')));

  const today = new Date(now * 1000), day = i => new Date(today.getFullYear(), today.getMonth(), today.getDate() - 13 + i).toLocaleDateString([], {day: 'numeric', month: 'short'});
  const users = peers.filter(sum).sort((a, b) => sum(b) - sum(a)), top = Math.max(1, ...users.flatMap(p => use[p.key]));
  put('#n-use', data.vpnErr ? none(data.vpnErr) : users.length ? `<div class="nlist">${users.map(p =>
    `<button class="nrow nuse" ${note('use ' + p.key, peerName(p), 'Downloaded and uploaded through the VPN.', use[p.key].map((b, i) => [day(i), b && bytes(b)]).reverse())}><span class="ell">${esc(peerName(p))}</span>${more([`Today ${bytes(use[p.key].at(-1))}`, `most ${bytes(Math.max(...use[p.key]))}`])}<span class="nbars" aria-hidden="true">${use[p.key].map((b, i) => `<i ${note(`use ${p.key} ${i}`, `${peerName(p)}, ${i === 13 ? 'today' : day(i)}`, b ? '' : 'No VPN traffic.', [['Traffic', b && bytes(b)], ['Of 14 days', b && `${Math.round(b / sum(p) * 100)}%`]])}><b style="height:${b ? Math.max(4, b / top * 100).toFixed(1) : 0}%"></b></i>`).join('')}</span><span class="nst tnum">${bytes(sum(p))}</span></button>`).join('')}
    <div class="nrow nuse naxis"><span></span><span><span>${day(0)}</span><span>Today</span></span><span></span></div></div>` : none('No VPN traffic seen yet'));

  const devName = d => d.router ? 'Router' : d.name || d.ip, here = d => now - d.last < 900, fresh = d => now - d.first < 7 * 86400;
  const devs = [...devices].sort((a, b) => here(b) - here(a) || fresh(b) - fresh(a) || devName(a).localeCompare(devName(b), undefined, {numeric: true}));
  const dev = d => row(note('dev ' + d.mac, devName(d), here(d) ? 'On the home network now.' : `Last seen ${dur(now - d.last)} ago.`, [['Address', d.ip], ['Name', d.router && d.name], ['Hardware', d.mac], ['First seen', d.first ? stamp(d.first) : 'Already here when this page began to watch'], ['Last seen', stamp(d.last)],
    ['VPN device', peers.filter(p => p.endpoint.replace(/:\d+$/, '') === d.ip && holder(devices, d.ip) === d).map(peerName).join(', ')], ['Turned away', blocked.filter(b => b.from === d.ip && holder(devices, d.ip) === d).map(b => `${b.count}× in 24 hours (${b.ports.join(', ')})`).join('')],
    ['Note', /^.[26ae]/i.test(d.mac) && 'Uses a made-up hardware address, as phones do. It can come back as a new device.']]),
  d.router ? 'net' : 'lan', here(d) ? 's1' : '', devName(d), (fresh(d) ? '<span class="badge">New</span>' : '') + (here(d) ? dot('good', 'Here') : dot('text-3', dur(now - d.last) + ' ago')), here(d) ? '' : 'off', [d.ip, d.mac, d.first && stamp(d.first)]);
  const seen = devs.filter(d => here(d) || fresh(d)), away = devs.filter(d => !seen.includes(d));
  $('#n-home-m').textContent = devs.length ? `${devs.filter(here).length} here` : '';
  put('#n-home', devs.length ? table(['Device', 'Address', 'Hardware', 'First seen', 'State'], seen.map(dev).join(''), 'nmax') + (away.length ? fold('n-away', `${away.length} seen before`, away.map(dev).join('')) : '') : none('No device seen yet'));

  const lookup = k => { const p = peers.find(p => p.key === k), d = devices.find(d => d.mac === k); return p ? peerName(p) : d ? devName(d) : ''; };
  put('#n-chg', changes.length ? table(['Change', 'Detail', 'Time', 'Age'], changes.map((c, i) => { const [text, ic] = changeText(c, lookup);
    return row(note(`chg ${c.t} ${c.kind} ${c.key} ${c.on}`, text, '', [['When', stamp(c.t)], ['Program', c.kind === 'port' && c.name], ['Service', c.kind === 'port' && svcs.filter(s => s.ports.some(p => `${p.proto} ${p.port}` === c.key)).map(s => `${s.name}: ${s.local ? 'only this server' : aud(s)}`).join(', ')], ['ufw rule', c.kind === 'rule' && c.key], ['Comment', c.kind === 'rule' && c.name], ['Hardware', c.kind === 'device' && c.key]]),
      ic, c.kind === 'firewall' && !c.on ? 'critical' : 's1', text, now - c.t < 60 ? 'just now' : `${dur(now - c.t)} ago`, '', [{port: c.name, rule: c.name || c.key, device: c.key}[c.kind], stamp(c.t)]); }).join(''), 'nmax') : none('Nothing changed since this page began to watch'));

  const inner = links.filter(l => l.virtual && !vpn.some(t => t.name === l.name) && !gateways.some(g => g.dev === l.name));
  put('#n-links', table(['Connection', 'Address', 'Speed', 'Device', 'State'], links.filter(l => !inner.includes(l)).map(linkItem).join(''))
    + (dns.length ? '' : none('No DNS server is set, so names such as example.org do not work.'))
    + (inner.length ? fold('n-inner', `${inner.length} more for containers and other software`, inner.map(linkItem).join('')) : ''));

  $('#n-fw-m').innerHTML = `<button class="badge ${kind}" ${note('fw', 'Firewall ' + state.toLowerCase(), fw.state === 'active' ? `${def} The first rule that matches decides. ufw also lets in ping, answers to connections this server started, and device discovery on the home network. Rules that Docker or other tools add are not listed here.` : fw.err || 'The firewall is off, so it blocks nothing.', fw.state === 'active' ? policies : [])}>${icon(ic)}${esc(state)}${icon('info')}</button>`;
  const rule = r => row(note(`rule ${r.nr}`, r.text, '', [['Comment', r.comment], ['Port', r.spec.replace('port ', '')], ['Services', uniq(r.hits.filter(s => !s.local).map(s => s.name)).join(', ')], ['Limit', r.note === 'limited' && 'Repeated tries are blocked for a while'], ['In use', r.note === 'not in use' && 'No, nothing answers there now'], ['Order', `${r.nr} of ${fw.rules.length}`], ['ufw rule', r.raw.join(', ')]]),
    r.ok ? 'check' : 'x', r.ok ? 'good' : 'critical', r.target, r.ok ? esc(r.note) : 'blocked', r.note === 'not in use' ? 'off' : '', [!r.spec.startsWith(r.target.toLowerCase()) && r.spec, r.comment]);
  put('#n-fw', (fw.err ? none(fw.err) : '') + (rules.length ? `<div class="ncols">${[...Map.groupBy(rules, r => r.who)].map(([w, l]) =>
    group(note('from ' + w, w ? who(w) : 'Other rules', w ? 'What the rules say about connections from here.' : 'Rules this page does not put into words.', [['Allowed', l.filter(r => r.ok).map(r => r.target).join(', ')], ['Blocked', l.filter(r => !r.ok).map(r => r.target).join(', ')]]), WHO[w]?.[2] ?? (w ? 'user' : 'set'), WHO[w]?.[1] ?? (w ? 's3' : ''), w ? who(w) : 'Other rules', l.map(rule).join(''))).join('')}</div>`
    : fw.state === 'active' ? none('No rules: only the default applies') : fw.state === 'inactive' ? none('The firewall is off, so it blocks nothing') : '')
    + (blocked.length ? fold('n-blocked', `${tries >= 5000 ? 'The last ' : ''}${tries} blocked ${tries === 1 ? 'try' : 'tries'} from ${blocked.length} address${blocked.length === 1 ? '' : 'es'} in 24 hours`, blocked.slice(0, 30).map(b =>
      row(note('blk ' + b.from, holder(devices, b.from)?.name || b.from, '', [['From', WHO[b.who] && b.who !== 'anyone' ? who(b.who) : 'Another network'], ['Address', b.from], ['Tries', String(b.count)], ['Tried', b.ports.join(', ')], ['Last try', stamp(b.last)]]),
        WHO[b.who]?.[2] ?? 'public', WHO[b.who]?.[1], holder(devices, b.from)?.name || b.from, `${b.count}×`, '', [b.ports.join(', '), stamp(b.last)])).join('')) : ''));
  if (last) tip($(`.netp [data-k="${CSS.escape(last)}"]`));
}
