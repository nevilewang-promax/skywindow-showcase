package app

import (
	"errors"
	"fmt"
	"skywindow/internal/store"
)

var ErrCoverage = errors.New("radius outside data source coverage")

type InvalidSetting string

func (field InvalidSetting) Error() string { return "invalid setting: " + string(field) }

func (s *Service) settings() store.Preferences {
	e := s.engine
	return store.Preferences{Config: e.Config, Policy: e.Policy, Bearing: *e.Home.Bearing}
}
func (s *Service) Settings() store.Preferences {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings()
}

// ApplySettings serializes read/merge/write so concurrent partial updates
// cannot overwrite unrelated fields. No external query is issued here.
func (s *Service) ApplySettings(edit func(*store.Preferences) error) (store.Preferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.settings()
	p := before
	if err := edit(&p); err != nil {
		return before, err
	}
	if field := p.InvalidField(); field != "" {
		return before, InvalidSetting(field)
	}
	if !covered(s.live, s.engine.Home, p.Radius) {
		return before, ErrCoverage
	}
	if p == before {
		return before, nil
	}
	if s.db != nil {
		if err := s.db.SavePreferences(p); err != nil {
			return before, fmt.Errorf("save preferences: %w", err)
		}
	}
	s.engine.Config = p.Config
	s.engine.Policy = p.Policy
	s.engine.Home.Bearing = &p.Bearing
	if p.QR != before.QR && s.current.Aircraft != nil {
		s.publish(s.current.GeneratedAt)
	}
	return p, nil
}
