'use strict';
const catalogFields=[['creator','Creators'],['category','Categories'],['subcategory','Subcategories'],['theme','Themes'],['status','Progress statuses'],['project','Albums / comics / series'],['chapter','Chapters / seasons'],['checkpoint','Checkpoints'],['tags','Other labels']];
function catalogChoicesFor(key){
 const stored=state.labelCatalog?.[key]??classificationLists[key]??(key==='tags'?suggestedOrganisationLabels:[]);
 const used=(state.scan.items||[]).flatMap(x=>key==='tags'?(x.meta.tags||'').split(','):[x.meta[key]||'']);
 const unique=new Map();for(const v of [...stored,...used]){const text=v.trim();if(text&&!unique.has(text.toLowerCase()))unique.set(text.toLowerCase(),text)}
 return [...unique.values()].sort(naturalNameCompare);
}
function catalogInput(id,key,value='',placeholder='Optional',multi=false){
 return `<div class="catalogControl"><div class="catalogInputRow"><input id="${id}" value="${esc(value)}" placeholder="${esc(placeholder)}" data-catalog-key="${key}" ${multi?'data-catalog-multi="1"':''}><button type="button" data-catalog-toggle="${id}" aria-label="Choose ${esc(catalogFields.find(f=>f[0]===key)?.[1]||key)}" aria-expanded="false">Choose…</button></div><div class="catalogChoices" data-catalog-choices="${id}" hidden><input type="search" data-catalog-search="${id}" placeholder="Search saved choices"><div data-catalog-options="${id}"></div></div></div>`;
}
function bindCatalogChoices(root=document){
 root.querySelectorAll('[data-catalog-toggle]').forEach(button=>{
  const id=button.dataset.catalogToggle,input=document.getElementById(id),panel=[...root.querySelectorAll('[data-catalog-choices]')].find(p=>p.dataset.catalogChoices===id);
  if(!input||!panel)return;
  const search=panel.querySelector('[data-catalog-search]'),list=panel.querySelector('[data-catalog-options]');
  const draw=()=>{const all=catalogChoicesFor(input.dataset.catalogKey),found=all.filter(v=>v.toLowerCase().includes(search.value.toLowerCase()));const chosen=(input.dataset.catalogMulti?input.value.split(','):[input.value]).map(s=>s.trim().toLowerCase());
   list.innerHTML=found.slice(0,80).map(v=>`<button type="button" data-choice-value="${esc(v)}" class="${chosen.includes(v.toLowerCase())?'active':''}">${esc(v)}${chosen.includes(v.toLowerCase())?' ✓':''}</button>`).join('')||'<p class="smallnote">No saved choices. Type a new name, or add your lists in Manage labels.</p>';
   if(found.length>80)list.insertAdjacentHTML('beforeend',`<p class="smallnote">${found.length-80} more. Type to narrow the list.</p>`);
   list.querySelectorAll('[data-choice-value]').forEach(b=>b.onclick=()=>{const v=b.dataset.choiceValue;if(input.dataset.catalogMulti){const parts=input.value.split(',').map(s=>s.trim()).filter(Boolean);input.value=(parts.some(s=>s.toLowerCase()===v.toLowerCase())?parts.filter(s=>s.toLowerCase()!==v.toLowerCase()):[...parts,v]).join(', ');draw()}else{input.value=v;panel.hidden=true;button.setAttribute('aria-expanded','false')}input.dispatchEvent(new Event('change',{bubbles:true}))});
  };
  button.onclick=()=>{const open=panel.hidden;root.querySelectorAll('[data-catalog-choices]').forEach(p=>p.hidden=true);root.querySelectorAll('[data-catalog-toggle]').forEach(b=>b.setAttribute('aria-expanded','false'));panel.hidden=!open;button.setAttribute('aria-expanded',String(open));if(open){search.value='';draw();search.focus()}};
  search.oninput=draw;
 });
}
function enhanceCatalogInputs(){
 for(const [id,key,multi]of [['project','project'],['chapter','chapter'],['checkpoint','checkpoint'],['tags','tags',true]]){
  const input=$('#'+id);if(!input||input.dataset.catalogKey)continue;
  const template=document.createElement('div');template.innerHTML=catalogInput(id,key,input.value,input.placeholder,multi);input.replaceWith(template.firstElementChild);
 }
 bindCatalogChoices($('#modal'));
}
function labelCatalogDialog(back=null){
 const fields=catalogFields,original=Object.fromEntries(fields.map(([key])=>[key,[...(state.labelCatalog?.[key]??catalogChoicesFor(key))]])),drafts=Object.fromEntries(fields.map(([key])=>[key,original[key].join('\n')]));let key='creator';
 modal('Manage labels',`<p>Prepare your lists once, then use <b>Choose…</b> when labelling files. These choices are shared across your libraries and sorting tools.</p><div class="fields spaced"><label>Label list<select id="catalogField">${fields.map(([k,n])=>`<option value="${k}">${n}</option>`).join('')}</select></label><label>One name per line<textarea id="catalogValues" rows="12" spellcheck="false" placeholder="Paste creator names here, one per line"></textarea></label><p id="catalogCount" class="smallnote"></p></div><div class="notice spaced">Editing a list changes the available choices. It does not rename labels already assigned to files. Assigned values still appear in file pickers and filters.</div><div class="formactions">${back?'<button id="catalogBack">Back to labelling</button>':''}<button id="saveCatalog" class="primary">Save label lists</button></div>`,back?{label:'Back to labelling',run:back}:null);
 const count=()=>$('#catalogCount').textContent=drafts[key].split('\n').filter(v=>v.trim()).length.toLocaleString()+' choices · paste up to 3,000 per list';
 const draw=()=>{$('#catalogValues').value=drafts[key];$('#catalogValues').placeholder=key==='creator'?'Creator One\nCreator Two':'One choice per line';count()};draw();
 $('#catalogValues').oninput=e=>{drafts[key]=e.target.value;count()};$('#catalogField').onchange=e=>{key=e.target.value;draw()};
 $('#catalogBack')?.addEventListener('click',back);
 $('#saveCatalog').onclick=()=>attempt(async()=>{const b=$('#saveCatalog');b.disabled=true;try{for(const [field]of fields){const values=drafts[field].split('\n').map(v=>v.trim()).filter(Boolean);if(JSON.stringify(values)!==JSON.stringify(original[field]))await api('labelcatalog',{kind:field,values})}await load();render();toast('Label lists saved.');if(back)back();else $('#modal').close()}finally{b.disabled=false}});
}
