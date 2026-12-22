'use strict';

// Approved artwork only. Poses describe the task state rather than rotating at
// random; ordinary file grids and destructive confirmations stay uncluttered.
const Mascot=(()=>{
 const files=Object.freeze({welcome:'/wilma-welcome.png',pointing:'/wilma-pointing.png',thinking:'/wilma-thinking.png',success:'/wilma-success.png','thinking-question':'/wilma-thinking-question.png','success-celebrate':'/wilma-success-celebrate.png','pointing-left':'/wilma-pointing-left.png','pointing-playful':'/wilma-pointing-playful.png','pointing-calm':'/wilma-pointing-calm.png'});
 const reviewJobs=new Set(['inspect','package','audit','duplicates','compare','insights','mediaversions','mediacachedversions']);
 const sensitiveJobs=new Set(['deleteapply','deleterestore','startuprecovery','packageremove','installundo','mediaimportundo']);
 let lastToastAt=-Infinity;
 function image(pose,classes=''){
  if(!files[pose])throw Error('Unknown Wilma pose');
  return `<img src="${files[pose]}" class="wilmaMascot ${classes}" data-wilma-pose="${pose}" alt="" aria-hidden="true" draggable="false" decoding="async">`;
 }
 function needsReview(result){
  return ['errors','issues','warnings','failed','blocked','conflicts'].some(key=>{
   const value=result?.[key];return Array.isArray(value)?value.length>0:typeof value==='number'?value>0:value===true;
  });
 }
 function jobPose(job){
  if(!job)return null;
  if(job.status==='running')return 'thinking';
  if(job.status!=='complete')return null;
  if(sensitiveJobs.has(job.kind)||reviewJobs.has(job.kind)||/preview|prepare/.test(job.kind)||needsReview(job.result))return 'pointing';
  return 'success';
 }
 function toastPose(message,error,sound){
  if(error||sound!=='success'||/delet|remov|purge|recover|restore|cancel|stopp|fail|error|preview|review|duplicate|versions/i.test(message))return null;
  // A visible completed-task or export illustration already provides the cue.
  if(document.querySelector('#jobbar:not([hidden]) [data-wilma-pose="success"]:not([hidden]),#modal[open] [data-wilma-pose="success"],#modal[open] [data-wilma-pose="success-celebrate"]'))return null;
  const now=performance.now();if(now-lastToastAt<15000)return null;lastToastAt=now;return 'success';
 }
 function speech(title,body,pose='pointing',classes=''){
  return `<aside class="wilmaSpeech assistantCard ${classes}">${image(pose,'assistantPortrait')}<div><span class="assistantName">Wilma</span><h2>${esc(title)}</h2><p>${esc(body)}</p></div></aside>`;
 }
 return Object.freeze({files,image,speech,jobPose,toastPose});
})();
