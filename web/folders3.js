'use strict';

// Folder tiles and file cards have independent sizing. The strip spans all
// siblings, but only renders visible neighbours for very large libraries.
const FolderStrip=(()=>{
 const sizes={small:[132,42],medium:[166,66],large:[218,96]};
 let resizeObserver;
 function paths(){
  const map=folderData.get(page)||new Map();
  if(query){
   const term=query.toLowerCase();
   return [...map.keys()].filter(f=>f&&(!folder||f.startsWith(folder+'/'))&&folderLabel(f).toLowerCase().includes(term)).sort(naturalNameCompare);
  }
  if(folder)return map.get(folder)?.children||[];
  if(page==='scenes')return folderRoots(page);
  return map.get(page==='media'?'':'Collections')?.children||[];
 }
 function markup(){
  return `<section class="folderStrip" aria-label="Folders">
   <div class="folderRowHead">
    <button id="folderSummary" aria-controls="folderRow" aria-expanded="true">${cIcon('chevron-down')}<span>Folders</span></button>
    <button id="folderTemplate" class="textbutton">Suggested folders</button>
    <label class="folderSizing">Folder size <select id="folderSize">${Object.keys(sizes).map(n=>'<option value="'+n+'">'+n[0].toUpperCase()+n.slice(1)+'</option>').join('')}</select></label>
    <div class="folderArrows" hidden><button id="folderLeft" aria-label="Scroll folders left">${cIcon('arrow-left')}</button><button id="folderRight" aria-label="Scroll folders right">${cIcon('arrow-right')}</button></div>
   </div>
   <div id="folderRow" class="foldertiles" role="group" aria-label="Folder tiles"><div class="folderTrack"></div></div>
  </section>`
 }
 function tile(f,i,kind,entry,position){
  const n=entry?.count||0,title=folderLabel(f,kind),canMove=folderRenameAllowed(f,kind);
  const el=document.createElement('div');
  el.className='foldertile';el.dataset.dropFolder=f;el.dataset.number=i;
  el.style.left=position+'px';el.draggable=canMove;
  const hasCover=!!state.covers[kind+':'+f]&&!privateMode;
  el.innerHTML=`<button data-folder="${esc(f)}" class="folderOpen" title="${esc(f)}${canMove?' · Drag onto another folder to review a move':''}">
     <span class="foldercover">${hasCover?`<img draggable="false" class="sensitive" src="${folderCoverURL(f)}" loading="lazy" decoding="async" alt="">`:'<span class="folderglyph">'+folderGlyph+'</span>'}</span>
     <b>${esc(title)}</b>
    </button>
    <div class="folderActions"><small>${cN(n)}<span> ${n===1?'item':'items'}</span></small>
     <button data-folder-cover="${esc(f)}" aria-label="Cover for ${esc(title)}" title="Folder cover">${cIcon('image')}</button>
     ${canMove?`<button data-folder-tools="${esc(f)}" aria-label="Folder tools for ${esc(title)}" title="Move, rename or delete this folder">${cIcon('ellipsis')}</button>`:''}
    </div>`;
  return el
 }
 function bind(){
  resizeObserver?.disconnect();
  const box=$('.browserlayout.showTiles');
  if(!box)return;
  const kind=page,view=libraryViewKey(),generation=state.scan.at;
  const stale=()=>!box.isConnected||view!==libraryViewKey()||generation!==state.scan.at;
  // All files in Scenes spans several maps. It cannot be a move target.
  if(kind!=='scenes'){
   const root=kind==='media'?'':'Collections';
   const all=box.querySelector('.foldertabs [data-all-folders]');
   if(all){
    all.dataset.dropFolder=root;all.title='All files · Drop here to move to the top level';
    if(kind==='collections'&&folderData.get(kind)?.has(root)&&!box.querySelector('.foldertab [data-folder="Collections"]')){
     all.insertAdjacentHTML('afterend','<button data-folder="Collections" data-drop-folder="Collections" title="Open the Prop Collection root">Top level</button>')
    }
   }
  }
  box.querySelectorAll('.foldertabs [data-folder]').forEach(b=>b.onclick=()=>selectFolder(b.dataset.folder));
  box.querySelectorAll('[data-all-folders]').forEach(b=>b.onclick=()=>selectFolder(''));
  box.querySelectorAll('.folderbreadcrumb [data-folder]').forEach(b=>b.onclick=()=>selectFolder(b.dataset.folder));
  const parent=box.querySelector('#folderUp');
  if(parent&&folder){
   const f=folder.includes('/')?folder.slice(0,folder.lastIndexOf('/')):'';
   if(folderData.get(kind)?.has(f))parent.dataset.dropFolder=f;
  }
  $('#folderTemplate').onclick=()=>newFolder(true);
  const row=box.querySelector('.foldertiles');
  row.onclick=e=>{
   const b=e.target.closest('button');
   if(!b||stale())return;
   if(b.hasAttribute('data-folder'))selectFolder(b.dataset.folder);
   else if(b.hasAttribute('data-folder-cover'))thumbnailDialog('',b.dataset.folderCover);
   else if(b.hasAttribute('data-folder-tools'))folderTools(b.dataset.folderTools)
  };
  let dragged=null,marked=null,panSpeed=0,panFrame=0;
  function clear(){
   marked?.classList.remove('dropTarget');marked=null;
   cancelAnimationFrame(panFrame);panFrame=panSpeed=0
  }
  function pan(){
   if(!row.isConnected||!panSpeed)return;
   const max=row.scrollWidth-row.clientWidth;
   if(panSpeed>0?row.scrollLeft>=max-1:row.scrollLeft<=0){panFrame=0;return}
   row.scrollLeft+=panSpeed;panFrame=requestAnimationFrame(pan)
  }
  function target(e){
   return e.target.closest('[data-drop-folder]')
  }
  box.ondragstart=e=>{
   const el=e.target.closest('.foldertile');
   if(!el)return;
   const source=el.dataset.dropFolder;
   if(!el.draggable||!folderRenameAllowed(source,kind)||stale()){e.preventDefault();return}
   dragged=el;dragIDs=[];el.classList.add('originFolder');
   e.dataTransfer.clearData();e.dataTransfer.effectAllowed='move';
   e.dataTransfer.setData('application/x-wilma-folder',source)
  };
  box.addEventListener('dragend',()=>{
   clear();dragged?.classList.remove('originFolder');dragged=null
  },true);
  box.ondragover=e=>{
   if((!dragged&&!dragIDs.length)||stale())return;
   const dest=target(e);
   if(row.contains(e.target)){
    const r=row.getBoundingClientRect();
    panSpeed=e.clientX<r.left+29?-10:e.clientX>r.right-29?10:0;
    if(panSpeed&&!panFrame)panFrame=requestAnimationFrame(pan);
    if(!panSpeed){cancelAnimationFrame(panFrame);panFrame=0}
   }else if(panFrame)clear();
   const allowed=dest&&dest!==dragged;
   if(marked!==dest)marked?.classList.remove('dropTarget');
   marked=allowed?dest:null;
   if(!allowed)return;
   marked.classList.add('dropTarget');e.preventDefault();e.dataTransfer.dropEffect='move'
  };
  box.ondragleave=e=>{
   if(!box.contains(e.relatedTarget)||row.contains(e.target)&&!row.contains(e.relatedTarget))clear()
  };
  box.ondrop=e=>{
   clear();
   const dest=target(e);
   if(!dest||(!dragged&&!dragIDs.length))return;
   e.preventDefault();e.stopPropagation();
   const from=dragged?.dataset.dropFolder,to=dest.dataset.dropFolder,ids=dragIDs.slice();
   dragged?.classList.remove('originFolder');dragged=null;dragIDs=[];
   if(stale()||state.scan.running||state.scan.cancelled)return toast('Refresh your library before moving files.',true);
   if(!folderData.get(kind)?.has(to))return toast('This destination is no longer available.',true);
   if(from===undefined){if(ids.length)moveToFolder(ids,to);return}
   if(from===to||to.startsWith(from+'/'))return toast('Choose a folder outside this one.');
   if((from.includes('/')?from.slice(0,from.lastIndexOf('/')):'')===to)return toast('This folder is already there.');
   if(kind==='scenes'&&from.split('/')[1]!==to.split('/')[1])return toast('Keep each scene inside its original map.',true);
   startAnalysis('foldermovepreview',[],r=>reviewPlan(r.plan,r.title),true,{kind,folder:from,path:to,generation})
  }
 }
 function mount(row,restoreLeft){
  const section=row.closest('.folderStrip'),track=row.firstElementChild,kind=page;
  const folders=paths(),map=folderData.get(kind),controls=section.querySelector('.folderArrows');
  const select=$('#folderSize'),prev=$('#folderLeft'),next=$('#folderRight'),summary=$('#folderSummary');
  // Offer the preset collection only when there are no folders yet.
  if(!folders.length){
   section.hidden=!!(folder||query||kind!=='collections');
   if(section.hidden)return;
   summary.hidden=select.parentElement.hidden=true;
   return
  }
  $('#folderTemplate').hidden=true;
  const settings=typeof ViewPrefs==='undefined'?localStorage:ViewPrefs;
  const pref=settings.getItem('wl-folder-size');
  select.value=Object.hasOwn(sizes,pref)?pref:'medium';
  const context=workspacePanelState();
  let step=0;
  const nodes=new Map();
  function draw(){
   if(!row.isConnected||row.hidden||!row.clientWidth)return;
   const left=row.scrollLeft,last=row.scrollWidth-row.clientWidth;
   prev.disabled=left<=1;next.disabled=left>=last-1;controls.hidden=last<=1;
   folderPanelScroll.set(row.dataset.viewKey,left);
   if(folderPanelScroll.size>150)folderPanelScroll.delete(folderPanelScroll.keys().next().value);
   const from=Math.max(0,Math.floor(left/step)-3);
   const end=Math.min(folders.length,Math.ceil((left+row.clientWidth)/step)+3);
   for(const [i,el] of nodes){
    if((i>=from&&i<end)||el.contains(document.activeElement)||el.classList.contains('originFolder'))continue;
    el.remove();nodes.delete(i)
   }
   for(let i=from;i<end;i++){
    if(nodes.has(i))continue;
    const f=folders[i],el=tile(f,i,kind,map.get(f),step*i);
    track.insertBefore(el,[...track.children].find(n=>+n.dataset.number>i)||null);nodes.set(i,el);
   }
  }
  function size(start){
   const [w,h]=sizes[select.value];step=w+10;track.dataset.size=select.value;
   track.style.setProperty('--tile-width',w+'px');
   track.style.setProperty('--cover-height',h+'px');
   track.style.width=(step*folders.length-10)+'px';
   nodes.forEach((v,i)=>v.style.left=(i*step)+'px');
   row.scrollLeft=start;draw()
  }
  select.onchange=()=>{
   const at=Math.round(row.scrollLeft/step);
   settings.setItem('wl-folder-size',select.value);
   size(at*(sizes[select.value][0]+10))
  };
  summary.querySelector('span').textContent='Folders ('+cN(folders.length)+')';
  function toggle(){
   const hidden=!!context.hideFolders;
   summary.setAttribute('aria-expanded',String(!hidden));row.hidden=select.parentElement.hidden=controls.hidden=hidden;
   if(!hidden)size(folderPanelScroll.get(row.dataset.viewKey)??restoreLeft)
  }
  summary.onclick=()=>{context.hideFolders=!context.hideFolders;toggle()};
  const scroll=n=>{row.scrollLeft+=n*Math.max(1,Math.floor(row.clientWidth/step))*step;draw()};
  prev.onclick=()=>scroll(-1);next.onclick=()=>scroll(1);
  row.onscroll=draw;
  row.onwheel=e=>{
   if(e.ctrlKey||e.shiftKey||e.deltaX||Math.abs(e.deltaY)<1)return;
   const before=row.scrollLeft;
   row.scrollLeft+=e.deltaY*(e.deltaMode===1?32:e.deltaMode===2?row.clientWidth:1);
   if(row.scrollLeft!==before)e.preventDefault()
  };
  row.onkeydown=e=>{
   const current=e.target.closest('.foldertile');
   if(!current||e.ctrlKey||e.metaKey||e.altKey||e.shiftKey)return;
   const i=+current.dataset.number,k=({Home:0,End:folders.length-1,ArrowRight:i+1,ArrowLeft:i-1})[e.key];
   if(!Number.isInteger(k)||k<0||k>=folders.length)return;
   e.preventDefault();
   if(k*step<row.scrollLeft)row.scrollLeft=k*step;
   else if((k+1)*step-10>row.scrollLeft+row.clientWidth)row.scrollLeft=(k+1)*step-10-row.clientWidth;
   draw();nodes.get(k)?.querySelector('.folderOpen').focus({preventScroll:true})
  };
  toggle();
  resizeObserver=new ResizeObserver((_,observer)=>{
   if(!row.isConnected){observer.disconnect();if(observer===resizeObserver)resizeObserver=null;return}
   draw()
  });resizeObserver.observe(row)
 }
 return {markup,bind,mount}
})();
function folderTiles(){return FolderStrip.markup()}
function bindFolders(){FolderStrip.bind()}
