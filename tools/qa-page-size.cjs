'use strict';
const fs=require('fs'),path=require('path'),os=require('os'),cp=require('child_process'),assert=require('assert'),{chromium}=require('playwright');
const root=fs.mkdtempSync(path.join(os.tmpdir(),'wilma-page-size-')),profile=path.join(root,'Profile');let app,browser,page;const errors=[],checks=[];
const pass=s=>{checks.push(s);console.log('PASS '+s)};
async function section(name){await page.locator(`[data-page="${name}"]`).click()}
async function size(value,intake=false){await page.locator(intake?'#intakePageSize':'#pageSize').fill(String(value));await page.locator(intake?'#applyIntakePageSize':'#applyPageSize').click()}
(async()=>{try{
 const fixture=fs.readFileSync(path.join(__dirname,'qa-workspace.cjs'),'utf8').match(/const fixture=String.raw`([\s\S]*?)`;/)[1];cp.execFileSync('python3',['-c',fixture,root]);
 cp.execFileSync('python3',['-c',String.raw`
from pathlib import Path
import sys,json,zipfile,hashlib
r=Path(sys.argv[1]);g=r/'SandboxSaveGames';png=(g/'Collections/Characters/Outfits/Hero.png').read_bytes()
media=r/'Media';existing=len(list(media.rglob('*.png')))
for i in range(2505-existing):(media/('Extra %04d.png'%i)).write_bytes(png)
for section in ['Collections/Large page','MySaves/Showroom/Large page']:
 d=g/section;d.mkdir(parents=True)
 for i in range(1105):(d/('Save %04d.json'%i)).write_text(json.dumps({'version':18,'level':'Showroom' if section.startswith('MySaves') else '', 'characters':[],'props':[]}))
downloads=r/'Everyday downloads';downloads.mkdir()
for i in range(1505):(downloads/('Download %04d.png'%i)).write_bytes(png)
(r/'Profile/inbox.json').write_text(json.dumps({'folder':str(downloads),'recursive':False,'items':[]}))
storage=r/'Archives';storage.mkdir();archive=storage/'Shared fixture.wlsave'
with zipfile.ZipFile(archive,'w') as z:z.writestr('Fixture/Fixture.json',json.dumps({'version':18,'level':'','characters':[],'props':[]}))
items=[{'id':'%032x'%i,'path':str(archive),'fileName':'Content %04d.wlsave'%i,'name':'Content %04d'%i,'kind':'collections','size':archive.stat().st_size,'hash':hashlib.sha256(archive.read_bytes()).hexdigest(),'added':'2026-11-17T00:00:00Z','available':True,'labels':{'creator':'Retained creator'}} for i in range(1105)]
(r/'Profile/package-library.json').write_text(json.dumps({'folder':str(storage),'items':items}))
`,root]);
 const before=fs.readFileSync(path.join(profile,'package-library.json'));
 app=cp.spawn(process.env.WL_QA_BINARY,[],{env:{...process.env,WL_STUDIO_DATA:profile,WL_STUDIO_HEADLESS:'1'},stdio:['ignore','pipe','pipe']});const url=await new Promise((resolve,reject)=>{let out='';app.stdout.on('data',b=>{out+=b;const m=out.match(/http:\/\/127\.0\.0\.1:\d+\/\?token=[a-f0-9]+/);if(m)resolve(m[0])});app.on('error',reject)});
 browser=await chromium.launch({headless:true,executablePath:process.env.WL_QA_BROWSER,args:['--no-sandbox']});page=await browser.newPage({viewport:{width:1440,height:940}});page.setDefaultTimeout(30000);page.on('pageerror',e=>errors.push(e.message));await page.goto(url);await page.waitForFunction(()=>state&&!state.scan.running);assert.equal(await page.evaluate(()=>state.version),'1.1.2');assert.equal(await page.evaluate(()=>pageSize),60);
 await section('media');assert.equal(await page.locator('#pageSize').getAttribute('max'),null);await size(2500);assert.equal(await page.locator('#results [data-card]').count(),2500);await page.locator('#next').click();assert.equal(await page.locator('#results [data-card]').count(),5);await page.locator('#prev').click();assert.equal(await page.locator('#results [data-card]').count(),2500);pass('Media renders a real 2,500-card page and pages to the exact remainder without the former 1,000 cap');
 await size(10000);assert.equal(await page.locator('#results [data-card]').count(),2505);await size(0);assert.equal(await page.evaluate(()=>pageSize),10000);assert((await page.locator('#toast').innerText()).includes('positive whole'));await size('2.5');assert.equal(await page.evaluate(()=>pageSize),10000);await size(2500);
 assert.equal(await page.evaluate(()=>positivePageSize(Infinity)),null);assert.equal(await page.evaluate(()=>positivePageSize(Number.MAX_SAFE_INTEGER+1)),null);pass('Large custom values show every available result while zero, fractions and unrepresentable values leave the active size intact');
 for(const sectionName of ['collections','scenes']){await section(sectionName);assert.equal(await page.locator('#pageSize').getAttribute('max'),null);assert.equal(await page.locator('#pageSize').inputValue(),'2500');assert(await page.locator('#results [data-card]').count()>1000)}pass('Prop Collections and Scenes use the same uncapped setting');
 await section('packages');await page.waitForFunction(()=>packageBook?.items.length===1105);assert.equal(await page.locator('#intakePageSize').getAttribute('max'),null);await size(2500,true);assert.equal(await page.locator('#packageGrid .packageCard').count(),1105);await page.locator('#deselectIncomingAll').click();await page.locator('#selectIncomingPage').click();assert.equal(await page.evaluate(()=>packageSelection.size),1105);await page.locator('#deselectIncomingAll').click();pass('Added content displays and selects more than 1,000 real shelf records on a single page');
 await page.locator('#downloadsInboxTab').click();await page.waitForFunction(()=>!inboxLoading&&downloadsBook?.items.length===1505);assert.equal(await page.locator('#inboxGrid .packageCard').count(),1505);await page.locator('#selectDownloadsPage').click();assert.equal(await page.evaluate(()=>downloadSelection.size),1505);await page.locator('#clearDownloadsSelection').click();await size(5000,true);await page.waitForFunction(()=>!inboxLoading&&downloadsBook?.limit===5000);assert.equal(await page.locator('#inboxGrid .packageCard').count(),1505);await size(0,true);assert.equal(await page.evaluate(()=>pageSize),5000);await size(2500,true);pass('Downloads returns the requested large page from the backend, with no hidden 1,000-record clamp');
 await page.reload();await page.waitForFunction(()=>state&&!state.scan.running);assert.equal(await page.evaluate(()=>pageSize),2500);await section('media');assert.equal(await page.locator('#results [data-card]').count(),2500);pass('Reload retains a value above 1,000 instead of clamping it');
 for(const width of [1280,1024,900]){await page.setViewportSize({width,height:800});for(const name of ['media','packages']){await section(name);assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),name+' overflows at '+width)}}
 assert(fs.readFileSync(path.join(profile,'package-library.json')).equals(before));assert.deepEqual(errors,[]);pass('Updated controls fit compact windows and leave stored labels/content unchanged without interface errors');console.log(JSON.stringify({checks:checks.length,root}));
}catch(e){console.error(e);console.error('QA root',root);if(page){console.error(await page.evaluate(()=>({page,items:state.scan.counts.media,pageSize,downloads:downloadsBook?.items.length,error:document.querySelector('#toast')?.textContent})));await page.screenshot({path:path.join(root,'failure.png')}).catch(()=>{})}process.exitCode=1}
finally{if(browser)await browser.close();if(app)app.kill()}})();
