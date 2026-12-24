'use strict';
// An activity is a display adapter. Each specialised restore still performs
// its own authoritative preflight against the current files and roots.
const Activity = (() => {
 let view='all', term='', current=0, serial=0;
 const name=p=>p.restoredDeletion?'Recovered files':p.renamed?'Rename files':p.mediaImport?'Media '+p.mediaImport.mode:p.mediaEdit?'Export edited media':p.organized?'Organise library':p.permanent?'Permanent deletion':({move:'Move files',duplicate:'Make a copy',install:'Install content',foldertrash:'Remove folder',foldermove:'Move folder',folderrename:'Rename folder',trash:'Remove files',import:'Restore backup ZIP'})[p.action]||p.action;
 const isTrash=p=>['trash','foldertrash'].includes(p.action)&&!p.permanent;
 const paths=p=>[...(p.steps||[]).map(s=>s.source+'  →  '+s.dest),...(p.zipSurvivors||[]).map(path=>'Recovery copy · '+path),...(p.zipKept||[]).map(s=>'Kept · '+s.dest),...(p.install?.undoRoot?['Undo copies · '+p.install.undoRoot]:[])];
 function entry(p){
  const trash=isTrash(p),steps=p.steps||[],root=p.install?.root||p.mediaImport?.root||p.folderMove?.root||(p.action==='import'?steps[0]?.destRoot:steps[0]?.sourceRoot)||'';
  const actions=[];
  if(p.deletion&&p.status==='recovery required')actions.push(['Restore remaining',()=>runOrganisationJob('deleterestore',{id:p.id})]);
  if(p.status==='complete'&&!p.permanent) actions.push([trash?'Review restore':'Review undo',()=>review(p)]);
  if(p.action==='foldertrash'&&['complete','purging','purge incomplete'].includes(p.status))actions.push(['Show folder',()=>api('reveal',{id:'folder-recovery:'+p.id})]);
  if(trash&&['complete','purging','purge incomplete','originals restored'].includes(p.status))actions.push(['Review permanent removal',()=>purgeRecovery([p.id]),true]);
  return {title:name(p),status:p.status,root,when:p.at,group:trash?'deleted':p.install||p.action==='import'?'install':'files',
   size:steps.reduce((n,s)=>n+s.size,0),count:steps.length,actions,details:()=>paths(p),
   warning:p.error||(p.permanent?'Permanent deletion has no Undo.':''),
   keywords:()=>[...p.items||[],...paths(p)].join(' ')};
 }
 function restore(x){
  const status=({ready:'Kept for undo',incomplete:'Recovery needed',paused:'Cleanup paused',restored:'Already restored'})[x.State]||x.State;
  const actions=[['Manage copies',manageBackups]];
  if(!x.Warning&&x.State==='ready')actions.unshift(['Review undo',()=>x.Kind==='merge'?wsHistory(x.ID):wsRestore(x.ID)]);
  return {title:x.Kind==='merge'?'Consolidate folders':'Resize textures',status,root:x.Folder,when:x.Date,group:'optimise',size:x.Bytes,count:x.Files,actions,details:()=>x.Detail||[],warning:x.Warning};
 }
 function zip(x){
  return {title:'Backup ZIP',root:x.path,status:x.error?'Check archive':'Saved',when:x.modified,size:x.size,count:x.files,group:'backup',
   warning:x.error,details:()=>x.contents||[],actions:[['Open backups',()=>navigate('backup')]]};
 }
 function review(p){
  if(p.mediaImport)return reviewMediaImportUndo(p.id);
  if(p.install)return reviewInstallUndo(p.id);
  if(p.action==='import')return reviewZipUndo(p.id);
  const copy=p.action==='duplicate'&&!p.mediaEdit;
  const explanation=copy?'Remove these duplicate files only after verifying that all originals still match.':p.mediaEdit?'Return this export to recovery storage.':'Return the listed files to their original locations. A changed file or occupied destination stops the restore.';
  modal(isTrash(p)?'Restore removed files':'Undo '+name(p).toLowerCase(),`<p>${esc(explanation)}</p><h3>${paths(p).length} recorded paths</h3><pre class="actPaths">${esc(paths(p).join('\n'))}</pre><label class="checklabel"><input type="checkbox" id="restoreCheck"> Wild Life is closed. I checked the paths.</label><div class="formactions"><button id="restoreNow" class="primary" disabled>Confirm restore</button></div>`);
  $('#restoreCheck').onchange=e=>$('#restoreNow').disabled=!e.target.checked;
  $('#restoreNow').onclick=()=>attempt(async()=>{const btn=$('#restoreNow');btn.disabled=true;try{
    await api('undo',{id:p.id});if(p.folderMove)remapFolderView({...p.folderMove,from:p.folderMove.to,to:p.folderMove.from});
    $('#modal').close();await load();render();toast('Change restored.',false,'success');
   }finally{if(btn.isConnected)btn.disabled=false}});
 }
 async function show(){
  const mine=++serial;
  $('#content').innerHTML='<p class="panel" role="status">Reading your local history…</p>';
  const all=await Promise.allSettled([api('history'),state.library&&!state.scan.running&&!state.startupRecovery?.length?wsRequest('backups'):Promise.resolve([]),api('backups')]);
  if(page!=='recovery'||mine!==serial)return;
  const warnings=all.flatMap((v,i)=>v.status==='rejected'?[['File history','Optimise','Backup ZIPs'][i]+' · '+v.reason.message]:[]);
  if(state.library&&(state.scan.running||state.startupRecovery?.length))warnings.push('Optimisation history is paused until the scan or recovery is finished.');
  const rows=all.flatMap((v,i)=>v.status==='fulfilled'?(v.value||[]).map([entry,restore,zip][i]):[]).sort((a,b)=>new Date(b.when)-new Date(a.when));
  const pending=state.startupRecovery?.length||0;
  const tabs={all:'All',deleted:'Deleted files',install:'Installs & restores',optimise:'Optimise',files:'Other changes',backup:'Backup ZIPs'};
  const held=rows.filter(x=>x.group==='deleted'&&x.status==='complete').reduce((n,x)=>n+x.size,0);
  $('#content').innerHTML=`<section class="panel actTop"><div><h2>Activity & undo</h2><p>Review changes before undoing them. A backup on a separate drive gives you another way back.</p></div><div class="inlinebuttons"><button id="recoveryToBackup">Backup ZIPs</button><button id="actRefresh">Refresh</button></div></section>
   ${pending?`<div class="notice red"><button id="actPending">Review ${pending} interrupted or unreadable records</button> Editing is paused. Preserve the affected folders.</div>`:''}
   ${warnings.map(x=>'<div class="notice">'+esc(x)+'</div>').join('')}
   <div class="actToolbar" id="recoveryDeleted"><div class="actFilters">${Object.entries(tabs).map(([k,v])=>`<button data-activity="${k}" aria-pressed="${view===k}">${v} <small>${rows.filter(x=>k==='all'||x.group===k).length}</small></button>`).join('')}</div>
    <input id="actFind" type="search" aria-label="Search activity and file paths" placeholder="Find a file or change" value="${esc(term)}"></div>
   <div class="actSummary"><span id="actTotal" role="status"></span><span>${bytes(held)} recorded in recoverable deletions</span></div>
   <section id="recoveryChanges" class="actList"></section><div id="actPager" class="inlinebuttons"></div>`;
  if(pending)$('#actPending').onclick=startupRecoveryDialog;
  $('#actRefresh').onclick=()=>attempt(show);
  $('#recoveryToBackup').onclick=()=>navigate('backup');
  function paint(){
   if(mine!==serial||page!=='recovery'||!$('#recoveryChanges'))return;
   const q=term.trim().toLowerCase();
   const filtered=rows.filter(x=>(view==='all'||x.group===view)&&(!q||[x.title,x.status,x.root,x.keywords?.()||x.details().join(' ')].join(' ').toLowerCase().includes(q)));
   current=Math.max(0,Math.min(current,Math.ceil(filtered.length/30)-1));
   const part=filtered.slice(current*30,current*30+30);
   $('#actTotal').textContent=filtered.length?((current*30+1)+'–'+(current*30+part.length)+' of '+filtered.length):'No matching records';
   $('#recoveryChanges').innerHTML=part.map((x,i)=>`<article class="actItem">
    <div><small>${esc(new Date(x.when).toLocaleString())} · ${x.count||0} ${x.count===1?'file':'files'} · ${bytes(x.size)}</small>
    <h3>${esc(x.title)} <span class="pill">${esc(x.status)}</span></h3><div class="actRoot" title="${esc(x.root)}">${esc(x.root)}</div>
    ${x.warning?`<p class="notice">${esc(x.warning)}</p>`:''}
    <details data-act-more="${i}"><summary>Files & locations</summary><pre class="actPaths"></pre></details></div>
    <div class="actBtns">${x.actions.map(([label,fn,danger],j)=>`<button data-act-run="${i},${j}" class="${danger?'danger':''}" ${pending&&x.group!=='backup'?'disabled':''}>${esc(label)}</button>`).join('')}</div></article>`).join('')||
    '<div class="panel"><h3>'+ (rows.length?'Try a different search or filter.':'Your history will appear here.')+'</h3><p>Installations, file moves and optimisation backups are recorded locally. Preview any available Undo here.</p></div>';
   $$('[data-act-more]').forEach(d=>d.ontoggle=()=>{if(d.open)d.querySelector('pre').textContent=part[+d.dataset.actMore].details().join('\n')||'No file changes recorded.'});
   $$('[data-act-run]').forEach(b=>b.onclick=()=>attempt(async()=>{const [i,j]=b.dataset.actRun.split(',');b.disabled=true;try{await part[i].actions[j][1]()}finally{if(b.isConnected)b.disabled=false}}));
   $('#actPager').innerHTML=filtered.length>30?`<button id="actBack" ${current?'':'disabled'}>Previous</button><button id="actNext" ${(current+1)*30<filtered.length?'':'disabled'}>Next</button>`:'';
   if($('#actNext')){$('#actNext').onclick=()=>{current++;paint()};$('#actBack').onclick=()=>{current--;paint()}}
  }
  $$('[data-activity]').forEach(b=>b.onclick=()=>{view=b.dataset.activity;current=0;$$('[data-activity]').forEach(a=>a.setAttribute('aria-pressed',String(a===b)));paint()});
  let timer;$('#actFind').oninput=e=>{term=e.target.value;current=0;clearTimeout(timer);timer=setTimeout(paint,130)};
  paint();Tutorial.refresh()
 }
 return {show}
})();
