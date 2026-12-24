'use strict';

// A section keeps its place for this session. Keys include the connected root so
// switching Media libraries never reuses another library's selection.
const libraryViews = new Map(), workspacePanels = new Map();
let selectionAnchor = '', renderedLibraryItems = [], deferredWorkspace = null, mediaWorkspaceLoading = '';
const isLibraryPage = kind => ['collections', 'scenes', 'poses', 'assets', 'media'].includes(kind);
const emptyMediaRanges = () => ({durationMin:'', durationMax:'', sizeMin:'', sizeMax:''});
function libraryViewKey(kind=page) { return kind + ':' + (kind === 'media' ? state.media : state.library); }
function workspacePanelState() {
 const key=libraryViewKey();
 if(!workspacePanels.has(key))workspacePanels.set(key,{filtersOpen:false});
 return workspacePanels.get(key);
}
function rememberLibraryView() {
 if(!isLibraryPage(page))return;
 if(deferredWorkspace?.key===libraryViewKey())return;
 libraryViews.set(libraryViewKey(),{tab,query,folder,sort,filter,projectFilter,chapterFilter,tagFilter,albumFilter,offset,includeSubfolders,
  scanAt:state.scan.at,selected:[...selected],organisationFilters:structuredClone(organisationFilters),mediaRangeFilters:{...mediaRangeFilters},
  durationGroupSeconds,scroll:window.scrollY,anchor:selectionAnchor,folderTabs:[...(folderTabs[page]||[])],
  expandedFolders:[...openFolders].filter(key=>key.startsWith(page+':'))});
}
function restoreLibraryView(view) {
 if(!view)return;
 ({tab,query,folder,sort,filter,projectFilter,chapterFilter,tagFilter,albumFilter,offset,includeSubfolders}=view);
 if(folder&&!folderData.get(page)?.has(folder))folder='';
 selected=new Set(view.scanAt===state.scan.at?view.selected.filter(id=>byId(id)?.kind===page):[]);
 organisationFilters=structuredClone(view.organisationFilters);
 mediaRangeFilters={...view.mediaRangeFilters};durationGroupSeconds=view.durationGroupSeconds;selectionAnchor=view.anchor;
 folderTabs[page]=(view.folderTabs||[]).filter(f=>folderData.get(page)?.has(f));
 openFolders=new Set([...openFolders].filter(key=>!key.startsWith(page+':')).concat(view.expandedFolders||[]));
}
function cancelDeferredWorkspace(){if(deferredWorkspace?.key===libraryViewKey())deferredWorkspace=null;}
function restoreDeferredWorkspace(){
 if(!deferredWorkspace||state.scan.running||deferredWorkspace.key!==libraryViewKey())return;
 const view=deferredWorkspace.view;deferredWorkspace=null;restoreLibraryView(view);
 requestAnimationFrame(()=>window.scrollTo(0,view.scroll||0));
}
async function switchMediaWorkspace(id) {
 cutFiles=[];dragIDs=[];selectionAnchor="";pendingTool="";
 rememberLibraryView();
 mediaWorkspaceLoading=(state.mediaLibraries||[]).find(l=>l.id===id)?.path||'';library();
 try{await api('medialibrary',{kind:'select',mediaLibrary:{id}});}catch(error){mediaWorkspaceLoading='';library();throw error;}
 if(page!=='media'){await load();render();return;}
 query='';folder='';filter='all';albumFilter=null;projectFilter='';chapterFilter='';tagFilter='';sort='order';offset=0;
 selected.clear();organisationFilters={};mediaRangeFilters=emptyMediaRanges();selectionAnchor='';folderTabs.media=[];
 await load();const view=libraryViews.get(libraryViewKey());
 if(view&&state.scan.running){deferredWorkspace={key:libraryViewKey(),view};render();window.scrollTo(0,0);}
 else{deferredWorkspace=null;restoreLibraryView(view);render();requestAnimationFrame(()=>window.scrollTo(0,view?.scroll||0));}
}
function remapRememberedFolderViews(change){
 const key=libraryViewKey(change.kind),trash=change.to.startsWith('.wlstudio-recovery/');
 const matches=path=>path===change.from||path.startsWith(change.from+'/');
 const remap=path=>matches(path)?change.to+path.slice(change.from.length):path;
 const views=[libraryViews.get(key),deferredWorkspace?.key===key?deferredWorkspace.view:null].filter(Boolean);
 for(const view of views){
  view.folder=trash&&matches(view.folder)?change.from.slice(0,change.from.lastIndexOf('/')):remap(view.folder);
  view.folderTabs=(view.folderTabs||[]).filter(f=>!trash||!matches(f)).map(remap);
  view.expandedFolders=(view.expandedFolders||[]).filter(f=>!trash||!matches(f.slice(change.kind.length+1))).map(f=>change.kind+':'+remap(f.slice(change.kind.length+1)));
  view.selected=view.selected.filter(id=>!trash||!matches(id.slice(change.kind.length+1))).map(id=>change.kind+':'+remap(id.slice(change.kind.length+1)));
 }
}

// Only carry this breadcrumb through an open chain of library tool dialogs.
// The context includes the section and its root. A later unrelated dialog
// must not inherit it, even when it happens to have exactly the same title.
let currentLibraryTool=null;
function libraryToolBack(){
 if(!currentLibraryTool)return null;
 if(!currentLibraryTool.initial && !$('#modal').open || currentLibraryTool.key!==libraryViewKey()){
  currentLibraryTool=null;return null
 }
 currentLibraryTool.initial=false;
 return currentLibraryTool
}
function libraryToolsDialog() {
 currentLibraryTool=null;
 const media=page==='media', assets=page==='assets';
 const tool=(id,title,description,disabled=false)=>`<button id="${id}" class="workspaceTool" ${disabled?'disabled':''}><b>${title}</b><span>${description}</span><i aria-hidden="true">→</i></button>`;
 const group=(title,body)=>`<section class="workspaceToolGroup"><h3>${title}</h3><div>${body}</div></section>`;
 const organise=['collections','scenes','media'].includes(page)?group('Organise',tool('organiseWithWilma','Organise with Wilma','Build folder rules from labels and file properties. Preview every move.')+
  tool('manageLabels','Manage label lists','Prepare creators, categories, themes and series to use across files.')):'';
 const review=group('Review & clean up',tool('findExactDuplicates','Find duplicates','Find identical file contents, then choose the copies to remove.')+
  (media?tool('mediaVersions','Find similar versions','Compare different sizes or encodes. Review each match before deleting.')+
   tool('openSavedVersions','Open saved matches','Reopen your last report without scanning the library again.')+
   tool('rebuildSavedVersions','Rebuild from saved analysis','Compare existing visual samples without decoding videos again.'):''));
 const read=media?group('Read media',tool(state.videoTools?'analyseMedia':'enableVideoTools',state.videoTools?'Read media details & previews':'Enable video tools',
  state.videoTools?'Read dimensions and duration, with optional previews. Completed work is reused.':'Most clips show a preview automatically. Add support for more formats, analysis and editing.')):
  assets?group('Inspect assets',tool('toolAssetAudit','Check asset links','See which scenes and collections use your custom imports.')+
   tool('toolTextureReview','Texture review','Review large textures and their estimated memory use.')):'';
 const install=['collections','scenes','assets'].includes(page)?group('Add content',tool('libraryInstall','Install content','Open your incoming packages and review an installation.')):'';
 modal('Library tools',`<div class="workspaceToolIntro">${Mascot.image('pointing')}<div><b>${esc(modules.find(m=>m[0]===page)?.[2])}</b><p>Choose a library task. To move, rename, label or edit specific files, select them in the browser.</p></div></div>${organise}${review}${read}${install}`);
 const source=page,key=libraryViewKey();
 const bind=(id,fn)=>$('#'+id)?.addEventListener('click',()=>{
  const scroll=$('#modal').scrollTop;
  const origin={key,label:'Back to Library tools',run:()=>{
   if(key!==libraryViewKey(source)){ $('#modal').close();return }
   if(page!==source)navigate(source,'browse',true);
   libraryToolsDialog();
   $('#modal').scrollTop=scroll;
   const control=$('#'+id);control?.focus({preventScroll:true})
  }};
  currentLibraryTool=origin;
  fn(origin)
 });
 bind('organiseWithWilma',()=>organizerDialog());bind('manageLabels',()=>labelCatalogDialog());
 bind('findExactDuplicates',()=>startAnalysis('duplicates'));bind('mediaVersions',()=>mediaAnalysisDialog(true));
 bind('analyseMedia',()=>mediaAnalysisDialog(false));bind('enableVideoTools',videoToolsDialog);
 bind('openSavedVersions',()=>attempt(async()=>mediaVersionsReport(await api('mediasavedreport'))));
 bind('rebuildSavedVersions',()=>startAnalysis('mediacachedversions',[]));
 bind('toolAssetAudit',origin=>{
  wsSync();
  if(wsLinks||state.scan.running||state.scan.cancelled)return wsAudit();
  $('#modal').close();
  wsMapNow(false,()=>{
   if(key===libraryViewKey())currentLibraryTool={...origin,initial:true};
   wsAudit()
  })
 });
 bind('toolTextureReview',textureReview);
 bind('libraryInstall',origin=>{
  currentLibraryTool=null;
  openInstaller();
  // Install is a full page rather than another sheet.
  const link=document.createElement('button');
  link.id='backToLibraryTools';link.textContent='← '+origin.label;
  $('#content').before(link);
  const changes=new MutationObserver(()=>{
   if(page!=='packages'||libraryViewKey(source)!==key){changes.disconnect();link.remove()}
  });
  changes.observe(document.body,{attributes:true,attributeFilter:['data-room']});
  link.onclick=()=>{changes.disconnect();link.remove();origin.run()}
 });
}

function libraryBreadcrumb() {
 const entries=folderData.get(page)||new Map(),parts=folder.split('/'),crumbs=[];
 parts.forEach((part,i)=>{const path=parts.slice(0,i+1).join('/');if(entries.has(path)&&path)crumbs.push([path,folderLabel(path)]);});
 return `<div class="folderbreadcrumb"><nav aria-label="Folder path"><button data-all-folders ${folder?'':'aria-current="location"'}>All files</button>${crumbs.map(([path,label])=>`<span aria-hidden="true">/</span>${path===folder?`<b aria-current="location" title="${esc(path)}">${esc(label)}</b>`:`<button data-folder="${esc(path)}" title="${esc(path)}">${esc(label)}</button>`}`).join('')}</nav>${folder?`<div class="folderContextTools"><button id="folderUp" title="Open the folder this folder is inside">↑ Go up one folder</button><label class="checklabel"><input id="includeSubfolders" type="checkbox" ${includeSubfolders?'checked':''}> Subfolders</label><button id="setCurrentCover">Folder cover</button>${folderRenameAllowed(folder)?'<button id="currentFolderTools">Folder tools</button>':''}</div>`:''}</div>`;
}
function libraryTabsMarkup() {
 return `<div class="foldertabs" aria-label="Open folders"><button data-all-folders class="${!folder?'active':''}">All files</button>${(folderTabs[page]||[]).map(f=>`<span class="foldertab ${folder===f?'active':''}"><button data-folder="${esc(f)}" data-drop-folder="${esc(f)}" title="${esc(f)}">▰ ${esc(folderLabel(f))}</button><button data-close-folder-tab="${esc(f)}" aria-label="Close folder tab ${esc(folderLabel(f))}" title="Close tab">×</button></span>`).join('')}</div>`;
}
function libraryHasFilters() {
 return !!(albumFilter||query||filter!=='all'||projectFilter||chapterFilter||tagFilter||Object.values(organisationFilters).some(v=>v.length)||
  (page==='media'&&Object.values(mediaRangeFilters).some(v=>v!=='')));
}
function clearLibraryFilters() {
 cancelDeferredWorkspace();
 clearTimeout(searchTimer);query='';filter='all';albumFilter=null;projectFilter='';chapterFilter='';tagFilter='';organisationFilters={};
 if(page==='media')mediaRangeFilters=emptyMediaRanges();offset=0;library();$('#search')?.focus({preventScroll:true});
}
function activeLibraryFiltersMarkup() {
 const chips=albumFilter?[`<span>Album · ${esc(albumFilter.label)}</span>`]:[];
 for(const [key,values] of Object.entries(organisationFilters))for(const value of values)chips.push(`<button class="activeFilter" data-remove-filter="${esc(key)}" data-filter-value="${esc(value)}" aria-label="Remove ${esc(key)} filter: ${esc(value)}">${esc(value)} <span aria-hidden="true">×</span></button>`);
 if(page==='media')for(const [key,value] of Object.entries(mediaRangeFilters))if(value!==''){
  const labels={durationMin:'Duration ≥',durationMax:'Duration ≤',sizeMin:'Size ≥',sizeMax:'Size ≤'};
  chips.push(`<button class="activeFilter" data-remove-range="${key}" aria-label="Remove ${esc(labels[key])} ${esc(value)} filter">${labels[key]} ${esc(value)} ${key.startsWith('size')?'MB':'s'} <span aria-hidden="true">×</span></button>`);
 }
 return `<div class="activeLibraryFilters" ${libraryHasFilters()?'':'hidden'}>${chips.join('')}<button id="resetLibraryFilters" class="textbutton">Clear search & filters</button></div>`;
}
function mountLibraryFilters(all) {
 const box=$('#libraryFilters');if(!box)return;
 const panel=workspacePanelState();box.hidden=!panel.filtersOpen;
 const button=$('#toggleLibraryFilters');
 const count=Object.values(organisationFilters).reduce((n,v)=>n+v.length,0)+(page==='media'?Object.values(mediaRangeFilters).filter(v=>v!=='').length:0);
 button.textContent='Filters'+(count?' ('+count+')':'');button.classList.toggle('active',count>0);button.setAttribute('aria-expanded',String(!box.hidden));
 button.onclick=()=>{panel.filtersOpen=!panel.filtersOpen;mountLibraryFilters(all);};
 if(!panel.filtersOpen)return;
 const choices=organisationFilterMarkup(all);
 box.innerHTML=`<div class="filterPanelHeading"><b>Filter this view</b><small>Choose several values. Different groups work together.</small><button id="closeLibraryFilters" aria-label="Close filters">×</button></div><div id="organisationFilters" class="organisationFilters">${choices}</div>${!choices?'<p class="smallnote">Create and assign labels to filter by creator, category, theme or status. Favourites and missing thumbnails are available in the file toolbar.</p>':''}`;
 if(page==='media')mountMediaReviewTools(box);
 $('#closeLibraryFilters').onclick=()=>{panel.filtersOpen=false;box.hidden=true;button.setAttribute('aria-expanded','false');button.focus({preventScroll:true});};
 box.querySelectorAll('[data-organisation-filter]').forEach(el=>el.onchange=()=>{
  const open=[...box.querySelectorAll('.labelFilter[open]')].map(d=>d.dataset.filterGroup);
  const key=el.dataset.organisationFilter,values=organisationFilters[key]||[];
  cancelDeferredWorkspace();
  organisationFilters[key]=el.checked?[...new Set([...values,el.value])]:values.filter(v=>v!==el.value);
  offset=0;library();$('#libraryFilters').querySelectorAll('.labelFilter').forEach(d=>d.open=open.includes(d.dataset.filterGroup));
 });
 box.querySelectorAll('[data-filter-search]').forEach(input=>input.oninput=()=>input.parentElement.querySelectorAll('.filterChip').forEach(label=>label.hidden=!label.textContent.toLowerCase().includes(input.value.toLowerCase())));
}

function selectionMarkup(items,visible) {
 const assets=page==='assets',folders=['collections','scenes','media'].includes(page),visibleIDs=new Set(visible.map(x=>x.id));
 const outside=[...selected].filter(id=>!visibleIDs.has(id)).length;
 const count=selected.size?`<b aria-live="polite">${selected.size.toLocaleString()} selected${outside?` <small>· ${outside.toLocaleString()} outside this page</small>`:''}</b>`:
  `<b>${items.length.toLocaleString()} files</b><small class="selectionHint">Shift-click selects a range.</small>`;
 const tools=assets?`<button id="usedBy" ${selected.size===1?'':'disabled'}>Where used?</button>${selected.size===1&&['.wlsave','.zip'].includes(byId([...selected][0])?.ext)?'<button id="packageInspect">Inspect import</button>':''}`:
  `${folders?'<button data-op="move" class="primary">Move to folder</button>':''}<button data-op="rename">Rename</button>${['media','collections','scenes'].includes(page)?'<button id="classifySelection">Label</button>':''}${page==='scenes'&&selected.size>1?'<button id="groupSceneVersions">Group versions</button>':''}${page==='media'&&selected.size===1?'<button id="editMediaSelection">Edit / create</button>':''}<button id="moreTools">More tools</button><button data-op="trash" class="danger">Delete to recovery</button>`;
 return `<div class="selectinfo"><div class="selectionButtons"><button id="selectAll" ${visible.length?'':'disabled'} title="Select all files shown on this page">Select page</button><button id="clearSelection" ${selected.size?'':'disabled'}>Deselect all</button></div>${count}${cutFiles.length&&folders?`<button id="pasteFiles" class="primary">Move ${cutFiles.length} here</button>`:''}</div>${selected.size?`<div class="selectiontools" aria-label="Actions for selected files">${tools}</div>`:''}`;
}
function bindSelectionTools(visible) {
 const selectAll=$('#selectAll');if(!selectAll)return;
 selectAll.onclick=()=>{cancelDeferredWorkspace();visible.forEach(x=>selected.add(x.id));refreshSelectionUI();};
 $('#clearSelection')?.addEventListener('click',()=>{selected.clear();pendingTool='';selectionAnchor='';refreshSelectionUI();});
 $('#pasteFiles')?.addEventListener('click',()=>{if(!folder&&page!=='media'){toast('Choose a destination folder first.');return}moveToFolder(cutFiles,folder);});
 $$('.selectionbar [data-op]').forEach(b=>b.onclick=()=>operation(b.dataset.op));
 $('#moreTools')?.addEventListener('click',()=>manageSelection());
 $('#classifySelection')?.addEventListener('click',()=>organiserLabels());
 $('#groupSceneVersions')?.addEventListener('click',()=>sceneVersionGroupDialog());
 $('#editMediaSelection')?.addEventListener('click',()=>openMediaEditor([...selected][0]));
 $('#usedBy')?.addEventListener('click',()=>{if(requireSelection('Where used?',1))showUsedBy([...selected][0]);});
 $('#packageInspect')?.addEventListener('click',()=>{if(requireSelection('Inspect import',1))packageInspect([...selected][0]);});
}
function refreshSelectionUI() {
 if(!$('#results')||!$('#selectionBar'))return;
 const focused=document.activeElement?.id;
 $$('#results [data-select]').forEach(input=>input.checked=selected.has(input.dataset.select));
 $$('#results [data-card]').forEach(el=>{const on=selected.has(el.dataset.card);el.classList.toggle('selected',on);});
 $$('#results [data-drag-item]').forEach(el=>el.classList.toggle('selectedrow',selected.has(el.dataset.dragItem)));
 const items=renderedLibraryItems,visible=items.slice(offset,offset+pageSize);
 $('#selectionBar').innerHTML=selectionMarkup(items,visible);$('#selectionBar').classList.toggle('hasSelection',selected.size>0);bindSelectionTools(visible);
 if(focused&&['selectAll','clearSelection'].includes(focused))($('#'+focused)||$('#selectAll'))?.focus({preventScroll:true});
 Tutorial.refresh();
}
function chooseLibraryItem(id,on,range=false) {
 cancelDeferredWorkspace();
 if(range&&selectionAnchor){
  const items=renderedLibraryItems,a=items.findIndex(x=>x.id===selectionAnchor),b=items.findIndex(x=>x.id===id);
  if(a>=0&&b>=0){
   const start=Math.min(a,b),end=Math.max(a,b);
   if(end-start>=10000){toast('Select a range of up to 10,000 files at a time.',true);refreshSelectionUI();return;}
   items.slice(start,end+1).forEach(x=>on?selected.add(x.id):selected.delete(x.id));
  }else on?selected.add(id):selected.delete(id);
 }else{on?selected.add(id):selected.delete(id);selectionAnchor=id;}
 refreshSelectionUI();
}

function bindWorkspaceNavigation() {
 $('#folderUp')?.addEventListener('click',()=>{const parent=folder.includes('/')?folder.slice(0,folder.lastIndexOf('/')):'';selectFolder(folderData.get(page)?.has(parent)?parent:'');});
 $$('[data-close-folder-tab]').forEach(b=>b.onclick=()=>{
  const f=b.dataset.closeFolderTab;folderTabs[page]=(folderTabs[page]||[]).filter(v=>v!==f);
  if(folder===f)selectFolder(folderTabs[page].at(-1)||'');else library();
 });
 $('#resetLibraryFilters')?.addEventListener('click',clearLibraryFilters);$('#emptyClearFilters')?.addEventListener('click',clearLibraryFilters);
 $('#emptyAllFolders')?.addEventListener('click',()=>selectFolder(''));
 $$('[data-remove-filter]').forEach(b=>b.onclick=()=>{const key=b.dataset.removeFilter;organisationFilters[key]=(organisationFilters[key]||[]).filter(v=>v!==b.dataset.filterValue);offset=0;library();});
 $$('[data-remove-range]').forEach(b=>b.onclick=()=>{mediaRangeFilters[b.dataset.removeRange]='';offset=0;library();});
}
