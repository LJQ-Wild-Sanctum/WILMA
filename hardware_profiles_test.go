package main

import (
	"strings"
	"testing"
)

func pcSetting(r PCReport, name string) string {
	for _, v := range r.Settings {
		if v.Name == name {
			return v.Value
		}
	}
	return ""
}
func testFlagshipPC() PCHardware {
	return PCHardware{Supported: true, OS: "Windows 11", CPU: "13th Gen Intel(R) Core(TM) i7-13700KF", Cores: 16, Threads: 24, RAM: 318 * gib / 10, AvailableRAM: 108 * gib / 10, ScreenWidth: 3840, ScreenHeight: 2160, GPUs: []PCGPU{{ID: "main", Name: "NVIDIA GeForce RTX 4090", Dedicated: 236 * gib / 10, MemoryKnown: true}}}
}
func TestPCFlagshipUsesActual4KDisplayAndEpic(t *testing.T) {
	h := testFlagshipPC()
	r := checkPC(h, PCCheckupOptions{Width: 1280, Height: 720, Priority: "balanced"})
	for name, want := range map[string]string{"Resolution": "3840 × 2160", "Graphics quality": "Epic", "Textures": "Epic", "GI & reflections": "Lumen", "Upscaling": "DLSS · Quality", "Frame generation": "On", "Graphics API": "DX12", "FPS limit": "120 FPS"} {
		if got := pcSetting(r, name); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	if r.CPUClass != "Strong CPU" || r.GPUClass != "Flagship graphics" {
		t.Fatal("user's real models not recognised", r.CPUClass, r.GPUClass)
	}
	for _, f := range r.Findings {
		if f.Level == "caution" {
			t.Fatal("unconditional warning on the user's capable configuration", f)
		}
		if strings.Contains(f.Text, "Try 1920") {
			t.Fatal("flagship downgraded by generic text")
		}
	}
	for _, size := range [][2]int{{1920, 1080}, {1280, 720}} {
		h.ScreenWidth, h.ScreenHeight = size[0], size[1]
		r = checkPC(h, PCCheckupOptions{})
		if pcSetting(r, "Graphics quality") != "Epic" || pcSetting(r, "Upscaling") != "None (native)" {
			t.Fatal("lower output resolution reduced quality on flagship", r)
		}
	}
}
func TestPCVRAMChangesTexturesWithoutPretendingToBeGPUSpeed(t *testing.T) {
	h := testFlagshipPC()
	h.GPUs[0] = PCGPU{ID: "main", Name: "NVIDIA GeForce RTX 3070", Dedicated: 78 * gib / 10, MemoryKnown: true}
	r := checkPC(h, PCCheckupOptions{})
	if pcSetting(r, "Textures") != "Medium" || pcSetting(r, "Graphics quality") != "High" {
		t.Fatal("8 GB rendering/texture limits conflated", r)
	}
	found := false
	for _, f := range r.Findings {
		if strings.Contains(f.Title, "8 GB VRAM") && f.Level == "caution" && strings.Contains(f.Text, "texture detail") {
			found = true
		}
	}
	if !found {
		t.Fatal("8 GB needs a clear scene/texture warning")
	}
	h.GPUs[0].Name = "NVIDIA GeForce RTX 3060"
	h.GPUs[0].Dedicated = 12 * gib
	r = checkPC(h, PCCheckupOptions{})
	if pcSetting(r, "Textures") != "High" || pcSetting(r, "Graphics quality") != "Medium" {
		t.Fatal("12 GB made a modest GPU into a flagship", r)
	}
	h.GPUs[0].Name = "NVIDIA GeForce RTX 4060 Ti"
	h.GPUs[0].Dedicated = 16 * gib
	r = checkPC(h, PCCheckupOptions{})
	if pcSetting(r, "Textures") != "Epic" || r.GPUClass == "Flagship graphics" {
		t.Fatal("large VRAM capacity should help textures, not change GPU class")
	}
	h.GPUs[0].Name = "Unlisted workstation card"
	h.GPUs[0].Dedicated = 48 * gib
	r = checkPC(h, PCCheckupOptions{})
	if r.GPUClass != "Model not yet rated" || !strings.Contains(r.Profile, "Fallback") {
		t.Fatal("unrecognised large-memory GPU got a false performance rating")
	}
}
func TestPCCPUAndRAMSceneLimitsStaySeparateFromResolution(t *testing.T) {
	h := testFlagshipPC()
	h.CPU = "Intel(R) Core(TM) i7-4770 CPU @ 3.40GHz"
	h.Cores = 4
	h.Threads = 8
	r := checkPC(h, PCCheckupOptions{})
	if r.CPUClass != "Older or limited CPU" || pcSetting(r, "Resolution") != "3840 × 2160" || pcSetting(r, "Graphics quality") != "Epic" {
		t.Fatal("CPU limit incorrectly became a resolution/graphics downgrade")
	}
	found := false
	for _, f := range r.Findings {
		if strings.Contains(f.Title, "CPU may limit") && strings.Contains(f.Text, "physics") {
			found = true
		}
	}
	if !found {
		t.Fatal("old CPU lacks practical physics/scene guidance")
	}
	h.RAM = 8 * gib
	r = checkPC(h, PCCheckupOptions{})
	found = false
	for _, f := range r.Findings {
		if strings.Contains(f.Title, "Less than 16 GB system RAM") {
			found = true
		}
	}
	if !found {
		t.Fatal("system RAM pressure ignored")
	}
	for name, want := range map[string]string{"AMD Ryzen 7 7800X3D 8-Core Processor": "Strong CPU", "AMD Ryzen 5 5600X 6-Core Processor": "Capable CPU", "Intel(R) Core(TM) Ultra 9 285K": "Strong CPU", "AMD Ryzen 7 7840HS": "Capable CPU", "Intel Xeon 48 Core": "CPU model not yet rated"} {
		if got := classifyPCCPU(name).Label; got != want {
			t.Fatal(name, got, want)
		}
	}
}
func TestPCMobileAdaptersUnknownsAndMultipleGPUs(t *testing.T) {
	h := testFlagshipPC()
	h.GPUs[0].Name = "NVIDIA GeForce RTX 4090 Laptop GPU"
	h.GPUs[0].Dedicated = 16 * gib
	r := checkPC(h, PCCheckupOptions{})
	if r.GPUClass == "Flagship graphics" || !strings.Contains(r.GPUClass, "laptop") {
		t.Fatal("laptop GPU used the desktop flagship rule")
	}
	h = testFlagshipPC()
	h.GPUs = append(h.GPUs, PCGPU{ID: "unlisted", Name: "Unlisted 48 GB card", Dedicated: 48 * gib, MemoryKnown: true}, PCGPU{ID: "integrated", Name: "Intel UHD 770", Shared: 16 * gib, MemoryKnown: true})
	r = checkPC(h, PCCheckupOptions{})
	if r.GPU != "main" {
		t.Fatal("adapter choice sorted only by VRAM")
	}
	r = checkPC(h, PCCheckupOptions{GPU: "integrated"})
	if r.GPU != "integrated" || pcSetting(r, "Textures") != "Low" {
		t.Fatal("explicit shared GPU choice ignored")
	}
	h = PCHardware{}
	r = checkPC(h, PCCheckupOptions{})
	if pcSetting(r, "Graphics quality") != "Not rated" || !strings.Contains(r.Summary, "RAM: Unknown") {
		t.Fatal("unknown hardware invented specifications or capability")
	}
}
func TestPCResolutionKeepsCommonAspectRatios(t *testing.T) {
	for _, tc := range []struct{ w, h, tier, outW, outH int }{{3840, 2160, 4, 3840, 2160}, {3840, 2160, 2, 2560, 1440}, {3840, 2160, 1, 1920, 1080}, {2560, 1600, 2, 2560, 1600}, {3440, 1440, 4, 3440, 1440}, {3440, 1440, 1, 2560, 1080}, {2160, 3840, 2, 1440, 2560}, {0, 0, 4, 1920, 1080}} {
		w, h := pcTestResolution(PCHardware{ScreenWidth: tc.w, ScreenHeight: tc.h}, tc.tier)
		if w != tc.outW || h != tc.outH {
			t.Fatal(tc, w, h)
		}
	}
}
