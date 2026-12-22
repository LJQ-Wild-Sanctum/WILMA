package main

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
)

type MediaRange struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}
type MediaMoment struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Ranges   []MediaRange `json:"ranges"`
	Mode     string       `json:"mode"`
	Size     int64        `json:"size"`
	Modified int64        `json:"modified"`
	At       string       `json:"at"`
}

func finite(n float64) bool { return !math.IsNaN(n) && !math.IsInf(n, 0) }
func validateMoment(m MediaMoment, duration float64) error {
	if strings.TrimSpace(m.Name) == "" || len(m.Name) > 160 {
		return errors.New("Name the saved moment (up to 160 bytes)")
	}
	if len(m.Ranges) < 1 || len(m.Ranges) > 50 {
		return errors.New("Save 1 to 50 ranges per moment")
	}
	if m.Mode != "keep" && m.Mode != "remove" {
		return errors.New("Choose Keep ranges or Remove ranges")
	}
	for _, r := range m.Ranges {
		if !finite(r.Start) || !finite(r.End) || r.Start < 0 || r.End < r.Start || r.End > duration+.05 {
			return errors.New("Moment timestamps must be inside this video")
		}
	}
	return nil
}
func readMoments(meta Meta) []MediaMoment {
	out := []MediaMoment{}
	_ = json.Unmarshal([]byte(meta.Moments), &out)
	return out
}
func (s *Studio) setMediaMoment(id string, m MediaMoment, remove bool) ([]MediaMoment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.installBusy {
		return nil, errors.New("Finish the active file operation first")
	}
	it, e := s.get(id)
	if e != nil {
		return nil, e
	}
	if it.Kind != "media" || !videoExt(it.Ext) {
		return nil, errors.New("Save moments on a Media video")
	}
	key := s.metaKey("media", id)
	old := s.config.Metadata[key]
	moments := readMoments(old)
	idx := -1
	for n, v := range moments {
		if v.ID == m.ID {
			idx = n
		}
	}
	if remove {
		if idx < 0 {
			return nil, errors.New("Choose a saved moment")
		}
		moments = append(moments[:idx], moments[idx+1:]...)
	} else {
		if e = validateMoment(m, it.Duration); e != nil {
			return nil, e
		}
		m.Name = strings.TrimSpace(m.Name)
		m.Size = it.Size
		m.Modified = it.Modified
		m.At = time.Now().Format(time.RFC3339Nano)
		if idx < 0 {
			if len(moments) >= 100 {
				return nil, errors.New("Save up to 100 moments per video")
			}
			m.ID = uid()
			moments = append(moments, m)
		} else {
			moments[idx] = m
		}
	}
	b, e := json.Marshal(moments)
	if e != nil {
		return nil, e
	}
	next := old
	next.Moments = string(b)
	s.config.Metadata[key] = next
	if e = s.save(); e != nil {
		s.config.Metadata[key] = old
		return nil, e
	}
	if i, ok := s.itemIndex[id]; ok {
		s.scan.Items[i].Meta = next
	}
	return moments, nil
}
