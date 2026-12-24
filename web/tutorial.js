'use strict';

// Help points to controls. It never presses them or confirms a file change.
const Tutorial=(()=>{
 let enabled=false,pending=false,highlights=[];
 const steps=new Map(),dismissed=new Set(),folded=new Set();let left=false;
 const tip=(title,body,target='')=>({title,body,target});
 const guides={
 home:[tip('Your saves, together.','Search across collections, scenes and poses. Open any save for its file tools.','#cFind'),tip('Want to see all your tools?','Press Ctrl+K to search for a tool or a file across your connected folders.','#findAnything')],
 organise:[tip('Try a small folder first.','Pick a library, choose a source folder and review the plan. Nothing moves until you confirm.','.cPlan button.primary')],
 optimise:[tip('Start with a folder.','Choose a folder for a texture pass, or map your scenes to see which files they use. Duplicate folders always get a separate review.','[data-wstab="overview"]')],

  overview:[
   tip('Where are my saves?','Connect automatically checks the usual Wild Life folder. You’ll see the path before I start scanning.','#connectDetectedFolder'),
   tip('Moved your saves?','Choose the folder containing MySaves or Collections. You can paste its path too.','#chooseGameFolderManually')
  ],
  help:[
   tip('Start with the destination.','Scenes open from Saves. Add a Prop Collection from Edit Mode in a loaded scene.','[data-lesson="basics"]'),
   tip('Looking for something else?','Open Questions and type a few words, such as “outfit” or “crash”.','[data-lesson="faq"]')
  ],
  checkup:[
   tip('Let’s start with the parts in your PC.','Read my PC checks the hardware Windows reports. It does not change your game or upload your details.','#readPC'),
   tip('Your starting settings are below.','I use the GPU model, texture memory, CPU and RAM to choose a setup. Change those settings in Wild Life, then adjust them as you add characters, physics and shadow-casting lights.','#pcResults')
  ],
  dashboard:[
   tip('Here’s your collection at a glance.','These numbers show the files I found and the space they use. Click a section’s card to open its files. Need to connect a folder? Start here has the setup steps.',['[data-open-section="collections"]','[data-open-section="scenes"]','[data-open-section="media"]']),
   tip('Want a closer look inside your saves?','Choose Count characters & props on this dashboard. After the count, your results appear here. The same character saved several times is counted each time.','#contentsStats'),
   tip('Something taking up too much space?','The largest files are listed below. Open one to see what it is, then decide what you want to keep.','#browseLargest')
  ],
  packages:[
   tip('Add a download.','Drop a ZIP or .wlsave file. Adding it to the queue leaves the library unchanged.','#packageShelfDrop'),
   tip('Review your selection.','Check destinations and warnings before installing. Use More for naming, storage and labels.','#reviewSelectedPackages'),
   tip('Use Downloads.','Connect a separate downloads folder to pick new files.','[data-install="downloads"]')
  ],
  collections:[
   tip('Let’s find your saved creations.','Scroll sideways to see more folders. Drag a folder onto another to review moving it and everything inside.',['.folderStrip','#folderUp']),
   tip('Ready to move a few things?','Tick the files you want, then choose Move to folder. You can also drag selected files onto a folder. I’ll show you the move before anything changes.','#selectAll'),
   tip('Need some folders to get started?','Click + Folder for suggested names and starter folders. You choose the names, then move your creations into their new homes.','#newFolder'),
   tip('Want help with a bigger tidy-up?','Open Library tools, then Organise with Wilma. Tell me which labels or name rules to use. I’ll prepare a folder plan for you to check.','#libraryTools')
  ],
  scenes:[
   tip('Your maps live here.','Open a folder tile to browse your scenes. You can organise your own folders. Each scene stays in the game world it was saved for.','.folderStrip'),
   tip('Your scene and its picture stay together.','Select scenes, then choose Move to folder. I’ll move each scene with its matching thumbnail after you check and confirm the plan.','#selectAll'),
   tip('Keeping several saves of one scene?','Open Versions to see groups with at least two related saves. You can also select scenes in Browse and choose Group versions.','[data-tab="versions"]')
  ],
  versions:[
   tip('Let’s check which saves belong together.','Similar filenames are suggestions, not proof. Open View versions to check the scenes. These belong together confirms a group. Remove from group fixes a wrong match.','.sceneVersionGrid'),
   tip('Want one folder for a scene’s versions?','Choose Put versions in a folder. Pick where it should go and give it a name. I’ll show you the scenes, pictures and destination before moving them.','[data-version-folder]'),
   tip('A scene missing from these groups?','Single scenes stay in Browse. Select at least two related scenes there, then choose Group versions to make your own group.','#browseAll')
  ],
  poses:[
   tip('These are the poses and faces you saved in the game.','WILMA helps you find and organise them. To apply a pose or expression to a character, open Wild Life and use it there.','.poseintro'),
   tip('Let’s make them easier to recognise.','The game does not take a picture when you save a pose. Add your own screenshot as a thumbnail, then use the grid to find it next time.','[data-thumb]')
  ],
  assets:[
   tip('Looking for what uses the most space?','Sort by size to bring large models and textures to the top. These files have names and folders the game relies on, so ordinary rename and move tools are protected here.','#sort'),
   tip('Wondering where an import is used?','Open Library tools and run Check asset links. Then select one file and choose Where used? I’ll show the saves I found that use it.','#libraryTools'),
   tip('A texture can use more memory than you expect.','Texture review shows large textures and estimates their memory use in the game. That is different from the file size on your drive.','#libraryTools')
  ],
  media:[
   tip('Let’s learn a little about your files.','Open Library tools, then Read media details & previews. Start with file details for a large collection. I’ll save completed work so you can stop and continue later.','#libraryTools'),
   tip('Show just the files you want.','Filters lets you choose images, animations, videos, sizes and shapes. You can tick several choices. Sort by video length or file size to put possible copies near each other.','#toggleLibraryFilters'),
   tip('You choose the labels. I can help make the folders.','Prepare your label lists in Library tools. Select files and choose Label. Then Organise with Wilma can turn those labels into folder layers.','#selectAll'),
   tip('Want to make a clip, GIF or picture?','Select one file and choose Edit / create. Your edit is saved as a new file, so your source stays unchanged.','#selectAll')
  ],
  backup:[
   tip('Let’s keep a spare copy.','Choose files from a section below. Select what you want to save, then open More tools and choose Backup ZIP. Your originals stay in place.','[data-backup-select]'),
   tip('Your saved backups appear here.','Open What’s inside? to see the contents. Review restore checks where the files would go before you confirm. Choose another backup ZIP opens one saved elsewhere.','#backupOther'),
   tip('Keep important backups somewhere safe.','Open backup folder to find your ZIPs. You can copy an important backup to another drive. A spare copy on the same drive cannot protect you if that drive fails.','#backupFolder')
  ],
  recovery:[
   tip('Changed your mind about a deletion?','Deleted files lists copies you can bring back. Choose Restore and check the original location. I’ll stop if another file is in the way.','#recoveryDeleted'),
   tip('Want to undo another change?','Recent changes shows moves, renames and other work WILMA recorded. Open a record and use Undo when it is available.','#recoveryChanges'),
   tip('Ready to clear some space?','Delete recovery copy forever removes the spare copy and its restore option. Check what you’re removing first. Files already permanently deleted cannot be brought back.','#emptyRecovery')
  ],
  settings:[
   tip('Your connected folders live here.','Click WILMA to return Home. This screen lets you change your game folder and media folder later.','#path-library'),
   tip('Keep your favourite shortcuts close.','Add the game, another app, a website or a Discord link. Pinned shortcuts appear in Quick launch.','#shortcutSettings'),
   tip('Make yourself comfortable.','Try my bell at a volume you like, or turn it off. You can switch these tutorial messages on or off separately.','#bellEnabled')
  ]
 };
 const dialogGuides=[
  [/^Organise with Wilma$/,[
   tip('First, tell me which files to organise.','Selected files means the files you ticked. Current view means every matching result, including other pages. Source folder includes the folders inside it.','#organizerScope'),
   tip('Build your folders from the outside in.','For example: Creator, then Images or Videos, then Resolution. Give your files the labels they need first. Click Review moves to check my plan.','#previewOrganizer')
  ]],
  [/^Read media details & previews$/,[
   tip('A big collection? Start with file details.','Choose Dimensions and duration only to read image sizes and video lengths first. Add previews later if you want them. I reuse completed work.','#mediaAnalysisMode'),
   tip('You can stop and come back.','Choose how many files to read and how many workers to use. More workers can make your PC busier. Cancelling keeps the files already completed.','#mediaWorkers')
  ]],
  [/^Find similar versions$/,[
   tip('Have we checked these files before?','Use saved visual analysis compares the pictures I already saved. For your first visual comparison, choose Read missing visual samples so I have pictures to compare.','#comparisonSource'),
   tip('Please check the matches before deleting.','Broad looks for more possible matches and can make more mistakes. The same name or video length does not prove two videos are the same. You choose which files to keep.','#mediaMatchMode')
  ]],
  [/^Move files to a folder$/,[
   tip('Where would you like these files to go?','Choose a folder from the list. Search can help you find it. I’ll show the final locations when you review the move.','#destinationSearch'),
   tip('Already a file with that name?','Keep both gives the incoming file a new numbered name. Skip leaves it where it is. The file already in your destination stays unchanged.','#previewOperation')
  ]],
  [/^Resolve matching filenames$/,[tip('Two files want the same name.','Choose Keep both to give the incoming file a new numbered name. Choose Skip to leave it in its original folder. Your existing destination file stays unchanged.','#keepAllConflicts')]],
  [/^Label your selection$/,[
   tip('Give these files labels you will recognise.','Choose a creator, theme or other label, or type your own. A blank field leaves its current labels alone. These labels belong to WILMA and do not change your game saves.','#bulkClass-creator'),
   tip('Labels can help me make your folders.','After saving, open Organise with Wilma. Choose labels as folder layers, such as Creator followed by Theme. I’ll use the labels you assigned.','#saveBulk')
  ]],
  [/^Rename item$/,[tip('What would you like to call it?','Enter the name without .json or another file ending. Folder / property naming can add folder names or known details, with a preview before anything changes.','#advancedRename')]],
  [/^Put versions in a folder$/,[tip('Choose a home for this scene.','Give the folder a name, then click where it should go in the list. I’ll keep these scenes in their original game world and show the move for you to check.',['#versionFolderName','.versionParentTree'])]],
  [/^Group scene versions$/,[tip('You decide which scenes belong together.','Name this group, then save it. This only groups the scenes in WILMA. It does not move or edit their files.','#sceneGroupName')]],
  [/^Create backup ZIP$/,[tip('These are spare copies of your selection.','Click Create ZIP to copy the selected files into a backup. For game saves, you can also include directly linked custom assets. Your originals stay in place.','#exportNow')]],
  [/^Restore backup$/,[tip('Check where your backup would go.','The list shows the files that would be added. Existing identical files are skipped. Different files already at those locations stop the restore. Confirm only when these are the files you want.','#importCheck')]],
  [/^Review permanent deletion$|^Delete permanently$/,[tip('Please check this choice carefully.','These files will be gone for good. Check every selected file, including files on other pages. Only type DELETE and confirm if you are sure.','#deleteConfirm')]],
  [/^Review permanent deletion from recovery$/,[tip('This removes the recovery copies.','Your current files stay where they are. Deleting these spare copies removes the option to restore them later. Only confirm if you no longer need them.','#purgeConfirm')]],
  [/^Media export complete$/,[tip('Your new edit is ready.','Open it and see how it looks. Your original is unchanged. You can review the exported file in Recovery if you need to undo the export.','#openEditedFile')]]
 ];
 function key(){const filePage=['collections','scenes','poses','assets','media'].includes(page),root=page==='media'?state.media:state.library,phase=filePage?(!root?':setup':state.scan.running?':reading':page==='media'&&mediaWorkspaceLoading?':loading':''):'';return page+':'+root+':'+tab+phase+(page==='packages'?':'+window.Intake?.current?.():'')+(selected.size&&['collections','scenes','media'].includes(page)&&tab==='browse'?':selection':'');}
 function pageGuide(){
  if(page==='packages'&&!state.library&&window.Intake?.current?.()!=='downloads')return [tip('Connect before installing.','You can collect downloads here now. Connect your save folder to review their destination.','[data-connect-packages]')];
  if(page==='overview'&&state.library)return [tip('Back to Home.','Click WILMA from any page to see your library summary, change folders or launch a shortcut.','.wordmark'),tip('Want more detail?','Dashboard shows where your disk space goes. It also checks for missing assets.','.dashLink')];
  if(page==='packages'&&window.Intake?.current?.()==='downloads')return [tip('Choose from a folder.','Downloads lists files on your PC. Choose the ones to send to Add content for review. Your originals stay put.','[data-install="added"]')];
  if(page==='optimise'&&Health.current()==='media')return [tip('Keep your originals.','Review exported copies here. Open the export folder to compare them with your originals.','#wsOpen')];
  if(page==='optimise'&&Health.current()==='scenes')return [tip('Follow an asset link.','Choose a save to see which files it refers to. Some old saves may use formats I can’t read.')];
  if(page==='optimise'&&Health.current()==='pairs')return [tip('Same name, different contents?','Compare the files and linked saves before deciding whether to merge a folder.','#wsScan')];
  if(['collections','scenes','poses','assets','media'].includes(page)){
   const root=page==='media'?state.media:state.library;
   if(!root)return [tip(page==='media'?'Let’s add your pictures and videos.':'Let’s connect your game folder first.',page==='media'?'Click Add media library to choose a folder on your PC. Your files stay where they are. You can add more libraries later.':'Click Connect SandboxSaveGames to return to Start here. Choose your game content folder there, and I’ll find your saved creations.','#connectEmpty')];
   if(state.scan.running||page==='media'&&mediaWorkspaceLoading)return [tip('I’m finding your files.','You can look around or collect downloads in Install content while I work. Moves, renames and other file changes are available when this finishes.','#scanbar')];
  }
  if(page==='scenes'&&tab==='versions')return guides.versions;
  if(selected.size&&['collections','scenes','media'].includes(page)&&tab==='browse')return [
   tip('Here are the files you chose.',`${selected.size.toLocaleString()} ${selected.size===1?'file is':'files are'} selected. The bar tells you if some are on other pages. Clear removes the selection without changing your files.`,'#selectionBar'),
   tip('What would you like to do with them?','Choose Move to folder to pick their new home. Rename changes their names. More tools has Backup ZIP and other actions. I’ll ask you to check file changes before applying them.',['[data-op="move"]','[data-op="rename"]','#moreTools']),
   tip(page==='media'?'Labels for a batch, edits for one file.':'Give these files useful labels.',page==='media'?'Label can update all the files you selected. To make an edit, select just one file and choose Edit / create. Your export is a new copy.':'Label can add a creator, category or theme to the selected files. You can use these labels in Filters or ask Organise with Wilma to build folders from them.','#classifySelection')
  ];
  return guides[page]||[];
 }
 function clearHighlight(){for(const el of highlights){el.classList.remove('tutorialFocus');delete el.dataset.tutorialNumber;}highlights=[];}
 function visibleTargets(target,scope=document){
  const selectors=Array.isArray(target)?target:[target];return [...new Set(selectors.filter(Boolean).flatMap(selector=>{const el=[...scope.querySelectorAll(selector)].find(el=>!el.closest('[hidden]')&&el.getClientRects().length);return el?[el]:[];}))].filter(el=>!el.closest('[hidden]')&&el.getClientRects().length);
 }
 function showTarget(step,scope){
  clearHighlight();highlights=visibleTargets(step.target,scope);if(!highlights.length)return;
  highlights.forEach((el,i)=>{el.classList.add('tutorialFocus');if(highlights.length>1)el.dataset.tutorialNumber=String(i+1)});
  const first=highlights[0];first.scrollIntoView({block:'center',inline:'nearest',behavior:'instant'});if(first.matches('button,input,select,textarea')&&!first.disabled)first.focus({preventScroll:true});
 }
 function sync(){
  const topButton=document.querySelector('[data-control=tutorialToggle]');if(topButton){topButton.setAttribute('aria-pressed',String(enabled));topButton.disabled=pending}
  const toggle=document.getElementById('tutorialToggle');if(toggle){toggle.textContent=pending?'Saving tips…':'Tutorial: '+(enabled?'on':'off');toggle.setAttribute('aria-pressed',String(enabled));toggle.disabled=pending;toggle.title='Turn Wilma’s helpful messages '+(enabled?'off':'on');toggle.onclick=()=>setEnabled(!enabled);}
  const checkbox=document.getElementById('tutorialEnabled');if(checkbox){checkbox.checked=enabled;checkbox.disabled=pending;}
  document.querySelectorAll('[data-tutorial-off]').forEach(b=>b.disabled=pending);document.body.classList.toggle('tutorialMode',enabled);
 }
 function configure(settings){if(!pending)enabled=!!settings?.tutorialEnabled;sync();}
 async function setEnabled(value){
  if(pending)return false;pending=true;sync();
  try{const saved=await api('tutorial',{tutorial:value});enabled=!!saved.tutorialEnabled;state.uiSettings=saved;if(enabled){dismissed.clear();steps.clear();folded.clear();}else clearHighlight();return true;}
  catch(error){toast('Could not save tutorial mode: '+error.message,true);return false;}
  finally{pending=false;sync();updateWilmaGuide();refresh();refreshModal();}
 }
 function card(host,context,list,compact=false,scope=document){
  if(!enabled||!list.length||dismissed.has(context)){host.hidden=true;host.replaceChildren();delete host.dataset.signature;return;}
  host.hidden=false;const index=Math.min(steps.get(context)||0,list.length-1),step=list[index],targets=visibleTargets(step.target,scope);
  const small=folded.has(context);
  const signature=context+'|'+index+'|'+step.body+'|'+targets.length+'|'+small+'|'+left;
  if(host.dataset.signature===signature)return;
  host.dataset.signature=signature;
  host.classList.toggle('folded',small);host.classList.toggle('hintLeft',left);
  if(small){
   host.innerHTML=`<button data-resume-tip aria-label="Show Wilma’s tip" title="Show Wilma’s tip">${Mascot.image('pointing','tutorialMascot')}</button>`;
   host.querySelector('[data-resume-tip]').onclick=()=>{folded.delete(context);card(host,context,list,compact,scope)};return
  }
  host.innerHTML=`<div class="tutorialCopy"><div class="tutorialHeading">${Mascot.image('pointing','tutorialMascot')}<span>Wilma ${list.length>1?' · '+(index+1)+'/'+list.length:''}</span><button data-swap class="quiet" title="Move to the other side" aria-label="Move tip to other side">↔</button><button data-fold class="quiet" title="Minimise" aria-label="Minimise tip">−</button><button data-tutorial-dismiss class="quiet" aria-label="Dismiss tip for this page" title="Dismiss tip for this page">×</button></div><h2>${esc(step.title)}</h2><p>${esc(step.body)}</p><div class="tutorialActions">${targets.length?'<button data-tutorial-show>Show me</button>':''}<button data-tutorial-back ${index?'':'hidden'}>Back</button><button data-tutorial-next>${index===list.length-1?'Got it':'Next tip →'}</button></div></div>`;
  const fold=()=>{folded.add(context);card(host,context,list,compact,scope)};
  host.querySelector('[data-fold]').onclick=fold;
  host.querySelector('[data-swap]').onclick=()=>{left=!left;card(host,context,list,compact,scope)};
  host.querySelector('[data-tutorial-dismiss]').onclick=()=>{dismissed.add(context);clearHighlight();card(host,context,list,compact,scope)};
  host.querySelector('[data-tutorial-show]')?.addEventListener('click',()=>showTarget(step,scope));
  host.querySelector('[data-tutorial-back]').onclick=()=>{clearHighlight();steps.set(context,Math.max(0,index-1));card(host,context,list,compact,scope)};
  host.querySelector('[data-tutorial-next]').onclick=()=>{clearHighlight();if(index===list.length-1)dismissed.add(context);else steps.set(context,index+1);card(host,context,list,compact,scope)};
  sync();
 }
 function refresh(){sync();if(highlights.some(el=>!el.isConnected))clearHighlight();const host=document.getElementById('wilmaTutorial');if(host)card(host,key(),pageGuide());}
 function replay(){folded.delete(key());dismissed.delete(key());steps.delete(key());refresh();document.getElementById('wilmaTutorial')?.scrollIntoView({block:'nearest',behavior:'instant'});}
 function refreshModal(){
  const modal=document.getElementById('modal'),body=document.getElementById('modalContent');if(!modal?.open)return;
  const title=document.getElementById('modalTitle')?.textContent||'';
  if(title==='Getting started with WILMA'){
   let help=body.querySelector('#tutorialHelp');if(!help){help=document.createElement('div');help.id='tutorialHelp';help.className='tutorialHelp wilmaSpeech';body.querySelector('.modalhead').after(help);}
   help.innerHTML=`${Mascot.image('pointing','tutorialMascot')}<div><p>I can explain the screen you’re on and point to the buttons. You can turn my tips off whenever you like.</p><button id="replayTutorial" class="primary">${enabled?'Restart this section’s tips':'Turn on Wilma’s tutorial'}</button>${enabled?'<button data-tutorial-off>Turn tutorial off</button>':''}</div>`;
   help.querySelector('#replayTutorial').onclick=async()=>{if(enabled||await setEnabled(true)){modal.close();replay()}};help.querySelector('[data-tutorial-off]')?.addEventListener('click',()=>setEnabled(false));return;
  }
  const entry=dialogGuides.find(([pattern])=>pattern.test(title));let host=body.querySelector('#modalTutorial');if(!enabled||!entry){host?.remove();return;}
  if(!host){folded.add('dialog:'+title);host=document.createElement('aside');host.id='modalTutorial';host.className='wilmaTutorial compactTutorial';host.setAttribute('aria-label','Wilma tutorial');body.querySelector('.modalhead').after(host);}card(host,'dialog:'+title,entry[1],true,body);
 }
 function mountSettings(){
  const host=document.createElement('section');host.className='panel tutorialSettings';host.id='tutorialSettings';host.innerHTML='<h2>Wilma’s tutorial</h2><p>Friendly tips explain what you can do on each screen. Show me points to the buttons without pressing them. Your on/off choice is remembered the next time you open WILMA.</p><label class="checklabel spaced"><input type="checkbox" id="tutorialEnabled"> Show tutorial messages</label><button id="restartTutorial">Restart this section’s tips</button>';
  document.getElementById('content').append(host);host.querySelector('#tutorialEnabled').onchange=e=>setEnabled(e.target.checked);host.querySelector('#restartTutorial').onclick=async()=>{if(enabled||await setEnabled(true))replay()};sync();
 }
 document.addEventListener('close',event=>{if(event.target.id==='modal'){clearHighlight();refresh()}},true);document.addEventListener('keydown',event=>{if(event.key==='Escape')clearHighlight()});
 return Object.freeze({configure,refresh,refreshModal,mountSettings,setEnabled,get enabled(){return enabled;}});
})();
