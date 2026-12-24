"""Synthetic automatic setup, offline update UI, controls, Quick launch and restart."""
from pathlib import Path
import tempfile, json, os, subprocess, hashlib, sys, time
from playwright.sync_api import sync_playwright
app=Path(sys.argv[1]).resolve();web=Path(sys.argv[2]).resolve()
errors=[];external=[];feeds=[];launch=[]
def getFiles(base):
 return {str(p.relative_to(base)):hashlib.sha256(p.read_bytes()).hexdigest() for p in base.rglob('*') if p.is_file()}
with tempfile.TemporaryDirectory() as tmp,sync_playwright() as pw:
 d=Path(tmp);profile=d/'profile';base=d/'AppData/Local';lib=base/'WildLifeC/Saved/SandboxSaveGames'
 br=pw.chromium.launch(executable_path=os.environ['CHROMIUM_EXE'],args=['--disable-background-networking'])
 def start():
  global srv,p
  srv=subprocess.Popen([str(app)],env={**os.environ,'HOME':str(d),'LOCALAPPDATA':str(base),'WL_STUDIO_HEADLESS':'1','WL_STUDIO_DATA':str(profile)},stdout=subprocess.PIPE,text=True)
  url=srv.stdout.readline().strip()
  p=br.new_page(viewport={'width':1366,'height':768});p.set_default_timeout(6000)
  p.on('pageerror',lambda e: errors.append(str(e)))
  def route(r):
   u=r.request.url
   if not u.startswith('http://127.0.0.1:'):external.append(u);return r.abort()
   if '/api/public-release' in u:
    feeds.append(u)
    if len(feeds)==1:return r.fulfill(json={'version':'1.4.2','available':False})
    if len(feeds)==2:return r.fulfill(status=503,json={'error':'Offline test'})
    if len(feeds)==3:return r.fulfill(json={'version':'2.0.1','available':True,'bytes':30000})
    assert u.endswith('?version=2.0.1')
    return r.fulfill(json={'path':'Test location'})
   if '/api/action' in u and r.request.post_data_json.get('action')=='openShortcut':
    launch.append(r.request.post_data_json);return r.fulfill(json={'ok':True})
   return r.continue_()
  p.route('**/*',route);p.goto(url);p.wait_for_selector('#startSetup')
 def stop():
  p.close();srv.terminate();srv.wait()
 def click(selector):
  p.click(selector);p.wait_for_timeout(120)
 start()
 try:
  assert p.locator('.dashLink').is_disabled() and not feeds and not external
  assert p.locator('#top .major [aria-current]').count()==0
  click('#connectDetectedFolder');p.wait_for_selector('#startLibraryPath')
  assert not lib.is_dir();click('#cancelConnect')
  click('#checkPublic');assert 'No newer signed update available' in p.inner_text('#portableNote') and not p.locator('#getPublic').count()
  click('#checkPublic');assert 'Offline test' in p.inner_text('#portableNote')
  click('#checkPublic');click('#getPublic');p.wait_for_selector('#showPublic')
  print('PASS no automatic request, old release rejected, offline retry, explicit ZIP offer and completion (stubbed public responses)')
  (lib/'Collections/Outfits').mkdir(parents=True)
  (lib/'Collections/Outfits/Jacket.json').write_text('{"props":[],"characters":[]}')
  (lib/'Collections/Outfits/Jacket.png').write_bytes((web/'wilma-welcome.png').read_bytes())
  before=getFiles(lib)
  click('#connectDetectedFolder');assert str(lib) in p.inner_text('#modal');click('#cancelConnect')
  assert p.locator('.dashLink').is_disabled() and not p.evaluate('state.library')
  click('#connectDetectedFolder');click('#startConnectLibrary');p.wait_for_selector('.miniDash')
  assert p.evaluate('state.library')==str(lib) and not p.evaluate('privateMode')
  assert p.locator('.dashLink').is_enabled()
  click('#switchFolder');click('#connectDetectedFolder');click('#insteadManual');p.wait_for_selector('#startLibraryPath');click('#cancelConnect')
  click('.dashLink');assert p.evaluate('page')=='dashboard'
  click('.wordmark');click('.miniDash [data-jump=collections]')
  p.wait_for_selector('.card[data-tone=outfits]');assert p.locator('.card img').first.is_visible()
  print('PASS missing location, auto detect, confirmation cancel, connect, mini summary, change to manual, dashboard guard, Home and preview')
  click('.wordmark');click('#startOpenIncoming');p.wait_for_selector('#packageShelfDrop')
  pos=p.locator('#packageShelfDrop').bounding_box();click('[data-control=tutorialToggle]');p.wait_for_selector('#wilmaTutorial')
  assert p.locator('#packageShelfDrop').bounding_box()==pos
  assert p.evaluate("getComputedStyle(document.getElementById('wilmaTutorial')).position")=='fixed'
  x=p.locator('#wilmaTutorial').bounding_box()['x'];click('[data-swap]');assert p.locator('#wilmaTutorial').bounding_box()['x']<x
  click('[data-tutorial-show]')
  assert p.locator('#wilmaTutorial:not(.folded) [data-tutorial-next]').is_visible() and p.locator('.tutorialFocus').count()
  click('[data-fold]');click('[data-resume-tip]');click('[data-tutorial-next]');click('[data-tutorial-dismiss]')
  click('[data-install=downloads]');assert 'Choose from a folder' in p.inner_text('#wilmaTutorial')
  click('[data-control=tutorialToggle]');assert p.locator('#wilmaTutorial').is_hidden()
  print('PASS floating guidance, zero layout shift, switching sides, folding, highlighting, resuming, next, dismiss, separate Downloads guidance')
  click('[data-place=learn]');click('[data-lesson=community]');p.wait_for_selector('.luckyLogo')
  assert p.evaluate("document.querySelector('.luckyLogo').naturalWidth>0")
  assert p.locator('[data-resource=wildlife-discord]').get_attribute('href').startswith('https://discord.com/invite/')
  click('[data-control=settings]');click('[data-prefs=prefs]');p.wait_for_selector('#enableWebsite');assert not p.locator('#websiteQuick').is_checked();click('#cardColours');assert p.evaluate('state.uiSettings.noCardColours')
  click('.wordmark');click('#manageQuick');click('[data-add-launcher=web]')
  p.locator('[data-shortcut-name]').last.fill('Official site')
  p.locator('[data-shortcut-target]').last.fill('https://example.org/')
  click('#saveShortcuts');p.wait_for_function('()=>launcherRows().some(r=>r.name==="Official site")')
  click('.wordmark');click('.quickDock [data-launch-entry]');assert len(launch)==1
  print('PASS external link declaration, WLMM image, optional card colours, configured Home shortcut dispatch (launch intercepted)')
  stop();start();p.wait_for_selector('.miniDash')
  assert p.evaluate('page==="overview"&&state.uiSettings.noCardColours&&!document.body.classList.contains("typeColours")')
  assert p.locator('.quickDock [data-launch-entry]').count()==1
  assert getFiles(lib)==before and not errors and not external and len(feeds)==4
  print('PASS full restart, no automatic update requests, unchanged synthetic game files, zero JS errors')
 finally:
  if srv.poll() is None:stop()
  br.close()
