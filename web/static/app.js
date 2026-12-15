'use strict';
// Processes tab. All text from /proc is user-controlled, so it only ever goes through esc() or textContent.
const COLS = [
  {k:'name',   t:'Name',      def:1, v:p=>p.name},
  {k:'user',   t:'User',      def:1, v:p=>p.user},
  {k:'pid',    t:'PID',       def:1, num:1, v:p=>p.pid},
  {k:'cpu',    t:'CPU %',     def:1, num:1, v:p=>p.cpu, f:p=>p.cpu.toFixed(1)},
  {k:'rss',    t:'Memory',    def:1, num:1, v:p=>p.rss, f:p=>bytes(p.rss)},
  {k:'shared', t:'Shared',    def:0, num:1, v:p=>p.shared, f:p=>bytes(p.shared)},
  {k:'readBps',t:'Disk read', def:1, num:1, v:p=>p.readBps, f:p=>rate(p.readBps)},
  {k:'writeBps',t:'Disk write',def:1,num:1, v:p=>p.writeBps,f:p=>rate(p.writeBps)},
  {k:'state',  t:'Status',    def:1, v:p=>p.state, f:p=>STATES[p.state]||p.state, cls:p=>'st-'+p.state},
  {k:'threads',t:'Threads',   def:1, num:1, v:p=>p.threads},
  {k:'nice',   t:'Nice',      def:1, num:1, v:p=>p.nice},
  {k:'start',  t:'Started',   def:0, num:1, v:p=>p.start, f:p=>new Date(p.start*1000).toLocaleString()},
  {k:'ppid',   t:'PPID',      def:0, num:1, v:p=>p.ppid},
  {k:'cmd',    t:'Command',   def:0, v:p=>p.cmd||'', f:p=>p.cmd||'(hidden)'},
];
const STATES = {R:'Running',S:'Sleeping',D:'Disk wait',T:'Stopped',t:'Traced',Z:'Zombie',I:'Idle',X:'Dead'};
const ACTIONS = [['TERM','Terminate'],['KILL','Kill'],['STOP','Stop'],['CONT','Continue'],['HUP','Hang Up'],['INT','Interrupt']];

const $ = id => document.getElementById(id);
const esc = s => String(s).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
function bytes(n){ if(n<1024) return n+' B'; const u=['KiB','MiB','GiB','TiB']; let i=-1; do{n/=1024;i++}while(n>=1024&&i<3); return n.toFixed(n<10?1:0)+' '+u[i]; }
function rate(n){ return n<0 ? '–' : n<1 ? '0' : bytes(n)+'/s'; }

const saved = JSON.parse(localStorage.getItem('hsm.proc')||'{}');
const S = Object.assign({q:'', scope:'own', tree:false, sort:'cpu', desc:true, cols:COLS.filter(c=>c.def).map(c=>c.k)}, saved);
const save = () => localStorage.setItem('hsm.proc', JSON.stringify({scope:S.scope,tree:S.tree,sort:S.sort,desc:S.desc,cols:S.cols}));
let data = null, selected = null, paused = false, armed = null, msg = '';

async function poll(){
  if(!paused && !document.hidden && location.hash.slice(1)==='proc'){
    try{ const r = await fetch('/api/processes'); data = await r.json(); render(); }
    catch(e){ msg = 'Server unreachable'; renderDetails(); }
  }
  setTimeout(poll, 2000);
}

function visible(){
  const q = S.q.toLowerCase();
  return data.procs.filter(p => (S.scope==='all' || p.own) &&
    (!q || p.name.toLowerCase().includes(q) || p.user.toLowerCase().includes(q) || String(p.pid)===q || (p.cmd||'').toLowerCase().includes(q)));
}

function sorted(list){
  const c = COLS.find(c=>c.k===S.sort) || COLS[0];
  return list.sort((a,b)=>{ const x=c.v(a), y=c.v(b); const r = typeof x==='string' ? x.localeCompare(y) : x-y; return (S.desc?-r:r) || a.pid-b.pid; });
}

// Tree: children sit under their parent; a process whose parent is not in the list becomes a root.
function treeRows(list){
  const ids = new Set(list.map(p=>p.pid)), kids = new Map(), roots = [];
  for(const p of list){ if(ids.has(p.ppid) && p.ppid!==p.pid){ (kids.get(p.ppid)||kids.set(p.ppid,[]).get(p.ppid)).push(p); } else roots.push(p); }
  const out = [], walk = (p,d)=>{ out.push({p,d}); for(const k of sorted(kids.get(p.pid)||[])) walk(k,d+1); };
  for(const r of sorted(roots)) walk(r,0);
  return out;
}

function render(){
  const s = data.summary;
  $('chips').innerHTML =
    chip('CPU', s.cpu.toFixed(1)+' %', s.cpu) +
    chip('Memory', bytes(s.memUsed)+' / '+bytes(s.memTotal), s.memTotal ? s.memUsed/s.memTotal*100 : 0) +
    chip('Load average', s.load.map(x=>x.toFixed(2)).join('  '), Math.min(100, s.load[0]/s.cores*100)) +
    chip('Processes', s.procs+' · '+s.cores+' cores', null);
  const cols = COLS.filter(c=>S.cols.includes(c.k));
  $('tbl').tHead.innerHTML = '<tr>'+cols.map(c=>`<th data-k="${c.k}" class="${c.num?'num':''}">${esc(c.t)}${S.sort===c.k?(S.desc?' ▼':' ▲'):''}</th>`).join('')+'</tr>';
  const list = visible();
  const rows = S.tree ? treeRows(list) : sorted(list).map(p=>({p,d:0}));
  $('count').textContent = list.length+' shown';
  $('tbl').tBodies[0].innerHTML = rows.map(({p,d})=>
    `<tr class="row ${p.own?'':'foreign'} ${p.pid===selected?'sel':''}" data-pid="${p.pid}">`+
    cols.map((c,i)=>`<td class="${c.num?'num':''} ${c.cls?c.cls(p):''}">${i===0&&S.tree?`<span class="tw" style="padding-left:${d*14}px">${d?'└ ':''}</span>`:''}${esc(c.f?c.f(p):c.v(p))}</td>`).join('')+'</tr>').join('');
  renderDetails();
}
const chip = (t,v,pct) => `<div class="chip"><b>${esc(t)}</b><span>${esc(v)}</span>${pct==null?'':`<div class="bar2"><i style="width:${Math.max(0,Math.min(100,pct))}%"></i></div>`}</div>`;

function procOf(pid){ return data && data.procs.find(p=>p.pid===pid); }

function renderDetails(){
  const d = $('details'), p = procOf(selected);
  if(!p){ d.innerHTML = `<span class="hint">Select a process to stop it, change its priority or see its command.</span><span class="err">${esc(msg)}</span>`; return; }
  const can = p.own;
  d.innerHTML = `<div class="who"><b>${esc(p.name)}</b> <span class="hint">pid ${p.pid} · ${esc(p.user)}${p.cmd?' · '+esc(p.cmd):''}</span></div>`+
    ACTIONS.map(([sig,label])=>`<button data-sig="${sig}" class="${sig==='KILL'?'danger':''} ${armed===sig?'arm':''}" ${can?'':'disabled'}>${armed===sig?'Sure?':label}</button>`).join('')+
    `<input type="number" id="nice" min="-20" max="19" value="${p.nice}" ${can?'':'disabled'}><button id="setnice" ${can?'':'disabled'}>Set nice</button>`+
    `<span class="err">${esc(msg)}</span>`;
}

async function act(pid, kind, body){
  try{
    const r = await fetch(`/api/processes/${pid}/${kind}`, {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(body)});
    const j = await r.json(); msg = r.ok ? '' : (j.error||'failed');
    if(r.ok) guess(pid, kind, body);
  }catch(e){ msg = 'Server unreachable'; }
  armed = null; render(); // the server snapshot is up to 2 s old, so show the expected result now; the next poll confirms it
}

function guess(pid, kind, body){
  const p = procOf(pid); if(!p) return;
  if(kind==='nice') p.nice = body.nice;
  else if(body.signal==='STOP') p.state = 'T';
  else if(body.signal==='CONT') p.state = 'S';
}

function doSignal(pid, sig){
  if(sig==='KILL' && armed!=='KILL'){ armed='KILL'; renderDetails(); setTimeout(()=>{ if(armed==='KILL'){armed=null; renderDetails();} },3000); return; }
  act(pid,'signal',{signal:sig});
}

// events
$('tbl').tHead.addEventListener('click', e=>{ const k=e.target.closest('th')?.dataset.k; if(!k) return; S.desc = S.sort===k ? !S.desc : COLS.find(c=>c.k===k).num===1; S.sort=k; save(); render(); });
$('tbl').tBodies[0].addEventListener('click', e=>{ const tr=e.target.closest('tr'); if(tr){ selected=+tr.dataset.pid; armed=null; msg=''; render(); } });
$('tbl').tBodies[0].addEventListener('contextmenu', e=>{
  const tr=e.target.closest('tr'); if(!tr) return; e.preventDefault();
  selected=+tr.dataset.pid; armed=null; render();
  const own = procOf(selected)?.own, m=$('rowmenu');
  m.innerHTML = ACTIONS.map(([s,l])=>`<div data-sig="${s}" class="${own?'':'off'}">${esc(l)}</div>`).join('');
  m.style.left=Math.min(e.clientX,innerWidth-200)+'px'; m.style.top=Math.min(e.clientY,innerHeight-230)+'px'; m.hidden=false;
});
$('rowmenu').addEventListener('click', e=>{ const s=e.target.dataset.sig; $('rowmenu').hidden=true; if(s) doSignal(selected,s); });
document.addEventListener('click', e=>{ if(!e.target.closest('#rowmenu')) $('rowmenu').hidden=true; if(!e.target.closest('.menuwrap')) $('colmenu').hidden=true; });
$('details').addEventListener('click', e=>{
  const b=e.target.closest('button'); if(!b||selected==null) return;
  if(b.dataset.sig) doSignal(selected,b.dataset.sig);
  if(b.id==='setnice') act(selected,'nice',{nice:+$('nice').value});
});
$('q').addEventListener('input', e=>{ S.q=e.target.value; if(data) render(); });
$('scope').addEventListener('change', e=>{ S.scope=e.target.value; save(); render(); });
$('tree').addEventListener('change', e=>{ S.tree=e.target.checked; save(); render(); });
$('pause').addEventListener('click', e=>{ paused=!paused; e.target.textContent = paused?'Resume':'Pause'; });
$('colbtn').addEventListener('click', ()=>{ $('colmenu').hidden=!$('colmenu').hidden; });
$('colmenu').innerHTML = COLS.map(c=>`<label><input type="checkbox" data-k="${c.k}"> ${esc(c.t)}</label>`).join('');
$('colmenu').addEventListener('change', e=>{
  const k=e.target.dataset.k; S.cols = COLS.map(c=>c.k).filter(x=> x===k ? e.target.checked : S.cols.includes(x)); save(); render();
});
for(const cb of $('colmenu').querySelectorAll('input')) cb.checked = S.cols.includes(cb.dataset.k);
$('scope').value=S.scope; $('tree').checked=S.tree;

// tabs: only Processes exists so far
function route(){
  const h = location.hash.slice(1) || 'proc';
  for(const a of document.querySelectorAll('#tabs a')) a.classList.toggle('on', a.getAttribute('href')==='#'+h);
  $('proc').hidden = h!=='proc'; $('soon').hidden = h==='proc';
}
addEventListener('hashchange', route); route(); poll();
