'use strict';

// The save sheet reads one file at a time. Full library and historical
// comparisons require separate, deliberate actions. Never infer authorship.
const CreationInspector = (() => {
 const kindName = {collections:'Prop Collection',poses:'Pose or expression',scenes:'Scene'};
 const countLabels = {customMaterials:'Custom materials',characters:'Characters',props:'Props',poses:'Poses',sexScenes:'Scene sequences',poseSettings:'Pose settings',controlTransforms:'Control transforms',levelOptions:'World options',level:'World'};
 const num = n=>n.toLocaleString();
 const count = (n,one,many=one+'s')=>num(n)+' '+(n===1?one:many);
 const joined = entries=>entries.filter(Boolean).map(esc).join(' · ');
 const hasLinks = (x,rows)=>wsLinks&&wsAt===wsStamp()&&!wsLinks.Skipped.includes(x.path)&&rows.every(a=>wsOwners.get(a.id)?.includes(x.id));
 const sourceText = result=>{
  const warn = result.incomplete?' Some records could not be checked.':'';
  if(result.changed)return 'This save differs from the last recorded installation at this location.'+warn;
  if(!result.packages?.length)return 'No matching installation found at this location.'+warn;
  const names=result.packages.slice(0,4).join(', ')+(result.packages.length>4?' and '+num(result.packages.length-4)+' more':'');
  return 'Save matches '+names+' · installed '+date(result.when)+'.'+warn;
 };
 function mainInfo(x){
  const m=x.meta;
  const label=joined([kindName[x.kind],m.creator&&'by '+m.creator,m.favorite&&'Favourite']);
  const group=joined([m.versionName||m.project,m.checkpoint]);
  const thumb=privateMode||!hasPreview(x)?`<div class="creationEmpty">${cIcon(privateMode?'eye-off':'image')}<span>${privateMode?'Previews hidden':'No preview'}</span></div>`:`<img src="${previewURL(x)}" alt="${esc(x.name)}">`;
  return `<div class="creationIdentity">
    <div class="creationImage">${thumb}<button id="detailThumbnail">${cIcon('image')} ${x.thumbnail?'Change thumbnail':'Add thumbnail'}</button></div>
    <div class="creationAbout">
     <strong>${label}</strong>
     ${group?`<span class="creationVersion">${group}</span>`:''}
     <span>${esc(x.path)}</span>
     <small>${bytes(x.size)} · Modified ${date(x.modified)}</small>
     <div id="creationSummary"></div>
     <div class="creationActions"><button id="detailManage">${cIcon('wrench')} File tools</button><button id="revealItem">${cIcon('folder-open')} Show in Explorer</button></div>
    </div>
   </div>`;
 }
 function annotations(x){
  const m=x.meta;
  const labels=joined([m.category,m.subcategory,m.theme,m.status,m.tags]);
  return `<details id="creationLabels"><summary>Labels &amp; notes</summary>
   <div class="creationEdit">
   <label class="checklabel"><input type="checkbox" id="favorite" ${m.favorite?'checked':''}> Favourite</label>
   ${x.kind==='scenes'?`<div class="fields"><label>Version group<input id="project" value="${esc(m.project)}"></label><label>Checkpoint<input id="checkpoint" value="${esc(m.checkpoint)}" placeholder="Lighting final"></label></div>`:''}
   ${classificationFields('detailClass',m)}
   <div class="fields"><label>Labels, separated by commas<input id="tags" value="${esc(m.tags)}"></label><label>Notes<textarea id="notes">${esc(m.notes)}</textarea></label></div>
   ${suggestedOrganisationLabelsMarkup()}
   <div class="formactions"><button id="saveMeta" class="primary">Save changes</button></div></div></details>
   ${labels||m.notes?`<div class="creationCaption">${labels?`<p>${labels}</p>`:''}${m.notes?`<p>${esc(m.notes)}</p>`:''}</div>`:''}`;
 }
 function summary(d){
  const data = Object.entries(d.summary||{}).filter(([,v])=>v!==0);
  if(!data.length)return '';
  const row=([k,v])=>`<span>${esc(countLabels[k]||k)} <b>${typeof v==='number'?num(v):esc(v)}</b></span>`;
  return `<div>${data.slice(0,4).map(row).join('')}</div>${data.length>4?`<details><summary>More contents</summary><div>${data.slice(4).map(row).join('')}</div></details>`:''}`;
 }
 function show(id,back=null){
  const x=byId(id);
  if(!x)return;
  const stamp=wsStamp(),at=state.scan.at,revision=state.revision;
  const ctrl=new AbortController();
  modal(x.name,`<div id="creationSheet">
   ${mainInfo(x)}
   <div id="creationStatus" role="alert" hidden></div>
   <div id="saveContents"></div>
   <div class="creationTrace"><button id="creationSource">${cIcon('history')} Check installation history</button><span id="creationOrigin" role="status"></span></div>
   ${annotations(x)}
   </div>`,back);
  const dialog=$('#modal'),sheet=$('#creationSheet'),slot=$('#saveContents');
  const valid=()=>dialog.open&&sheet.isConnected&&stamp===wsStamp()&&revision===state.revision&&!state.scan.running&&!state.scan.cancelled;
  const problem=message=>{
   if(!sheet.isConnected||!dialog.open)return;
   const el=$('#creationStatus');el.hidden=false;el.textContent=message;
   el.scrollIntoView({block:'center'});
  };
  const requireCurrent=()=>{
   if(valid())return true;
   problem('The library changed. Refresh and reopen this save.');
   return false;
  };
  const guard=fn=>async()=>{
   if(!requireCurrent())return;
   try{await fn()}catch(err){if(!ctrl.signal.aborted)problem(err.message)}
  };
  // The dialog is reused for other tools. Replacing it must cancel pending
  // reads even when the native close event is not emitted.
  const watcher=new MutationObserver(()=>{if(!sheet.isConnected||!dialog.open){ctrl.abort();watcher.disconnect()}});
  watcher.observe(dialog,{attributes:true,attributeFilter:['open'],childList:true,subtree:true});
  const read=async(source=false)=>{
   const q=new URLSearchParams({id,at,source:source?'1':'0'});
   const reply=await fetch('/api/creation?'+q,{signal:ctrl.signal});
   const data=await reply.json();
   if(!reply.ok)throw Error(data.error||'Unable to inspect this save.');
   return data;
  };
  const again=()=>{
   if(stamp!==wsStamp()||!byId(id)){dialog.close();toast('Refresh and reopen this save.',true);return}
   detail(id,back)
  };
  const backHere={label:'Back to save',run:again};
  $('#detailThumbnail').onclick=guard(()=>thumbnailDialog(id));
  $('.creationImage img')?.addEventListener('error',e=>{e.target.replaceWith(document.createTextNode('Preview unavailable'))});
  $('#detailManage').onclick=guard(()=>manageItem(id));
  $('#revealItem').onclick=guard(()=>api('reveal',{id}));
  const trace=$('#creationSource'),origin=$('#creationOrigin');
  trace.onclick=guard(async()=>{
   trace.disabled=true;origin.textContent='Checking installation history…';
   try{
    const r=await read(true);
    if(!requireCurrent())return;
    origin.textContent=sourceText(r);
    trace.hidden=true;
   }catch(e){trace.disabled=false;origin.textContent='';throw e}
  });
  const save=$('#saveMeta');
  save.onclick=guard(async()=>{
   save.disabled=true;
   const meta={...x.meta,...captureClassification('detailClass'),tags:$('#tags').value,notes:$('#notes').value,
    project:$('#project')?.value??x.meta.project,checkpoint:$('#checkpoint')?.value??x.meta.checkpoint,favorite:$('#favorite').checked};
   try{
    await api('metadata',{id,meta,generation:at});
    await load();render();
    if(sheet.isConnected&&dialog.open){if(back)back.run();else dialog.close()}
    toast('Saved.');
   }finally{save.disabled=false}
  });
  enhanceCatalogInputs();
  bindSuggestedOrganisationLabels('tags');
  const inspect=guard(async()=>{
   slot.innerHTML='<span role="status">Reading this save…</span>';
   let d;
   try{d=await read()}finally{slot.replaceChildren()}
   if(!requireCurrent())return;
   if(d.parseError){slot.innerHTML=`<strong>Unable to read this save</strong><p>${esc(d.parseError)}</p>`;return}
   $('#creationSummary').innerHTML=summary(d);
   drawLinks(d)
  });
  if(x.size>4*1024*1024){
   slot.innerHTML='<button id="readContents">Read contents & check links</button>';
   $('#readContents').onclick=inspect;
  }else if(!state.scan.running&&!state.scan.cancelled){inspect()}
  else{slot.textContent='Reopen this save after a full refresh to check links.'}


  function drawLinks(d){
   wsSync();
   const linked=[...new Set(d.available.map(a=>a.id))].map(byId).filter(Boolean).sort((a,b)=>b.size-a.size||naturalNameCompare(a.path,b.path));
   const mapped=hasLinks(x,linked);
   const otherUsers=a=>mapped?(wsOwners.get(a.id)||[]).filter(v=>v!==x.id):[];
   const shared=mapped?linked.filter(a=>wsOwners.get(a.id)?.length>1):[];
   const volume=linked.reduce((n,a)=>n+a.size,0);
   const missing=d.missing;
   const memo=`<p class="creationScope">Direct links in indexed saves only. Models and materials can use other files. Shared files count once here.</p>`;
   slot.innerHTML=`<div class="creationLinksTop">
    <div><h3>${linked.length?count(linked.length,'linked asset')+' · '+bytes(volume):missing.length?'Check these files':'No linked assets found'}</h3>
    ${mapped&&linked.length?`<span>${num(shared.length)} shared with other saves${wsLinks.Skipped.length?' · '+count(wsLinks.Skipped.length,'save')+' unreadable':''}</span>`:''}</div>
    ${linked.length?mapped?'<button id="creationReview" class="primary">Review in Optimise '+cIcon('arrow-right')+'</button>':'<button id="creationMap" class="primary">'+cIcon('network')+' Check shared use</button>':''}
   </div>
   <div id="creationMapProgress" role="status" hidden></div>
   ${missing.length?`<div class="creationAlert">
     <strong>${cIcon('circle-alert')} ${count(missing.length,'file')} missing from the index</strong>
     <div id="creationMissing"></div><p>If something looks wrong in the game, restore the original files to these locations and refresh.</p>
    </div>`:''}
   ${linked.length?`<details id="creationFiles" ${mapped&&shared.length?'open':''}><summary>View linked files</summary>
     <div id="creationAssetList"></div>${memo}</details>`:!missing.length?'<p class="creationScope">This save may use built-in content or files inside other models.</p>':''}
   ${d.sourcePaths?.length?`<details><summary>Original import paths · ${num(d.sourcePaths.length)}</summary><p>These paths may come from another PC. They are separate from missing library files.</p><div id="creationAbsolute"></div></details>`:''}`;

   const paths=(where,rows,prefix='')=>paged(where,rows,v=>`<div>${esc(prefix+v)}</div>`);
   if(missing.length)paths('#creationMissing',missing,'CustomAssets/');
   if(d.sourcePaths?.length)paths('#creationAbsolute',d.sourcePaths);
   if(!linked.length)return;
   const list=$('#creationAssetList');
   paged('#creationAssetList',linked,a=>{
    const others=mapped?wsOwners.get(a.id).length-1:0;
    return `<div class="creationAsset">
     <button class="creationPath" data-creation-asset="${esc(a.id)}">${esc(a.path.replace(/^CustomAssets\//,''))}</button>
     <span>${bytes(a.size)}</span>
     ${others?`<button data-creation-owners="${esc(a.id)}" aria-label="Show other saves using ${esc(a.path)}">${count(others,'other save')}</button>`:''}
     <button data-creation-folder="${esc(a.id)}" title="Open asset folder" aria-label="Open asset folder for ${esc(a.name)}">${cIcon('folder-open')}</button>
    </div>`;
   });
   list.onclick=e=>{
    const b=e.target.closest('button');
    if(!b||!requireCurrent())return;
    if(b.dataset.creationAsset)detail(b.dataset.creationAsset,backHere);
    if(b.dataset.creationFolder)attempt(()=>api('assetfolder',{id:b.dataset.creationFolder}));
    if(b.dataset.creationOwners){
     const a=byId(b.dataset.creationOwners);
     if(!a)return;
     const others=otherUsers(a).map(byId).filter(Boolean);
     modal('Other saves using this file',`<p class="path">${esc(a.path)}</p><div id="creationOwners"></div>`,backHere);
     paged('#creationOwners',others,o=>`<button class="creationPath" data-other-save="${esc(o.id)}">${esc(o.path)}</button>`);
     $('#creationOwners').onclick=e=>{
      const b=e.target.closest('[data-other-save]');
      if(b&&stamp===wsStamp())detail(b.dataset.otherSave,backHere)
     };
    }
   };
   if(mapped){
    $('#creationReview').onclick=guard(()=>{
     dialog.close();
     Health.open('scenes',x.path);
    });
    return;
   }
   const map=$('#creationMap');
   map.onclick=guard(async()=>{
    if(wsBusy){problem('Another check is running. Try again when it finishes.');return}
    const progress=$('#creationMapProgress'),cancel=new AbortController();
    const onClose=()=>cancel.abort();
    ctrl.signal.addEventListener('abort',onClose,{once:true});
    map.disabled=wsBusy=true;
    progress.hidden=false;
    progress.innerHTML='<span>Checking direct links across your saves…</span> <button>Stop</button>';
    progress.querySelector('button').onclick=onClose;
    try{
     const r=await wsRequest('map',{},cancel.signal);
     if(cancel.signal.aborted||!requireCurrent())return;
     wsSetLinks(r);
     if(!hasLinks(x,linked)){problem('Some links could not be confirmed. Refresh and check again.');return}
     drawLinks(d);
     $('#creationReview')?.focus({preventScroll:true});
    }catch(err){
     if(!cancel.signal.aborted)throw err;
    }finally{
     wsBusy=false;map.disabled=false;progress.hidden=true;
     ctrl.signal.removeEventListener('abort',onClose);
    }
   });
  }
 }
 function paged(selector,rows,row){
  const host=$(selector),limit=12;
  let index=0;
  const draw=()=>{
   const page=rows.slice(index,index+limit);
   host.innerHTML=page.map(row).join('');
   if(rows.length<=limit)return;
   host.insertAdjacentHTML('beforeend',`<div class="creationPager"><button data-earlier ${!index?'disabled':''}>Previous</button>
    <span>${num(index+1)}–${num(index+page.length)} of ${num(rows.length)}</span>
    <button data-later ${index+limit>=rows.length?'disabled':''}>Next</button></div>`);
   const change=offset=>{index+=offset;draw();host.setAttribute('tabindex','-1');host.focus({preventScroll:true});host.scrollIntoView({block:'nearest'})};
   host.querySelector('[data-earlier]').onclick=()=>change(-limit);
   host.querySelector('[data-later]').onclick=()=>change(limit);
  };
  draw();
 }
 return {show};
})();
