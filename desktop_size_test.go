package main

import "testing"

func TestPrivateDesktopSize(t *testing.T) {
	for _, s := range [][2]uint{{800, 500}, {1024, 768}, {1366, 768}, {1920, 1080}, {3840, 2160}} {
		for _, dpi := range []uint{96, 120, 144, 192} {
			w, h, mw, mh := desktopSize(s[0], s[1], dpi)
			if w > s[0] || h > s[1] || mw > w || mh > h || mw == 0 || mh == 0 {
				t.Fatal(s, w, h, mw, mh)
			}
		}
	}
}
