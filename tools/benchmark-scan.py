"""Compare the previous scanner with WILMA on an isolated synthetic library."""
from pathlib import Path
import tempfile,subprocess,time,json,urllib.request,http.cookiejar,struct,zlib
root=Path(tempfile.mkdtemp(prefix='wilma-scan-benchmark-'));library=root/'SandboxSaveGames'
def chunk(kind,data):return struct.pack('>I',len(data))+kind+data+struct.pack('>I',zlib.crc32(kind+data)&0xffffffff)
png=b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack('>IIBBBBB',32,32,8,2,0,0,0))+chunk(b'IDAT',zlib.compress((b'\0'+b'\x44\x66\x33'*32)*32))+chunk(b'IEND',b'')
for folder in range(120):
 d=library/'CustomAssets'/f'Package-{folder:03d}'/'Textures';d.mkdir(parents=True)
 for item in range(300):(d/f'Asset-{item:03d}{".png" if item%4==0 else ".obj"}').write_bytes(png if item%4==0 else b'o synthetic mesh\n')
for name in ['Collections','MySaves/Showroom','MySaves/NewWildLifeMap','CustomPoses']:(library/name).mkdir(parents=True)
def run(binary,profile):
 profile.mkdir(exist_ok=True);(profile/'settings.json').write_text(json.dumps({'library':str(library),'metadata':{}}))
 import os
 begin=time.perf_counter();proc=subprocess.Popen([binary],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,env={**os.environ,'WL_STUDIO_HEADLESS':'1','WL_STUDIO_DATA':str(profile)})
 try:
  url=proc.stdout.readline().strip();assert url.startswith('http://127.0.0.1:');origin=url.split('/?')[0]
  opener=urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()));opener.open(url,timeout=15).read()
  while True:
   progress=json.load(opener.open(origin+'/api/progress',timeout=15))
   if not progress['running']:break
   time.sleep(.025)
  elapsed=time.perf_counter()-begin;status=json.load(opener.open(origin+'/api/status',timeout=15));scan=status['scan'];assert scan['counts']['assets']==36000
  return {'seconds':round(elapsed,3),'indexedFiles':36000,'imageHeadersRead':scan.get('readImages'),'imageDetailsReused':scan.get('cachedImages'),'scanMs':scan.get('elapsedMs')}
 finally:proc.terminate();proc.wait(timeout=10)
result={'library':str(library),'old':run('/tmp/wl-tools/wl-headless-042',root/'old'),'wilmaFirst':run('/tmp/wl-tools/wl-headless',root/'new'),'wilmaRepeat':run('/tmp/wl-tools/wl-headless',root/'new')}
(root/'results.json').write_text(json.dumps(result,indent=2));print(json.dumps(result))
