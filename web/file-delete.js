'use strict';

function deletionFailure(j){
 if(!['deletepreview','deleteapply','deleterestore'].includes(j.kind)||['running','complete'].includes(j.status))return false;
 modal(j.kind==='deletepreview'?'Deletion preview stopped':j.kind==='deleterestore'?'Restore stopped':'Deletion stopped',`<div class="notice ${j.status==='failed'?'red':''}">${esc(j.error||'The task stopped.')}</div><div class="formactions"><button id="closeDeletionStatus">Close</button></div>`);
 $('#closeDeletionStatus').onclick=()=>$('#modal').close();
 return true;
}

function deletionReport(j){
 if(j.kind==='deletepreview'){reviewPlan(j.result.plan,j.result.title);return true}
 if(!['deleteapply','deleterestore'].includes(j.kind))return false;
 attempt(async()=>{
  selected.clear();cutFiles=[];await load();render();
  if(j.kind==='deleterestore'){modal('Remaining files restored','<div class="notice green">Remaining files were returned to their original locations. Files already permanently deleted cannot be restored.</div>');return}
  const r=j.result,p=r.plan,partial=p.status==='partially deleted';
  modal(partial?'Deletion stopped':'Deletion complete',`<div class="notice ${partial?'':'green'}">${r.deleted.toLocaleString()} selected item${r.deleted===1?'':'s'} permanently deleted${r.deletedFiles!==r.deleted?' ('+r.deletedFiles.toLocaleString()+' files including paired previews)':''}.${r.kept?' '+r.kept.toLocaleString()+' selected items were kept.':''}</div>${partial?'<p class="spaced">Remaining files were returned to their original locations. Files already deleted cannot be restored.</p>':''}${r.warning?'<details class="spaced"><summary>Why deletion stopped</summary><p>'+esc(r.warning)+'</p></details>':''}<p class="smallnote spaced">Existing details, labels and saved analysis for the rest of your library are retained.</p>`);
 });
 return true;
}
