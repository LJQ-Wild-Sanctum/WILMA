package main

import (
	"os"
	"path/filepath"
)

type GameFolderDetection struct {
	Found   bool     `json:"found"`
	Path    string   `json:"path"`
	Folders []string `json:"folders"`
	Message string   `json:"message"`
}

// Detection checks only the usual save location, without changing connections,
// creating folders or walking the user's drives.
func detectGameFolder() GameFolderDetection {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		if home, err := os.UserHomeDir(); err == nil {
			local = filepath.Join(home, "AppData", "Local")
		}
	}
	if local == "" {
		return GameFolderDetection{Folders: []string{}, Message: "I couldn’t find your usual Windows save location. Choose your folder manually below."}
	}
	return inspectGameFolder(filepath.Join(local, "WildLifeC", "Saved", "SandboxSaveGames"))
}

func inspectGameFolder(candidate string) GameFolderDetection {
	r := GameFolderDetection{Path: candidate, Folders: []string{}}
	info, err := os.Stat(candidate)
	if err != nil || !info.IsDir() {
		r.Message = "I didn’t find your save folder in the usual place. If you haven’t saved anything yet, open Wild Life and save a scene first. Moved your saves? Choose your folder manually below."
		return r
	}
	for _, name := range []string{"Collections", "MySaves", "CustomAssets", "CustomPoses"} {
		if info, err := os.Stat(filepath.Join(candidate, name)); err == nil && info.IsDir() {
			r.Folders = append(r.Folders, name)
		}
	}
	r.Found = len(r.Folders) > 0
	if r.Found {
		r.Message = "I found your Wild Life save folder. Connect it below and I’ll find your creations."
	} else {
		r.Message = "The usual folder exists, but it doesn’t contain the expected game folders yet. Start Wild Life and save something, or choose your save folder manually."
	}
	return r
}
