'use strict';
// Original offline cowbell cues. Audio is optional: failures never affect operations.
const SoundFX=(()=>{
 let prefs={enabled:true,volume:35},configured=false,save=()=>{},context=null,master=null,unlocked=false,epoch=0,last=-Infinity,lastKind='';
 const buffers=new Map(),active=new Set(),files={notice:'/bell-notice.wav',success:'/bell-success.wav',error:'/bell-error.wav'};
 function sync(){const b=document.querySelector('#soundToggle');if(b){b.textContent='Bell sounds: '+(prefs.enabled?'on':'off');b.setAttribute('aria-pressed',String(prefs.enabled));b.title=prefs.enabled?'Mute Wilma’s bell sounds':'Enable Wilma’s bell sounds'}const c=document.querySelector('#bellEnabled');if(c)c.checked=prefs.enabled;const v=document.querySelector('#bellVolume');if(v)v.value=prefs.volume;const o=document.querySelector('#bellVolumeLabel');if(o)o.textContent=prefs.volume+'%';document.querySelectorAll('[data-bell-test]').forEach(b=>b.disabled=!prefs.enabled||prefs.volume===0);if(master)master.gain.value=prefs.volume/100*.5}
 function stop(){epoch++;for(const source of active){try{source.stop()}catch{}}active.clear()}
 function set(next){prefs={...prefs,...next};if(!prefs.enabled||!prefs.volume)stop();sync();save({...prefs})}
 function configure(next,force=false){if(configured&&!force)return;configured=true;prefs={enabled:typeof next?.enabled==='boolean'?next.enabled:true,volume:Number.isInteger(next?.volume)?Math.max(0,Math.min(100,next.volume)):35};if(!prefs.enabled||!prefs.volume)stop();sync()}
 function unlock(e){if(!e.isTrusted)return;unlocked=true;if(!prefs.enabled)return;try{const Audio=window.AudioContext||window.webkitAudioContext;if(!Audio)return;if(!context){context=new Audio();master=context.createGain();master.gain.value=prefs.volume/100*.5;master.connect(context.destination)}if(context.state==='suspended')context.resume().catch(()=>{})}catch{}}
 document.addEventListener('pointerdown',unlock,{capture:true});document.addEventListener('keydown',unlock,{capture:true});
 async function play(kind='notice',preview=false){
  if(!unlocked||!prefs.enabled||!prefs.volume||!context||!files[kind])return;
  const now=performance.now();if(!preview&&kind===lastKind&&now-last<350)return;last=now;lastKind=kind;const ticket=++epoch;
  try{if(context.state!=='running')return;if(!buffers.has(kind)){const promise=fetch(files[kind]).then(r=>{if(!r.ok)throw Error('Audio unavailable');return r.arrayBuffer()}).then(b=>context.decodeAudioData(b));buffers.set(kind,promise);promise.catch(()=>buffers.delete(kind))}const buffer=await buffers.get(kind);if(ticket!==epoch||!prefs.enabled||!prefs.volume||performance.now()-now>1500||context.state!=='running')return;
   // A new cue replaces the previous one, so repeated notices never stack loudly.
   for(const source of active){try{source.stop()}catch{}}active.clear();const source=context.createBufferSource();source.buffer=buffer;source.connect(master);source.onended=()=>{active.delete(source);source.disconnect()};active.add(source);source.start();
  }catch{}
 }
 function mountSettings(){const panel=document.createElement('div');panel.className='panel bellSettings';panel.innerHTML='<img src="/wilma-pointing.png" class="wilmaBellAvatar wilmaMascot" data-wilma-pose="pointing" alt="" aria-hidden="true" draggable="false"><div><h2>Wilma’s bell</h2><p>A soft tap for notices, a brighter double ring for completed tasks, and a lower ring for errors.</p><label class="checklabel"><input id="bellEnabled" type="checkbox"> Enable bell sounds</label><label class="bellVolumeControl" for="bellVolume">Volume <output id="bellVolumeLabel"></output><input id="bellVolume" type="range" min="0" max="100" step="5"></label><div class="inlinebuttons"><button data-bell-test="notice">Preview notice</button><button data-bell-test="success">Preview completion</button><button data-bell-test="error">Preview error</button></div><p class="smallnote">Works offline. No sounds at startup or on every click. Your mute and volume settings are remembered.</p></div>';
 document.querySelector('#content').append(panel);sync();panel.querySelector('#bellEnabled').onchange=e=>set({enabled:e.target.checked});panel.querySelector('#bellVolume').oninput=e=>{prefs.volume=Number(e.target.value);if(!prefs.volume)stop();sync()};panel.querySelector('#bellVolume').onchange=()=>save({...prefs});panel.querySelectorAll('[data-bell-test]').forEach(b=>b.onclick=()=>play(b.dataset.bellTest,true));
 }
 document.addEventListener('DOMContentLoaded',()=>{const b=document.querySelector('#soundToggle');if(b)b.onclick=()=>set({enabled:!prefs.enabled});sync()});
 return {configure,play,mountSettings,onSave:fn=>{save=fn},settings:()=>({...prefs})};
})();
