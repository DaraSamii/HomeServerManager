// Files: a Dolphin-like manager over /api/files. Paths are relative to home ("." is home).
// Names come from the disk, so they only reach the page through esc() or textContent, and rows carry indices, never names.
import {$, $$, esc, api, icon, bytes, date, menu, ask, fail, toast, emit, on, S, set, fileURL, clamp} from './core.js';
import {edit} from './editor.js';
import {lang, tokens, html} from './syntax.js';

const EXT = {
  image: 'png jpg jpeg gif webp avif svg bmp ico heic tif tiff', video: 'mp4 webm mkv mov avi m4v', music: 'mp3 ogg wav flac m4a opus aac',
  archive: 'zip tar gz tgz xz bz2 7z rar zst deb rpm iso', doc: 'pdf doc docx odt rtf xls xlsx ods ppt pptx odp epub tex md txt csv',
  code: 'js ts go py c h cpp rs java sh zsh json yaml yml toml xml html css svelte sql lua rb php conf ini cfg log mk tsx jsx scss env service desktop bib srt',
};
const KIND = {};
for (const [k, v] of Object.entries(EXT)) for (const x of v.split(' ')) KIND[x] = k;
const TEXT = new Set((EXT.code + ' md txt csv tex').split(' '));
const INLINE = new Set('png jpg jpeg gif webp avif svg bmp ico mp4 webm mkv mov m4v mp3 ogg wav flac m4a opus aac pdf'.split(' '));
const PLACE_IC = {Home: 'home', Desktop: 'desktop', Documents: 'doc', Downloads: 'download', Music: 'music', Pictures: 'image', Videos: 'video', Public: 'public', Templates: 'templates'};
const KIND_IC = {dir: 'folder', image: 'image', video: 'video', music: 'music', archive: 'archive', doc: 'doc', code: 'code', link: 'link', file: 'file'};
const COLS = [['name', 'Name'], ['size', 'Size', 1], ['mtime', 'Modified', 1], ['kind', 'Type']];

const join = (d, n) => !d || d === '.' ? n : d + '/' + n;
const parent = p => p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '.';
const ext = n => { const i = n.lastIndexOf('.'); return i > 0 ? n.slice(i + 1).toLowerCase() : ''; };
const loc = o => o.startsWith('/') ? parent(o) : parent(o) === '.' ? '~' : '~/' + parent(o);
const kind = e => e.dir ? 'dir' : e.link ? 'link' : KIND[ext(e.name)] || 'file';
// thumbnails come from the server (pdftoppm, ffmpeg); a failed one falls back to the type icon through the img's onerror
const hasThumb = e => e.p && (['image', 'video'].includes(kind(e)) || (!e.dir && ext(e.name) === 'pdf'));
const thumb = e => `<img loading="lazy" alt="" class="t-${kind(e)}" src="${esc('/api/files/thumb?path=' + encodeURIComponent(e.p) + '&m=' + e.mtime)}">`;
const editable = e => !e.dir && !e.link && (TEXT.has(ext(e.name)) || !ext(e.name)); // no extension: .bashrc, Makefile, README
const media = e => ['image', 'video', 'music', 'archive'].includes(kind(e)) || ext(e.name) === 'pdf';
// Documents, code and unknown files get a page with a coloured extension tag (PDF red, Word blue, ...), so formats differ at a glance.
const FAM = {pdf: 'pdf', doc: 'word', docx: 'word', odt: 'word', rtf: 'word', xls: 'sheet', xlsx: 'sheet', ods: 'sheet', csv: 'sheet', ppt: 'slide', pptx: 'slide', odp: 'slide', epub: 'book', md: 'text', txt: 'text', tex: 'text'};
const fic = (e, cls = '') => {
  const k = kind(e), x = ext(e.name);
  if (!x || !['doc', 'code', 'file'].includes(k)) return icon(KIND_IC[k], `fi k-${k} ${cls}`);
  return `<svg class="ic fi k-${k} t-${FAM[x] || k} ${cls}" viewBox="0 0 24 24" aria-hidden="true"><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/><rect class="tag" x="2" y="12" width="17" height="7" rx="1.5"/><text x="10.5" y="17.4" text-anchor="middle">${esc(x.slice(0, 4).toUpperCase())}</text></svg>`;
};
const sortSt = Object.assign({k: 'name', desc: false}, JSON.parse(localStorage.getItem('hsm.files') || '{}'));
const trashSort = {k: 'mtime', desc: true}, st = () => mode === 'trash' ? trashSort : sortSt; // Trash opens newest deleted first

let root, cwd = '.', items = [], sel = new Set(), anchor = -1, cur = -1, back = [], fwd = [], mode = 'dir', query = '';
let touch = false, selecting = false; // touch: the last press was a finger; selecting: taps add and remove items
let clip = null, places = null, typed = '', typedAt = 0, statTimer = 0, searchTimer = 0, loadSeq = 0;

export function init(el) {
  root = el;
  el.innerHTML = `<div class="fm ${S.filesPane ? '' : 'nopane'}">
    <nav class="glass panel places" id="f-places" aria-label="Places"></nav>
    <div class="glass panel f-main">
      <div class="toolbar">
        <button class="btn icon" id="f-placesbtn" title="Places">${icon('sidebar')}</button>
        <button class="btn icon" id="f-back" title="Back (Alt+Left)">${icon('back')}</button>
        <button class="btn icon" id="f-fwd" title="Forward (Alt+Right)">${icon('fwd')}</button>
        <button class="btn icon" id="f-up" title="Up (Alt+Up)">${icon('up')}</button>
        <div class="crumbs" id="f-crumbs" title="Click empty space or press Ctrl+L to type a path"></div>
        <button class="btn icon" id="f-copyloc" title="Copy location path">${icon('copy')}</button>
        <label class="search">${icon('search')}<input class="input" id="f-q" placeholder="Search here" spellcheck="false"></label>
        <div class="seg" id="f-view"><button data-v="list" title="List">${icon('list')}</button><button data-v="grid" title="Icons">${icon('grid')}</button></div>
        <button class="btn icon" id="f-hid" title="Show hidden files (Ctrl+H)">${icon('eye')}</button>
        <button class="btn" id="f-new">${icon('plus')}New</button>
        <button class="btn icon" id="f-more" title="More actions">${icon('dots')}</button>
        <button class="btn icon" id="f-panebtn" title="Information panel (F11)">${icon('sidebar')}</button>
      </div>
      <div class="f-body">
        <div class="f-list scroll" id="f-list" tabindex="0" aria-label="Files"></div>
        <aside class="f-pane scroll" id="f-pane"></aside>
      </div>
      <div class="status" id="f-status"></div>
    </div></div>`;

  $('#f-back').onclick = () => goBack();
  $('#f-fwd').onclick = () => goFwd();
  $('#f-up').onclick = () => mode === 'dir' ? go(parent(cwd)) : go(cwd);
  $('#f-view').onclick = e => { const v = e.target.closest('button')?.dataset.v; if (v) set('filesView', v); };
  $('#f-hid').onclick = () => set('filesHidden', !S.filesHidden);
  $('#f-panebtn').onclick = () => set('filesPane', !S.filesPane);
  $('#f-new').onclick = e => menu(newItems(), e.currentTarget);
  $('#f-more').onclick = e => (selecting ? itemMenu : bgMenu)(e.currentTarget);
  $('#f-placesbtn').onclick = e => menu([...(places?.places || []).map(p => ({label: p.name, icon: PLACE_IC[p.name] || 'folder', run: () => go(p.path)})),
    '-', {label: 'Trash', icon: 'trash', run: () => showTrash()}], e.currentTarget);
  $('#f-copyloc').onclick = () => copyPath({p: cwd});
  $('#f-crumbs').onclick = e => { const b = e.target.closest('button'); if (b) go(b.dataset.p); else editPath(); };
  $('#f-q').oninput = e => { clearTimeout(searchTimer); searchTimer = setTimeout(() => search(e.target.value.trim()), 300); };
  $('#f-q').onkeydown = e => { if (e.key === 'Escape') { e.target.value = ''; search(''); $('#f-list').focus(); } if (e.key === 'ArrowDown') { e.preventDefault(); $('#f-list').focus(); pick(0); } };

  const list = $('#f-list');
  el.addEventListener('pointerdown', e => { touch = e.pointerType === 'touch'; }, true);
  list.addEventListener('mousedown', e => {
    const i = idx(e.target);
    if (i >= 0 && (touch || e.target.closest('.more'))) return; // the click handler decides
    if (i < 0) { if (e.button === 0 && !e.ctrlKey && !e.shiftKey) { sel.clear(); cur = -1; paint(); } return; }
    if (e.button === 2 && sel.has(i)) return; // right-click inside the selection keeps it
    if (e.button === 0 && sel.has(i) && !e.ctrlKey && !e.shiftKey) return; // may start a drag of the whole selection; click handler narrows it
    pick(i, e);
  });
  list.addEventListener('click', e => {
    const i = idx(e.target), more = e.target.closest('.more');
    if (i < 0) return;
    if (more) { if (!sel.has(i)) pick(i); itemMenu(more); }
    else if (touch) tap(i);
    else if (!e.ctrlKey && !e.shiftKey && sel.size > 1) pick(i);
  });
  list.addEventListener('dblclick', e => { const i = idx(e.target); if (i >= 0 && !touch && !e.target.closest('.more')) open(items[i]); });
  list.addEventListener('contextmenu', e => { e.preventDefault(); const i = idx(e.target);
    if (i < 0) return bgMenu(e);
    if (!sel.has(i)) pick(i); // a long press sends no mousedown first
    itemMenu(e);
  });
  list.addEventListener('click', e => { const th = e.target.closest('th[data-k]'); if (th) { const k = th.dataset.k; st().desc = st().k === k ? !st().desc : k !== 'name'; st().k = k; localStorage.setItem('hsm.files', JSON.stringify(sortSt)); sortItems(); render(); } });
  dnd(list);
  $('#f-places').addEventListener('click', e => { const b = e.target.closest('.pl'); if (b) b.dataset.trash ? showTrash() : go(b.dataset.p); });
  $('#f-places').addEventListener('contextmenu', e => { const b = e.target.closest('.pl'); if (!b || b.dataset.trash) return; e.preventDefault();
    menu([{label: 'Open', icon: 'folder', run: () => go(b.dataset.p)}, {label: 'Open terminal here', icon: 'term', run: () => emit('open-term', b.dataset.p)}], e); });
  on('settings', k => { if (!root || !['filesView', 'filesHidden', 'filesPane', '*'].includes(k)) return; if (k === 'filesHidden' || k === '*') reload(); else render(); });
  loadPlaces();
  go('.', true);
}

export function show() { if (root) { reload(); loadPlaces(); } }

// ---------- loading ----------
async function go(p, noHist) {
  p = p || '.';
  if (!noHist && (mode !== 'dir' || p !== cwd)) { back.push(mode === 'trash' ? '\0trash' : cwd); fwd = []; }
  mode = 'dir'; query = ''; $('#f-q').value = '';
  await load(p);
}
async function load(p, keep) {
  const seq = ++loadSeq;
  try {
    const d = await api('/api/files/list?path=' + encodeURIComponent(p) + (S.filesHidden ? '&hidden=1' : ''));
    if (seq !== loadSeq) return;
    const names = keep ? new Set([...sel].map(i => items[i]?.name)) : null;
    cwd = d.path || p;
    items = (d.entries || []).map(e => ({...e, p: join(cwd, e.name)}));
    sortItems();
    sel = new Set(); cur = -1;
    if (names) items.forEach((e, i) => { if (names.has(e.name)) { sel.add(i); cur = i; } });
    render();
  } catch (e) { if (seq === loadSeq) { fail(e); if (e.status === 404 && p !== '.') go('.', true); } }
}
const reload = () => mode === 'trash' ? showTrash(true) : query ? search(query) : load(cwd, true);
function goBack() { const p = back.pop(); if (p == null) return; fwd.push(mode === 'trash' ? '\0trash' : cwd); p === '\0trash' ? showTrash(true) : (mode = 'dir', load(p)); }
function goFwd() { const p = fwd.pop(); if (p == null) return; back.push(mode === 'trash' ? '\0trash' : cwd); p === '\0trash' ? showTrash(true) : (mode = 'dir', load(p)); }

async function search(q) {
  query = q;
  if (!q) return load(cwd);
  const seq = ++loadSeq;
  $('#f-status').innerHTML = `<span>Searching “${esc(q)}”…</span>`;
  try {
    const d = await api(`/api/files/search?path=${encodeURIComponent(cwd)}&q=${encodeURIComponent(q)}${S.filesHidden ? '&hidden=1' : ''}`);
    if (seq !== loadSeq) return;
    items = (d.hits || []).map(h => ({...h, p: join(h.parent, h.name)}));
    sortItems(); sel = new Set(); cur = -1;
    render(d.partial ? 'Search stopped early: showing the first matches.' : '');
  } catch (e) { fail(e); }
}

async function showTrash(noHist) {
  if (!noHist && mode !== 'trash') { back.push(cwd); fwd = []; }
  mode = 'trash'; query = ''; $('#f-q').value = '';
  try {
    const d = await api('/api/files/trash');
    items = (d.entries || []).map(e => ({...e, p: null}));
    sortItems(); sel = new Set(); cur = -1; render();
  } catch (e) { fail(e); }
}

async function loadPlaces() {
  try { places = await api('/api/files/places'); } catch (e) { return; }
  const used = places.total ? (places.total - places.free) / places.total * 100 : 0;
  $('#f-places').innerHTML = '<div class="label">Places</div>' +
    places.places.map(p => `<button class="pl" data-p="${esc(p.path)}">${icon(PLACE_IC[p.name] || 'folder')}<span class="ell">${esc(p.name)}</span></button>`).join('') +
    `<div class="label">System</div><button class="pl" data-trash="1">${icon('trash')}<span>Trash</span></button>` +
    `<div class="space"><span>${bytes(places.free)} free of ${bytes(places.total)}</span><div class="meter"><i class="${used > 95 ? 'critical' : used > 85 ? 'warning' : ''}" style="width:${used}%"></i></div></div>`;
  markPlace();
}
const markPlace = () => $$('#f-places .pl').forEach(b => b.classList.toggle('on', mode === 'trash' ? !!b.dataset.trash : b.dataset.p === cwd));

function sortItems() {
  const k = st().k, m = st().desc ? -1 : 1;
  const key = mode === 'trash' && k === 'mtime' ? e => e.deleted : k === 'kind' ? kind : e => e[k];
  const coll = new Intl.Collator(undefined, {numeric: true, sensitivity: 'base'});
  items.sort((a, b) => (mode !== 'trash' && b.dir - a.dir) || m * (typeof key(a) === 'string' ? coll.compare(key(a), key(b)) : (key(a) ?? 0) - (key(b) ?? 0)) || coll.compare(a.name, b.name));
}

// ---------- rendering ----------
const moreBtn = e => `<button class="btn icon ghost more" aria-label="Actions for ${esc(e.name)}">${icon('dots')}</button>`; // shown on touch screens only
function render(note = '') {
  if (!root) return;
  $('.fm', root).classList.toggle('nopane', !S.filesPane);
  $('#f-panebtn').classList.toggle('on', S.filesPane);
  $('#f-hid').classList.toggle('on', S.filesHidden);
  $('#f-hid').innerHTML = icon(S.filesHidden ? 'eye' : 'eyeoff');
  $$('#f-view button').forEach(b => b.classList.toggle('on', b.dataset.v === S.filesView));
  $('#f-back').disabled = !back.length; $('#f-fwd').disabled = !fwd.length; $('#f-up').disabled = mode === 'dir' && cwd === '.' && !query;
  crumbs(); markPlace();
  const list = $('#f-list'), cutSet = new Set(clip?.op === 'move' ? clip.paths : []);
  if (!items.length) {
    list.innerHTML = `<div class="empty">${icon(mode === 'trash' ? 'trash' : query ? 'search' : 'folder', 'xl')}<div>${mode === 'trash' ? 'Trash is empty' : query ? 'No matches' : 'This folder is empty'}</div>${mode === 'dir' && !query ? '<div class="faint">Drop files here to upload them</div>' : ''}</div>`;
  } else if (S.filesView === 'grid' && mode === 'dir') {
    list.innerHTML = '<div class="grid">' + items.map((e, i) => `<div class="gi${sel.has(i) ? ' sel' : ''}${cutSet.has(e.p) ? ' cut' : ''}${e.name[0] === '.' ? ' hid' : ''}" data-i="${i}" draggable="true" title="${esc(e.name)}">
      <div class="th${kind(e) === 'video' ? ' vid' : ''}">${hasThumb(e) ? thumb(e) : fic(e)}</div><div class="n">${esc(e.name)}</div>${moreBtn(e)}</div>`).join('') + '</div>';
    for (const img of $$('img', list)) img.onerror = () => { const e = items[idx(img)]; if (e) img.outerHTML = fic(e); };
  } else {
    const cols = mode === 'trash' ? [['name', 'Name'], ['orig', 'Original location'], ['mtime', 'Deleted', 1], ['size', 'Size', 1]] :
      query ? [['name', 'Name'], ['parent', 'Folder'], ['size', 'Size', 1], ['mtime', 'Modified', 1]] : COLS;
    list.innerHTML = `<table class="table"><thead><tr>${cols.map(([k, t, r]) => `<th data-k="${k}" class="${r ? 'r' : ''}${st().k === k ? ' sorted' : ''}">${t}${st().k === k ? icon(st().desc ? 'down' : 'up') : ''}</th>`).join('')}<th class="mo"></th></tr></thead><tbody>` +
      items.map((e, i) => `<tr data-i="${i}" draggable="${mode === 'dir'}" class="${sel.has(i) ? 'sel' : ''}${cutSet.has(e.p) ? ' cut' : ''}${e.name[0] === '.' ? ' hid' : ''}">` + cols.map(([k, , r]) => {
        if (k === 'name') return `<td class="nm">${fic(e)}<span class="ell">${esc(e.name)}</span></td>`;
        if (k === 'size') return `<td class="r dim">${e.dir ? '' : bytes(e.size)}</td>`;
        if (k === 'mtime') return `<td class="r dim">${mode === 'trash' ? esc((e.deleted || '').replace('T', ' ')) : date(e.mtime)}</td>`;
        if (k === 'kind') return `<td class="dim">${e.dir ? 'Folder' : esc(ext(e.name).toUpperCase() || 'File')}</td>`;
        if (k === 'orig') return `<td class="dim ell">${esc(loc(e.orig))}</td>`;
        return `<td class="dim ell">${esc(e.parent === '.' ? '~' : '~/' + e.parent)}</td>`;
      }).join('') + `<td class="mo">${moreBtn(e)}</td></tr>`).join('') + '</tbody></table>';
  }
  status(note); pane();
}

function crumbs() {
  const c = $('#f-crumbs');
  $('#f-copyloc').hidden = mode === 'trash';
  if (mode === 'trash') { c.innerHTML = `${icon('trash')}<button data-p=".">Trash</button>`; return; }
  const parts = cwd === '.' ? [] : cwd.split('/');
  let acc = '.';
  c.innerHTML = `<button data-p=".">${icon('home')} Home</button>` + parts.map(p => { acc = join(acc, p); return icon('fwd') + `<button data-p="${esc(acc)}">${esc(p)}</button>`; }).join('') +
    (query ? icon('search') + `<span class="faint">“${esc(query)}”</span>` : '');
  c.scrollLeft = c.scrollWidth; // deep paths: show the folder you are in
}

function editPath() {
  if (mode !== 'dir') return;
  const c = $('#f-crumbs'), inp = document.createElement('input');
  inp.className = 'input path-in'; inp.spellcheck = false; inp.value = cwd === '.' ? '~/' : '~/' + cwd + '/';
  c.replaceWith(inp); inp.focus();
  // Chrome fires blur while the focused input is being removed; drop it so done() runs once
  // paths are relative to home, so a pasted full path /home/user/x loses its home part
  const rel = p => { p = p.trim(); const h = places?.home; return h && (p + '/').startsWith(h + '/') ? p.slice(h.length) : p; };
  const done = p => { inp.onblur = null; inp.replaceWith(c); if (p != null) go(rel(p).replace(/^~\/?/, '').replace(/^\/+|\/+$/g, '') || '.'); else $('#f-list').focus(); };
  inp.onkeydown = e => { if (e.key === 'Enter') done(inp.value); if (e.key === 'Escape') { e.preventDefault(); done(null); } e.stopPropagation(); };
  inp.onblur = () => done(null);
}

function status(note) {
  if (!sel.size) selecting = false;
  const dirs = items.filter(e => e.dir).length, s = [...sel].map(i => items[i]), sz = s.reduce((a, e) => a + (e.dir ? 0 : e.size || 0), 0);
  const used = places?.total ? (places.total - places.free) / places.total * 100 : 0;
  $('#f-status').innerHTML = `<span>${dirs} folder${dirs === 1 ? '' : 's'}, ${items.length - dirs} file${items.length - dirs === 1 ? '' : 's'}</span>` +
    (s.length ? `<span>${s.length} selected${sz ? ' · ' + bytes(sz) : ''}</span>` : '') + (note ? `<span class="faint">${esc(note)}</span>` : '') +
    (clip ? `<span class="faint">${clip.paths.length} item${clip.paths.length === 1 ? '' : 's'} on the clipboard (${clip.op === 'move' ? 'cut' : 'copied'})</span>` : '') +
    (places?.total ? `<span class="sp"></span><span>${bytes(places.free)} free</span><div class="meter"><i style="width:${used}%"></i></div>` : '');
}

function pane() {
  if (!S.filesPane) return;
  const p = $('#f-pane'), s = [...sel].map(i => items[i]);
  clearTimeout(statTimer);
  if (s.length !== 1) {
    const e = s.length ? null : {name: mode === 'trash' ? 'Trash' : cwd === '.' ? 'Home' : cwd.split('/').pop(), dir: true};
    p.innerHTML = e ? `<div class="pv">${icon(mode === 'trash' ? 'trash' : 'folder', 'fi k-dir')}</div><h4>${esc(e.name)}</h4><dl class="props"><dt>Items</dt><dd>${items.length}</dd></dl>`
      : `<div class="pv">${icon('copy', 'fi')}</div><h4>${s.length} items selected</h4><dl class="props"><dt>Size</dt><dd>${bytes(s.reduce((a, e) => a + (e.dir ? 0 : e.size || 0), 0))} (files only)</dd></dl>`;
    return;
  }
  const e = s[0], k = kind(e);
  p.innerHTML = `<div class="pv">${k === 'image' && e.p ? `<img alt="" src="${esc(fileURL(e.p, true))}">` : hasThumb(e) ? thumb(e) : fic(e)}</div><h4>${esc(e.name)}</h4>
    <dl class="props">${mode === 'trash' ? `<dt>From</dt><dd>${esc(loc(e.orig))}</dd><dt>Deleted</dt><dd>${esc((e.deleted || '').replace('T', ' '))}</dd>` : ''}
    <dt>Type</dt><dd>${e.dir ? 'Folder' : esc(ext(e.name).toUpperCase() || 'File')}</dd><dt>Size</dt><dd id="f-psize">${e.dir ? '…' : bytes(e.size) + ` <span class="faint">(${(e.size || 0).toLocaleString()} B)</span>`}</dd>
    <dt>Modified</dt><dd>${date(e.mtime)}</dd><dt>Mode</dt><dd class="mono">${esc(e.mode)}</dd>${query ? `<dt>Folder</dt><dd>~/${esc(e.parent === '.' ? '' : e.parent)}</dd>` : ''}</dl>
    <div class="acts">${mode === 'trash' ? `<button class="btn" data-a="restore">${icon('restore')}Restore</button>` : `<button class="btn" data-a="open">${icon('external')}Open</button>${e.dir ? '' : `<button class="btn" data-a="dl">${icon('download')}Download</button>`}`}</div>`;
  $('.acts', p).onclick = ev => { const a = ev.target.closest('button')?.dataset.a; if (a === 'open') open(e); if (a === 'dl') download([e]); if (a === 'restore') restore(); };
  const pi = $('.pv img', p); if (pi) pi.onerror = () => { pi.outerHTML = fic(e); };
  if (e.dir && e.p) statTimer = setTimeout(async () => { // folder sizes need a walk, so only after the selection settles
    try { const st = await api('/api/files/stat?path=' + encodeURIComponent(e.p)); const el = $('#f-psize'); if (el && items[cur] === e) el.textContent = `${bytes(st.total)} in ${st.items.toLocaleString()} items${st.partial ? ' (at least)' : ''}`; } catch {}
  }, 300);
}

// ---------- selection ----------
const idx = t => { const n = t.closest?.('[data-i]'); return n ? +n.dataset.i : -1; };
function pick(i, e = {}) {
  i = clamp(i, 0, items.length - 1);
  if (!items.length) return;
  if (e.shiftKey && anchor >= 0) { if (!e.ctrlKey) sel.clear(); for (let j = Math.min(anchor, i); j <= Math.max(anchor, i); j++) sel.add(j); }
  else if (e.ctrlKey) { sel.has(i) ? sel.delete(i) : sel.add(i); anchor = i; }
  else { sel = new Set([i]); anchor = i; }
  cur = i; paint();
  $(`#f-list [data-i="${i}"]`)?.scrollIntoView({block: 'nearest'});
}
function paint() { // cheaper than render(): only classes, pane and status change
  for (const n of $$('#f-list [data-i]')) n.classList.toggle('sel', sel.has(+n.dataset.i));
  status(); pane();
}
function tap(i) { // a finger has no double click: one tap opens. Files open in quick look, so no tap lands in the editor
  const e = items[i];
  if (selecting) return pick(i, {ctrlKey: true});
  pick(i);
  if (mode === 'trash') return;
  if (e.dir) go(e.p); else quickLook(e);
}
const picked = () => [...sel].sort((a, b) => a - b).map(i => items[i]).filter(Boolean);

// ---------- actions ----------
function open(e) {
  if (!e) return;
  if (mode === 'trash') return;
  if (e.dir) return go(e.p);
  const x = ext(e.name);
  if (editable(e)) edit(e, reload);
  else if (INLINE.has(x)) quickLook(e);
  else download([e]);
}
function download(list) {
  const a = document.createElement('a');
  a.href = list.length === 1 && !list[0].dir ? fileURL(list[0].p) : '/api/files/zip?' + list.map(e => 'path=' + encodeURIComponent(e.p)).join('&');
  a.download = ''; document.body.append(a); a.click(); a.remove();
}
async function run(path, body, okMsg) {
  try { await api('/api/files/' + path, {method: 'POST', body}); if (okMsg) toast(okMsg, 'ok'); } catch (e) { fail(e); }
  loadPlaces(); await reload(); // callers select the new name, so the list must be fresh
}
async function create(dir) {
  const name = await ask({title: dir ? 'New folder' : 'New file', text: `In ${cwd === '.' ? 'Home' : '~/' + cwd}`, value: dir ? 'New Folder' : 'New File.txt', ok: 'Create', select: !dir});
  if (!name) return;
  await run(dir ? 'mkdir' : 'touch', {dir: cwd, name});
  const i = items.findIndex(e => e.name === name); if (i >= 0) pick(i);
}
async function rename() {
  const e = items[cur]; if (!e || !sel.has(cur) || mode !== 'dir') return;
  const name = await ask({title: 'Rename', value: e.name, ok: 'Rename', select: !e.dir});
  if (!name || name === e.name) return;
  await run('rename', {path: e.p, name});
  const i = items.findIndex(x => x.name === name); if (i >= 0) pick(i);
}
async function trash(list = picked()) {
  if (!list.length || mode !== 'dir') return;
  await run('trash', {paths: list.map(e => e.p)}, `Moved ${list.length === 1 ? '“' + list[0].name + '”' : list.length + ' items'} to the Trash`);
}
async function destroy(list = picked()) {
  if (!list.length) return;
  const what = list.length === 1 ? `“${list[0].name}”` : `${list.length} items`;
  if (!await ask({title: `Delete ${what} for good?`, text: 'This cannot be undone. The items do not go to the Trash.', ok: 'Delete', danger: true})) return;
  if (mode === 'trash') await run('empty-trash', {names: list.map(e => e.name)});
  else await run('delete', {paths: list.map(e => e.p)});
}
async function restore(list = picked()) { if (list.length) await run('restore', {names: list.map(e => e.name)}, `Restored ${list.length} item${list.length === 1 ? '' : 's'}`); }
async function emptyTrash() {
  if (!items.length) return;
  if (await ask({title: 'Empty the Trash?', text: `${items.length} item${items.length === 1 ? '' : 's'} will be deleted for good. This cannot be undone.`, ok: 'Empty Trash', danger: true}))
    await run('empty-trash', {names: items.map(e => e.name)});
}
function toClip(op, list = picked()) {
  if (!list.length || mode !== 'dir') return;
  clip = {op, paths: list.map(e => e.p)}; selecting = false;
  toast(`${list.length} item${list.length === 1 ? '' : 's'} ${op === 'move' ? 'cut' : 'copied'}`, 'info', 1500);
  render();
}
async function paste(to = cwd) {
  if (!clip || mode !== 'dir') return;
  const c = clip;
  if (c.op === 'move') clip = null;
  await run(c.op, {paths: c.paths, to});
}
async function copyPath(e) {
  const p = places?.home ? places.home + (e.p === '.' ? '' : '/' + e.p) : '~/' + e.p;
  try { await navigator.clipboard.writeText(p); toast('Path copied', 'ok', 1500); } catch { ask({title: 'Path', value: p, ok: 'Close'}); }
}
async function props(list = picked()) {
  const ps = list.length ? list.map(e => e.p) : [cwd];
  try {
    const st = await Promise.all(ps.map(p => api('/api/files/stat?path=' + encodeURIComponent(p))));
    const d = document.createElement('dialog'), one = st.length === 1 ? st[0] : null;
    const total = st.reduce((a, s) => a + s.total, 0), n = st.reduce((a, s) => a + s.items, 0);
    d.innerHTML = `<h2>${one ? esc(one.name || 'Home') : st.length + ' items'}</h2><dl class="props" style="margin:10px 0 16px">
      ${one ? `<dt>Location</dt><dd>${esc(one.abs.slice(0, one.abs.lastIndexOf('/')) || '/')}</dd><dt>Type</dt><dd>${one.dir ? 'Folder' : one.link ? 'Link' : esc(ext(one.name).toUpperCase() || 'File')}</dd>` : ''}
      ${one?.target ? `<dt>Points to</dt><dd>${esc(one.target)}</dd>` : ''}
      <dt>Size</dt><dd>${bytes(total)} <span class="faint">(${total.toLocaleString()} B)</span>${st.some(s => s.partial) ? ' at least' : ''}</dd>
      ${n ? `<dt>Contains</dt><dd>${n.toLocaleString()} items</dd>` : ''}
      ${one ? `<dt>Modified</dt><dd>${date(one.mtime)}</dd><dt>Permissions</dt><dd class="mono">${esc(one.mode)}</dd><dt>Owner UID</dt><dd>${one.uid}</dd>` : ''}</dl>
      <div class="acts"><button class="btn primary">Close</button></div>`;
    document.body.append(d);
    const close = () => { d.close(); d.remove(); };
    $('button', d).onclick = close; d.addEventListener('cancel', close); d.addEventListener('click', e => { if (e.target === d) close(); });
    d.showModal();
  } catch (e) { fail(e); }
}

// Quick look: Space shows images, media and the first 256 KiB of text without leaving the folder.
async function quickLook(e = items[cur]) {
  if (!e || e.dir || !e.p || mode !== 'dir') return;
  const x = ext(e.name), k = kind(e), url = fileURL(e.p, true);
  const d = document.createElement('dialog');
  d.className = 'ql' + (x === 'pdf' ? ' wide' : '');
  d.innerHTML = `<h2>${esc(e.name)}</h2><div class="ql-b"></div><div class="acts"><span class="dim">${bytes(e.size)} · ${date(e.mtime)}</span>
    <button class="btn" data-a="dl">${icon('download')}Download</button>${INLINE.has(x) ? `<button class="btn" data-a="tab">${icon('external')}New tab</button>` : media(e) ? '' : `<button class="btn" data-a="edit">${icon('edit')}Edit</button>`}<button class="btn primary" data-a="x" autofocus>Close</button></div>`;
  const b = $('.ql-b', d);
  const none = text => { b.innerHTML = `<div class="empty">${icon('warn', 'lg')}<span>${text}</span></div>`; };
  if (k === 'image') {
    b.innerHTML = `<img alt="" src="${esc(url)}">`;
    b.firstChild.addEventListener('error', () => none('This browser cannot show this picture. Download it to open it in another app.')); // HEIC, TIFF
  } else if (x === 'pdf' && (!navigator.pdfViewerEnabled || matchMedia('(pointer:coarse)').matches)) { // phones: no PDF viewer inside a page
    const src = '/api/files/pdf?path=' + encodeURIComponent(e.p);
    b.classList.add('pages'); b.tabIndex = 0; b.innerHTML = '<div class="empty">Loading…</div>';
    api(src).then(({pages}) => {
      b.innerHTML = Array.from({length: pages}, (_, i) => `<img loading="lazy" alt="Page ${i + 1} of ${pages}" src="${esc(`${src}&page=${i + 1}&m=${e.mtime}`)}">`).join('');
    }).catch(() => none('No preview for this PDF. It may be damaged or locked with a password. Download it to open it in another app.'));
  } else if (x === 'pdf') b.innerHTML = `<iframe title="${esc(e.name)}" src="${esc(url)}"></iframe>`; // shows in the browser's own PDF viewer (tried in Chrome only)
  else if ((k === 'video' || k === 'music') && INLINE.has(x)) {
    b.innerHTML = k === 'video' ? `<video controls autoplay src="${esc(url)}"></video>` : `<audio controls autoplay src="${esc(url)}"></audio>`;
    // mkv, mov and some codecs play only in some browsers; say so instead of showing a dead player
    b.firstChild.addEventListener('error', () => none('This browser cannot play this file. Download it and open it in a player such as VLC.'));
  } else {
    const pre = document.createElement('pre'); pre.textContent = 'Loading…'; b.append(pre);
    fetch(url + '&text=1', {headers: {Range: 'bytes=0-262143'}}).then(r => r.ok ? r.text() : Promise.reject(new Error(r.statusText))).then(t => {
      if (t.includes('\0')) return void (pre.textContent = 'This looks like a binary file; there is no preview.');
      pre.innerHTML = html(t, lang(e.name) ? tokens(t, lang(e.name)) : null) + (e.size > 262144 ? '\n\n… (showing the first 256 KiB)' : '');
    }).catch(err => { pre.textContent = 'No preview: ' + err.message; });
  }
  document.body.append(d);
  const close = () => { d.close(); d.remove(); $('#f-list').focus(); };
  $('.acts', d).onclick = ev => { const a = ev.target.closest('button')?.dataset.a; if (a) close(); if (a === 'dl') download([e]); if (a === 'tab') window.open(url, '_blank', 'noopener'); if (a === 'edit') edit(e, reload); };
  d.addEventListener('cancel', ev => { ev.preventDefault(); close(); });
  d.addEventListener('click', ev => { if (ev.target === d) close(); });
  d.addEventListener('keydown', ev => {
    if (ev.key === ' ') { ev.preventDefault(); close(); }
    if (ev.key === 'ArrowDown' || ev.key === 'ArrowRight' || ev.key === 'ArrowUp' || ev.key === 'ArrowLeft') { // flip to the next file, like Finder
      ev.preventDefault(); const step = ev.key === 'ArrowDown' || ev.key === 'ArrowRight' ? 1 : -1;
      let j = cur + step; while (items[j]?.dir) j += step;
      if (items[j]) { close(); pick(j); quickLook(items[j]); }
    }
  });
  d.showModal();
}

// ---------- menus ----------
const newItems = () => [
  {label: 'Folder…', icon: 'folder', key: 'Ctrl+Shift+N', run: () => create(true)},
  {label: 'Text file…', icon: 'file', run: () => create(false)},
  '-', {label: 'Upload files…', icon: 'upload', run: pickUpload},
];
function itemMenu(e) {
  const s = picked(), one = s.length === 1 ? s[0] : null;
  const select = touch && (selecting ? {label: 'Stop selecting', icon: 'x', run: () => { sel.clear(); cur = -1; paint(); }} : {label: 'Select', icon: 'check', run: () => { selecting = true; }});
  if (mode === 'trash') return menu([
    select, {label: 'Restore', icon: 'restore', run: () => restore(s)}, '-',
    {label: 'Delete for good', icon: 'x', key: 'Del', danger: true, run: () => destroy(s)},
  ], e);
  menu([
    select, one && (one.dir ? {label: 'Open', icon: 'folder', key: 'Enter', run: () => open(one)} : editable(one) ? {label: 'Edit', icon: 'edit', key: 'Enter', run: () => open(one)} : {label: 'Open in new tab', icon: 'external', key: 'Enter', run: () => open(one)}),
    one && !one.dir && !one.link && !editable(one) && !media(one) && {label: 'Edit as text', icon: 'edit', run: () => edit(one, reload)},
    one && !one.dir && {label: 'Quick look', icon: 'eye', key: 'Space', run: () => quickLook(one)},
    query && one && {label: 'Open containing folder', icon: 'folder', run: () => go(one.parent).then(() => { const i = items.findIndex(x => x.name === one.name); if (i >= 0) pick(i); })},
    one?.dir && {label: 'Open terminal here', icon: 'term', key: 'F4', run: () => emit('open-term', one.p)},
    '-',
    {label: s.length === 1 && !one.dir ? 'Download' : 'Download as zip', icon: 'download', run: () => download(s)},
    one && kind(one) === 'image' && {label: 'Use as wallpaper', icon: 'wall', run: () => { set('wallImg', one.p); set('wall', 'image'); toast('Wallpaper set', 'ok', 1500); }},
    '-',
    {label: 'Cut', icon: 'cut', key: 'Ctrl+X', run: () => toClip('move', s)},
    {label: 'Copy', icon: 'copy', key: 'Ctrl+C', run: () => toClip('copy', s)},
    one?.dir && clip && {label: 'Paste into folder', icon: 'paste', run: () => paste(one.p)},
    one && {label: 'Copy path', icon: 'link', run: () => copyPath(one)},
    one && {label: 'Rename…', icon: 'edit', key: 'F2', run: rename},
    '-',
    {label: 'Move to Trash', icon: 'trash', key: 'Del', run: () => trash(s)},
    {label: 'Delete for good…', icon: 'x', key: 'Shift+Del', danger: true, run: () => destroy(s)},
    '-',
    {label: 'Properties', icon: 'info', key: 'Alt+Enter', run: () => props(s)},
  ], e);
}
function bgMenu(e) {
  sel.clear(); cur = -1; paint();
  if (mode === 'trash') return menu([{label: 'Empty Trash…', icon: 'trash', danger: true, disabled: !items.length, run: emptyTrash}, {label: 'Reload', icon: 'refresh', key: 'F5', run: reload}], e);
  const sortBy = ([k, t]) => ({label: t, checked: st().k === k, run: () => { st().k = k; localStorage.setItem('hsm.files', JSON.stringify(sortSt)); sortItems(); render(); }});
  menu([
    {header: 'Create'}, ...newItems(), '-',
    {label: 'Paste', icon: 'paste', key: 'Ctrl+V', disabled: !clip, run: () => paste()},
    {label: 'Select all', icon: 'check', key: 'Ctrl+A', disabled: !items.length, run: () => { sel = new Set(items.keys()); selecting = touch; paint(); }},
    '-',
    {label: 'Show hidden files', checked: S.filesHidden, run: () => set('filesHidden', !S.filesHidden)},
    {label: 'Icons view', checked: S.filesView === 'grid', run: () => set('filesView', S.filesView === 'grid' ? 'list' : 'grid')},
    {header: 'Sort by'}, ...COLS.map(sortBy), {label: 'Descending', checked: st().desc, run: () => { st().desc = !st().desc; localStorage.setItem('hsm.files', JSON.stringify(sortSt)); sortItems(); render(); }},
    '-',
    {label: 'Open terminal here', icon: 'term', key: 'F4', run: () => emit('open-term', cwd)},
    {label: 'Copy path', icon: 'link', run: () => copyPath({p: cwd})},
    {label: 'Download folder as zip', icon: 'download', run: () => download([{p: cwd, dir: true}])},
    {label: 'Reload', icon: 'refresh', key: 'F5', run: reload},
    {label: 'Properties', icon: 'info', run: () => props([])},
  ], e);
}

// ---------- drag and drop, upload ----------
const HSM = 'application/x-hsm-paths';
function dnd(list) {
  let over = null;
  const target = t => { const i = idx(t); return i >= 0 && items[i].dir && mode === 'dir' ? items[i].p : null; };
  const mark = n => { over?.classList.remove('drop'); over = n; n?.classList.add('drop'); };
  list.addEventListener('dragstart', e => {
    const i = idx(e.target); if (i < 0 || mode !== 'dir') return e.preventDefault();
    if (!sel.has(i)) pick(i);
    const ps = picked().map(x => x.p);
    e.dataTransfer.setData(HSM, JSON.stringify(ps)); e.dataTransfer.setData('text/plain', ps.join('\n'));
    e.dataTransfer.effectAllowed = 'copyMove';
  });
  const overFn = (e, dest, node) => {
    const internal = e.dataTransfer.types.includes(HSM), files = e.dataTransfer.types.includes('Files');
    if ((!internal && !files) || dest == null || mode !== 'dir') return false;
    e.preventDefault(); e.dataTransfer.dropEffect = files || e.ctrlKey ? 'copy' : 'move'; mark(node); return true;
  };
  const dropFn = async (e, dest) => {
    mark(null); list.classList.remove('dragover');
    if (dest == null || mode !== 'dir') return;
    e.preventDefault();
    const raw = e.dataTransfer.getData(HSM);
    if (raw) { const ps = JSON.parse(raw).filter(p => p !== dest && parent(p) !== dest); if (ps.length) await run(e.ctrlKey ? 'copy' : 'move', {paths: ps, to: dest}); }
    else if (e.dataTransfer.files.length) upload([...e.dataTransfer.files], dest);
  };
  list.addEventListener('dragover', e => { const t = target(e.target); overFn(e, t ?? cwd, t ? e.target.closest('[data-i]') : null) && !t && list.classList.add('dragover'); if (t) list.classList.remove('dragover'); });
  list.addEventListener('dragleave', e => { if (!list.contains(e.relatedTarget)) { mark(null); list.classList.remove('dragover'); } });
  list.addEventListener('drop', e => dropFn(e, target(e.target) ?? cwd));
  list.addEventListener('dragend', () => mark(null));
  for (const id of ['#f-places', '#f-crumbs']) {
    const box = $(id);
    const dest = t => t.closest('.pl[data-p], #f-crumbs button')?.dataset.p ?? null;
    box.addEventListener('dragover', e => { const d = dest(e.target); overFn(e, d, d != null ? e.target.closest('.pl, button') : null); });
    box.addEventListener('dragleave', e => { if (!box.contains(e.relatedTarget)) mark(null); });
    box.addEventListener('drop', e => dropFn(e, dest(e.target)));
  }
}
function pickUpload() {
  const inp = document.createElement('input'); inp.type = 'file'; inp.multiple = true;
  inp.onchange = () => upload([...inp.files], cwd); inp.click();
}
// shortcut: files go one at a time and folders dropped from the desktop are skipped; add a parallel queue and directory walk if uploads feel slow.
async function upload(list, dir) {
  if (!list.length) return;
  const total = list.reduce((a, f) => a + f.size, 0); let done = 0, ok = 0;
  const t = toast('', 'info', 0);
  t.el.classList.add('up');
  t.el.innerHTML = `<div class="row2"><b>Uploading</b><span class="faint" data-n></span></div><div class="meter"><i style="width:0"></i></div><span class="faint ell" data-f></span>`;
  const bar = $('.meter i', t.el), nEl = $('[data-n]', t.el), fEl = $('[data-f]', t.el);
  for (const [n, f] of list.entries()) {
    nEl.textContent = `${n + 1} of ${list.length}`; fEl.textContent = f.name;
    try {
      await new Promise((res, rej) => {
        const x = new XMLHttpRequest();
        x.open('PUT', `/api/files/upload?dir=${encodeURIComponent(dir)}&name=${encodeURIComponent(f.name)}`);
        x.setRequestHeader('Content-Type', 'application/octet-stream');
        x.upload.onprogress = e => { bar.style.width = (total ? (done + e.loaded) / total * 100 : 100) + '%'; };
        x.onload = () => x.status < 300 ? res() : rej(new Error(`${f.name}: ${(() => { try { return JSON.parse(x.responseText).error; } catch { return x.statusText; } })()}`));
        x.onerror = () => rej(new Error(f.name + ': network error'));
        x.send(f);
      });
      ok++;
    } catch (e) { if (e.status === 401) emit('unauth'); fail(e); }
    done += f.size;
  }
  t.close();
  if (ok) toast(`Uploaded ${ok} file${ok === 1 ? '' : 's'}`, 'ok');
  if (dir === cwd && mode === 'dir') reload(); loadPlaces();
}

// ---------- keyboard ----------
export function keys(e) {
  if (e.target.closest?.('input, textarea, dialog, .menu, .more')) return;
  const k = e.key, c = e.ctrlKey || e.metaKey, n = items.length;
  const cols = S.filesView === 'grid' && mode === 'dir' ? Math.max(1, Math.round($('#f-list .grid')?.clientWidth / ($('#f-list .gi')?.offsetWidth + 6)) || 1) : 1;
  const H = {
    ArrowDown: () => pick(cur + cols, e), ArrowUp: () => pick(cur < 0 ? 0 : cur - cols, e),
    ArrowRight: () => cols > 1 && !e.altKey ? pick(cur + 1, e) : e.altKey && goFwd(), ArrowLeft: () => cols > 1 && !e.altKey ? pick(cur - 1, e) : e.altKey && goBack(),
    Home: () => pick(0, e), End: () => pick(n - 1, e), PageDown: () => pick(cur + 10 * cols, e), PageUp: () => pick(cur - 10 * cols, e),
    Enter: () => e.altKey ? props() : picked().length === 1 ? open(picked()[0]) : null,
    Backspace: () => mode === 'dir' && cwd !== '.' && go(parent(cwd)),
    Delete: () => mode === 'trash' || e.shiftKey ? destroy() : trash(),
    F2: rename, F5: reload, F4: () => emit('open-term', cwd), F11: () => set('filesPane', !S.filesPane),
    ' ': () => quickLook(),
    Escape: () => { if (query) { $('#f-q').value = ''; search(''); } else { sel.clear(); paint(); } },
  };
  if (e.altKey && k === 'ArrowUp') { e.preventDefault(); return mode === 'dir' ? go(parent(cwd)) : go(cwd); }
  if (c) {
    const C = {a: () => { sel = new Set(items.keys()); paint(); }, c: () => toClip('copy'), x: () => toClip('move'), v: () => paste(),
      l: editPath, f: () => $('#f-q').focus(), h: () => set('filesHidden', !S.filesHidden), N: () => create(true)};
    const f = C[e.shiftKey && k.toLowerCase() === 'n' ? 'N' : k.toLowerCase()];
    if (f && !(k.toLowerCase() === 'n' && !e.shiftKey)) { e.preventDefault(); f(); }
    return;
  }
  if (H[k]) { e.preventDefault(); H[k](); return; }
  if (k.length === 1 && !e.altKey && n) { // typeahead: jump to the first name starting with what was typed
    const now = Date.now(); typed = now - typedAt > 800 ? k : typed + k; typedAt = now;
    const t = typed.toLowerCase(), i = items.findIndex(x => x.name.toLowerCase().startsWith(t));
    if (i >= 0) pick(i);
  }
}
