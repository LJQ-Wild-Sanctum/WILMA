package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Optional: validates the real cross-built deliverable, not just its source icon.
func TestBuiltWindowsReleaseResources(t *testing.T) {
	p := os.Getenv("WL_QA_WINDOWS_EXE")
	if p == "" {
		t.Skip("built EXE not supplied")
	}
	f, e := pe.Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	hdr, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || hdr.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
		t.Fatal("not a Windows x64 GUI executable")
	}
	var r exeResources
	address := hdr.DataDirectory[2].VirtualAddress
	for _, s := range f.Sections {
		if address >= s.VirtualAddress && address < s.VirtualAddress+s.Size {
			b, e := s.Data()
			if e != nil {
				t.Fatal(e)
			}
			r = exeResources{f, b, address - s.VirtualAddress}
			break
		}
	}
	if r.Data == nil {
		t.Fatal("missing resources")
	}
	group, e := r.child(0, 14)
	if e != nil {
		t.Fatal(e)
	}
	named, e := r.child(group, 1)
	if e != nil {
		t.Fatal("window icon #1 is absent", e)
	}
	g, e := r.leaf(named)
	if e != nil || len(g) < 6 {
		t.Fatal("bad icon group", e)
	}
	if n := binary.LittleEndian.Uint16(g[4:]); n != 7 {
		t.Fatal("missing icon sizes", n)
	}
	iconType, e := r.child(0, 3)
	if e != nil {
		t.Fatal(e)
	}
	ico, e := os.ReadFile("assets/wilma.ico")
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 7; i++ {
		entry := g[6+14*i:]
		ref, e := r.child(iconType, uint32(binary.LittleEndian.Uint16(entry[12:])))
		if e != nil {
			t.Fatal(e)
		}
		actual, e := r.leaf(ref)
		if e != nil {
			t.Fatal(e)
		}
		var expected []byte
		for j := 0; j < 7; j++ {
			candidate := ico[6+16*j:]
			if candidate[0] == entry[0] && candidate[1] == entry[1] {
				expected = candidate
				break
			}
		}
		if expected == nil {
			t.Fatal("unexpected embedded icon size", entry[0], entry[1])
		}
		n, off := binary.LittleEndian.Uint32(expected[8:]), binary.LittleEndian.Uint32(expected[12:])
		if !bytes.Equal(actual, ico[off:off+n]) {
			t.Fatal("embedded face icon differs", entry[0], entry[1])
		}
	}
	manifestRef, e := r.child(0, 24)
	if e != nil {
		t.Fatal(e)
	}
	manifest, e := r.leaf(manifestRef)
	if e != nil || !strings.Contains(string(manifest), `version="`+strings.SplitN(wilmaVersion, "-", 2)[0]+`.0"`) {
		t.Fatal("wrong manifest version", e)
	}
	verRef, e := r.child(0, 16)
	if e != nil {
		t.Fatal("missing Windows version info", e)
	}
	version, e := r.leaf(verRef)
	if e != nil {
		t.Fatal(e)
	}
	pos := bytes.Index(version, []byte{0xbd, 0x04, 0xef, 0xfe})
	if pos < 0 || len(version) < pos+24 {
		t.Fatal("no fixed version")
	}
	v := version[pos:]
	parts := strings.Split(strings.SplitN(wilmaVersion, "-", 2)[0], ".")
	if len(parts) != 3 {
		t.Fatal("invalid runtime version")
	}
	numbers := make([]uint32, 3)
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			t.Fatal(err)
		}
		numbers[i] = uint32(n)
	}
	ms, ls := numbers[0]<<16|numbers[1], numbers[2]<<16
	if binary.LittleEndian.Uint32(v[8:]) != ms || binary.LittleEndian.Uint32(v[12:]) != ls || binary.LittleEndian.Uint32(v[16:]) != ms || binary.LittleEndian.Uint32(v[20:]) != ls {
		t.Fatal("wrong FileVersion/ProductVersion")
	}
	win, e := os.ReadFile("window_windows.go")
	if e != nil || !bytes.Contains(win, []byte("IconId: 1")) {
		t.Fatal("native window requests the wrong icon")
	}
}
