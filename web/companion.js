'use strict';
const cIcon=id=>id==='library-big'?sectionIcon('library'):id==='lightbulb'?'<svg class="ci" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 5c-3-2-6-2-10-1v15c4-1 7-1 10 1 3-2 6-2 10-1V4c-4-1-7-1-10 1v15"/></svg>':`<svg class="ci" aria-hidden="true"><use href="/icons.svg#${id}"/></svg>`;
const cN=num=>(num||0).toLocaleString();
const cJump=(key,title,i='',on=false)=>`<button data-jump="${key}" class="${on?'active':''}">${i?cIcon(i):''}${title}</button>`;
const cGames=['collections','scenes','poses'],cSections={collections:'Prop Collection',scenes:'Scenes',poses:'Poses & faces',assets:'Assets',media:'Media'};
function closeDrawer(){StudioUI.closeMore()}
function companionHeader(){StudioUI.shell()}
document.addEventListener('click',e=>{
 const b=e.target.closest('[data-control],[data-jump]');if(!b)return;
 if(b.dataset.control){$('#'+b.dataset.control).click();return}
 const k=b.dataset.jump;
 if(k==='more'){StudioUI.openMore();return}
 if(k==='textureFolders'){wsGo('folders');return}
 if(k==='folderCopies'){wsGo('pairs');return}
 if(k==='history'){showInstallHistory();return}
 if(k==='duplicates'||k==='audit'){startAnalysis(k);return}
 if(k==='edits'){navigate('media');libraryToolsDialog();return}
 if(k==='versions'){navigate('scenes','versions');return}
 if(k.startsWith('rule-')){navigate(k.slice(5));organizerDialog();return}
 navigate(k,'browse',true)
});
const cEmpty=(t,btn='Connect folders')=>`<div class="panel cEmpty"><h2>${t}</h2>${cJump('overview',btn,'folder-open')}</div>`;
let cOnlyFav=false,cSort='recent',cQuery='',cOffset=0,cKind='assets',cName='',cSize='any',cPos=0;
let saveScope='';
function cPage(id,rows,pos,n,draw,change){
 const noun=({'#albumResults':'album','#wsMatches':'pair','#wsList':typeof wsTab!=='undefined'&&wsTab==='scenes'?'scene':'folder','#cGrid':'save','#wsIssues':'save'})[id]||'file';
 const total=rows.length,last=Math.max(0,Math.ceil(total/n)-1);pos=Math.min(pos,last);
 $(id).innerHTML=draw(rows.slice(pos*n,pos*n+n))+`<div class="cPages"><button data-prev ${pos===0?'disabled':''}>← Previous</button><span>${cN(pos+1)} / ${cN(last+1)} · ${cN(total)} ${noun}${total===1?'':'s'}</span><button data-next ${pos>=last?'disabled':''}>Next →</button></div>`;
 $(id+' .cPages').hidden=!last;$(id+' [data-prev]').onclick=()=>change(pos-1);$(id+' [data-next]').onclick=()=>change(pos+1);
}
function companionHome(){
 const all=cGames.flatMap(k=>moduleIndex.get(k)||[]);
 const n=state.scan.counts;
 
 const warning=state.scan.warnings?.length;
 $('#content').innerHTML=`<section class="saveBrowser">
 <div class="cRail"><h1>All saves <small id="saveCount">${cN(all.length)}</small></h1>
 <label class="saveQuery">${cIcon('search')}<input id="cFind" type="search" aria-label="Search all saves" placeholder="Find a name, creator or label" value="${esc(cQuery)}"></label>
 <select id="cSort" aria-label="Sort saves"><option value="recent">Recent first</option><option value="name">Name A–Z</option><option value="size">Largest first</option></select>
 <button id="cFav">${cIcon('star')} Favourites</button></div>
 <div class="saveScopes refineRow"><label>Show <select id="scopeChoices" aria-label="Type of save">${[['','All types'],['collections','Prop Collection'],['scenes','Scenes'],['poses','Poses & faces']].map(([k,t])=>`<option value="${k}" ${k===saveScope?'selected':''}>${t}</option>`).join('')}</select></label>
 ${warning?cJump('dashboard',cN(warning)+' scan warnings','triangle-alert'):''}
 ${state.scan.cancelled?'<span>Scan stopped. Refresh to check all files.</span>':''}
 <button id="homeShortcuts">${cIcon('gamepad-2')} Quick launch</button></div>
 <div id="cGrid"></div></section>`;
 $('#homeShortcuts').onclick=showLaunchers;
 const show=()=>{
  const q=cQuery.toLowerCase().trim();
  const base=saveScope?(moduleIndex.get(saveScope)||[]):all;
  const list=base.filter(x=>(!cOnlyFav||x.meta.favorite)&&(!q||StudioUI.searchText(x).includes(q)));
  list.sort((a,b)=>cSort==='size'?b.size-a.size:cSort==='name'?naturalNameCompare(a.name,b.name):b.modified-a.modified);
  $('#saveCount').textContent=cN(list.length);
  $('#scopeChoices').value=saveScope;
  $('#cFav').setAttribute('aria-pressed',String(cOnlyFav));
  const draw=rows=>!rows.length?(all.length?'<div class="panel emptySearch">No matching saves. <button id="resetFind">Clear filters</button></div>':state.library?'<p class="panel">No saves indexed yet. Check Dashboard for scan warnings.</p>':cEmpty('No game folder connected')):`<div class="cTiles">${rows.map(x=>`<button class="cTile" data-tone="${cardTone(x)}" data-file="${esc(x.id)}" title="${esc(x.path)}"><span class="cArt sensitive" data-category="${x.kind}">${hasPreview(x)?`<img loading="lazy" decoding="async" src="${previewURL(x)}" alt="">`:sectionIcon(x.kind)}</span><strong>${x.meta.favorite?cIcon('star'):''}${esc(x.name)}</strong><span><span>${esc(x.meta.creator||x.meta.category||cSections[x.kind])}</span>${bytes(x.size)}</span></button>`).join('')}</div>`;
  const display=()=>cPage('#cGrid',list,cOffset,24,draw,n=>{cOffset=n;display();$('.cRail').scrollIntoView({block:'start'})});display()
 };
 $('#cGrid').onclick=e=>{
  if(e.target.closest('#resetFind')){saveScope='';cOnlyFav=false;cOffset=0;$('#cFind').value=cQuery='';show();return}
  const b=e.target.closest('[data-file]');if(!b)return;
  const x=byId(b.dataset.file);if(!x)return;
  const y=window.scrollY;navigate(x.kind);selected=new Set([x.id]);library();detail(x.id,{label:'My library',run:()=>{$('#modal').close();navigate('home');window.scrollTo(0,y);$('#cGrid [data-file="'+CSS.escape(x.id)+'"]')?.focus({preventScroll:true})}})
 };
 $('#cSort').value=cSort;$('#cSort').onchange=e=>{cSort=e.target.value;cOffset=0;show()};
 $('#cFind').oninput=e=>{cQuery=e.target.value;cOffset=0;clearTimeout(searchTimer);searchTimer=setTimeout(()=>{if(page==='home'&&$('#cFind'))show()},100)};
 $('#cFav').onclick=()=>{cOnlyFav=!cOnlyFav;cOffset=0;show()};
 $('#scopeChoices').onchange=e=>{saveScope=e.target.value;cOffset=0;show()};show()
}
function showLaunchers(){
 modal('Quick launch',homeLaunchMarkup());
 bindLaunchButtons($('#homeLaunch'));
 $('#homeLaunchSettings').onclick=()=>{$('#modal').close();openShortcutSettings()}
}
function cHeading(title,description){return `<div class="cHeading"><h1>${title}</h1><p>${description}</p></div>`}
function companionOrganise(){
 $('#content').innerHTML=cHeading('Organise','Start with one library. Review the proposed paths before moving any files.')+`<div class="cThree">${[['collections','Group characters, outfits and props by their labels.'],['scenes','Keep each world separate. Group saves by project or theme.'],['media','Build folders from creators, file types and resolution.']].map(([k,t])=>{
 const files=moduleIndex.get(k)||[],has=k==='media'?state.media:state.library;
 return `<section class="panel cPlan">${sectionIcon(k)}<h2>${cSections[k]}</h2><p>${t}</p><h3>${cN(files.length)} files</h3><p>${cN(files.filter(x=>x.meta.creator||x.meta.category||x.meta.project||x.meta.theme).length)} with organisation labels</p>
 <div>${has&&files.length?`<button class="primary" data-jump="rule-${k}">Build a folder plan</button> `+cJump(k,'Browse'):has?cJump(k,'Browse'):cJump('overview','Connect folders')}</div></section>`}).join('')}</div>
 <div class="cTools panel"><h2>Library checks</h2>${cJump('duplicates',state.library?'Exact duplicates · Assets':'Exact duplicates · Media','copy')+cJump('versions','Scene versions','history')+cJump('audit','Check asset links','layers')+cJump('backup','Make a backup','file-archive')}</div>
 <div class="cHint">${cIcon('book-open')} Use folder rules on a small selection first. For large libraries, start in a subfolder and preview one batch at a time.</div>`
}

async function cVariant(action,args={}){
 const response=await fetch('/api/variant',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({action,...args})});
 const data=await response.json();if(!response.ok)throw Error(data.error||'Try another image');return data
}
function cCompare(x){
 if(privateMode)return modal('Previews hidden','<p>Turn on previews with the eye button to compare images.</p>');
 const why=wsProtection(x);if(why)return modal('Why this image is skipped','<p>'+esc(why)+'</p>');
 const longest=Math.max(x.width,x.height),png=x.ext==='.png';
 if(!png&&longest<=1024)return modal('Keep the original','<p>This JPEG is already 1K or smaller. Re-encoding can reduce quality.</p>');
 const sizes=[4096,2048,1024].filter(n=>n<longest);if(png)sizes.push(0);
 const def=longest>2048?2048:png?0:1024;
 modal('Preview resize',`<p>Check how much detail you lose before you resize. This preview can only save a separate copy.</p><p>${esc(x.path)}</p><div class="cChoices"><label>Longest side<select id="cLimit">${sizes.map(n=>`<option value="${n}" ${n===def?'selected':''}>${n||'Original'}</option>`).join('')}</select></label>
 <label>Format<select id="cFormat">${png?'<option value="png">PNG · lossless encoding</option>':''}<option value="jpg">JPEG · lossy</option></select></label>
 <label id="cQualityBox">JPEG quality (50 to 100)<input type="number" min="50" max="100" step="1" value="92" required id="cQuality"></label></div>
 <div class="cPair"><div>Original · ${bytes(x.size)}<div class="sensitive"><img src="/api/file?id=${encodeURIComponent(x.id)}" alt="Original"></div>${x.width} × ${x.height}</div><div id="cCandidate">Preview<div>Click Preview resize below to see the result.</div></div></div>
 <div class="cInspect"><button id="cZoom" aria-pressed="false">Inspect at 4×</button><small>Click a detail in either image to magnify both.</small></div>
 <div id="cVerdict" role="status" class="cHint">Resizing changes pixels. Metadata may be removed. Check for colour shifts, sharp edges and transparency before exporting.</div>
 <label class="checklabel spaced" id="cAccept"><input type="checkbox" id="cConfirm"> I checked the image and its role. This is safe to use as a separate JPEG.</label>
 <div class="formactions"><button id="cPreview" class="primary">Preview resize</button><button id="cSave" disabled>Save separate copy</button></div>`);
 const preview=$('#cPreview'),save=$('#cSave'),result=$('#cVerdict'),candidate=$('#cCandidate'),accept=$('#cConfirm'),dlg=$('#modal');
 let plan=null,revision=0;
 const pair=$('.cPair'),zoom=$('#cZoom');
 const magnify=(on,x=50,y=50)=>{
  pair.style.setProperty('--detail',x+'% '+y+'%');
  pair.classList.toggle('magnify',on);zoom.setAttribute('aria-pressed',String(on));zoom.textContent=on?'Fit both images':'Inspect at 4×'
 };
 zoom.onclick=()=>magnify(!pair.classList.contains('magnify'));
 pair.onclick=e=>{const box=e.target.closest('.sensitive');if(!box)return;
  const r=box.getBoundingClientRect();magnify(true,100*(e.clientX-r.left)/r.width,100*(e.clientY-r.top)/r.height)};

 const discard=()=>{if(plan)cVariant('discard',{token:plan.Token}).catch(()=>{});plan=null};
 const reset=()=>{revision++;discard();const jpg=$('#cFormat').value==='jpg';$('#cQualityBox').hidden=$('#cAccept').hidden=!jpg;accept.checked=false;save.disabled=true;candidate.innerHTML='Preview<div>Click Preview resize below to see the result.</div>';result.textContent=jpg?'JPEG discards detail and metadata. Only opaque colour images qualify.':'PNG preserves alpha. Resizing changes pixels and metadata may be removed.'};
 dlg.addEventListener('close',()=>{revision++;discard()},{once:true});
 $$('.cChoices select').forEach(el=>el.onchange=reset);$('#cQuality').oninput=reset;reset();
 const update=()=>save.disabled=!plan||plan.After>=plan.Before||(plan.Format==='jpg'&&!accept.checked);accept.onchange=update;
 preview.onclick=async()=>{
 if(!$('#cQualityBox').hidden&&!$('#cQuality').reportValidity())return;const ticket=++revision;discard();preview.disabled=save.disabled=true;accept.checked=false;candidate.innerHTML='Preview<div>Preparing a copy…</div>';result.textContent='Checking the source and comparing sizes…';
 try{
 const y=await cVariant('preview',{id:x.id,limit:+$('#cLimit').value,quality:$('#cQualityBox').hidden?92:+$('#cQuality').value,format:$('#cFormat').value});
 if(ticket!==revision||!preview.isConnected||!dlg.open){cVariant('discard',{token:y.Token}).catch(()=>{});return}
 plan=y;candidate.innerHTML=`${y.Format.toUpperCase()} · ${bytes(y.After)}<div class="sensitive"><img src="/api/variant?token=${y.Token}" alt="Proposed copy"></div>${y.OutWidth} × ${y.OutHeight}`;
 result.textContent=(y.After<y.Before?bytes(y.Before-y.After)+' smaller ('+((1-y.After/y.Before)*100).toFixed(1)+'%). ':'No size saving. Try another size or keep your original. ')+(y.CanJPEG?'':'JPEG unavailable for this image. ')+'Your original stays in place.';
 update()
 }catch(err){if(ticket===revision){result.textContent=err.message;candidate.innerHTML='Preview<div>Original kept</div>'}}finally{preview.disabled=false}
 };
 save.onclick=async()=>{if(!plan||save.disabled)return;save.disabled=preview.disabled=true;accept.disabled=true;$$('.cChoices select').forEach(s=>s.disabled=true);
 try{const p=await cVariant('save',{token:plan.Token});plan=null;if(!save.isConnected||!dlg.open)return;modal('Copy verified',`<p>Saved separately. Your library and game references are unchanged.</p><pre>${esc(p)}</pre><button id="cShow">Open exports folder</button>`);$('#cShow').onclick=()=>attempt(()=>cVariant('folder'))}
 catch(err){result.textContent=err.message;preview.disabled=false;accept.disabled=false;$$('.cChoices select').forEach(s=>s.disabled=false);update()}}
}
function installAdvice(p,targets){
 const tokens=s=>String(s||'').toLowerCase().split(/[^\p{L}\d]+/u).filter(w=>w.length>=3&&!['the','and','sav','wlsave','json','collections','mysaves'].includes(w));
 const labels=new Set(tokens([p.name,p.fileName,p.labels?.creator,p.labels?.category,p.labels?.tags].join(' ')));
 const ranked=targets.map(f=>{const title=f.split('/').pop(),terms=tokens(title);return {f,score:terms.filter(t=>labels.has(t)||labels.has(t.replace(/s$/,''))).length+(p.kind==='collections'&&p.characters>0&&/^characters?$/i.test(title)?2:0)}}).filter(t=>t.score&&t.f!==p.folder).sort((a,b)=>b.score-a.score);
 const good=ranked[0]&&ranked[0].score> (ranked[1]?.score||0);
 return (good||p.largeTextures)?`<div class="cHint">${p.largeTextures?'I found '+cN(p.largeTextures)+(p.largeTextures===1?' texture':' textures')+' at 4K or above. I checked images of 128 KiB or more. Review them in Optimise after installing. ':''}${good?`Suggested folder from name, labels or character count · ${esc(ranked[0].f)} <button data-suggest="${esc(p.id)}" data-folder="${esc(ranked[0].f)}">Use folder</button>`:''}</div>`:''
}

function compactLibrary(){
 document.querySelectorAll('.compactFolders').forEach(x=>x.remove());
 const box=$('.browserlayout'),heading=$('.folderheading');
 if(!box||!heading)return;
 const bar=document.createElement('div');bar.className='compactFolders';
 bar.innerHTML='<button id="directLabels">Manage labels</button>';
 bar.append(...heading.children);heading.remove();
 const shelf=page==='media'?$('#organisationBar'):$('#cShelf .cSub');
 if(shelf)shelf.append(bar);else box.before(bar);
 $('#directLabels').onclick=()=>labelCatalogDialog();
}
function compactOrganiser(){
 const editor=$('.organizerEditor');if(!editor)return;
 $('#modalContent .mascotIntro')?.remove();
 const fields=editor.querySelector('.classificationFields'),example=editor.querySelector('.organizerExample'),layers=$('#organizerLayers'),title=layers.previousElementSibling.previousElementSibling;
 const block=(tag,html)=>{const e=document.createElement(tag);e.className='orgBlock';e.innerHTML=html;return e};
 const templates=block('details','<summary>Use or save a template</summary>');
 templates.append(editor.querySelector('.fieldrow'),$('#organizerName').closest('label'),$('#saveOrganizer'));
 const how=block('section','<h3>2. How should I group them?</h3>');
 const custom=block('details','<summary>Customise folders, filenames and rules</summary>');
 const preset=$('#organizerPreset');
 how.append(preset.closest('label'),custom);
 custom.append(title,layers.previousElementSibling,layers,$('#organizerMappings').closest('details'),$('#organizerRename').closest('.fields'));
 preset.addEventListener('change',()=>{if(preset.value==='custom')custom.open=true});
 custom.open=preset.value==='custom';
 fields.before(templates,block('h3','1. Choose your files and destination'));
 fields.after(how);
 example.querySelector('h3').textContent='3. Check sample paths';
 $('#previewOrganizer').textContent='Review moves';
 $('#organizerScopeNotice').parentElement.classList.add('orgSafety');
}

function homeLaunchMarkup(){
 const rows=launcherRows().map((r,i)=>({r,i})).filter(({r})=>r.target);
 const pinned=rows.filter(({r})=>r.sidebar);
 const front=(pinned.length?pinned:rows).slice(0,3);
 const extra=rows.filter(x=>!front.includes(x));
 const link=({r,i})=>`<button data-launch-entry="${i}" title="${esc(r.name)}">${shortcutIconMarkup(r.icon,r.name,r.kind)}<span>${esc(r.name)}</span><b aria-hidden="true">${cIcon(r.kind==='game'||r.kind==='app'?'play':'external-link')}</b></button>`;
 return `<section class="panel" id="homeLaunch"><div><span>Games, tools & links</span><button id="homeLaunchSettings">${rows.length?'Edit':'+ Add shortcuts'}</button></div>
 ${front.map(link).join('')}${extra.length?`<details><summary>${extra.length} more ${extra.length===1?'shortcut':'shortcuts'}</summary>${extra.map(link).join('')}</details>`:''}</section>`
}
