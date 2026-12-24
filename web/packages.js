 'use strict';
let packageBook=null,packageSelection=new Set(),packageSearch='',packageFilter='all',packageNotice=null,packageTransfer=null,packageLoadSerial=0,packageTransferCancelled=false;
function openInstaller(){if($('#modal').open)$('#modal').close();navigate('packages')}
function chooseInstallFiles(){installOrigin={kind:page,folder};const input=$('#installFileInput');input.value='';input.click()}
async function loadPackages(){const r=await fetch('/api/packages');const b=await r.json();if(!r.ok)throw Error(b.error||'Could not load collected content');packageBook=b;const ids=new Set(b.items.map(p=>p.id));packageSelection=new Set([...packageSelection].filter(id=>ids.has(id)));return b}
const shelfInstalled=p=>p.installRecord&&p.installedRoot===state.library;
const shelfUsable=p=>p.available&&(!p.error||p.checksumError&&p.allowChecksum);
function packageReadinessMarkup(compact=false){
 let title,description,status='green',icon='✓';
 if(state.startupRecovery?.length){title='Resolve interrupted changes first';description='Open Activity & undo for details.';status='waiting';icon='!'}
 else if(!state.library){title='Connect your library';description='Choose SandboxSaveGames before installing. You can add files now.';status='waiting';icon='↗'}
 else if(state.scan.running){title='Reading your library · '+(state.scan.progress||0).toLocaleString()+' files read';description=(state.scan.phase||'Checking folders')+'. Unchanged image details are reused. You can collect content now; installation is available when this finishes.';status='waiting';icon='<span class="spinner"></span>'}
 else if(state.installBusy||activeJob?.status==='running'){title='A task is running';description='You can keep collecting content. Finish the current task or cancel it before starting an installation.';status='waiting';icon='<span class="spinner"></span>'}
 else if(installUploadXHR||incomingAddRunning){title='Collecting your content';description='Content copies and previews are being added. Choose what to install when collection finishes.';status='waiting';icon='<span class="spinner"></span>'}
 else{title='Library ready for installation';description='Select downloads, optionally prepare their names and folders, then choose Install selected.'}
 // Progress for scanning, active jobs and uploading already appears once above
 // the list. Only repeat a blocking state inside a modal that covers that bar.
 if(status==='green'||(!compact&&!!state.library&&!state.startupRecovery?.length))return `<div data-package-readiness class="${compact?'compact':''}" hidden></div>`;
 return `<div data-package-readiness class="packageReadiness notice ${status} ${compact?'compact':''}" role="status" aria-live="polite"><span class="readinessIcon">${icon}</span><div><b>${esc(title)}</b><p>${esc(description)}</p></div>${!state.library?'<button data-connect-packages>Connect library</button>':''}</div>`
}
function canReviewPackages(){return !!state.library&&!state.startupRecovery?.length&&!state.scan.running&&!state.installBusy&&activeJob?.status!=='running'&&!installUploadXHR&&!incomingAddRunning}
function updatePackageReadiness(){
 $$('[data-package-readiness]').forEach(el=>{el.outerHTML=packageReadinessMarkup(el.classList.contains('compact'))});
 $$('[data-connect-packages]').forEach(b=>b.onclick=()=>{if($('#modal').open)$('#modal').close();navigate('overview')});
 const ready=canReviewPackages();
 const button=$('#reviewSelectedPackages');
 if(button){
  const selectedPackages=packageSelection.size?(packageBook?.items||[]).filter(p=>packageSelection.has(p.id)):[];
  const count=selectedPackages.filter(shelfUsable).length;
  button.disabled=!ready||!count;
  button.textContent=count===1&&selectedPackages.length===1?'Review installation':count?'Review '+count+(count===1?' download':' downloads'):'No valid downloads';
  button.hidden=!selectedPackages.length;
 }
 $('#installThisPackage')?.toggleAttribute('disabled',!ready||$('#installThisPackage').dataset.usable!=='1');
 if($('#previewInstall'))$('#previewInstall').disabled=!ready||![...installChoices.values()].some(c=>c.selected);
 updateInboxReadiness();
}
function packageMessage(message,error=false){packageNotice={message,error};const el=$('#packageNotice');if(el){el.hidden=false;el.className='notice spaced '+(error?'red':'green');el.textContent=message;el.setAttribute('role',error?'alert':'status')}}
async function packageAction(fn){try{return await fn()}catch(e){packageMessage(e.message,true)}}
function packageDashboard(){drawPackageDashboard();const serial=++packageLoadSerial;Promise.all([loadPackages(),loadIncomingAdded()]).then(()=>{if(page==='packages'&&serial===packageLoadSerial){drawPackageDashboard();if(intakeView==='downloads')refreshDownloads()}}).catch(e=>packageMessage(e.message,true))}
function packageBadge(p){if(!p.available)return 'Archive missing or changed';if(p.checksumError&&!p.allowChecksum)return 'Checksum warning · review options';if(p.error&&!(p.checksumError&&p.allowChecksum))return 'Unsupported WL content';if(shelfInstalled(p))return 'Installed';if(p.installRecord)return 'Installed in another library';return 'Ready to review'}
function packageThumb(p){return p.hasPreview?`<img src="/api/packages/preview?id=${encodeURIComponent(p.id)}" loading="lazy" alt="${esc(p.name)} preview">`:`<div class="packageMissing">${sectionIcon(p.kind||'packages')}<small>No content preview</small></div>`}
function visiblePackages(){return(packageBook?.items||[]).filter(p=>(!packageSearch||(p.name+' '+p.fileName+' '+p.level).toLowerCase().includes(packageSearch.toLowerCase()))&&(packageFilter==='all'||packageFilter==='pending'&&!shelfInstalled(p)&&shelfUsable(p)||packageFilter==='installed'&&shelfInstalled(p)||packageFilter==='problem'&&!shelfUsable(p))).sort((a,b)=>b.added.localeCompare(a.added))}
function drawPackageDashboard(){
 if(page!=='packages')return;
 if(intakeView==='downloads'){drawDownloadsInbox();return}
 Intake.draw();
}
function drawPackageTransfer(){const el=$('#packageTransfer');if(!el)return;el.hidden=!packageTransfer;if(!packageTransfer)return;el.innerHTML=`<div class="panelheading"><b>${packageTransfer.label}</b><button id="cancelPackageTransfer">Cancel collection</button></div><progress max="${packageTransfer.total||1}" value="${packageTransfer.done||0}"></progress><p class="smallnote">${esc(packageTransfer.message)}</p>`;$('#cancelPackageTransfer').onclick=()=>{packageTransferCancelled=true;installUploadXHR?.abort()}}
async function uploadInstallFiles(incoming){
 const files=[...incoming];if(!files.length)return;
 if(installUploadXHR){if(page!=='packages')openInstaller();packageMessage('A collection is already running. These files were not added; drop them again when it finishes.',true);return}
 intakeView='added';packageSearch='';intakeType='all';packageFilter='all';intakeOffset=0;packageNotice=null;openInstaller();
 if(files.some(f=>!(/\.(wlsave|zip)$/i).test(f.name))){packageMessage('Choose .wlsave or .zip content files.',true);return}
 if(!incomingAddRunning)packageTransferCancelled=false;
 const xhr=new XMLHttpRequest();installUploadXHR=xhr;packageTransfer={label:'Collecting '+files.length+' content files',done:0,total:1,message:'Making archive copies. Nothing is being installed.'};drawPackageTransfer();updatePackageReadiness();
 const form=new FormData();files.forEach(f=>form.append('packages',f,f.name));
 try{
  const r=await new Promise((resolve,reject)=>{
   xhr.open('POST','/api/packages/upload');xhr.timeout=0;
   xhr.upload.onprogress=e=>{packageTransfer={label:'Collecting '+files.length+' content files',done:e.loaded,total:e.total||e.loaded||1,message:e.lengthComputable&&e.loaded===e.total?'Reading content names and previews…':bytes(e.loaded)+(e.lengthComputable?' / '+bytes(e.total):'')+' copied'};drawPackageTransfer()};
   xhr.onload=()=>{let b;try{b=JSON.parse(xhr.responseText)}catch{reject(Error('Could not read the collection result. Reopen this section to check completed packages.'));return}xhr.status>=200&&xhr.status<300?resolve(b):reject(Error(b.error||'Could not collect content'))};
   xhr.onerror=()=>reject(Error('Could not add these content files. Try again.'));
   xhr.ontimeout=()=>reject(Error('Collection took too long. Try a smaller batch. Completed content files stay in Add content.'));
   xhr.onabort=()=>reject(Error('Collection cancelled. Any completed content files stay in Add content. Nothing was installed.'));
   xhr.send(form)
  });
  installUploadXHR=null;packageTransfer=null;await loadPackages();const ready=new Set(packageBook.items.filter(shelfUsable).map(p=>p.id));packageSelection=new Set(r.ids.filter(id=>ready.has(id)));if(page==='packages')drawPackageDashboard();
  if(r.reused)packageMessage('Already in your queue · '+r.reused+'. Review to check your library.');
  updatePackageReadiness();return r;
 }catch(e){installUploadXHR=null;packageTransfer=null;try{await loadPackages()}catch{}if(page==='packages')drawPackageDashboard();packageMessage(e.message,true)}
 updatePackageReadiness()
 return null;
}
async function reviewShelfPackages(ids){
 if(!canReviewPackages()){modal('Installation is waiting',packageReadinessMarkup(true),{label:'Back to content',run:openInstaller});updatePackageReadiness();return}
 if(installSession){try{await api('installdiscard',{id:installSession.id});installSession=null;installChoices.clear()}catch(e){toast(e.message,true);return}}
 await installerTask('packageinstall',{ids})
}
function showStoredPackage(id){
 const p=packageBook?.items.find(p=>p.id===id);if(!p)return;
 modal(p.name,`${packageReadinessMarkup(true)}<div class="storedPackageDetail spaced"><div class="storedPackagePreview sensitive">${packageThumb(p)}</div><div><span class="packageBadge">${packageBadge(p)}</span><h3>${esc(p.fileName)}</h3>${p.kind?`<p>${p.kind==='scenes'?'Scene · '+esc(p.level):'Prop Collection'} · Save format ${esc(p.version)}</p><p>${p.characters} characters · ${p.props} props</p><p>${p.filesCount} files · ${bytes(p.bytes)} expanded</p>`:''}<p>${bytes(p.size)} archive</p><small>Collected ${new Date(p.added).toLocaleString()}</small></div></div>${p.error?'<div class="notice red spaced" role="alert">'+esc(p.error)+'</div>':''}${!p.available?'<div class="notice red spaced">The stored archive moved or changed. Add it again from Explorer to make it available.</div>':''}<details class="spaced"><summary>Stored archive location</summary><pre>${esc(p.path)}</pre></details><p class="smallnote spaced">The installation review verifies all content files and checks existing game content. Large content files can take longer to prepare.</p><div class="formactions"><button id="revealStoredPackage">Show archive folder</button><button id="removeStoredPackage">Remove…</button><button id="installThisPackage" data-usable="${shelfUsable(p)?'1':'0'}" class="primary">${shelfInstalled(p)?'Review / reinstall':'Review installation'}</button></div>`,{label:'Back to content',run:openInstaller});
 $('#revealStoredPackage').onclick=()=>attempt(()=>api('packagereveal',{id}));$('#removeStoredPackage').onclick=()=>reviewPackageRemove([id]);$('#installThisPackage').onclick=()=>reviewShelfPackages([id]);updatePackageReadiness()
}
function reviewPackageMove(ids){
 const rows=(packageBook?.items||[]).filter(p=>ids.includes(p.id));
 modal('Move stored archives',`<p>Move ${rows.length} collected archives into the folder below. The app verifies the copies and keeps matching filenames with numbered names.</p><pre>${esc(packageBook?.folder)}</pre><p>Explorer originals and installed game content keep their current locations.</p><div class="formactions"><button id="moveStoredArchives" class="primary">Move ${rows.length} archives</button></div>`,{label:'Back to content',run:openInstaller});
 $('#moveStoredArchives').onclick=()=>installerTask('packagemove',{ids})
}
function reviewPackageRemove(ids){
 const rows=(packageBook?.items||[]).filter(p=>ids.includes(p.id));
 modal('Remove collected content',`<p>Remove ${rows.length} content files from this grid. Installed game content is unaffected.</p><pre>${rows.map(p=>esc(p.path)).join('\n')}</pre><label class="checklabel spaced"><input type="checkbox" id="deleteStoredArchives"> Also permanently delete these stored archive copies.</label><div id="packageDeleteConfirm" hidden class="spaced"><div class="notice red">This deletes the stored archives forever. Your originals in Explorer are unaffected.</div><label class="spaced">Type DELETE to confirm<input id="confirmArchiveDelete" autocomplete="off"></label></div><div class="formactions"><button id="removeStoredArchives">Remove from grid</button></div>`,{label:'Back to content',run:openInstaller});
 const validate=()=>{const del=$('#deleteStoredArchives').checked;$('#packageDeleteConfirm').hidden=!del;$('#removeStoredArchives').textContent=del?'Delete archives & remove':'Remove from grid';$('#removeStoredArchives').className=del?'danger':'primary';$('#removeStoredArchives').disabled=del&&$('#confirmArchiveDelete').value!=='DELETE'};
 $('#deleteStoredArchives').onchange=validate;$('#confirmArchiveDelete').oninput=validate;$('#removeStoredArchives').onclick=()=>installerTask('packageremove',{ids,assets:$('#deleteStoredArchives').checked});validate()
}
