// Text editor: a dialog over the Files tab. The file is read as strict UTF-8 and saved whole through PUT /api/files/save,
// which refuses the save if the file changed on disk after it was loaded. File text only reaches the page through
// textarea.value, textContent or esc().
import {$, api, icon, bytes, ask, fail, toast, fileURL, clamp} from './core.js';
import {lang, tokens, html} from './syntax.js';

export const MAX = 4 << 20; // the server's maxEdit
const pref = Object.assign({wrap: false, size: 13}, JSON.parse(localStorage.getItem('hsm.editor') || '{}'));
const keep = () => localStorage.setItem('hsm.editor', JSON.stringify(pref));
const enc = encodeURIComponent;

export async function edit(e, saved) {
  if (e.size > MAX) return toast(`“${e.name}” is ${bytes(e.size)}; the editor opens files up to 4 MiB`, 'error');
  let mtime, buf;
  try {
    mtime = (await api('/api/files/stat?path=' + enc(e.p))).mtime; // stat before reading: a change in between makes the save refuse, never overwrite
    const r = await fetch(fileURL(e.p, true) + '&text=1');
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || r.statusText);
    buf = await r.arrayBuffer();
  } catch (err) { return fail(err); }
  let text, ro = '';
  try { text = new TextDecoder('utf-8', {fatal: true, ignoreBOM: true}).decode(buf); } catch { text = new TextDecoder().decode(buf); ro = 'Not UTF-8 text, so it opened read-only: saving would change bytes.'; }
  if (text.includes('\0')) return toast(`“${e.name}” looks like a binary file, not text`, 'error');
  const crlf = /\r\n/.test(text); // a textarea turns CRLF into LF, so CRLF files get it back on save
  let base = text.replace(/\r\n/g, '\n'), hits = [], hi = -1, hlTimer = 0, closing = false;
  const ind = /^\t/m.test(base) ? '\t' : ' '.repeat(clamp((base.match(/^( +)\S/m)?.[1].length) || 4, 2, 8));

  const d = document.createElement('dialog');
  d.className = 'ed';
  d.innerHTML = `<header class="ed-h">${icon('file')}<b class="ed-n"></b><span class="badge ed-dot" title="The text differs from the saved file" hidden>Unsaved</span><span class="faint ed-p"></span>
      <span class="ed-tools">
        <button class="btn ghost icon" data-a="find" title="Find and replace (Ctrl+F, Ctrl+H)">${icon('search')}</button>
        <button class="btn ghost icon" data-a="line" title="Go to line (Ctrl+G)">${icon('list')}</button>
        <button class="btn ghost icon" data-a="wrap" title="Wrap long lines (Alt+Z)">${icon('wrap')}</button>
        <button class="btn ghost icon" data-a="smaller" title="Smaller text (Ctrl+-)">${icon('zoomout')}</button>
        <button class="btn ghost icon" data-a="bigger" title="Larger text (Ctrl+=)">${icon('zoomin')}</button>
        <button class="btn primary" data-a="save" title="Save (Ctrl+S)">${icon('save')}Save</button>
        <button class="btn ghost icon" data-a="x" title="Close (Esc)">${icon('x')}</button>
      </span></header>
    <div class="ed-find" hidden>
      <input class="input" data-f="q" placeholder="Find" spellcheck="false"><span class="ed-cnt faint"></span>
      <button class="btn ghost icon" data-a="prev" title="Previous (Shift+Enter)">${icon('up')}</button><button class="btn ghost icon" data-a="next" title="Next (Enter)">${icon('down')}</button>
      <button class="btn ghost" data-a="case" title="Match case" aria-pressed="false">Aa</button>
      <input class="input" data-f="r" placeholder="Replace with" spellcheck="false">
      <button class="btn" data-a="rep">Replace</button><button class="btn" data-a="all">Replace all</button>
      <button class="btn ghost icon" data-a="nofind" title="Close (Esc)">${icon('x')}</button>
    </div>
    <div class="ed-b"><pre class="ed-g" aria-hidden="true"></pre><div class="ed-w"><pre class="ed-hl" aria-hidden="true"></pre><textarea spellcheck="false" autocapitalize="off" autocomplete="off" wrap="off"></textarea></div></div>
    <footer class="ed-s"><span class="ed-pos"></span><span class="ed-len"></span><span>UTF-8 · ${crlf ? 'CRLF' : 'LF'} · indent ${ind === '\t' ? 'tab' : ind.length + ' spaces'}</span><span class="ed-ro"></span></footer>`;
  const ta = $('textarea', d), g = $('.ed-g', d), hl = $('.ed-hl', d), fb = $('.ed-find', d), fq = $('[data-f=q]', fb), fr = $('[data-f=r]', fb);
  $('.ed-n', d).textContent = e.name;
  $('.ed-p', d).textContent = e.p.includes('/') ? '~/' + e.p.slice(0, e.p.lastIndexOf('/')) : '~';
  $('.ed-ro', d).textContent = ro;
  ta.value = base; ta.readOnly = !!ro; $('[data-a=save]', d).disabled = !!ro;
  ta.setAttribute('aria-label', 'Contents of ' + e.name);

  // ---------- view ----------
  let lines = 0;
  const fam = lang(e.name);
  const dirty = () => ta.value !== base;
  const look = () => {
    d.classList.toggle('wrap', pref.wrap); ta.wrap = pref.wrap ? 'soft' : 'off';
    $('[data-a=wrap]', d).classList.toggle('on', pref.wrap);
    d.style.setProperty('--ed-fs', pref.size + 'px');
    fit();
  };
  const fit = () => { hl.style.width = ta.clientWidth + 'px'; hl.style.height = ta.clientHeight + 'px'; sync(); }; // the highlight layer must wrap exactly like the textarea, scrollbar excluded
  const sync = () => { g.scrollTop = hl.scrollTop = ta.scrollTop; hl.scrollLeft = ta.scrollLeft; };
  const gutter = () => {
    const n = ta.value.split('\n').length; // shortcut: the gutter hides while wrapping, as wrapped rows would need measuring; add a mirror if people want both
    if (n !== lines) { lines = n; g.textContent = Array.from({length: n}, (_, i) => i + 1).join('\n') + '\n '; }
  };
  const caret = () => {
    const v = ta.value, p = ta.selectionStart, ln = v.slice(0, p).split('\n');
    const sel = Math.abs(ta.selectionEnd - ta.selectionStart);
    $('.ed-pos', d).textContent = `Ln ${ln.length}, Col ${ln.at(-1).length + 1}${sel ? ` · ${sel} selected` : ''}`;
  };
  // paint redraws the layer behind the textarea: syntax colors (the textarea text is then transparent) and find marks.
  const paint = () => {
    const v = ta.value, toks = fam ? tokens(v, fam) : null, q = fq.value.length;
    d.classList.toggle('syn', !!toks);
    const marks = fb.hidden ? [] : hits.map((i, k) => [i, i + q, k === hi ? 'cur' : '']);
    hl.innerHTML = toks || marks.length ? html(v, toks, marks) + '\n ' : '';
  };
  const changed = () => {
    $('.ed-dot', d).hidden = !dirty();
    $('.ed-len', d).textContent = `${ta.value.split('\n').length.toLocaleString()} lines`;
    gutter(); caret();
    if (!fb.hidden) { hits = []; clearTimeout(hlTimer); hlTimer = setTimeout(() => find(0, false), 150); } // old marks would sit on moved text
    paint();
  };

  // ---------- find and replace ----------
  const matchCase = () => $('[data-a=case]', fb).getAttribute('aria-pressed') === 'true';
  // find recomputes every match, highlights them, and (when move is set) selects the next one after the caret in direction dir.
  function find(dir = 1, move = true) {
    const q = fq.value, v = ta.value;
    hits = [];
    if (q) {
      const hay = matchCase() ? v : v.toLowerCase(), nd = matchCase() ? q : q.toLowerCase();
      for (let i = hay.indexOf(nd); i >= 0 && hits.length < 10000; i = hay.indexOf(nd, i + nd.length)) hits.push(i);
    }
    if (!hits.length) hi = -1;
    else if (move) {
      const from = dir > 0 ? ta.selectionEnd : ta.selectionStart;
      hi = dir > 0 ? hits.findIndex(i => i >= from) : hits.findLastIndex(i => i + q.length <= from);
      if (hi < 0) hi = dir > 0 ? 0 : hits.length - 1; // wrap around
      if (dir === 0) hi = Math.max(0, hits.findIndex(i => i >= ta.selectionStart));
    } else hi = Math.min(Math.max(hi, 0), hits.length - 1);
    paint();
    $('.ed-cnt', fb).textContent = q ? hits.length ? `${hi + 1} of ${hits.length}${hits.length === 10000 ? '+' : ''}` : 'No matches' : '';
    fq.classList.toggle('bad', !!q && !hits.length);
    if (move && hi >= 0) {
      ta.setSelectionRange(hits[hi], hits[hi] + q.length); caret();
      const m = $('mark.cur', hl); // the layer wraps like the textarea, so its mark sits where the match is drawn
      if (m) { ta.scrollTop = m.offsetTop - ta.clientHeight / 3; if (!pref.wrap) ta.scrollLeft = Math.max(0, m.offsetLeft - ta.clientWidth / 2); sync(); }
    }
  }
  const openFind = rep => {
    fb.hidden = false; fit();
    const s = ta.value.slice(ta.selectionStart, ta.selectionEnd);
    if (s && !s.includes('\n')) fq.value = s;
    (rep && fq.value ? fr : fq).focus(); (rep && fq.value ? fr : fq).select();
    find(0);
  };
  const closeFind = () => { fb.hidden = true; hits = []; paint(); fit(); ta.focus(); };

  // put replaces start..end with str as one undoable edit: execCommand keeps the textarea's undo history, setRangeText does not.
  const put = (s, end, str) => {
    ta.focus(); ta.setSelectionRange(s, end);
    if (!document.execCommand(str ? 'insertText' : 'delete', false, str)) { ta.setRangeText(str, s, end, 'end'); changed(); }
  };
  const replace = () => {
    if (ro || hi < 0) return;
    const q = fq.value, i = hits[hi];
    if (ta.selectionStart !== i || ta.selectionEnd !== i + q.length) return find(0);
    put(i, i + q.length, fr.value); fr.focus(); find(1);
  };
  const replaceAll = () => {
    if (ro || !hits.length) return;
    const q = fq.value, n = hits.length;
    let out = '', at = 0;
    for (const i of hits) { out += ta.value.slice(at, i) + fr.value; at = i + q.length; }
    put(0, ta.value.length, out + ta.value.slice(at)); fq.focus(); find(0, false);
    toast(`Replaced ${n} match${n === 1 ? '' : 'es'}`, 'ok', 1500);
  };

  // ---------- editing keys ----------
  const lineStart = p => ta.value.lastIndexOf('\n', p - 1) + 1;
  function indent(out) {
    const v = ta.value, s = lineStart(ta.selectionStart);
    let end = ta.selectionEnd; if (end > ta.selectionStart && v[end - 1] === '\n') end--; // a selection ending at a line start leaves that line alone
    const e2 = v.indexOf('\n', end); const stop = e2 < 0 ? v.length : e2;
    const block = v.slice(s, stop).split('\n');
    const next = block.map(l => out ? l.replace(new RegExp('^(\\t| {1,' + Math.max(ind.length, 1) + '})'), '') : ind + l).join('\n');
    put(s, stop, next);
    ta.setSelectionRange(s, s + next.length);
  }
  async function goLine() {
    const n = await ask({title: 'Go to line', text: `1 to ${ta.value.split('\n').length}`, value: '', ok: 'Go'});
    ta.focus();
    if (!n || isNaN(+n)) return;
    const ls = ta.value.split('\n'), k = clamp(Math.floor(+n), 1, ls.length) - 1;
    const p = ls.slice(0, k).reduce((a, l) => a + l.length + 1, 0);
    ta.setSelectionRange(p, p); caret();
    ta.scrollTop = k * pref.size * 1.5 - ta.clientHeight / 3; sync(); // exact when not wrapping; close enough when wrapping
  }
  ta.addEventListener('keydown', ev => {
    if (ro) return;
    if (ev.key === 'Tab' && !ev.ctrlKey && !ev.altKey) {
      ev.preventDefault();
      if (ev.shiftKey || ta.value.slice(ta.selectionStart, ta.selectionEnd).includes('\n')) indent(ev.shiftKey);
      else put(ta.selectionStart, ta.selectionEnd, ind);
    } else if (ev.key === 'Enter' && !ev.ctrlKey && !ev.altKey && !ev.shiftKey && !ev.isComposing) { // keep the indent of the line above
      ev.preventDefault();
      const lead = ta.value.slice(lineStart(ta.selectionStart)).match(/^[\t ]*/)[0];
      put(ta.selectionStart, ta.selectionEnd, '\n' + lead.slice(0, ta.selectionStart - lineStart(ta.selectionStart)));
    }
  });

  // ---------- save and close ----------
  async function save(force = false) {
    if (ro) return;
    const now = ta.value;
    try {
      const r = await fetch(`/api/files/save?path=${enc(e.p)}&mtime=${force ? 0 : mtime}`,
        {method: 'PUT', headers: {'Content-Type': 'application/octet-stream'}, body: crlf ? now.replace(/\n/g, '\r\n') : now});
      const j = await r.json().catch(() => ({}));
      if (r.status === 409 && j.changed) {
        if (await ask({title: `“${e.name}” changed on disk`, text: 'It was changed after you opened it here. Overwrite it with your version? To keep both, cancel and copy your text somewhere first.', ok: 'Overwrite', danger: true})) return save(true);
        return ta.focus();
      }
      if (!r.ok) throw Object.assign(new Error(j.error || r.statusText), {status: r.status});
      mtime = j.mtime; base = now; changed();
      toast(`Saved “${e.name}”`, 'ok', 1500);
      saved?.();
    } catch (err) { fail(err); }
    ta.focus();
  }
  const unload = ev => { if (dirty()) ev.preventDefault(); };
  async function close() {
    if (dirty() && !await ask({title: `Discard changes to “${e.name}”?`, text: 'Your edits since the last save will be lost.', ok: 'Discard', danger: true})) return ta.focus();
    removeEventListener('beforeunload', unload); ro_.disconnect();
    closing = true; d.close(); d.remove(); $('#f-list')?.focus();
  }

  d.addEventListener('click', ev => {
    const a = ev.target.closest('button')?.dataset.a;
    if (!a) return;
    ({find: () => fb.hidden ? openFind(false) : closeFind(), nofind: closeFind, line: goLine, save: () => save(), x: close,
      wrap: () => { pref.wrap = !pref.wrap; keep(); look(); if (!fb.hidden) find(0, false); },
      smaller: () => { pref.size = clamp(pref.size - 1, 9, 24); keep(); look(); }, bigger: () => { pref.size = clamp(pref.size + 1, 9, 24); keep(); look(); },
      prev: () => find(-1), next: () => find(1), rep: replace, all: replaceAll,
      case: () => { const b = $('[data-a=case]', fb); b.setAttribute('aria-pressed', String(!matchCase())); b.classList.toggle('on', matchCase()); find(0); }})[a]?.();
  });
  // Esc is handled on keydown: Chrome stops honouring preventDefault on repeated dialog cancels and would close the editor with unsaved text.
  const esc_ = () => fb.hidden ? close() : closeFind();
  d.addEventListener('cancel', ev => { ev.preventDefault(); esc_(); });
  d.addEventListener('close', () => { if (!closing) d.showModal(); }); // the browser closed it anyway: put it back, the text is still in it
  d.addEventListener('keydown', ev => {
    if (ev.key === 'Escape') { ev.preventDefault(); ev.stopPropagation(); return esc_(); }
    const k = ev.key.toLowerCase(), mod = ev.ctrlKey || ev.metaKey;
    const act = mod && !ev.altKey && {s: () => save(), f: () => openFind(false), h: () => openFind(true), g: goLine,
      '=': () => $('[data-a=bigger]', d).click(), '+': () => $('[data-a=bigger]', d).click(), '-': () => $('[data-a=smaller]', d).click()}[k]
      || ev.altKey && !mod && k === 'z' && (() => $('[data-a=wrap]', d).click());
    if (act) { ev.preventDefault(); ev.stopPropagation(); act(); }
  });
  fq.addEventListener('input', () => find(0));
  fq.addEventListener('keydown', ev => { if (ev.key === 'Enter') { ev.preventDefault(); find(ev.shiftKey ? -1 : 1); } });
  fr.addEventListener('keydown', ev => { if (ev.key === 'Enter') { ev.preventDefault(); ev.ctrlKey ? replaceAll() : replace(); } });
  ta.addEventListener('input', changed);
  ta.addEventListener('scroll', sync);
  for (const t of ['keyup', 'click', 'select']) ta.addEventListener(t, caret);
  const ro_ = new ResizeObserver(fit); ro_.observe(ta);
  addEventListener('beforeunload', unload);

  document.body.append(d);
  d.showModal();
  look(); changed();
  ta.setSelectionRange(0, 0); ta.focus(); ta.scrollTop = 0;
}
