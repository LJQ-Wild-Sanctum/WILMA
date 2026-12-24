'use strict';
// Persist UI choices in the profile across launches on different loopback ports.
// Update the current window immediately. Serialize only the changed preference
// so separate windows do not overwrite unrelated choices with older values.
window.ViewPrefs=(()=>{
 const path='/api/view-prefs',values=new Map();
 let pending=Promise.resolve();
 async function init(){
  try{
   const r=await fetch(path);
   if(!r.ok)return;
   for(const [key,value] of Object.entries(await r.json()))values.set(key,value);
  }catch{ /* Display defaults if a preferences file cannot be read. */ }
 }
 function setItem(key,value){
  value=String(value);
  values.set(key,value);
  pending=pending.then(async()=>{
   if(values.get(key)!==value)return;
   const r=await fetch(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({[key]:value}),keepalive:true});
   if(!r.ok)throw Error('Unable to save view');
  }).catch(()=>toast('This view setting only applies until WILMA closes.',true));
  return pending;
 }
 return {init,getItem:key=>values.get(key)??null,setItem};
})();
