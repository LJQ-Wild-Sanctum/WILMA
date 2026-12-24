'use strict';

function startupRecoveryUI(){
 const bar=$('#startupRecoveryBar'),rows=state.startupRecovery||[];
 if(!bar)return;bar.hidden=!rows.length;
 if(!rows.length)return;
 bar.innerHTML=`<div><b>File changes paused</b><p>Open Recovery to inspect the affected paths. Browse without changing files.</p></div><button id="showStartupRecovery" class="primary">Open recovery</button>`;
 $('#showStartupRecovery').onclick=startupRecoveryDialog;
}
function startupRecoveryDialog(){
 const rows=state.startupRecovery||[];if(!rows.length)return;
 const blocked=rows.some(r=>r.kind==='inspect');
 modal('Recovery review',`<div class="notice">Close Wild Life and any editors. Check each path before continuing. A conflict keeps both versions. Preserve the profile and recovery folders before retrying.</div>
 <div class="wsPaths spaced">${rows.map((r,i)=>`<article class="panel"><b>${esc(r.status||'Record needs inspection')} · ${esc(r.kind||'operation')}</b><p>${r.files||0} files · ${bytes(r.bytes)}</p><pre>${esc(r.root||state.data)}
${esc(r.id)}</pre>${r.error?'<p>'+esc(r.error)+'</p>':''}${blocked?'':`<button data-resume="${i}">Review and resume</button>`}</article>`).join('')}</div>
 <p class="smallnote">Changes stay paused while a record needs attention. Previously deleted files may be unrecoverable.</p>
 <div class="formactions"><button id="openStartupCopies">Open profile</button><button id="browseStartupLibrary">Browse current files</button></div>`);
 $('#openStartupCopies').onclick=()=>attempt(()=>api('reveal',{id:'reports'}));
 $('#browseStartupLibrary').onclick=()=>attempt(async()=>{await api('startupbrowse');$('#modal').close();await load();navigate(state.media?'media':'collections');toast('Browsing current files. Finish recovery before changing files.')});
 $$('[data-resume]').forEach(btn=>btn.onclick=()=>{const r=rows[+btn.dataset.resume];modal('Resume recovery?',`<p>Verify and roll back the recorded operation. This can restore originals, reverse path changes and remove verified extra copies.</p><pre>${esc(r.root||state.data)}
${esc(r.id)}</pre><button id="restoreStartupFiles" class="primary">Resume this operation</button>`,{label:'Back',run:startupRecoveryDialog});$('#restoreStartupFiles').onclick=()=>runOrganisationJob('startuprecovery',{id:r.id})})

}
function startupRecoveryFailure(j){
 if(j.kind!=='startuprecovery'||['running','complete'].includes(j.status))return false;
 attempt(async()=>{await load();render();modal(j.status==='cancelled'?'Recovery paused':'Recovery needs attention',`<div class="notice ${j.status==='failed'?'red':''}">${esc(j.error)}</div><p class="spaced">WILMA can remain open. Original files and recovery copies are kept. Open recovery to retry after resolving the problem.</p><div class="formactions"><button id="closeStartupFailure">Close</button><button id="retryStartupRecovery">Open recovery</button></div>`);$('#closeStartupFailure').onclick=()=>$('#modal').close();$('#retryStartupRecovery').onclick=startupRecoveryDialog});
 return true;
}
function startupRecoveryReport(j){
 if(j.kind!=='startuprecovery')return false;
 attempt(async()=>{const r=j.result;await load();render();if(state.startupRecovery?.length){startupRecoveryDialog();return}modal('Recovery complete',`<p>Open the library and verify the restored files. Keep independent backups. Files deleted permanently before recovery may be missing.</p><button id="finishStartupRecovery">Continue to library</button>`);$('#finishStartupRecovery').onclick=()=>{$('#modal').close();navigate(state.media?'media':'dashboard')}});
 return true;
}
