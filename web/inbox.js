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
const inboxStatus=f=>f.importedAt?'Added to Media':!f.available?'Source missing or changed':f.owned?'Uploaded copy · pending':'Ready to organise';
async function loadIncomingAdded(){
  const serial=++incomingLoadSerial,r=await fetch('/api/inbox?view=added&limit=all');const b=await r.json();if(!r.ok)throw Error(b.error||'Could not read incoming files');if(serial!==incomingLoadSerial)return incomingBook||b;incomingBook=b;for(const f of b.items)incomingFileCache.set(f.id,f);
  const ids=new Set(b.items.map(f=>f.id));incomingSelection=new Set([...incomingSelection].filter(id=>ids.has(id)));return b;
}
function intakeTabsMarkup(){return `<div class="intakeTabs" role="tablist" aria-label="Incoming content"><button role="tab" id="addedContentTab" aria-selected="${intakeView==='added'}" class="${intakeView==='added'?'active':''}">Added content</button><button role="tab" id="downloadsInboxTab" aria-selected="${intakeView==='downloads'}" class="${intakeView==='downloads'?'active':''}">Downloads inbox <span>Optional</span></button></div>`}
function bindIntakeTabs(){
  $('#addedContentTab').onclick=()=>{intakeView='added';packageDashboard()};
  $('#downloadsInboxTab').onclick=()=>{intakeView='downloads';drawDownloadsInbox();refreshDownloads()};
}
function typeOptions(){return [['all','All files'],['package','WL content'],['media','Media']].map(([v,n])=>`<button data-intake-type="${v}" aria-pressed="${intakeType===v}" class="${intakeType===v?'active':''}">${n}</button>`).join('')}
function bindIntakeType(){
  $$('[data-intake-type]').forEach(b=>b.onclick=()=>{intakeType=b.dataset.intakeType;intakeOffset=downloadsOffset=0;if(intakeView==='added')drawPackageDashboard();else refreshDownloads()});
}
function incomingThumb(f){
  if(f.kind==='image'&&f.available)return `<img src="/api/inbox/thumb?id=${encodeURIComponent(f.id)}" alt="${esc(f.name)} preview" loading="lazy" data-incoming-image>`;
  return `<div class="packageMissing">${sectionIcon(f.kind==='package'?'packages':'media')}<small>${f.kind==='video'?'Video preview on request':f.kind==='package'?'Inspect before installation':'Preview unavailable'}</small></div>`;
}
function incomingCard(f){return `<article class="packageCard incomingCard ${incomingSelected().has(f.id)?'selected':''}"><button class="packageCardOpen" data-open-incoming="${esc(f.id)}"><div class="packageCardPreview sensitive">${incomingThumb(f)}</div><div class="packageCardInfo"><span class="packageBadge ${f.importedAt?'installed':''}">${esc(inboxTypeLabel(f))}</span><b>${esc(f.name)}</b>${f.source?'<small class="packageSource">'+esc(f.source)+'</small>':''}<small>${esc(inboxStatus(f))}</small><span>${bytes(f.size)} · ${date(f.modified)}</span></div></button><div class="incomingCardBottom"><label class="packageCardSelect"><input type="checkbox" data-select-incoming="${esc(f.id)}" ${incomingSelected().has(f.id)?'checked':''} ${f.available?'':'disabled'}> Select</label>${f.kind==='video'&&f.available?`<button data-incoming-preview="${esc(f.id)}" class="quiet">Preview</button>`:''}</div></article>`}
function bindIncomingCards(){
  $$('[data-open-incoming]').forEach(b=>b.onclick=()=>showIncomingFile(b.dataset.openIncoming));
  $$('[data-select-incoming]').forEach(c=>c.onchange=()=>{const set=incomingSelected();c.checked?set.add(c.dataset.selectIncoming):set.delete(c.dataset.selectIncoming);if(intakeView==='added')drawPackageDashboard();else drawDownloadsInbox()});
  $$('[data-incoming-preview]').forEach(b=>b.onclick=()=>{
    const f=incomingById(b.dataset.incomingPreview);if(!f)return;
    if(!state.videoTools){modal('Video preview needs local video tools','<p>Enable the optional video tools to generate covers. You can still add this file to Media.</p><div class="formactions"><button id="inboxEnableTools">Enable video tools…</button></div>',{label:'Back to inbox',run:returnToInbox});$('#inboxEnableTools').onclick=videoToolsDialog;return}
    const box=b.closest('.packageCard').querySelector('.packageCardPreview'),img=new Image();img.alt=f.name+' preview';b.disabled=true;b.textContent='Loading…';
    img.onload=()=>{box.replaceChildren(img);b.textContent='Preview ready';b.disabled=false};img.onerror=()=>{b.textContent='Retry preview';b.disabled=false;packageMessage('Could not create this video preview. You can still import the file.',true)};img.src='/api/inbox/thumb?id='+encodeURIComponent(f.id)+'&video=1';
  });
  $$('[data-incoming-image]').forEach(img=>img.onerror=()=>{img.replaceWith(Object.assign(document.createElement('span'),{textContent:'Preview unavailable'}))});
}
function returnToInbox(){if($('#modal').open)$('#modal').close();navigate('packages')}
function decorateAddedInbox(){
  $('#content').insertAdjacentHTML('afterbegin',intakeTabsMarkup());bindIntakeTabs();
  $('#addPackages').textContent='+ Add content…';
  const queued=incomingBook?.items||[],archives=packageBook?.items||[];
  $('.packageMetrics').innerHTML=`<span><strong>${archives.length+queued.length}</strong> added content</span><span><strong>${queued.filter(f=>f.available&&!f.importedAt).length}</strong> media pending</span><span><strong>${archives.filter(p=>shelfUsable(p)&&!shelfInstalled(p)).length}</strong> WL content ready</span><span><strong>${bytes(archives.reduce((n,p)=>n+p.size,0))}</strong> stored archives</span>`;
  $('#packageShelfDrop').innerHTML=`<div>${sectionIcon('packages')}<b>Drop WL content, images or videos here</b></div><span>WL content is collected. Media stays at its source until you choose Move or Copy.</span>`;
  const media=(incomingBook?.items||[]).filter(f=>(!packageSearch||(f.name+' '+f.path).toLowerCase().includes(packageSearch.toLowerCase()))&&(packageFilter==='all'||packageFilter==='pending'&&f.available&&!f.importedAt||packageFilter==='installed'&&f.importedAt||packageFilter==='problem'&&!f.available));
  let mixed=[...visiblePackages().map(f=>({kind:'package',id:f.id,added:f.added})),...media];if(intakeType!=='all')mixed=mixed.filter(f=>intakeType==='media'?inboxMedia(f):f.kind===intakeType);mixed.sort((a,b)=>(b.added||'').localeCompare(a.added||''));
  const size=pageSize;intakeOffset=Math.min(intakeOffset,Math.max(0,Math.floor((mixed.length-1)/size)*size));const shown=mixed.slice(intakeOffset,intakeOffset+size),grid=$('#packageGrid');
  const packageMarkup=new Map((packageBook?.items||[]).map(p=>[p.id,p]));
  grid.innerHTML=shown.map(f=>f.kind==='package'?storedPackageCard(packageMarkup.get(f.id)):incomingCard(f)).join('')||`<div class="packageEmpty"><h3>${incomingBook?'No incoming files in this view':'Loading incoming files…'}</h3><p>Drop content here, or connect your everyday Downloads folder in Downloads inbox.</p></div>`;
  grid.insertAdjacentHTML('beforebegin',`<div class="intakeTools"><div class="intakeTypes" aria-label="File types">${typeOptions()}</div><div class="selectionButtons"><button id="selectIncomingPage">Select all</button><button id="deselectIncomingAll">Deselect all</button><small>on this page</small></div>${intakePageSizeMarkup()}<button id="addSelectedMedia" class="primary" ${incomingSelection.size?'':'hidden'}>Add to Media${incomingSelection.size?' · '+incomingSelection.size:''}</button>${incomingSelection.size?'<button id="clearIncomingSelection">Clear media selection</button><button id="forgetIncomingSelection">Remove from shelf…</button>':''}</div>`);
  grid.insertAdjacentHTML('afterend',`<div class="intakePagination"><span>${mixed.length?intakeOffset+1:0}–${Math.min(intakeOffset+size,mixed.length)} of ${mixed.length.toLocaleString()} files</span><button id="addedPrevious" ${intakeOffset?'':'disabled'}>Previous</button><button id="addedNext" ${intakeOffset+size<mixed.length?'':'disabled'}>Next</button></div><p class="smallnote">${(incomingBook?.items||[]).length.toLocaleString()} incoming media records. Uploaded copies are marked; other media stays at its original location until imported.</p>`);
  const selectionBar=document.querySelector('.packageSelectionBar'),tools=document.querySelector('.intakeTools'),metrics=document.querySelector('.packageMetrics'),drop=document.querySelector('#packageShelfDrop');
  metrics.after(drop);tools.after(selectionBar);if(packageSelection.size)selectionBar.append(document.querySelector('#reviewSelectedPackages'));
  $('#packageSearch').placeholder='Search content and incoming media';$('#packageSearch').setAttribute('aria-label','Search incoming content');
  $('#packageSearch').oninput=e=>{const position=e.target.selectionStart;packageSearch=e.target.value;intakeOffset=0;drawPackageDashboard();$('#packageSearch').focus();$('#packageSearch').setSelectionRange(position,position)};
  $('#selectIncomingPage').onclick=()=>{for(const f of shown){if(f.kind==='package')packageSelection.add(f.id);else if(f.available)incomingSelection.add(f.id)}drawPackageDashboard()};
  $('#deselectIncomingAll').onclick=()=>{packageSelection.clear();incomingSelection.clear();drawPackageDashboard()};
  $('#addSelectedMedia').onclick=()=>mediaImportDialog([...incomingSelection]);
  $('#clearIncomingSelection')?.addEventListener('click',()=>{incomingSelection.clear();drawPackageDashboard()});
  $('#forgetIncomingSelection')?.addEventListener('click',()=>forgetIncomingDialog([...incomingSelection]));
  $('#addedPrevious').onclick=()=>{intakeOffset=Math.max(0,intakeOffset-size);drawPackageDashboard()};$('#addedNext').onclick=()=>{intakeOffset+=size;drawPackageDashboard()};
  $$('[data-open-package]').forEach(b=>b.onclick=()=>showStoredPackage(b.dataset.openPackage));$$('[data-select-package]').forEach(c=>c.onchange=()=>{c.checked?packageSelection.add(c.dataset.selectPackage):packageSelection.delete(c.dataset.selectPackage);drawPackageDashboard()});
  bindIntakeType();bindIncomingCards();bindIntakePageSize();bindIntakeMarquee('#packageGrid');
}
async function refreshDownloads(){
  const serial=++inboxSerial;inboxLoading=true;if(intakeView==='downloads'&&page==='packages')drawDownloadsInbox();
  try{
    const params=new URLSearchParams({view:'downloads',type:intakeType,q:packageSearch,offset:String(downloadsOffset),limit:String(pageSize)}),r=await fetch('/api/inbox?'+params),b=await r.json();if(!r.ok)throw Error(b.error||'Could not read Downloads');if(serial!==inboxSerial)return;downloadsBook=b;for(const f of b.items)incomingFileCache.set(f.id,f);
  }catch(e){if(serial===inboxSerial)packageMessage(e.message,true)}finally{if(serial===inboxSerial){inboxLoading=false;if(page==='packages'&&intakeView==='downloads')drawDownloadsInbox()}}
}
function drawDownloadsInbox(){
  if(page!=='packages')return;
  const b=downloadsBook,configured=!!(b?.folder||incomingBook?.folder),files=b?.items||[],selection=[...downloadSelection].map(incomingById).filter(Boolean),media=selection.filter(inboxMedia),packages=selection.filter(f=>f.kind==='package');
  $('#pageActions').innerHTML='<button id="installationHistory">Installation history</button><button id="inboxSettings">Downloads folder…</button><button id="refreshInbox">↻ Refresh inbox</button><button id="addPackages" class="primary">+ Add content…</button>';
  $('#content').innerHTML=`${intakeTabsMarkup()}<div id="packageNotice" class="notice spaced ${packageNotice?.error?'red':'green'}" role="${packageNotice?.error?'alert':'status'}" ${packageNotice?'':'hidden'}>${esc(packageNotice?.message)}</div><div id="packageTransfer" class="packageTransfer panel" ${packageTransfer?'':'hidden'}></div>
    ${configured?`<div class="inboxFolder panel"><div><b>Everyday downloads</b><p class="path">${esc(b?.folder||incomingBook?.folder)}</p><small>${b?.recursive?'Includes subfolders':'Files directly in this folder'} · Files stay here until you choose an action</small></div><button id="changeInboxFolder">Change folder…</button></div>`:`<section class="inboxWelcome panel">${Mascot.image('pointing')}<div><h2>Your downloads, ready to sort</h2><p>Connect your everyday Downloads folder. WILMA shows supported images, videos and WL content here whenever you open this section.</p><div class="inlinebuttons"><button id="useWindowsDownloads" class="primary">Use Windows Downloads</button><button id="chooseDownloadsFolder">Choose another folder…</button></div><p class="smallnote">Optional. Content storage continues keeping your collected content copies.</p></div></section>`}
    ${b?.warning?`<div class="notice red spaced" role="alert">${esc(b.warning)} <button id="retryInbox">Retry</button></div>`:''}
    <div class="intakeTools"><input id="inboxSearch" type="search" value="${esc(packageSearch)}" placeholder="Search Downloads" aria-label="Search Downloads"><div class="intakeTypes" aria-label="File types">${typeOptions()}</div><button id="selectDownloadsPage" ${files.length?'':'disabled'}>Select all</button><button id="clearDownloadsSelection" ${downloadSelection.size?'':'disabled'}>Deselect all</button></div>
    <div class="intakeViewControls">${intakePageSizeMarkup()}</div><div class="inboxActions panel"><span>${selection.length} selected</span><button id="importDownloadsMedia" class="primary" ${media.length?'':'disabled'}>Add to Media${media.length?' · '+media.length:''}</button><button id="collectDownloadsPackages" ${packages.length?'':'disabled'}>Inspect / collect content${packages.length?' · '+packages.length:''}</button></div>
    <div class="notice spaced" role="status" ${inboxLoading?'':'hidden'}><span class="spinner"></span> Checking Downloads filenames and sizes. Library indexing can continue separately.</div>
    <div id="packageShelfDrop" class="packageShelfDrop"><div>${sectionIcon('packages')}<b>Drop WL content, images or videos to add them</b></div><span>Dropped content appears in Added content. This tab shows the connected Downloads folder.</span></div>
    <div class="packageGrid" id="inboxGrid">${files.map(incomingCard).join('')||`<div class="packageEmpty"><h3>${inboxLoading?'Checking your Downloads folder…':configured?'No supported downloads in this view':'Connect a folder to see its downloads'}</h3><p>${configured?'Try another filter or refresh after a download finishes. Unfinished downloads and unrelated file types are skipped.':'You can still drop content into Added content without connecting a Downloads folder.'}</p></div>`}</div>
    <div class="intakePagination"><span>${b?.matched?downloadsOffset+1:0}–${Math.min(downloadsOffset+pageSize,b?.matched||0)} of ${(b?.matched||0).toLocaleString()} matching files</span><button id="downloadsPrevious" ${downloadsOffset?'':'disabled'}>Previous</button><button id="downloadsNext" ${downloadsOffset+pageSize<(b?.matched||0)?'':'disabled'}>Next</button></div><p class="smallnote">Listing files does not install, move, copy or deeply analyse them. Video covers are generated only when you request a preview.</p>`;
  bindIntakeTabs();bindIntakeType();bindIncomingCards();drawPackageTransfer();
  $('#installationHistory').onclick=showInstallHistory;$('#addPackages').onclick=chooseInstallFiles;$('#inboxSettings').onclick=inboxFolderDialog;$('#changeInboxFolder')?.addEventListener('click',inboxFolderDialog);$('#chooseDownloadsFolder')?.addEventListener('click',inboxFolderDialog);
  $('#useWindowsDownloads')?.addEventListener('click',()=>packageAction(async()=>{await api('inboxdefault');await loadIncomingAdded();await refreshDownloads()}));
  $('#refreshInbox').onclick=refreshDownloads;$('#retryInbox')?.addEventListener('click',refreshDownloads);
  let searchTimer;$('#inboxSearch').oninput=e=>{packageSearch=e.target.value;clearTimeout(searchTimer);searchTimer=setTimeout(()=>{downloadsOffset=0;refreshDownloads()},300)};
  $('#selectDownloadsPage').onclick=()=>{for(const f of files)if(f.available)downloadSelection.add(f.id);drawDownloadsInbox()};$('#clearDownloadsSelection').onclick=()=>{downloadSelection.clear();drawDownloadsInbox()};
  $('#importDownloadsMedia').onclick=()=>mediaImportDialog(media.map(f=>f.id));$('#collectDownloadsPackages').onclick=()=>collectInboxPackages(packages.map(f=>f.id));
  $('#downloadsPrevious').onclick=()=>{downloadsOffset=Math.max(0,downloadsOffset-pageSize);refreshDownloads()};$('#downloadsNext').onclick=()=>{downloadsOffset+=pageSize;refreshDownloads()};
 bindIntakePageSize();bindIntakeMarquee('#inboxGrid');Tutorial.refresh();
}
function inboxFolderDialog(){
  const b=downloadsBook||incomingBook;
  modal('Downloads inbox folder',`<p>Connect the folder you use for everyday downloads. WILMA checks it when you open Downloads inbox; nothing is moved automatically.</p><div class="fields spaced"><label>Downloads folder<div class="fieldrow"><input id="downloadsFolder" value="${esc(b?.folder||'')}" placeholder="Choose an existing folder"><button id="browseDownloads">Browse…</button></div></label><label class="checklabel"><input id="downloadsRecursive" type="checkbox" ${b?.recursive?'checked':''}> Include subfolders</label></div><p class="smallnote spaced">Leave subfolders off for the quickest check. Game folders, Media libraries and Content storage stay separate.</p><div id="inboxFolderError" class="notice red spaced" role="alert" hidden></div><div class="formactions"><button id="defaultDownloads">Use Windows Downloads</button>${b?.folder?'<button id="disconnectDownloads">Disconnect inbox</button>':''}<button id="saveDownloads" class="primary">Use this folder</button></div>`,{label:'Back to inbox',run:returnToInbox});
  $('#browseDownloads').onclick=()=>attempt(async()=>{const r=await api('pick');if(r.path)$('#downloadsFolder').value=r.path});
  const save=async(action,path)=>{try{await api(action,{path,assets:$('#downloadsRecursive').checked});downloadSelection.clear();downloadsOffset=0;await loadIncomingAdded();$('#modal').close();await refreshDownloads()}catch(e){$('#inboxFolderError').hidden=false;$('#inboxFolderError').textContent=e.message}};
  $('#saveDownloads').onclick=()=>save('inboxfolder',$('#downloadsFolder').value);$('#defaultDownloads').onclick=()=>save('inboxdefault');$('#disconnectDownloads')?.addEventListener('click',()=>save('inboxfolder',''));
}
function showIncomingFile(id){
  const f=incomingById(id);if(!f)return;
  modal(f.name,`<div class="incomingDetail sensitive">${f.available&&f.kind==='image'?`<img src="/api/inbox/file?id=${encodeURIComponent(id)}" alt="${esc(f.name)}">`:f.available&&f.kind==='video'?`<video controls preload="metadata" src="/api/inbox/file?id=${encodeURIComponent(id)}"></video>`:sectionIcon(f.kind==='package'?'packages':'media')}</div><p class="spaced"><b>${esc(inboxTypeLabel(f))}</b> · ${bytes(f.size)} · ${esc(inboxStatus(f))}</p><pre>${esc(f.path)}</pre>${f.importedAt?`<div class="notice green spaced">Previously added to Media:<br>${esc(f.importedRoot+'/'+f.importedPath)}</div>`:''}${f.owned?'<div class="notice spaced">This is a temporary uploaded copy. Moving it into Media clears that copy; your original in Explorer stays where it is.</div>':''}${f.kind==='package'?'<p class="spaced">WILMA checks whether this archive contains supported WL content before offering installation. Ordinary ZIP downloads may be unsupported.</p>':''}<div class="formactions"><button id="revealIncoming" ${f.available?'':'disabled'}>Show in Explorer</button><button id="actIncoming" class="primary" ${f.available?'':'disabled'}>${f.kind==='package'?'Inspect import':'Add to Media…'}</button></div>`,{label:'Back to inbox',run:returnToInbox});
  $('#revealIncoming').onclick=()=>attempt(()=>api('inboxreveal',{id}));$('#actIncoming').onclick=()=>f.kind==='package'?collectInboxPackages([id],'inspect'):mediaImportDialog([id]);
}
function forgetIncomingDialog(ids){
  const uploaded=ids.some(id=>incomingById(id)?.owned&&incomingById(id)?.available);
  modal('Remove incoming records',`<p>Remove ${ids.length} media records from Added content. Files in Explorer and imported Media files keep their locations.</p>${uploaded?'<label class="checklabel spaced"><input id="deleteUploadedCopies" type="checkbox"> Also delete WILMA’s temporary uploaded copies. My Explorer originals stay in place.</label>':''}<div class="formactions"><button id="forgetIncoming" class="primary" ${uploaded?'disabled':''}>Remove records</button></div>`,{label:'Back to inbox',run:returnToInbox});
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
      packageSelection=new Set(r.packages||[]);intakeView='added';navigate('packages');$('#modal').close();packageMessage((r.packages?.length||0)+' packages collected · '+(r.ids?.length||0)+' media files queued.'+(r.warnings?.length?' '+r.warnings.join(' '):''),!!r.warnings?.length);return;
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
  const files=[...incoming];if(!files.length)return;openInstaller();
  if(installUploadXHR||incomingAddRunning){packageMessage('A collection is already running. Add these files when it finishes.',true);return}
  const supported=files.filter(f=>/\.(wlsave|zip|png|jpe?g|gif|webp|bmp|mp4|webm|mov|m4v|mkv|avi)$/i.test(f.name)),packages=supported.filter(f=>/\.(wlsave|zip)$/i.test(f.name)),media=supported.filter(f=>!(/\.(wlsave|zip)$/i).test(f.name));
  if(!supported.length){packageMessage('Drop WL content, supported images or videos. Unfinished downloads and other file types are skipped.',true);return}
  incomingAddRunning=true;packageTransferCancelled=false;intakeView='added';drawPackageDashboard();let mediaCount=0,queuedIds=[],warnings=[];
  try{
    if(media.length){
      packageTransfer={label:'Queuing '+media.length+' media files',done:0,total:media.length,message:'Reading file locations. Originals stay in place.'};drawPackageTransfer();
      const paths=await nativeIncomingPaths(media);
      if(paths){
        for(let i=0;i<paths.length;i+=200){
          if(packageTransferCancelled)throw Error('Collection cancelled. Completed files stay queued.');
          const r=await api('inboxqueue',{paths:paths.slice(i,i+200)});
          for(const id of r.ids)queuedIds.push(id);for(const warning of r.warnings||[])warnings.push(warning);
          mediaCount=queuedIds.length;packageTransfer={label:'Queuing media files',done:Math.min(i+200,paths.length),total:paths.length,message:mediaCount+' files queued. Originals stay in place.'};drawPackageTransfer();
        }
      }
      else {const result=await uploadIncomingMedia(media);mediaCount=result.ids.length;queuedIds=result.ids}
    }
    if(packageTransferCancelled)throw Error('Collection cancelled. Completed files stay queued.');
    if(packages.length){const result=await uploadInstallFiles(packages);if(!result)throw Error(packageNotice?.message||'Some WL content could not be collected. Completed media stays queued.')}
    await loadIncomingAdded();await loadPackages();incomingSelection=new Set(queuedIds);if(page==='packages')drawPackageDashboard();
    packageMessage(`${mediaCount} media files queued${packages.length?' · '+packages.length+' packages processed':''}. ${mediaCount?'Select Add to Media to choose their destination.':''}${supported.length!==files.length?' Unsupported file types were skipped.':''}${warnings.length?' '+warnings.join(' '):''}`,!!warnings.length);
  }catch(e){await loadIncomingAdded().catch(()=>{});if(page==='packages')drawPackageDashboard();packageMessage(e.message,true)}
  finally{incomingAddRunning=false;packageTransfer=null;drawPackageTransfer();updatePackageReadiness();}
}
function uploadIncomingMedia(files){
  return new Promise((resolve,reject)=>{const xhr=new XMLHttpRequest();installUploadXHR=xhr;const form=new FormData();files.forEach(f=>form.append('media',f,f.name));packageTransfer={label:'Adding uploaded media copies',total:1,done:0,message:'This view uploads temporary copies. Your Explorer originals stay in place.'};drawPackageTransfer();xhr.open('POST','/api/inbox/upload');xhr.timeout=0;xhr.upload.onprogress=e=>{packageTransfer={label:'Adding uploaded media copies',done:e.loaded,total:e.total||e.loaded||1,message:bytes(e.loaded)+' copied to WILMA temporary storage'};drawPackageTransfer()};const finish=(error,result)=>{installUploadXHR=null;packageTransfer=null;drawPackageTransfer();error?reject(error):resolve(result)};xhr.onload=()=>{let b;try{b=JSON.parse(xhr.responseText)}catch{finish(Error('Could not read the upload result. Reopen Added content to check completed files.'));return}xhr.status>=200&&xhr.status<300?finish(null,b):finish(Error(b.error||'Media upload failed'))};xhr.onerror=()=>finish(Error('Media upload failed. Completed copies stay in Added content.'));xhr.onabort=()=>finish(Error('Upload cancelled. Completed copies stay in Added content.'));xhr.ontimeout=()=>finish(Error('Upload took too long. Connect the source folder through Downloads inbox for large files.'));xhr.send(form)});
}
