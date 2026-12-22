package main

import (
	"encoding/binary"
	"os"
)

// Animation comes from container headers, not filename extensions or labels.
// Payload chunks are skipped with ReadAt; neither video tools nor a full decode
// is needed when indexing GIF, WebP or animated PNG files.
func imageContainerDetails(path string, size int64) (w, h int, animation string, frames int, duration float64) {
	animation = "unknown"
	f, e := os.Open(path)
	if e != nil {
		return
	}
	defer f.Close()
	var header [32]byte
	n, _ := f.ReadAt(header[:], 0)
	if n >= 13 && (string(header[:6]) == "GIF87a" || string(header[:6]) == "GIF89a") {
		w, h = int(binary.LittleEndian.Uint16(header[6:8])), int(binary.LittleEndian.Uint16(header[8:10]))
		off := int64(13)
		if header[10]&0x80 != 0 {
			off += int64(3 * (1 << ((header[10] & 7) + 1)))
		}
		// Only need a second image descriptor to distinguish animation. Bound
		// malformed sub-block chains while jumping over compressed image bytes.
		reads := 0
		var window []byte
		windowStart := int64(-1)
		read := func(at int64, b []byte) bool {
			reads++
			if reads > 32768 || at < 0 || at+int64(len(b)) > size {
				return false
			}
			if windowStart < 0 || at < windowStart || at+int64(len(b)) > windowStart+int64(len(window)) {
				windowStart = at
				count := int(min(int64(64<<10), size-at))
				if cap(window) < count {
					window = make([]byte, count)
				} else {
					window = window[:count]
				}
				n, e := f.ReadAt(window, at)
				window = window[:n]
				if e != nil && n < len(b) {
					return false
				}
			}
			if at+int64(len(b)) > windowStart+int64(len(window)) {
				return false
			}
			copy(b, window[at-windowStart:])
			return true
		}
		for off < size && reads < 32768 {
			var tag [1]byte
			if !read(off, tag[:]) {
				return
			}
			off++
			switch tag[0] {
			case 0x3b:
				if frames > 0 {
					animation = "still"
				}
				return
			case 0x21:
				if !read(off, tag[:]) {
					return
				}
				off++ // extension label
			case 0x2c:
				var descriptor [9]byte
				if !read(off, descriptor[:]) {
					return
				}
				off += 9
				frames++
				if frames >= 2 {
					animation = "animated"
					return
				}
				if descriptor[8]&0x80 != 0 {
					off += int64(3 * (1 << ((descriptor[8] & 7) + 1)))
				}
				if !read(off, tag[:]) {
					return
				}
				off++ // LZW minimum code size
			default:
				return
			}
			for {
				if !read(off, tag[:]) {
					return
				}
				off++
				if tag[0] == 0 {
					break
				}
				off += int64(tag[0])
			}
		}
		return
	}
	if n >= 20 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WEBP" {
		limit := int64(binary.LittleEndian.Uint32(header[4:8])) + 8
		if limit > size || limit < 20 {
			return
		}
		animation = "still"
		declaredAnimation := false
		off := int64(12)
		for chunks := 0; off+8 <= limit && chunks < 16384; chunks++ {
			var chunk [8]byte
			if _, e = f.ReadAt(chunk[:], off); e != nil {
				animation = "unknown"
				return
			}
			length := int64(binary.LittleEndian.Uint32(chunk[4:]))
			start := off + 8
			end := start + length
			if end < start || end > limit {
				animation = "unknown"
				return
			}
			var b [16]byte
			count := min(int64(len(b)), length)
			if count > 0 {
				if _, e = f.ReadAt(b[:count], start); e != nil {
					animation = "unknown"
					return
				}
			}
			switch string(chunk[:4]) {
			case "VP8X":
				if length < 10 {
					animation = "unknown"
					return
				}
				w, h = 1+int(b[4])+(int(b[5])<<8)+(int(b[6])<<16), 1+int(b[7])+(int(b[8])<<8)+(int(b[9])<<16)
				declaredAnimation = b[0]&2 != 0
				if !declaredAnimation {
					frames = 1
					return
				}
				animation = "unknown"
			case "VP8 ":
				if !declaredAnimation && length >= 10 && b[3] == 0x9d && b[4] == 1 && b[5] == 0x2a {
					w, h = int(binary.LittleEndian.Uint16(b[6:8])&0x3fff), int(binary.LittleEndian.Uint16(b[8:10])&0x3fff)
					frames = 1
					return
				}
			case "VP8L":
				if !declaredAnimation && length >= 5 && b[0] == 0x2f {
					bits := binary.LittleEndian.Uint32(b[1:5])
					w, h = int(bits&0x3fff)+1, int((bits>>14)&0x3fff)+1
					frames = 1
					return
				}
			case "ANMF":
				if declaredAnimation && length >= 16 {
					frames++
					duration += float64(int(b[12])+(int(b[13])<<8)+(int(b[14])<<16)) / 1000
					if frames >= 2 {
						animation = "animated"
					}
				}
			}
			off = end + length%2
		}
		if off < limit {
			duration = 0
		}
		if declaredAnimation && frames < 2 {
			animation = "unknown"
		}
		return
	}
	if n >= 24 && string(header[:8]) == "\x89PNG\r\n\x1a\n" {
		w, h = int(binary.BigEndian.Uint32(header[16:20])), int(binary.BigEndian.Uint32(header[20:24]))
		animation, frames = "still", 1
		for off, chunks := int64(8), 0; off+12 <= size && chunks < 4096; chunks++ {
			var c [8]byte
			if _, e = f.ReadAt(c[:], off); e != nil {
				animation = "unknown"
				return
			}
			length := int64(binary.BigEndian.Uint32(c[:4]))
			if length > size-off-12 {
				animation = "unknown"
				return
			}
			switch string(c[4:]) {
			case "acTL":
				if length != 8 {
					animation = "unknown"
					return
				}
				var ctl [8]byte
				if _, e = f.ReadAt(ctl[:], off+8); e != nil {
					animation = "unknown"
					return
				}
				frames = int(binary.BigEndian.Uint32(ctl[:4]))
				if frames >= 2 {
					animation = "animated"
				} else {
					animation = "unknown"
				}
				return
			case "IDAT", "IEND":
				return
			}
			off += length + 12
		}
		return
	}
	return
}

// Still-image headers cannot contain an animation sequence in these formats.
func mayAnimate(ext string) bool {
	return ext == ".gif" || ext == ".webp" || ext == ".png" || ext == ".apng"
}
