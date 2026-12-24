'use strict';
// Keep decoding independent of library scans. A card without a custom cover or
// stored poster may borrow one muted movie frame while visible. No auto-play,
// media transcoding, thumbnail writes or downloads are initiated by the grid.
const MediaPosters=(()=>{
 const pending=new Set(), active=new Map(), cache=new Map();
 let bytesHeld=0, generation='', scheduled=false, observing=false;
 const visible=()=>page==='media'&&!privateMode&&!document.hidden;
 const stamp=()=>JSON.stringify([state.media,state.scan.at,state.videoTools]);
 const valid=el=>visible()&&el.isConnected&&el.dataset.at===state.scan.at&&generation===stamp();
 function blank(el){
  el.classList.remove('hasFrame','noFrame');
  el.replaceChildren();
  delete el.dataset.loaded;
  el.removeAttribute('title')
 }
 function remember(key,data){
  if(cache.has(key))bytesHeld-=cache.get(key).length;
  cache.delete(key);cache.set(key,data);bytesHeld+=data.length;
  while(cache.size>120||bytesHeld>8*1024*1024){
   const oldest=cache.keys().next().value;
   bytesHeld-=cache.get(oldest).length;cache.delete(oldest)
  }
 }
 function paint(el,data){
  if(!valid(el))return;
  el.dataset.loaded='1';
  if(!data){
   observer.unobserve(el);
   el.classList.add('noFrame');
   el.title=state.videoTools?'This video could not be previewed. Add a cover of your own.':'Unsupported or unreadable video. Try Library tools → Enable video tools.';
   return
  }
  const img=new Image();
  img.draggable=false;img.alt='';img.src=data;
  el.replaceChildren(img);el.classList.add('hasFrame')
 }
 function browserFrame(src,signal){
  return new Promise(resolve=>{
   const player=document.createElement('video');
   const done=data=>{
    clearTimeout(timer);
    signal.removeEventListener('abort',cancel);
    player.onerror=player.onloadedmetadata=player.onseeked=player.onloadeddata=null;
    player.removeAttribute('src');player.load();resolve(data)
   };
   const cancel=()=>done(''),timer=setTimeout(cancel,5000);
   signal.addEventListener('abort',cancel,{once:true});
   const capture=()=>{
    if(player.seeking||player.readyState<2)return;
    const w=player.videoWidth,h=player.videoHeight;
    if(!w||!h)return cancel();
    try{
     const scale=Math.min(1,384/Math.max(w,h)),canvas=document.createElement('canvas');
     canvas.width=Math.max(1,Math.round(w*scale));canvas.height=Math.max(1,Math.round(h*scale));
     canvas.getContext('2d').drawImage(player,0,0,canvas.width,canvas.height);
     done(canvas.toDataURL('image/jpeg',.84))
    }catch{cancel()}
   };
   player.muted=true;player.preload='metadata';player.playsInline=true;
   player.onerror=cancel;
   player.onloadedmetadata=()=>{
    if(!player.videoWidth)return cancel();
    // Seek a little way in to avoid a black opening frame.
    if(Number.isFinite(player.duration)&&player.duration>0)player.currentTime=Math.min(2,player.duration*.12);
    else player.preload='auto'
   };
   player.onloadeddata=player.onseeked=capture;
   player.src=src
  })
 }
 async function frame(el,signal){
  const query=new URLSearchParams({id:el.dataset.videoPoster,at:el.dataset.at});
  const result=await browserFrame('/api/file?'+query,signal);
  if(result||signal.aborted||!valid(el)||!state.videoTools)return result;
  // Only for unsupported codecs, and only with the locally enabled toolkit.
  const response=await fetch('/api/media-poster?'+query,{signal});
  if(!response.ok||response.headers.get('Content-Type')!=='image/jpeg')return '';
  const file=await response.blob();
  if(signal.aborted)return '';
  return await new Promise(resolve=>{
   const reader=new FileReader();reader.onload=()=>resolve(reader.result);reader.onerror=()=>resolve('');reader.readAsDataURL(file)
  })
 }
 function stop(el){
  pending.delete(el);
  active.get(el)?.abort();
  active.delete(el)
 }
 function pump(){
  while(active.size<2 && pending.size){
   const el=pending.values().next().value;pending.delete(el);
   if(!valid(el)||el.dataset.loaded||active.has(el))continue;
   const key=el.dataset.videoPoster;
   if(cache.has(key)){const data=cache.get(key);remember(key,data);paint(el,data);continue}
   const controller=new AbortController();active.set(el,controller);
   frame(el,controller.signal).catch(()=>'').then(data=>{
    if(controller.signal.aborted||!valid(el))return;
    if(data)remember(key,data);
    paint(el,data)
   }).finally(()=>{
    if(active.get(el)===controller)active.delete(el);
    pump()
   })
  }
 }
 const observer=new IntersectionObserver(entries=>{
  for(const entry of entries){
   const el=entry.target;
   if(entry.isIntersecting&&valid(el))pending.add(el);
   else {
    stop(el);
    // Drop decoded images off screen. A small compressed cache handles
    // scrolling back without holding every image from a long page.
    if(el.classList.contains('hasFrame'))blank(el)
   }
  }
  pump()
 });
 function sync(){
  const changed=generation!==stamp();
  if(changed||privateMode){
   cache.clear();bytesHeld=0;generation=stamp();
   document.querySelectorAll('[data-video-poster][data-loaded]').forEach(blank)
  }
  for(const el of active.keys())if(changed||!valid(el))stop(el);
  if(!visible()){observer.disconnect();observing=false;pending.clear();return}
  if(scheduled)return;
  scheduled=true;
  queueMicrotask(()=>{
   scheduled=false;observer.disconnect();pending.clear();
   for(const el of active.keys())if(!valid(el))stop(el);
   observing=visible();
   if(observing)document.querySelectorAll('[data-video-poster]:not(.noFrame)').forEach(el=>{if(valid(el))observer.observe(el)})
  })
 }
 // A route change replaces #content. Albums also redraw on paging and search.
 const changes=new MutationObserver(()=>{if(page==='media'||observing||active.size||pending.size)sync()});
 changes.observe(document.getElementById('content'),{childList:true});
 document.addEventListener('visibilitychange',sync);
 function markup(x,album=false){
  return '<span class="moviePoster sensitive'+(album?' albumArt':'')+'" data-video-poster="'+esc(x.id)+'" data-at="'+esc(state.scan.at)+'" aria-hidden="true"></span>'
 }
 return {markup,sync}
})();
