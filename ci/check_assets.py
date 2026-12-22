"""Validate repository PNGs and Windows resources with the standard library."""
from pathlib import Path
import re
import struct
import zlib

ROOT = Path(__file__).resolve().parents[1]

def check_png(data):
    if data[:8] != b'\x89PNG\r\n\x1a\n':
        raise ValueError('bad PNG header')
    pos = 8
    image = bytearray()
    header = None
    while pos < len(data):
        if len(data) - pos < 12:
            raise ValueError('incomplete chunk header')
        length, kind = struct.unpack_from('>I4s', data, pos)
        end = pos + 8 + length
        if end + 4 > len(data):
            raise ValueError('truncated chunk')
        payload = data[pos+8:end]
        if zlib.crc32(data[pos+4:end]) != struct.unpack_from('>I', data, end)[0]:
            raise ValueError('bad chunk CRC')
        pos = end + 4
        if kind == b'IHDR':
            if header is not None or len(payload) != 13:
                raise ValueError('invalid IHDR')
            header = struct.unpack('>IIBBBBB', payload)
        elif header is None:
            raise ValueError('missing initial IHDR')
        elif kind == b'IDAT':
            image.extend(payload)
        elif kind == b'IEND':
            if length or pos != len(data):
                raise ValueError('invalid image end')
            break
    else:
        raise ValueError('missing IEND')
    w, h, depth, colour, method, filtering, interlace = header
    channels = {0:1, 2:3, 3:1, 4:2, 6:4}.get(colour)
    if not channels or not w or not h or method or filtering or interlace or depth not in (1, 2, 4, 8, 16):
        raise ValueError('expected a non-interlaced repository PNG')
    row = 1 + (w * channels * depth + 7) // 8
    size = row*h
    if size > 100 * 1024**2:
        raise ValueError('asset is too large for this check')
    dec = zlib.decompressobj()
    raw = dec.decompress(image, size+1)
    if not dec.eof or dec.unused_data or len(raw) != size or any(v>4 for v in raw[::row]):
        raise ValueError('incomplete or invalid image data')

def run():
    pngs = sorted(p for folder in ('web','assets') for p in (ROOT/folder).rglob('*.png'))
    if not (ROOT/'web/sanctum-sigil.png').is_file():
        raise SystemExit('Missing footer sigil')
    for p in pngs:
        try:
            check_png(p.read_bytes())
        except (ValueError,zlib.error) as error:
            raise SystemExit(f'{p.relative_to(ROOT)}: {error}') from error
    version = re.search(r'const wilmaVersion = "([0-9.]+)"', (ROOT/'sanctum_download.go').read_text())[1]
    a,b,c = map(int,version.split('.'))
    ms,ls = a<<16|b,c<<16
    fixed = struct.pack('<6I',0xFEEF04BD,65536,ms,ls,ms,ls)
    for arch in ['amd64','386']:
        data = (ROOT / f'rsrc_windows_{arch}.syso').read_bytes()
        if (fixed not in data or f'version="{version}.0"'.encode() not in data
                or (version+'.0\0').encode('utf-16le') not in data or (version+'\0').encode('utf-16le') not in data):
            raise SystemExit('Stale resource metadata for '+arch)
    print(f'PASS: {len(pngs)} PNGs and both Windows resource versions ({version})')

if __name__ == '__main__':
    run()
