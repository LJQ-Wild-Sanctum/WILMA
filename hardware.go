package main

import (
	"fmt"
	"math"
	"strings"
)

type PCGPU struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Dedicated   uint64 `json:"dedicated"`
	Shared      uint64 `json:"shared"`
	MemoryKnown bool   `json:"memoryKnown"`
}
type PCHardware struct {
	Supported    bool     `json:"supported"`
	OS           string   `json:"os"`
	CPU          string   `json:"cpu"`
	Cores        int      `json:"cores"`
	Threads      int      `json:"threads"`
	RAM          uint64   `json:"ram"`
	AvailableRAM uint64   `json:"availableRAM"`
	GPUs         []PCGPU  `json:"gpus"`
	ScreenWidth  int      `json:"screenWidth"`
	ScreenHeight int      `json:"screenHeight"`
	Notes        []string `json:"notes"`
}

// Retain old request fields so a stale client cannot change the automatic profile.
// Only GPU is used. Display size comes from Windows, never an old form value.
type PCCheckupOptions struct {
	GPU      string `json:"gpu"`
	Priority string `json:"priority,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}
type PCFinding struct {
	Level string `json:"level"`
	Title string `json:"title"`
	Text  string `json:"text"`
}
type PCSetting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
type PCReport struct {
	Hardware PCHardware  `json:"hardware"`
	GPU      string      `json:"gpu"`
	Headline string      `json:"headline"`
	Profile  string      `json:"profile"`
	GPUClass string      `json:"gpuClass"`
	CPUClass string      `json:"cpuClass"`
	Findings []PCFinding `json:"findings"`
	Settings []PCSetting `json:"settings"`
	Summary  string      `json:"summary"`
}

const gib = uint64(1 << 30)

func pcTestResolution(h PCHardware, tier int) (int, int) {
	w, ht := h.ScreenWidth, h.ScreenHeight
	if w < 640 || ht < 360 || w > 16384 || ht > 16384 {
		w = 1920
		ht = 1080
	}
	maxPixels, maxEdge := 2560*1080, 2560
	switch tier {
	case 0:
		maxPixels = 1280 * 800
		maxEdge = 1280
	case 2:
		maxPixels = 3440 * 1440
		maxEdge = 3840
	case 3, 4:
		maxPixels = 3840 * 2400
		maxEdge = 5120
	}
	if w*ht <= maxPixels && max(w, ht) <= maxEdge {
		return w, ht
	}
	// Prefer common display modes rather than inventing a fractional resolution.
	// Preserve portrait / ultrawide shape where a suitable standard mode fits.
	portrait := ht > w
	lw, lh := w, ht
	if portrait {
		lw, lh = ht, w
	}
	ratio := float64(lw) / float64(lh)
	modes := [][2]int{{5120, 1440}, {3840, 2400}, {3840, 2160}, {3840, 1600}, {3840, 1080}, {3440, 1440}, {2560, 1600}, {2560, 1440}, {2560, 1080}, {1920, 1200}, {1920, 1080}, {1600, 1000}, {1600, 900}, {1280, 800}, {1280, 720}}
	best := [2]int{1280, 720}
	score := -1.0
	for _, m := range modes {
		if m[0] > lw || m[1] > lh || m[0]*m[1] > maxPixels || m[0] > maxEdge {
			continue
		}
		distance := math.Abs(float64(m[0])/float64(m[1])/ratio - 1)
		s := float64(m[0] * m[1])
		if distance > .04 {
			s /= 100
		}
		if s > score {
			best = m
			score = s
		}
	}
	if portrait {
		return best[1], best[0]
	}
	return best[0], best[1]
}
func checkPC(h PCHardware, o PCCheckupOptions) PCReport {
	r := PCReport{Hardware: h, Findings: []PCFinding{}, Settings: []PCSetting{}}
	add := func(level, title, text string) { r.Findings = append(r.Findings, PCFinding{level, title, text}) }
	var gpu *PCGPU
	for i := range h.GPUs {
		if h.GPUs[i].ID == o.GPU {
			gpu = &h.GPUs[i]
			break
		}
	}
	// Prefer recognised rendering ability before capacity when choosing between
	// real adapters. An unrecognised large-memory adapter does not outrank a 4090.
	if gpu == nil {
		for i := range h.GPUs {
			g := &h.GPUs[i]
			if gpu == nil {
				gpu = g
				continue
			}
			a, b := classifyPCGPU(g.Name), classifyPCGPU(gpu.Name)
			if a.Tier > b.Tier || a.Tier == b.Tier && g.Dedicated > gpu.Dedicated {
				gpu = g
			}
		}
	}
	gc := pcGPUClass{Tier: -1, Label: "Graphics card not read"}
	if gpu != nil {
		r.GPU = gpu.ID
		gc = classifyPCGPU(gpu.Name)
	}
	cpu := classifyPCCPU(h.CPU)
	r.GPUClass = gc.Label
	r.CPUClass = cpu.Label
	caution := false
	unknown := !h.Supported || gpu == nil || !gc.Known
	if !h.Supported {
		add("unknown", "Open this checkup on Windows", "The Windows app reads the parts in your PC. This window cannot inspect another computer.")
	}
	if gpu == nil {
		add("unknown", "Graphics card could not be read", "Check the GPU in Windows Task Manager. WILMA needs its model and dedicated VRAM to choose a useful starting profile.")
	} else {
		if gc.Known {
			description := map[int]string{0: "Use a simple scene and lighter graphics. Large scenes with advanced lighting may struggle.", 1: "A sensible starting point is 1080p with moderate effects. Texture capacity is assessed separately below.", 2: "A good starting point is up to 1440p with High graphics. Texture-heavy custom content still needs enough VRAM.", 3: "Start with High graphics, including 4K when your display supports it. Scene complexity still affects performance.", 4: "Your graphics card is suited to high visual quality. Start at your display’s resolution up to 4K with Epic graphics, then tune for the scene."}[gc.Tier]
			add("info", gc.Label, description)
		} else {
			add("unknown", "GPU model needs a closer look", "This model is not in WILMA’s starting-profile list yet. Its memory can still be checked, but the graphics settings below use a modest fallback.")
		}
		if !gpu.MemoryKnown {
			unknown = true
			add("unknown", "Dedicated VRAM could not be read", "Check dedicated GPU memory in Task Manager. Shared system memory is not extra dedicated VRAM.")
		} else {
			v := float64(gpu.Dedicated) / float64(gib)
			switch {
			case v < 2 && gpu.Shared > 0:
				caution = true
				add("caution", "Shared graphics memory", "This GPU relies on system RAM. It does not have a separate large VRAM budget, so detailed custom scenes can be difficult to run.")
			case v < 7:
				caution = true
				add("caution", "Less than 8 GB VRAM: very little texture room", "Keep scenes light and use Low textures. Adding detailed characters and props can exhaust the texture budget quickly and make textures blurry.")
			case v < 11:
				caution = true
				add("caution", fmt.Sprintf("%.0f GB VRAM: tight for custom scenes", v), "Small, light scenes may work well. More characters, props and large textures can fill the texture budget, and the game may reduce texture detail. Start with Medium textures.")
			case v < 15:
				add("info", fmt.Sprintf("%.0f GB VRAM: room for moderate scenes", v), "Use High textures to start. Multiple detailed characters and high-resolution imports can still fill the texture budget.")
			case v < 23:
				add("info", fmt.Sprintf("%.0f GB VRAM: more texture headroom", v), "Epic textures are a reasonable start. Large custom scenes can still reach the texture budget; reduce oversized textures or scene content if detail becomes blurry.")
			default:
				add("info", fmt.Sprintf("%.0f GB VRAM: strong texture headroom", v), "Epic textures and detailed custom content are a reasonable start. This is room for assets, not unlimited scene size; very large scenes can still fill it.")
			}
		}
		if len(h.GPUs) > 1 {
			add("info", "Check which GPU Wild Life uses", "WILMA selected the strongest recognised adapter it found. If the game uses another card, choose it in Your PC below.")
		}
		if gc.Mobile {
			add("info", "Laptop power and cooling matter", "A laptop GPU uses a different profile from a desktop card with the same number. Its power limit and cooling can also change performance.")
		}
	}
	switch cpu.Tier {
	case 3:
		add("info", "Strong CPU for characters and physics", "Your CPU is a good starting point for active scenes. Many characters, physics and Lua scripts can still slow the simulation. Lowering resolution does not fix a CPU bottleneck.")
	case 2:
		add("info", "CPU: keep an eye on busy scenes", "This CPU is a reasonable starting point. More characters, physics and Lua scripts add CPU work; reduce those first if busy scenes run much worse than simple ones.")
	case 1:
		caution = true
		add("caution", "CPU may limit character-heavy scenes", "This older or lower-end CPU has less room for lots of characters, physics and scripts. Keep those lighter. Lower graphics resolution alone may not improve a CPU-limited scene.")
	default:
		unknown = true
		add("unknown", "CPU model not yet rated", "The detected CPU is not in the starting-profile rules yet. Core count alone cannot rate its game performance. Physics, characters and Lua scripts are the main things to test.")
	}
	switch {
	case h.RAM == 0:
		unknown = true
		add("unknown", "System RAM could not be read", "Check installed RAM in Task Manager. System RAM is separate from dedicated GPU memory.")
	case h.RAM < 15*gib:
		caution = true
		add("caution", "Less than 16 GB system RAM", "Keep scenes small and close other large apps. Large imports can use system RAM as well as VRAM.")
	case h.RAM < 30*gib:
		add("info", "16 GB system RAM: moderate scene sizes", "Keep an eye on memory as scenes grow. Extra characters, imports and background apps share this system RAM.")
	default:
		add("info", "32 GB+ system RAM: useful room for scenes", "There is useful room for larger scenes and imports. Dedicated VRAM remains a separate limit for texture quality.")
	}
	if h.RAM > 0 && h.AvailableRAM < h.RAM/5 {
		add("caution", "Most system RAM is already in use", "Close large background apps before loading a big scene. Available RAM is a snapshot of this moment.")
	}
	add("info", "Shadow-casting lights are a key FPS cost", "Many lights with shadows, Lumen, reflections and fur add rendering work. Disable shadows on lights that do not need them. A faster GPU helps rendering; the CPU handles much of the physics and scripts.")
	r.Headline = "Your PC: a practical starting profile"
	if gc.Tier == 4 && !caution {
		r.Headline = "Your PC is well suited to high visual quality"
	}
	if caution {
		r.Headline = "Usable settings, with these scene limits in mind"
	}
	if unknown {
		r.Headline = "Some hardware needs a closer look"
	}
	w, ht := pcTestResolution(h, gc.Tier)
	quality := "Medium"
	gi := "Screen Space"
	shadows := "Medium"
	effects := "Medium"
	fur := "Off"
	api := "DX12"
	switch gc.Tier {
	case 0:
		quality = "Low"
		gi = "None"
		shadows = "Low"
		effects = "Low"
	case 2:
		quality = "High"
		shadows = "High"
		effects = "High"
		fur = "Always"
	case 3:
		quality = "High"
		gi = "Lumen"
		shadows = "High"
		effects = "High"
		fur = "Always"
	case 4:
		quality = "Epic"
		gi = "Lumen"
		shadows = "Epic"
		effects = "Epic"
		fur = "Always"
	}
	if gc.Legacy {
		api = "DX11"
	}
	if !gc.Known {
		api = "Keep current"
	}
	textures := "Medium"
	if gpu != nil && gpu.MemoryKnown {
		switch v := float64(gpu.Dedicated) / float64(gib); {
		case v < 7:
			textures = "Low"
		case v < 11:
			textures = "Medium"
		case v < 15:
			textures = "High"
		default:
			textures = "Epic"
		}
	}
	upscaling := "TSR"
	if gc.RTX {
		upscaling = "DLSS · Quality"
	} else if gc.Known && !gc.Legacy {
		upscaling = "FSR · Quality"
	}
	if gc.Known && w <= 1920 && ht <= 1080 && gc.Tier >= 2 {
		upscaling = "None (native)"
	}
	fg, cap := "Off", "60 FPS"
	if gc.FrameGeneration && gc.Tier >= 3 && cpu.Tier >= 2 {
		fg = "On"
		cap = "120 FPS"
	}
	if gpu == nil || !h.Supported {
		quality = "Not rated"
		textures = "Not rated"
		gi = "Not rated"
		shadows = "Not rated"
		effects = "Not rated"
		fur = "Not rated"
		api = "Not rated"
		upscaling = "Not rated"
		fg = "Not rated"
		cap = "Not rated"
	}
	profile := quality + " graphics"
	if quality == "Epic" {
		profile = "Maximum visuals (Epic)"
	}
	if !gc.Known {
		profile = "Fallback profile: GPU model not rated"
	}
	r.Profile = fmt.Sprintf("%d × %d · %s", w, ht, profile)
	set := func(name, value string) { r.Settings = append(r.Settings, PCSetting{name, value}) }
	set("Resolution", fmt.Sprintf("%d × %d", w, ht))
	set("Graphics quality", quality)
	set("Textures", textures)
	set("GI & reflections", gi)
	set("Upscaling", upscaling)
	set("Frame generation", fg)
	set("Graphics API", api)
	set("Shadows", shadows)
	set("Character fur", fur)
	set("Extra effects", effects)
	set("FPS limit", cap)
	r.Summary = pcSupportSummary(r)
	return r
}
func pcSupportSummary(r PCReport) string {
	h := r.Hardware
	value := func(s string) string {
		if s == "" {
			return "Not read"
		}
		return s
	}
	memory := func(n uint64, known bool) string {
		if !known {
			return "Unknown"
		}
		return fmt.Sprintf("%.1f GiB", float64(n)/float64(gib))
	}
	cores, threads := "Not read", "Not read"
	if h.Cores > 0 {
		cores = fmt.Sprint(h.Cores)
	}
	if h.Threads > 0 {
		threads = fmt.Sprint(h.Threads)
	}
	s := fmt.Sprintf("WILMA PC checkup (community starting settings)\nWindows: %s\nCPU: %s [%s]\nCores / threads: %s / %s\nRAM: %s total, %s available\nSuggested profile: %s\n", value(h.OS), value(h.CPU), r.CPUClass, cores, threads, memory(h.RAM, h.RAM > 0), memory(h.AvailableRAM, h.RAM > 0), r.Profile)
	for _, g := range h.GPUs {
		selected := ""
		if g.ID == r.GPU {
			selected = " [selected for advice]"
		}
		s += fmt.Sprintf("GPU: %s%s; dedicated %s; shared limit %s\n", g.Name, selected, memory(g.Dedicated, g.MemoryKnown), memory(g.Shared, g.MemoryKnown))
	}
	for _, v := range r.Settings {
		s += v.Name + ": " + v.Value + "\n"
	}
	s += "Game build: [add yours]\nTest scene / character count: [add yours]\nObserved FPS / problem: [add yours]\nFPS limit is a cap, not a benchmark prediction. No game settings were changed."
	return strings.TrimSpace(s)
}
