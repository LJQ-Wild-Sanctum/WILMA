'use strict';
let modalBack=null;
function sectionIcon(kind){return `<span class="sectionicon section-${esc(kind)}" aria-hidden="true"></span>`}
function modal(title,body,back=null){
 $('#modal').classList.remove('editorOpen');
 const origin=libraryToolBack();
 modalBack=back||origin;
 $('#modalContent').innerHTML=`<div class="modalhead"><h2 id="modalTitle" tabindex="-1">${esc(title)}</h2><div class="modalnav">${modalBack?`<button id="returnModal" class="backbutton">← ${esc(modalBack.label)}</button>`:''}<button id="closeModal" aria-label="${back?esc(back.label):'Close'}">×</button></div></div>${body}`;
 $('#modal').setAttribute('aria-labelledby','modalTitle');
 const close=()=>modalBack?modalBack.run():$('#modal').close();
 $('#closeModal').onclick=back?close:()=>$('#modal').close();$('#returnModal')?.addEventListener('click',close);
 $('#modal').oncancel=e=>{if(modalBack){e.preventDefault();close()}};
 if(!$('#modal').open)$('#modal').showModal();
 $('#modal').scrollTop=0;
 $('#modalTitle').focus({preventScroll:true});
 queueMicrotask(()=>Tutorial.refreshModal());
}
function folderRenameAllowed(f,kind=page){
 return kind==='collections'?f.startsWith('Collections/'):kind==='scenes'?(/^MySaves\/(Showroom|NewWildLifeMap|OldWildLifeMap|FisherVillage)\/.+/.test(f)):kind==='media'&&!!f;
}
function renameFolder(from){
 if(!folderRenameAllowed(from)){toast('Game root folders are protected.',true);return}
 const kind=page;
 modal('Rename folder',`<p class="path">${esc(from)}</p><p class="spaced">The folder, its subfolders, saves and thumbnails stay together. You can undo the rename in Recovery.</p><div class="fields spaced"><label>New folder name<input id="renameFolderName" value="${esc(from.split('/').pop())}" autocomplete="off"></label></div><div class="formactions"><button id="cancelFolderRename">Cancel</button><button id="previewFolderRename" class="primary">Review folder rename</button></div>`);
 $('#cancelFolderRename').onclick=()=>$('#modal').close();
 $('#renameFolderName').focus();$('#renameFolderName').select();
 $('#previewFolderRename').onclick=()=>startAnalysis('folderrenamepreview',[],r=>reviewPlan(r.plan,r.title),true,{kind,folder:from,name:$('#renameFolderName').value});
}
function remapFolderView(change){
 remapRememberedFolderViews(change);
 const kind=change.kind;
 if(change.to.startsWith('.wlstudio-recovery/')){if(page===kind&&(folder===change.from||folder.startsWith(change.from+'/')))folder=change.from.slice(0,change.from.lastIndexOf('/'));folderTabs[kind]=(folderTabs[kind]||[]).filter(f=>f!==change.from&&!f.startsWith(change.from+'/'));inspectionCache.clear();return}
 const rename=f=>f===change.from||f.startsWith(change.from+'/')?change.to+f.slice(change.from.length):f;
 if(page===kind)folder=rename(folder);folderTabs[kind]=(folderTabs[kind]||[]).map(rename);
 openFolders=new Set([...openFolders].map(k=>k.startsWith(kind+':')?kind+':'+rename(k.slice(kind.length+1)):k));
 inspectionCache.clear();
}
async function moveToFolder(ids,target,choices={},versionName=''){
 if(movePreviewBusy)return;movePreviewBusy=true;
 try{return await attempt(async()=>{
  if(!ids.length)return;if(ids.length>500)throw Error('Move up to 500 items at a time.');
  if(ids.every(id=>byId(id)?.folder===target)){toast('These files are already in that folder.');return}
  return await startAnalysis(versionName?'sceneversionmove':'movepreview',ids,handleMoveResult,true,{folder:target,choices,...(versionName?{name:versionName}:{})});
 })}finally{movePreviewBusy=false}
}
function handleMoveResult(r){
 if(r.plan.status==='conflicts'){moveConflictDialog(r);return}
 if(r.plan.status==='noop'){
  modal('No files to move',`<div class="notice">All ${r.plan.skipped} selected items were skipped or are already in the destination. They stay in their current folders.</div><div class="formactions"><button id="closeNoMove">Close</button></div>`);
  $('#closeNoMove').onclick=()=>$('#modal').close();return;
 }
 reviewPlan(r.plan,r.title);
}
function previewThumb(x,css=''){return `<span class="${css} sensitive">${x&&hasPreview(x)?`<img src="${previewURL(x)}" loading="lazy" alt="Preview of ${esc(x.name)}">`:`<span class="previewMissing">${x?sectionIcon(x.kind):''}<small>No preview</small></span>`}</span>`}
function moveConflictDialog(r){
 const conflicts=r.plan.conflicts,choices={...(r.choices||{})},kind=byId(r.ids[0])?.kind;
 modal('Resolve matching filenames',`<p>${conflicts.length} selected item${conflicts.length===1?' has':'s have'} a name already used in ${esc(r.folder||'Media root')}.</p><div class="notice spaced">Keep both gives the incoming file an available name such as “Name (2)”. Skip leaves it in its current folder. Saves and paired thumbnails use the same choice.</div><div class="inlinebuttons"><button id="keepAllConflicts">Keep both for all</button><button id="skipAllConflicts">Skip all conflicts</button></div><div class="moveConflicts spaced">${conflicts.map(c=>{
  const source=byId(c.id),existing=(moduleIndex.get(kind)||[]).find(x=>x.path.toLowerCase()===c.destination.toLowerCase());
  return `<section class="moveConflict"><div class="conflictPreviews"><div><small>Incoming</small>${previewThumb(source,'conflictThumb')}</div><div><small>In destination</small>${previewThumb(existing,'conflictThumb')}</div></div><div class="conflictName"><b>${esc(c.name)}</b><p class="path">From: ${esc(c.source)}</p><p class="path">To: ${esc(c.destination)}</p>${!existing?'<small>A paired thumbnail or another selected file already uses this name.</small>':''}</div><label class="fields">What to do<select data-conflict-choice="${esc(c.id)}"><option value="keepboth">Keep both - give incoming file a new name</option><option value="skip">Skip - leave incoming file where it is</option></select></label></section>`;
 }).join('')}</div><div class="formactions"><button id="cancelMoveConflicts">Cancel move</button><button id="resolveMoveConflicts" class="primary">Continue to review</button></div>`);
 for(const c of conflicts)choices[c.id]='keepboth';
 $$('[data-conflict-choice]').forEach(s=>s.onchange=()=>choices[s.dataset.conflictChoice]=s.value);
 const all=choice=>{$$('[data-conflict-choice]').forEach(s=>{s.value=choice;choices[s.dataset.conflictChoice]=choice})};
 $('#keepAllConflicts').onclick=()=>all('keepboth');$('#skipAllConflicts').onclick=()=>all('skip');
 $('#cancelMoveConflicts').onclick=()=>$('#modal').close();
 $('#resolveMoveConflicts').onclick=()=>moveToFolder(r.ids,r.folder,choices,r.versionName||'');
}
function reviewPlan(p,title,back=null){
 const permanent=p.permanent,change=p.folderMove,personalMedia=p.deletion?.kind==='media';
 modal(permanent?'Review permanent deletion':change?(p.action==='foldertrash'?'Move folder to Recovery':p.action==='foldermove'?'Review folder move':'Review folder rename'):'Review file changes',`<div class="notice ${permanent?'red':''}">${permanent?'These files will be removed permanently. This cannot be undone.':change?'This affects the whole folder, including subfolders and hidden files. Review both paths. Undo is available in Recovery.':'Check the destination paths. You can undo this change in Recovery.'}</div><h3 class="spaced">${esc(title)} · ${p.steps.length} files · ${bytes(p.steps.reduce((n,s)=>n+s.size,0))}</h3>${change?'<div class="notice spaced"><b>'+esc(change.from)+' → '+esc(change.to)+'</b></div>':''}<pre>${esc(p.steps.map(s=>permanent?s.source+' · '+bytes(s.size):s.source+'\n→ '+s.dest+'\n'+bytes(s.size)).join('\n\n')||'Empty folder - all subfolders are kept.')}</pre>${p.skipped?'<div class="notice spaced">'+p.skipped+' selected item'+(p.skipped===1?' was':'s were')+' skipped or already in the destination and will stay in the current folder.</div>':''}${permanent?'<label class="fields">Type DELETE to confirm<input id="deleteConfirm" autocomplete="off" placeholder="DELETE"></label>':''}<label class="checklabel"><input id="gameClosed" type="checkbox"> ${personalMedia?'I reviewed these files and understand permanent deletion.':'Wild Life is closed. I reviewed these '+(change?'folder changes':'files')+'.'}</label><div class="formactions"><button id="cancelPlan">${back?'Back to duplicates':'Cancel'}</button><button id="applyPlan" class="${permanent?'danger':'primary'}" disabled>${permanent?'Delete permanently':'Apply changes'}</button></div>`,back);
 $('#cancelPlan').onclick=()=>back?back.run():$('#modal').close();
 const validate=()=>$('#applyPlan').disabled=!$('#gameClosed').checked||(permanent&&$('#deleteConfirm').value!=='DELETE');
 $('#gameClosed').onchange=validate;$('#deleteConfirm')?.addEventListener('input',validate);
 $('#applyPlan').onclick=()=>attempt(async()=>{
  if(p.deletion){await runOrganisationJob('deleteapply',{id:p.id});return}
  const b=$('#applyPlan'),label=b.textContent;b.disabled=true;b.textContent='Applying changes...';$('#cancelPlan').disabled=true;
  try{await api('commit',{id:p.id});selected.clear();cutFiles=[];if(change)remapFolderView(change);await load();render();$('#modal').close();toast(permanent?'Files permanently deleted.':'Done. You can undo this in Recovery.',false,'success')}
  finally{if(b.isConnected){b.disabled=false;b.textContent=label;$('#cancelPlan').disabled=false}}
 });
}
function duplicateReport(r){
 const kind=r.module,canClean=kind!=='assets',groups=r.groups.slice(0,120),extras=new Set(),keeps=new Map(groups.map((g,i)=>[i,kind+':'+g.paths[0]]));
 let scroll=0;
 const draw=()=>{
  modal(canClean?'Choose duplicate copies to remove':'Duplicate assets: review paths',`${r.warnings?.length?`<div class="notice red">Incomplete check. ${r.warnings.length} files could not be verified.<details><summary>Show paths</summary><pre>${esc(r.warnings.join('\n'))}</pre></details></div>`:''}<p>${r.groups.length.toLocaleString()} groups · ${bytes(r.potentialBytes)} repeated ${['collections','scenes','poses'].includes(kind)?'JSON ':'file '}bytes.</p><div class="notice spaced">${canClean?'Compare the previews, choose a copy to keep, then select extras to remove. Only selected extras go to recovery, together with their paired game thumbnails. Identical JSON can have different thumbnails.':'These asset files have identical bytes, but saves may depend on each exact path. Inspect where each is used before deciding what to keep.'}</div><p class="smallnote spaced">Exact copies are confirmed from full-file hashes. Space is freed only after recovery copies are permanently cleared.</p>${canClean?'<div class="inlinebuttons spaced"><button id="selectAllDuplicateExtras">Select extras in all shown groups</button><button id="preferFavouriteDuplicates">Prefer favourites as keepers</button></div>':''}<div class="duplicateGroups">${groups.map((g,i)=>`<section class="duplicateGroup"><div class="panelheading"><b>${g.paths.length} identical files · ${bytes(g.size)} each</b>${canClean?`<button data-choose-extras="${i}">Select extras, keep chosen copy</button>`:''}</div>${g.paths.map(p=>{
   const id=kind+':'+p,x=byId(id);
   return `<div class="duplicateRow"><button class="duplicateThumb" data-duplicate-detail="${esc(id)}" aria-label="Preview ${esc(x?.name||p)}">${previewThumb(x,'duplicateImage')}</button><button class="duplicatePath" data-duplicate-detail="${esc(id)}" title="${esc(p)}"><b>${esc(x?.name||p.split('/').pop())}</b><small>${esc(p)}</small></button>${canClean?`<div class="duplicateChoices"><label><input type="radio" name="keep-${i}" data-keep-group="${i}" value="${esc(id)}" ${keeps.get(i)===id?'checked':''}> Keep</label><label><input type="checkbox" data-extra="${esc(id)}" ${extras.has(id)?'checked':''}> Remove extra</label></div>`:`<button data-dup-used="${esc(id)}">Where used?</button>`}</div>`;
  }).join('')}</section>`).join('')||(r.warnings?.length?'':'<div class="notice green spaced">No identical files found.</div>')}</div>${r.groups.length>120?'<p class="smallnote">Showing the first 120 groups. The saved report contains every group.</p>':''}<div class="formactions"><button id="reportFolder">Open saved report</button>${canClean?`<button id="cleanupDuplicates" class="danger" ${extras.size?'':'disabled'}>Remove ${extras.size} extras to recovery</button>`:''}</div>`);
  $('#selectAllDuplicateExtras')?.addEventListener('click',()=>{$$('[data-choose-extras]').forEach(b=>b.click())});$('#preferFavouriteDuplicates')?.addEventListener('click',()=>{groups.forEach((g,i)=>{const favourite=g.paths.map(p=>byId(kind+':'+p)).find(x=>x?.meta.favorite);if(favourite){keeps.set(i,favourite.id);extras.delete(favourite.id)}});draw()});
  const sync=()=>{if(!canClean)return;$$('[data-extra]').forEach(c=>c.checked=extras.has(c.dataset.extra));$('#cleanupDuplicates').textContent='Remove '+extras.size+' extras to recovery';$('#cleanupDuplicates').disabled=!extras.size};
  $('#reportFolder').onclick=()=>attempt(()=>api('reveal',{id:'reports'}));
  $$('[data-extra]').forEach(c=>c.onchange=()=>{const keep=c.closest('.duplicateGroup').querySelector('input[type=radio]:checked')?.value;if(c.checked&&c.dataset.extra===keep){c.checked=false;toast('Choose another copy to keep before removing this one.');return}c.checked?extras.add(c.dataset.extra):extras.delete(c.dataset.extra);sync()});
  $$('[data-keep-group]').forEach(c=>c.onchange=()=>{keeps.set(+c.dataset.keepGroup,c.value);extras.delete(c.value);sync()});
  $$('[data-choose-extras]').forEach(b=>b.onclick=()=>{const i=+b.dataset.chooseExtras,keep=keeps.get(i);for(const p of groups[i].paths){const id=kind+':'+p;if(id!==keep)extras.add(id);else extras.delete(id)}sync()});
  const back={label:'Back to duplicates',run:draw};
  $$('[data-duplicate-detail]').forEach(b=>b.onclick=()=>{scroll=$('.duplicateGroups').scrollTop;detail(b.dataset.duplicateDetail,back)});
  $$('[data-dup-used]').forEach(b=>b.onclick=()=>{scroll=$('.duplicateGroups').scrollTop;showUsedBy(b.dataset.dupUsed,back)});
  $('#cleanupDuplicates')?.addEventListener('click',()=>attempt(async()=>{if(extras.size>500)throw Error('Clean up up to 500 extras per batch.');scroll=$('.duplicateGroups').scrollTop;const hashes=Object.fromEntries(r.groups.flatMap(g=>g.paths.map(p=>[kind+':'+p,g.hash])).filter(([id])=>extras.has(id)));const choices=Object.fromEntries(groups.flatMap((g,i)=>g.paths.map(p=>[kind+':'+p,keeps.get(i)])).filter(([id])=>extras.has(id)));const plan=await api('duplicatecleanup',{ids:[...extras],names:hashes,choices});reviewPlan(plan,'Remove duplicate extras to recovery',back)}));
  $('.duplicateGroups').scrollTop=scroll;sync();
 };draw();
}

function folderTools(from){
 if(!folderRenameAllowed(from)){toast('Game root folders are protected.',true);return}
 const kind=page;
 modal('Folder tools',`<p class="path">${esc(from)}</p><p class="spaced">Move or delete this whole folder, including subfolders, saved content, previews and empty folders. These changes can be restored from Recovery.</p><div class="formactions"><button id="toolFolderRename">Rename</button><button id="toolFolderMove" class="primary">Move folder</button><button id="toolFolderDelete" class="danger">Delete to recovery</button></div>`);
 $('#toolFolderRename').onclick=()=>renameFolder(from);
 $('#toolFolderMove').onclick=()=>{const folders=(state.scan.folders[kind]||[]).filter(f=>f!==from&&!f.startsWith(from+'/')&&(kind!=='scenes'||f.split('/')[1]===from.split('/')[1]));modal('Move whole folder',`<p class="path">${esc(from)}</p><p class="spaced">Choose the parent folder. The name and contents stay together. An occupied destination is blocked; folders are never silently merged.</p><label class="fields spaced">Destination parent<select id="folderMoveParent">${folders.map(f=>`<option value="${esc(f)}">${esc(f||'Media root')}</option>`).join('')}</select></label><div class="formactions"><button id="reviewFolderMove" class="primary">Review folder move</button></div>`);$('#reviewFolderMove').onclick=()=>startAnalysis('foldermovepreview',[],r=>reviewPlan(r.plan,r.title),true,{kind,folder:from,path:$('#folderMoveParent').value})};
 $('#toolFolderDelete').onclick=()=>{modal('Delete whole folder to recovery',`<div class="notice red">This removes the entire folder from your library, including everything inside it. A recovery copy is kept on the same drive, outside the game’s content sections, so large folders do not need to be copied across drives. You can restore it or delete it forever from Recovery.</div><p class="path spaced">${esc(from)}</p><div class="formactions"><button id="reviewFolderDelete" class="danger">Review folder deletion</button></div>`);$('#reviewFolderDelete').onclick=()=>startAnalysis('folderdeletepreview',[],r=>reviewPlan(r.plan,r.title),true,{kind,folder:from})};
}
