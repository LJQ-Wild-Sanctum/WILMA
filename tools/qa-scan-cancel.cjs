'use strict';
const fs=require('fs'),path=require('path'),os=require('os'),cp=require('child_process'),assert=require('assert'),crypto=require('crypto'),{chromium}=require('playwright');
const root=fs.mkdtempSync(path.join(os.tmpdir(),'wilma-scan-cancel-')),profile=path.join(root,'Profile'),game=path.join(root,'SandboxSaveGames');
const fixture=fs.readFileSync(path.join(__dirname,'qa-workspace.cjs'),'utf8').match(/const fixture=String.raw`([\s\S]*?)`;/)[1];
const checks=[],errors=[];let app,browser,page,releaseProgress;
const digest=p=>crypto.createHash('sha256').update(fs.readFileSync(p)).digest('hex');
function pass(s){checks.push(s);console.log('PASS '+s)}
async function start(){app=cp.spawn(process.env.WL_QA_BINARY,[],{env:{...process.env,WL_STUDIO_DATA:profile,WL_STUDIO_HEADLESS:'1'},stdio:['ignore','pipe','pipe']});return await new Promise((resolve,reject)=>{let out='';app.stdout.on('data',b=>{out+=b;const m=out.match(/http:\/\/127\.0\.0\.1:\d+\/\?token=[a-f0-9]+/);if(m)resolve(m[0])});app.on('error',reject);app.on('exit',c=>reject(Error('app exit '+c)))})}
(async()=>{try{
 cp.execFileSync('python3',['-c',fixture,root]);
 const media=path.join(root,'Media','Review','Shot 000.png'),info=fs.statSync(media,{bigint:true});
 fs.writeFileSync(path.join(profile,'media-details-cache.json'),JSON.stringify({[media]:{size:Number(info.size),modified:Number(info.mtimeNs),width:180,height:120,samplesRead:true,fingerprints:['0000000000000001'],notes:'saved analysis sentinel'}}));
 browser=await chromium.launch({headless:true,executablePath:process.env.WL_QA_BROWSER,args:['--no-sandbox']});
 page=await browser.newPage({viewport:{width:1280,height:800}});page.setDefaultTimeout(45000);page.on('pageerror',e=>errors.push(e.message));
 await page.goto(await start());await page.waitForFunction(()=>state.version==='1.0.1'&&!state.scan.running&&state.scan.items.length>0);
 const baseline=await page.evaluate(()=>({count:state.scan.items.length,at:state.scan.at,assets:state.scan.counts.assets}));
 const saved=Object.fromEntries(['settings.json','media-details-cache.json','image-index-cache.json'].map(n=>[n,digest(path.join(profile,n))]));
 const big=path.join(game,'CustomAssets','Large fixture');fs.mkdirSync(big);const seed=path.join(big,'Seed.bin');fs.writeFileSync(seed,'unchanged asset');const seed2=path.join(big,'Seed 2.bin');fs.writeFileSync(seed2,'second unchanged asset');
 const count=80000;for(let i=0;i<count;i++)fs.linkSync(i<count/2?seed:seed2,path.join(big,'Asset '+String(i).padStart(6,'0')+'.bin'));
 let intercepted=false,notifyCaptured;const captured=new Promise(r=>notifyCaptured=r),blocked=new Promise(r=>releaseProgress=r);
 await page.route('**/api/progress',async route=>{const response=await route.fetch(),data=await response.json();if(!intercepted&&data.running){intercepted=true;notifyCaptured();await blocked;}await route.fulfill({response,json:data});});
 await page.evaluate(async()=>{await api('scan');await load();void pollScan()});
 await Promise.race([captured,new Promise((_,reject)=>setTimeout(()=>reject(Error('No running scan was captured')),10000))]);
 assert(await page.locator('#cancelScan').isVisible());assert(await page.locator('#refresh').isDisabled());
 await page.locator('#cancelScan').click();await page.waitForFunction(()=>!state.scan.running&&state.scan.cancelled&&document.querySelector('#scanbar').hidden);
 assert.equal(await page.locator('#refresh').innerText(),'↻ Scan again');assert.equal(await page.evaluate(()=>state.scan.items.length),baseline.count);
 releaseProgress();await page.waitForTimeout(150);assert(await page.locator('#scanbar').isHidden());assert.equal(await page.evaluate(()=>state.scan.cancelled),true);
 pass('Cancel stops a real large-library scan, clears the banner and ignores a delayed pre-cancellation progress response');
 for(const [name,hash] of Object.entries(saved))assert.equal(digest(path.join(profile,name)),hash,name+' changed on cancel');
 assert.equal(fs.readFileSync(seed,'utf8'),'unchanged asset');assert.equal(await page.evaluate(()=>byId('media:Review/Shot 000.png').meta.notes),'Keep these labels');
 pass('Cancelling preserves completed results, labels, saved media analysis, image cache and original content');
 await page.screenshot({path:path.join(root,'cancelled.png')});
 await page.locator('#refresh').click();await page.waitForFunction(n=>!state.scan.running&&!state.scan.cancelled&&state.scan.counts.assets===n,baseline.assets+count+2,{timeout:45000});
 assert.equal(await page.locator('#refresh').innerText(),'↻ Refresh');assert(await page.locator('#scanbar').isHidden());
 assert.equal(await page.evaluate(()=>state.scan.cachedImages),131);assert.equal(digest(path.join(profile,'settings.json')),saved['settings.json']);assert.equal(digest(path.join(profile,'media-details-cache.json')),saved['media-details-cache.json']);
 pass('Scan again completes a fresh check, finds the additional 80,002 files, and reuses all 131 cached image details');
 for(const viewport of [{width:1440,height:940},{width:1280,height:800},{width:1024,height:700},{width:900,height:650}]){
  await page.setViewportSize(viewport);await page.evaluate(()=>scanUI({...state.scan,running:true,cancelled:false,phase:'Checking CustomAssets',progress:259800,elapsedMs:409000,cachedImages:77402}));
  const bounds=await page.locator('#cancelScan').boundingBox();assert(bounds&&bounds.x>=0&&bounds.x+bounds.width<=viewport.width);assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
  await page.screenshot({path:path.join(root,'running-'+viewport.width+'.png')});await page.evaluate(()=>scanUI({...state.scan,running:false,cancelled:false}));
 }
 pass('Cancel remains visible without horizontal overflow at four desktop widths');
 assert.deepEqual(errors,[]);assert.equal(await page.evaluate(()=>state.version),'1.1.2');pass('No interface errors and the version remains 1.0.1');
 console.log(JSON.stringify({checks:checks.length,root}));
}catch(e){console.error(e);console.error('Browser errors',errors);console.error('QA root '+root);if(page)await page.screenshot({path:path.join(root,'failure.png')}).catch(()=>{});process.exitCode=1;}finally{releaseProgress?.();if(browser)await browser.close();if(app){const p=app;await new Promise(r=>{p.once('exit',r);p.kill()})}}})();
