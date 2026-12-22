package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type MediaDetails struct {
	Animation    string   `json:"animation,omitempty"`
	Frames       int      `json:"frames,omitempty"`
	Size         int64    `json:"size"`
	Modified     int64    `json:"modified"`
	Width        int      `json:"width"`
	Height       int      `json:"height"`
	Duration     float64  `json:"duration"`
	Codec        string   `json:"codec,omitempty"`
	Poster       string   `json:"poster,omitempty"`
	PreviewRead  bool     `json:"previewRead,omitempty"`
	SamplesRead  bool     `json:"samplesRead,omitempty"`
	PreviewError string   `json:"previewError,omitempty"`
	SampleError  string   `json:"sampleError,omitempty"`
	Fingerprints []string `json:"fingerprints,omitempty"`
	Error        string   `json:"error,omitempty"`
}

func mediaOrientation(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	if w == h {
		return "Square"
	}
	if w > h {
		return "Landscape"
	}
	return "Portrait"
}
func resolutionBand(w, h int) string {
	n := min(w, h)
	if n <= 0 {
		return ""
	}
	switch {
	case n >= 4320:
		return "4320px and above"
	case n >= 2160:
		return "2160-4319px"
	case n >= 1440:
		return "1440-2159px"
	case n >= 1080:
		return "1080-1439px"
	case n >= 720:
		return "720-1079px"
	default:
		return "Below 720px"
	}
}
func (s *Studio) loadMediaCache() {
	s.mediaCache = map[string]MediaDetails{}
	f, e := os.Open(filepath.Join(s.dir, "media-details-cache.json"))
	if e != nil {
		return
	}
	defer f.Close()
	// Read one entry at a time. A valid large 0.7.x cache must not be discarded
	// because its total JSON size exceeds the previous 256 MiB input guard.
	decoder := json.NewDecoder(f)
	token, e := decoder.Token()
	if e != nil || token != json.Delim('{') {
		return
	}
	loaded := map[string]MediaDetails{}
	for decoder.More() {
		key, e := decoder.Token()
		if e != nil {
			return
		}
		name, ok := key.(string)
		if !ok {
			return
		}
		var details MediaDetails
		if e = decoder.Decode(&details); e != nil {
			return
		}
		loaded[name] = details
	}
	if token, e = decoder.Token(); e != nil || token != json.Delim('}') {
		return
	}
	s.mediaCache = loaded
}
func (s *Studio) persistMediaCache() error {
	s.mediaCacheWriteMu.Lock()
	defer s.mediaCacheWriteMu.Unlock()
	s.mu.Lock()
	m := make(map[string]MediaDetails, len(s.mediaCache))
	for k, v := range s.mediaCache {
		m[k] = v
	}
	s.mu.Unlock()
	return atomicJSON(filepath.Join(s.dir, "media-details-cache.json"), m)
}
func applyMediaDetails(it *Item, d MediaDetails) {
	if d.Animation != "" {
		it.Animation, it.Frames = d.Animation, d.Frames
	}
	it.VisualReady = len(d.Fingerprints) > 0
	if d.Width > 0 && d.Height > 0 && d.Width <= 100000 && d.Height <= 100000 {
		it.Width, it.Height = d.Width, d.Height
	}
	if d.Duration >= 0 && d.Duration < 7*86400 && (videoExt(it.Ext) || d.Duration > 0 || it.Duration == 0) {
		it.Duration = d.Duration
	}
	it.Codec = d.Codec
	if validThumb(d.Poster) {
		it.GeneratedPreview = d.Poster
	}
	it.Orientation = mediaOrientation(it.Width, it.Height)
	it.Resolution = resolutionBand(it.Width, it.Height)
}
func (s *Studio) decorateMediaItem(it *Item, path string, info os.FileInfo) {
	s.mu.Lock()
	d, ok := s.mediaCache[filepath.Clean(path)]
	s.mu.Unlock()
	if ok && d.Size == info.Size() && d.Modified == info.ModTime().UnixNano() {
		applyMediaDetails(it, d)
	}
	it.Orientation = mediaOrientation(it.Width, it.Height)
	it.Resolution = resolutionBand(it.Width, it.Height)
}
func mediaTool(dir, name string) (string, error) {
	if runtime.GOOS == "windows" {
		p := filepath.Join(dir, "MediaTools", name+".exe")
		if st, e := os.Stat(p); e == nil && st.Mode().IsRegular() {
			return p, nil
		}
		return "", errors.New("Enable video tools first")
	}
	return exec.LookPath(name)
}
func mediaToolsAvailable(dir string) bool {
	_, a := mediaTool(dir, "ffmpeg")
	_, b := mediaTool(dir, "ffprobe")
	return a == nil && b == nil
}

type boundedMediaBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedMediaBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, errors.New("Media tool output exceeds limit")
	}
	return b.Buffer.Write(p)
}
func mediaCommand(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	tool, e := mediaTool(dir, name)
	if e != nil {
		return nil, e
	}
	cmd := exec.CommandContext(ctx, tool, args...)
	quietMediaCommand(cmd)
	out := &boundedMediaBuffer{limit: 4 << 20}
	errout := &boundedMediaBuffer{limit: 16 << 10}
	cmd.Stdout = out
	cmd.Stderr = errout
	e = cmd.Run()
	if e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		message := strings.TrimSpace(errout.String())
		if message == "" {
			message = e.Error()
		}
		return nil, fmt.Errorf("Could not read media: %s", message)
	}
	return out.Bytes(), nil
}
func probeMedia(ctx context.Context, dir, path string) (MediaDetails, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	b, e := mediaCommand(ctx, dir, "ffprobe", "-v", "error", "-max_alloc", "67108864", "-protocol_whitelist", "file,pipe", "-probesize", "8000000", "-analyzeduration", "5000000", "-select_streams", "v:0", "-show_entries", "stream=width,height,codec_name,duration,sample_aspect_ratio:stream_tags=rotate:stream_side_data=rotation:format=duration", "-of", "json", path)
	if e != nil {
		return MediaDetails{}, e
	}
	var data struct {
		Streams []struct {
			Width    int               `json:"width"`
			Height   int               `json:"height"`
			Duration string            `json:"duration"`
			Codec    string            `json:"codec_name"`
			SAR      string            `json:"sample_aspect_ratio"`
			Tags     map[string]string `json:"tags"`
			Side     []struct {
				Rotation float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if e = json.Unmarshal(b, &data); e != nil || len(data.Streams) == 0 {
		return MediaDetails{}, errors.New("No readable video stream")
	}
	st := data.Streams[0]
	w, h := st.Width, st.Height
	if sp := strings.Split(st.SAR, ":"); len(sp) == 2 {
		a, _ := strconv.ParseFloat(sp[0], 64)
		b, _ := strconv.ParseFloat(sp[1], 64)
		if a > 0 && b > 0 && a/b < 10 {
			w = int(math.Round(float64(w) * a / b))
		}
	}
	rotation, _ := strconv.ParseFloat(st.Tags["rotate"], 64)
	if len(st.Side) > 0 {
		rotation = st.Side[0].Rotation
	}
	r := int(math.Round(rotation))
	if ((r%360)+360)%180 == 90 {
		w, h = h, w
	}
	d, _ := strconv.ParseFloat(data.Format.Duration, 64)
	if d <= 0 {
		d, _ = strconv.ParseFloat(st.Duration, 64)
	}
	if w <= 0 || h <= 0 || w > 100000 || h > 100000 || d < 0 || d > 7*86400 || math.IsNaN(d) || math.IsInf(d, 0) {
		return MediaDetails{}, errors.New("Unsupported dimensions or duration")
	}
	return MediaDetails{Width: w, Height: h, Duration: d, Codec: st.Codec}, nil
}
func sampleMedia(ctx context.Context, dir, path string, at float64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	return mediaCommand(ctx, dir, "ffmpeg", "-v", "error", "-nostdin", "-max_alloc", "67108864", "-threads", "1", "-protocol_whitelist", "file,pipe", "-ss", strconv.FormatFloat(at, 'f', 3, 64), "-i", path, "-an", "-sn", "-dn", "-frames:v", "1", "-vf", "scale=480:480:force_original_aspect_ratio=decrease,setsar=1", "-threads", "1", "-f", "image2pipe", "-vcodec", "png", "pipe:1")
}
func fingerprintImage(im image.Image) string {
	b := im.Bounds()
	if b.Dx() < 1 || b.Dy() < 1 {
		return ""
	}
	var hash uint64
	var sr, sg, sb, total float64
	low, high := 255.0, 0.0
	for y := 0; y < 8; y++ {
		var last float64
		for x := 0; x < 9; x++ {
			c := color.NRGBAModel.Convert(im.At(b.Min.X+(2*x+1)*b.Dx()/18, b.Min.Y+(2*y+1)*b.Dy()/16)).(color.NRGBA)
			v := .299*float64(c.R) + .587*float64(c.G) + .114*float64(c.B)
			low = math.Min(low, v)
			high = math.Max(high, v)
			sr += float64(c.R)
			sg += float64(c.G)
			sb += float64(c.B)
			total++
			if x > 0 {
				hash <<= 1
				if last > v {
					hash |= 1
				}
			}
			last = v
		}
	}
	if high-low < 12 {
		return ""
	}
	return fmt.Sprintf("%016x:%02x%02x%02x", hash, int(sr/total), int(sg/total), int(sb/total))
}
func fingerprintsMatch(a, b string) bool {
	if len(a) != 23 || len(b) != 23 {
		return false
	}
	x, e := strconv.ParseUint(a[:16], 16, 64)
	y, f := strconv.ParseUint(b[:16], 16, 64)
	if e != nil || f != nil || bits.OnesCount64(x^y) > 7 {
		return false
	}
	for i := 17; i < 23; i += 2 {
		c, _ := strconv.ParseInt(a[i:i+2], 16, 64)
		d, _ := strconv.ParseInt(b[i:i+2], 16, 64)
		if math.Abs(float64(c-d)) > 40 {
			return false
		}
	}
	return true
}
func (s *Studio) storeMediaPoster(b []byte) (string, error) {
	im, e := png.Decode(bytes.NewReader(b))
	if e != nil {
		return "", e
	}
	if im.Bounds().Dx() > 1000 || im.Bounds().Dy() > 1000 {
		return "", errors.New("Oversized preview")
	}
	var compact bytes.Buffer
	if e = jpeg.Encode(&compact, im, &jpeg.Options{Quality: 80}); e != nil {
		return "", e
	}
	b = compact.Bytes()
	h := sha256.Sum256(b)
	name := hex.EncodeToString(h[:16]) + ".jpg"
	dir := filepath.Join(s.dir, "media-previews")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	p := filepath.Join(dir, name)
	if _, e = os.Stat(p); e != nil {
		e = os.WriteFile(p, b, 0600)
	}
	return name, e
}
func jpegExifOrientation(path string) int {
	f, e := os.Open(path)
	if e != nil {
		return 1
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	if len(b) < 4 || b[0] != 255 || b[1] != 216 {
		return 1
	}
	for pos := 2; pos+4 <= len(b); {
		if b[pos] != 255 {
			return 1
		}
		marker := b[pos+1]
		if marker == 218 || marker == 217 {
			return 1
		}
		n := int(binary.BigEndian.Uint16(b[pos+2 : pos+4]))
		if n < 2 || pos+2+n > len(b) {
			return 1
		}
		v := b[pos+4 : pos+2+n]
		if marker == 225 && len(v) >= 14 && string(v[:6]) == "Exif\x00\x00" {
			t := v[6:]
			var order binary.ByteOrder = binary.LittleEndian
			if string(t[:2]) == "MM" {
				order = binary.BigEndian
			} else if string(t[:2]) != "II" {
				return 1
			}
			off := int(order.Uint32(t[4:8]))
			if off < 0 || off+2 > len(t) {
				return 1
			}
			count := int(order.Uint16(t[off : off+2]))
			for j := 0; j < count; j++ {
				k := off + 2 + j*12
				if k+12 > len(t) {
					break
				}
				if order.Uint16(t[k:k+2]) == 0x112 && order.Uint16(t[k+2:k+4]) == 3 && order.Uint32(t[k+4:k+8]) == 1 {
					r := order.Uint16(t[k+8 : k+10])
					if r >= 1 && r <= 8 {
						return int(r)
					}
					return 1
				}
			}
		}
		pos += 2 + n
	}
	return 1
}

func jpegSwapsDimensions(path string) bool { r := jpegExifOrientation(path); return r >= 5 && r <= 8 }
