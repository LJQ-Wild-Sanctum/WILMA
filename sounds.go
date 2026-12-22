package main

import "errors"

type SoundSettings struct {
	Enabled bool `json:"enabled"`
	Volume  int  `json:"volume"`
}

// Called with s.mu held. A missing setting preserves compatibility with older profiles.
func (s *Studio) soundSettings() SoundSettings {
	if s.config.Sounds == nil {
		return SoundSettings{Enabled: true, Volume: 35}
	}
	return *s.config.Sounds
}

func (s *Studio) setSounds(c *SoundSettings) error {
	if c == nil || c.Volume < 0 || c.Volume > 100 {
		return errors.New("Choose a bell volume between 0 and 100")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.config.Sounds
	copy := *c
	s.config.Sounds = &copy
	if err := s.save(); err != nil {
		s.config.Sounds = old
		return err
	}
	return nil
}
