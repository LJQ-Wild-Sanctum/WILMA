package main

import (
	"context"
	"path/filepath"
	"strings"
)

// These findings help pick a starting set only. No path, label or write is
// approved by triage. The review rebuilds the plan and verifies the user's
// actual choices, including changes to conflicts, folders and selection.
type intakeFinding struct {
	Group string `json:"group"`
	Note  string `json:"note,omitempty"`
}

func assessInstallBatch(ctx context.Context, session *InstallSession) (map[string]intakeFinding, error) {
	type claim struct {
		hash  string
		split bool
	}
	result := make(map[string]intakeFinding, len(session.Packages))
	targets := map[string]claim{}
	local := map[string]bool{}
	exists := func(rel string) bool {
		key := strings.ToLower(rel)
		if b, ok := local[key]; ok {
			return b
		}
		_, yes, e := installExisting(session.Root, rel)
		local[key] = yes && e == nil
		return local[key]
	}
	for _, p := range session.Packages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		switch {
		case p.Error != "":
			result[p.ID] = intakeFinding{"blocked", p.Error}
			continue
		case p.Updated > 0:
			result[p.ID] = intakeFinding{"conflict", "Different files already exist here."}
		case p.New == 0:
			result[p.ID] = intakeFinding{"installed", "All files match at this destination."}
		case len(p.AlsoInstalled) > 0:
			result[p.ID] = intakeFinding{"elsewhere", "The same save exists in another folder."}
		case p.AllowChecksum:
			result[p.ID] = intakeFinding{"check", "Archive checks were overridden. Review this download separately."}
		case p.Reused > 0 && exists(p.Folder+"/"+p.SaveName):
			result[p.ID] = intakeFinding{"check", "The save already exists. This download adds other files."}
		case !p.HasPreview && exists(p.Folder+"/"+strings.TrimSuffix(p.SaveName, filepath.Ext(p.SaveName))+".png"):
			result[p.ID] = intakeFinding{"check", "A preview with this name exists. Choose another destination."}
		default:
			result[p.ID] = intakeFinding{"new", ""}
		}
		for _, f := range p.Files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			key := strings.ToLower(f.Rel)
			if f.Kind != "assets" {
				key = strings.ToLower(p.Folder) + "/" + key
			}
			prior, ok := targets[key]
			if !ok {
				targets[key] = claim{f.Hash, false}
				continue
			}
			// Coalesce identical assets. Competing saves may share their contents
			// but have distinct previews or labels, so leave both for user review.
			if prior.split || prior.hash != f.Hash || f.Kind != "assets" {
				prior.split = true
				targets[key] = prior
			}
		}
	}
	// A third download might match the first before a different version was
	// encountered. Resolve all owners after the entire batch has been seen.
	supply := map[string]int{}
	readers := map[string][]int{}
	var pending []string
	for i, p := range session.Packages {
		if result[p.ID].Group == "blocked" {
			continue
		}
		for _, f := range p.Files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			key := strings.ToLower(f.Rel)
			if f.Kind != "assets" {
				key = strings.ToLower(p.Folder) + "/" + key
			}
			if targets[key].split {
				result[p.ID] = intakeFinding{"conflict", "Multiple downloads target " + key + ". Review them separately."}
				break
			}
		}
		if result[p.ID].Group != "new" {
			continue
		}
		for _, f := range p.Files {
			if f.Kind == "assets" {
				supply[strings.ToLower(f.Rel)]++
			}
		}
		for _, ref := range p.Refs {
			key := "customassets/" + strings.ToLower(ref)
			if len(readers[key]) == 0 {
				pending = append(pending, key)
			}
			readers[key] = append(readers[key], i)
		}
	}
	// An excluded download must not be the only source of another download's
	// missing mesh. Remove affected recommendations transitively.
	for k := 0; k < len(pending); k++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := pending[k]
		if supply[key] > 0 {
			continue
		}
		ref := strings.TrimPrefix(key, "customassets/")
		allowed := !strings.Contains(ref, ":") && !strings.HasPrefix(ref, "/") && filepath.ToSlash(filepath.Clean(ref)) == ref && filepath.IsLocal(ref)
		if allowed && exists("CustomAssets/"+ref) {
			continue
		}
		for _, i := range readers[key] {
			p := &session.Packages[i]
			if result[p.ID].Group != "new" {
				continue
			}
			result[p.ID] = intakeFinding{"missing", "Check the link to " + ref + ". It may need another download."}
			for _, f := range p.Files {
				if f.Kind != "assets" {
					continue
				}
				asset := strings.ToLower(f.Rel)
				supply[asset]--
				if supply[asset] == 0 && len(readers[asset]) != 0 {
					pending = append(pending, asset)
				}
			}
		}
	}
	return result, ctx.Err()
}
