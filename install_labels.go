package main

import "errors"

func (s *Studio) verifyInstallLabels(p Plan, undo bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Install != nil {
		for key, want := range p.Install.UnchangedLabels {
			if s.config.Metadata[key] != want {
				return errors.New("Labels changed for an installed save. Preserve those edits before continuing")
			}
		}
	}
	expected := p.MetaBefore
	if undo {
		expected = p.MetaAfter
	}
	for key, want := range expected {
		if s.config.Metadata[key] != want {
			return errors.New("Labels changed after the installation review. Prepare the installation again")
		}
	}
	return nil
}

func (s *Studio) applyInstallLabels(p Plan, undo bool) error {
	if len(p.MetaAfter) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	expected, target := p.MetaBefore, p.MetaAfter
	if undo {
		expected, target = p.MetaAfter, p.MetaBefore
	}
	for key, want := range expected {
		if s.config.Metadata[key] != want {
			return errors.New("Labels changed after review; the saved labels were kept")
		}
	}
	oldCatalog := s.config.LabelCatalog
	for key, value := range target {
		if value == (Meta{}) {
			delete(s.config.Metadata, key)
		} else {
			s.config.Metadata[key] = value
		}
	}
	if !undo {
		for _, value := range target {
			s.rememberLabels(value)
		}
	}
	if err := s.save(); err != nil {
		s.config.LabelCatalog = oldCatalog
		for key, value := range expected {
			if value == (Meta{}) {
				delete(s.config.Metadata, key)
			} else {
				s.config.Metadata[key] = value
			}
		}
		return err
	}
	return nil
}
