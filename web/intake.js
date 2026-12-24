'use strict';
// The same queue can be reached from drag-and-drop, the file picker and Downloads.
window.Intake=(()=>{
 let scope=null,lastUndo=null;
 function switchTab(key){
  watcher?.disconnect();watcher=null;
  intakeView=key;
  window.dispatchEvent(new CustomEvent('install-tab',{detail:key}));
 }
 function open(key){
  if(key==='history')return showInstallHistory();
  if(key==='storage')return storage();
  switchTab(key==='downloads'?'downloads':'added');
  packageNotice=null;packageSearch='';packageFilter='all';intakeType='all';
  intakeOffset=downloadsOffset=0;
  if(page!=='packages')navigate('packages');
  else if(intakeView==='downloads')refreshDownloads();
  else packageDashboard();
 }
 function firstRunHelp(){
  modal('Install a creation',`
   <ol class="intakeHelp">
    <li><b>Choose a ZIP or .wlsave file.</b> Leave it compressed. WILMA keeps a local copy for your queue.</li>
    <li><b>Review installation.</b> Check the folder and any warnings. In a batch, select only what you want.</li>
    <li><b>Close Wild Life and confirm.</b> The result shows where to find the save and how to undo it.</li>
   </ol>
   <p class="smallnote">Already have a folder full of downloads? Open Downloads to browse it and choose what goes into Add content.</p>
   <div class="formactions"><button id="intakeHelpHistory">Installation history</button>
    <button id="intakeHelpClose" class="primary">Got it</button></div>`);
  $('#intakeHelpHistory').onclick=showInstallHistory;
  $('#intakeHelpClose').onclick=()=>$('#modal').close();
 }
 async function storage(){
  if(!packageBook&&!await attempt(loadPackages))return;
  const target=packageBook;
  const total=target.items.reduce((sum,p)=>sum+p.size,0);
  modal('Stored downloads',`
   <p>WILMA keeps ${target.items.length} local archive copies (${bytes(total)}). Your original downloads stay in place.</p>
   <label class="spaced">Folder for new copies<div class="fieldrow"><input id="packageFolder" value="${esc(target.folder||'')}" placeholder="Default app folder"><button id="browsePackageFolder">Browse…</button></div></label>
   <p class="smallnote spaced">To move existing copies, select them in the queue and choose More → Move stored archives.</p>
   <div class="formactions"><button id="openPackageFolder">Open storage folder</button><button id="defaultPackageFolder">Use default</button><button class="primary" id="savePackageFolder">Use this folder</button></div>`);
  const save=async path=>{await api('packagefolder',{path});await loadPackages();$('#modal').close();drawPackageDashboard();toast('Storage folder saved for new downloads.')};
  $('#browsePackageFolder').onclick=()=>attempt(async()=>{const r=await api('pick');if(r.path&&$('#packageFolder'))$('#packageFolder').value=r.path});
  $('#savePackageFolder').onclick=()=>attempt(()=>save($('#packageFolder').value));
  $('#defaultPackageFolder').onclick=()=>attempt(()=>save(''));
  $('#openPackageFolder').onclick=()=>attempt(()=>api('packagereveal'));
 }
 function rememberInstall(r){
  lastUndo=r?.recordID?{id:r.recordID,name:r.install.packages[0]?.name||'Installation',root:state.library,count:r.install.packages.length}:null;
 }
 function reviewLast(){
  // An immediate result uses its record ID. On restart derive the most
  // recent eligible local record from the archive shelf without polling.
  if(lastUndo?.root===state.library)return lastUndo;
  let p=null;
  for(const item of packageBook?.items||[]){
   if(shelfInstalled(item)&&(!p||item.installedAt>p.installedAt))p=item;
  }
  if(!p)return null;
  return {id:p.installRecord,name:p.installName||p.name,root:state.library,count:packageBook.items.filter(x=>x.installRecord===p.installRecord).length};
 }
 function scopeChange(){
  if(scope!==null&&scope!==state.library){
   packageSelection.clear();lastUndo=null;installOrigin=null;packageNotice=null;
  }
  scope=state.library;
 }
 function draw(){
  scopeChange();switchTab('added');
  const media=incomingBook?.items||[],archives=packageBook?.items||[];
  const all=archives.length+media.length,empty=all===0,undo=reviewLast();

  $('#pageActions').innerHTML='';
  $('#content').innerHTML=`<section class="intakeDesk">
    ${packageReadinessMarkup()}
    <div id="packageNotice" class="notice spaced ${packageNotice?.error?'red':'green'}" role="${packageNotice?.error?'alert':'status'}" ${packageNotice?'':'hidden'}>${esc(packageNotice?.message)}</div>
    <div id="packageTransfer" class="packageTransfer panel" ${packageTransfer?'':'hidden'}></div>
    ${empty?`<div id="packageShelfDrop" class="intakeLanding">
       ${Mascot.image('pointing-calm','intakePortrait')}
       <div><h1>Drop your download here</h1>
       <p>Drop a ZIP or .wlsave here, or choose files below. You’ll see the destination before you install.</p>
       <div class="intakeLine"><button id="addPackages" class="primary">${cIcon('folder-open')} Choose files</button></div>
       </div>
      </div>
      <div class="intakeUnder"><span>Images and videos go to your Media library.</span><button class="intakeText" id="installHow">How it works</button></div>`
    :`<div id="packageShelfDrop" class="intakeLine intakeHeadline">
      <h1>Add content</h1>
      <button id="installHow" title="How to install" aria-label="How to install" class="intakeText">${cIcon('circle-help')}</button>
      <button id="addPackages">${cIcon('plus')} Add files</button>
    </div>
    ${undo?`<div class="intakeReceipt">${cIcon('circle-check')}<span>Installed · <b>${esc(undo.name)}</b>${undo.count>1?' and '+(undo.count-1)+' more':''}</span><button id="lastInstallUndo">${cIcon('undo-2')} Review undo</button></div>`:''}
    <div class="intakeLine intakeSearch" ${all<6&&!packageSearch&&packageFilter==='all'&&intakeType==='all'?'hidden':''}>
      <input id="packageSearch" type="search" value="${esc(packageSearch)}" placeholder="Find a download" aria-label="Find a download">
      <select id="packageFilter" aria-label="Status">${[['all','All statuses'],['pending','Pending'],['installed','Installed or imported'],['problem','Needs attention']].map(([v,n])=>`<option value="${v}" ${packageFilter===v?'selected':''}>${n}</option>`).join('')}</select>
      <div class="intakeTypes" aria-label="File types">${typeOptions()}</div>
    </div>
    <div id="intakeListing"></div>`}
   </section>`;
  $('#installHow').onclick=firstRunHelp;$('#addPackages').onclick=chooseInstallFiles;
  $('#lastInstallUndo')?.addEventListener('click',()=>reviewInstallUndo(undo.id));
  if(!empty){
   $('#packageSearch').oninput=e=>{const position=e.target.selectionStart;packageSearch=e.target.value;intakeOffset=0;drawPackageDashboard();$('#packageSearch').focus();$('#packageSearch').setSelectionRange(position,position)};
   $('#packageFilter').onchange=e=>{packageFilter=e.target.value;intakeOffset=0;drawPackageDashboard()};
   decorateAddedInbox();
  }
  drawPackageTransfer();updatePackageReadiness();Tutorial.refresh();
 }
 function archiveRow(p){
  const name=p.installName||p.name||p.fileName;
  const kind=p.kind==='scenes'?'Scene · '+p.level:p.kind==='collections'?'Prop Collection':'Archive';
  const note=p.installFolder||p.labels?.creator||p.source||'';
  return `<article data-tone="${cardTone(p)}" data-kind="${esc(p.kind||'packages')}" class="packageCard ${packageSelection.has(p.id)?'selected':''} ${!shelfUsable(p)?'problem':''}">
   <label class="packageCardSelect"><input type="checkbox" aria-label="Select ${esc(name)}" data-select-package="${esc(p.id)}" ${packageSelection.has(p.id)?'checked':''}></label>
   <button class="packageCardOpen" data-open-package="${esc(p.id)}">
    <div class="packageCardPreview sensitive">${packageThumb(p)}</div>
    <div class="packageCardInfo"><b title="${esc(name)}">${esc(name)}</b><small>${esc(kind)} · ${bytes(p.size)}${note?' · '+esc(note):''}</small></div>
    <span class="packageBadge ${shelfInstalled(p)?'installed':''}">${p.allowChecksum?'Checksum override':packageBadge(p)}</span>
    ${cIcon('chevron-right')}
   </button>
  </article>`
 }
 document.addEventListener('click',e=>{
  const menu=$('.intakeMore[open]');
  if(menu&&(!menu.contains(e.target)||e.target.closest('button')))menu.open=false;
 });
 document.addEventListener('keydown',e=>{
  if(e.key!=='Escape'||$('#modal')?.open)return;
  const menu=$('.intakeMore[open]');
  if(menu){menu.open=false;menu.querySelector('summary').focus()}
 });
 // A logical page can be the entire result set. Only construct rows near the
 // viewport. Selection always operates on the whole page, even before scrolling.
 let watcher=null;
 function mountRows(id,rows,renderRow,empty,selectionChanged){
  watcher?.disconnect();watcher=null;
  const grid=$(id),more=grid.nextElementSibling;
  let loaded=0;
  function appendRows(){
   if(!grid.isConnected)return;
   const next=rows.slice(loaded,loaded+72);
   grid.insertAdjacentHTML('beforeend',next.map(renderRow).join(''));
   loaded+=next.length;
   more.hidden=loaded>=rows.length;
   if(more.hidden){watcher?.disconnect();watcher=null}
   else more.textContent='Show more · '+loaded.toLocaleString()+' of '+rows.length.toLocaleString();
  }
  grid.addEventListener('change',e=>{
   const box=e.target.closest('[data-select-package],[data-select-incoming]');
   if(!box)return;
   const key=box.dataset.selectPackage||box.dataset.selectIncoming;
   const set=box.hasAttribute('data-select-package')?packageSelection:incomingSelected();
   if(box.checked)set.add(key);else set.delete(key);
   box.closest('article').classList.toggle('selected',box.checked);
   selectionChanged();
  });
  grid.addEventListener('click',e=>{
   const b=e.target.closest('button');
   if(!b)return;
   if(b.dataset.openPackage)showStoredPackage(b.dataset.openPackage);
   else if(b.dataset.openIncoming)showIncomingFile(b.dataset.openIncoming);
   else if(b.dataset.incomingPreview)previewIncomingVideo(b);
  });
  grid.addEventListener('error',e=>{
   if(e.target.matches('[data-incoming-image]'))e.target.replaceWith(Object.assign(document.createElement('span'),{textContent:'Preview unavailable'}));
  },true);
  if(!rows.length)grid.innerHTML='<p class="intakeEmpty">'+esc(empty)+'</p>';
  more.onclick=appendRows;
  appendRows();
  if(!more.hidden&&'IntersectionObserver' in window){
   const observer=new IntersectionObserver(entries=>{
    if(!grid.isConnected){observer.disconnect();if(watcher===observer)watcher=null;return}
    if(watcher===observer&&entries.some(e=>e.isIntersecting))appendRows();
   },{rootMargin:'800px 0px'});
   watcher=observer;
   watcher.observe(more);
  }
  bindIntakePageSize();bindIntakeMarquee(id,selectionChanged);
 }
 function gridMarkup(id){
  return `<div id="${id}" class="packageGrid ${intakeCards()?'intakeCards':'intakeList'}"></div><button hidden class="intakeLoad intakeText">Show more</button>`;
 }
 function syncChecks(id){
  for(const box of $$(id+' [data-select-incoming],'+id+' [data-select-package]')){
   box.checked=box.hasAttribute('data-select-package')?packageSelection.has(box.dataset.selectPackage):incomingSelected().has(box.dataset.selectIncoming);
   box.closest('article').classList.toggle('selected',box.checked);
  }
 }
 function listing(){
  const media=(incomingBook?.items||[]).filter(f=>(!packageSearch||(f.name+' '+f.path).toLowerCase().includes(packageSearch.toLowerCase()))&&(packageFilter==='all'||packageFilter==='pending'&&f.available&&!f.importedAt||packageFilter==='installed'&&f.importedAt||packageFilter==='problem'&&!f.available));
  const packages=visiblePackages(),bad=packages.filter(p=>!shelfUsable(p));
  let mixed=[...packages.map(p=>({kind:'package',id:p.id,added:p.added,info:p})),...media];if(intakeType!=='all')mixed=mixed.filter(f=>intakeType==='media'?inboxMedia(f):f.kind===intakeType);mixed.sort((a,b)=>(b.added||'').localeCompare(a.added||''));
  const pageSize=intakeSize(),size=pageSize==='all'?Math.max(1,mixed.length):pageSize;
  intakeOffset=Math.min(intakeOffset,Math.max(0,Math.floor((mixed.length-1)/size)*size));
  const shown=mixed.slice(intakeOffset,intakeOffset+size);
  const valid=packages.filter(p=>shelfUsable(p)&&!shelfInstalled(p));
  const paged=mixed.length>size;
  $('#intakeListing').innerHTML=`
    ${bad.length&&intakeType!=='media'?`<div class="intakeWarning">${cIcon('triangle-alert')}${bad.length} ${bad.length===1?'download needs':'downloads need'} attention. Open ${bad.length===1?'it':'them'} for details.</div>`:''}
    ${intakePageSizeMarkup()}
    <div class="intakeLine intakeActions" id="addedActions"></div>
    ${gridMarkup('packageGrid')}
    ${paged?`<div class="intakeLine intakeFoot"><span>${intakeOffset+1}–${intakeOffset+shown.length} of ${mixed.length.toLocaleString()}</span><button id="addedPrevious" ${intakeOffset?'':'disabled'}>Previous</button><button id="addedNext" ${intakeOffset+size<mixed.length?'':'disabled'}>Next</button></div>`:''}`;
  function actions(){
   const pkg=packageSelection.size,pics=incomingSelection.size,selected=pkg+pics;
   const unseen=selected-shown.filter(f=>(f.kind==='package'?packageSelection:incomingSelection).has(f.id)).length;
   const count=selected?selected+' selected'+(unseen?' · '+unseen+' off page':''):paged?(intakeOffset+1)+'–'+(intakeOffset+shown.length)+' of '+mixed.length.toLocaleString():mixed.length+' '+(mixed.length===1?'download':'downloads');
   $('#addedActions').innerHTML=`
      <span class="intakeCount" aria-live="polite">${count}</span>
      <button id="selectIncomingPage" class="intakeText" ${shown.length<2?'hidden':''}>${paged?'Select page':'Select all'}</button>
      <button id="deselectIncomingAll" class="intakeText" ${selected?'':'hidden'}>Clear</button>
      <details class="intakeMore"><summary>More</summary>
       <div class="intakeExtras">
        <button id="selectReadyPackages" ${valid.length&&intakeType!=='media'?'':'hidden'}>Select pending (${valid.length})</button>
        ${pkg?`<button id="preparePackageSelection">Names, folders & labels</button><button id="packageMoveSelection">Move stored archives…</button><button id="packageRemoveSelection">Remove archives…</button>`:''}
        ${pics?`<button id="clearIncomingSelection">Clear media selection</button><button id="forgetIncomingSelection">Remove media from queue…</button>`:''}
        <button id="showIntakeStorage">Storage settings</button>
       </div></details>
      <button id="addSelectedMedia" class="${pkg?'':'primary'}" ${pics?'':'hidden'}>Add to Media ${pics>1?'· '+pics:''}</button>
      <button id="reviewSelectedPackages" class="primary" ${pkg?'':'hidden'}>Review installation</button>`;
   updatePackageReadiness();
  }
  function change(){syncChecks('#packageGrid');actions()}
  const handlers={
   showIntakeStorage:storage,
   selectReadyPackages:()=>{packageSelection=new Set(valid.map(p=>p.id));change()},
   reviewSelectedPackages:()=>{
    const ok=new Set((packageBook?.items||[]).filter(shelfUsable).map(p=>p.id));
    reviewShelfPackages([...packageSelection].filter(id=>ok.has(id)));
   },
   preparePackageSelection:()=>packagePreferencesDialog([...packageSelection]),
   packageMoveSelection:()=>reviewPackageMove([...packageSelection]),
   packageRemoveSelection:()=>reviewPackageRemove([...packageSelection]),
   selectIncomingPage:()=>{for(const f of shown){if(f.kind==='package')packageSelection.add(f.id);else if(f.available)incomingSelection.add(f.id)}change()},
   deselectIncomingAll:()=>{packageSelection.clear();incomingSelection.clear();change()},
   addSelectedMedia:()=>mediaImportDialog([...incomingSelection]),
   clearIncomingSelection:()=>{incomingSelection.clear();change()},
   forgetIncomingSelection:()=>forgetIncomingDialog([...incomingSelection])
  };
  $('#addedActions').onclick=e=>{
   const button=e.target.closest('button');
   if(button&&Object.hasOwn(handlers,button.id))handlers[button.id]();
  };
  if(paged){
   const turn=n=>{intakeOffset=n;drawPackageDashboard();$('#intakeListing').scrollIntoView({block:'start'})};
   $('#addedPrevious').onclick=()=>turn(Math.max(0,intakeOffset-size));$('#addedNext').onclick=()=>turn(intakeOffset+size);
  }
  actions();bindIntakeType();
  mountRows('#packageGrid',shown,f=>f.kind==='package'?archiveRow(f.info):incomingCard(f),'No matches. Try a different filter.',actions);
 }
 return {open,current:()=>intakeView,draw,listing,switchTab,rememberInstall,mountRows,gridMarkup,syncChecks};
})();
