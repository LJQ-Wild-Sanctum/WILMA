'use strict';

const folderPanelScroll = new Map();
let detectedGameFolder = null, detectionRequest = 0;
// Reviews can contain an entire selection without mounting thousands of rows.
// Every row remains available through paging; only the rendering is bounded.
function mountReviewPages(selector, rows, renderRow, afterRender=()=>{}, beforePage=()=>{}) {
 const container=document.querySelector(selector);if(!container)return;
 let offset=0;const size=100;
 const pager=document.createElement('div');pager.className='reviewPager inlinebuttons spaced';
 container.after(pager);
 const draw=()=>{
  container.innerHTML=rows.slice(offset,offset+size).map(renderRow).join('');container.scrollTop=0;
  pager.hidden=rows.length<=size;
  pager.innerHTML=`<button data-review-prev ${offset?'':'disabled'}>Previous</button><span>${rows.length?offset+1:0}–${Math.min(offset+size,rows.length)} of ${rows.length.toLocaleString()}</span><button data-review-next ${offset+size<rows.length?'':'disabled'}>Next</button>`;
  pager.querySelector('[data-review-prev]').onclick=()=>{beforePage();offset=Math.max(0,offset-size);draw()};
  pager.querySelector('[data-review-next]').onclick=()=>{beforePage();offset+=size;draw()};afterRender();
 };draw();
}
const gridDensity = () => ['small','medium','large'].includes(localStorage.getItem('wl-grid-density')) ? localStorage.getItem('wl-grid-density') : 'medium';

function prepareContentTutorial() {
 const tip=document.querySelector('#wilmaTutorial'),content=document.querySelector('#content');
 if(tip&&content&&content.contains(tip))content.before(tip);
}
function positionStartTutorial() {
 const slot=document.querySelector('#startTutorialMount'),tip=document.querySelector('#wilmaTutorial');
 if(slot&&tip)slot.append(tip);
}
function moddingLearningMarkup() {
 return `${Mascot.speech('Let’s make something for Wild Life.','Start with the right tools and a copy of your work. These steps help you export a game model and its textures into Blender. Wild Sanctum has more modding resources and people who can help.','pointing-calm')}
 <div class="moddingIntro"><img src="/modding-thumbnail.png" alt="Start modding Wild Life, with a blouse model and its textures"><section class="panel"><h2>Get the tools</h2><ul class="resourceList"><li>${resourceLink('blender','Blender 5.0 or newer')}</li><li>${resourceLink('psk-addon','Unreal PSK/PSA by DarklightGames')}<p>Install a release compatible with your Blender version through <b>Edit → Preferences → Get Extensions</b>.</p></li><li>${resourceLink('fmodel','FModel')} + ${resourceLink('wl-mappings','Wild Life mappings by Lucky')}<p>Choose the <code>.usmap</code> for your exact game build.</p></li><li>${resourceLink('weightpilot','WeightPilot')}<p>Optional, but highly recommended. This Discord link needs access to Wild Sanctum.</p></li></ul></section></div>
 <div class="moddingSteps"><section class="panel"><h2>1. Set up FModel</h2><ol><li>Open <b>Directory → Selector → Add Undetected Game</b>. Name it <b>Wild Life</b>, choose your game build folder and click <b>+</b>.</li><li>Select your profile and its Unreal Engine version. In <b>Settings → General</b>, enable <b>Local Mapping File</b> and choose the matching <code>.usmap</code>.<p class="notice">Example only: <code>2026.09.25_Shipping_Full_Build_1</code> uses <code>GAME_UE5_4</code> and <code>2026.09.25_Shipping_Full_Build_1.usmap</code>. Other builds may need different settings. Match your build exactly.</p></li><li>In <b>Settings → Export</b>, choose an <b>Output Directory</b> and set <b>Mesh Format</b> to <b>PSK/PSKX</b>.</li><li>In <b>Archives</b>, set <b>Loading mode</b> to <b>All</b> and click <b>Load</b>. Check the log for your mapping filename.</li></ol></section>
 <section class="panel"><h2>2. Export a model</h2><ol><li>Open <b>Folders → WildLifeC → Content → Meshes → Characters</b>.</li><li>Open a character folder, such as <b>Maya</b>. Switch to <b>Packages</b>, right-click <code>maya_skMeshAB2.uasset</code> and choose <b>Export → Model</b> or <b>Save Model</b>.</li><li>Import the exported <code>.psk</code> or <code>.pskx</code> into Blender using the PSK/PSA extension.</li></ol><p class="smallnote">Names and available menus can vary between game or tool versions.</p></section>
 <section class="panel"><h2>3. Export textures</h2><ol><li>In <b>Settings → Export</b>, choose <b>PNG</b> for <b>Texture Format</b>. Compression <b>0–3</b> is a quick export choice. Higher PNG compression can take longer and makes smaller files; it does <b>not</b> introduce image artifacts.</li><li>Open <b>Folders → WildLifeC → Content → Textures → Characters</b>. Look under <b>Costumes</b> for outfits or <b>Skin</b> for skin textures.</li><li>In <b>Packages</b>, right-click a texture and choose <b>Export → Texture</b>. Get <b>BaseColor</b> and <b>Normal</b> for each outfit part. <b>OcclusionRoughnessMetallic (ORM)</b> is optional. If <b>Export Immediately</b> is off, start the queued export.</li><li>Optional: ${resourceLink('xnconvert','XnConvert')} can make smaller JPG copies of opaque BaseColor images. JPG is lossy: keep your original PNGs, especially normal/ORM maps and images needing transparency.</li></ol><p class="smallnote">${resourceLink('png-reference','About PNG’s lossless compression')}</p></section></div>
 <section class="panel moddingCommunity"><h2>More tools, mods & help</h2><p><b>Lucky’s Wild Life Mod Manager</b> installs and manages compatible mods and offers a content marketplace. Check its supported game builds before using a mod.</p><div class="inlinebuttons">${resourceLink('wlmm','Get Lucky’s WLMM')}${resourceLink('lucky','Lucky’s page')}${resourceLink('wl-mappings','Get build mappings')}${resourceLink('sanctum','Join Wild Sanctum')}</div><p>Wild Sanctum has more modding information, resources and community help. WILMA’s guides are a starting point; a creator’s build-specific instructions take priority.</p></section>`;
}

function gridSizeMarkup() {
 return `<label class="gridSizeControl">Grid size <select id="gridDensity" aria-label="Grid size">${[['small','Small'],['medium','Medium'],['large','Large']].map(([v,n])=>`<option value="${v}" ${gridDensity()===v?'selected':''}>${n}</option>`).join('')}</select></label>`;
}
function storedPackageCard(p) {
 if(!p)return '';
 const name=p.installName||p.name;
 return `<article class="packageCard ${packageSelection.has(p.id)?'selected':''} ${!shelfUsable(p)?'problem':''}"><button class="packageCardOpen" data-open-package="${esc(p.id)}"><div class="packageCardPreview sensitive">${packageThumb(p)}</div><div class="packageCardInfo"><span class="packageBadge ${shelfInstalled(p)?'installed':''}">${packageBadge(p)}</span><b>${esc(name)}</b>${p.source?'<small class="packageSource">'+esc(p.source)+'</small>':''}<small>${p.kind==='scenes'?'Scene · '+esc(p.level):p.kind==='collections'?'Prop Collection':esc(p.fileName)}</small>${p.kind?`<span>${p.characters} character${p.characters===1?'':'s'} · ${p.props} prop${p.props===1?'':'s'}</span>`:''}<span>${bytes(p.size)} archive · ${p.filesCount||0} files</span>${p.installFolder?`<small>Install into ${esc(p.installFolder)}</small>`:''}${p.labels?.creator?`<small>Creator: ${esc(p.labels.creator)}</small>`:''}${p.allowChecksum?'<small class="conflictLabel">Checksum override enabled</small>':''}</div></button><label class="packageCardSelect"><input type="checkbox" data-select-package="${esc(p.id)}" ${packageSelection.has(p.id)?'checked':''}> Select</label></article>`;
}
function packagePreferencesDialog(ids,draft=null) {
 const byId=new Map((packageBook?.items||[]).map(p=>[p.id,p])),rows=ids.map(id=>byId.get(id)).filter(Boolean);if(!rows.length)return;
 draft??={rename:false,pattern:'{name}',folder:false,path:rows.every(p=>p.folderSuffix===rows[0].folderSuffix)?rows[0].folderSuffix||'':'',labels:{},allowChecksum:rows.every(p=>p.allowChecksum),checksumChanged:false};
 const roots=[...new Set(rows.filter(p=>p.kind).map(p=>p.kind==='scenes'?'MySaves/'+p.level:'Collections'))];
 const choices=new Map();
 for(const kind of ['collections','scenes'])for(const f of state.scan.folders[kind]||[]){
 const parts=f.split('/'),root=parts.splice(0,kind==='scenes'?2:1).join('/'),suffix=parts.join('/');
 if(suffix&&roots.some(r=>r.toLowerCase()===root.toLowerCase()))choices.set(suffix,true)
 }
 const folderChoices=[...choices.keys()].sort((a,b)=>a.localeCompare(b));
 modal('Choose install options',`<p>${rows.length} selected · Review the paths below. Your archives stay unchanged.</p>
 <div class="prepSteps">
 <section class="panel"><h3>1. Where should they go?</h3>
 <label>Install folder<select id="prepChoice"><option value="">Keep current destinations</option><option value="root">Top level of each game section</option>${folderChoices.map(f=>`<option value="f:${esc(f)}">${esc(f)}</option>`).join('')}<option value="custom">New folder…</option></select></label>
 <input type="checkbox" hidden id="prepareFolder" ${draft.folder?'checked':''}>
 <button id="prepNew">+ New folder</button>
 <label id="prepEdit">Folder name<input id="prepareFolderPath" value="${esc(draft.path)}" placeholder="My maps"></label>
 <small>Scenes stay in their world. Missing folders are created when you install.</small></section>
 <section class="panel"><h3>2. How should they appear?</h3>
 <label>Save names<select id="prepNames"><option value="">Keep current names</option><option value="number">Number the originals</option><option value="custom">Set my own names…</option></select></label>
 <input type="checkbox" hidden id="prepareRename" ${draft.rename?'checked':''}>
 <div id="prepPattern"><label>Name pattern<input id="prepareNamePattern" value="${esc(draft.pattern)}" placeholder="{name}"></label>
 <button id="prepOriginal">+ Original name</button> <button id="prepNumber">+ Number</button>
 <small>Try Studio - {name}. Use {n} for 1, 2, 3…</small></div>
 <small>Thumbnails follow the new names. Asset links stay the same.</small></section></div>
  <details class="panel spaced"><summary>Labels for this selection</summary><p class="smallnote spaced">Choose from your saved lists. Filled fields are added to each selected save after installation. Blank fields keep existing choices.</p><div class="fields spaced">${catalogFields.map(([key,name])=>`<label>${esc(name)}${catalogInput('prepare-label-'+key,key,draft.labels[key]||'','Keep existing',key==='tags')}</label>`).join('')}</div><button id="preparePackageLabels">Manage label lists…</button></details>
 <section class="notice spaced preparedExamples" id="preparedExamples" aria-live="polite"></section><details class="panel spaced"><summary>Archive checksum options</summary><p class="spaced">A checksum mismatch means the decoded bytes do not match the CRC recorded in the archive. It is not a malware verdict. An export may have incorrect CRC metadata, or the download may be damaged.</p><label class="checklabel spaced"><input type="checkbox" id="prepareAllowChecksum" ${draft.allowChecksum?'checked':''}> Allow CRC mismatches for these selected downloads. I trust their source and understand some files may be damaged.</label><p class="smallnote">Unreadable compressed data, wrong sizes, unsafe paths and changed installation copies still stop installation.</p></details>
 <div class="notice red spaced" id="preparePackageError" role="alert" hidden></div><div class="formactions"><button id="savePackagePreferences" class="primary">Save install choices</button></div>`,{label:'Back to content',run:openInstaller});
 bindCatalogChoices(document.querySelector('#modal'));
 const capture=()=>{draft.rename=document.querySelector('#prepareRename').checked;draft.pattern=document.querySelector('#prepareNamePattern').value;draft.folder=document.querySelector('#prepareFolder').checked;draft.path=document.querySelector('#prepareFolderPath').value;draft.allowChecksum=document.querySelector('#prepareAllowChecksum').checked;for(const [key] of catalogFields)draft.labels[key]=document.querySelector('#prepare-label-'+key).value.trim();return draft;};
 const examples=()=>{const d=capture();document.querySelector('#preparedExamples').innerHTML='<b>Where these saves will appear</b>'+rows.slice(0,3).map((p,i)=>{const name=d.rename?d.pattern.replace(/\{name\}|\{n\}/g,token=>token==='{name}'?p.name:String(i+1)):p.installName||p.name,base=p.kind==='scenes'?'MySaves/'+p.level:'Collections',destination=d.folder?base+(d.path?'/'+d.path:''):p.installFolder||base;return '<small>'+esc(p.kind?destination+'/'+name+'.json':name+' · destination type checked during review')+'</small>';}).join('');};
 document.querySelectorAll('#prepareRename,#prepareNamePattern,#prepareFolder,#prepareFolderPath').forEach(input=>input.addEventListener('input',examples));
 const dest=$('#prepChoice'),names=$('#prepNames'),pathField=$('#prepareFolderPath'),pattern=$('#prepareNamePattern');
 dest.value=draft.folder?(draft.path?(choices.has(draft.path)?'f:'+draft.path:'custom'):'root'):'';
 names.value=draft.rename?'custom':'';
 function previewOptions(){
 $('#prepareFolder').checked=!!dest.value;$('#prepEdit').hidden=dest.value!=='custom';
 $('#prepareRename').checked=!!names.value;$('#prepPattern').hidden=names.value!=='custom';examples();
 }
 dest.onchange=()=>{pathField.value=dest.value.startsWith('f:')?dest.value.slice(2):'';previewOptions();if(dest.value==='custom')pathField.focus()};
 $('#prepNew').onclick=()=>{const parent=dest.value.startsWith('f:')?dest.value.slice(2)+'/':'';dest.value='custom';pathField.value=parent;previewOptions();pathField.focus()};
 names.onchange=()=>{if(names.value==='number')pattern.value='{n} - {name}';previewOptions();if(names.value==='custom'){pattern.focus();pattern.select()}};
 for(const [id,token] of [['prepOriginal','{name}'],['prepNumber','{n}']])$('#'+id).onclick=()=>{pattern.setRangeText(token,pattern.selectionStart,pattern.selectionEnd,'end');pattern.focus();examples()};
 previewOptions();
 document.querySelector('#prepareAllowChecksum').onchange=()=>draft.checksumChanged=true;
 document.querySelector('#preparePackageLabels').onclick=()=>{capture();labelCatalogDialog(()=>packagePreferencesDialog(ids,draft));};
 document.querySelector('#savePackagePreferences').onclick=async()=>{
  const d=capture(),prefs={labels:d.labels};if(d.rename)prefs.namePattern=d.pattern;if(d.folder)prefs.folder=d.path;if(d.checksumChanged)prefs.allowChecksum=d.allowChecksum;
  const b=document.querySelector('#savePackagePreferences');b.disabled=true;
  try{await api('packagepreferences',{ids,packagePrefs:prefs});await loadPackages();document.querySelector('#modal').close();drawPackageDashboard();packageMessage('Choices saved. Select Review installation when you’re ready. Your original archives are unchanged.');}
  catch(e){document.querySelector('#preparePackageError').hidden=false;document.querySelector('#preparePackageError').textContent=e.message;b.disabled=false;}
 };
}
function retryTrustedPackages(ids) {
 const all=(installSession?.packages||[]).map(p=>p.storedID).filter(Boolean);
 modal('Use this download despite its CRC warning?',`<p>The archive’s recorded checksum does not match its decoded data. This does not identify malware, but it can mean damaged content. WILMA can continue only if the expected number of bytes can still be read.</p><label class="checklabel spaced"><input id="trustArchiveCRC" type="checkbox"> I trust this source and accept that some files may be damaged.</label><div class="formactions"><button id="retryTrustedArchive" class="primary" disabled>Allow CRC warning and retry</button></div>`,{label:'Back to options',run:drawInstallReview});
 document.querySelector('#trustArchiveCRC').onchange=e=>document.querySelector('#retryTrustedArchive').disabled=!e.target.checked;
 document.querySelector('#retryTrustedArchive').onclick=()=>attempt(async()=>{await api('packagepreferences',{ids,packagePrefs:{allowChecksum:true}});await loadPackages();await reviewShelfPackages(all);});
}
function bindGridSize() {
 document.querySelectorAll('.grid,.packageGrid').forEach(el=>el.dataset.density=gridDensity());
 const control=document.querySelector('#gridDensity');if(control)control.onchange=()=>{localStorage.setItem('wl-grid-density',control.value);document.querySelectorAll('.grid,.packageGrid').forEach(el=>el.dataset.density=control.value);};
}
// Keep the two intake views independent from Library and from each other.
// A numeric preference is an actual page size. "all" is not a large guess.
function intakePreference(key){
 return 'wl-intake-'+intakeView+'-'+key;
}
function intakeSize(){
 const saved=ViewPrefs.getItem(intakePreference('size'));
 if(saved==='all')return 'all';
 const n=Number(saved);
 return Number.isSafeInteger(n)&&n>0?n:60;
}
function intakeCards(){
 const view=ViewPrefs.getItem(intakePreference('view'));
 return view?view==='cards':intakeView==='added';
}
function intakePageSizeMarkup(){
 const cards=intakeCards(),size=intakeSize(),all=size==='all';
 const density=ViewPrefs.getItem(intakePreference('density'))||'medium';
 return `<div class="intakeLine intakeDisplay">
   <div role="group" aria-label="View" class="intakeMode">
    <button id="intakeCards" data-intake-view="cards" aria-pressed="${cards}">${cIcon('layout-grid')} Cards</button>
    <button id="intakeList" data-intake-view="list" aria-pressed="${!cards}">${cIcon('list')} List</button>
   </div>
   <label class="intakeSizeLabel">${cards?'Card':'Row'} size
   <select id="intakeDensity">${['small','medium','large'].map(k=>`<option value="${k}" ${k===density?'selected':''}>${k[0].toUpperCase()+k.slice(1)}</option>`).join('')}</select></label>
   <div class="intakePerPage">
    <label for="intakePageSize">Files per page</label>
    <input id="intakePageSize" type="number" min="1" step="1" placeholder="All" value="${all?'':size}">
    <button id="applyIntakePageSize" title="Apply page size" aria-label="Apply page size" hidden>${cIcon('arrow-right')}</button>
    <button id="intakeShowAll" aria-pressed="${all}" title="Show every match on one page">All</button>
   </div>
  </div>`;
}
function bindIntakePageSize(){
 const input=$('#intakePageSize'),apply=$('#applyIntakePageSize');
 if(!input)return;
 const changeSize=next=>{
  if(next!=='all'&&(!Number.isSafeInteger(next)||next<=0)){
   toast('Enter a positive whole number or choose All.',true);input.focus();return;
  }
  ViewPrefs.setItem(intakePreference('size'),String(next));
  if(intakeView==='downloads'){downloadsOffset=0;void refreshDownloads()}
  else {intakeOffset=0;drawPackageDashboard()}
 };
 input.oninput=()=>{apply.hidden=false};
 input.onkeydown=e=>{
  if(e.key==='Enter'){e.preventDefault();changeSize(input.valueAsNumber)}
  if(e.key==='Escape'){input.value=intakeSize()==='all'?'':intakeSize();apply.hidden=true}
 };
 apply.onclick=()=>changeSize(input.valueAsNumber);
 $('#intakeShowAll').onclick=()=>changeSize('all');
 const grid=$('.intakeDesk .packageGrid'),density=$('#intakeDensity');
 if(grid)grid.dataset.density=density.value;
 density.onchange=()=>{ViewPrefs.setItem(intakePreference('density'),density.value);if(grid)grid.dataset.density=density.value};
 for(const button of $$('[data-intake-view]'))button.onclick=()=>{
  if(button.getAttribute('aria-pressed')==='true')return;
  ViewPrefs.setItem(intakePreference('view'),button.dataset.intakeView);
  drawPackageDashboard();
  document.getElementById(button.id)?.focus({preventScroll:true});
 };
}

function rememberFolderPanelScroll(){
 const row=$('.foldertiles');
 if(row?.dataset.viewKey&&row.clientWidth)folderPanelScroll.set(row.dataset.viewKey,row.scrollLeft);
}
function mountFolderPanelLayout(){
 const row=$('.foldertiles');
 if(!row)return;
 row.dataset.viewKey=JSON.stringify([libraryViewKey(),folder,query]);
 FolderStrip.mount(row,folderPanelScroll.get(row.dataset.viewKey)||0);
}
// Blank-space selection preserves item drag-and-drop in library grids. Incoming
// content also supports starting the selection rectangle on a card.
function bindMarqueeSelection(grid,options) {
 if(!grid||grid.dataset.marqueeBound)return;grid.dataset.marqueeBound='1';let drag=null,suppressClick=false;
 grid.addEventListener('click',e=>{if(suppressClick){e.preventDefault();e.stopImmediatePropagation();suppressClick=false;}},true);
 grid.addEventListener('pointerdown',e=>{
  if(e.button!==0||e.target.closest('input,select,textarea,label,a,[data-incoming-preview]'))return;
  const card=e.target.closest(options.cardSelector);if(card&&!options.fromCards)return;
  if(e.target.closest('button')&&!card)return;
  const cards=[...grid.querySelectorAll(options.cardSelector)];if(!cards.length)return;
  drag={x:e.pageX,y:e.pageY,pointer:e.pointerId,cards,initial:new Map(cards.map(c=>[options.id(c),options.selected(options.id(c))])),add:e.ctrlKey||e.metaKey||e.shiftKey,active:false,box:null};
 });
 grid.addEventListener('dragstart',e=>{if(drag&&options.fromCards)e.preventDefault();});
 grid.addEventListener('pointermove',e=>{
  if(!drag||drag.pointer!==e.pointerId)return;
  const sx=drag.x-scrollX,sy=drag.y-scrollY;
  if(!drag.active&&Math.hypot(e.clientX-sx,e.clientY-sy)<7)return;
  if(!drag.active){drag.active=true;drag.box=document.createElement('div');drag.box.className='selectionRectangle';document.body.append(drag.box);grid.setPointerCapture(e.pointerId);document.body.classList.add('marqueeSelecting');}
  e.preventDefault();const left=Math.min(sx,e.clientX),top=Math.min(sy,e.clientY),right=Math.max(sx,e.clientX),bottom=Math.max(sy,e.clientY);
  Object.assign(drag.box.style,{left:left+'px',top:top+'px',width:(right-left)+'px',height:(bottom-top)+'px'});
  for(const c of drag.cards){const b=c.getBoundingClientRect(),id=options.id(c),hit=b.right>=left&&b.left<=right&&b.bottom>=top&&b.top<=bottom,on=hit||(drag.add&&drag.initial.get(id));options.set(id,on);c.classList.toggle('selected',on);if(c.getAttribute('role')==='checkbox')c.setAttribute('aria-checked',String(on));const check=c.querySelector('input[type=checkbox]');if(check)check.checked=on;}
  if(e.clientY>innerHeight-30)scrollBy(0,18);else if(e.clientY<30)scrollBy(0,-18);
 });
 const end=e=>{if(!drag||drag.pointer!==e.pointerId)return;const active=drag.active;drag.box?.remove();drag=null;document.body.classList.remove('marqueeSelecting');if(active){suppressClick=true;setTimeout(options.commit,0);}};
 grid.addEventListener('pointerup',end);grid.addEventListener('pointercancel',end);grid.addEventListener('lostpointercapture',end);
}
function bindLibraryMarquee() {
 bindMarqueeSelection(document.querySelector('#results .grid'),{cardSelector:'[data-card]',fromCards:false,id:c=>c.dataset.card,selected:id=>selected.has(id),set:(id,on)=>on?selected.add(id):selected.delete(id),commit:refreshSelectionUI});
}
function assetStorageGuideMarkup() {
 return `<details class="panel assetStorageGuide"><summary>Why does CustomAssets keep growing?</summary><div class="wilmaSpeech assetStorageCopy">${Mascot.image('thinking-question')}<div><p>Different downloads can include identical meshes and textures in different folders. Scenes and Prop Collections may each point to a different copy.</p><p>I can find byte-for-byte matches and help you see where each path is used. Matching filenames or sizes alone aren’t enough. Deleting a matching folder can break content that still points there.</p><button id="assetStorageDuplicates" class="primary">Check repeated asset files</button><p class="smallnote">This is a read-only report. It does not remove files or rewrite game saves.</p></div></div></details>`;
}
function bindIntakeMarquee(gridId,commit){
 const grid=$(gridId);if(!grid)return;
 // Resolve on demand so newly appended batches participate too.
 const identity=card=>card.querySelector('[data-select-package],[data-select-incoming]');
 const selectedSet=box=>box.hasAttribute('data-select-package')?packageSelection:incomingSelected();
 bindMarqueeSelection(grid,{
  cardSelector:'.packageCard:not(:has(input:disabled))',fromCards:true,id:identity,
  selected:box=>selectedSet(box).has(box.dataset.selectPackage||box.dataset.selectIncoming),
  set:(box,on)=>{
   const id=box.dataset.selectPackage||box.dataset.selectIncoming,set=selectedSet(box);
   if(on)set.add(id);else set.delete(id);
  },commit
 });
}

