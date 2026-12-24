'use strict';

// All workshop views use the same shell and same scan. Only the explicit
// check reads the saves and compares asset contents. It creates no plans.
window.Health=(()=>{
 const names={overview:'Library check',folders:'Textures',scenes:'Linked saves',pairs:'Duplicate folders',media:'Media exports'};
 let folderFailure=null;
 const count=(n,label,plural=label+'s')=>cN(n)+' '+(n===1?label:plural);
 const current=()=>wsTab;
 function open(key='overview',path=null){
  if(!Object.hasOwn(names,key))return;
  wsSync();
  wsTab=key;wsQuery='';wsPage=0;wsSelected=path;
  if(path&&key==='scenes')wsSaveKind='all';
  if(page!=='optimise')navigate('optimise','browse',true);
  else companionOptimise();
  window.dispatchEvent(new CustomEvent('workshop-tab',{detail:key}));
  window.scrollTo(0,0);
 }
 function header(){
  const controls=[];
  const game=state.library&&wsTab!=='media',overview=wsTab==='overview';
  const canCheck=!state.scan.running&&!state.scan.cancelled;
  if(game)controls.push('<button id="wsManage">'+cIcon('archive-restore')+' Manage backups</button>');
  if(wsTab==='media')controls.push('<button id="wsOpen">'+cIcon('folder-open')+' Open exported copies</button>');
  if(game&&canCheck&&(wsTab==='folders'||wsTab==='scenes'&&wsLinks)){
   controls.push('<button id="wsMap">'+(wsLinks?'Recheck links':'Check save links')+'</button>');
  }
  if(game&&overview&&canCheck)controls.push('<button class="primary" id="healthCheck">'+cIcon('scan-line')+(wsPairs&&wsLinks?'Check again':'Check library')+'</button>');
  return `<div class="wsHead" id="wsTabs"><h1>${names[wsTab]}</h1><div class="healthActions">${controls.join('')}</div></div>`;
 }
 function bind(){
  if($('#wsManage'))$('#wsManage').onclick=manageBackups;
  if($('#wsOpen'))$('#wsOpen').onclick=()=>attempt(()=>cVariant('folder'));
  if($('#wsMap'))$('#wsMap').onclick=()=>wsMapNow(!!wsLinks);
  if($('#healthCheck'))$('#healthCheck').onclick=check;
 }
 async function check(){
  if(wsBusy)return toast('Finish or stop the running check first.');
  const b=$('#healthCheck');
  if(b){b.disabled=true;b.textContent='Checking…'}
  try{
   await wsBackground('Library check','health',{Generation:state.scan.at},r=>{
    if(r.Generation!==state.scan.at)throw Error('Refresh your library and check again.');
    wsSetLinks(r.Links);
    wsPairs=r.Pairs;
    wsChoices.clear();
    wsPage=0;
    folderFailure=r.FolderWarning?{stamp:wsStamp(),error:r.FolderWarning}:null;
    const message=count(wsLinks.Checked,'save')+' checked · '+(wsPairs?count(wsPairs.length,'repeated folder'):'Folder check incomplete');
    return {inline:true,refresh:true,message,open:()=>open('overview')};
   });
  }finally{if(b?.isConnected){b.disabled=false;b.textContent='Check again'}}
 }
 function storage(assets,saves,media){
  const sections=[['Assets',assets],['Saves',saves],['Media',media]];
  const total=assets+saves+media;
  return `<div class="healthStorage">
   <div class="healthTotal"><strong>${bytes(total)}</strong><span>across indexed files</span></div>
   <div class="healthBand">
    <div class="opBar" aria-hidden="true">${sections.map(([key,n],i)=>n?`<i class="op${i}" style="width:${n*100/total}%"></i>`:'').join('')}</div>
    <div class="opLegend">${sections.map(([key,n],i)=>i===2&&!state.media?'':`<span><i class="op${i}"></i>${key} <strong>${bytes(n)}</strong></span>`).join('')}</div>
   </div>
  </div>`;
 }
 function show(panel){
  if(!state.library&&!state.media){
   panel.innerHTML=cEmpty('Connect your game folder to check its files','Choose a folder');return
  }
  const assets=wsAssets(),media=moduleIndex.get('media')||[];
  const totals=state.scan.bytes;
  const saves=['scenes','collections','poses'].reduce((sum,k)=>sum+(totals[k]||0),0);
  const folders=new Map(),big=[],shared=[],unknown=[],missingArt=[];
  let largeBytes=0,est=0;
  for(const x of assets){
   const parts=x.path.split('/'),key=parts.length<3?'CustomAssets':'CustomAssets/'+parts[1];
   if(!folders.has(key))folders.set(key,{key,name:parts.length<3?'Loose assets':parts[1],bytes:0,files:0});
   const folder=folders.get(key);folder.bytes+=x.size;folder.files++;
   if(ws4k(x)){
    largeBytes+=x.size;big.push(x);
    const ratio=2048/Math.max(x.width,x.height);
    if(!wsProtection(x)&&/albedo|base[_. -]?colou?r|diffuse/i.test(x.name)){
     est+=4*(x.width*x.height-Math.max(1,Math.floor(x.width*ratio))*Math.max(1,Math.floor(x.height*ratio)))
    }
   }
   if(wsLinks){
    const users=wsOwners.get(x.id)?.length||0;
    if(!users)unknown.push(x);
    if(users>1)shared.push(x)
   }
  }
  for(const kind of ['collections','scenes']){
   for(const x of moduleIndex.get(kind)||[])if(!hasPreview(x))missingArt.push(x);
  }
  const top=Array.from(folders.values()).sort((a,b)=>b.bytes-a.bytes);
  const repeated=wsPairs?.reduce((sum,pair)=>sum+pair.Bytes,0);
  const failed=!wsPairs&&folderFailure?.stamp===wsStamp()?folderFailure.error:'';
  const broken=wsLinks?.Issues.filter(x=>x.missing?.length)||[];
  const missed=wsLinks?.Skipped.length||0;
  const warnings=state.scan.warnings||[];
  const findings=[];
  const add=(id,icon,label,summary,warn=false)=>{
   findings.push(`<button id="${id}" class="healthRow${warn?' warn':''}">${cIcon(icon)}<span>${label}</span><b>${summary}</b>${cIcon('chevron-right')}</button>`)
  };
  if(state.library){
   if(wsLinks)add('opLinks','link',missed?'Save links':'Missing links',broken.length?count(broken.length,'save')+(missed?' · '+cN(missed)+' unreadable':''):missed?cN(missed)+' unreadable':wsLinks.Checked?'None found':'No saves',!!wsLinks.Issues.length);
   if(wsPairs)add('opCopies','copy','Duplicate folders',wsPairs.length?count(wsPairs.length,'copy','copies')+' · '+bytes(repeated):'None found');
   if(failed)add('opFolderFailure','circle-alert','Duplicate folders','Incomplete',true);
   if(warnings.length)add('opWarnings','circle-alert','Scan warnings',cN(warnings.length),true);
   add('opBig','image','Textures at 4K or larger',big.length?count(big.length,'file')+' · '+bytes(largeBytes):'None indexed');
   add('opArt','file-image','Saves without previews',count(missingArt.length,'save'));
   if(wsLinks){
    add('opShared','layers','Shared assets',count(shared.length,'file'));
    add('opUnknown','circle-help','No direct links',count(unknown.length,'file'));
   }
  }
  if(state.media&&!state.library)add('opMedia','images','Media exports',count(media.length,'file'));
  const ready=!!wsLinks&&!!wsPairs;
  const checked=wsLinks?count(wsLinks.Checked,'save')+' checked':'';
  const summary=state.library?(ready?
   checked+' · '+(wsLinks.Issues.length?count(wsLinks.Issues.length,'save')+' to review':wsLinks.Checked?'No missing direct links found':'No saves to check')+
    (warnings.length?' · Check scan warnings':''):
   checked&&failed?checked+' · Folder comparison incomplete':
   'Find missing links and duplicate folders. Your files stay in place.'):'Connect a game folder to check saves and assets.';
  const recommendation=wsLinks?.Issues.length?`<button id="healthFirst">Review saves ${cIcon('arrow-right')}</button>`:'';
  const detail=`<details class="healthScope"><summary>What does this cover?</summary>
    <p>Direct links in indexed scenes, collections and poses. Refresh after changing files outside WILMA. Models and other libraries may still use files with no direct links.</p>
    <p>Preview checks cover collections and scenes. Texture counts include PNG and JPEG files at least 4096 pixels on one side.</p>
    <p>Sizes exclude recovery copies and unindexed files. Repeated bytes show identical folder content. Moving a copy to recovery frees no disk space.</p></details>`;
  panel.innerHTML=`<div id="healthSummary" role="status" tabindex="-1">${cIcon(ready?'circle-check':'shield-check')}<span>${summary}</span>${recommendation}</div>
   ${storage(totals.assets||0,saves,totals.media||0)}
   <div class="healthColumns">
    <div><h2>${wsLinks||wsPairs?'Findings':'At a glance'}</h2>${findings.join('')}</div>
    ${top.length?`<div class="healthTop"><h2>Largest asset folders</h2>${top.slice(0,5).map(f=>`<button class="healthFolder" data-opfolder="${esc(f.key)}" title="${esc(f.name)} · ${count(f.files,'file')}"><span>${esc(f.name)}</span><b>${bytes(f.bytes)}</b><i style="width:${100*f.bytes/(top[0].bytes||1)}%"></i></button>`).join('')}
    <button class="healthAll" id="opFolders">Browse ${count(folders.size,'folder')} ${cIcon('arrow-right')}</button></div>`:''}
   </div>
   <div class="healthNotes">
    ${state.library?detail:''}
    <details class="healthExtras"><summary>More tools</summary>
     <div class="inlinebuttons">${cJump('duplicates','Exact duplicates · '+(state.library?'Assets':'Media'),'copy')+cJump('organise','Organise folders','folder-tree')}<button id="opExports">Open exported copies</button>${state.library&&state.media?'<button id="opMedia">Media folders</button>':''}</div>
    </details>
   </div>`;
  const bind=(id,run)=>{const b=panel.querySelector('#'+id);if(b)b.onclick=run};
  bind('opLinks',wsAudit);bind('healthFirst',wsAudit);
  bind('opWarnings',()=>modal('Scan warnings','<p>Some paths were skipped. These results may be incomplete.</p><pre>'+esc(warnings.join('\n'))+'</pre>'));
  bind('opFolderFailure',()=>modal('Folder comparison incomplete','<p>Check this location and refresh before trying again.</p><pre>'+esc(failed)+'</pre>'));
  bind('opCopies',()=>open('pairs'));
  bind('opFolders',()=>open('folders'));
  bind('opMedia',()=>open('media'));
  bind('opExports',()=>attempt(()=>cVariant('folder')));
  bind('opArt',()=>previews(missingArt));
  for(const b of panel.querySelectorAll('[data-opfolder]'))b.onclick=()=>open('folders',b.dataset.opfolder);
  bind('opBig',()=>wsAssetList('Textures at 4K or larger',big,
   'PNG and JPEG files at least 4096 pixels wide or high. '+(est?'A 2K cap could reduce raw RGBA8 memory by about '+bytes(est)+' for likely colour textures. Actual memory and disk savings depend on compression and the game.':'Inspect texture roles before resizing.')));
  bind('opShared',()=>wsAssetList('Shared assets',shared,'Changes affect every linked save. Open a file to see its direct uses.','uses'));
  bind('opUnknown',()=>wsAssetList('No direct links',unknown,'These files may still be in use by models, material files, archives, other libraries or unreadable saves. Do not remove them based on this list.','detail'))
 }
 function previews(items){
  const stamp=wsStamp();
  modal('Saves without previews',`<p>${count(items.length,'scene or collection','scenes or collections')} without a preview. Choose an image to use in WILMA. Game files stay untouched.</p><input type="search" id="opSearch" placeholder="Find a save" aria-label="Find a save"><div id="opList"></div>`);
  const draw=n=>{
   const q=$('#opSearch').value.trim().toLowerCase();
   const found=q?items.filter(x=>x.path.toLowerCase().includes(q)):items;
   cPage('#opList',found,n,18,rows=>rows.map(x=>`<button class="opFolder" data-opthumb="${esc(x.id)}"><span><strong>${esc(x.name)}</strong><small>${esc(x.path)}</small></span><b>Add thumbnail ›</b></button>`).join('')||'<p>No matching saves.</p>',draw)
  };
  $('#opSearch').oninput=()=>draw(0);
  $('#opList').onclick=e=>{
   const id=e.target.closest('[data-opthumb]')?.dataset.opthumb;
   if(!id)return;
   if(stamp!==wsStamp()||state.scan.running||state.scan.cancelled||!byId(id))return toast('The library changed. Review the current list again.');
   thumbnailDialog(id)
  };
  draw(0)
 }
 return {open,current,show,header,bind};
})();

