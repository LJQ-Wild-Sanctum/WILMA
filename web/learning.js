'use strict';
let learningCache=null,learningRequest=null,helpSearch='',helpGroup='all';
async function getLearning(){
 if(learningCache)return learningCache;
 if(!learningRequest)learningRequest=fetch('/api/learning').then(async r=>{const d=await r.json();if(!r.ok)throw Error(d.error||'Could not open the learning pages.');learningCache=d;return d}).finally(()=>{learningRequest=null});
 return learningRequest;
}
function learningPageInfo(p){return p==='help'?['help','','Learning & FAQ','A little help from Wilma','Learn the basics, explore the sandbox tools, or find a quick answer.']:p==='checkup'?['checkup','','Check my PC','Let’s check your PC','Read your hardware and choose a sensible first test for Wild Life.']:null}
function resourceLink(id,label,classes=''){const r=learningCache?.resources.find(x=>x.id===id);return `<a class="resourceLink ${classes}" href="${esc(r?.url||'#')}" data-resource="${esc(id)}">${esc(label||r?.title||'Open resource')} ↗</a>`}
function bindResources(root=document){root.querySelectorAll('[data-resource]').forEach(a=>a.onclick=e=>{e.preventDefault();attempt(()=>api('openResource',{id:a.dataset.resource}))})}
function openLearning(section='faq'){navigate('help',section)}
function endorsementMarkup(){const rows=launcherRows(),i=rows.findIndex(r=>['app','game'].includes(r.kind)&&(/\bwlmm\b|wild\s*life\s*mod\s*manager/i.test(r.name)||/\bwlmm[^\\/]*\.exe$/i.test(r.target)));const row=rows[i];return `<section class="panel endorsement" id="luckySpotlight"><div class="recommendBadge">RECOMMENDED BY WILD SANCTUM</div><div class="endorsementBody"><img class="luckyLogo" alt="" src="/wlmm.webp"><div><h2>Wild Life Mod Manager <small>by Lucky</small></h2><p>Another handy tool for your Wild Life setup. Lucky’s WLMM helps install and manage compatible game mods. Check its website for downloads, supported game builds and help.</p><div class="inlinebuttons"><a href="https://wlmm.luckybot.one/" class="resourceLink" data-resource="wlmm">Visit WLMM ↗</a><button id="spotlightLaunch">${row?.target?'Open installed WLMM':'Set up WLMM shortcut'}</button><a href="https://ko-fi.com/lucky_dev" class="resourceLink" data-resource="lucky">Support Lucky ↗</a></div></div></div></section>`}
function bindStartLearning(){
 $$('[data-learn]').forEach(b=>b.onclick=()=>openLearning(b.dataset.learn));$('#startPCCheck').onclick=()=>navigate('checkup');
 $('#spotlightLaunch').onclick=()=>{const rows=launcherRows(),i=rows.findIndex(r=>['app','game'].includes(r.kind)&&(/\bwlmm\b|wild\s*life\s*mod\s*manager/i.test(r.name)||/\bwlmm[^\\/]*\.exe$/i.test(r.target)));if(i<0||!rows[i].target){openShortcutSettings();return}attempt(()=>api('openShortcut',Array.isArray(state.shortcuts?.entries)?{kind:'entry',index:i}:legacyLaunch(rows[i])))};
 bindResources();
}
function learningShell(){
 $('#pageActions').innerHTML='';
 $('#content').innerHTML='<div id="learningBody" aria-live="polite"><p>Opening the guide…</p></div>'
}
function learnCommunity(){
 return `<section class="communityIntro"><h2>Wild Life RPG</h2><p>Official game pages and news</p><div class="inlinebuttons">${resourceLink('wildlife-discord')}${resourceLink('game')}${resourceLink('steam')}${resourceLink('substar')}</div></section><section class="communityIntro"><h2>Wild Sanctum</h2><p>Meet other creators and find more game resources.</p><div class="inlinebuttons">${resourceLink('sanctum')}${resourceLink('creator')}<button id="startPCCheck">Check my PC</button></div></section>${shortcutsMarkup()}${endorsementMarkup()}`
}
async function renderLearning(){
 if(!['faq','basics','advanced','modding','community'].includes(tab))tab='basics';learningShell();const wanted=tab;
 try{await getLearning();if(page!=='help'||tab!==wanted)return;drawLearning();}catch(e){if(page==='help')$('#learningBody').innerHTML=`<div class="notice red">${esc(e.message)}</div><button id="retryLearning">Try again</button>`;$('#retryLearning')?.addEventListener('click',renderLearning)}
}
function drawLearning(){
 const c=learningCache,body=$('#learningBody');if(!body)return;
 if(tab==='community'){
  body.innerHTML=learnCommunity();bindStartLearning();bindShortcuts()
 }else if(tab==='basics'){
  body.innerHTML=`<div class="lessonIntro"><img src="/wilma-pointing-left.png" alt=""><div><h2>Where did my download go?</h2>
  <p>In Wild Life, choose <b>Sandbox → Create</b>. Follow the destination on your installation receipt. A character can arrive either way.</p>
  </div></div>
  <div class="fieldGuide">
  <details name="question" id="basicsScene"><summary>${cIcon('map')}It went to Scenes</summary><ol><li>On <b>Select Sandbox Scene</b>, choose <b>Saves</b>.</li><li>Open the world and folder shown by WILMA.</li><li>Choose the saved scene and click <b>Load</b>.</li></ol><p>Missing? Check the Saves tab and confirm the game is using the expected folder. Items installed in a test copy only exist in that copy.</p></details>
  <details name="question" id="basicsCollection"><summary>${cIcon('box')}It went to Prop Collection</summary><ol><li>Load a scene, or create an empty one.</li><li>Open <b>Edit Mode → Prop Collections</b>.</li><li>Drag the character, outfit or prop into the scene.</li></ol><p>For hair and accessories, use the attachment steps in the prop video below.</p></details>
  <details name="question" id="creatorMode"><summary>${cIcon('gamepad-2')}I can’t find Edit Mode</summary><p>Play mode hides the editor. Its T menu summons built-in characters, while Create mode gives you the tools to place downloaded collections.</p><div class="menuShots"><figure><img src="/learn-sandbox-menu.jpg" alt="Wild Life main menu with Sandbox" loading="lazy"><figcaption>1. Open Sandbox.</figcaption></figure><figure><img src="/learn-select-mode.jpg" alt="Choose Create" loading="lazy"><figcaption>2. Select Create.</figcaption></figure></div></details>
  <details name="question" id="basicsManualImport"><summary>${cIcon('file-archive')}Can I import without WILMA?</summary><p>Yes. In Sandbox → Create, choose <b>Import</b> at the bottom of Select Sandbox Scene. Select your real download and read the game’s message. Use Saves to load a scene, or place a Prop Collection from Edit Mode. Follow the creator’s notes for dependencies.</p></details>
  <details name="question"><summary>${cIcon('user-round')}What is a character preset?</summary><p>A preset applies an appearance in the character customiser. A custom character can have its own meshes, hair and attachments. Look in Scenes or Prop Collections for an imported character.</p></details>
  </div>
  <h2 class="watchTitle">Watch offline</h2>
  <div class="filmstrip">${c.basics.map(l=>`<button data-lesson="${esc(l.id)}"><img src="${esc(l.poster)}" alt=""><span><b>${esc(l.title)}</b><small>${l.available?'Play lesson':'View options'} · ${esc(l.duration)}</small></span>${cIcon('play')}</button>`).join('')}</div>
  <details class="courseMore"><summary>More guides</summary><div class="inlinebuttons">${resourceLink('sandbox-video','Official video')}${resourceLink('sandbox-guide','Written guide')}<button data-next-advanced>Scene tools</button></div></details>`;
  body.querySelectorAll('[data-lesson]').forEach(b=>b.onclick=()=>showLesson(b.dataset.lesson));body.querySelector('[data-next-advanced]').onclick=()=>openLearning('advanced');
 }else if(tab==='modding'){
 body.innerHTML=moddingLearningMarkup();
 }else if(tab==='advanced'){
 body.innerHTML=`${Mascot.speech('Ready to make something of your own?','These guides go deeper into Wild Life’s sandbox. Pick one thing to try, work in a practice scene, and build from there. You’ll need Create mode and Edit Mode for the sandbox tools.','thinking-question')}
 <p class="notice">These lessons and references open in your browser and need an internet connection. Want the first steps instead? <button id="advancedBasics" class="textbutton">Go to Learn the basics →</button></p><div class="advancedGrid">${c.advanced.map((l,i)=>`<article class="panel advancedCard"><span class="lessonNumber">${String(i+1).padStart(2,'0')}</span><h3>${esc(l.title)}</h3><p>${esc(l.description)}</p>${resourceLink(l.resource,l.id==='animation'?'Find animation lessons':l.id==='bones'?'Open written guide':l.id==='lua'?'Open Lua reference':'Watch official tutorial')}</article>`).join('')}</div>`;
 $('#advancedBasics').onclick=()=>openLearning('basics');
 }else{
 const groups=[...new Set(c.faq.map(x=>x.group))];body.innerHTML=`${Mascot.speech('What would you like a hand with?','Type a word below, or choose a topic. I’ll help you find the right steps and the original guides. If a download has its own instructions, keep those handy too.','thinking')}
 <section class="faqControls panel"><label for="faqSearch">Search the FAQ</label><input id="faqSearch" type="search" placeholder="Try “Edit Mode”, “preset” or “crash”…" value="${esc(helpSearch)}"><div class="faqTopics" aria-label="FAQ topics"><button data-faq-group="all" aria-pressed="${helpGroup==='all'}">All topics</button>${groups.map(g=>`<button data-faq-group="${esc(g)}" aria-pressed="${helpGroup===g}">${esc(g)}</button>`).join('')}</div><p id="faqCount" class="smallnote" role="status"></p></section><div id="faqAnswers"></div><p class="smallnote faqSource">Based on the developer FAQ and guides supplied for this release. Reviewed 21 October 2026. Follow the developer’s current news for build access, dates and prices.</p>`;
 $('#faqSearch').oninput=e=>{helpSearch=e.target.value;drawFAQAnswers()};body.querySelectorAll('[data-faq-group]').forEach(b=>b.onclick=()=>{helpGroup=b.dataset.faqGroup;body.querySelectorAll('[data-faq-group]').forEach(x=>x.setAttribute('aria-pressed',String(x===b)));drawFAQAnswers()});drawFAQAnswers();
 }
 bindResources(body);Tutorial.refresh();
}
function drawFAQAnswers(){const q=helpSearch.trim().toLocaleLowerCase(),rows=learningCache.faq.filter(x=>(helpGroup==='all'||x.group===helpGroup)&&(!q||`${x.question} ${x.answer} ${x.group}`.toLocaleLowerCase().includes(q)));$('#faqCount').textContent=rows.length+' '+(rows.length===1?'answer':'answers');$('#faqAnswers').innerHTML=rows.map(x=>`<details class="panel faqAnswer" ${q?'open':''}><summary>${esc(x.question)}</summary><p>${esc(x.answer)}</p><div class="inlinebuttons">${x.resources.map(id=>resourceLink(id)).join('')}${x.id==='pc'?'<button id="faqPCCheck">Check my PC →</button>':''}${['creator-mode','custom','props'].includes(x.id)?'<button data-faq-basics>Show me the basics →</button>':''}</div></details>`).join('')||'<p class="notice">No answer found. Try a shorter word or choose All topics.</p>';bindResources($('#faqAnswers'));$$('[data-faq-basics]').forEach(b=>b.onclick=()=>openLearning('basics'));$('#faqPCCheck')?.addEventListener('click',()=>navigate('checkup'))}
async function showLesson(id){const c=await getLearning(),l=c.basics.find(x=>x.id===id);if(!l)return;modal(l.title,`<p><b>Before you start:</b> choose Create, load your scene, then open Edit Mode. Play mode hides the sandbox tools.</p>${l.available?`<video class="tutorialVideo spaced" controls playsinline preload="metadata" poster="${esc(l.poster)}" src="/api/lesson-video?id=${encodeURIComponent(l.id)}"></video><div id="lessonPlaybackError" class="notice red spaced" hidden>The video could not play. Keep the Tutorials folder beside WILMA.exe, or use the online version below.</div>`:'<div class="notice spaced">The video is missing from this WILMA folder. Extract the full Windows ZIP and keep its Tutorials folder beside WILMA.exe. You can also open the online version below.</div>'}<p class="spaced">${esc(l.description)}</p><div class="formactions">${resourceLink(l.resource,'Open video online')}<button id="lessonDone">Back to lessons</button></div>`);$('#lessonDone').onclick=()=>$('#modal').close();$('#modal .tutorialVideo')?.addEventListener('error',()=>{$('#lessonPlaybackError').hidden=false});bindResources($('#modal'))}
document.addEventListener('close',e=>{if(e.target.id==='modal')e.target.querySelectorAll('video').forEach(v=>v.pause())},true);
