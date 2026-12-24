'use strict';
const wsFilters=new Map(),wsOwners=new Map();
let wsSaveKind='all';
let wsTab='overview',wsQuery='',wsPage=0,wsSelected=null,wsLinks=null,wsPairs=null,wsAt='',wsBusy=false;
const wsSize=rows=>rows.reduce((s,x)=>s+x.size,0);
const wsImage=x=>['.png','.jpg','.jpeg'].includes(x.ext);
const ws4k=x=>Math.max(x.width,x.height)>=4096&&wsImage(x);
const wsAssets=()=>moduleIndex.get('assets')||[];
function wsProtection(x){
 if(!x||!x.width||!x.height)return 'Missing dimensions. Refresh the library or check the source image.';
 if(x.animation==='animated')return 'Animated image. Keep the original frames.';
 if(x.size>128*1024*1024)return 'Above the 128 MiB input limit.';
 if(x.width*x.height>8192**2||Math.max(x.width,x.height)>16384)return 'Above the 8192 × 8192 pixel budget.';
 if(/norm([_. -]|$)|normal|rough|metallic([_. /-]|$)|metal([_. /-]|$)|specular|height|gloss|bump|mask|alpha|opacity|transpar|displace|occlusion|emissi|packed|detail|shadow|depth|anisotrop|subsurface|noise|flow|lightmap|weight|lut|atlas|gradient|decal|(^|[_. /-])(orm|ao|n|nm|nrm|r|s|m|h|arm|rmao|mrao|ormh|rma|mra|mr|id|rgb|bump|dx|gl)([_. /-]|$)/i.test(x.path))return 'Likely normal map, mask or material data. Changing its pixels could alter lighting or transparency.';
 if(x.ext!=='.png'&&x.kind!=='media'&&!/albedo|base[_. -]?colou?r|diffuse|wallpaper|screenshot|photo/i.test(x.name))return 'Unclear JPEG texture role. Keep this copy.';
 return ''
}
async function wsRequest(action,args={},signal){
 const res=await fetch('/api/workshop',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({action,...args}),signal});
 const out=await res.json();if(!res.ok)throw Error(out.error||'Try refreshing the library.');return out
}
async function wsRun(action,title,args,done){
 if(wsBusy){toast('Finish the running check first.');return}
 const ctrl=new AbortController(),locked=['apply','undo','resize','restoreTextures','discardBackup'].includes(action);
 modal(title,'<div class="cHint"><progress></progress><p id="wsProgress">Preparing…</p></div><p>'+(locked?'Keep WILMA open until the operation finishes.':action==='export'?'Stopping keeps any completed exports.':'Your files stay in place during this check.')+'</p>');
 wsBusy=true;
 const status=$('#wsProgress'),dialog=$('#modal'),close=$('#closeModal');
 close.hidden=locked;close.textContent='Stop';close.onclick=()=>ctrl.abort();dialog.oncancel=e=>{e.preventDefault();if(!locked)ctrl.abort()};
 const timer=setInterval(async()=>{try{const r=await fetch('/api/workshop');const t=await r.json();if(t)status.textContent=t}catch{}},650);
 try{const r=await wsRequest(action,args,ctrl.signal);dialog.close();await done(r)}
 catch(e){if(locked){await load();render()}modal('Operation stopped',`<p>${esc(ctrl.signal.aborted?'Stopped at your request.':e.message)}</p>`)}
 finally{clearInterval(timer);wsBusy=false;dialog.oncancel=null}
}
let wsChoices=new Set(),wsLastReview=null;
function wsStamp(){return JSON.stringify([state.library,state.media,state.scan.at])}
function wsSync(){
 if(wsAt!==wsStamp()){wsLinks=wsPairs=wsSelected=wsLastReview=null;wsChoices.clear();wsOwners.clear();wsAt=wsStamp();wsPage=0}
}
function wsNotice(title,message,open=null,stop=null){
 let el=$('#wsActivity');
 if(!el){el=document.createElement('section');el.id='wsActivity';$('main').prepend(el)}
 el.hidden=false;
 el.innerHTML=`<div><strong>${esc(title)}</strong><small role="status">${esc(message)}</small></div>${open?'<button id="wsResult">View results</button>':''}<button id="wsDismiss">${stop?'Stop':'Dismiss'}</button>`;
 if(open)$('#wsResult').onclick=()=>{el.hidden=true;open()};
 $('#wsDismiss').onclick=stop||(()=>el.hidden=true);
 return el.querySelector('small')
}
async function wsBackground(title,action,args,complete){
 if(wsBusy){toast('A check is already running. See progress at the top.');return}
 if(state.scan.running||state.scan.cancelled){toast('Finish refreshing your library first.');return}
 wsSync();const stamp=wsAt;
 const ctrl=new AbortController();wsBusy=true;
 const status=wsNotice(title,'You can browse while I work. Keep WILMA open.',null,()=>ctrl.abort());
 const timer=setInterval(async()=>{try{const t=await(await fetch('/api/workshop')).json();if(t)status.textContent=t}catch{}},750);
 try{
 const result=await wsRequest(action,args,ctrl.signal);
 if(ctrl.signal.aborted)throw Error('Stopped');
 if(stamp!==wsStamp()||state.scan.running||state.scan.cancelled)throw Error('The library changed. Please run the check again.');
 const done=complete(result);
 if(done.inline&&page==='optimise'&&wsTab==='overview'&&!$('#modal').open){
  $('#wsActivity').hidden=true;
  companionOptimise();
  $('#healthSummary')?.focus({preventScroll:true});
  return
 }
 wsNotice(title+' · complete',done.message,()=>{if(stamp!==wsStamp()||state.scan.running||state.scan.cancelled)return toast('Library changed. Start a fresh check.');done.open()});
 if(page==='optimise'&&!$('#modal').open&&done.refresh)companionOptimise()
 }catch(err){wsNotice(title,ctrl.signal.aborted?'Stopped. No library files changed.':err.message)}
 finally{clearInterval(timer);wsBusy=false}
}
function wsGo(key){Health.open(key)}
function wsSetLinks(r){
 wsLinks=r;
 wsOwners.clear();
 wsLastReview=null;
 for(const [save,ids] of Object.entries(r.BySave)){
  for(const id of ids){
   if(!wsOwners.has(id))wsOwners.set(id,[]);
   wsOwners.get(id).push(save)
  }
 }
}
function wsMapNow(force=false,showResults=wsAudit){
 wsBackground('Checking save links','map',{Refresh:force===true},r=>{
 wsSetLinks(r);
 return {message:`${cN(r.Checked)} checked · ${cN(r.Issues.length)} to review`,open:showResults,refresh:true}
 })
}

// Search by the filename only for a lead. Never infer a repair from it.
// A missing path can affect many saves. Group those saves once and reuse
// one filename index across all the missing paths on this screen.
function wsAudit(){
 wsSync();
 if(state.scan.running||state.scan.cancelled)return toast('Finish refreshing your library first.');
 if(!wsLinks)return wsMapNow();
 const r=wsLinks,stamp=wsStamp();
 const missing=new Map(),unreadable=[];
 const current=()=>stamp===wsStamp()&&!state.scan.running&&!state.scan.cancelled;
 const base=path=>path.slice(path.lastIndexOf('/')+1).toLowerCase();
 const byName=new Map();
 for(const x of r.Issues){
  if(x.error){unreadable.push({error:x.error,path:x.path,users:[x]});continue}
  for(const path of x.missing){
   const key=path.replaceAll('\\','/').toLowerCase();
   if(!missing.has(key))missing.set(key,{path,users:[]});
   const users=missing.get(key).users;
   if(users.at(-1)?.id!==x.id)users.push(x);
   if(!byName.has(base(key)))byName.set(base(key),[]);
  }
 }
 if(byName.size)for(const x of wsAssets())byName.get(base(x.path))?.push(x);
 const rows=[...missing.values()].sort((a,b)=>b.users.length-a.users.length).concat(unreadable);
 const pathCount=missing.size;
 const count=(n,label)=>cN(n)+' '+label+(n===1?'':'s');
 let query='',position=0;
 const stale=()=>toast('The library changed. Review the current list again.',true);
 const modalBack=()=>{if(current())draw();else {$('#modal').close();stale()}};
 const viewFile=id=>{if(!current()||!byId(id))return stale();detail(id,{label:'Back to links',run:modalBack})};
 function draw(){
  const issueText=rows.length?
   `${pathCount?count(pathCount,'missing path'):''}${unreadable.length?(pathCount?' · ':'')+count(unreadable.length,'unreadable save'):''}`:'No missing direct paths found';
  modal('Save links',`<p>${count(r.Checked,'save')} checked · ${esc(new Date(r.When).toLocaleString())}</p>
   <div class="cHint"><b>${issueText}</b>${pathCount?'<p>Check the original download or backup for the exact path. A file with the same name elsewhere may be a different version.</p>':''}
   <small>Only direct paths in indexed saves are checked. Models and other libraries may have more links.</small></div>
   ${rows.length>8?`<input class="wide spaced" id="wsIssueSearch" type="search" aria-label="Search save or asset path" placeholder="Search save or asset path" value="${esc(query)}">`:''}
   <div id="wsIssues"></div>
   <div class="formactions"><button id="wsRefreshLinks">Read saves again</button><button id="viewLinked">Browse linked saves</button></div>`);
  $('#viewLinked').onclick=()=>{$('#modal').close();wsGo('scenes')};
  $('#wsRefreshLinks').onclick=()=>{$('#modal').close();wsMapNow(true)};
  function list(n){
   position=n;
   const q=query.trim().toLowerCase();
   const matches=q?rows.filter(x=>x.path.toLowerCase().includes(q)||x.users.some(s=>s.path.toLowerCase().includes(q))):rows;
   cPage('#wsIssues',matches,n,16,part=>part.map((x,i)=>{
    const candidates=x.error?[]:byName.get(base(x.path))||[];
    return `<details ${part.length===1?'open':''}><summary>${esc(x.path)}<small>${x.error?'Unreadable':count(x.users.length,'save')+(candidates.length?' · Same name found elsewhere':'')}</small></summary>
     <div class="wsIssueBody" data-issue="${i}">${x.error?`<p>${esc(x.error)}</p>`:''}
     ${candidates.length?'<h3>Other files with this name</h3><div id="wsLeads'+i+'"></div>':''}
     <h3>${x.error?'Check this save':'Used by'}</h3><div id="wsUsers${i}"></div></div></details>`
   }).join('')||'<p>No matching paths.</p>',list);
   for(const [i,x] of matches.slice(n*16,n*16+16).entries()){
    const el=$('#wsUsers'+i).closest('details');
    const render=()=>{
     if(!el.open||el.dataset.prepared)return;
     el.dataset.prepared='1';
     const populate=(sel,files)=>{
      const show=k=>cPage(sel,files,k,8,part=>part.map(f=>`<button data-ws-detail="${esc(f.id)}">${esc(f.path)} ${cIcon('chevron-right')}</button>`).join(''),show);
      show(0)
     };
     populate('#wsUsers'+i,x.users);
     if($('#wsLeads'+i))populate('#wsLeads'+i,byName.get(base(x.path)));
    };
    el.ontoggle=render;render()
   }
  }
  if(rows.length){
   list(position);
   $('#wsIssues').onclick=e=>{const b=e.target.closest('[data-ws-detail]');if(b)viewFile(b.dataset.wsDetail)};
   if($('#wsIssueSearch'))$('#wsIssueSearch').oninput=e=>{query=e.target.value;list(0)};
  }
 }
 draw();
}


function wsSummary(list){return `${cN(list.length)} ${list.length===1?'file':'files'} · ${bytes(wsSize(list))} · ${cN(list.filter(ws4k).length)} at 4K+`}
function companionOptimise(){
 wsSync();
 $('#content').innerHTML=`<section class="healthDesk" data-tool="${wsTab}">${Health.header()}<section id="wsPanel"></section></section>`;
 Health.bind();
 const panel=$('#wsPanel');
 if(state.scan.running||state.scan.cancelled){panel.innerHTML='<p class="panel">Finish a full refresh before starting.</p>';return}
 if(wsTab==='overview')return Health.show(panel);
 if(!(wsTab==='media'?state.media:state.library)){panel.innerHTML=cEmpty(wsTab==='media'?'Connect a media folder':'Connect your game folder');return}
 if(wsTab==='pairs'){
 wsPairList(panel);
 const history=$('#wsManage');
 fetch('/api/workshop?history=1').then(r=>r.json()).then(rows=>{if(rows.some(p=>!p.Done)&&history.isConnected){history.textContent='Manage backups · interrupted merge';history.classList.add('primary')}}).catch(()=>{});
 return
 }
 if(wsTab==='scenes'&&!wsLinks){panel.innerHTML=`<section class="wsStarter"><p>Find the assets used by your scenes, collections and poses.</p><button id="wsRead" class="primary">Check save links</button></section>`;$('#wsRead').onclick=()=>wsMapNow();return}
 const groups=new Map();
 if(wsTab==='scenes'){
 for(const kind of ['scenes','collections','poses']){
  if(wsSaveKind!=='all'&&wsSaveKind!==kind)continue;
  for(const x of moduleIndex.get(kind)||[]){
   const items=(wsLinks.BySave[x.id]||[]).map(id=>byId(id)).filter(Boolean);
   groups.set(x.path,{title:x.name,sub:x.folder,items,id:x.id})
  }
 }
 }else for(const x of moduleIndex.get(wsTab==='media'?'media':'assets')||[]){
 const key=wsTab==='media'?x.folder:(x.path.split('/').length<3?'CustomAssets':'CustomAssets/'+x.path.split('/')[1]);
 if(!groups.has(key))groups.set(key,{title:key==='CustomAssets'?'Loose assets':key.replace(/^CustomAssets\//,'')||'Media root',items:[]});
 groups.get(key).items.push(x)
 }
 if(groups.has(wsSelected))return wsScope(panel,groups.get(wsSelected));
 if(wsLinks&&wsTab==='folders'){
 for(const refs of Object.values(wsLinks.BySave)){
 const used=new Set();
 for(const id of refs){const x=byId(id);if(x)used.add(x.path.split('/').length<3?'CustomAssets':x.path.split('/').slice(0,2).join('/'))}
 for(const key of used){const g=groups.get(key);if(g)g.used=(g.used||0)+1}
 }
 for(const g of groups.values())g.sub=g.used?g.used+(g.used===1?' linked save':' linked saves'):'No direct matches'
 }
 const rows=Array.from(groups,([key,g])=>({...g,key,total:wsSize(g.items)})).sort((a,b)=>b.total-a.total||a.title.localeCompare(b.title));
 panel.innerHTML=`<div class="cRail"><span class="wsTally">${cN(rows.length)} ${wsTab==='scenes'?'saves':'folders'}</span>${wsTab==='scenes'?'<select id="wsKind" aria-label="Save type"><option value="all">All saves</option><option value="scenes">Scenes</option><option value="collections">Collections</option><option value="poses">Poses</option></select>':''}<input type="search" id="wsSearch" aria-label="Search by name or path" placeholder="Search by name or path" value="${esc(wsQuery)}"></div><div id="wsList"></div>`;
 function draw(){
 const found=rows.filter(g=>g.key.toLowerCase().includes(wsQuery.trim().toLowerCase()));
 cPage('#wsList',found,wsPage,30,part=>part.map(g=>`<button class="cFile" data-scope="${esc(g.key)}"><span>${cIcon(wsTab==='scenes'?'layers':'folder-open')}<strong>${esc(g.title)}</strong><small>${g.sub?esc(g.sub)+' · ':''}${wsSummary(g.items)}</small></span><b>Review ›</b></button>`).join('')||'<p class="panel">No matching folders or scenes.</p>',n=>{wsPage=n;draw();panel.scrollIntoView()})
 }
 if($('#wsKind')){
  $('#wsKind').value=wsSaveKind;
  $('#wsKind').onchange=e=>{wsSaveKind=e.target.value;wsPage=0;companionOptimise()}
 }
 $('#wsSearch').oninput=e=>{wsPage=0;wsQuery=e.target.value;draw()};
 $('#wsList').onclick=e=>{const b=e.target.closest('[data-scope]');if(b){wsSelected=b.dataset.scope;wsScope(panel,groups.get(wsSelected));panel.scrollIntoView()}};draw()
}
function wsScope(panel,group){
 const files=group.items,images=files.filter(wsImage).sort((a,b)=>b.size-a.size);
 const users=new Set();
 if(wsLinks&&wsTab!=='media')for(const x of files)for(const id of wsOwners.get(x.id)||[])users.add(id);
 const related=wsTab==='scenes'?[...new Set(files.map(x=>x.path.split('/').length<3?'CustomAssets':x.path.split('/').slice(0,2).join('/')))]:Array.from(users,id=>byId(id)?.path||id);
 const subs=Array.from(new Set(images.map(x=>x.folder))).sort();
 panel.innerHTML=`<button id="wsBack">← Back to list</button><section class="panel wsFolder"><h2>${esc(group.title)}</h2><p>${wsSummary(files)} · ${images.length} PNG or JPEG</p>
 ${wsLinks&&wsTab!=='media'?`<details><summary>${related.length} ${wsTab==='scenes'?'linked folders':'linked saves'} · direct references</summary><div class="wsPaths">${related.map(t=>wsTab==='scenes'?`<button data-linked="${esc(t)}">${esc(t)} ›</button>`:`<div>${esc(t)}</div>`).join('')||'No direct matches. This does not establish that a folder is unused.'}</div></details>`:''}
 ${wsTab==='scenes'&&files.length?`<details><summary>All linked files</summary><div class="wsPaths">${files.map(x=>`<div>${esc(x.path)}</div>`).join('')}</div></details>`:''}
 ${images.length?`<div class="wsFilters"><label>Folder<select id="wsSub"><option value="">All subfolders</option>${subs.map(t=>`<option value="${esc(t)}">${esc(t||'Root')}</option>`).join('')}</select></label><label>Show<select id="wsSize"><option value="0">All images</option><option value="1024:2048">1K to under 2K</option><option value="2048:4096">2K to under 4K</option><option value="1024">1K and up</option><option value="2048">2K and up</option><option value="4096">4K and up</option><option value="8192">8K and up</option></select></label></div>
 <div class="opActions"><button class="primary" id="wsPass">${wsTab==='media'?'Resize media copies':'Resize textures'}</button> <button id="wsPickSubset" disabled>Resize selected</button><button id="wsClearSubset" hidden>Clear</button><small id="wsEligible" role="status"></small></div>`:'<p>No directly linked PNG or JPEG textures found.</p>'}</section><div id="wsImages"></div>`;
 $('#wsBack').onclick=()=>{wsSelected=null;companionOptimise()};
 panel.querySelectorAll('[data-linked]').forEach(b=>b.onclick=()=>Health.open('folders',b.dataset.linked));
 if(!images.length)return;
 const scopeKey=JSON.stringify([state.library,state.media,wsTab,wsSelected]);
 const previous=wsFilters.get(scopeKey);
 let selection=[],invalid=false;
 const picks=previous?.picks||new Set();
 function updatePicks(){
  const all=$('#wsPass');
  all.disabled=invalid||!selection.length||picks.size>0;
  all.title=picks.size?'Clear your selection before applying to the entire filter.':'';
  $('#wsPickSubset').disabled=invalid||!picks.size;
  $('#wsPickSubset').textContent='Resize selected ('+cN(picks.size)+')';
  $('#wsClearSubset').hidden=!picks.size;
 }
 $('#wsClearSubset').onclick=()=>{picks.clear();$$('[data-image-pick]').forEach(x=>x.checked=false);updatePicks()};
 $('#wsPickSubset').onclick=()=>{if(!invalid&&picks.size)wsPass(selection.filter(x=>picks.has(x.id)))};
 $('#wsImages').onchange=e=>{
  const b=e.target.closest('[data-image-pick]');
  if(!b)return;
  if(b.checked)picks.add(b.dataset.imagePick);else picks.delete(b.dataset.imagePick);
  updatePicks()
 };
 if(previous){$('#wsSub').value=previous.sub;$('#wsSize').value=previous.size}
 function acceptScope(){invalid=false;picks.clear();wsFilters.delete(scopeKey);refresh()}
 
 function refresh(n=0){
 const [low,high=Infinity]=$('#wsSize').value.split(':').map(Number);
 const visible=images.filter(x=>(!$('#wsSub').value||x.folder===$('#wsSub').value)&&Math.max(x.width,x.height)>=low&&Math.max(x.width,x.height)<high);
 selection=visible.filter(x=>!wsProtection(x));
 $('#wsEligible').textContent=selection.length+' eligible · '+(visible.length-selection.length)+' skipped for safety';
 const sub=$('#wsSub').value,size=$('#wsSize').value;
 const ids=JSON.stringify(selection.map(x=>[x.id,x.modified,x.size]).sort());
 const old=wsFilters.get(scopeKey);
 if(old&&(old.sub!==sub||old.size!==size||old.ids!==ids)){invalid=true;$('#wsEligible').textContent='Files or folder changed. Choose a filter again before resizing.'}
 if(!invalid){
  wsFilters.set(scopeKey,{sub,size,ids,picks});
  if(wsFilters.size>30)wsFilters.delete(wsFilters.keys().next().value);
 }else picks.clear();
 updatePicks();
 $('#wsPass').textContent='Resize all eligible ('+cN(selection.length)+')';

 cPage('#wsImages',visible,n,24,part=>part.map(x=>`<div class="opPick"><input type="checkbox" aria-label="Select ${esc(x.path)}" data-image-pick="${esc(x.id)}" ${invalid||wsProtection(x)?'disabled':''} ${picks.has(x.id)?'checked':''}><button class="cFile" data-variant="${esc(x.id)}"><span><strong>${esc(x.name+x.ext)}</strong><small>${esc(x.folder)} · ${x.width||'?'} × ${x.height||'?'} · ${bytes(x.size)}${wsLinks&&wsTab!=='media'?' · '+cN(wsOwners.get(x.id)?.length||0)+' linked saves':''}</small></span><b>${wsProtection(x)?'Why skipped?':'Preview resize ›'}</b></button></div>`).join(''),p=>{refresh(p);$('#wsImages').scrollIntoView()})
 }
 $('#wsSize').onchange=$('#wsSub').onchange=acceptScope;$('#wsPass').onclick=()=>{if(!invalid&&!picks.size&&selection.length)wsPass(selection)};
 $('#wsImages').onclick=e=>{const b=e.target.closest('[data-variant]');if(b)cCompare(byId(b.dataset.variant))};refresh()
}
function wsPass(rows){
 const game=wsTab!=='media',generation=state.scan.at;
 modal(game?'Resize textures':'Resize media copies',`<p>${cN(rows.length)} ${rows.length===1?"image":"images"} in your selection · ${bytes(wsSize(rows))}</p>
 ${game?'<label>Where should the smaller images go?<select id="wsWhere"><option value="export">Separate copies for testing</option><option value="resize">Use in game, with backups</option></select></label>':''}
 <div class="cChoices spaced"><label>Maximum size<select id="wsLimit"><option value="4096">4K · 4096 px</option><option value="2048" selected>2K · 2048 px</option><option value="1024">1K · 1024 px</option><option value="0">Keep resolution</option></select></label><label>Format<select id="wsFormat"><option value="same">Keep format</option><option value="jpg">JPEG where eligible</option><option value="png">PNG</option></select></label><label id="wsQBox">JPEG quality (50 to 100)<input type="number" min="50" max="100" step="1" value="92" id="wsQuality"></label></div>
 ${rows.length>500?`<label>Batch<select id="wsRange">${Array.from({length:Math.ceil(rows.length/500)},(_,i)=>`<option value="${i*500}">${i*500+1} to ${Math.min(rows.length,i*500+500)}</option>`).join('')}</select></label>`:''}
 <div class="cHint spaced" id="wsExample"></div>

 <div class="formactions"><button id="wsExport" class="primary">Save smaller copies</button></div>`);
 const apply=()=>$('#wsWhere')?.value==='resize',batch=()=>rows.slice(+($('#wsRange')?.value||0),+($('#wsRange')?.value||0)+500);
 function sync(){
 const edit=apply(),fmt=$('#wsFormat'),size=$('#wsLimit');
 fmt.disabled=edit;size.lastElementChild.disabled=edit;if(edit){fmt.value='same';if(!+size.value)size.value='2048'}
 const chosen=batch().filter(x=>Math.max(x.width,x.height)>+size.value&&(!edit||/albedo|base[_. -]?colou?r|diffuse/i.test(x.name)));
 $('#wsQBox').hidden=fmt.value==='png'||(fmt.value==='same'&&!chosen.some(x=>x.ext!=='.png'));
 const x=chosen[0],ratio=x&&+size.value?+size.value/Math.max(x.width,x.height):1;
 $('#wsExample').innerHTML=`<b>${chosen.length} ${chosen.length===1?"image":"images"} to try${x?' · '+x.width+' × '+x.height+' → '+Math.max(1,Math.floor(x.width*ratio))+' × '+Math.max(1,Math.floor(x.height*ratio))+' for the first image':''}</b>
 <p>${edit?'I’ll back up each original and resize it in place. Names, file formats and paths stay the same. Every scene and prop using these textures will see the change. Use Manage backups to undo.':'Saves separate files in Optimised copies. Your installed files and what you see in the game stay unchanged.'}</p>
 <details><summary>Review all ${chosen.length} paths</summary><div class="wsPaths">${chosen.map(t=>'<div>'+esc(t.path)+'</div>').join('')}</div></details><small>In-place changes require a clear colour texture name. Other images stay copy-only. Only smaller files are kept. Resizing loses detail. I skip unsupported files and never convert transparency to JPEG.</small>`;
 $('#wsQuality').required=true;
 $('#wsExport').textContent=edit?'Review affected saves':'Save smaller copies';
 $('#wsExport').disabled=!chosen.length
 }
 $$('#modal select').forEach(el=>el.onchange=sync);sync();
 $('#wsQuality').oninput=sync;
 $('#wsExport').onclick=()=>{
  if(!$('#wsQBox').hidden&&!$('#wsQuality').reportValidity())return;
  const edit=apply();
  const args={Generation:generation,IDs:batch().filter(x=>Math.max(x.width,x.height)>+$('#wsLimit').value&&(!edit||/albedo|base[_. -]?colou?r|diffuse/i.test(x.name))).map(x=>x.id),Format:$('#wsFormat').value,Limit:+$('#wsLimit').value,Quality:$('#wsQBox').hidden?92:+$('#wsQuality').value};
  const execute=()=>wsRun(edit?'resize':'export',edit?'Backing up and resizing':'Creating smaller copies',args,async r=>{
   if(edit)await wsReload();
   modal(edit?'Installed textures checked':'Copy results',`<h3>${r.Count} ${edit?'resized in place':'exported'} · ${r.Skipped.length} skipped</h3>
    <p>${bytes(r.Before)} → ${bytes(r.After)}. ${!r.Count?'No changes.':edit?'Installed assets are '+bytes(r.Before-r.After)+' smaller. Keeping originals uses '+bytes(r.Before)+' plus the recovery record.':'Originals unchanged.'}</p>
    ${r.Folder?`<pre>${esc(r.Folder)}</pre><button id="wsShow">${edit?'Restore textures':'Open exports'}</button>`:''}<div class="wsPaths">${r.Skipped.map(t=>`<p>${esc(t)}</p>`).join('')}</div>`);
   if($('#wsShow'))$('#wsShow').onclick=edit?wsRestore:()=>attempt(()=>cVariant('folder'))
  });
  if(!edit)return execute();
  wsRun('impact','Checking affected saves',args,impact=>{
   modal('Review installed textures',`<h3>${cN(impact.Paths.length)} ${impact.Paths.length===1?"image":"images"} · maximum ${cN(args.Limit)} px</h3>
    <p>${cN(impact.Checked)} ${impact.Checked===1?"save":"saves"} checked. ${cN(impact.Saves.length)} directly ${impact.Saves.length===1?"references":"reference"} this selection. All uses share each changed texture. Indirect and external references can be missed.</p>
    <details open><summary>Affected saves (${cN(impact.Saves.length)})</summary><div class="wsPaths">${impact.Saves.map(t=>'<div>'+esc(t)+'</div>').join('')||'No direct matches. Models and materials can still use these files.'}</div></details>
    <details><summary>All textures · ${bytes(impact.Bytes)}</summary><div class="wsPaths">${impact.Paths.map(t=>'<div>'+esc(t)+'</div>').join('')}</div></details>
    <p>Resizing loses detail. I’ll skip unsafe files and images with no size saving. Allow up to ${bytes(impact.Bytes*2)} plus room for records during preparation. Originals stay in Manage backups.</p>
    <label class="checklabel spaced"><input type="checkbox" id="wsConfirm">Wild Life is closed. I have a backup and checked these colour textures.</label>
    <div class="formactions"><button id="wsCommit" class="primary" disabled>Back up and resize in game</button></div>`);
   $('#wsConfirm').onchange=e=>$('#wsCommit').disabled=!e.target.checked;
   $('#wsCommit').onclick=()=>{
    if(!$('#wsConfirm').checked)return;
    args.Token=impact.Token;args.Closed=true;execute()
   }
  })
 }
}
async function wsRestore(id){
 await attempt(async()=>{
 const rows=(await wsRequest('resizeHistory')).filter(r=>typeof id!=='string'||r.ID===id);
 modal('Restore textures',`<p>Restore the latest change first. Later edits will block automatic restore.</p>${rows.map((r,i)=>`<section class="panel spaced"><h3>${r.Done?'Resized':'Interrupted'} · ${esc(new Date(r.Date).toLocaleString())}</h3><details><summary>${r.Changes.length} textures</summary><div class="wsPaths">${r.Changes.map(c=>`<div>${esc(c.Path)}</div>`).join('')}</div></details><button data-restore-size="${i}">Review restore</button></section>`).join('')||'No texture backups for this library.'}`);
 $$('[data-restore-size]').forEach(b=>b.onclick=()=>{
 const r=rows[+b.dataset.restoreSize];
 modal('Restore originals',`<p>Restore ${r.Changes.length} original textures to their installed paths.</p><label class="checklabel"><input id="restoreClosed" type="checkbox"> Wild Life is closed.</label><button id="doRestore" class="primary" disabled>Restore textures</button>`);
 $('#restoreClosed').onchange=e=>$('#doRestore').disabled=!e.target.checked;
 $('#doRestore').onclick=()=>wsRun('restoreTextures','Restoring textures',{Closed:true,ID:r.ID},async()=>{await wsReload();modal('Original textures restored','<p>Library refresh started.</p>')})
 })
 })
}

function wsPairList(panel){
 const counts=new Map();
 if(wsLinks)for(const refs of Object.values(wsLinks.BySave)){
 const seen=new Set();for(const id of refs){const f=byId(id)?.path.split('/')[1];if(f)seen.add(f)}
 for(const f of seen)counts.set(f,(counts.get(f)||0)+1)
 }
 panel.innerHTML=`<section class="wsPairTop"><p>${wsPairs?`${wsPairs.length} matching ${wsPairs.length===1?'copy':'copies'} · ${bytes(wsPairs.reduce((n,x)=>n+x.Bytes,0))} repeated`:'Compare asset folders by their files and contents, even when the folder names differ.'}</p>
 <div class="inlinebuttons"><button class="${wsPairs?.length?'':'primary'}" id="wsScan">${wsPairs?'Check folders again':'Check duplicate folders'}</button>${wsPairs?.length?`<button id="wsLinkedPairs">${wsLinks?'Select linked copies':'Find affected saves'}</button><button id="wsClearPairs">Clear</button>`:''}</div>
 ${wsPairs?.length?'<p class="smallnote">Review linked copies first. Other libraries can still use them. Moving to recovery frees no disk space.</p><button id="wsBulk" class="primary"></button> <button id="wsLast" hidden>Reopen last review</button>':''}</section><div id="wsMatches"></div>`;
 $('#wsScan').onclick=()=>wsBackground('Finding duplicate folders','folders',{},r=>{wsPairs=r;wsLastReview=null;wsPage=0;wsChoices.clear();return{refresh:true,message:`${r.length} exact matches`,open:()=>wsGo('pairs')}});
 if(!wsPairs)return;
 const sync=()=>{const b=$('#wsBulk');if(b){b.disabled=!wsChoices.size||wsChoices.size>500;b.textContent='Review selected folders ('+wsChoices.size+')'}};
 const draw=()=>{cPage('#wsMatches',wsPairs,wsPage,20,rows=>rows.map(x=>{
 const i=wsPairs.indexOf(x);return `<div class="pairPick"><input type="checkbox" data-pick="${i}" aria-label="Select ${esc(x.From)}" ${wsChoices.has(i)?'checked':''}>
 <button class="cFile" data-pair="${i}"><span><strong>${esc(x.From)}</strong><small>Keep ${esc(x.To)} · ${bytes(x.Bytes)}${wsLinks?' · '+(counts.get(x.From)||0)+' linked saves':''}</small></span><b>Details ›</b></button></div>`}).join('')||'<p>No identical nonempty folders found.</p>',n=>{wsPage=n;draw();panel.scrollIntoView()});sync()};
 $('#wsMatches').onchange=e=>{const b=e.target.closest('[data-pick]');if(b){if(b.checked&&wsChoices.size>=500){b.checked=false;toast('Review up to 500 folders at a time.');return}if(b.checked)wsChoices.add(+b.dataset.pick);else wsChoices.delete(+b.dataset.pick);sync()}};
 $('#wsMatches').onclick=e=>{const b=e.target.closest('[data-pair]');if(!b)return;
 const x=wsPairs[+b.dataset.pair];
 const users=wsLinks?Object.entries(wsLinks.BySave).filter(([id,refs])=>refs.some(k=>byId(k)?.path.split('/')[1]===x.From)).map(([id])=>byId(id)?.path||id):[];
 modal('Identical folders',`<p>Move <b>${esc(x.From)}</b> into recovery. Keep <b>${esc(x.To)}</b> in CustomAssets.</p><p>${x.Files} files · ${bytes(x.Bytes)}</p>${wsLinks?`<details open><summary>${users.length} linked saves</summary><div class="wsPaths">${users.map(u=>`<div>${esc(u)}</div>`).join('')}</div></details>`:'<p>Use Find affected saves to see links across all pairs.</p>'}<button id="oneCheck">Check this pair</button>`);
 $('#oneCheck').onclick=()=>{$('#modal').close();wsReview([x])}
 };
 if(wsPairs.length){
 $('#wsLinkedPairs').onclick=()=>{if(!wsLinks)return wsMapNow();wsChoices.clear();wsPairs.forEach((p,i)=>{if(counts.has(p.From)&&wsChoices.size<500)wsChoices.add(i)});draw();if(!wsChoices.size)toast('No linked duplicates found.')};
 $('#wsClearPairs').onclick=()=>{wsChoices.clear();draw()};
 if(wsLastReview){$('#wsLast').hidden=false;$('#wsLast').onclick=wsLastReview}
 $('#wsBulk').onclick=()=>wsReview([...wsChoices].map(i=>wsPairs[i]))
 }
 draw()
}
function wsReview(rows){
 const Pairs=rows.map(({From,To})=>({From,To}));
 wsBackground('Checking '+rows.length+' duplicate folders','review',{Pairs},p=>{
 const open=()=>wsReviewResult(p,Pairs);wsLastReview=open;
 return {refresh:true,message:p.Reasons.length?'Review needed. Nothing moved.':p.Changes.length+' saves affected. Review before merging.',open}
 })
}
function wsReviewResult(p,Pairs){
 modal('Review folder merge',`<div class="wsFolder"><small>Move to recovery → Keep in CustomAssets</small><div class="wsPaths">${Pairs.map(x=>`<div>${esc(x.From)} → <b>${esc(x.To)}</b></div>`).join('')}</div>${Pairs.length===1?'<button id="wsSwap">Swap and check again</button>':''}</div>

 <p>${p.Checked} JSON files checked · ${p.Refs} ${p.Refs===1?"link":"links"} in ${p.Changes.length} ${p.Changes.length===1?"save":"saves"} · ${bytes([p.Pair,...(p.More||[])].reduce((n,x)=>n+x.Bytes,0))} repeated</p>
 <div class="wsPaths">${p.Changes.map(x=>`<div>${esc(x.Path)} · ${x.Count} ${x.Count===1?'link':'links'}</div>`).join('')}</div>
 ${p.Reasons.length?`<div class="notice red"><b>Merge blocked</b><div class="wsPaths">${p.Reasons.map(t=>`<p>${esc(t)}</p>`).join('')}</div></div>`:`<div class="cHint">I’ll back up these saves, redirect their paths and move the selected copies outside the game folder. This does not free disk space. Use Manage backups to undo or, after testing, free space. Other libraries, archived saves and external tools can still refer to the old path.</div>
 <label class="checklabel"><input id="wsClosed" type="checkbox"> Wild Life is closed. I have a backup and checked for external users of these folders.</label>
 <div class="formactions"><button id="wsMerge" disabled class="primary">Redirect links and move to recovery</button></div>`}`);
 if($('#wsSwap'))$('#wsSwap').onclick=()=>{$('#modal').close();wsReview([{From:Pairs[0].To,To:Pairs[0].From}])};
 if(!$('#wsMerge'))return;
 $('#wsClosed').onchange=e=>$('#wsMerge').disabled=!e.target.checked;
 $('#wsMerge').onclick=()=>wsRun('apply','Verifying and merging',{Pairs,Token:p.Token,Closed:true},async path=>{
 await wsReload();modal('Merge complete',`<p>${p.Refs} references updated. Test these saves in game before making more changes. Keep the backup until you have tested the changes. Use Manage backups to free the space afterwards.</p><pre>${esc(path)}</pre><button id="wsDone">Manage backups</button>`);$('#wsDone').onclick=manageBackups})
}
async function wsReload(){wsLinks=wsPairs=wsSelected=wsLastReview=null;wsOwners.clear();wsPage=0;await load();render()}
async function wsHistory(id){
 await attempt(async()=>{
 const rows=(await wsRequest('history')).filter(r=>typeof id!=='string'||r.ID===id);
 modal('Merge history',`<p>Recovery for the connected library. Undo restores the asset folder first. Saved changes made later will block automatic restore.</p>${rows.map((p,i)=>`<div class="panel wsFolder"><b>${p.More?.length?(p.More.length+1)+" folders":esc(p.Pair.From)+" → "+esc(p.Pair.To)}</b><p>${esc(new Date(p.Date).toLocaleString())} · ${p.Done?'Merged':'Interrupted · check recovery'} · ${p.Refs} ${p.Refs===1?"link":"links"}</p><pre>${esc(p.Recovery)}</pre><button data-restore-merge="${i}">Review undo</button></div>`).join('')||'<p>No pending or completed merges to undo.</p>'}`);
 $$('[data-restore-merge]').forEach(b=>b.onclick=()=>{
 const p=rows[+b.dataset.restoreMerge];modal('Restore original paths',`<p>Restore ${p.More?.length?(p.More.length+1)+" folders":esc(p.Pair.From)} and the original JSON for the affected saves. Keep WILMA open.</p><label class="checklabel"><input type="checkbox" id="wsClosed"> Wild Life is closed.</label><button disabled id="wsUndo" class="primary">Undo merge</button>`);
 $('#wsClosed').onchange=e=>$('#wsUndo').disabled=!e.target.checked;
 $('#wsUndo').onclick=()=>wsRun('undo','Restoring original files',{ID:p.ID,Closed:true},async()=>{await wsReload();modal('Original paths restored','<p>Check your scenes after the library refreshes.</p>')})
 })
 })
}

function backupName(x){
 const n=x.Items;
 return n+' '+(x.Kind==='merge'?'duplicate folder':'original texture')+(n===1?'':'s')
}
async function manageBackups(){
 if(wsBusy)return toast('Let the current check finish first.');
 if(!state.library)return toast('Connect your game folder first.');
 modal('Manage backups','<p>Checking this library’s recovery records…</p><div id="readingBackups"></div>');
 const marker=$('#readingBackups');
 await attempt(async()=>{
 const rows=await wsRequest('backups');
 if(!marker.isConnected||!$('#modal').open)return;
 const total=rows.reduce((n,x)=>n+(x.Warning?0:x.Bytes),0);
 const status={ready:'Kept for undo',incomplete:'Recovery needed',restored:'Already restored',paused:'Cleanup paused'};
 modal('Manage backups',`<div class="backupOverview"><div><small>Available backups · estimated size</small><h2>${bytes(total)}</h2></div>
 <p>These are WILMA’s merge and texture backups for this library. Keep them until you’ve tested the changes in Wild Life. Backup ZIPs and installation history are separate.</p></div>
 ${rows.map((x,i)=>`<section class="panel backupRow">
 <div><h3>${backupName(x)}</h3><b>${x.Warning?'Check files':bytes(x.Bytes)}</b></div>
 <small>${esc(new Date(x.Date).toLocaleString())} · ${status[x.State]} · ${cN(x.Files)} ${x.Files===1?'file':'files'}</small>
 <details><summary>${esc(x.Detail[0]||'View paths')}${x.Detail.length>1?' · +'+(x.Detail.length-1):''}</summary>
 <div class="wsPaths">${x.Detail.map(t=>`<div>${esc(t)}</div>`).join('')}</div><small>${esc(x.Folder)}</small></details>
 ${x.Warning?`<p class="notice red">${esc(x.Warning)}</p>`:''}
 <div class="backupButtons">
 ${['ready','incomplete'].includes(x.State)?`<button data-back-undo="${i}">${x.Kind==='merge'?'Review undo':'Restore textures'}</button>`:''}
 ${x.Warning?'':`<button class="removeBackup" data-back-review="${i}">${x.State==='paused'?'Resume cleanup':'Review deletion'}</button>`}</div>
 </section>`).join('')||'<p class="panel">No merge or texture backups found for this library.</p>'}`);
 $$('[data-back-undo]').forEach(btn=>btn.onclick=()=>{const x=rows[+btn.dataset.backUndo];(x.Kind==='merge'?wsHistory:wsRestore)(x.ID)});
 $$('[data-back-review]').forEach(btn=>btn.onclick=()=>confirmDiscard(rows[+btn.dataset.backReview]))
 })
}
function confirmDiscard(x){
 const paused=x.State==='paused',restored=x.State==='restored';
 modal(paused?'Finish deleting this backup?':'Delete this backup?',`<h3>${backupName(x)} · ${bytes(x.Bytes)} estimated</h3>
 <p>${esc(new Date(x.Date).toLocaleString())}</p>
 <div class="wsPaths">${x.Detail.map(t=>`<div>${esc(t)}</div>`).join('')}</div>
 <p class="backupPath">${esc(x.Folder)}</p>
 <div class="notice red spaced"><strong>Permanent deletion skips the Recycle Bin.</strong>
 <p>${restored?'This operation was undone. Only leftover recovery files will be removed.':paused?'The previous cleanup stopped. Undo is no longer available. Only verified remaining backup files will be removed.':x.Kind==='merge'?'This deletes the duplicate folders and original save copies in this backup. The merged files stay installed. You lose Undo for the entire merge.':'This deletes the full-size originals. Your resized textures stay installed. You lose Restore for this batch.'}</p></div>
 <label class="checklabel spaced"><input type="checkbox" id="backupTested">I tested the affected content in game and no longer need this backup.</label>
 <label class="checklabel spaced"><input type="checkbox" id="backupClosed">Wild Life is closed. I understand this cannot be undone.</label>
 <div class="formactions"><button id="cancelDiscard">Keep backup</button><button id="doDiscard" class="removeBackup" disabled>${paused?'Resume deletion':'Permanently delete backup'}</button></div>`,{label:'Back to backups',run:manageBackups});
 $('#cancelDiscard').onclick=manageBackups;
 const run=$('#doDiscard');
 $('#backupTested').onchange=$('#backupClosed').onchange=()=>run.disabled=!$('#backupTested').checked||!$('#backupClosed').checked;
 run.onclick=()=>wsRun('discardBackup','Checking and removing recovery files',{ID:x.ID,Token:x.Token,Closed:$('#backupClosed').checked,Verified:$('#backupTested').checked},n=>{
 modal('Backup deleted',`<h3>${bytes(n)} of backup files removed</h3><p>Your installed files were left in place. Actual free space can differ for compressed or shared files.</p><div class="formactions"><button id="moreBackups">Manage backups</button><button class="primary" id="backupsDone">Done</button></div>`);
 $('#moreBackups').onclick=manageBackups;$('#backupsDone').onclick=()=>$('#modal').close();
 })
}

function wsOpenFolder(key){Health.open('folders',key)}
function wsAssetList(title,items,note,mode='folder',lastQuery='',lastPage=0){
 const uses=mode==='uses';
 const count=x=>wsOwners.get(x.id)?.length||0;
 items.sort((a,b)=>(uses?count(b)-count(a):0)||b.size-a.size);
 const stamp=wsStamp();
 modal(title,`<h3>${cN(items.length)} ${items.length===1?"file":"files"} · ${bytes(wsSize(items))}</h3>
  <p>${esc(note)}</p><input type="search" id="opSearch" placeholder="Search paths" aria-label="Search reviewed files" value="${esc(lastQuery)}"><div id="opList"></div>`);
 const render=n=>{
  lastPage=n;lastQuery=$('#opSearch').value;
  const q=lastQuery.trim().toLowerCase();
  const found=q?items.filter(x=>x.path.toLowerCase().includes(q)):items;
  cPage('#opList',found,n,18,rows=>rows.map(x=>`<button class="opFolder" data-opitem="${esc(x.id)}"><span><strong>${esc(x.path)}</strong><small>${x.width&&x.height?x.width+' × '+x.height+' · ':''}${bytes(x.size)}${wsLinks?' · '+count(x)+' direct uses':''}</small></span><b>${uses?'Where used?':mode==='detail'?'Inspect':'Open folder'} ›</b></button>`).join('')||'<p>No matching files.</p>',render)
 };
 $('#opSearch').oninput=()=>render(0);
 $('#opList').onclick=e=>{
  const id=e.target.closest('[data-opitem]')?.dataset.opitem;
  if(!id)return;
  if(stamp!==wsStamp()||state.scan.running||state.scan.cancelled)return toast('Library changed. Review the current list again.');
  const back={label:title,run:()=>{
   if(stamp!==wsStamp()||state.scan.running||state.scan.cancelled){$('#modal').close();return toast('Library changed. Review the current list again.')}
   wsAssetList(title,items,note,mode,lastQuery,lastPage)
  }};
  if(uses)return showUsedBy(id,back);
  if(mode==='detail')return detail(id,back);
  const x=byId(id);if(!x)return;
  const parts=x.path.split('/');$('#modal').close();
  wsOpenFolder(parts.length<3?'CustomAssets':'CustomAssets/'+parts[1])
 };
 render(lastPage)
}
