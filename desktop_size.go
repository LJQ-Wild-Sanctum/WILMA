package main

// The wrapper centres the outer window with unsigned pixel arithmetic.
// Bound both axes before creating it, including on 1366x768 displays.
func desktopSize(w, h, dpi uint) (uint, uint, uint, uint) {
	if w == 0 || h == 0 {
		return 854, 600, 800, 540
	}
	dpi = min(384, max(96, dpi))
	width := min(1440*dpi/96, w-w/20)
	height := min(940*dpi/96, h-h/8)
	return width, height, min(width, 854), min(height, 600)
}
