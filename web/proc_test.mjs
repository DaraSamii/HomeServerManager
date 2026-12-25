// Run: node --test web/  (kept outside web/static so it is not embedded and served)
import test from 'node:test';
import assert from 'node:assert/strict';

const store = {};
globalThis.localStorage = {getItem: k => store[k] ?? null, setItem: (k, v) => { store[k] = v; }, removeItem: k => { delete store[k]; }};
globalThis.matchMedia = () => ({matches: false, addEventListener() {}});
globalThis.addEventListener = () => {};
const {treeRows} = await import('./static/js/proc.js');
const {netName} = await import('./static/js/dash.js');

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

const {ctrlChar, bufferText} = await import('./static/js/core.js');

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
  assert.equal(netName({name: 'enx4c0000000000'}), 'LAN');
  assert.equal(netName({name: 'wwan0'}), 'Mobile data');
  assert.deepEqual(['docker0', 'br-eee16403441e', 'veth1', 'wg0', 'br-lan'].map(v), ['Docker network', 'Docker network', 'Container', 'VPN', 'Virtual network']);
});
