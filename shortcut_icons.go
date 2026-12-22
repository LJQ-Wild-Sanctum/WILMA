package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var shortcutHTTP = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var guildIconHash = regexp.MustCompile(`^(a_)?[0-9a-f]{32}$`)

func iconPNG(b []byte) ([]byte, error) {
	cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || (format != "png" && format != "jpeg") || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 10000000 {
		return nil, errors.New("Choose a PNG or JPEG icon up to 10 megapixels")
	}
	img, _, e := image.Decode(bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	return encodeIcon(img)
}
func encodeIcon(img image.Image) ([]byte, error) {
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width < 1 || height < 1 {
		return nil, errors.New("Empty icon")
	}
	// Keep the whole image and its aspect ratio inside the shortcut tile.
	scale := float64(128) / float64(max(width, height))
	w, h := max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))
	out := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	ox, oy := (128-w)/2, (128-h)/2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Bilinear sampling prevents jagged edges when reducing large server logos.
			sx, sy := (float64(x)+.5)*float64(width)/float64(w)-.5, (float64(y)+.5)*float64(height)/float64(h)-.5
			ix, iy := int(sx), int(sy)
			fx, fy := sx-float64(ix), sy-float64(iy)
			if sx < 0 {
				ix, fx = 0, 0
			}
			if sy < 0 {
				iy, fy = 0, 0
			}
			pixel := [4]float64{}
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					weight := (1 - fx) * (1 - fy)
					if dx == 1 {
						weight = fx * (1 - fy)
					}
					if dy == 1 {
						weight = (1 - fx) * fy
					}
					if dx == 1 && dy == 1 {
						weight = fx * fy
					}
					r, g, b, a := img.At(bounds.Min.X+min(width-1, ix+dx), bounds.Min.Y+min(height-1, iy+dy)).RGBA()
					pixel[0] += float64(r) * weight
					pixel[1] += float64(g) * weight
					pixel[2] += float64(b) * weight
					pixel[3] += float64(a) * weight
				}
			}
			c := color.NRGBA{A: uint8(pixel[3] / 257)}
			if pixel[3] > 0 {
				c.R = uint8(min(255, pixel[0]*255/pixel[3]))
				c.G = uint8(min(255, pixel[1]*255/pixel[3]))
				c.B = uint8(min(255, pixel[2]*255/pixel[3]))
			}
			out.SetNRGBA(ox+x, oy+y, c)
		}
	}
	var b bytes.Buffer
	e := png.Encode(&b, out)
	return b.Bytes(), e
}
func (s *Studio) storeShortcutIcon(b []byte) (string, error) {
	data, e := iconPNG(b)
	if e != nil {
		return "", e
	}
	dir := filepath.Join(s.dir, "shortcut-icons")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	name := uid() + ".png"
	if e = os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
		return "", e
	}
	return name, nil
}
func readIconURL(ctx context.Context, client *http.Client, target string, limit int64) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", target, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "WildSanctumContentStudio/0.4.1")
	r, e := client.Do(req)
	if e != nil {
		return nil, errors.New("Could not reach Discord. Upload an image or try again")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		if r.StatusCode == 429 {
			return nil, errors.New("Discord is busy. Try fetching the icon later, or upload an image")
		}
		return nil, errors.New("Discord did not provide an icon. The invite may be expired or unavailable; you can upload an image")
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) > limit {
		return nil, errors.New("Discord's image response was too large")
	}
	return b, nil
}
func discordServerIcon(ctx context.Context, client *http.Client, raw string) ([]byte, error) {
	valid, e := validDiscordURL(raw)
	if e != nil {
		return nil, e
	}
	u, _ := url.Parse(valid)
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	code := ""
	if u.Host == "discord.gg" {
		code = parts[0]
	} else if len(parts) == 2 && parts[0] == "invite" {
		code = parts[1]
	}
	if code == "" {
		return nil, errors.New("Automatic server icons need a Discord invite link. Use discord.gg/code, or upload the server image")
	}
	data, e := readIconURL(ctx, client, "https://discord.com/api/v10/invites/"+code, 256<<10)
	if e != nil {
		return nil, e
	}
	var invite struct{ Guild struct{ ID, Icon string } }
	if e = json.Unmarshal(data, &invite); e != nil {
		return nil, errors.New("Could not read Discord's server details")
	}
	if !discordChannel.MatchString(invite.Guild.ID) || !guildIconHash.MatchString(invite.Guild.Icon) {
		return nil, errors.New("This server has no available icon. Upload an image instead")
	}
	return readIconURL(ctx, client, "https://cdn.discordapp.com/icons/"+invite.Guild.ID+"/"+invite.Guild.Icon+".png?size=128", 5<<20)
}
func (s *Studio) fetchShortcutIcon(ctx context.Context, kind string, index int) (map[string]string, error) {
	if kind == "entry" {
		return s.fetchEntryIcon(ctx, index)
	}
	s.mu.Lock()
	c := s.config.Shortcuts
	s.mu.Unlock()
	var b []byte
	var e error
	source := ""
	if kind == "discord" {
		if index < 0 || index >= len(c.Discord) {
			return nil, errors.New("Save this Discord shortcut first")
		}
		source = c.Discord[index].URL
		b, e = discordServerIcon(ctx, shortcutHTTP, source)
	} else if kind == "modmanager" {
		source = c.ModManager
		if source == "" {
			return nil, errors.New("Choose and save the Mod Manager EXE first")
		}
		b, e = extractExeIcon(source)
	} else {
		return nil, errors.New("Unknown shortcut")
	}
	if e != nil {
		return nil, e
	}
	name, e := s.storeShortcutIcon(b)
	if e != nil {
		return nil, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.config.Shortcuts
	next := old
	next.Discord = append([]DiscordShortcut{}, old.Discord...)
	if kind == "discord" {
		if index >= len(next.Discord) || next.Discord[index].URL != source || next.Discord[index].IconSource == "custom" && next.Discord[index].Icon != c.Discord[index].Icon {
			os.Remove(filepath.Join(s.dir, "shortcut-icons", name))
			return nil, errors.New("Shortcut changed. Fetch its icon again")
		}
		next.Discord[index].Icon, next.Discord[index].IconSource = name, "automatic"
	} else {
		if next.ModManager != source || next.ModManagerIconSource == "custom" && next.ModManagerIcon != c.ModManagerIcon {
			os.Remove(filepath.Join(s.dir, "shortcut-icons", name))
			return nil, errors.New("Mod Manager path changed. Fetch its icon again")
		}
		next.ModManagerIcon, next.ModManagerIconSource = name, "automatic"
	}
	s.config.Shortcuts = next
	if e = s.save(); e != nil {
		s.config.Shortcuts = old
		os.Remove(filepath.Join(s.dir, "shortcut-icons", name))
		return nil, e
	}
	return map[string]string{"icon": name}, nil
}
func (s *Studio) shortcutIconRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/shortcut/icon", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "GET required", 405)
			return
		}
		name := r.URL.Query().Get("name")
		if !validThumb(name) || !strings.HasSuffix(name, ".png") {
			http.NotFound(w, r)
			return
		}
		p := filepath.Join(s.dir, "shortcut-icons", name)
		f, e := os.Lstat(p)
		if e != nil || !f.Mode().IsRegular() || f.Size() > 1<<20 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("/api/shortcut/icon-upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST required", 405)
			return
		}
		var q Request
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 14<<20)).Decode(&q); e != nil {
			reply(w, nil, e)
			return
		}
		b, e := base64.StdEncoding.DecodeString(q.Data)
		if e != nil || len(b) > 10<<20 {
			reply(w, nil, errors.New("Choose a PNG or JPEG smaller than 10 MB"))
			return
		}
		name, e := s.storeShortcutIcon(b)
		reply(w, map[string]string{"icon": name}, e)
	})
}
func (s *Studio) validateShortcutIcon(name string) error {
	if name == "" {
		return nil
	}
	if !validThumb(name) || !strings.HasSuffix(name, ".png") {
		return errors.New("Choose a shortcut image using Upload icon")
	}
	f, e := os.Lstat(filepath.Join(s.dir, "shortcut-icons", name))
	if e != nil || !f.Mode().IsRegular() {
		return fmt.Errorf("Shortcut image is missing. Upload it again")
	}
	return nil
}
