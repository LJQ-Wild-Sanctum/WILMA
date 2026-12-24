package main

// This tool never writes in the library. One preview is held per session.
// The exact bytes compared in the UI are the bytes written on confirmation.
import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

const maxSource = 128 << 20

func variantHeader(path string) (image.Config, bool) {
	f, err := os.Open(path)
	if err != nil {
		return image.Config{}, false
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(io.LimitReader(f, 128<<10))
	return cfg, err == nil
}

type variantRequest struct {
	Action, ID, Token, Format string
	Limit, Quality            int
}
type variantPlan struct {
	Token, Format, Reason                             string
	Width, Height, OutWidth, OutHeight, Before, After int
	CanJPEG                                           bool
	item                                              Item
	data                                              []byte
}

var technical = regexp.MustCompile("(?i)(norm([_. -]|$)|normal|rough|metallic([_. /-]|$)|metal([_. /-]|$)|specular|height|gloss|bump|mask|alpha|opacity|transpar|displace|occlusion|emissi|packed|detail|shadow|depth|anisotrop|subsurface|noise|flow|lightmap|weight|lut|atlas|gradient|decal|(^|[_. /-])(orm|ao|n|nm|nrm|r|s|m|h|arm|rmao|mrao|ormh|rma|mra|mr|id|rgb|bump|dx|gl)([_. /-]|$))")
var colourName = regexp.MustCompile("(?i)(albedo|base[_. -]?colou?r|diffuse|wallpaper|screenshot|photo)")

// Check the PNG container too. A decoder can collapse an opaque alpha plane.
func pngProfile(b []byte) (bool, error) {
	if len(b) < 33 || b[24] != 8 {
		return false, errors.New("Only 8-bit PNG copies are supported")
	}
	rgb := b[25] == 2
	for off := 8; off+12 <= len(b); {
		n := int64(binary.BigEndian.Uint32(b[off:]))
		if n > int64(len(b)-off-12) {
			break
		}
		switch string(b[off+4 : off+8]) {
		case "acTL", "fcTL", "fdAT":
			return false, errors.New("Animated PNGs are protected")
		case "iCCP", "cICP", "eXIf", "cHRM":
			return false, errors.New("Embedded profile or orientation data. Keep the original")
		case "gAMA":
			if n != 4 || binary.BigEndian.Uint32(b[off+8:]) != 45455 {
				return false, errors.New("Custom gamma. Keep the original")
			}
		case "tRNS":
			rgb = false
		case "IEND":
			return rgb, nil
		}
		off += 12 + int(n)
	}
	return false, errors.New("Incomplete PNG")
}
func variantSize(w, h, limit int) (int, int) {
	if limit == 0 || max(w, h) <= limit {
		return w, h
	}
	return max(1, w*limit/max(w, h)), max(1, h*limit/max(w, h))
}

// Area averaging in premultiplied alpha keeps transparent edges from bleeding.
func shrinkVariant(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw == w && sh == h {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, bl, a, count uint64
			for j := y * sh / h; j < ((y+1)*sh+h-1)/h; j++ {
				dy := min((y+1)*sh, (j+1)*h) - max(y*sh, j*h)
				for i := x * sw / w; i < ((x+1)*sw+w-1)/w; i++ {
					weight := uint64(dy * (min((x+1)*sw, (i+1)*w) - max(x*sw, i*w)))
					var rr, gg, bb, aa uint32
					switch pic := src.(type) {
					case *image.RGBA:
						rr, gg, bb, aa = pic.RGBAAt(i+b.Min.X, j+b.Min.Y).RGBA()
					case *image.NRGBA:
						rr, gg, bb, aa = pic.NRGBAAt(i+b.Min.X, j+b.Min.Y).RGBA()
					case *image.YCbCr:
						rr, gg, bb, aa = pic.YCbCrAt(i+b.Min.X, j+b.Min.Y).RGBA()
					default:
						rr, gg, bb, aa = src.At(i+b.Min.X, j+b.Min.Y).RGBA()
					}
					r += weight * uint64(rr)
					g += weight * uint64(gg)
					bl += weight * uint64(bb)
					a += weight * uint64(aa)
					count += weight
				}
			}
			if a > 0 {
				dst.SetNRGBA(x, y, color.NRGBA{uint8((255*r + a/2) / a), uint8((255*g + a/2) / a), uint8((255*bl + a/2) / a), uint8((a + (count*257)/2) / (257 * count))})
			}
		}
	}
	return dst
}
func makeVariant(x Item, src []byte, q variantRequest) (*variantPlan, error) {
	if q.Limit != 0 && q.Limit != 1024 && q.Limit != 2048 && q.Limit != 4096 {
		return nil, errors.New("Unsupported size")
	}
	if q.Format != "png" && q.Format != "jpg" {
		return nil, errors.New("Choose PNG or JPEG")
	}
	if q.Quality < 50 || q.Quality > 100 {
		return nil, errors.New("Choose JPEG quality between 50 and 100")
	}
	cfg, f, e := image.DecodeConfig(bytes.NewReader(src))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 16384 || cfg.Height > 16384 || int64(cfg.Width)*int64(cfg.Height) > 8192*8192 {
		return nil, errors.New("Unreadable or above the 8192 × 8192 pixel budget")
	}
	if technical.MatchString(x.Name) || technical.MatchString(filepath.ToSlash(x.Path)) {
		return nil, errors.New("Possible material or data map. Kept untouched")
	}
	rgb := false
	switch f {
	case "png":
		if x.Ext != ".png" {
			return nil, errors.New("PNG extension mismatch")
		}
		rgb, e = pngProfile(src)
		if e != nil {
			return nil, e
		}
	case "jpeg":
		if x.Ext != ".jpg" && x.Ext != ".jpeg" {
			return nil, errors.New("JPEG extension mismatch")
		}
		if bytes.Contains(src, []byte("Exif\x00\x00")) || bytes.Contains(src, []byte("ICC_PROFILE")) || cfg.ColorModel == color.CMYKModel {
			return nil, errors.New("Orientation or colour profile needs manual review")
		}
		if q.Limit == 0 || max(cfg.Width, cfg.Height) <= q.Limit {
			return nil, errors.New("Choose a smaller resolution for an existing JPEG")
		}
	default:
		return nil, errors.New("Only still PNG and JPEG files can be processed")
	}
	ok := (f == "jpeg" || rgb) && (x.Kind == "media" || colourName.MatchString(x.Name))
	if q.Format == "jpg" && !ok {
		return nil, errors.New("JPEG blocked. Use PNG for alpha, palette images or uncertain texture roles")
	}
	img, _, e := image.Decode(bytes.NewReader(src))
	if e != nil {
		return nil, e
	}
	if q.Format == "jpg" {
		if op, yes := img.(interface{ Opaque() bool }); !yes || !op.Opaque() {
			return nil, errors.New("Opacity not confirmed. Choose PNG")
		}
	}
	w, h := variantSize(cfg.Width, cfg.Height, q.Limit)
	dst := shrinkVariant(img, w, h)
	var out bytes.Buffer
	if q.Format == "jpg" {
		e = jpeg.Encode(&out, dst, &jpeg.Options{Quality: q.Quality})
	} else {
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		e = enc.Encode(&out, dst)
	}
	if e != nil {
		return nil, e
	}
	decoded, _, e := image.DecodeConfig(bytes.NewReader(out.Bytes()))
	if e != nil || decoded.Width != w || decoded.Height != h {
		return nil, errors.New("Output verification failed")
	}
	return &variantPlan{Token: uid(), Format: q.Format, Width: cfg.Width, Height: cfg.Height, OutWidth: w, OutHeight: h, Before: len(src), After: out.Len(), CanJPEG: ok, item: x, data: out.Bytes()}, nil
}
func (s *Studio) variantSource(id string) (Item, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, e := s.get(id)
	if e != nil {
		return x, "", e
	}
	if s.scan.Running || s.scan.Cancelled || s.scanLibrary != s.config.Library || s.scanMedia != s.config.Media {
		return x, "", errors.New("Finish refreshing the library first")
	}
	if x.Kind != "assets" && x.Kind != "media" || x.Size <= 0 || x.Size > maxSource {
		return x, "", errors.New("Select a texture or image up to 128 MiB")
	}
	path, e := safe(s.root(x.Kind), x.Path)
	if e != nil {
		return x, "", e
	}
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() != x.Size || st.ModTime().UnixMilli() != x.Modified {
		return x, "", errors.New("File changed. Refresh first")
	}
	return x, path, nil
}
func variantSave(dir string, p *variantPlan) (string, error) {
	if p.After >= p.Before {
		return "", errors.New("This copy is no smaller")
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	stem := []rune(p.item.Name)
	if len(stem) > 64 {
		stem = stem[:64]
	}
	file, e := os.CreateTemp(dir, fmt.Sprintf("WILMA-%s-%dx%d-*.%s", string(stem), p.OutWidth, p.OutHeight, p.Format))
	if e != nil {
		return "", e
	}
	_, e = file.Write(p.data)
	if e == nil {
		e = file.Sync()
	}
	ce := file.Close()
	if e == nil {
		e = ce
	}
	if e == nil {
		b, er := os.ReadFile(file.Name())
		if er != nil || !bytes.Equal(p.data, b) {
			e = errors.New("Copy verification failed")
		}
	}
	if e != nil {
		os.Remove(file.Name())
		return "", e
	}
	return file.Name(), nil
}
func (s *Studio) variantRoutes(mux *http.ServeMux) {
	var mu sync.Mutex
	var plan *variantPlan
	folder := filepath.Join(s.dir, "Optimised copies")
	mux.HandleFunc("/api/variant", func(w http.ResponseWriter, r *http.Request) {
		if !mu.TryLock() {
			reply(w, nil, errors.New("Another preview is still being prepared"))
			return
		}
		defer mu.Unlock()
		if r.Method == "GET" && plan != nil && r.URL.Query().Get("token") == plan.Token {
			if plan.Format == "jpg" {
				w.Header().Set("Content-Type", "image/jpeg")
			} else {
				w.Header().Set("Content-Type", "image/png")
			}
			w.Write(plan.data)
			return
		}
		var q variantRequest
		if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&q) != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		switch q.Action {
		case "preview":
			plan = nil
			x, path, e := s.variantSource(q.ID)
			if e != nil {
				reply(w, nil, e)
				return
			}
			f, e := os.Open(path)
			if e != nil {
				reply(w, nil, e)
				return
			}
			b, e := io.ReadAll(io.LimitReader(f, maxSource+1))
			f.Close()
			if e != nil || int64(len(b)) != x.Size {
				reply(w, nil, errors.New("Could not read stable source"))
				return
			}
			plan, e = makeVariant(x, b, q)
			reply(w, plan, e)
		case "discard":
			if plan != nil && plan.Token == q.Token {
				plan = nil
			}
			reply(w, true, nil)
		case "folder":
			if _, e := os.Stat(folder); e != nil {
				reply(w, nil, errors.New("Export a copy first"))
				return
			}
			reply(w, true, reveal(folder))
		case "save":
			if plan == nil || q.Token != plan.Token {
				reply(w, nil, errors.New("Preview again first"))
				return
			}
			x, _, e := s.variantSource(plan.item.ID)
			if e != nil || x.Modified != plan.item.Modified || x.Size != plan.item.Size {
				reply(w, nil, errors.New("Refresh and compare again"))
				return
			}
			name, e := variantSave(folder, plan)
			if e == nil {
				plan = nil
			}
			reply(w, name, e)
		default:
			http.NotFound(w, r)
		}
	})
}
