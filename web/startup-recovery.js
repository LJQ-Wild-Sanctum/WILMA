'use strict';

function startupRecoveryUI(){
 const bar=$('#startupRecoveryBar'),rows=state.startupRecovery||[];
 if(!bar)return;bar.hidden=!rows.length;
 if(!rows.length)return;
 bar.innerHTML=`<div><b>An interrupted deletion needs attention</b><p>WILMA is open. Recovery is paused until you choose to restore the remaining files.</p></div><button id="showStartupRecovery" class="primary">Open recovery</button>`;
 $('#showStartupRecovery').onclick=startupRecoveryDialog;
}
function startupRecoveryDialog(){
 const rows=state.startupRecovery||[];if(!rows.length)return;
 modal('WILMA opened in recovery mode',`<div class="notice">An earlier deletion stopped before it finished. This version opens the window first. No further files will be deleted during recovery.</div><p class="spaced">Restore remaining files checks the originals and restores missing files from complete recovery copies. Large files can take time to verify; progress shows the current file and MB checked. You can pause and continue later.</p><div class="tablewrap spaced"><table><thead><tr><th>Interrupted operation</th><th>Recorded files</th><th>Recorded size</th></tr></thead><tbody>${rows.map(r=>`<tr><td>${esc(r.status||'Record needs review')}</td><td>${r.files||0}</td><td>${bytes(r.bytes)}</td></tr>${r.error?'<tr><td colspan="3" class="smallnote">'+esc(r.error)+'</td></tr>':''}`).join('')}</tbody></table></div><p class="smallnote spaced">Your saved labels and analysis remain in your existing profile. Recovery copies are kept for a separate review. Files already permanently deleted before recovery cannot be restored. File management is paused until recovery is resolved.</p><div class="formactions"><button id="openStartupCopies">Open recovery folder</button><button id="browseStartupLibrary">Browse current files</button><button id="restoreStartupFiles" class="primary">Restore remaining files</button></div>`);
 $('#openStartupCopies').onclick=()=>attempt(()=>api('reveal',{id:'recovery'}));
 $('#browseStartupLibrary').onclick=()=>attempt(async()=>{await api('startupbrowse');$('#modal').close();await load();navigate(state.media?'media':'collections');toast('Browsing current files. Finish recovery before changing files.')});
 $('#restoreStartupFiles').onclick=()=>runOrganisationJob('startuprecovery');
}
function startupRecoveryFailure(j){
 if(j.kind!=='startuprecovery'||['running','complete'].includes(j.status))return false;
 attempt(async()=>{await load();render();modal(j.status==='cancelled'?'Recovery paused':'Recovery needs attention',`<div class="notice ${j.status==='failed'?'red':''}">${esc(j.error)}</div><p class="spaced">WILMA can remain open. Original files and recovery copies are kept. Open recovery to retry after resolving the problem.</p><div class="formactions"><button id="closeStartupFailure">Close</button><button id="retryStartupRecovery">Open recovery</button></div>`);$('#closeStartupFailure').onclick=()=>$('#modal').close();$('#retryStartupRecovery').onclick=startupRecoveryDialog});
 return true;
}
function startupRecoveryReport(j){
 if(j.kind!=='startuprecovery')return false;
 attempt(async()=>{const r=j.result;await load();render();modal('Interrupted deletion recovered',`<div class="notice green">The remaining accessible originals are in place. ${r.restored||0} file${r.restored===1?' was':'s were'} restored from recovery.</div>${r.retained?'<p class="spaced">'+r.retained+' recovery copies were retained, including any partial extra copies. They are listed in Recovery for separate review.</p>':''}${r.alreadyDeleted?'<div class="notice red spaced">'+r.alreadyDeleted+' files were already permanently deleted before recovery began and could not be restored.</div>':''}<p class="spaced">Your saved labels and analysis are retained. WILMA is refreshing the file list using existing cached details.</p><div class="formactions"><button id="finishStartupRecovery" class="primary">Continue to my library</button></div>`);$('#finishStartupRecovery').onclick=()=>{$('#modal').close();navigate(state.media?'media':'dashboard')}});
 return true;
}
