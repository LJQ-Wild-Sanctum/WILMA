package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func nativeImageFingerprint(path string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".png" && ext != ".apng" && ext != ".jpg" && ext != ".jpeg" && ext != ".gif" {
		return "", false
	}
	if (ext == ".jpg" || ext == ".jpeg") && jpegExifOrientation(path) != 1 {
		return "", false
	}
	f, e := os.Open(path)
	if e != nil {
		return "", false
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || st.Size() > 64<<20 {
		return "", false
	}
	config, _, e := image.DecodeConfig(io.LimitReader(f, 1<<20))
	if e != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 40_000_000 {
		return "", false
	}
	if _, e = f.Seek(0, 0); e != nil {
		return "", false
	}
	im, _, e := image.Decode(io.LimitReader(f, 64<<20))
	if e != nil {
		return "", false
	}
	return fingerprintImage(im), true
}

// Three independently sought inputs share one FFmpeg process. The six original
// sample positions are unchanged; this avoids six process launches per video
// without sequentially decoding the whole video. Only two such batches run per
// file, and no more than the selected number of files is active at a time.
func sampleVideoFingerprints(ctx context.Context, dir, path string, d MediaDetails) ([]string, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	fractions := []float64{.08, .24, .40, .56, .72, .88}
	fingerprints := make([]string, 6)
	var poster []byte
	var warning error
	for start := 0; start < 6; start += 3 {
		args := []string{"-v", "error", "-nostdin", "-max_alloc", "67108864", "-filter_complex_threads", "1"}
		filters := []string{}
		maps := []string{}
		for j := 0; j < 3; j++ {
			args = append(args, "-threads", "1", "-protocol_whitelist", "file,pipe", "-ss", strconv.FormatFloat(d.Duration*fractions[start+j], 'f', 3, 64), "-i", path)
			filters = append(filters, fmt.Sprintf("[%d:v:0]scale=480:480:force_original_aspect_ratio=decrease,pad=480:480:(ow-iw)/2:(oh-ih)/2,setsar=1,setpts=PTS-STARTPTS[v%d]", j, j))
			maps = append(maps, fmt.Sprintf("[v%d]", j))
		}
		filters = append(filters, strings.Join(maps, "")+"hstack=inputs=3[strip]")
		args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[strip]", "-an", "-sn", "-dn", "-frames:v", "1", "-threads", "1", "-f", "image2pipe", "-vcodec", "png", "pipe:1")
		b, e := mediaCommand(ctx, dir, "ffmpeg", args...)
		if e == nil {
			var strip image.Image
			strip, e = png.Decode(bytes.NewReader(b))
			if e == nil && strip.Bounds().Dx() == 1440 && strip.Bounds().Dy() == 480 {
				w, h := 480, 480
				if d.Width >= d.Height {
					h = max(1, int(math.Round(480*float64(d.Height)/float64(d.Width))))
				} else {
					w = max(1, int(math.Round(480*float64(d.Width)/float64(d.Height))))
				}
				for j := 0; j < 3; j++ {
					im := image.NewRGBA(image.Rect(0, 0, w, h))
					draw.Draw(im, im.Bounds(), strip, image.Pt(j*480+(480-w)/2, (480-h)/2), draw.Src)
					fingerprints[start+j] = fingerprintImage(im)
					if len(poster) == 0 {
						var out bytes.Buffer
						if png.Encode(&out, im) == nil {
							poster = out.Bytes()
						}
					}
				}
				continue
			}
		}
		// Unsupported/malformed inputs get the previous bounded single-frame
		// route. A partially failed batch does not erase usable samples.
		for j := 0; j < 3; j++ {
			if ctx.Err() != nil {
				return fingerprints, poster, ctx.Err()
			}
			frame, er := sampleMedia(ctx, dir, path, d.Duration*fractions[start+j])
			if er != nil {
				warning = er
				continue
			}
			im, er := png.Decode(bytes.NewReader(frame))
			if er != nil {
				warning = er
				continue
			}
			fingerprints[start+j] = fingerprintImage(im)
			if len(poster) == 0 {
				poster = frame
			}
		}
	}
	valid := 0
	for _, v := range fingerprints {
		if v != "" {
			valid++
		}
	}
	if valid < 3 && warning == nil {
		warning = errors.New("Too few informative frames; flat or unreadable frames cannot establish a visual match")
	}
	return fingerprints, poster, warning
}
