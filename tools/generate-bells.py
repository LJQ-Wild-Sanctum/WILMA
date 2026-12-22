"""Reproduce WILMA's three original short cowbell cues (no samples or external assets)."""
from pathlib import Path
import math, wave, struct
RATE=44100
ROOT=Path(__file__).resolve().parents[1]/'web'
def ring(t,pitch=1):
    if t<0 or t>.55:return 0
    attack=min(1,t/.0025)
    # Two inharmonic resonances and a brief bright metal strike, characteristic of a cowbell.
    partials=[(540,.65,10),(805,.45,12),(1127,.16,18),(1633,.12,24),(2279,.065,35),(3187,.035,50)]
    tone=sum(a*math.sin(2*math.pi*f*pitch*t)*math.exp(-decay*t) for f,a,decay in partials)
    click=.05*math.sin(2*math.pi*4300*t)*math.exp(-t*250)
    return (tone+click)*attack*min(1,(.55-t)/.035)
def write(name,hits,duration):
    vals=[sum(amp*ring(i/RATE-start,pitch) for start,pitch,amp in hits) for i in range(int(duration*RATE))]
    scale=.66/max(1,max(abs(v) for v in vals))
    with wave.open(str(ROOT/f'bell-{name}.wav'),'wb') as f:
        f.setnchannels(1);f.setsampwidth(2);f.setframerate(RATE)
        f.writeframes(b''.join(struct.pack('<h',round(v*scale*32767)) for v in vals))
write('notice',[(0,.91,.65)],.57)
write('success',[(0,1,.72),(.16,1.14,.85)],.74)
write('error',[(0,.69,.8),(.19,.64,.6)],.77)
