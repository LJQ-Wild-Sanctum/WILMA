package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"io"
	"sort"
)

type resourceNode struct{ ID, Ref uint32 }
type exeResources struct {
	File *pe.File
	Data []byte
	Root uint32
}

func (r exeResources) directory(ref uint32) ([]resourceNode, error) {
	offset := uint64(r.Root) + uint64(ref&0x7fffffff)
	if offset+16 > uint64(len(r.Data)) {
		return nil, errors.New("Invalid EXE resource directory")
	}
	b := r.Data[offset:]
	count := int(binary.LittleEndian.Uint16(b[12:])) + int(binary.LittleEndian.Uint16(b[14:]))
	if count > 4096 || 16+count*8 > len(b) {
		return nil, errors.New("Invalid EXE resource entries")
	}
	out := make([]resourceNode, 0, count)
	for i := 0; i < count; i++ {
		entry := b[16+i*8:]
		out = append(out, resourceNode{binary.LittleEndian.Uint32(entry), binary.LittleEndian.Uint32(entry[4:])})
	}
	return out, nil
}
func (r exeResources) child(ref, id uint32) (uint32, error) {
	nodes, e := r.directory(ref)
	if e != nil {
		return 0, e
	}
	for _, n := range nodes {
		if n.ID == id {
			return n.Ref, nil
		}
	}
	return 0, errors.New("This EXE has no readable embedded icon. Upload an image instead")
}
func (r exeResources) leaf(ref uint32) ([]byte, error) {
	for depth := 0; ref&0x80000000 != 0; depth++ {
		if depth >= 3 {
			return nil, errors.New("Invalid nested icon resource")
		}
		nodes, e := r.directory(ref)
		if e != nil || len(nodes) == 0 {
			return nil, errors.New("Empty icon resource")
		}
		ref = nodes[0].Ref
	}
	offset := uint64(r.Root) + uint64(ref)
	if offset+16 > uint64(len(r.Data)) {
		return nil, errors.New("Invalid icon resource data")
	}
	b := r.Data[offset:]
	address, size := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:])
	if size == 0 || size > 5<<20 {
		return nil, errors.New("Invalid embedded icon size")
	}
	for _, section := range r.File.Sections {
		if uint64(address) >= uint64(section.VirtualAddress) && uint64(address)+uint64(size) <= uint64(section.VirtualAddress)+uint64(section.Size) {
			out := make([]byte, size)
			_, e := section.ReadAt(out, int64(address-section.VirtualAddress))
			return out, e
		}
	}
	return nil, errors.New("Icon resource points outside the EXE")
}
func extractExeIcon(path string) ([]byte, error) {
	if e := validCompanionPath(path); e != nil || path == "" {
		return nil, errors.New("Choose the installed Windows EXE")
	}
	f, e := pe.Open(path)
	if e != nil {
		return nil, errors.New("This EXE has no readable embedded icon. Upload an image instead")
	}
	defer f.Close()
	var address uint32
	switch header := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		address = header.DataDirectory[2].VirtualAddress
	case *pe.OptionalHeader32:
		address = header.DataDirectory[2].VirtualAddress
	}
	if address == 0 {
		return nil, errors.New("The selected EXE has no embedded icon. Upload an image instead")
	}
	var resources exeResources
	for _, section := range f.Sections {
		if address >= section.VirtualAddress && uint64(address) < uint64(section.VirtualAddress)+uint64(section.Size) {
			if section.Size > 32<<20 {
				return nil, errors.New("The EXE resources are too large to read. Upload an image instead")
			}
			data, er := section.Data()
			if er != nil {
				return nil, er
			}
			resources = exeResources{f, data, address - section.VirtualAddress}
			break
		}
	}
	if resources.Data == nil {
		return nil, errors.New("EXE icon resources were not found")
	}
	groupRef, e := resources.child(0, 14)
	if e != nil {
		return nil, e
	}
	group, e := resources.leaf(groupRef)
	if e != nil {
		return nil, e
	}
	if len(group) < 6 || binary.LittleEndian.Uint16(group[2:]) != 1 {
		return nil, errors.New("Invalid EXE icon group")
	}
	count := int(binary.LittleEndian.Uint16(group[4:]))
	if count < 1 || count > 256 || len(group) < 6+count*14 {
		return nil, errors.New("Invalid EXE icon entries")
	}
	type candidate struct {
		ID    uint32
		Score int
	}
	entries := []candidate{}
	for i := 0; i < count; i++ {
		b := group[6+i*14:]
		w, h := int(b[0]), int(b[1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		entries = append(entries, candidate{uint32(binary.LittleEndian.Uint16(b[12:])), w*h*100 + int(binary.LittleEndian.Uint16(b[6:]))})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Score > entries[j].Score })
	icons, e := resources.child(0, 3)
	if e != nil {
		return nil, e
	}
	for _, entry := range entries {
		ref, e := resources.child(icons, entry.ID)
		if e != nil {
			continue
		}
		b, e := resources.leaf(ref)
		if e != nil {
			continue
		}
		if bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
			if data, e := iconPNG(b); e == nil {
				return data, nil
			}
		}
		if img, e := decodeIconDIB(b); e == nil {
			return encodeIcon(img)
		}
	}
	return nil, errors.New("This EXE's icon format is unavailable. Upload an image instead")
}

// Windows icon DIBs contain an XOR bitmap followed by a one-bit AND mask.
// The encoded height includes both. Older icons with all-zero alpha use the mask.
func decodeIconDIB(b []byte) (image.Image, error) {
	invalid := errors.New("Unsupported or damaged icon bitmap")
	if len(b) < 40 {
		return nil, invalid
	}
	u16 := func(i int) uint16 { return binary.LittleEndian.Uint16(b[i:]) }
	u32 := func(i int) uint32 { return binary.LittleEndian.Uint32(b[i:]) }
	header := int(u32(0))
	if header < 40 || header > len(b) {
		return nil, invalid
	}
	w, rawHeight := int(int32(u32(4))), int(int32(u32(8)))
	topDown := rawHeight < 0
	if topDown {
		rawHeight = -rawHeight
	}
	h := rawHeight / 2
	bits := int(u16(14))
	if w < 1 || w > 1024 || h < 1 || h > 1024 || rawHeight%2 != 0 || u16(12) != 1 || u32(16) != 0 {
		return nil, invalid
	}
	if bits != 1 && bits != 4 && bits != 8 && bits != 24 && bits != 32 {
		return nil, invalid
	}
	colors := 0
	if bits <= 8 {
		colors = int(u32(32))
		if colors == 0 {
			colors = 1 << bits
		}
		if colors > 1<<bits {
			return nil, invalid
		}
	}
	offset := header + colors*4
	stride := ((w*bits + 31) / 32) * 4
	maskOffset, maskStride := offset+stride*h, ((w+31)/32)*4
	if offset < 0 || maskOffset > len(b) {
		return nil, io.ErrUnexpectedEOF
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for y := 0; y < h; y++ {
		row := h - 1 - y
		if topDown {
			row = y
		}
		data := b[offset+row*stride : offset+(row+1)*stride]
		for x := 0; x < w; x++ {
			c := color.NRGBA{A: 255}
			if bits == 32 || bits == 24 {
				i := x * (bits / 8)
				c.R, c.G, c.B = data[i+2], data[i+1], data[i]
				if bits == 32 {
					c.A = data[i+3]
					if c.A > 0 {
						anyAlpha = true
					}
				}
			} else {
				index := int(data[x*bits/8])
				if bits == 1 {
					index = (index >> (7 - x%8)) & 1
				}
				if bits == 4 {
					index = (index >> (4 * (1 - x%2))) & 15
				}
				if index >= colors {
					return nil, invalid
				}
				i := header + index*4
				c.R, c.G, c.B = b[i+2], b[i+1], b[i]
			}
			img.SetNRGBA(x, y, c)
		}
	}
	if bits != 32 || !anyAlpha {
		if maskOffset+maskStride*h > len(b) {
			return nil, io.ErrUnexpectedEOF
		}
		for y := 0; y < h; y++ {
			row := h - 1 - y
			if topDown {
				row = y
			}
			for x := 0; x < w; x++ {
				c := img.NRGBAAt(x, y)
				c.A = 255
				if b[maskOffset+row*maskStride+x/8]&(1<<uint(7-x%8)) != 0 {
					c.A = 0
				}
				img.SetNRGBA(x, y, c)
			}
		}
	}
	return img, nil
}
