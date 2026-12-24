package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (s *Studio) startInstallJob(kind string, task func(context.Context, func(int, int, string) error) (map[string]any, error)) (Job, error) {
	s.jobMu.Lock()
	if s.jobs == nil {
		s.jobs = map[string]*Job{}
	}
	for _, j := range s.jobs {
		if j.Status == "running" {
			s.jobMu.Unlock()
			return Job{}, errors.New("Another task is running. Finish it or cancel it first")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{ID: uid(), Kind: kind, Status: "running", Message: "Preparing installation", cancel: cancel}
	s.jobs[j.ID] = j
	initial := *j
	s.jobMu.Unlock()
	go func() {
		defer cancel()
		progress := func(done, total int, msg string) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			s.jobMu.Lock()
			j.Done, j.Total, j.Message = done, total, msg
			s.jobMu.Unlock()
			return nil
		}
		result, e := task(ctx, progress)
		if e != nil {
			s.refreshStartupRecovery()
		}
		if e == nil && kind != "installcommit" && kind != "installundo" {
			e = ctx.Err()
		}
		if e != nil && result != nil {
			if session, ok := result["session"].(*InstallSession); ok {
				s.discardInstall(session.ID)
			}
			if id, ok := result["planID"].(string); ok {
				s.mu.Lock()
				delete(s.plans, id)
				s.mu.Unlock()
			}
		}
		s.jobMu.Lock()
		if e != nil {
			j.Status, j.Error = "failed", e.Error()
			if errors.Is(e, context.Canceled) {
				j.Status, j.Error = "cancelled", "Task cancelled. Any file changes were rolled back."
				if strings.HasPrefix(kind, "package") {
					j.Error = "Task cancelled. Completed package changes were kept. Your game files are unchanged."
				}
			}
		} else {
			j.Status, j.Done, j.Message, j.Result = "complete", j.Total, "Ready", result
		}
		s.jobMu.Unlock()
	}()
	return initial, nil
}
func (s *Studio) startInstallPrepare(paths []string, uploadID string, storedIDs ...string) (Job, error) {
	s.mu.Lock()
	if s.config.Library == "" || s.scan.Running || s.installBusy {
		s.mu.Unlock()
		return Job{}, errors.New("Connect the game library and finish indexing first")
	}
	root := s.config.Library
	s.mu.Unlock()
	sources := []PackageSource{}
	uploadDir := ""
	locked := false
	if len(storedIDs) > 0 {
		if !s.packageOp.TryLock() {
			return Job{}, errors.New("Finish the current task first")
		}
		locked = true
		var err error
		sources, err = s.storedPackageSourcesMetadata(storedIDs)
		if err != nil {
			s.packageOp.Unlock()
			return Job{}, err
		}
	} else if uploadID != "" {
		s.mu.Lock()
		u, ok := s.uploads[uploadID]
		s.mu.Unlock()
		if !ok {
			return Job{}, errors.New("Dropped files expired. Drop them again")
		}
		sources = append(sources, u.Sources...)
		uploadDir = u.Dir
	} else {
		if len(paths) == 0 {
			return Job{}, errors.New("Choose at least one WL content file")
		}
		for _, p := range paths {
			if !filepath.IsAbs(p) {
				return Job{}, errors.New("Choose a WL content file from this PC")
			}
			sources = append(sources, PackageSource{Path: p, Name: filepath.Base(p)})
		}
	}
	j, err := s.startInstallJob("installprepare", func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		if locked {
			defer s.packageOp.Unlock()
			var err error
			sources, err = s.storedPackageSourcesContext(ctx, storedIDs)
			if err != nil {
				return nil, err
			}
		}
		id := uid()
		dir := filepath.Join(s.dir, "install-stage", id)
		session := &InstallSession{ID: id, Root: root, Dir: dir, UploadDir: uploadDir, Packages: []InstallPackage{}}
		ok := false
		defer func() {
			if !ok {
				os.RemoveAll(dir)
				if uploadDir != "" {
					os.RemoveAll(uploadDir)
				}
			}
		}()
		if e := os.MkdirAll(dir, 0700); e != nil {
			return nil, e
		}
		candidates := s.installCandidates()
		for i, source := range sources {
			if e := ctx.Err(); e != nil {
				return nil, e
			}
			stage := filepath.Join(dir, fmt.Sprint(i))
			pkg, e := inspectInstallPackage(ctx, source, stage, func(done, count int, msg string) error {
				return progress(i, len(sources), msg+fmt.Sprintf(" (%d/%d files)", done, count))
			})
			if e != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				pkg.Error = e.Error()
				pkg.ChecksumError = isArchiveChecksumError(e)
				os.RemoveAll(stage)
			} else {
				if e = applyPackagePreferences(&pkg, source); e == nil {
					e = s.classifyInstallPackage(ctx, root, &pkg)
					if e == nil {
						findInstalledCopies(ctx, root, &pkg, candidates)
					}
				}
				if e != nil {
					pkg.Error = e.Error()
				}
			}
			session.Packages = append(session.Packages, pkg)
		}
		assessment, e := assessInstallBatch(ctx, session)
		if e != nil {
			return nil, e
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if s.config.Library != root {
			return nil, errors.New("Connected library changed. Prepare the WL content files again")
		}
		if s.installs == nil {
			s.installs = map[string]*InstallSession{}
		}
		s.installs[id] = session
		if uploadID != "" {
			delete(s.uploads, uploadID)
		}
		ok = true
		return map[string]any{"session": session, "assessment": assessment}, nil
	})
	if err != nil && locked {
		s.packageOp.Unlock()
	}
	return j, err
}
func (s *Studio) classifyInstallPackage(ctx context.Context, root string, p *InstallPackage) error {
	if isWelcomeSample(p) {
		return errors.New("The old Welcome example contains synthetic files and cannot be installed in Wild Life")
	}
	p.New, p.Reused, p.Updated = 0, 0, 0
	p.Conflicts = []string{}
	for _, f := range p.Files {
		if e := ctx.Err(); e != nil {
			return e
		}
		rel := f.Rel
		if f.Kind != "assets" {
			rel = p.Folder + "/" + rel
		}
		dest, exists, e := installExisting(root, rel)
		if e != nil {
			return e
		}
		if !exists {
			p.New++
			continue
		}
		h, e := fileHashContext(ctx, dest, nil)
		if e != nil {
			return e
		}
		if h == f.Hash {
			p.Reused++
		} else {
			p.Updated++
			if f.Kind == "assets" {
				p.AssetConflicts++
			}
			p.Conflicts = append(p.Conflicts, rel)
		}
	}
	return nil
}
func (s *Studio) discardInstall(id string) error {
	s.mu.Lock()
	if s.installBusy {
		s.mu.Unlock()
		return errors.New("Finish the installation first")
	}
	session, ok := s.installs[id]
	if ok {
		delete(s.installs, id)
		for planID, p := range s.plans {
			if p.Install != nil && p.Install.Stage == session.Dir {
				delete(s.plans, planID)
			}
		}
	}
	s.mu.Unlock()
	if ok {
		os.RemoveAll(session.Dir)
		if session.UploadDir != "" {
			os.RemoveAll(session.UploadDir)
		}
	}
	return nil
}
func (s *Studio) startInstallPlan(id string, choices []InstallChoice) (Job, error) {
	s.mu.Lock()
	session, ok := s.installs[id]
	if !ok || s.config.Library != session.Root || s.scan.Running || s.installBusy {
		s.mu.Unlock()
		return Job{}, errors.New("Installation review expired or library changed. Prepare again")
	}
	s.mu.Unlock()
	choices = append([]InstallChoice(nil), choices...)
	return s.startInstallJob("installpreview", func(ctx context.Context, progress func(int, int, string) error) (map[string]any, error) {
		p, e := s.buildInstallPlan(ctx, session, choices, progress)
		if e != nil {
			return nil, e
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if s.installs[id] != session || s.config.Library != session.Root || s.scan.Running {
			return nil, errors.New("Library changed during the preview")
		}
		s.plans[p.ID] = p
		return map[string]any{"planID": p.ID, "sessionID": session.ID, "install": installSummary(p.Install)}, nil
	})
}
func (s *Studio) buildInstallPlan(ctx context.Context, session *InstallSession, choices []InstallChoice, progress func(int, int, string) error) (Plan, error) {
	p := Plan{ID: uid(), Action: "install", Status: "planned", At: time.Now().Format(time.RFC3339Nano), Items: []string{}, Steps: []Step{}, MetaBefore: map[string]Meta{}, MetaAfter: map[string]Meta{}}
	c := &InstallChange{Root: session.Root, Stage: session.Dir, Packages: []InstallPackage{}, Files: []InstallFile{}, ReusedFiles: []InstallFile{}}
	p.Install = c
	if len(choices) == 0 {
		return p, errors.New("Select at least one supported WL content file")
	}
	packagesByID := make(map[string]InstallPackage, len(session.Packages))
	for _, pkg := range session.Packages {
		packagesByID[pkg.ID] = pkg
	}
	seen := map[string]InstallFile{}
	selected := map[string]bool{}
	for i, choice := range choices {
		if e := ctx.Err(); e != nil {
			return p, e
		}
		if selected[choice.ID] {
			return p, errors.New("WL content file selected twice")
		}
		selected[choice.ID] = true
		copy, ok := packagesByID[choice.ID]
		if !ok || copy.Error != "" {
			return p, errors.New("Choose a supported WL content file")
		}
		pkg := &copy
		if choice.Policy != "add" && choice.Policy != "update" && choice.Policy != "separate" {
			return p, errors.New("Choose Install new files or Update with backup")
		}
		if e := installFolder(pkg.Kind, pkg.Level, choice.Folder); e != nil {
			return p, e
		}
		pkg.Folder = choice.Folder
		if choice.Policy == "separate" {
			if e := separateInstallSave(session.Root, pkg, seen); e != nil {
				return p, e
			}
		}
		pkg.New, pkg.Reused, pkg.Updated = 0, 0, 0
		pkg.Conflicts = []string{}
		pkg.ItemID = itemID(pkg.Kind, choice.Folder+"/"+pkg.SaveName)
		for _, f := range pkg.Files {
			if e := progress(i, len(choices), "Checking "+pkg.Name+" / "+pathBase(f.Rel)); e != nil {
				return p, e
			}
			if f.Kind != "assets" {
				f.Rel = choice.Folder + "/" + f.Rel
			}
			key := strings.ToLower(f.Rel)
			if prior, ok := seen[key]; ok {
				if prior.Hash != f.Hash {
					return p, fmt.Errorf("Selected WL content files contain different files at %s. Install them separately", f.Rel)
				}
				pkg.Reused++
				c.Reused++
				continue
			}
			dest, exists, e := installExisting(session.Root, f.Rel)
			if e != nil {
				return p, e
			}
			canonical, er := filepath.Rel(session.Root, dest)
			if er != nil {
				return p, er
			}
			f.Rel = filepath.ToSlash(canonical)
			if f.Kind != "assets" && strings.EqualFold(filepath.Ext(f.Rel), ".json") {
				pkg.ItemID = itemID(f.Kind, f.Rel)
				pkg.Folder = filepath.ToSlash(filepath.Dir(f.Rel))
				pkg.SaveName = filepath.Base(f.Rel)
			}
			if exists {
				h, e := fileHashContext(ctx, dest, nil)
				if e != nil {
					return p, e
				}
				if h == f.Hash {
					seen[key] = f
					pkg.Reused++
					c.Reused++
					c.ReusedFiles = append(c.ReusedFiles, f)
					continue
				}
				if choice.Policy != "update" {
					return p, fmt.Errorf("Different content already exists at %s. Choose Keep both for a save, Update with backup for reviewed replacements, or skip this download", f.Rel)
				}
				st, e := os.Stat(dest)
				if e != nil {
					return p, e
				}
				actual, e := filepath.Rel(session.Root, dest)
				if e != nil {
					return p, e
				}
				f.Rel = filepath.ToSlash(actual)
				f.BeforeHash, f.BeforeSize = h, st.Size()
				f.Backup = filepath.Join(s.dir, "recovery", "install-"+p.ID, filepath.FromSlash(f.Rel))
				pkg.Updated++
				c.Updated++
			} else {
				pkg.New++
				c.Added++
			}
			seen[key] = f
			c.Files = append(c.Files, f)
			p.Steps = append(p.Steps, Step{Source: f.Source, Dest: dest, SourceRoot: session.Dir, DestRoot: session.Root, Hash: f.Hash, Size: f.Size})
		}
		s.mu.Lock()
		key := strings.ToLower(session.Root) + "|" + pkg.ItemID
		before := s.config.Metadata[key]
		s.mu.Unlock()
		baseLabels := before
		if prior, ok := p.MetaAfter[key]; ok {
			baseLabels = prior
		}
		after := mergePackageLabels(baseLabels, pkg.Labels)
		if after != before {
			p.MetaBefore[key] = before
			p.MetaAfter[key] = after
		}
		p.Items = append(p.Items, pkg.ItemID)
		pkg.Files = nil
		pkg.Preview = ""
		c.Packages = append(c.Packages, *pkg)
	}
	if e := resolveInstallDependencies(ctx, c, seen); e != nil {
		return p, e
	}
	for _, f := range c.Files {
		if f.Kind == "assets" || f.BeforeHash != "" || !strings.EqualFold(filepath.Ext(f.Rel), ".json") {
			continue
		}
		preview := strings.TrimSuffix(f.Rel, filepath.Ext(f.Rel)) + ".png"
		if _, exists := seen[strings.ToLower(preview)]; !exists {
			c.Unpaired = append(c.Unpaired, preview)
		}
		key := strings.ToLower(session.Root) + "|" + itemID(f.Kind, f.Rel)
		if _, changes := p.MetaAfter[key]; !changes {
			if c.UnchangedLabels == nil {
				c.UnchangedLabels = map[string]Meta{}
			}
			s.mu.Lock()
			c.UnchangedLabels[key] = s.config.Metadata[key]
			s.mu.Unlock()
		}
	}
	if e := verifyUnpairedInstall(c); e != nil {
		return p, e
	}
	impact, e := installAssetImpact(ctx, c, progress)
	if e != nil {
		return p, e
	}
	c.UpdateImpact = impact
	c.LabelChanges = len(p.MetaAfter)
	return p, nil
}
func pathBase(p string) string { return filepath.Base(filepath.FromSlash(p)) }
func installSummary(c *InstallChange) map[string]any {
	return map[string]any{"packages": c.Packages, "dependencies": c.Dependencies, "updateImpact": c.UpdateImpact, "undoRoot": c.UndoRoot, "labelChanges": c.LabelChanges, "added": c.Added, "updated": c.Updated, "reused": c.Reused, "bytes": installChangeBytes(c), "paths": installPreviewPaths(c)}
}
func installChangeBytes(c *InstallChange) int64 {
	var n int64
	for _, f := range c.Files {
		n += f.Size
	}
	return n
}
func installPreviewPaths(c *InstallChange) []map[string]any {
	rows := []map[string]any{}
	for _, f := range c.Files {

		rows = append(rows, map[string]any{"path": f.Rel, "bytes": f.Size, "update": f.BeforeHash != ""})
	}
	return rows
}
