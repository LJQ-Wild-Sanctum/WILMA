'use strict';

const startSections=[
 ['dashboard','Dashboard','See what you have','See file counts, storage use, recent saves and the biggest files in your connected libraries.',[
  ['Library totals','See how much space each section uses and open the files behind the numbers.'],
  ['Characters & props','Count the characters and props stored in your saves using Count characters & props on Dashboard. A character saved several times is counted each time.']]],
 ['packages','Install content','Bring new content into your library','Drop WL content, images or videos here. They wait in a queue until you choose what to do with them.',[
  ['WL content','Choose a .wlsave or .zip download, pick where its saves belong, then review and install. Close the game before installing.'],
  ['Images & videos','Choose Add to Media, pick a media library and folder, then review whether to copy or move the files.'],
  ['Downloads folder','Optionally connect your everyday downloads folder. WILMA shows supported files there without installing or moving them.'],
  ['Content storage','Optionally choose where WILMA keeps copies of the WL content you add. This is separate from your downloads folder.'],
  ['Installation history','See what WILMA installed and undo a supported installation. Updates keep copies of the files they replace.']]],
 ['collections','Prop Collections','Give saved creations a home','Browse the characters, outfits, hairstyles, props and other creations saved in your Prop Collections.',[
  ['Folders & moves','Make folders, open them in tabs, then drag files into a folder or select files and choose Move to folder. Review the move before confirming.'],
  ['Starter folders','Use + Folder to choose suggested names or create a ready-made set of folders. You decide which items belong in them.'],
  ['Labels & organisation','Prepare label lists, label your files, then use Organise with Wilma to build folders from those labels or your own keyword rules.'],
  ['Names & duplicate copies','Add folder names to filenames, or find files with identical contents. Review the copies and choose which to keep.'],
  ['Backup & deletion','Save selected files into a backup ZIP, send unwanted files to Recovery, or review a permanent deletion.']]],
 ['scenes','Scenes','Keep your maps and versions together','Browse your saved maps, organise your own scene folders, and keep related saves together.',[
  ['Folders & thumbnails','Move or rename your own folders. Each scene travels with its matching preview image. Scenes stay in their original game world.'],
  ['Versions','See groups with at least two related saves. Filename matches are suggestions you can confirm or correct.'],
  ['A folder for each scene','Use Put versions in a folder to choose a name and location for a group. Check the move before confirming.'],
  ['Compare & label','Compare two versions, add a checkpoint note such as Lighting finished, or group selected scenes yourself.'],
  ['Other scene tools','Rename from folder names, find identical saves, organise by labels, or create a backup of your selection.']]],
 ['poses','Poses','Find a favourite pose again','Browse the poses and facial expressions you saved inside Wild Life. Apply them to your characters in the game.',[
  ['Add a picture','The game does not take a picture when you save a pose. Add your own screenshot so you can recognise it in the grid.'],
  ['Manage saved poses','Find, rename, back up or remove saved poses. Their files stay in the folder the game expects.']]],
 ['assets','Assets','Find big imports and see where they are used','These are the model and texture files your custom creations use. Their names and folders matter to the game.',[
  ['Largest files','Sort by size to find large models and textures. Open an import folder to inspect it.'],
  ['Where used?','Check asset links, select an asset, then choose Where used? to find saves that refer to it. A missing link alone does not prove a file is unused.'],
  ['Texture review','Find large textures and see an estimate of their memory use. This is different from the space they take on disk.'],
  ['Inspect an import','Look inside a supported import archive. WILMA protects asset filenames and game folders from ordinary moves and renames.']]],
 ['media','Media','Organise images, animations and videos','Connect one or more media folders, tidy your collection, review duplicate copies and create new edits.',[
  ['Libraries & filters','Switch between collections. Filter by images, animated images or videos, resolution, shape and labels. You can choose several filters at once.'],
  ['Read file details','Read image sizes and video lengths to make filters and sorting useful. For a large collection, read details first and add previews later. Completed work is saved.'],
  ['Find copies & similar videos','Find duplicates checks identical contents. Find similar versions suggests files that may show the same content at another size or quality. Check every match yourself.'],
  ['Labels & folder rules','Create lists of creators, themes and other labels. Label files, then build folder layers such as Creator → Images or Videos → Resolution.'],
  ['Rename from folders','Keep an original filename and add names from its folders, resolution or other known details. Review the new names first.'],
  ['Clips, GIFs & images','Select one file and choose Edit / create. Trim a video, keep or remove parts, save a frame, make a GIF or edit an image. Exports are new files.'],
  ['Albums & contact sheets','Arrange comic pages or episodes, choose folder covers, or export an image sheet showing several selected pictures.']]],
 ['backup','Backup','Keep a spare copy','Create a backup ZIP of selected files and find the backups you have already made.',[
  ['Create a backup','Select files in Prop Collections, Scenes, Poses or Media. Choose Backup ZIP from More tools. Originals stay in place.'],
  ['Include linked assets','For game saves, optionally include directly linked custom assets. Some imports need extra files; check the notes before relying on a ZIP as a complete backup.'],
  ['Restore a backup','Choose a saved backup or another backup ZIP. Check the files and destinations before restoring. Different files already at a destination are protected.']]],
 ['recovery','Recovery','Bring something back or undo a change','Review files sent to Recovery and changes WILMA can undo.',[
  ['Deleted files','Restore a deleted file or folder to its recorded location. WILMA checks for conflicts first.'],
  ['Recent changes','Undo supported moves, renames, installations and other recorded changes. The record tells you what is available.'],
  ['Free recovery space','Delete recovery copies forever when you no longer need them. That removes the restore option. Files already permanently deleted cannot be brought back.']]]
];

function startReadiness(){
 if(state.startupRecovery?.length)return 'An interrupted deletion needs your attention in Recovery before files can be changed.';
 if(!state.library)return 'Choose your Wild Life saves below. Artwork and videos can use a separate Media destination.';
 if(state.installBusy)return 'Your folder is connected. I’m finishing the current file operation.';
 return 'Your game folder is connected. Browse Wild Sanctum, or choose a library section on the left.';
}
function updateStartReadiness(){
 const status=$('#startStatusCopy');if(status)status.textContent=startReadiness();
 const busy=state.installBusy||activeJob?.status==='running'||!!state.startupRecovery?.length;
 $('#startConnectLibrary')?.toggleAttribute('disabled',!!busy);
}
const sandboxSavedLocation=['%LOCALAPPDATA%','WildLifeC','Saved'].join(String.fromCharCode(92));
function sandboxLocationHelp(){const example=['C:','Users','<username>','AppData','Local','WildLifeC','Saved'].join(String.fromCharCode(92));return `<div class="saveFolderHelp"><b>Where do I find it?</b><p>Press <b>Win + R</b>, paste this path and press Enter:</p><code>${esc(sandboxSavedLocation)}</code><div class="pathExample">Usually: ${esc(example)}</div><p>Open <b>SandboxSaveGames</b> inside Saved. Then click Browse below and choose that <b>SandboxSaveGames</b> folder.</p><button data-copy-save-location>Copy location</button><p class="smallnote">Moved your saves? Use the folder selected by <b>Change sandbox save folder</b> on the game’s sandbox scene screen.</p><span data-save-copy-status role="status"></span></div>`}
function bindSandboxLocationHelp(){const b=document.querySelector('[data-copy-save-location]');if(b)b.onclick=async()=>{try{await navigator.clipboard.writeText(sandboxSavedLocation);document.querySelector('[data-save-copy-status]').textContent='Copied. Press Win + R and paste it there.'}catch{modal('Your usual Wild Life save location',`<p>Press Win + R, then copy and paste this path:</p><input class="wide" id="copySaveLocation" readonly value="${esc(sandboxSavedLocation)}"><p class="spaced">Open SandboxSaveGames inside that Saved folder.</p>`);document.querySelector('#copySaveLocation').select()}}}
function renderStartHere(){
 prepareContentTutorial();$('#pageActions').innerHTML='';
 $('#content').innerHTML=`<section class="wilmaWelcome wilmaSpeech"><div><span class="eyebrow">WILD LIFE MANAGEMENT ASSISTANT</span><h2>Hi, I’m Wilma!</h2><p>I’ll help you install new creations, organise your Wild Life library, and keep your images and videos together. Let’s get the right folders connected, then you can make yourself at home.</p></div>${Mascot.image('welcome')}</section>
 <section id="startSetup" class="panel startSetup compactSetup"><div class="panelheading"><h2>${state.library?'Ready for your next creation':'Let’s get you connected'}</h2><button id="dashboardConnect">Change settings</button></div><p id="startStatusCopy" class="smallnote"></p>
 ${state.library?`<div class="connectionReady"><span class="readyTick">✓</span><div><strong>Wild Life saves connected</strong><code>${esc(state.library)}</code></div></div><div class="inlinebuttons"><button id="startBrowseSanctum" class="primary">Browse Wild Sanctum</button><button id="startOpenIncoming">Open incoming content</button></div>`:`<div id="gameFolderSetup">${detectFolderMarkup()}<details id="manualGameFolder"><summary>Choose your save folder manually</summary>${sandboxLocationHelp()}<label class="fields">Game content folder<div class="fieldrow"><input id="startLibraryPath" value="" placeholder="Choose your SandboxSaveGames folder"><button id="startBrowseLibrary">Browse…</button></div></label><button id="startConnectLibrary" class="primary">Connect game folder</button></details></div>`}
 <div id="websiteConnection"></div>
 <details class="mediaSetupDisclosure"><summary>Media destination <span>Optional · artwork and videos</span></summary><p>${state.media?'Your current Media library:':'Choose a separate folder for artwork and videos. You can connect several libraries.'}</p>${state.media?`<code>${esc(state.media)}</code>`:''}<button id="startMediaLibraries">${state.media?'Manage media libraries':'Choose Media destination'}</button></details>
 </section><div id="startTutorialMount"></div>
 <div class="startCredits"><section class="gameCredit panel"><img src="/wildlife-logo.png" alt="Wild Life RPG"><div><span class="eyebrow">MADE FOR WILD LIFE RPG</span><h2>Your creations. Your worlds. A little help keeping them tidy.</h2><p>WILMA helps you manage content for Wild Life RPG, along with your own image and video collections.</p><a class="creditLink" href="https://www.patreon.com/adeptussteve" data-support="game">Visit Wild Life RPG on Patreon ↗</a><button id="gameFAQ" class="gameFAQ">Wild Life FAQ</button></div></section><section class="sanctumCredit panel"><img src="/sanctum-logo.png" alt="Wild Sanctum"><div><h2>A Wild Sanctum creation</h2><p>WILMA is a free community tool from Wild Sanctum, made to give your creations a little more order and you a little more time to enjoy them. Created by LJQUJD, Wild Sanctum’s founder and a Wild Life content creator.</p><a class="creditLink" href="https://www.patreon.com/cw/ljqujd" data-support="sanctum">LJQUJD on Patreon ↗</a><a class="creditLink" href="https://discord.com/invite/s9Bj54hf7c" data-resource="sanctum">Join Wild Sanctum on Discord ↗</a></div></section></div>
 ${learningStartMarkup()}
 ${shortcutsMarkup()}
 ${endorsementMarkup()}
 <section class="startFeatures"><h2>What would you like to do?</h2><p>Choose a section to get started. Open <b>What can I do here?</b> for its tools and examples.</p><div class="startFeatureGrid">${startSections.map(([key,name,title,description,features])=>`<article class="panel startFeature" data-start-section="${key}"><div class="startFeatureHeading">${sectionIcon(key)}<div><span class="eyebrow">${esc(name)}</span><h3>${esc(title)}</h3></div></div><p>${esc(description)}</p><button ${key==='packages'?'id="installContent"':''} data-start-open="${key}" class="primary">Open ${esc(name)} →</button><details><summary>What can I do here?</summary><dl>${features.map(([label,copy])=>`<dt>${esc(label)}</dt><dd>${esc(copy)}</dd>`).join('')}</dl></details></article>`).join('')}</div></section>
 `;
 $('#dashboardConnect').onclick=()=>navigate('settings');
 $('#startBrowseSanctum')?.addEventListener('click',()=>Website.openSite());
 $('#startOpenIncoming')?.addEventListener('click',()=>navigate('packages'));
 $('#startBrowseLibrary')?.addEventListener('click',()=>attempt(async()=>{const r=await api('pick');if(r.path)$('#startLibraryPath').value=r.path}));
 $('#startConnectLibrary')?.addEventListener('click',()=>attempt(async()=>{await api('connect',{kind:'library',path:$('#startLibraryPath').value});await load();render();toast('Game folder connected.')}));
 $('#startMediaLibraries').onclick=()=>mediaLibrariesDialog(()=>{attempt(async()=>{await load();render()})});
 $$('[data-start-open]').forEach(button=>button.onclick=()=>navigate(button.dataset.startOpen));
 $$('[data-support]').forEach(link=>link.onclick=e=>{e.preventDefault();attempt(()=>api('openSupport',{kind:link.dataset.support}))});
 $('#gameFAQ').onclick=()=>openLearning('faq');bindStartLearning();bindSandboxLocationHelp();if(!state.library)bindFolderDetection();positionStartTutorial();bindShortcuts();updateStartReadiness();Website.mountConnection();
}
