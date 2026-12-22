# WILMA hardware guidance policy, 1.0.1

These are community starting profiles for the current UE5 Wild Life sandbox, not official requirements or measured FPS benchmarks. The in-game setting names were checked against the supplied game screenshots. Epic is the highest preset shown in those screenshots.

The owner’s real screenshot reports a desktop GeForce RTX 4090 with 23.6 GiB dedicated memory, i7-13700KF, 31.8 GiB physical RAM and a 3840x2160 display. His scene tests report about 60 FPS at maximum native settings and higher displayed FPS with DLSS. This configuration is the flagship regression case, not a promise for every scene on every 4090.

## Independent limits

- GPU model selects a broad rendering profile. Desktop and laptop variants are listed separately. Unlisted models remain explicitly unrated. A workstation card with 48 GB does not become a flagship gaming card because of its memory size.
- Dedicated VRAM selects texture quality and scene-capacity guidance. Shared system memory is displayed separately and never added to dedicated VRAM. Card counts in information headings round the reported capacity; the hardware panel retains the measured GiB value.
- CPU family/generation supplies broad scene-complexity guidance. Modern desktop Core i5/i7/i9 from generations 12–14, desktop Core Ultra and recent Ryzen / X3D processors receive suitable guidance; older chips and mobile variants are treated differently. Logical-thread count alone never produces a strong rating. Unfamiliar workstation names remain unrated.
- System RAM supplies separate loading / scene-size guidance, with an additional note for current low availability. A CPU or system-RAM limit does not automatically lower the recommended GPU resolution or texture quality.

## Starting graphics

| Recognised rendering class | Upper starting resolution | Graphics | GI / reflections |
| --- | --- | --- | --- |
| Flagship desktop, e.g. RTX 4090 / 5090 | Native up to about 4K | Epic | Lumen |
| High end, e.g. RTX 4080 / 5080, RX 7900 XTX | Native up to about 4K | High | Lumen |
| Strong 1440p class | Native up to 1440p / similar ultrawide load | High | Screen Space |
| Mainstream class | Native up to 1080p / 1200p | Medium | Screen Space |
| Entry class | Up to 720p / 800p | Low | None |
| Model not recognised | Clearly labelled modest fallback | Medium | Screen Space |

Resolution uses the Windows-reported primary display, with common aspect-matched modes when downscaling is appropriate. The removed resolution / priority form does not affect the automatic profile. A real 720p screen on a flagship still gets Epic graphics, while stale form values cannot turn a detected 4K display into 720p.

Texture starting values use roughly 8 / 12 / 16 GB classes with tolerance for Windows-reported reserved memory: below the 8 GB class gets Low, 8–11 GB gets Medium, 12 GB gets High, and 16 GB or more gets Epic. The 8 GB class is clearly warned about texture pressure from custom characters / props and possible detail reduction. These are starting rules, not fixed character-count limits.

DLSS Quality is suggested only for recognised RTX models; non-RTX modern models use FSR Quality, with native rendering on capable cards at lower output resolutions. Frame generation starts On only for known high-end RTX 40/50-series cards paired with a recognised capable CPU. That profile uses a 120 FPS cap. Other profiles use Off and a 60 FPS cap. A cap is not a predicted frame rate. Options remain subject to the installed game build. WILMA does not write settings or claim that frame generation speeds up physics.

Shadow-casting lights, Lumen/reflections and fur add rendering cost. Characters, physics and Lua scripts can add CPU work. Either the GPU or CPU can limit FPS. A texture streaming budget can fill before total physical VRAM is fully consumed, and missing dependencies or other issues can also affect appearance.

## Primary references reviewed 21 October 2026

- NVIDIA desktop specifications / comparison: https://www.nvidia.com/en-us/geforce/graphics-cards/compare/
- NVIDIA RTX 4090: https://www.nvidia.com/en-us/geforce/graphics-cards/40-series/rtx-4090/
- NVIDIA RTX 50-series: https://www.nvidia.com/en-us/geforce/graphics-cards/50-series/
- NVIDIA laptop comparison: https://www.nvidia.com/en-us/geforce/laptops/compare/
- AMD RX 7900 XTX: https://www.amd.com/en/products/graphics/desktops/radeon/7000-series/amd-radeon-rx-7900xtx.html
- AMD RX 9060 XT: https://www.amd.com/en/products/graphics/desktops/radeon/9000-series/amd-radeon-rx-9060xt.html
- Intel i7-13700KF specification: https://www.intel.com/content/www/us/en/products/sku/230489/intel-core-i713700kf-processor-30m-cache-up-to-5-40-ghz/specifications.html
- Epic texture streaming: https://dev.epicgames.com/documentation/en-us/unreal-engine/texture-streaming-overview-for-unreal-engine
- Epic CPU / GPU performance limits: https://dev.epicgames.com/documentation/en-us/unreal-engine/introduction-to-performance-profiling-and-configuration-in-unreal-engine
- Epic shadow cost: https://dev.epicgames.com/documentation/unreal-engine/virtual-shadow-maps-in-unreal-engine

Vendor model specifications ground model identification; the WILMA classes and settings are project heuristics. The developer’s old UE4 Steam demo requirements are not used.
