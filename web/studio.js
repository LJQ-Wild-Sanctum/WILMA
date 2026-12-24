'use strict';

// One set of destinations serves the rail, command picker and keyboard shortcuts.
const StudioUI = (() => {
 const sections = [
  ['Workspace', [['home','Library','library-big'],['packages','Install','package-open'],['dashboard','Dashboard','chart-pie']]],
  ['Browse', [['collections','Prop Collection','box'],['scenes','Scenes','map'],['poses','Poses & faces','user-round'],['assets','Assets','layers'],['media','Media','images']]],
  ['Manage', [['organise','Organise','folder-tree'],['optimise','Optimise','sparkles'],['backup','Backup ZIPs','file-archive'],['recovery','Activity & undo','history']]],
  ['Help', [['overview','Home','house'],['help','Learn & FAQ','book-open'],['checkup','Check my PC','cpu'],['settings','Settings','settings']]]
 ];
 const destinations = sections.flatMap(([label,rows])=>rows.map(row=>[...row,label]));
 const getRoom = key => destinations.find(([k])=>k===key) || destinations[0];
 const iconButton = (id,i,title)=>`<button data-control="${id}" title="${title}" aria-label="${title}">${cIcon(i)}</button>`;
 const searchText = x => x._search ??= [x.name,x.path,x.meta.tags,x.meta.project,x.meta.chapter,x.meta.checkpoint,x.meta.notes,x.meta.creator,x.meta.category,x.meta.subcategory,x.meta.theme,x.meta.status].join(' ').toLowerCase();
 const groups=[
  ['install','Install','package-open'],['library','Library','library-big'],
  ['learn','Learn','graduation-cap'],['workshop','Optimise','wrench']
 ];
 const belong=p=>p==='overview'?'landing':p==='dashboard'?'dashboard':p==='packages'?'install':['help','checkup'].includes(p)?'learn':['optimise','organise'].includes(p)?'workshop':p==='settings'?'settings':'library';
 let homeScroll=0,previous={};
 const control=(key,label,icon)=>'<button type="button" title="'+label+'" aria-label="'+label+'" data-control="'+key+'">'+cIcon(icon)+'</button>';
 function markSub(attr,val){
  document.querySelectorAll('#places [data-'+attr+']').forEach(el=>{
   if(el.dataset[attr]===val)el.setAttribute('aria-current','page');
   else el.removeAttribute('aria-current')
  })
 }
 window.addEventListener('install-tab',e=>{markSub('install',e.detail);Guests.mount();Tutorial.refresh()});
 window.addEventListener('workshop-tab',e=>{markSub('wstab',e.detail);Guests.mount();Tutorial.refresh()});
 function subnav(group){
  const row=(attr,k,title,icon,selected=false,n='')=>'<button data-'+attr+'="'+k+'" '+(selected?'aria-current="page"':'')+'>'+(attr==='jump'&&['collections','scenes','poses','assets','media','recovery','backup'].includes(k)?sectionIcon(k):cIcon(icon))+'<span>'+title+'</span>'+(n?'<small>'+esc(n)+'</small>':'')+'</button>';
  const loc=(k,label,ic,n)=>row('jump',k,label,ic,page===k,n);
  const links=(a,v,rows)=>rows.map(([k,t,i])=>row(a,k,t,i,v===k)).join('');
  const divider='<hr>';
  if(group==='install'){
   const active=page==='packages'?(window.Intake?.current?.()||'added'):'';
   return links('install',active,[['added','Add content','package-plus'],['downloads','Downloads','download'],['history','History & undo','history']])+divider+
    links('install',active,[['storage','Storage','hard-drive']])
  }
  if(group==='learn'){
   return links('lesson',page==='help'?(tab==='browse'?'basics':tab):'',[['basics','First steps','book-open'],['faq','Questions','circle-help'],['advanced','Scene tools','layers'],['modding','Modding','wrench']])+divider+loc('checkup','Check my PC','monitor')+links('lesson',tab,[['community','Community','external-link']])
  }
  if(group==='workshop'){
   return links('wstab',page==='optimise'?(Health?.current?.()||'overview'):'',[['overview','Library check','scan-eye'],['folders','Textures','image'],['scenes','Linked saves','link'],['pairs','Duplicate folders','copy'],['media','Media exports','images']])+divider+loc('organise','Organise','folder-tree')
  }
  if(group==='settings')return links('prefs',prefView,[['folders','Folders','folder-open'],['prefs','Preferences','sliders-horizontal'],['shortcuts','Quick launch','gamepad-2'],['data','Data & recovery','archive-restore']]);
  const count=k=>state.scan.running?'':cN(state.scan.counts[k]||0);
  return loc('home','All saves','library-big')+loc('collections','Prop Collection','box',count('collections'))+loc('scenes','Scenes','map',count('scenes'))+loc('poses','Poses & faces','user-round',count('poses'))+loc('assets','Assets','layers',count('assets'))+loc('media','Media','images',count('media'))+divider+
   loc('backup','Backups','archive')+loc('recovery','Activity & undo','history')
 }
 let prefView='folders';
 function settingsTab(key){
  prefView=key;markSub('prefs',key);Guests.mount(key);
  document.querySelectorAll('[data-pref-page]').forEach(x=>x.hidden=x.dataset.prefPage!==key)
 }
 function shell(){
  const group=belong(page),current=getRoom(page);
  const first=page==='overview';
  const old=$('#places'),y=old?.scrollTop||0;
  let focus=document.activeElement;
  const restore=focus?.closest('#top')?['place','control','jump','lesson','wstab','install','prefs'].find(k=>focus.dataset[k]):'';
  document.body.dataset.room=page;
  document.body.dataset.area=group;
  document.body.classList.toggle('firstVisit',first);
  document.body.classList.toggle('connected',!!(state.library||state.media));
  $('#top').innerHTML=`<div class="mast">
   <button class="wordmark" data-jump="overview" aria-label="WILMA home"><img src="/sanctum-logo.png" alt="">WILMA</button>
   <nav class="major" aria-label="Main">${groups.map(([k,l,i])=>`<button data-place="${k}" ${k===group?'aria-current="page"':''}>${cIcon(i)}<span>${l}</span></button>`).join('')}</nav>
   <div class="utilities">
    <button id="findAnything" aria-label="Find a file or tool Ctrl K" title="Find a file or tool (Ctrl+K)" aria-keyshortcuts="Control+k">${cIcon('search')}<kbd>Ctrl K</kbd></button>
    <button type="button" class="dashLink" title="${state.library?'Dashboard':'Connect your save folder to open Dashboard'}" aria-label="Dashboard" data-jump="dashboard" ${state.library?'':'disabled'} ${page==='dashboard'?'aria-current="page"':''}>${sectionIcon('dashboard')}</button>
    ${control('refresh','Refresh library','refresh-cw')}${control('privacyToggle',privateMode?'Show previews':'Hide previews',privateMode?'eye-off':'eye')}${control('tutorialToggle','Wilma’s tips','lightbulb')}${control('settings','Settings','settings')}
    <button data-jump="more" title="All tools" aria-label="All tools">${cIcon('ellipsis')}</button>
   </div></div>
   <aside class="localNav" ${first?'hidden':''}>
    <nav id="places" aria-label="${group} sections">${subnav(group)}</nav>
    <div id="asideNote"></div><div class="baseOfNav">
     ${group==='library'&&page!=='home'&&launcherRows().some(r=>r.target)?'<button id="fastLaunch">'+cIcon('gamepad-2')+'Quick launch</button>':''}
     ${state.library?`<button class="currentRoot" title="${esc(state.library)}" data-jump="overview">${cIcon('folder')}<span>Library folder</span>${cIcon('chevron-right')}</button>`:''}
     <small>WILMA 2.0.0</small>
    </div>
   </aside>`;
  const places=$('#places');places.scrollTop=y;
  const act=places.querySelector('[aria-current]');
  if(act&&!first){
   if(act.offsetTop+act.offsetHeight>places.clientHeight+y)places.scrollTop=act.offsetTop+act.offsetHeight-places.clientHeight;
   else if(act.offsetTop<y)places.scrollTop=act.offsetTop;
   if(act.offsetLeft+act.offsetWidth>places.clientWidth)places.scrollLeft=act.offsetLeft-30
  }
  if(restore)$('#top [data-'+restore+'="'+CSS.escape(focus.dataset[restore])+'"]')?.focus({preventScroll:true});
  $('#findAnything').onclick=picker;
  $('#top [data-control="privacyToggle"]').setAttribute('aria-pressed',String(privateMode));
  $('#top [data-control="refresh"]').disabled=!!state.scan.running||(!state.library&&!state.media);
  $('#top [data-control="tutorialToggle"]').setAttribute('aria-pressed',$('#tutorialToggle').getAttribute('aria-pressed'));
  $('#cShelf').innerHTML=cGames.includes(page)?`<div class="cSub"><h2>${current[1]}</h2></div>`:'';
  $('#shade').onclick=$('#dismissDrawer').onclick=closeDrawer;
  $('#fastLaunch')?.addEventListener('click',showLaunchers);
 }
 function target(k) {
   const last=previous[k];
   if(k==='install'){navigate('packages');return}
   if(k==='learn'){navigate(last?.page||'help',last?.tab||'basics');return}
   if(k==='workshop'){Health.open('overview');return}
   if(k==='library'){navigate(last?.page||'home',last?.tab||'browse',true)}
 }
 document.addEventListener('click',e=>{
   const b=e.target.closest('#top button');if(!b)return;
   const d=b.dataset;
   if(d.place)target(d.place);
   if(d.lesson)openLearning(d.lesson);
   if(d.prefs){settingsTab(d.prefs);window.scrollTo(0,0)}
   if(d.install){
    if(page!=='packages')navigate('packages');
    window.Intake?.open(d.install)
   }
   if(d.wstab){
    Health?.open(d.wstab)
   }
 });
 function picker(){
  if($('#modal').open)return;
  closeDrawer();
  modal('Find a file or tool',`<div class="quickSearch">${cIcon('search')}<input id="quickSearchInput" aria-label="Find a file or tool" placeholder="Search files, labels, creators or actions" type="search" autocomplete="off"></div><div id="quickMatches"></div><small class="quickGuide">Use ↑ ↓ to choose, Enter to open and Esc to close. Search stays on this device.</small>`);
  const input=$('#quickSearchInput'),panel=$('#quickMatches');
  let current=0,timer,results=[];
  const set=i=>{
   const list=panel.querySelectorAll('button');
   if(!list.length)return;
   current=(i+list.length)%list.length;
   list.forEach((b,j)=>b.classList.toggle('picked',j===current));
   list[current].scrollIntoView({block:'nearest'});
  };
  const open=i=>{
   const r=results[i];if(!r)return;
   $('#modal').close();
   if(r.id){const x=byId(r.id);if(!x||r.at!==state.scan.at||r.root!==(x.kind==='media'?state.media:state.library)){toast('The library changed. Search again.',true);return}
    navigate(x.kind);selected=new Set([x.id]);library();detail(x.id);
   }else r.run();
  };
  function draw(){
   timer=0;
   if(!input.isConnected)return;
   const q=input.value.trim().toLowerCase();
   const commands=destinations.filter(([k])=>state.library||k!=='dashboard').map(([k,label,icon,note])=>({label,icon,note,run:()=>navigate(k,'browse',true)}));
   commands.push({label:'Connect save folder',icon:'house',note:'Install',run:()=>navigate('overview')},{label:'Undo an installation',icon:'history',note:'Install',run:showInstallHistory},{label:'Library check',icon:'scan-eye',note:'Optimise',run:()=>target('workshop')},{label:'Check asset links',icon:'link',note:'Optimise',run:()=>startAnalysis('audit')},{label:'Scene versions',icon:'history',note:'Scenes',run:()=>navigate('scenes','versions')},{label:'Manage labels',icon:'tags',note:'Library',run:labelCatalogDialog},{label:'Installation history',icon:'package-check',note:'Install',run:showInstallHistory},{label:'Duplicate folders',icon:'copy',note:'Optimise',run:()=>wsGo('pairs')},{label:'Texture folders',icon:'image',note:'Optimise',run:()=>wsGo('folders')},{label:'Media albums',icon:'images',note:'Media',run:()=>navigate('media','projects')});
   results=q?commands.filter(x=>x.label.toLowerCase().includes(q)):commands;
   if(q){let n=0;
    for(const x of state.scan.items){
     if(!searchText(x).includes(q))continue;
     results.push({label:x.name+x.ext,note:x.path,icon:getRoom(x.kind)[2],id:x.id,at:state.scan.at,root:x.kind==='media'?state.media:state.library});
     if(++n===30)break;
    }
   }
   panel.innerHTML=results.map((r,i)=>`<button data-go="${i}">${cIcon(r.icon)}<span><b>${esc(r.label)}</b><small>${esc(r.note)}</small></span>${cIcon('arrow-right')}</button>`).join('')||'<p class="spaced">Nothing matched. Try part of a name or label.</p>';
   set(0);
  }
  input.oninput=()=>{clearTimeout(timer);timer=setTimeout(draw,90)};
  input.onkeydown=e=>{
   if(['ArrowDown','ArrowUp','Enter'].includes(e.key)){e.preventDefault();if(timer){clearTimeout(timer);timer=0;draw()}if(e.key==='Enter')open(current);else set(current+(e.key==='ArrowDown'?1:-1))}
  };
  panel.onclick=e=>{const b=e.target.closest('[data-go]');if(b)open(+b.dataset.go)};
  draw();input.focus();
 }
 function onNavigate(p){
  if(page==='home')homeScroll=window.scrollY;
  if(page!=='settings'&&p==='settings')prefView='folders';
  previous[belong(page)]={page,tab};
  return p==='home'?homeScroll:0;
 }
 function onRender(){
  Guests.mount();
  if(page==='settings')settingsTab(prefView);
  if(page==='optimise')markSub('wstab',Health?.current?.()||'overview');
  if(page==='packages')markSub('install',window.Intake?.current?.()||'added')
 }
 function openMore(){
  $('#shade').hidden=$('#drawer').hidden=false;
  $('#workArea').inert=$('#top').inert=true;
  $('#dismissDrawer').focus();
 }
 function closeMore(){
  const drawer=$('#drawer');if(drawer.hidden)return;
  $('#shade').hidden=drawer.hidden=true;
  $('#workArea').inert=$('#top').inert=false;
  $('#top [data-jump="more"]')?.focus({preventScroll:true});
 }
 document.addEventListener('keydown',e=>{
  if($('#modal').open||e.isComposing)return;
  if(!$('#drawer').hidden){
   if(e.key==='Escape'){e.preventDefault();e.stopImmediatePropagation();closeMore()}
   if(e.key==='Tab'){
    const a=$$('#drawer button:not(:disabled)').filter(b=>b.offsetWidth);
    const idx=a.indexOf(document.activeElement);
    if((idx===0&&e.shiftKey)||(idx===a.length-1&&!e.shiftKey)){e.preventDefault();a[e.shiftKey?a.length-1:0].focus()}
   }
   return;
  }
  if(!(e.ctrlKey||e.metaKey)||e.altKey)return;
  if(e.key.toLowerCase()==='k'){e.preventDefault();picker()}
  if(e.key.toLowerCase()==='f'){
   const field=$('#cFind,#search,#wsSearch,#inboxSearch,#groupSearch,#packageSearch');
   if(field){e.preventDefault();field.focus();field.select()}
  }
 },true);
 return {settingsTab,shell,onNavigate,onRender,searchText,openMore,closeMore};
})();
