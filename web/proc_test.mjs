// Run: node --test web/  (kept outside web/static so it is not embedded and served)
import test from 'node:test';
import assert from 'node:assert/strict';

const store = {};
globalThis.localStorage = {getItem: k => store[k] ?? null, setItem: (k, v) => { store[k] = v; }, removeItem: k => { delete store[k]; }};
globalThis.matchMedia = () => ({matches: false, addEventListener() {}});
globalThis.addEventListener = () => {};
const {treeRows} = await import('./static/js/proc.js');
const {netName, diskP, fullest} = await import('./static/js/dash.js');

test('treeRows: order, depth, guide colours and groups', () => {
  // 1 ─┬ 2 ─ 4
  //    └ 3
  // 5 (no children), 9 (parent 99 filtered out, so a root with child 10)
  const list = [1, 2, 3, 4, 5, 9, 10].map(pid => ({pid, ppid: {2: 1, 3: 1, 4: 2, 10: 9}[pid] ?? (pid === 9 ? 99 : 0)}));
  const byPid = l => [...l].sort((a, b) => a.pid - b.pid);
  const rows = treeRows(list, byPid);
  assert.deepEqual(rows.map(r => [r.p.pid, r.d, r.last, r.lines, r.g, r.pg, r.k]), [
    [1, 0, true, [], 1, 0, true],
    [2, 1, false, [], 2, 1, true],    // a root's child with children starts its own group
    [4, 2, true, [1], 2, 2, false],   // level-1 guide (group 1, owned by 1) runs on past 4 because 3 still follows
    [3, 1, true, [], 1, 1, false],    // a leaf keeps its parent's group
    [5, 0, true, [], 0, 0, false],    // childless root: no group colour
    [9, 0, true, [], 3, 0, true],
    [10, 1, true, [], 3, 3, false],
  ]);
});

const {ctrlChar, bufferText, bytes} = await import('./static/js/core.js');

test('ctrlChar: the control codes a terminal expects', () => {
  assert.deepEqual(['c', 'C', '[', ' ', '1', 'é'].map(ctrlChar), ['\x03', '\x03', '\x1b', '\0', '1', 'é']);
});

test('bufferText: joins wrapped lines, drops the empty end, keeps the newest lines', () => {
  const rows = [['old'], ['ab  '], ['cd  ', true], ['x   '], ['    ']];
  const buf = {length: rows.length, getLine: i => rows[i] && {isWrapped: !!rows[i][1], translateToString: trim => trim ? rows[i][0].trimEnd() : rows[i][0]}};
  assert.equal(bufferText(buf), 'old\nab  cd\nx');
  assert.equal(bufferText(buf, 4), 'ab  cd\nx');
});

test('netName: plain names for network interfaces', () => {
  const v = name => netName({name, virtual: true});
  assert.equal(netName({name: 'wlp2s0', wifi: true}), 'Wi-Fi');
  assert.equal(netName({name: 'enx020000000000'}), 'LAN');
  assert.equal(netName({name: 'wwan0'}), 'Mobile data');
  assert.deepEqual(['docker0', 'br-0123456789ab', 'veth1', 'wg0', 'br-lan'].map(v), ['Docker network', 'Docker network', 'Container', 'VPN', 'Virtual network']);
});

const {services, sentences, changeText} = await import('./static/js/net.js');

test('network page: ports become services with an audience, rules become sentences', () => {
  const port = (proto, port, program, scope, reach, more) => ({proto, port, program, scope, reach, addrs: ['*'], unit: '', about: '', user: '', container: false, ...more});
  const svcs = services({vpn: [{name: 'wg0', port: 51820, peers: []}], links: [{name: 'wg0', virtual: true, addrs: ['10.9.0.1/24']}], ports: [
    port('tcp', 5432, 'postgres', 'local', [], {container: true}),
    port('tcp', 80, 'gw', 'all', [], {unit: 'gw', about: 'Example Gateway'}),
    port('tcp', 53, 'dnsmasq', 'some', ['vpn'], {addrs: ['10.9.0.1%wg0']}),
    port('udp', 137, 'nmbd', 'all', ['home', 'vpn']), port('tcp', 445, 'smbd', 'all', ['home', 'vpn']),
    port('tcp', 2222, 'sshd', 'all', ['home'], {user: 'demo'}), // a user's program must not pass for the system's SSH
    port('udp', 51820, '', 'all', ['anyone'])]});
  assert.deepEqual(svcs.map(s => [s.name, s.ports.length, s.local]), [['VPN (WireGuard)', 1, false], ['Shared folders (Samba)', 2, false], ['sshd', 1, false],
    ['Name lookup (DNS)', 1, false], ['Example Gateway', 1, false], ['Database', 1, true]]);
  assert.deepEqual(svcs[3].only, ['VPN address 10.9.0.1']);
  const rule = (to, action, dir, from, who, ports = '', proto = '', dest = '') => ({to, action, dir, from, comment: '', who, ports, proto, dest});
  assert.deepEqual(sentences([
    rule('137,138/udp', 'ALLOW', 'IN', '192.0.2.0/24', 'home', '137,138', 'udp'),
    rule('51820/udp', 'ALLOW', 'IN', 'Anywhere', 'anyone', '51820', 'udp'), rule('51820/udp (v6)', 'ALLOW', 'IN', 'Anywhere (v6)', 'anyone', '51820', 'udp'),
    rule('6000:6007/tcp', 'DENY', 'IN', '203.0.113.7', '203.0.113.7', '6000:6007', 'tcp'),
    rule('Anywhere on eth0', 'ALLOW', 'FWD', 'Anywhere on wg0', 'vpn', '', '', 'anyone'),
    rule('Anywhere', 'DENY', 'IN', '203.0.113.9', '203.0.113.9'),
    rule('25/tcp', 'DENY', 'OUT', 'Anywhere', '')], svcs).map(s => [s.text, s.raw.length]), [
    ['Home network can use Shared folders (Samba)', 1], ['Anyone can use VPN (WireGuard)', 2], ['203.0.113.7 cannot use port 6000 to 6007', 1],
    ['VPN devices can go through this server to other networks', 1], ['203.0.113.9 cannot use any port', 1], ['25/tcp DENY OUT Anywhere', 0]]);
  // the hover cards link a rule to the services it is about
  const [samba, all, out] = sentences([rule('137,138/udp', 'ALLOW', 'IN', '192.0.2.0/24', 'home', '137,138', 'udp'), rule('Anywhere', 'DENY', 'IN', '203.0.113.9', '203.0.113.9'), rule('25/tcp', 'DENY', 'OUT', 'Anywhere', '')], svcs);
  assert.deepEqual([samba.hits.map(s => s.name), samba.spec, all.hits.length, all.spec, out.hits], [['Shared folders (Samba)'], 'port 137, 138 (UDP)', svcs.length, '', []]);
});

test('network page: changes read as sentences', () => {
  const t = (kind, key, name, on, look) => changeText({kind, key, name, on}, look)[0];
  assert.deepEqual([t('port', 'tcp 8080', 'web', true), t('port', 'udp 53', '', false), t('vpn', 'AAAA', 'demo', false), t('device', '02:00', '192.0.2.7', true, () => 'phone'), t('firewall', 'on', '', false)],
    ['Port 8080 opened', 'Port 53 (UDP) closed', 'VPN device demo removed', 'New at home: phone', 'Firewall turned off']);
});

test('diskP and fullest: reserved blocks count as neither used nor free, and the fullest disks come first', () => {
  const d = (mount, used, free) => ({mount, used, free, total: 100});
  assert.equal(diskP(d('/', 95, 0)), 100);
  assert.equal(diskP(undefined), 0);
  assert.deepEqual(fullest([d('/', 10, 85), d('/a', 1, 94), d('/b', 2, 93), d('/home', 94, 1)]).map(x => x.mount), ['/home', '/', '/b']);
});

test('bytes: one decimal below 100, and rounding never gives 1024', () => {
  assert.deepEqual([1023.7, 1023.6 * 1024, 99.96 * 1048576, 15.5 * 2 ** 30, 732 * 2 ** 30].map(n => bytes(n)), ['1.0 KiB', '1.0 MiB', '100 MiB', '15.5 GiB', '732 GiB']);
});

test('holder: the newest device with an address, not one that left', async () => {
  const {holder} = await import('./static/js/net.js');
  assert.equal(holder([{mac: 'old', ip: '192.0.2.7', last: 1}, {mac: 'new', ip: '192.0.2.7', last: 9}], '192.0.2.7').mac, 'new');
});
