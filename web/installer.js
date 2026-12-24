'use strict';
let installSession=null,installChoices=new Map(),installUploadXHR=null,installOrigin=null;
const installJobKinds=['backupverify','installundoreview','installprepare','installpreview','installcommit','installundo','packagemove','packageremove'];
const installerNames={backupverify:'Verify backup contents',installundoreview:'Check files before Undo',installprepare:'Read WL content',installpreview:'Prepare installation review',installcommit:'Install content',installundo:'Undo installation',packagemove:'Move stored archives',packageremove:'Remove collected content'};
function installerToolCard(){return `<button class="toolcard installtool" id="installContent">${sectionIcon('packages')}<b>Install content</b><p>Collect WL content, images and videos. Connect an optional Downloads inbox, then install WL content or add files to Media.</p><small>Open incoming content →</small></button>`}
async function installerTask(action,data={}){
 try{const j=await api(action,data);activeJob=j;localStorage.setItem('wl-job',j.id);updateJobBar();openJob();pollJob();return j}
 catch(e){SoundFX.play('error');modal('Could not start this task',`<div class="notice red" role="alert">${esc(e.message)}</div><div class="formactions"><button id="returnInstaller">${installSession?'Back to review':'Back to content'}</button></div>`);$('#returnInstaller').onclick=()=>installSession?drawInstallReview():openInstaller()}
}
function installTargets(pkg){const base=pkg.kind==='scenes'?'MySaves/'+pkg.level:'Collections';return [...new Set([base,pkg.folder,...(pkg.alsoInstalled||[]),installChoices.get(pkg.id)?.folder,...(state.scan.folders[pkg.kind]||[]).filter(f=>f===base||f.startsWith(base+'/'))])].filter(Boolean).sort((a,b)=>a.localeCompare(b))}
function captureInstallChoices(){
 $$('[data-install-folder]').forEach(s=>{const id=s.dataset.installFolder,c=installChoices.get(id)||{};c.folder=s.value;c.policy=$('[data-install-policy="'+id+'"]').value;c.selected=$('[data-install-select="'+id+'"]').checked;installChoices.set(id,c)})
}
async function cancelInstallReview(){const id=installSession?.id;if(id)await attempt(()=>api('installdiscard',{id}));installSession=null;installChoices.clear();if(activeJob&&['installprepare','installpreview'].includes(activeJob.kind)){activeJob=null;localStorage.removeItem('wl-job');updateJobBar()}$('#modal').close()}
function installGroup(p){return installSession?.assessment?.[p.id]?.group||'check'}
function drawInstallReview(){
 const session=installSession;if(!session){openInstaller();return}
 const counts={},groups={new:'New',installed:'Already installed',elsewhere:'Found elsewhere',conflict:'Conflict',missing:'Check links',check:'Review',blocked:'Unavailable'};
 for(const p of session.packages){
  const key=installGroup(p);counts[key]=(counts[key]||0)+1;
  if(!installChoices.has(p.id))installChoices.set(p.id,{folder:p.folder,policy:'add',selected:!p.error&&key==='new'});
 }
 const batch=session.packages.length>1;
 const renderOption=p=>{
  const c=installChoices.get(p.id);
  if(p.error)return `<section class="installPackage unsupported"><b>${esc(p.fileName)}</b><div class="notice red spaced">${esc(p.error)}</div><small>This download will be skipped.</small>${p.checksumError&&p.storedID?`<p class="spaced">The archive may be damaged.</p><button data-trust-package="${esc(p.storedID)}" class="spaced">Review checksum warning…</button>`:''}</section>`;
  const targets=installTargets(p),key=installGroup(p),finding=session.assessment?.[p.id],advice=installAdvice(p,targets);
  const title=p.kind==='scenes'?'Scene · '+p.level:'Prop Collection';
  const warning=p.warnings.filter(w=>!w.startsWith('Referenced file is not included: '));
  return `<section class="installPackage triageRow" data-result="${key}">
   <div class="triageTitle"><label class="checklabel"><input type="checkbox" data-install-select="${p.id}" ${c.selected?'checked':''}><b>${esc(p.name)}</b></label><span>${groups[key]}</span></div>
   <div class="triageChoice">${key==='conflict'?esc(p.fileName)+' · ':esc(title)+' · '}<span>${esc(c.folder+'/'+p.saveName)}</span></div>
   ${finding?.note?`<p class="triageNote">${esc(finding.note)}</p>`:''}
   ${p.alsoInstalled?.length?`<div class="intakeLine triageNote">${p.alsoInstalled.map(esc).join(', ')} <button data-suggest="${esc(p.id)}" data-folder="${esc(p.alsoInstalled[0])}">Use existing location</button></div>`:''}
   <details class="triageDetails" ${!batch||key==='conflict'&&c.selected?'open':''}><summary>Folder and options</summary>
   ${advice}
   <div class="installFields"><label>Save folder<select data-install-folder="${p.id}">${targets.map(f=>`<option value="${esc(f)}" ${f===c.folder?'selected':''}>${esc(f)}</option>`).join('')}</select></label>
   <label>If files differ<select data-install-policy="${p.id}"><option value="add" ${c.policy==='add'?'selected':''}>Stop for review</option>${!p.assetConflicts?`<option value="separate" ${c.policy==='separate'?'selected':''}>Keep both · number the save</option>`:''}<option value="update" ${c.policy==='update'?'selected':''}>Update with backup</option></select></label></div>
   ${p.conflicts.length?`<details class="spaced"><summary>${p.updated} paths with different files</summary><pre>${esc(p.conflicts.join('\n'))}</pre><p>${p.assetConflicts?'Other saves may use these assets. Skip this download if you are unsure.':'Keep both gives the save and preview a new name. Asset paths stay unchanged.'}</p></details>`:''}
   <details class="spaced"><summary>Package details${warning.length?' · '+warning.length+(warning.length===1?' note':' notes'):''}</summary><div class="installPackageTop">
    <div class="installThumb sensitive">${p.hasPreview?`<img src="/api/install/preview?id=${encodeURIComponent(session.id)}&package=${encodeURIComponent(p.id)}" loading="lazy" alt="${esc(p.name)} preview">`:sectionIcon(p.kind)}</div>
    <div class="installPackageFacts"><b>${esc(p.fileName)}</b><small>Save format ${esc(p.version)} · ${p.filesCount} files · ${bytes(p.bytes)}</small>
    <span>${p.characters} characters · ${p.props} props</span><span>${p.new} new · ${p.reused} identical · ${p.updated} different</span></div>
   </div>${warning.length?`<ul>${warning.map(w=>'<li>'+esc(w)+'</li>').join('')}</ul>`:''}</details>
   </details></section>`;
 };
 const summary=Object.keys(groups).filter(key=>counts[key]).map(key=>{
   const terms={new:'new',installed:'already installed',elsewhere:'found elsewhere',conflict:counts[key]===1?'conflict':'conflicts',missing:'with unresolved links',check:'to review',blocked:'unavailable'};
   return '<b>'+counts[key]+'</b> '+terms[key];
 }).join(' &nbsp; · &nbsp; ');
 modal(batch?'Choose what to install':'Installation options',`${packageReadinessMarkup(true)}
  ${batch?`<div class="triageSummary">${summary}</div>
   <p class="smallnote">Based on suggested folders. I’ll recheck your selection before installation.</p>
   <div class="intakeLine triageTools"><button id="readyInstalls" ${counts.new?'':'disabled'}>Select new only</button>
   <button id="clearInstalls">Clear</button><span id="installSelectedCount" role="status"></span></div>`:''}
  <div class="installPackages" id="installOptionRows"></div>
  <details class="triageDetails"><summary>${batch?'Batch options':'Create a subfolder'}</summary>
  <label class="spaced">Subfolder for selected saves<input id="allInstallFolder" placeholder="Characters/Studio A"></label>
  <p class="smallnote">Applies inside Prop Collection or each scene’s world. Asset paths stay unchanged.</p>
  <div class="intakeLine"><button id="applyAllInstallFolders">Apply subfolder</button>
  ${batch&&session.packages.some(p=>p.updated&&!p.assetConflicts)?'<button id="keepBothInstalls">Keep both for save conflicts</button>':''}</div></details>
  <div class="formactions"><button id="cancelInstallReview">Cancel</button><button id="previewInstall" class="primary">Review destinations</button></div>`);
 $('#applyAllInstallFolders').onclick=()=>{captureInstallChoices();const suffix=$('#allInstallFolder').value.trim().replaceAll('\\','/').replace(/^\/+|\/+$/g,'');for(const p of session.packages){const c=installChoices.get(p.id);if(c?.selected&&!p.error)c.folder=(p.kind==='scenes'?'MySaves/'+p.level:'Collections')+(suffix?'/'+suffix:'');}drawInstallReview();};
 const multiSelect=mode=>{
  captureInstallChoices();
  for(const p of session.packages){
   const c=installChoices.get(p.id);if(!c||p.error)continue;
   if(mode==='both'){if(c.selected&&p.updated&&!p.assetConflicts)c.policy='separate';continue}
   c.selected=mode==='new'&&installGroup(p)==='new';if(c.selected)c.folder=p.folder;c.policy='add';
  }
  drawInstallReview()
 };
 $('#readyInstalls')?.addEventListener('click',()=>multiSelect('new'));
 $('#clearInstalls')?.addEventListener('click',()=>multiSelect('none'));
 $('#keepBothInstalls')?.addEventListener('click',()=>multiSelect('both'));
 const validate=()=>{captureInstallChoices();const count=$('#installSelectedCount');if(count)count.textContent=[...installChoices.values()].filter(c=>c.selected).length+' selected';$('#previewInstall').disabled=!canReviewPackages()||![...installChoices.values()].some(c=>c.selected)};
 mountReviewPages('#installOptionRows',session.packages,renderOption,()=>{
  $$('[data-suggest]').forEach(b=>b.onclick=()=>{const sel=$$('[data-install-folder]').find(s=>s.dataset.installFolder===b.dataset.suggest);if(sel){sel.value=b.dataset.folder;sel.closest('.triageDetails').open=true;captureInstallChoices();sel.closest('.triageRow').querySelector('.triageChoice span').textContent=sel.value+'/'+session.packages.find(p=>p.id===sel.dataset.installFolder).saveName;b.textContent='Folder selected';sel.focus()}});
  $$('[data-trust-package]').forEach(b=>b.onclick=()=>retryTrustedPackages([b.dataset.trustPackage]));
  $$('[data-install-select]').forEach(c=>c.onchange=()=>{if(c.checked&&c.closest('[data-result="conflict"]'))c.closest('.triageRow').querySelector('.triageDetails').open=true;validate()});
  $$('[data-install-folder]').forEach(s=>s.onchange=()=>{s.closest('.triageRow').querySelector('.triageChoice span').textContent=s.value+'/'+session.packages.find(p=>p.id===s.dataset.installFolder).saveName;validate()});
  validate();
 },captureInstallChoices);
 $('#cancelInstallReview').onclick=cancelInstallReview;$('#closeModal').onclick=cancelInstallReview;$('#modal').oncancel=e=>{e.preventDefault();cancelInstallReview()};
 $('#previewInstall').onclick=()=>{captureInstallChoices();const choices=[...installChoices].filter(([,c])=>c.selected).map(([id,c])=>({id,folder:c.folder,policy:c.policy}));installerTask('installpreview',{id:session.id,installChoices:choices})}
}
function installationImpact(rows){
 if(!rows?.length)return '';
 return `<div class="notice red spaced"><b>Other content may depend on these assets</b>
 <p>${rows.length.toLocaleString()} direct links, possible links or files that could not be checked. Replacing an asset can change how other creations look. A backup preserves its earlier version.</p>
 <div id="installAffected" class="installDestinations"></div>
 <label class="checklabel"><input type="checkbox" id="installImpactRead"> I reviewed the possible effects on these files.</label></div>`
}
function bindInstallImpact(rows,closed,apply){
 if(rows?.length)mountReviewPages('#installAffected',rows,x=>`<p class="path">${esc(x)}</p>`);
 const update=()=>{const btn=$(apply);if(btn)btn.disabled=!$(closed)?.checked||!!(rows?.length&&!$('#installImpactRead')?.checked)};
 $(closed)?.addEventListener('change',update);
 $('#installImpactRead')?.addEventListener('change',update);
}
function showInstallPlan(r){
 const d=r.install,files=d.added+d.updated,labelChanges=d.labelChanges||0,changed=files+labelChanges;
 const notes=d.packages.flatMap(p=>(p.warnings||[]).filter(w=>!w.toLowerCase().includes("checksum")).map(w=>({note:w,full:p.name+" · "+w})));
 const notices=notes.filter(x=>!x.note.startsWith('Loose save detected.')&&!x.note.startsWith('No paired preview image')).map(x=>x.full);
 const informational=notes.filter(x=>x.note.startsWith('Loose save detected.')||x.note.startsWith('No paired preview image'));
 const missing=notices.some(w=>w.includes("Referenced file"));
 const checksumWarnings=d.packages.flatMap(p=>(p.warnings||[]).filter(w=>w.toLowerCase().includes('checksum')));
 const deps=d.dependencies||[],shared=deps.filter(x=>x.users>1).length,local=deps.filter(x=>x.status==='library').length;
 const labels=p=>catalogFields.filter(([key])=>p.labels?.[key]).map(([key,name])=>name+': '+p.labels[key]).join(' · ');
 const simple=d.packages.length===1&&d.added>0&&d.added<=3&&d.paths?.length===d.added&&!d.updated&&!d.reused&&!labelChanges&&!d.updateImpact?.length&&!notices.length&&!checksumWarnings.length&&!deps.length;
 if(simple){
  const pkg=d.packages[0];
  const type=pkg.kind==='scenes'?'Scenes':'Prop Collection';
  const destination=['Library',type,...pkg.folder.split('/').slice(1)].map(esc).join(' → ');
  modal('Install '+pkg.name+'?',`<div class="simplePlan">
    <strong>${destination}</strong><p class="path">${esc(state.library)}</p>
    <p>${files} new ${files===1?'file':'files'} · ${bytes(d.bytes)} · Nothing will be replaced.</p>
    <div class="installDestinations" id="installFilePaths"></div>
    <div class="intakeLine"><button id="changeInstallOptions">Change folder</button>
    ${informational.length?`<details class="triageDetails"><summary>About this download</summary>${informational.map(x=>'<p>'+esc(x.note)+'</p>').join('')}</details>`:''}</div>
    </div>
    <label class="checklabel spaced"><input type="checkbox" id="installGameClosed"> Wild Life is closed. I’ve checked the destination.</label>
    <div class="formactions"><button id="applyInstall" class="primary" disabled>Install content</button></div>`,{label:'Back to content',run:cancelInstallReview});
  mountReviewPages('#installFilePaths',d.paths,f=>`<p class="path">${esc(f.path)} · ${bytes(f.bytes)}</p>`);
 }else{
 modal(changed?'Review installation':'Already installed',`<div class="notice ${d.updated?'red':''}">${d.updated?'Different files at the reviewed paths will be replaced, with backups of their originals. Shared assets at those paths may be used by other saves.':files?'No existing files will be replaced.':labelChanges?'The files already exist. Only your prepared labels will be applied.':'These files already exist with identical contents. No installation is needed.'}</div>
 <p class="path spaced">${esc(state.library)}</p>
 ${installationImpact(d.updateImpact)}
 ${informational.length?`<details class="spaced"><summary>About ${d.packages.length===1?'this download':'these downloads'} · ${informational.length} ${informational.length===1?'note':'notes'}</summary><ul>${informational.map(x=>'<li>'+esc(x.full)+'</li>').join('')}</ul></details>`:''}
 ${notices.length?`<div class="notice spaced ${missing?'red':''}"><b>${missing?'Check missing dependencies':'Package notes'}</b><ul>${notices.map(w=>'<li>'+esc(w)+'</li>').join('')}</ul>${missing?'These references could not be verified in the selected downloads or your connected library. Parts of the creation may be missing in game.':''}</div>`:''}
 ${checksumWarnings.length?`<details class="notice waiting spaced"><summary>${checksumWarnings.length} accepted CRC warning${checksumWarnings.length===1?'':'s'}</summary><p>You chose to allow these archive warnings. The expected decoded sizes matched. This does not prove the content is undamaged.</p><ul>${checksumWarnings.map(w=>'<li>'+esc(w)+'</li>').join('')}</ul></details>`:''}
 <div class="installSummary spaced"><b>${d.packages.length} download${d.packages.length===1?"":"s"}</b><span>${d.added} new · ${d.updated} updates · ${d.reused} reused${labelChanges?' · '+labelChanges+' saves labelled':''}</span><span>${bytes(d.bytes)} to write${d.updated?' plus original backups':''}</span></div>
 <div class="installDestinations installReviewDestinations" id="installReviewRows" tabindex="0" aria-label="Installation destinations"></div>
 ${deps.length?`<details class="spaced"><summary>${deps.length} direct asset reference${deps.length===1?"":"s"} · ${local} found locally · ${shared} shared in this batch</summary><p class="smallnote">Checks recognised paths in save JSON. Files used indirectly may still be required.</p><div class="installDestinations" id="installDeps"></div></details>`:''}
 ${files?`<details class="spaced"><summary>All file changes · ${files}</summary><div class="installDestinations" id="installFilePaths"></div></details>`:''}
 <div class="inlinebuttons spaced"><button id="changeInstallOptions">Folder and conflict options</button></div>
 ${changed?`<label class="checklabel spaced"><input type="checkbox" id="installGameClosed"> Wild Life is closed. I’ve checked the destination and warnings.</label><div class="formactions"><button id="applyInstall" class="${d.updated?'danger':'primary'}" disabled>${missing?'Install with dependency warnings':d.updated?'Install and back up updates':files?'Install content':'Apply labels'}</button></div>`:'<div class="formactions"><button id="closeAlreadyInstalled">Done</button></div>'}`,{label:'Back to content',run:cancelInstallReview});
 mountReviewPages('#installReviewRows',d.packages,p=>`<p><b>${esc(p.name)}</b><small>${esc(p.folder+'/'+p.saveName)}</small>${labels(p)?`<small>${esc(labels(p))}</small>`:''}</p>`);
 if(files)mountReviewPages('#installFilePaths',d.paths,f=>`<p class="path">${f.update?'Update':'Add'} · ${esc(f.path)} · ${bytes(f.bytes)}</p>`);
 if(deps.length)mountReviewPages('#installDeps',deps,x=>`<p class="path">${esc(x.path)}<small>${esc(({external:'Outside library',missing:'Missing or unreadable',library:'Found locally',supplied:'Included in selection'})[x.status])} · ${x.users} selected save${x.users===1?'':'s'}</small></p>`);
 }
 $('#changeInstallOptions').onclick=drawInstallReview;
 bindInstallImpact(d.updateImpact,'#installGameClosed','#applyInstall');
 $('#applyInstall')?.addEventListener('click',()=>installerTask('installcommit',{id:r.planID}));
 $('#closeAlreadyInstalled')?.addEventListener('click',cancelInstallReview);
}

async function installerResult(j){
 const r=j.result;
 if(j.kind==='installundoreview'){showInstallUndoPlan(r);return}
 if(j.kind==='backupverify'){
  modal('Backup checked',`<div class="notice green">${r.files} file${r.files===1?"":"s"} · ${bytes(r.bytes)} decoded. All checked sizes and CRC values matched.</div><p class="path spaced">${esc(r.name)}</p><p>Verification checks ZIP integrity. It cannot confirm every dependency is present or a save loads in game. Your library was unchanged.</p>`);return
 }
 if(j.kind==='packagemove'||j.kind==='packageremove'){await loadPackages();packageSelection.clear();render();$('#modal').close();packageMessage(j.kind==='packagemove'?'Stored content moved to your content storage folder.':'Content removed from Add content.',false);if(r.warnings?.length)modal('Archives moved',`<div class="notice">${r.warnings.map(esc).join('<br>')}</div>`);return}
 if(j.kind==='installprepare'){installSession=r.session;installSession.assessment=r.assessment||{};installChoices.clear();for(const p of installSession.packages){let target=p.folder;if(installSession.packages.length===1&&target===(p.kind==='scenes'?'MySaves/'+p.level:'Collections')&&installOrigin?.folder&&installOrigin.kind===p.kind&&installTargets(p).includes(installOrigin.folder))target=installOrigin.folder;installChoices.set(p.id,{folder:target,policy:'add',selected:!p.error&&(installSession.packages.length===1||installGroup(p)==='new')});}installOrigin=null;const single=installSession.packages.length===1?installSession.packages[0]:null;
 if(!single||single.error||installGroup(single)==='check'||single.updated>0||single.alsoInstalled?.length||installAdvice(single,installTargets(single))){drawInstallReview();return;}
 await installerTask('installpreview',{id:installSession.id,installChoices:[...installChoices].filter(([,c])=>c.selected).map(([id,c])=>({id,folder:c.folder,policy:c.policy}))});return;}

 if(j.kind==='installpreview'){showInstallPlan(r);return}
 await load();await loadPackages();packageSelection.clear();packageNotice=null;
 if(j.kind==='installcommit'||j.kind==='installundo')Intake.rememberInstall(j.kind==='installcommit'?r:null);
 render();installSession=null;installChoices.clear();
 if(j.kind==='installundo'){modal('Installation undone',`<div class="notice green">The reviewed installation changes were reversed.</div>${r.undoRoot?`<p class="path spaced">Copies of affected files · ${esc(r.undoRoot)}</p>`:''}${r.packageWarning?'<div class="notice">'+esc(r.packageWarning)+'</div>':''}${r.keptAssets?.length?`<div class="notice spaced">${r.keptAssets.length} added asset files were kept because other content may use them or they were changed.</div>`:''}<div class="formactions"><button id="doneInstallation">Done</button></div>`);$('#doneInstallation').onclick=()=>$('#modal').close();return}
 const canUndo=r.recordID&&(r.install.added||r.install.updated||r.install.labelChanges);
 modal('Content installed',`
 ${r.packageWarning?'<div class="notice red">'+esc(r.packageWarning)+'</div>':''}
 <p class="intakeStatus">${cIcon('circle-check')}${r.install.added} new file${r.install.added===1?'':'s'}${r.install.updated?' · '+r.install.updated+' updated with backups':''}${r.install.reused?' · '+r.install.reused+' reused':''}${r.install.labelChanges?' · '+r.install.labelChanges+' saves labelled':''}</p>
 <div class="installDestinations spaced" id="installedContentRows"></div>
 <div class="formactions">
 <button id="installedHistory">History</button>
 <button id="installedHowTo">Find it in Wild Life</button>
 ${canUndo?`<button id="undoInstalledNow">${cIcon('undo-2')} Undo installation</button>`:''}
 <button id="doneInstallation" class="primary">Done</button></div>`);
 $('#undoInstalledNow')?.addEventListener('click',()=>reviewInstallUndo(r.recordID));
 mountReviewPages('#installedContentRows',r.install.packages,p=>`<button data-open-installed="${esc(p.itemID)}" data-kind="${p.kind}" data-folder="${esc(p.folder)}"><b>${esc(p.name)}</b><small>${esc(gameInstallRoute(p))}</small><small>Open in ${p.kind==='scenes'?'Scenes':'Prop Collection'} →</small></button>`,()=>{$$('[data-open-installed]').forEach(b=>b.onclick=()=>{$('#modal').close();navigate(b.dataset.kind);selectFolder(b.dataset.folder);if(byId(b.dataset.openInstalled))detail(b.dataset.openInstalled)})});$('#installedHowTo')?.addEventListener('click',()=>{$('#modal').close();openLearning('basics')});$('#installedHistory').onclick=showInstallHistory;$('#doneInstallation').onclick=()=>$('#modal').close()
}
async function installerFailure(j){
 if(j.kind==='backupverify'||j.kind==='installundoreview'||j.kind==='installundo'){
  modal(installerNames[j.kind]+' stopped',`<div class="notice red" role="alert">${esc(j.error||'Task stopped')}</div><div class="formactions"><button id="installationFailureBack">${j.kind==='backupverify'?'Back to backups':'View installation history'}</button></div>`);
  $('#installationFailureBack').onclick=()=>{$('#modal').close();if(j.kind==='backupverify')navigate('backup');else showInstallHistory()};return
 }
 if(j.kind.startsWith('package')){try{await loadPackages();if(page==='packages')drawPackageDashboard()}catch{}}if(j.kind==='installcommit'){installSession=null;installChoices.clear()}modal((installerNames[j.kind]||'Installation')+(j.status==='cancelled'?' cancelled':' stopped'),`<div class="notice ${j.status==='failed'?'red':''}">${esc(j.error||'Task stopped')}</div><div class="formactions"><button id="retryInstallReview">${installSession?'Back to content':'Choose WL content'}</button><button id="failureInstallHistory">Installation history</button></div>`);$('#retryInstallReview').onclick=()=>installSession?drawInstallReview():openInstaller();$('#failureInstallHistory').onclick=showInstallHistory}
function gameInstallRoute(p){
 const parts=p.folder.split('/').slice(p.kind==='scenes'?2:1);
 return [p.kind==='scenes'?'Scenes · '+p.level:'Prop Collection',...parts,p.saveName].join(' → ')
}
async function showInstallHistory(){
 const rows=await attempt(()=>api('installhistory'));if(!rows)return;
 modal('Installation history',`<label>Search installations<input type="search" id="findInstall" placeholder="Creation, archive, folder or status"></label><p class="smallnote spaced" id="historyCount" role="status"></p><div id="installHistoryPages"></div>`);
 const draw=()=>{
  const text=$('#findInstall').value.trim().toLowerCase();
  const matches=rows.filter(r=>!text||r.status.toLowerCase().includes(text)||r.install.packages.some(p=>[p.name,p.fileName,p.saveName,p.folder].join(' ').toLowerCase().includes(text)));
  $('#historyCount').textContent=matches.length+(matches.length===1?' installation':' installations')+' for this game library';
  $('#installHistoryPages').innerHTML='<div class="installHistory spaced" id="installationLog"></div>';
  mountReviewPages('#installationLog',matches,r=>{
   const d=r.install;
   return `<section class="installPackage"><div class="panelheading"><b>${esc(d.packages[0]?.name||'Installation')}${d.packages.length>1?' + '+(d.packages.length-1):''}</b><span class="pill">${esc(r.status)}</span></div><p>${new Date(r.at).toLocaleString()} · ${d.added} new · ${d.updated} updated · ${d.reused} reused</p>
   <details><summary>Downloads and destinations</summary><pre>${d.packages.map(p=>esc(p.fileName+' → '+gameInstallRoute(p))).join('\n')}</pre></details>
   ${r.error?'<div class="notice red">'+esc(r.error)+'</div>':''}
   ${r.keptAssets?.length?'<details><summary>'+r.keptAssets.length+' assets kept</summary><pre>'+esc(r.keptAssets.join('\n'))+'</pre></details>':''}
   ${d.undoRoot?`<p class="path">Undo copies · ${esc(d.undoRoot)}</p>`:''}
   ${r.status==='complete'&&(d.added+d.updated+(d.labelChanges||0))?`<button data-undo-install="${esc(r.id)}">Review Undo</button>`:''}</section>`;
  },()=>$$('[data-undo-install]').forEach(b=>b.onclick=()=>reviewInstallUndo(b.dataset.undoInstall)))
 };
 $('#findInstall').oninput=draw;draw();
}
function reviewInstallUndo(id){return installerTask('installundoreview',{id})}
function showInstallUndoPlan(r){
 const kept=r.keptAssets||[];
 const library='library';
 modal('Undo this installation?',`<p>${r.paths.length?`${r.paths.length} file${r.paths.length===1?'':'s'} will change in your ${library}.`:''} ${r.labels?`${r.labels} label record${r.labels===1?'':'s'} will revert.`:''}</p>
 ${r.paths.length?`<div class="installDestinations" id="undoInstallPaths"></div>
 <details class="triageDetails"><summary>WILMA will keep recovery copies · ${bytes(r.bytes)}</summary><p class="path">${esc(r.undoRoot)}</p></details>`:''}
 ${installationImpact(r.updateImpact)}
 ${kept.length?`<h3 class="spaced">Keep in place · ${kept.length}</h3><div class="installDestinations" id="undoInstallKept"></div>`:''}
 <label class="checklabel spaced"><input type="checkbox" id="undoInstallClosed"> Wild Life is closed. I reviewed these changes.</label>
 <div class="formactions"><button id="undoInstallNow" class="primary" disabled>Undo installation</button></div>`,{label:'Back to history',run:showInstallHistory});
 if(r.paths.length)mountReviewPages('#undoInstallPaths',r.paths,f=>`<p class="path">${f.update?'Restore earlier version':'Remove from library'} · ${esc(f.path)}</p>`);
 if(kept.length)mountReviewPages('#undoInstallKept',kept,f=>`<p class="path">${esc(f)}</p>`);
 bindInstallImpact(r.updateImpact,'#undoInstallClosed','#undoInstallNow');
 $('#undoInstallNow').onclick=()=>installerTask('installundo',{id:r.recordID,name:r.digest});
}

// Windows Explorer files become File objects. Stream them to the local app;
// app-internal item drags are left to the existing folder handlers.
const installFileInput=document.createElement('input');installFileInput.type='file';installFileInput.id='installFileInput';installFileInput.accept='.wlsave,.zip,.png,.jpg,.jpeg,.gif,.webp,.bmp,.mp4,.webm,.mov,.m4v,.mkv,.avi';installFileInput.multiple=true;installFileInput.hidden=true;document.body.appendChild(installFileInput);installFileInput.onchange=()=>addIncomingFiles(installFileInput.files);
const installDropOverlay=document.createElement('div');installDropOverlay.id='installDropOverlay';installDropOverlay.hidden=true;installDropOverlay.innerHTML='<div><b>Drop content to add it</b><p>WL content, images and videos · choose installation or Media import afterwards</p></div>';document.body.appendChild(installDropOverlay);
let externalDragDepth=0;
const hasExternalFiles=e=>{const types=[...(e.dataTransfer?.types||[])];return types.includes('Files')&&!types.includes('application/x-wilma-items')&&!dragIDs.length};
document.addEventListener('dragenter',e=>{if(!hasExternalFiles(e))return;e.preventDefault();externalDragDepth++;installDropOverlay.hidden=false},true);
document.addEventListener('dragover',e=>{if(!hasExternalFiles(e))return;e.preventDefault();e.stopPropagation();e.dataTransfer.dropEffect='copy';installDropOverlay.hidden=false},true);
document.addEventListener('dragleave',e=>{if(!hasExternalFiles(e))return;externalDragDepth=Math.max(0,externalDragDepth-1);if(!externalDragDepth)installDropOverlay.hidden=true},true);
document.addEventListener('drop',e=>{if(!hasExternalFiles(e))return;e.preventDefault();e.stopPropagation();externalDragDepth=0;installDropOverlay.hidden=true;installOrigin={kind:page,folder};addIncomingFiles(e.dataTransfer.files)},true);
