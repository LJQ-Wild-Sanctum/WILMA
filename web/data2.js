'use strict';
// Publish only complete, generation-consistent views. A page returned after
// a library switch cannot be combined with rows from the new root.
const LibraryData = (() => {
 const blank = Object.freeze({tags:'',notes:'',project:'',chapter:'',checkpoint:'',order:0,favorite:false});
 function unpack(x) {
   const cut=x.p.lastIndexOf('/');
   return {id:x.k+':'+x.p,kind:x.k,path:x.p,name:x.n||'',folder:cut<0?'':x.p.slice(0,cut),
    size:x.s||0,modified:x.m,preview:x.v==='='?x.p:x.v||'',ext:x.e,width:x.w||0,height:x.h||0,
    animation:x.a,frames:x.f,duration:x.d,generatedPreview:x.g,orientation:x.o,resolution:x.r,
    codec:x.c,visualReady:x.b,thumbnail:x.t,meta:x.l||{...blank}};
 }
 async function read(old) {
   for(let retry=0;retry<4;retry++){
    const r=await fetch('/api/status?summary=1&known='+encodeURIComponent(old.revision||''));
    if(!r.ok)throw Error('Reopen WILMA to reconnect this window.');
    const next=await r.json();
    if(next.revision===old.revision&&next.library===old.library&&next.media===old.media&&next.length===old.scan.items.length) {
     next.scan.items=old.scan.items;next.scan.folders=old.scan.folders;
     return next;
    }
    const rows=new Array(next.length);
    let at=0;
    while(at<rows.length){
     const result=await fetch('/api/library-page?version='+encodeURIComponent(next.revision)+'&offset='+at);
     if(result.status===409)break;
     if(!result.ok)throw Error('Could not read the library. Refresh to try again.');
     const page=await result.json();
     if(!page.length||page.length>rows.length-at)throw Error('Incomplete library page. Refresh to try again.');
     for(const x of page) rows[at++]=unpack(x);
    }
    if(at===rows.length){next.scan.items=rows;return next}
   }
   throw Error('The library is changing. Wait for the current task to finish, then refresh.');
 }
 // Loads from concurrent job completions must not finish out of order.
 let tail=Promise.resolve();
 function serial(task){const next=tail.then(task,task);tail=next.catch(()=>{});return next}
 return {read,serial};
})();
