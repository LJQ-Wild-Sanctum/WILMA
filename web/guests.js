'use strict';
// An optional margin note with a reply on click. Never appears in a modal,
// a confirmation or a warning. No timers and no external content.
const Guests=(()=>{
 const script={
  scenes:[['grim-1','“Final_v7” is a curious name for a scene.'],['sally_coffee','Oh, that’s the first draft.'],['grim-4','I shall put the kettle back on.']],
  media:[['sally_cool','One photo for the cover. Forty-six more in case I blinked.'],['grim-2','You’re a drawing.'],['sally_peek_lurk','And yet.']],
  home:[['grim-1','One search covers your scenes, props and poses. Even if you filed them under “Stuff”.']],
  optimise:[['grim-2','Sally, why are there three copies of the same chair?'],['sally_cozy_hoodie','I’m making a dining room.'],['grim-4','I walked into that one.']],
  organise:[['grim-3','“Misc” is not a filing system.'],['sally_coffee','Of course it is. There’s also “Misc 2”.'],['grim-4','A dynasty.']],
  advanced:[['sally_popcorn','I gave the door a dramatic entrance.'],['grim-1','And the character?'],['sally_cool','She’s still outside.']],
  modding:[['grim-2','We’ll need a few tools.'],['sally_hammer','I brought my precision instrument.'],['grim-4','Put it down. Slowly.']],
  collections:[['sally_coffee','I made one tiny adjustment to the outfit.'],['grim-1','Which part?'],['sally_cool','The entire outfit.']],
  basics:[['grim-1','Open a scene first. That gives you somewhere to put the furniture.']],
  faq:[['sally_coffee','I looked up “missing clothes”. For technical reasons.']],
  community:[['sally_cool','Found a creation you love? Tell its creator. We live on those messages.']],
  checkup:[['grim-1','Start with the recommended settings. Change one thing at a time.']],
  poses:[['sally_cozy_hoodie','Save the pose before you adjust the fingers. Trust me on this one.']],
  assets:[['grim-1','A chair in three scenes may still need only one texture. Check its links first.']],
  dashboard:[['grim-2','The largest folder is a good place to start looking.']],
  packages:[['sally_popcorn','I was only going to install one outfit. Then I found matching boots.']],
  downloads:[['grim-2','This is where you pick the files. Add content is where you review them.']],
  backup:[['grim-1','Keep a second copy somewhere else. Preferably on another drive.']],
  recovery:[['grim-1','Check the date and folder before you undo a change.']],
  textures:[['sally_peek_lurk','Will anyone see the stitching on the back of that cushion?']],
  linked:[['grim-1','Check which saves use that texture before you shrink it.']],
  exports:[['sally_cool','Keep the original. Tomorrow I might want the other crop.']],
  pairs:[['grim-2','Similar names prove nothing. Compare what’s inside.']],
  settings:[['grim-1','Give your game, media and downloads separate homes.']],
  prefs:[['sally_peek_lurk','Is that the button that makes me disappear?']],
  shortcuts:[['sally_cool','Put the game here. One less icon to hunt for.']],
  data:[['grim-1','Take a moment to check where your recovery files live.']]
 };
 const index=new Map();
 function mount(pref){
  const target=$('#asideNote');if(!target)return;
  const key=page==='help'?(tab==='browse'?'basics':tab):page==='packages'&&window.Intake?.current?.()==='downloads'?'downloads':page==='settings'?(pref||'settings'):page==='optimise'?({folders:'textures',scenes:'linked',media:'exports',pairs:'pairs'}[Health.current()]||'optimise'):page;
  const lines=script[key]||script[page];
  target.replaceChildren();if(!lines||state.uiSettings?.hideGuests||state.startupRecovery?.length)return;
  const reply=lines.length>1,b=document.createElement(reply?'button':'div');if(reply)b.type='button';
  const display=()=>{
   const [file,text]=lines[index.get(key)||0],s=file.startsWith('sally');
   b.className='cameo '+(s?'sally':'grimfang');
   if(reply)b.title='Read '+(s?'Grimfang':'Sally')+'’s reply';
   b.innerHTML=`<img alt="" src="/${file}.webp"><strong>${s?'Sally':'Grimfang'} ${reply?cIcon('chevron-right'):''}</strong><span>${esc(text)}</span>`
  };
  if(reply)b.addEventListener('click',()=>{index.set(key,((index.get(key)||0)+1)%lines.length);display()});
  display();target.append(b)
 }
 function prefs(){
  const host=$('#content');
  for(const item of host.children){
   item.dataset.prefPage=item.id==='shortcutSettings'?'shortcuts':item.matches('#tutorialSettings,.bellSettings')?'prefs':item.querySelector('#showRecovery')?'data':'folders'
  }
  host.insertAdjacentHTML('beforeend',`<section class="panel" data-pref-page="prefs">
    <h2>Wild Sanctum</h2><p>Optional website links open this copy of WILMA. Keep it in a permanent folder. You can still download manually.</p>
    <div id="websiteConnection"></div><button id="wsHistory" class="spaced">Website history</button>
    </section><section class="panel" data-pref-page="prefs"><h2>Content cards</h2><label class="checklabel"><input type="checkbox" id="cardColours" ${state.uiSettings?.noCardColours?'':'checked'}>Use Wild Sanctum colours by content type</label>
    </section><section class="guestPref panel"  data-pref-page="prefs">
    <img alt="" src="/sally_popcorn.webp"><img alt="" src="/grim-2.webp">
    <div><h2>Sally & Grimfang</h2><label class="checklabel"><input id="guestToggle" type="checkbox" ${state.uiSettings?.hideGuests?'':'checked'}>Show their side comments</label>
    <p class="smallnote">Click a comment with an arrow to read the reply.</p></div></section>`);
  Website.mountConnection();$('#wsHistory').onclick=()=>attempt(()=>Website.historyDialog());
  const colours=$('#cardColours');
  colours.onchange=async()=>{
   colours.disabled=true;
   try{state.uiSettings=await api('cardcolours',{hidden:!colours.checked});document.body.classList.toggle('typeColours',!state.uiSettings.noCardColours)}
   catch(e){colours.checked=!colours.checked;toast(e.message,true)}
   finally{colours.disabled=false}
  };
  const b=$('#guestToggle');
  b.onchange=async()=>{
   b.disabled=true;
   try{state.uiSettings=await api('guests',{hidden:!b.checked});mount()}
   catch(e){b.checked=!b.checked;toast(e.message,true)}
   finally{b.disabled=false}
  }
 }
 return {mount,prefs}
})();

// Prefer a creator's label. Avoid guessing from arbitrary filename fragments.
function cardTone(x){
 const key=v=>{
  const label=String(v||'').trim().toLowerCase().replace(/[-_ ]+/g,' ');
  if(/^(characters?|avatars?|presets?)$/.test(label))return 'characters';
  if(/^(props?|furniture|objects?)$/.test(label))return 'props';
  if(/^(outfits?|clothes|clothing|wears?|shoes|accessories)$/.test(label))return 'outfits';
  if(/^(hair|hairstyles?)$/.test(label))return 'hair';
  if(/^(skins?|skin textures?)$/.test(label))return 'skin';
  if(/^(animations?|poses?)$/.test(label))return 'animations';
  if(/^(vehicles?|cars?)$/.test(label))return 'vehicles';
  if(/^(maps?|scenes?|locations?)$/.test(label))return 'maps';
  if(/^(mods?|tools?|guides?|games?|artworks?|resources?)$/.test(label))return label.replace(/s?$/,'s');
  if(/^prop collections?$/.test(label))return 'collection'
 };
 const byLabel=key(x.meta?.category)||key(x.category)||key(x.meta?.subcategory);
 if(byLabel)return byLabel;
 if(x.kind==='collections'){
  const parts=String(x.path||x.folder||'').split(/[\\/]/);
  if(parts.at(-1)?.includes('.'))parts.pop();
  for(const name of parts.reverse()){const match=key(name);if(match)return match}
 }
 return {scenes:'maps',assets:'resources',collections:'collection',poses:'animations',media:'artworks'}[x.kind]||'other'
}
