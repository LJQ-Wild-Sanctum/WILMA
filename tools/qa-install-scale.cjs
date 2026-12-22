'use strict';
const fs=require('fs'),path=require('path'),os=require('os'),cp=require('child_process'),assert=require('assert'),crypto=require('crypto'),{chromium}=require('playwright');
const root=fs.mkdtempSync(path.join(os.tmpdir(),'wilma-install-scale-')),profile=path.join(root,'Profile'),game=path.join(root,'SandboxSaveGames');
const checks=[],errors=[];let app,browser,page;
const hash=p=>crypto.createHash('sha256').update(fs.readFileSync(p)).digest('hex');
function pass(s){checks.push(s);console.log('PASS '+s)}
async function ready(){await page.waitForFunction(()=>state&&!state.scan.running,null,{timeout:180000})}
async function start(){app=cp.spawn(process.env.WL_QA_BINARY,[],{env:{...process.env,WL_STUDIO_DATA:profile,WL_STUDIO_HEADLESS:'1'},stdio:['ignore','pipe','pipe']});return await new Promise((resolve,reject)=>{let text='';app.stdout.on('data',b=>{text+=b;const m=text.match(/http:\/\/127\.0\.0\.1:\d+\/\?token=[a-f0-9]+/);if(m)resolve(m[0])});app.on('error',reject);app.on('exit',c=>reject(Error('app exit '+c)))})}
async function heading(name){await page.getByRole('heading',{name,exact:true}).waitFor({timeout:180000})}
async function next(selector){await page.locator(selector+' + .reviewPager [data-review-next]').click()}
async function prev(selector){await page.locator(selector+' + .reviewPager [data-review-prev]').click()}
(async()=>{try{
 const fixture=fs.readFileSync(path.join(__dirname,'qa-workspace.cjs'),'utf8').match(/const fixture=String.raw`([\s\S]*?)`;/)[1];cp.execFileSync('python3',['-c',fixture,root]);
 cp.execFileSync('python3',['-c',String.raw`
from pathlib import Path
import sys,json,zipfile
r=Path(sys.argv[1]);game=r/'SandboxSaveGames';d=r/'Incoming';d.mkdir();preview=(game/'Collections/Characters/Outfits/Hero.png').read_bytes()
for n in range(1005):
 name='Limit %04d'%n;data={'version':18,'level':'','characters':[],'props':[{'MeshPath':name+'/Models/mesh.obj'}]}
 with zipfile.ZipFile(d/(name+'.wlsave'),'w',zipfile.ZIP_DEFLATED) as z:
  z.writestr(name+'/'+name+'.json',json.dumps(data));z.writestr(name+'/'+name+'.png',preview);z.writestr(name+'/Models/mesh.obj','o mesh '+str(n))
m=r/'NativeMedia';m.mkdir()
for n in range(501):(m/('Image %04d.png'%n)).write_bytes(preview)
`,root]);
 browser=await chromium.launch({headless:true,executablePath:process.env.WL_QA_BROWSER,args:['--no-sandbox']});page=await browser.newPage({viewport:{width:1440,height:940}});page.setDefaultTimeout(30000);page.on('pageerror',e=>errors.push(e.message));
 await page.goto(await start());await ready();assert.equal(await page.evaluate(()=>state.version),'1.1.2');await page.locator('[data-page="packages"]').click();
 const files=fs.readdirSync(path.join(root,'Incoming')).sort().map(n=>path.join(root,'Incoming',n)),hashes=files.map(hash);
 await page.locator('#installFileInput').setInputFiles(files);await page.waitForFunction(()=>packageBook?.items.length===1005&&!incomingAddRunning&&!installUploadXHR,null,{timeout:180000});
 assert.equal(await page.evaluate(()=>packageSelection.size),1005);assert.equal(await page.locator('#packageGrid [data-select-package]').count(),60);assert(await page.locator('#reviewSelectedPackages').isEnabled());
 pass('A real 1,005-archive drop exceeds the old shelf and batch caps while keeping only the configured page mounted');
 await page.locator('#intakePageSize').fill('1000');await page.locator('#applyIntakePageSize').click();await page.locator('#deselectIncomingAll').click();await page.locator('#selectIncomingPage').click();assert.equal(await page.evaluate(()=>packageSelection.size),1000);await page.locator('#addedNext').click();assert.equal(await page.locator('#packageGrid [data-select-package]').count(),5);await page.locator('#selectIncomingPage').click();assert.equal(await page.evaluate(()=>packageSelection.size),1005);
 pass('Selections span pages beyond 1,000 stored items without imposing an installation count cap');
 await page.locator('#preparePackageSelection').click();await page.locator('#prepareFolder').check();await page.locator('#prepareFolderPath').fill('Limit check');await page.locator('details').filter({has:page.locator('#prepare-label-creator')}).evaluate(el=>el.open=true);await page.locator('#prepare-label-creator').fill('Scale creator');await page.locator('#savePackagePreferences').click();await page.waitForFunction(()=>!document.querySelector('#modal').open);
 await page.locator('#reviewSelectedPackages').click();await heading('Review installation');assert((await page.locator('.installSummary').innerText()).includes('1005 content files'));assert.equal(await page.locator('#installReviewRows>p').count(),100);
 await page.locator('#changeInstallOptions').click();assert.equal(await page.locator('#installOptionRows [data-install-select]').count(),100);const first=await page.locator('#installOptionRows [data-install-select]').first().getAttribute('data-install-select');await page.locator('#installOptionRows [data-install-select]').first().uncheck();await next('#installOptionRows');assert.equal(await page.evaluate(id=>installChoices.get(id).selected,first),false);await prev('#installOptionRows');assert.equal(await page.locator('#installOptionRows [data-install-select]').first().isChecked(),false);await page.locator('#installOptionRows [data-install-select]').first().check();
 await page.locator('#previewInstall').click();await heading('Review installation');for(let i=0;i<10;i++)await next('#installReviewRows');assert.equal(await page.locator('#installReviewRows>p').count(),5);assert((await page.locator('#installReviewRows + .reviewPager').innerText()).includes('1001–1005 of 1,005'));
 await page.screenshot({path:path.join(root,'large-review.png')});pass('Large reviews are paged, preserve option changes across pages, and expose the final item without shrinking the selection');
 await page.locator('#installGameClosed').check();await page.locator('#applyInstall').click();await heading('Content installed');assert.equal(await page.locator('#installedContentRows [data-open-installed]').count(),100);
 for(const n of ['0000','1004']){assert(fs.existsSync(path.join(game,'Collections','Limit check','Limit '+n+'.json')));assert(fs.existsSync(path.join(game,'CustomAssets','Limit '+n,'Models','mesh.obj')))}assert.equal(await page.evaluate(()=>byId('collections:Collections/Limit check/Limit 1004.json').meta.creator),'Scale creator');assert.deepEqual(files.map(hash),hashes);
 pass('All 1,005 real WL downloads install with prepared folders and labels, including the last item, without changing the source archives');
 await page.locator('#doneInstallation').click();await page.locator('#installationHistory').click();await page.locator('[data-undo-install]').first().click();await page.locator('#undoInstallClosed').check();await page.locator('#undoInstallNow').click();await heading('Installation undone');assert(!fs.existsSync(path.join(game,'Collections','Limit check','Limit 1004.json')));await page.locator('#doneInstallation').click();assert.deepEqual(files.map(hash),hashes);
 pass('Undo restores a 1,005-download installation and retains its source archives');
 const mediaFiles=fs.readdirSync(path.join(root,'NativeMedia')).sort().map(n=>path.join(root,'NativeMedia',n)),nativeHashes=mediaFiles.map(hash);
 await page.evaluate(paths=>{window.nativeBatches=[];window.nativePathNames=new Map(paths.map(p=>[p.split('/').pop(),p]));window.nativeListeners=new Set();Object.defineProperty(window,'chrome',{configurable:true,value:{webview:{addEventListener:(name,fn)=>window.nativeListeners.add(fn),removeEventListener:(name,fn)=>window.nativeListeners.delete(fn),postMessageWithAdditionalObjects:(id,files)=>{window.nativeBatches.push(files.length);queueMicrotask(()=>{for(const fn of [...window.nativeListeners])fn({data:{wilmaFilePaths:id,paths:[...files].map(f=>window.nativePathNames.get(f.name))}})})}}}})},mediaFiles);
 await page.locator('#installFileInput').setInputFiles(mediaFiles);await page.waitForFunction(()=>incomingBook?.items.length===501&&!incomingAddRunning,null,{timeout:180000});assert.deepEqual(await page.evaluate(()=>window.nativeBatches),[200,200,101]);assert.equal(await page.evaluate(()=>incomingSelection.size),501);
 pass('A 501-media drop is automatically split into bounded native messages without a user-facing file count limit');
 await page.locator('#addSelectedMedia').click();await page.locator('#importFolder').fill('Large import');await page.locator('#reviewMediaImport').click();await heading('Review media destinations');assert.equal(await page.locator('#mediaReviewRows article').count(),100);for(let i=0;i<5;i++)await next('#mediaReviewRows');assert.equal(await page.locator('#mediaReviewRows article').count(),1);await page.locator('#commitMediaImport').click();await heading('Media added');assert(fs.existsSync(path.join(root,'Media','Large import','Image 0500.png')));assert.deepEqual(mediaFiles.map(hash),nativeHashes);await page.locator('#doneMediaImport').click();
 pass('Media reviews and imports accept more than 500 files, keep every destination reviewable, and preserve copied originals');
 const before=JSON.parse(fs.readFileSync(path.join(profile,'package-library.json'),'utf8'));assert.equal(before.items.length,1005);
 for(const width of [1280,1024,900]){await page.setViewportSize({width,height:800});await page.locator('[data-page="packages"]').click();assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1))}
 const sourceCache=path.join(profile,'media-details-cache.json'),saved=fs.existsSync(sourceCache)?fs.readFileSync(sourceCache):null;app.kill();await new Promise(r=>app.once('exit',r));await page.goto(await start());await ready();await page.locator('[data-page="packages"]').click();await page.waitForFunction(()=>packageBook?.items.length===1005&&incomingBook?.items.length===501);if(saved)assert(fs.readFileSync(sourceCache).equals(saved));assert.equal(JSON.parse(fs.readFileSync(path.join(profile,'package-library.json'),'utf8')).items[1004].labels.creator,'Scale creator');
 pass('Large incoming shelves and prepared labels survive restart, with compact pages fitting supported widths');
 assert.deepEqual(errors,[]);pass('No uncaught interface errors');console.log(JSON.stringify({checks:checks.length,root}));
}catch(e){console.error(e);console.error('Browser errors',errors);console.error('QA root '+root);if(page){console.error(await page.evaluate(()=>({page,items:packageBook?.items.length,incoming:incomingBook?.items.length,job:activeJob?.kind,status:activeJob?.status,error:activeJob?.error,message:activeJob?.message})));await page.screenshot({path:path.join(root,'failure.png')}).catch(()=>{})}process.exitCode=1}
finally{if(browser)await browser.close();if(app){const p=app;await new Promise(r=>{p.once('exit',r);p.kill()})}}})();
