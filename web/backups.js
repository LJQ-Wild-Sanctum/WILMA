'use strict';

async function backupDashboard(){
 $('#content').innerHTML='<div class="panel" role="status">Finding your saved backups…</div>';
 const rows=await attempt(()=>api('backups'));if(!rows||page!=='backup')return;
 $('#content').innerHTML=`${Mascot.speech('Keep a spare copy','Choose files you want to keep safe, and I’ll put a copy in a backup ZIP. Your originals stay where they are. You choose when to make a backup and where to keep it.','pointing','sectionAssistantIntro')}
 <section class="panel"><h2>Create a backup</h2><p>Select files in one of these sections, then choose <b>Tools → Backup ZIP</b>.</p><div class="inlinebuttons spaced">${[['collections','Prop Collections'],['scenes','Scenes'],['poses','Poses'],['media','Media']].map(([key,name])=>`<button data-backup-select="${key}">Choose ${name} files</button>`).join('')}</div></section>
 <section class="panel backupSaved"><div class="panelheading"><h2>Your saved backups</h2><button id="backupFolder">Open backup folder</button></div><p class="smallnote">The 200 most recent WILMA backups are listed here. Choose Verify ZIP to read every file and check its integrity without restoring. Keep an independent copy on another drive. For an older or external backup, choose another ZIP.</p><div class="inlinebuttons spaced"><button id="backupOther" class="primary">Choose another backup ZIP</button><button id="backupRefresh">Refresh list</button></div><div class="backupList spaced">${rows.map((r,i)=>`<article class="backupCard"><div class="panelheading"><h3>${esc(date(r.modified))} · ${r.items.toLocaleString()} selected file${r.items===1?"":"s"}</h3><span>${bytes(r.size)}</span></div><p>${esc(r.name)}</p><p class="path">${esc(r.path)}</p>${r.error?`<div class="notice red">${esc(r.error)}</div>`:`<p class="smallnote">${r.files.toLocaleString()} file${r.files===1?"":"s"} in the ZIP, including previews and any included assets.</p>${r.missing?`<div class="notice">${r.missing} linked asset${r.missing===1?' was':'s were'} not found when this backup was created. It may need extra files.</div>`:''}<details><summary>What’s inside?</summary><pre>${esc(r.contents.join('\n'))}${r.files>r.contents.length?'\n… '+(r.files-r.contents.length)+' more files':''}</pre></details>`}<button data-backup-verify="${i}" ${r.error?'disabled':''}>Verify ZIP</button> <button data-backup-restore="${i}" ${r.error?'disabled':''}>Review restore</button></article>`).join('')||'<div class="empty"><h3>No backup ZIPs here yet</h3><p>Choose files above to make your first backup, or choose a backup ZIP you already have.</p></div>'}</div></section>`;
 $$('[data-backup-select]').forEach(b=>b.onclick=()=>{navigate(b.dataset.backupSelect);toast('Select the files you want, then choose Tools → Backup ZIP.')});
 $('#backupFolder').onclick=()=>attempt(()=>api('reveal',{id:'exports'}));$('#backupOther').onclick=importPackage;$('#backupRefresh').onclick=backupDashboard;
 $$('[data-backup-verify]').forEach(b=>b.onclick=()=>installerTask('backupverify',{id:rows[Number(b.dataset.backupVerify)].id}));
 $$('[data-backup-restore]').forEach(b=>b.onclick=()=>attempt(async()=>{const row=rows[Number(b.dataset.backupRestore)];b.disabled=true;try{const p=await api('backuprestore',{id:row.id});reviewBackupImport(p)}finally{if(b.isConnected)b.disabled=false}}));
 Tutorial.refresh();
}

function reviewBackupImport(p){
 const total=p.steps.reduce((n,x)=>n+x.size,0),labels=Object.keys(p.metaAfter||{});
 modal('Restore backup',`<p>Only missing files will be added. If a different file appears at a destination, the restore stops. Undo can move unchanged saves, paired previews and Media to recovery copies. Shared assets and app thumbnails stay in place.</p>
 <div class="notice spaced">${p.steps.length.toLocaleString()} files · ${bytes(total)} to add · ${labels.length} label or thumbnail records</div>
 <div class="installDestinations installReviewDestinations" id="restoreRows" aria-label="All restore destinations"></div>
 ${labels.length?'<details><summary>Label and thumbnail records</summary><div id="restoreLabels" class="installDestinations"></div></details>':''}
 <label class="checklabel"><input id="importCheck" type="checkbox"> Wild Life is closed. I reviewed these files and destinations.</label><div class="formactions"><button id="importNow" class="primary" disabled>Restore files</button></div>`);
 mountReviewPages('#restoreRows',p.steps,x=>`<p class="path">${esc(x.dest)} · ${bytes(x.size)}</p>`);
 if(labels.length)mountReviewPages('#restoreLabels',labels,k=>`<p class="path">${esc(k)}<small>${esc(Object.entries(p.metaAfter[k]).filter(([,v])=>v).map(([field,v])=>field+' · '+v).join(' / ')||'No labels')}</small></p>`);
 $('#importCheck').onchange=e=>$('#importNow').disabled=!e.target.checked||!p.steps.length;
 $('#importNow').onclick=()=>attempt(async()=>{const b=$('#importNow');b.disabled=true;try{await api('commit',{id:p.id});$('#modal').close();await load();render();toast('Backup restored. Review the change in Activity.',false,'success')}finally{if(b.isConnected)b.disabled=false}});
}

async function recoveryDashboard(){return attempt(Activity.show)}


async function reviewZipUndo(id){
 const r=await attempt(()=>api('zipundoreview',{id}));if(!r)return;
 const p=r.plan,kept=p.zipKept||[],files=p.steps.map((s,i)=>({...s,keep:r.survivors[i]}));
 modal('Undo a ZIP restore',`<div class="notice">${files.length} file${files.length===1?"":"s"} will move from the library to verified recovery copies. Existing files are left untouched. If any selected file or label changed, Undo stops.</div>
 <h3 class="spaced">Move to recovery · ${bytes(files.reduce((n,x)=>n+x.size,0))}</h3>
 <div class="installDestinations installReviewDestinations" id="undoZipMoves"></div>
 ${kept.length?`<h3 class="spaced">Keep in place · ${kept.length}</h3><p>Assets, app thumbnails and previews of existing saves may be shared. Their labels stay with them.</p><div class="installDestinations" id="undoZipKept"></div>`:''}
 <label class="checklabel spaced"><input type="checkbox" id="undoZipClosed"> Wild Life is closed. I reviewed the files to move and keep.</label>
 <div class="formactions"><button id="undoZipApply" class="primary" disabled>Undo reviewed files</button></div>`);
 mountReviewPages('#undoZipMoves',files,x=>`<p class="path">${esc(x.dest)}<small>→ ${esc(x.keep)}</small></p>`);
 if(kept.length)mountReviewPages('#undoZipKept',kept,x=>`<p class="path">${esc(x.dest)}</p>`);
 $('#undoZipClosed').onchange=e=>$('#undoZipApply').disabled=!e.target.checked;
 $('#undoZipApply').onclick=()=>attempt(async()=>{
  const b=$('#undoZipApply');b.disabled=true;
  try{
   await api('zipundo',{id,name:r.digest});$('#modal').close();await load();render();toast('ZIP restore undone. '+kept.length+' potentially shared files left in place.',false,'success');
  }finally{if(b.isConnected)b.disabled=false}
 });
}
