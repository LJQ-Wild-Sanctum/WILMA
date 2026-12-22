package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type installCheckpoint struct {
	Hash  string `json:"hash"`
	Phase string `json:"phase"`
}

func installCheckpointDir(p Plan) string {
	return filepath.Join(filepath.Dir(filepath.Dir(p.Install.Stage)), "journal", "install-states", p.ID)
}
func checkpointInstallFile(p Plan, index int) error {
	dir := installCheckpointDir(p)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f := p.Install.Files[index]
	return atomicJSON(filepath.Join(dir, fmt.Sprintf("%d.json", index)), installCheckpoint{Hash: f.Hash, Phase: f.Phase})
}
func loadInstallCheckpoints(p Plan) error {
	if p.Status != "applying" && p.Status != "undoing" && p.Status != "recovery required" {
		return nil
	}
	for i := range p.Install.Files {
		b, e := os.ReadFile(filepath.Join(installCheckpointDir(p), fmt.Sprintf("%d.json", i)))
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		var state installCheckpoint
		if e = json.Unmarshal(b, &state); e != nil {
			return e
		}
		if state.Hash != p.Install.Files[i].Hash || (state.Phase != "ready" && state.Phase != "installed") {
			return errors.New("Installation checkpoint changed; recovery stopped")
		}
		p.Install.Files[i].Phase = state.Phase
	}
	return nil
}
