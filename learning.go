package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type LearningResource struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}
type LearningLesson struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Resource    string `json:"resource"`
	Poster      string `json:"poster,omitempty"`
	Duration    string `json:"duration,omitempty"`
	Available   bool   `json:"available"`
}
type LearningAnswer struct {
	ID        string   `json:"id"`
	Group     string   `json:"group"`
	Question  string   `json:"question"`
	Answer    string   `json:"answer"`
	Resources []string `json:"resources"`
}
type LearningCatalog struct {
	Resources []LearningResource `json:"resources"`
	Basics    []LearningLesson   `json:"basics"`
	Advanced  []LearningLesson   `json:"advanced"`
	FAQ       []LearningAnswer   `json:"faq"`
}

func learningCatalog() (LearningCatalog, error) {
	var c LearningCatalog
	b, e := web.ReadFile("web/learning-content.json")
	if e != nil {
		return c, e
	}
	if e = json.Unmarshal(b, &c); e != nil {
		return c, e
	}
	seen := map[string]bool{}
	for _, r := range c.Resources {
		u, e := url.Parse(r.URL)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || r.ID == "" || seen[r.ID] {
			return c, errors.New("Invalid learning resource")
		}
		seen[r.ID] = true
	}
	for _, l := range append(append([]LearningLesson{}, c.Basics...), c.Advanced...) {
		if l.Resource != "" && !seen[l.Resource] {
			return c, errors.New("Missing lesson resource")
		}
	}
	for _, a := range c.FAQ {
		for _, id := range a.Resources {
			if !seen[id] {
				return c, errors.New("Missing FAQ resource")
			}
		}
	}
	return c, nil
}
func resourceURL(id string) (string, error) {
	c, e := learningCatalog()
	if e != nil {
		return "", e
	}
	for _, r := range c.Resources {
		if r.ID == id {
			return r.URL, nil
		}
	}
	return "", errors.New("Choose a link from WILMA’s learning pages")
}

var lessonFiles = map[string]string{"custom-characters": "custom-characters.mp4", "custom-props": "custom-props.mp4"}

func lessonPath(root, id string) (string, error) {
	name, ok := lessonFiles[id]
	if !ok {
		return "", os.ErrNotExist
	}
	p := filepath.Join(root, "Tutorials", name)
	info, e := os.Lstat(p)
	if e != nil {
		return "", e
	}
	if !info.Mode().IsRegular() {
		return "", os.ErrNotExist
	}
	return p, nil
}
func lessonVideoHandler(root string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "GET or HEAD required", 405)
			return
		}
		p, e := lessonPath(root, r.URL.Query().Get("id"))
		if e != nil {
			http.Error(w, "This lesson video is missing. Extract the full WILMA folder, including Tutorials.", 404)
			return
		}
		f, e := os.Open(p)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, e := f.Stat()
		if e != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, filepath.Base(p), info.ModTime(), f)
	}
}
func (s *Studio) learningRoutes(mux *http.ServeMux) {
	exe, e := os.Executable()
	root := ""
	if e == nil {
		root = filepath.Dir(exe)
	}
	mux.HandleFunc("/api/learning", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "GET required", 405)
			return
		}
		c, e := learningCatalog()
		if e == nil {
			for i := range c.Basics {
				_, er := lessonPath(root, c.Basics[i].ID)
				c.Basics[i].Available = er == nil
			}
		}
		reply(w, c, e)
	})
	mux.HandleFunc("/api/lesson-video", lessonVideoHandler(root))
}

// The link destination comes from the shipped catalogue, never from a request URL.
func openLearningResource(id string) error {
	u, e := resourceURL(strings.TrimSpace(id))
	if e != nil {
		return e
	}
	return openExternalURL(u)
}
