// Headless regression checks for the 0.3.2 move and sidebar workflows.
// Requires Playwright, the headless Go build and a Chromium executable.
'use strict';
const fs=require('fs'),os=require('os'),path=require('path'),assert=require('assert'),cp=require('child_process');
const {chromium}=require('playwright');
const root=fs.mkdtempSync(path.join(os.tmpdir(),'wl-move-qa-'));
const library=path.join(root,'SandboxSaveGames'),media=path.join(root,'Media'),profile=path.join(root,'Profile');
const checks=[],errors=[];
let app,browser,page;
const png=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=','base64');
function put(rel,data){const p=path.join(library,rel);fs.mkdirSync(path.dirname(p),{recursive:true});fs.writeFileSync(p,data)}
function saved(rel){put(rel,JSON.stringify({characters:[{}],props:[],notes:'x'.repeat(32768)}));put(rel.replace(/\.json$/,'.PNG'),png)}
function record(name){checks.push(name);console.log('PASS '+name)}
async function goFolder(folder){if(await page.locator('#clearSelection').isVisible()&&await page.locator('#clearSelection').isEnabled())await page.locator('#clearSelection').click();await page.locator('.folderpane [data-folder="'+folder+'"]').click()}
async function checkFile(id){await page.locator('[data-select="'+id+'"]').check()}
async function apply(){const at=await page.evaluate(()=>state.scan.at);await page.locator('#gameClosed').check();await page.locator('#applyPlan').click();await page.waitForFunction(()=>!document.querySelector('#modal').open);await page.waitForFunction(at=>state.scan.at!==at&&!state.scan.running,at)}
async function previewViaPicker(target){await page.locator('[data-op="move"]').click();await page.locator('[data-destination="'+target+'"]').click();await page.locator('#previewOperation').click();await page.locator('#applyPlan').waitFor({state:'visible'})}
async function closeModal(){await page.locator('#closeModal').click()}
async function api(action,data={}){return await page.evaluate(async({action,data})=>{const r=await fetch('/api/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({action,...data})});const body=await r.json();if(!r.ok)throw Error(body.error);return body},{action,data})}
async function waitScan(){await page.waitForFunction(()=>!state.scan.running)}

(async()=>{
 try {
  for(const d of ['Collections/Unsorted','Collections/Sorted','Collections/Keyboard','Collections/Slow','MySaves/Showroom/WorldA','MySaves/Showroom/WorldB','MySaves/NewWildLifeMap','CustomAssets/Pack','CustomPoses'])fs.mkdirSync(path.join(library,d),{recursive:true});
  fs.mkdirSync(media,{recursive:true});fs.mkdirSync(profile,{recursive:true});
  for(let i=0;i<80;i++)saved('Collections/Unsorted/Hero'+String(i).padStart(3,'0')+'.json');
  for(let i=0;i<6000;i++)put('Collections/Sorted/Existing'+String(i).padStart(4,'0')+'.json','{}');
  saved('Collections/Unsorted/Collision.json');saved('Collections/Sorted/cOlLiSiOn.json');
  saved('MySaves/Showroom/WorldA/Scene.json');put('CustomPoses/Pose.json','{"poseSettings":{}}');
  put('CustomAssets/Pack/model.obj','o mesh');
  fs.writeFileSync(path.join(media,'Photo.png'),png);
  // Sparse files make verification last long enough to exercise real Cancel,
  // without allocating gigabytes of RAM or writing gigabytes to disk.
  for(let i=0;i<16;i++){saved('Collections/Slow/Large'+i+'.json');fs.truncateSync(path.join(library,'Collections/Slow/Large'+i+'.json'),512*1024*1024)}
  fs.writeFileSync(path.join(profile,'settings.json'),JSON.stringify({library,media,metadata:{}}));
  app=cp.spawn(process.env.WL_QA_BINARY||'/tmp/wl-tools/wl-headless',[],{env:{...process.env,WL_STUDIO_DATA:profile,WL_STUDIO_HEADLESS:'1'},stdio:['ignore','pipe','pipe']});
  const url=await new Promise((resolve,reject)=>{let out='';const t=setTimeout(()=>reject(Error('App startup timed out')),30000);app.stdout.on('data',b=>{out+=b;const m=out.match(/http:\/\/127\.0\.0\.1:\d+\/\?token=[a-f0-9]+/);if(m){clearTimeout(t);resolve(m[0])}});app.once('exit',n=>reject(Error('App exited '+n)))});
  browser=await chromium.launch({headless:true,executablePath:process.env.WL_QA_BROWSER||'/tmp/wl-tools/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  page=await browser.newPage({viewport:{width:1440,height:940}});page.setDefaultTimeout(12000);page.on('pageerror',e=>errors.push(e.message));
  await page.goto(url);await page.locator('[data-page="collections"]').waitFor();await waitScan();
  assert.equal(await page.locator('.privacy').count(),0);
  assert(!await page.locator('.sidebar').innerText().then(s=>s.includes('LOCAL & FREE')||s.includes('Your workspace.')));
  for(const id of ['connection','help','refresh','privacyToggle'])assert(await page.locator('.sideutils #'+id).isVisible());
  assert.equal(await page.locator('header button').count(),0);assert.equal(await page.locator('.build small').innerText(),'1.1.2');record('Requested sidebar removals and moved controls');
  await page.locator('#help').click();await page.getByRole('heading',{name:'Getting started with WILMA'}).waitFor();await closeModal();
  await page.locator('#privacyToggle').click();assert(await page.locator('body').evaluate(el=>el.classList.contains('privateMode')));await page.locator('#privacyToggle').click();record('Relocated Help and preview controls still work');
  await page.screenshot({path:path.join(root,'dashboard.png')});
  await page.locator('[data-page="collections"]').click();await goFolder('Collections/Unsorted');await page.locator('#sort').selectOption('name');
  for(let i=0;i<5;i++)await checkFile('collections:Collections/Unsorted/Hero'+String(i).padStart(3,'0')+'.json');
  await page.locator('[data-card="collections:Collections/Unsorted/Hero000.json"]').dragTo(page.locator('.folderpane [data-drop-folder="Collections/Sorted"]'));
  await page.locator('#applyPlan').waitFor({state:'visible'});assert((await page.locator('#modalContent').innerText()).includes('10 files'));await apply();
  for(let i=0;i<5;i++){const name='Hero'+String(i).padStart(3,'0');assert(fs.existsSync(path.join(library,'Collections/Sorted',name+'.json')));assert(fs.existsSync(path.join(library,'Collections/Sorted',name+'.PNG')));assert(!fs.existsSync(path.join(library,'Collections/Unsorted',name+'.json')))}
  assert.equal(await page.locator('.folderpane [data-folder="Collections/Sorted"] small').innerText(),'6,006');record('Selected drag-and-drop moves five JSON/PNG pairs and updates folders immediately');
  await goFolder('Collections/Unsorted');await checkFile('collections:Collections/Unsorted/Hero005.json');await checkFile('collections:Collections/Unsorted/Hero006.json');
  await previewViaPicker('Collections/Keyboard');await apply();record('Move picker uses the same reviewed background workflow');
  await goFolder('Collections/Unsorted');await checkFile('collections:Collections/Unsorted/Hero007.json');await page.locator('body').click({position:{x:750,y:90}});await page.keyboard.press('Control+x');await goFolder('Collections/Keyboard');await page.keyboard.press('Control+v');await page.locator('#applyPlan').waitFor({state:'visible'});await apply();record('Ctrl+X and Ctrl+V move path');
  await goFolder('Collections/Unsorted');await checkFile('collections:Collections/Unsorted/Collision.json');await page.locator('[data-op="move"]').click();await page.locator('[data-destination="Collections/Sorted"]').click();await page.locator('#previewOperation').click();await page.getByRole('heading',{name:'Resolve matching filenames'}).waitFor();
  assert.equal(await page.locator('[data-conflict-choice]').count(),1);assert.equal(await page.locator('#jobMeter').count(),0);assert(fs.existsSync(path.join(library,'Collections/Unsorted/Collision.json')));await closeModal();record('Destination collision opens resolution choices and moves nothing before approval');
  await goFolder('Collections/Slow');await page.locator('#selectAll').click();await page.locator('[data-op="move"]').click();await page.locator('[data-destination="Collections/Keyboard"]').click();await page.locator('#previewOperation').click();await page.locator('#cancelJob').waitFor({state:'visible'});
  const responsive=await page.evaluate(async()=>{const t=performance.now();const r=await fetch('/api/status');await r.json();return {ok:r.ok,ms:performance.now()-t}});assert(responsive.ok&&responsive.ms<2000);record('Library status stays responsive during a multi-gigabyte preview');
  await page.locator('#cancelJob').click();await page.getByRole('heading',{name:'Move preview cancelled'}).waitFor();assert.equal(await page.locator('#jobMeter').count(),0);for(let i=0;i<16;i++)assert(fs.existsSync(path.join(library,'Collections/Slow/Large'+i+'.json')));await closeModal();record('Real preview cancellation removes the working screen and leaves all sources intact');
  await goFolder('Collections/Unsorted');await page.locator('#selectAll').click();const selectedCount=await page.evaluate(()=>selected.size);assert.equal(selectedCount,60);await previewViaPicker('Collections/Keyboard');assert((await page.locator('#modalContent').innerText()).includes('120 files'));await apply();record('Bulk picker moves 60 saves and 60 paired thumbnails');
  const h=await api('history');const moved=h.find(x=>x.action==='move'&&x.steps.length===120);assert(moved);await api('undo',{id:moved.id});await page.evaluate(async()=>{await load();render()});await waitScan();record('Bulk move remains recoverable through existing undo');
  await page.locator('[data-page="scenes"]').click();await goFolder('MySaves/Showroom/WorldA');await checkFile('scenes:MySaves/Showroom/WorldA/Scene.json');await previewViaPicker('MySaves/Showroom/WorldB');await apply();assert(fs.existsSync(path.join(library,'MySaves/Showroom/WorldB/Scene.json')));record('Scene folder moves share the fix and preserve world boundaries');
  await page.locator('[data-page="media"]').click();await page.locator('#selectAll').click();await page.locator('#newFolder').click();await page.locator('#folderName').fill('Album');await page.locator('#createFolder').click();await page.waitForFunction(()=>!document.querySelector('#modal').open);await page.locator('#selectAll').click();await previewViaPicker('Album');await apply();assert(fs.existsSync(path.join(media,'Album/Photo.png')));record('Media folder moves share the fix');
  // Exercise the error path where job polling cannot reach the backend.
  await page.locator('[data-page="collections"]').click();await goFolder('Collections/Unsorted');await checkFile('collections:Collections/Unsorted/Hero008.json');
  await page.route('**/api/action',async route=>{if(route.request().postDataJSON()?.action==='job')await route.abort();else await route.continue()});
  await page.locator('[data-op="move"]').click();await page.locator('[data-destination="Collections/Keyboard"]').click();await page.locator('#previewOperation').click();await page.getByRole('heading',{name:'Move preview stopped'}).waitFor();assert.equal(await page.locator('#jobMeter').count(),0);assert(fs.existsSync(path.join(library,'Collections/Unsorted/Hero008.json')));await closeModal();await page.unroute('**/api/action');record('Lost polling response replaces the preparing screen with an error');
  for(const viewport of [{width:1440,height:940},{width:1024,height:700},{width:900,height:650}]){
   await page.setViewportSize(viewport);
   for(const section of ['dashboard','overview','collections','scenes','poses','assets','media','recovery']){
    await page.locator('[data-page="'+section+'"]').click();assert(await page.locator('#title').isVisible());assert(await page.locator('#refresh').isVisible());
    assert(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1));
   }
  }
  record('Sidebar controls remain visible across eight sections at three window sizes');
  await page.setViewportSize({width:1440,height:940});await page.locator('[data-page="dashboard"]').click();
  const large=await page.evaluate(()=>{const start=performance.now();for(let i=0;i<209192;i++)state.scan.items.push({id:'assets:CustomAssets/Large/model'+i+'.obj',kind:'assets',path:'CustomAssets/Large/model'+i+'.obj',name:'model'+i,folder:'CustomAssets/Large',size:500000,modified:Date.now(),preview:'',ext:'.obj',width:0,height:0,meta:{}});state.scan.counts.assets+=209192;state.scan.bytes.assets+=209192*500000;indexItems();nav();render();return performance.now()-start});assert(large<5000);assert.equal(await page.locator('[data-page="assets"] small').innerText(),'209,193');record('Dashboard still handles a large Assets index');
  assert.deepEqual(errors,[]);record('No uncaught interface errors');
  console.log(JSON.stringify({checks:checks.length,largeIndexRenderMs:Math.round(large),statusDuringPreviewMs:Math.round(responsive.ms),screenshots:root},null,2));
  if(process.env.WL_QA_OUTPUT)fs.writeFileSync(process.env.WL_QA_OUTPUT,JSON.stringify({checks,largeIndexRenderMs:large,statusDuringPreviewMs:responsive.ms,screenshot:path.join(root,'dashboard.png')},null,2));
 } finally {if(browser)await browser.close();if(app)app.kill();if(!process.env.WL_QA_KEEP)fs.rmSync(root,{recursive:true,force:true})}
})().catch(e=>{console.error(e);process.exitCode=1});
