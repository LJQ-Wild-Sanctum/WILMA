'use strict';
let detectingFolder=false,connectingFolder=false;
function connectionBusy(){
 return detectingFolder||connectingFolder||state.scan.running||state.installBusy||activeJob?.status==='running'||!!state.startupRecovery?.length
}
function updateStartReadiness(){
 for(const b of $$('#startSetup [data-ready],#modal [data-ready]'))b.disabled=!!connectionBusy();
 const link=$('#connectDetectedFolder');
 if(link)link.setAttribute('aria-busy',String(detectingFolder))
}
const releaseStatus={text:'',busy:false,next:'',path:''};
function showRelease(){
 const area=$('#releaseArea');if(!area)return;
 const {text,busy,next,path}=releaseStatus;
 area.innerHTML=`<span>WILMA ${esc(state.version)}</span><button id="checkPublic" title="Check Wild Sanctum for a public release" ${busy?'disabled':''}>${busy?'Working…':'Check for updates'}</button>
 <span role="status" id="portableNote">${esc(text)}</span>${next?`<button class="primary" id="getPublic" ${busy?'disabled':''}>Download ${esc(next)}</button>`:''}${path?'<button id="showPublic">Open downloads</button>':''}`;
 $('#checkPublic').onclick=()=>checkRelease();
 $('#getPublic')?.addEventListener('click',()=>checkRelease(next));
 $('#showPublic')?.addEventListener('click',()=>attempt(()=>api('reveal',{id:'updates'})))
}
async function checkRelease(version=''){
 if(releaseStatus.busy)return;
 Object.assign(releaseStatus,{text:version?'Downloading and verifying…':'Checking Wild Sanctum…',busy:true,next:'',path:''});showRelease();
 try{
  const response=await fetch('/api/public-release'+(version?'?version='+encodeURIComponent(version):''),{method:'POST',headers:{'Content-Type':'application/json'},body:'{}'});
  const data=await response.json();
  if(!response.ok||data.error)throw Error(data.error||'Try again later.');
  if(version){
   releaseStatus.text='Verified ZIP saved separately. Extract to a new folder. '+data.path;
   releaseStatus.path=data.path
  }else if(data.available){
   releaseStatus.text='Public release · '+bytes(data.bytes)+' · separate ZIP';
   releaseStatus.next=data.version
  }else releaseStatus.text='No newer signed update available.'
 }catch(e){releaseStatus.text=e.message||'Unable to check. You can keep working offline.'}
 finally{releaseStatus.busy=false;showRelease()}
}
function miniDashboard(){
 const scan=state.scan;
 if(scan.running)return '';
 if(scan.cancelled)return '<div class="summaryEmpty">Scan stopped. <button data-control="refresh">Scan again</button></div>';
 if(!scan.at)return '<div class="summaryEmpty">Your library summary will appear after the scan.</div>';
 const counts=scan.counts||{},storage=Object.values(scan.bytes||{}).reduce((a,b)=>a+b,0);
 return `<nav class="miniDash" aria-label="Library summary">${Object.entries(cSections).filter(([k])=>k!=='media'||state.media).map(([k,t])=>`<button data-jump="${k}"><strong>${cN(counts[k])}</strong>${esc(t)}</button>`).join('')}<button data-jump="dashboard"><strong>${bytes(storage)}</strong>Dashboard ${cIcon('arrow-right')}</button></nav>`
}
function renderStartHere(){
 prepareContentTutorial();$('#pageActions').innerHTML='';
 const connected=!!state.library;
 const allLinks=launcherRows().map((r,i)=>({r,i})).filter(({r})=>r.target).sort((a,b)=>Number(!!b.r.sidebar)-Number(!!a.r.sidebar));
 const launch=allLinks.slice(0,5);
 $('#content').innerHTML=`<section class="greeting" id="startSetup">
 <div class="greetingCopy"><h1>${connected?'Welcome back.':'Hi, I’m Wilma.'}</h1>
 ${connected?`<div class="linkedPath"><span title="${esc(state.library)}">${cIcon('folder')}${esc(state.library)}</span><button id="switchFolder" data-ready>Change</button></div>
 <div class="welcomeActions"><button id="startOpenIncoming" class="primary">Add content ${cIcon('arrow-right')}</button><button data-jump="home">${sectionIcon('library')}Browse library</button></div>`:
 `<p>Connect your <strong>SandboxSaveGames</strong> folder to find your Wild Life creations and install new ones.</p>
 <div class="welcomeActions"><button id="connectDetectedFolder" class="primary" data-ready>Connect automatically</button>
 <button id="chooseGameFolderManually" data-ready>Choose manually</button></div>`}
 <div id="setupError" role="alert" hidden></div></div>
 <div class="welcomeArt" aria-hidden="true"><img alt="" src="/${connected?'wilma-good-job2':'wilma-hello'}.webp"></div></section>
 <div class="homeBase">${connected?miniDashboard():''}
 <section class="quickDock" aria-label="Quick launch"><h2>Quick launch</h2>
 ${launch.map(({r,i})=>`<button data-launch-entry="${i}" title="${esc(r.target)}">${shortcutIconMarkup(r.icon,r.name,r.kind)}<span>${esc(r.name)}</span></button>`).join('')}
 <button id="startLessons">${cIcon('graduation-cap')}First steps</button><button id="startMediaLibraries">${sectionIcon('media')}${state.media?'Media':'Connect media'}</button>
 ${allLinks.length>5?'<button id="moreQuick">All shortcuts</button>':''}
 <button id="manageQuick" title="Configure game, app and community shortcuts">${cIcon('plus')}${launch.length?'Edit shortcuts':'Add shortcut'}</button></section>
 <div id="releaseArea"></div></div>`;
 $('#connectDetectedFolder')?.addEventListener('click',findLibrary);
 $('#switchFolder')?.addEventListener('click',()=>{
  modal('Change save folder',`<p>Connected to <strong>${esc(state.library)}</strong></p><div class="formactions"><button id="chooseGameFolderManually" data-ready>Choose manually</button><button class="primary" id="connectDetectedFolder" data-ready>Connect automatically</button></div>`);
  $('#chooseGameFolderManually').onclick=()=>manualLibrary();
  $('#connectDetectedFolder').onclick=findLibrary;
 });
 $('#startOpenIncoming')?.addEventListener('click',()=>{navigate('packages');Intake.open('added')});
 $('#chooseGameFolderManually')?.addEventListener('click',()=>manualLibrary());
 $('#startMediaLibraries').onclick=()=>state.media?navigate('media'):mediaLibrariesDialog();
 $('#startLessons').onclick=()=>openLearning('basics');
 $('#manageQuick').onclick=openShortcutSettings;
 $('#moreQuick')?.addEventListener('click',showLaunchers);
 bindLaunchButtons($('.quickDock'));showRelease();updateStartReadiness()
}
async function findLibrary(){
 if(connectionBusy())return;
 const host=$('#startSetup'),trigger=$('#connectDetectedFolder'),issue=$('#setupError');
 issue.hidden=true;detectingFolder=true;updateStartReadiness();
 try{
  const resp=await fetch('/api/detect-library'),info=await resp.json();
  if(!host?.isConnected||!trigger.isConnected||trigger.closest('dialog:not([open])'))return;
  if(!resp.ok||!info.found){manualLibrary('',info.error||info.message||'Choose your save folder.');return}
  manualLibrary(info.path)
 }catch(e){if(host.isConnected){issue.textContent='I couldn’t check the usual location. Choose your folder manually.';issue.hidden=false}}
 finally{detectingFolder=false;updateStartReadiness()}
}
function manualLibrary(path='',reason=''){
 const auto=!!path;
 modal(auto?'Found your Wild Life folder':'Choose your save folder',`
 ${auto?`<p>${esc(path)}</p><button id="insteadManual">Choose manually</button>`:`
 <p>${esc(reason||'Choose SandboxSaveGames, the folder that holds MySaves and Collections.')}</p>
 <label class="fields spaced">Save folder<div class="fieldrow"><input id="startLibraryPath" placeholder="Select SandboxSaveGames"><button id="startBrowseLibrary">Browse…</button></div></label>
 <details class="spaced"><summary>Usual Windows location</summary><code>%LOCALAPPDATA%\\WildLifeC\\Saved\\SandboxSaveGames</code></details>`}
 <p class="spaced">Connecting scans your files. Before making changes, close Wild Life and back up your saves.</p>
 <p class="formIssue spaced" role="alert" hidden></p>
 <div class="formactions"><button id="cancelConnect">Cancel</button><button id="startConnectLibrary" class="primary" disabled>Connect & scan</button></div>`);
 const input=$('#startLibraryPath'),submit=$('#startConnectLibrary'),issue=$('#modal .formIssue'),browse=$('#startBrowseLibrary');
 const value=()=>path||input?.value.trim();
 const sync=()=>submit.disabled=!value()||!!state.scan.running||connectingFolder;
 if(input)input.oninput=sync;
 const fail=e=>{issue.textContent=e.message;issue.hidden=false};
 $('#cancelConnect').onclick=()=>$('#modal').close();
 if(auto)$('#insteadManual').onclick=()=>manualLibrary();
 if(browse)browse.onclick=async()=>{try{const r=await api('pick');if(r.path){input.value=r.path;sync()}}catch(e){fail(e)}};
 submit.onclick=async()=>{
  if(connectionBusy())return;
  connectingFolder=true;sync();updateStartReadiness();
  if(browse)browse.disabled=true;
  try{
   await api('connect',{kind:'library',path:value()});await load();
   if(submit.isConnected&&$('#modal').open)$('#modal').close();
   if(page==='overview')navigate('overview');else render()
  }catch(e){fail(e)}finally{connectingFolder=false;if(browse)browse.disabled=false;sync();updateStartReadiness()}
 };
 sync()
}
