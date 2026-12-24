'use strict';
const incomingFileCache=new Map();
let incomingAddRunning=false;
let intakeView='added', incomingBook=null, downloadsBook=null, incomingSelection=new Set(), downloadSelection=new Set();
let intakeType='all', intakeOffset=0, downloadsOffset=0, inboxLoading=false, inboxSerial=0, incomingLoadSerial=0, inboxNext=null, importDraft=null;
const inboxJobKinds=['inboxadd','mediaimportpreview','mediaimport','mediaimportundo'];
const incomingById=id=>incomingFileCache.get(id)||incomingBook?.items.find(f=>f.id===id)||downloadsBook?.items.find(f=>f.id===id);
const incomingSelected=()=>intakeView==='downloads'?downloadSelection:incomingSelection;
const inboxMedia=f=>f.kind==='image'||f.kind==='video';
const inboxTypeLabel=f=>f.kind==='package'?(/\.wlsave$/i.test(f.name)?'WL content file · unchecked':'ZIP archive · unchecked'):f.kind==='video'?'Video':'Image';
const inboxStatus=f=>f.kind==='package'&&f.available?'Ready to check':f.importedAt?'Added to Media':!f.available?'Source missing or changed':f.owned?'Uploaded copy · pending':'Ready to organise';
// Keep only the active page and off-page selections. Browsing through a
// large Downloads folder must not leave one cached record per visited file.
function forgetPage(book,keep){
 for(const f of book?.items||[])if(!keep?.has(f.id))incomingFileCache.delete(f.id);
}
async function loadIncomingAdded(){
 const serial=++incomingLoadSerial,r=await fetch('/api/inbox?view=added&limit=all');
 const b=await r.json();if(!r.ok)throw Error(b.error||'Could not read incoming files');
 if(serial!==incomingLoadSerial)return incomingBook||b;
 forgetPage(incomingBook);
 incomingBook=b;
 for(const f of b.items)incomingFileCache.set(f.id,f);
 incomingSelection=new Set([...incomingSelection].filter(id=>incomingFileCache.has(id)));
 return b;
}
function typeOptions(){return [['all','All files'],['package','WL content'],['media','Media']].map(([v,n])=>`<button data-intake-type="${v}" aria-pressed="${intakeType===v}" class="${intakeType===v?'active':''}">${n}</button>`).join('')}
function bindIntakeType(){
  $$('[data-intake-type]').forEach(b=>b.onclick=()=>{intakeType=b.dataset.intakeType;intakeOffset=downloadsOffset=0;if(intakeView==='added')drawPackageDashboard();else refreshDownloads()});
}
function incomingThumb(f){
  if(f.kind==='image'&&f.available)return `<img src="/api/inbox/thumb?id=${encodeURIComponent(f.id)}" alt="${esc(f.name)} preview" loading="lazy" data-incoming-image>`;
  return `<div class="packageMissing">${sectionIcon(f.kind==='package'?'packages':'media')}<small>${f.kind==='video'?'Video preview on request':f.kind==='package'?'Inspect before installation':'Preview unavailable'}</small></div>`;
}
function incomingCard(f){
 return `<article data-tone="${inboxMedia(f)?'artworks':'other'}" data-kind="${f.kind==='package'?'packages':'media'}" class="packageCard incomingCard ${incomingSelected().has(f.id)?'selected':''}">
  <label class="packageCardSelect"><input type="checkbox" data-select-incoming="${esc(f.id)}" aria-label="Select ${esc(f.name)}" ${incomingSelected().has(f.id)?'checked':''} ${f.available?'':'disabled'}></label>
  <button class="packageCardOpen" data-open-incoming="${esc(f.id)}">
   <div class="packageCardPreview sensitive">${incomingThumb(f)}</div>
   <div class="packageCardInfo"><b title="${esc(f.name)}">${esc(f.name)}</b><small>${esc(inboxTypeLabel(f))} · ${bytes(f.size)} · ${date(f.modified)}</small></div>
   <span class="packageBadge ${f.importedAt?'installed':''}">${esc(inboxStatus(f))}</span>${cIcon('chevron-right')}
  </button>
  ${f.kind==='video'&&f.available?`<button data-incoming-preview="${esc(f.id)}" class="quiet">Preview</button>`:''}
 </article>`
}
function previewIncomingVideo(b){
    const f=incomingById(b.dataset.incomingPreview);if(!f)return;
    if(!state.videoTools){modal('Video preview needs local video tools','<p>Enable the optional video tools to generate covers. You can still add this file to Media.</p><div class="formactions"><button id="inboxEnableTools">Enable video tools…</button></div>',{label:'Back to inbox',run:returnToInbox});$('#inboxEnableTools').onclick=videoToolsDialog;return}
    const box=b.closest('.packageCard').querySelector('.packageCardPreview'),img=new Image();img.alt=f.name+' preview';b.disabled=true;b.textContent='Loading…';
    img.onload=()=>{box.replaceChildren(img);b.textContent='Preview ready';b.disabled=false};img.onerror=()=>{b.textContent='Retry preview';b.disabled=false;packageMessage('Could not create this video preview. You can still import the file.',true)};img.src='/api/inbox/thumb?id='+encodeURIComponent(f.id)+'&video=1';
}
function returnToInbox(){if($('#modal').open)$('#modal').close();navigate('packages')}
function decorateAddedInbox(){Intake.listing()}
let downloadRequest=null;
async function refreshDownloads(){
  const serial=++inboxSerial;
  downloadRequest?.abort();
  const controller=downloadRequest=new AbortController();
  inboxLoading=true;
  if(intakeView==='downloads'&&page==='packages')drawDownloadsInbox();
  try{
    const params=new URLSearchParams({view:'downloads',type:intakeType,q:packageSearch,offset:String(downloadsOffset),limit:String(intakeSize())});
    const r=await fetch('/api/inbox?'+params,{signal:controller.signal});
    const b=await r.json();
    if(!r.ok)throw Error(b.error||'Could not read Downloads');
    if(serial!==inboxSerial)return;
    forgetPage(downloadsBook,downloadSelection);
    downloadsBook=b;
    if(b.matched<=downloadsOffset&&downloadsOffset>0){
     downloadsOffset=0;
     if(b.matched)return refreshDownloads();
    }
    for(const f of b.items)incomingFileCache.set(f.id,f);
  }catch(e){
   if(serial===inboxSerial&&e.name!=='AbortError'){downloadsBook=null;packageMessage(e.message,true)}
  }finally{
   if(serial===inboxSerial){
    inboxLoading=false;downloadRequest=null;
    if(page==='packages'&&intakeView==='downloads')drawDownloadsInbox();
   }
  }
}
function drawDownloadsInbox(){
  if(page!=='packages')return;
  const b=downloadsBook,configured=!!(b?.folder||incomingBook?.folder);
  const files=b?.items||[],matched=b?.matched||0;
  const size=intakeSize()==='all'?Math.max(1,matched):intakeSize(),paged=matched>size;
  Intake.switchTab('downloads');
  $('#pageActions').innerHTML='';
  const activeField=document.activeElement?.id==='inboxSearch',pos=activeField?document.activeElement.selectionStart:0;
  $('#content').innerHTML=`<section class="intakeDesk">
    <div id="packageNotice" class="notice spaced ${packageNotice?.error?'red':'green'}" role="${packageNotice?.error?'alert':'status'}" ${packageNotice?'':'hidden'}>${esc(packageNotice?.message)}</div><div id="packageTransfer" class="packageTransfer panel" ${packageTransfer?'':'hidden'}></div>
    ${configured?`<div class="intakeLine intakeHeadline"><h1>Downloads</h1><button id="changeInboxFolder">Change folder</button><button id="refreshInbox">${cIcon('refresh-cw')} Refresh</button></div>
    <p class="downloadIntro">Your files stay here. Select archives and choose <b>Check downloads</b> to copy them into <b>Add content</b> for review.</p>
    <p class="smallnote path">${esc(b?.folder||incomingBook?.folder)} ${b?.recursive?' · Includes subfolders':''}</p>`
    :`<section class="intakeLanding">${Mascot.image('thinking','intakePortrait')}<div><h1>Browse your downloads</h1><p><b>Add content</b> is for files you pick. <b>Downloads</b> shows a whole folder, including new files each time you open it.</p><p>Choose which archives to add to your queue. Nothing installs automatically.</p><div class="intakeLine"><button id="useWindowsDownloads" class="primary">Use Windows Downloads</button><button id="chooseDownloadsFolder">Choose a folder</button></div></div></section>`}
    ${b?.warning?`<div class="notice red spaced" role="alert">${esc(b.warning)} <button id="retryInbox">Retry</button></div>`:''}
    ${configured?`
    <div class="intakeLine intakeSearch"><input id="inboxSearch" type="search" value="${esc(packageSearch)}" placeholder="Search Downloads" aria-label="Search Downloads"><div class="intakeTypes" aria-label="File types">${typeOptions()}</div></div>
    ${intakePageSizeMarkup()}
    <div class="intakeLine intakeActions" id="downloadActions"></div>
    ${inboxLoading?'<p role="status" class="intakeReading">Reading downloads…</p>':Intake.gridMarkup('inboxGrid')}
    ${!inboxLoading&&paged?`<div class="intakeLine intakeFoot"><span>${downloadsOffset+1}–${downloadsOffset+files.length} of ${matched.toLocaleString()} files</span><button id="downloadsPrevious" ${downloadsOffset?'':'disabled'}>Previous</button><button id="downloadsNext" ${downloadsOffset+size<matched?'':'disabled'}>Next</button></div>`:''}`:''}</section>`;
  drawPackageTransfer();
  $('#changeInboxFolder')?.addEventListener('click',inboxFolderDialog);$('#chooseDownloadsFolder')?.addEventListener('click',inboxFolderDialog);
  $('#useWindowsDownloads')?.addEventListener('click',()=>packageAction(async()=>{await api('inboxdefault');forgetPage(downloadsBook);for(const id of downloadSelection)incomingFileCache.delete(id);downloadSelection.clear();downloadsOffset=0;downloadsBook=null;await loadIncomingAdded();await refreshDownloads()}));
  $('#refreshInbox')?.addEventListener('click',()=>{packageNotice=null;refreshDownloads()});$('#retryInbox')?.addEventListener('click',refreshDownloads);
  Tutorial.refresh();
  if(!configured)return;
  bindIntakeType();
  if(activeField){$('#inboxSearch').focus({preventScroll:true});$('#inboxSearch').setSelectionRange(pos,pos)}
  let searchTimer;$('#inboxSearch').oninput=e=>{
   const field=e.target;
   packageSearch=field.value;clearTimeout(searchTimer);
   searchTimer=setTimeout(()=>{if(page==='packages'&&intakeView==='downloads'&&packageSearch===field.value){downloadsOffset=0;refreshDownloads()}},300);
  };
  if(inboxLoading){bindIntakePageSize();return}
  function actions(){
   const selection=[...downloadSelection].map(incomingById).filter(Boolean);
   const media=selection.filter(inboxMedia),packages=selection.filter(f=>f.kind==='package');
   const unseen=selection.length-files.filter(f=>downloadSelection.has(f.id)).length;
   const count=selection.length?selection.length+' selected'+(unseen>0?' · '+unseen+' off page':''):paged?(downloadsOffset+1)+'–'+(downloadsOffset+files.length)+' of '+matched.toLocaleString():matched+' '+(matched===1?'file':'files');
   $('#downloadActions').innerHTML=`<span class="intakeCount" aria-live="polite">${count}</span>
    <button id="selectDownloadsPage" class="intakeText" ${files.length?'':'disabled'}>${paged?'Select page':'Select all'}</button>
    <button id="clearDownloadsSelection" class="intakeText" ${selection.length?'':'hidden'}>Clear</button>
    <button id="importDownloadsMedia" class="primary" ${media.length?'':'hidden'}>Add to Media · ${media.length}</button>
    <button id="collectDownloadsPackages" class="primary" ${packages.length?'':'hidden'}>Check downloads · ${packages.length}</button>`;
   $('#selectDownloadsPage').onclick=()=>{for(const f of files)if(f.available)downloadSelection.add(f.id);Intake.syncChecks('#inboxGrid');actions()};
   $('#clearDownloadsSelection').onclick=()=>{
    for(const id of downloadSelection)incomingFileCache.delete(id);
    downloadSelection.clear();
    for(const f of files)incomingFileCache.set(f.id,f);
    Intake.syncChecks('#inboxGrid');actions();
   };
   $('#importDownloadsMedia').onclick=()=>mediaImportDialog(media.map(f=>f.id));$('#collectDownloadsPackages').onclick=()=>collectInboxPackages(packages.map(f=>f.id));
  }
  actions();
  if(paged){
   const turn=n=>{downloadsOffset=n;refreshDownloads();$('.intakeDesk').scrollIntoView({block:'start'})};
   $('#downloadsPrevious').onclick=()=>turn(Math.max(0,downloadsOffset-size));$('#downloadsNext').onclick=()=>turn(downloadsOffset+size);
  }
  Intake.mountRows('#inboxGrid',files,incomingCard,'No matching downloads. Try a different filter or refresh the folder.',actions);
}
function inboxFolderDialog(){
  const b=downloadsBook||incomingBook;
  modal('Downloads inbox folder',`<p>Connect the folder you use for everyday downloads. WILMA reads this folder when you open Downloads. Files stay where they are.</p><div class="fields spaced"><label>Downloads folder<div class="fieldrow"><input id="downloadsFolder" value="${esc(b?.folder||'')}" placeholder="Choose an existing folder"><button id="browseDownloads">Browse…</button></div></label><label class="checklabel"><input id="downloadsRecursive" type="checkbox" ${b?.recursive?'checked':''}> Include subfolders</label></div><p class="smallnote spaced">Leave subfolders off for the quickest check. Game folders, Media libraries and Content storage stay separate.</p><div id="inboxFolderError" class="notice red spaced" role="alert" hidden></div><div class="formactions"><button id="defaultDownloads">Use Windows Downloads</button>${b?.folder?'<button id="disconnectDownloads">Disconnect inbox</button>':''}<button id="saveDownloads" class="primary">Use this folder</button></div>`,{label:'Back to inbox',run:returnToInbox});
  $('#browseDownloads').onclick=()=>attempt(async()=>{const r=await api('pick');if(r.path)$('#downloadsFolder').value=r.path});
  const save=async(action,path)=>{try{await api(action,{path,assets:$('#downloadsRecursive').checked});forgetPage(downloadsBook);for(const id of downloadSelection)incomingFileCache.delete(id);downloadSelection.clear();downloadsOffset=0;downloadsBook=null;packageSearch='';intakeType='all';packageNotice=null;await loadIncomingAdded();$('#modal').close();await refreshDownloads()}catch(e){$('#inboxFolderError').hidden=false;$('#inboxFolderError').textContent=e.message}};
  $('#saveDownloads').onclick=()=>save('inboxfolder',$('#downloadsFolder').value);$('#defaultDownloads').onclick=()=>save('inboxdefault');$('#disconnectDownloads')?.addEventListener('click',()=>save('inboxfolder',''));
}
function showIncomingFile(id){
  const f=incomingById(id);if(!f)return;
  modal(f.name,`<div class="incomingDetail sensitive">${f.available&&f.kind==='image'?`<img src="/api/inbox/file?id=${encodeURIComponent(id)}" alt="${esc(f.name)}">`:f.available&&f.kind==='video'?`<video controls preload="metadata" src="/api/inbox/file?id=${encodeURIComponent(id)}"></video>`:sectionIcon(f.kind==='package'?'packages':'media')}</div><p class="spaced"><b>${esc(inboxTypeLabel(f))}</b> · ${bytes(f.size)} · ${esc(inboxStatus(f))}</p><pre>${esc(f.path)}</pre>${f.importedAt?`<div class="notice green spaced">Previously added to Media:<br>${esc(f.importedRoot+'/'+f.importedPath)}</div>`:''}${f.owned?'<div class="notice spaced">This is a temporary uploaded copy. Moving it into Media clears that copy; your original in Explorer stays where it is.</div>':''}${f.kind==='package'?'<p class="spaced">WILMA checks the archive for Wild Life content before installation.</p>':''}<div class="formactions"><button id="revealIncoming" ${f.available?'':'disabled'}>Show in Explorer</button><button id="actIncoming" class="primary" ${f.available?'':'disabled'}>${f.kind==='package'?'Inspect import':'Add to Media…'}</button></div>`,{label:'Back to inbox',run:returnToInbox});
  $('#revealIncoming').onclick=()=>attempt(()=>api('inboxreveal',{id}));$('#actIncoming').onclick=()=>f.kind==='package'?collectInboxPackages([id],'inspect'):mediaImportDialog([id]);
}
function forgetIncomingDialog(ids){
  const uploaded=ids.some(id=>incomingById(id)?.owned&&incomingById(id)?.available);
  modal('Remove incoming records',`<p>Remove ${ids.length} media records from Add content. Files in Explorer and imported Media files keep their locations.</p>${uploaded?'<label class="checklabel spaced"><input id="deleteUploadedCopies" type="checkbox"> Also delete WILMA’s temporary uploaded copies. My Explorer originals stay in place.</label>':''}<div class="formactions"><button id="forgetIncoming" class="primary" ${uploaded?'disabled':''}>Remove records</button></div>`,{label:'Back to inbox',run:returnToInbox});
  $('#deleteUploadedCopies')?.addEventListener('change',e=>$('#forgetIncoming').disabled=!e.target.checked);
  $('#forgetIncoming').onclick=()=>attempt(async()=>{await api('inboxforget',{ids,assets:!!$('#deleteUploadedCopies')?.checked});incomingSelection.clear();await loadIncomingAdded();$('#modal').close();drawPackageDashboard()});
}
function mediaImportDialog(ids,keepDraft=false){
  const files=ids.map(incomingById).filter(Boolean);if(!files.length)return;
  if(!keepDraft||!importDraft)importDraft={ids,libraryId:incomingBook?.defaults?.libraryId||state.mediaLibraries?.find(l=>l.path===state.media)?.id||state.mediaLibraries?.[0]?.id||'',folder:incomingBook?.defaults?.folder||'',presetId:incomingBook?.defaults?.presetId||'',mode:incomingBook?.defaults?.mode||'copy',policy:incomingBook?.defaults?.policy||'keepboth',labels:{}};
  const d=importDraft,libs=state.mediaLibraries||[],presets=(state.organizers||[]).filter(p=>p.kind==='media');if(!libs.some(l=>l.id===d.libraryId))d.libraryId=libs[0]?.id||'';if(!presets.some(p=>p.id===d.presetId))d.presetId='';
  modal('Add incoming files to Media',`<p>${files.length} selected files · ${bytes(files.reduce((n,f)=>n+f.size,0))}. Choose where they belong, then review every destination.</p>${!libs.length?'<div class="notice spaced">Connect a Media library first. Your incoming files will stay queued.</div><button id="connectInboxMedia" class="spaced">Connect a Media library…</button>':''}<div class="fields spaced"><label>Media library<select id="importLibrary">${libs.map(l=>`<option value="${esc(l.id)}" ${l.id===d.libraryId?'selected':''}>${esc(l.name)}</option>`).join('')}</select></label><label>Folder inside this library<input id="importFolder" value="${esc(d.folder)}" list="importFolders" placeholder="Library root, or a folder such as Incoming"><datalist id="importFolders">${(state.scan.folders.media||[]).map(f=>`<option value="${esc(f)}">`).join('')}</datalist></label><label>Sorting template<select id="importPreset"><option value="">Put everything in the chosen folder</option>${presets.map(p=>`<option value="${esc(p.id)}" ${p.id===d.presetId?'selected':''}>${esc(p.name)} · ${p.layers.map(x=>x[0].toUpperCase()+x.slice(1)).join(' / ')}</option>`).join('')}</select></label><label>File action<select id="importMode"><option value="copy" ${d.mode==='copy'?'selected':''}>Copy · keep the source</option><option value="move" ${d.mode==='move'?'selected':''}>Move · clear files from the source folder</option></select></label><label>Matching filenames<select id="importPolicy"><option value="keepboth" ${d.policy==='keepboth'?'selected':''}>Keep both · add a numbered filename</option><option value="skip" ${d.policy==='skip'?'selected':''}>Skip matching names · leave incoming files pending</option></select></label></div>
    <details class="panel spaced" ${d.presetId?'open':''}><summary>Labels for these files <span>Optional</span></summary><p class="smallnote spaced">Use your saved lists. Labels apply to this selection; templates can also use saved filename and folder mappings.</p><div class="fields spaced">${catalogFields.map(([key,name])=>`<label>${esc(name)}${catalogInput('import-label-'+key,key,d.labels[key]||'','Optional',key==='tags')}</label>`).join('')}</div><button id="prepareImportLabels" class="spaced">Manage label lists…</button></details>
    ${files.some(f=>f.owned)?'<div class="notice spaced">Uploaded copies are marked in the shelf. Move clears WILMA’s temporary copy; it cannot remove the original you uploaded from Explorer.</div>':''}<div class="notice spaced">Templates leave files pending when required labels or dimensions are missing. Resolution uses the same measured size bands as Media. Only the details needed for this review are read. Full Media analysis runs separately.</div><div id="mediaImportError" class="notice red spaced" role="alert" hidden></div><div class="formactions"><button id="reviewMediaImport" class="primary" ${libs.length?'':'disabled'}>Review destinations</button></div>`,{label:'Back to inbox',run:returnToInbox});
  bindCatalogChoices($('#modal'));$('#connectInboxMedia')?.addEventListener('click',()=>mediaLibrariesDialog(()=>mediaImportDialog(ids,true)));
  const capture=()=>{d.libraryId=$('#importLibrary').value;d.folder=$('#importFolder').value.trim();d.presetId=$('#importPreset').value;d.mode=$('#importMode').value;d.policy=$('#importPolicy').value;for(const [key]of catalogFields)d.labels[key]=$('#import-label-'+key).value.trim();return d};
  $('#importPreset').onchange=e=>{const p=presets.find(p=>p.id===e.target.value);if(p)$('#importFolder').value=p.destination||''};
  $('#prepareImportLabels').onclick=()=>{capture();labelCatalogDialog(()=>mediaImportDialog(ids,true))};
  $('#reviewMediaImport').onclick=async()=>{try{const q=capture();const j=await api('mediaimportpreview',{import:q});trackInboxTask(j)}catch(e){$('#mediaImportError').hidden=false;$('#mediaImportError').textContent=e.message}};
}
function trackInboxTask(j){activeJob=j;localStorage.setItem('wl-job',j.id);updateJobBar();openJob();pollJob();return j}
async function startInboxTask(action,data={}){return attempt(async()=>trackInboxTask(await api(action,data)))}
async function collectInboxPackages(ids,intent='collect'){
  const j=await startInboxTask('inboxcollect',{ids});if(j)inboxNext={id:j.id,intent};
}
function showMediaImportPreview(p){
  const moving=p.request.mode==='move';
  modal('Review media destinations',`<div class="notice ${moving?'':'green'}">${moving?'Move relocates the selected files from their current folders into Media.':'Copy keeps the source files and adds copies to Media.'} Undo will be available in Recovery.</div><p class="spaced"><b>${p.ready} ready · ${p.skipped} left pending</b> · ${bytes(p.bytes)} · ${esc(p.library.name)}</p><p class="path">${esc(p.library.path)}</p><div class="importReviewRows spaced" id="mediaReviewRows"></div><div id="importCommitError" class="notice red spaced" role="alert" hidden></div><div id="importReadiness" class="notice spaced" role="status"></div><div class="formactions"><button id="adjustMediaImport">Change options</button><button id="commitMediaImport" class="primary" data-import-ready="${p.ready}">${moving?'Move':'Copy'} ${p.ready} files to Media</button></div>`,{label:'Back to options',run:()=>mediaImportDialog(p.request.ids,true)});
  mountReviewPages('#mediaReviewRows',p.rows,row=>`<article class="${row.skip?'pending':''}"><b>${esc(row.file.name)}</b>${row.skip?`<p class="conflictLabel">Left pending: ${esc(row.skip)}</p>`:`<p>→ ${esc(row.relative)}</p>${row.collision?'<small class="conflictLabel">Matching name preserved with a numbered filename</small>':''}`}</article>`);
  $('#adjustMediaImport').onclick=()=>mediaImportDialog(p.request.ids,true);$('#commitMediaImport').onclick=async()=>{try{trackInboxTask(await api('mediaimportcommit',{id:p.id}))}catch(e){$('#importCommitError').hidden=false;$('#importCommitError').textContent=e.message}};updateInboxReadiness();
}
function updateInboxReadiness(){
  const button=$('#commitMediaImport');if(!button)return;const waiting=state.scan.running||state.installBusy||activeJob?.status==='running';button.disabled=waiting||!Number(button.dataset.importReady);const el=$('#importReadiness');el.hidden=!waiting;el.textContent=state.scan.running?'Your library is still being checked. These files stay queued; importing unlocks when the check finishes.':waiting?'Finish the current task before importing. Your review and incoming files are still here.':'';
}
function reviewMediaImportUndo(id){
  modal('Undo this media import','<p>WILMA verifies that imported files and labels are unchanged. A moved file returns to its original location; a copied file is removed from Media while its source stays in place.</p><div class="formactions"><button id="undoMediaImport" class="primary">Verify and undo import</button></div>',{label:'Back to recovery',run:()=>{$('#modal').close();navigate('recovery')}});$('#undoMediaImport').onclick=()=>startInboxTask('mediaimportundo',{id});
}
function inboxReport(j){
  if(!inboxJobKinds.includes(j.kind))return false;
  attempt(async()=>{
    if(j.kind==='mediaimportpreview'){showMediaImportPreview(j.result.preview);return}
    await loadIncomingAdded();await loadPackages();await load();render();
    const r=j.result;
    if(j.kind==='inboxadd'){
      const next=inboxNext?.id===j.id?inboxNext:null;inboxNext=null;
      if(next?.intent==='inspect'&&Object.keys(r.unsupported||{}).length){const [name,reason]=Object.entries(r.unsupported)[0];modal(name.replace(/\.[^.]+$/,''),`<span class="packageBadge">Unsupported WL content</span><div class="notice spaced">${esc(reason)}</div><p class="spaced">This archive stays in Downloads. No content copy was stored and nothing was installed.</p>`,{label:'Back to inbox',run:returnToInbox});return}
      if(next?.intent==='inspect'&&r.packages?.length===1){showStoredPackage(r.packages[0]);return}
      packageSelection=new Set(r.packages||[]);incomingSelection.clear();downloadSelection.clear();intakeOffset=0;intakeType='all';packageSearch='';packageFilter='all';intakeView='added';navigate('packages');$('#modal').close();packageMessage((r.packages?.length||0)+' packages collected · '+(r.ids?.length||0)+' media files queued.'+(r.warnings?.length?' '+r.warnings.join(' '):''),!!r.warnings?.length);return;
    }
    incomingSelection.clear();downloadSelection.clear();
    if(j.kind==='mediaimportundo'){modal('Media import undone',`<div class="notice green">${r.count} imported files restored or removed from Media. Your saved analysis for other files was preserved.</div><div class="formactions"><button id="doneMediaUndo">Done</button></div>`);$('#doneMediaUndo').onclick=()=>$('#modal').close();if(intakeView==='downloads')refreshDownloads();return}
    modal('Media added',`<div class="notice green">${r.count} files added to your Media library${r.skipped?' · '+r.skipped+' left pending':''}.</div>${r.warnings?.length?'<div class="notice spaced">'+r.warnings.map(esc).join('<br>')+'</div>':''}<div class="formactions"><button id="undoFinishedImport">Undo import…</button><button id="openImportedMedia" class="primary">Open Media library</button><button id="doneMediaImport">Done</button></div>`);
    $('#undoFinishedImport').onclick=()=>reviewMediaImportUndo(r.undo);$('#doneMediaImport').onclick=()=>$('#modal').close();$('#openImportedMedia').onclick=()=>attempt(async()=>{if(state.media!==r.root)await api('medialibrary',{kind:'select',mediaLibrary:{id:r.libraryId}});await load();$('#modal').close();navigate('media')});if(intakeView==='downloads')refreshDownloads();
  });return true;
}
async function nativeIncomingPaths(files){
  if(!window.chrome?.webview?.postMessageWithAdditionalObjects)return null;
  const paths=[];
  // Bound each COM message, not the user's overall drop.
  for(let i=0;i<files.length;i+=200){
    if(packageTransferCancelled)throw Error('Collection cancelled. Completed files stay queued.');
    const chunk=await nativeIncomingPathChunk(files.slice(i,i+200));
    for(const path of chunk)paths.push(path);
  }
  return paths;
}
function nativeIncomingPathChunk(files){
  const bridge=window.chrome?.webview;if(!bridge?.postMessageWithAdditionalObjects)return Promise.resolve(null);
  return new Promise((resolve,reject)=>{const id='wilma-intake:'+crypto.randomUUID(),listener=e=>{if(e.data?.wilmaFilePaths!==id)return;cleanup();e.data.error?reject(Error(e.data.error)):resolve(e.data.paths)};const timer=setTimeout(()=>{cleanup();reject(Error('Could not read Explorer file locations. Open Downloads inbox and connect their folder, or update Microsoft WebView2 Runtime.'))},10000);function cleanup(){clearTimeout(timer);bridge.removeEventListener('message',listener)};bridge.addEventListener('message',listener);try{bridge.postMessageWithAdditionalObjects(id,files)}catch(e){cleanup();reject(e)}});
}
async function addIncomingFiles(incoming){
  const files=[...incoming];if(!files.length)return;intakeView='added';packageSearch='';intakeType='all';packageFilter='all';intakeOffset=0;packageNotice=null;openInstaller();
  if(installUploadXHR||incomingAddRunning){packageMessage('A collection is already running. Add these files when it finishes.',true);return}
  const supported=files.filter(f=>/\.(wlsave|zip|png|jpe?g|gif|webp|bmp|mp4|webm|mov|m4v|mkv|avi)$/i.test(f.name)),packages=supported.filter(f=>/\.(wlsave|zip)$/i.test(f.name)),media=supported.filter(f=>!(/\.(wlsave|zip)$/i).test(f.name));
  if(!supported.length){packageMessage('Drop WL content, supported images or videos. Unfinished downloads and other file types are skipped.',true);return}
  incomingAddRunning=true;packageTransferCancelled=false;intakeView='added';packageSelection.clear();incomingSelection.clear();drawPackageDashboard();let mediaCount=0,queuedIds=[],warnings=[];
  try{
    if(media.length){
      packageTransfer={label:'Queuing '+media.length+' media files',done:0,total:media.length,message:'Reading file locations. Originals stay in place.'};drawPackageTransfer();
      let paths
      try{paths=await nativeIncomingPaths(media)}catch(e){
       if(packageTransferCancelled)throw e;
       if(!/postMessageWithAdditionalObjects|additional File object|not a file on the disk/i.test(e.message))throw e;
       paths=null;
       warnings.push('Windows did not share the original paths. Media was queued as local copies. The originals will stay in place.')
      }
      if(paths){
        for(let i=0;i<paths.length;i+=200){
          if(packageTransferCancelled)throw Error('Collection cancelled. Completed files stay queued.');
          const r=await api('inboxqueue',{paths:paths.slice(i,i+200)});
          for(const id of r.ids)queuedIds.push(id);for(const warning of r.warnings||[])warnings.push(warning);
          mediaCount=queuedIds.length;packageTransfer={label:'Queuing media files',done:Math.min(i+200,paths.length),total:paths.length,message:mediaCount+' files queued. Originals stay in place.'};drawPackageTransfer();
        }
      }
      else {try{const result=await uploadIncomingMedia(media);mediaCount=result.ids.length;queuedIds=result.ids}
      catch(e){if(packageTransferCancelled)throw e;throw Error(e.message+' Save the files to disk, extract them from any ZIP, and choose them from Add content or connect their folder in Downloads inbox. Check for already queued copies before retrying.')}}
    }
    if(packageTransferCancelled)throw Error('Collection cancelled. Completed files stay queued.');
    if(packages.length){const result=await uploadInstallFiles(packages);if(!result)throw Error(packageNotice?.message||'Some WL content could not be collected. Completed media stays queued.')}
    await loadIncomingAdded();await loadPackages();incomingSelection=new Set(queuedIds);if(page==='packages')drawPackageDashboard();
    if(supported.length!==files.length||warnings.length)packageMessage([supported.length!==files.length?'Unsupported file types were skipped.':'',...warnings].filter(Boolean).join(' '),true);
  }catch(e){await loadIncomingAdded().catch(()=>{});if(page==='packages')drawPackageDashboard();packageMessage(e.message,true)}
  finally{incomingAddRunning=false;packageTransfer=null;drawPackageTransfer();updatePackageReadiness();}
}
function uploadIncomingMedia(files){
  return new Promise((resolve,reject)=>{const xhr=new XMLHttpRequest();installUploadXHR=xhr;const form=new FormData();files.forEach(f=>form.append('media',f,f.name));packageTransfer={label:'Adding uploaded media copies',total:1,done:0,message:'This view uploads temporary copies. Your Explorer originals stay in place.'};drawPackageTransfer();xhr.open('POST','/api/inbox/upload');xhr.timeout=0;xhr.upload.onprogress=e=>{packageTransfer={label:'Adding uploaded media copies',done:e.loaded,total:e.total||e.loaded||1,message:bytes(e.loaded)+' copied to WILMA temporary storage'};drawPackageTransfer()};const finish=(error,result)=>{installUploadXHR=null;packageTransfer=null;drawPackageTransfer();error?reject(error):resolve(result)};xhr.onload=()=>{let b;try{b=JSON.parse(xhr.responseText)}catch{finish(Error('Could not read the upload result. Reopen Add content to check completed files.'));return}xhr.status>=200&&xhr.status<300?finish(null,b):finish(Error(b.error||'Media upload failed'))};xhr.onerror=()=>finish(Error('Media upload failed. Completed copies stay in Add content.'));xhr.onabort=()=>finish(Error('Upload cancelled. Completed copies stay in Add content.'));xhr.ontimeout=()=>finish(Error('Upload took too long. Connect the source folder through Downloads inbox for large files.'));xhr.send(form)});
}
