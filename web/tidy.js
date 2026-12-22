'use strict';
function tidyPageActions(){
 const actions=document.querySelector('#pageActions');if(!actions)return;
 let target=null;
 if(['collections','scenes','media'].includes(page)){
  target=document.querySelector('.folderheading');
  if(target&&actions.children.length){target.replaceChildren();target.classList.add('folderActionHeading')}
 }else if(page==='poses'){
  const about=document.querySelector('.poseintro');
  if(about&&!about.parentElement.classList.contains('libraryTopline')){target=document.createElement('div');target.className='libraryTopline';about.replaceWith(target);target.append(about)}
  else target=document.querySelector('.libraryTopline');
 }else if(page==='assets')target=document.querySelector('.filepane .toolbar');
 else if(page==='packages')target=document.querySelector('.packageToolbar')||document.querySelector('.intakeTools');
 if(!target&&actions.children.length&&!['overview','dashboard','backup','recovery','help','checkup','settings'].includes(page)){
  target=document.querySelector('.libraryHeaderTools');if(!target){target=document.createElement('div');target.className='libraryHeaderTools';document.querySelector('#content').prepend(target)}
 }
 if(target&&actions.children.length)target.append(...actions.children);
 if(page==='media'){
  const bar=document.querySelector('#organisationBar'),tabs=document.querySelector('#content > .tabs');
  if(bar&&tabs)bar.append(tabs);
 }
 if(page==='packages'){
  const review=document.querySelector('#reviewSelectedPackages');if(review&&!packageSelection.size)review.hidden=true;
  document.querySelectorAll('.packageMetrics').forEach(n=>n.hidden=true);
  const media=document.querySelector('#addSelectedMedia');if(media)media.hidden=!incomingSelection.size;
  const box=document.querySelector('.inboxActions');if(box)box.hidden=!downloadSelection.size;
 }
 Website.mountActivity();
}
