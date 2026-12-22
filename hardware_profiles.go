package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Broad community starting profiles, not benchmark scores. Capacity is assessed
// separately from rendering class; an unfamiliar 24 GB card is never a 4090.
// Desktop and laptop names use distinct lists. See HARDWARE_GUIDANCE.md.
type pcGPUClass struct {
	Tier            int
	Known           bool
	Mobile          bool
	RTX             bool
	FrameGeneration bool
	Legacy          bool
	Label           string
}

var pcNVIDIAName = regexp.MustCompile(`\b(RTX|GTX)\s*([0-9]{4})(?:\s*(TI))?(?:\s*(SUPER))?\b`)
var pcAMDName = regexp.MustCompile(`\bRX\s*([0-9]{3,4})\s*(XTX|XT|GRE|M)?\b`)
var pcArcName = regexp.MustCompile(`\bARC\s*([AB][0-9]{3})\b`)
var pcIntelCPU = regexp.MustCompile(`\bI([3579])[- ]*([0-9]{4,5})([A-Z]*)\b`)
var pcRyzenCPU = regexp.MustCompile(`\bRYZEN\s+([3579])\s+(?:PRO\s+)?([0-9]{4})([A-Z0-9]*)\b`)
var pcUltraCPU = regexp.MustCompile(`\bCORE\s+ULTRA\s+([579])\s+([0-9]{3})([A-Z]*)\b`)

var pcDesktopNVIDIA = map[string]int{
	"RTX 5090": 4, "RTX 4090": 4,
	"RTX 5080": 3, "RTX 5070 TI": 3, "RTX 4080 SUPER": 3, "RTX 4080": 3, "RTX 4070 TI SUPER": 3,
	"RTX 5070": 2, "RTX 5060 TI": 2, "RTX 4070 TI": 2, "RTX 4070 SUPER": 2, "RTX 4070": 2, "RTX 4060 TI": 2,
	"RTX 3090 TI": 2, "RTX 3090": 2, "RTX 3080 TI": 2, "RTX 3080": 2, "RTX 3070 TI": 2, "RTX 3070": 2, "RTX 3060 TI": 2, "RTX 2080 TI": 2,
	"RTX 5060": 1, "RTX 5050": 1, "RTX 4060": 1, "RTX 3060": 1, "RTX 3050": 1, "RTX 2080 SUPER": 1, "RTX 2080": 1, "RTX 2070 SUPER": 1, "RTX 2070": 1, "RTX 2060 SUPER": 1, "RTX 2060": 1,
	"GTX 1080 TI": 1, "GTX 1080": 1, "GTX 1070 TI": 1, "GTX 1070": 1, "GTX 1060": 1, "GTX 1660 TI": 1, "GTX 1660 SUPER": 1, "GTX 1660": 1, "GTX 1650 SUPER": 1, "GTX 1650": 1, "GTX 1050 TI": 0, "GTX 1050": 0,
}
var pcLaptopNVIDIA = map[string]int{
	"RTX 5090": 3, "RTX 5080": 3, "RTX 4090": 3, "RTX 4080": 3,
	"RTX 5070 TI": 2, "RTX 5070": 2, "RTX 5060": 1, "RTX 5050": 1, "RTX 4070": 2, "RTX 4060": 1, "RTX 4050": 1,
	"RTX 3080 TI": 2, "RTX 3080": 2, "RTX 3070 TI": 2, "RTX 3070": 2, "RTX 3060": 1, "RTX 3050 TI": 1, "RTX 3050": 0,
	"RTX 2080": 1, "RTX 2070": 1, "RTX 2060": 1, "GTX 1660 TI": 1, "GTX 1650": 0, "GTX 1050": 0,
}
var pcDesktopAMD = map[string]int{
	"9060 XT": 2, "9060": 1, "9070 XT": 3, "9070": 2, "7900 XTX": 3, "7900 XT": 3, "7900 GRE": 2, "7800 XT": 2, "7700 XT": 2, "7600 XT": 1, "7600": 1,
	"6950 XT": 2, "6900 XT": 2, "6800 XT": 2, "6800": 2, "6750 XT": 2, "6700 XT": 2, "6700": 1, "6650 XT": 1, "6600 XT": 1, "6600": 1, "6500 XT": 0, "6400": 0,
	"5700 XT": 1, "5700": 1, "5600 XT": 1, "5500 XT": 0, "590": 0, "580": 0, "570": 0, "480": 0, "470": 0,
}

func classifyPCGPU(name string) pcGPUClass {
	n := strings.ToUpper(strings.Join(strings.Fields(name), " "))
	c := pcGPUClass{Tier: -1, Label: "Model not yet rated"}
	c.Mobile = strings.Contains(n, "LAPTOP") || strings.Contains(n, "MAX-Q") || strings.Contains(n, "MOBILE")
	if m := pcNVIDIAName.FindStringSubmatch(n); m != nil {
		key := strings.TrimSpace(m[1] + " " + m[2] + " " + strings.TrimSpace(m[3]+" "+m[4]))
		key = strings.Join(strings.Fields(key), " ")
		table := pcDesktopNVIDIA
		if c.Mobile {
			table = pcLaptopNVIDIA
		}
		if tier, ok := table[key]; ok {
			c.Tier = tier
			c.Known = true
		}
		c.RTX = m[1] == "RTX"
		c.Legacy = m[1] == "GTX"
		c.FrameGeneration = c.RTX && (strings.HasPrefix(m[2], "40") || strings.HasPrefix(m[2], "50"))
	} else if m := pcAMDName.FindStringSubmatch(n); m != nil {
		key := strings.TrimSpace(m[1] + " " + m[2])
		if m[2] == "M" {
			c.Mobile = true
		}
		if !c.Mobile {
			c.Tier, c.Known = pcDesktopAMD[key]
		} else {
			switch m[1] {
			case "7900", "6850", "6800", "6700":
				c.Tier = 2
				c.Known = true
			case "7600", "7700", "6600", "6650":
				c.Tier = 1
				c.Known = true
			}
		}
		c.Legacy = len(m[1]) == 3
	} else if m := pcArcName.FindStringSubmatch(n); m != nil {
		switch m[1] {
		case "B580", "B570", "A770", "A750":
			c.Tier = 1
			c.Known = true
		case "A580", "A380", "A310":
			c.Tier = 0
			c.Known = true
		}
	}
	if !c.Known {
		c.Tier = -1
		return c
	}
	labels := []string{"Entry graphics", "Mainstream graphics", "Strong 1440p graphics", "High-end graphics", "Flagship graphics"}
	c.Label = labels[c.Tier]
	if c.Mobile {
		c.Label += " (laptop)"
	}
	return c
}

type pcCPUClass struct {
	Tier   int
	Label  string
	Mobile bool
}

func classifyPCCPU(name string) pcCPUClass {
	n := strings.ToUpper(name)
	n = strings.NewReplacer("(R)", "", "(TM)", "", "®", "", "™", "").Replace(n)
	n = strings.Join(strings.Fields(n), " ")
	c := pcCPUClass{Tier: -1, Label: "CPU model not yet rated"}
	if m := pcIntelCPU.FindStringSubmatch(n); m != nil {
		rank, _ := strconv.Atoi(m[1])
		gen, _ := strconv.Atoi(m[2][:1])
		if len(m[2]) == 5 {
			gen, _ = strconv.Atoi(m[2][:2])
		}
		c.Mobile = strings.ContainsAny(m[3], "UHY")
		switch {
		case gen >= 12 && rank >= 5:
			c.Tier = 3
		case gen >= 8 && rank >= 5 || gen >= 10:
			c.Tier = 2
		default:
			c.Tier = 1
		}
	} else if m := pcRyzenCPU.FindStringSubmatch(n); m != nil {
		rank, _ := strconv.Atoi(m[1])
		model, _ := strconv.Atoi(m[2])
		c.Mobile = strings.Contains(m[3], "H") || strings.Contains(m[3], "U")
		switch {
		case strings.Contains(m[3], "X3D") || model >= 7000 && rank >= 5:
			c.Tier = 3
		case model >= 3000 && rank >= 5:
			c.Tier = 2
		default:
			c.Tier = 1
		}
	} else if m := pcUltraCPU.FindStringSubmatch(n); m != nil {
		c.Mobile = strings.ContainsAny(m[3], "UHV")
		c.Tier = 3
	}
	if c.Mobile && c.Tier > 2 {
		c.Tier = 2
	}
	if c.Tier >= 0 {
		c.Label = map[int]string{1: "Older or limited CPU", 2: "Capable CPU", 3: "Strong CPU"}[c.Tier]
	}
	return c
}
