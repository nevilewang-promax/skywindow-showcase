package app

import (
	"errors"
	"testing"
	"time"

	"skywindow/internal/domain"
	"skywindow/internal/store"
)

func TestSettingsScheduleAndCoverage(t *testing.T) {
	now := time.Now()
	s := New(now, "single")
	s.live = &liveState{hnd: true, lastPoll: now, next: now.Add(time.Minute)}
	before := s.Settings()
	_, err := s.ApplySettings(func(p *store.Preferences) error { p.Radius = 93; return nil })
	if !errors.Is(err, ErrCoverage) || s.Settings() != before {
		t.Fatal("coverage check", err)
	}
	for _, interval := range []int{120, 10} {
		p, err := s.ApplySettings(func(p *store.Preferences) error { p.PollInterval = interval; return nil })
		if err != nil {
			t.Fatal(err)
		}
		due := now.Add(time.Duration(max(60, interval)) * time.Second)
		if s.live.due(due.Add(-time.Millisecond), p.PollInterval) || !s.live.due(due, p.PollInterval) {
			t.Fatal("wrong schedule", interval)
		}
	}
}
func TestSettingsKeepTrack(t *testing.T) {
	now := time.Now()
	s := New(now, "cycle")
	s.Track(now, domain.Search{FlightNo: "AY1337"})
	s.Tick(now)
	c, _ := s.Read()
	_, err := s.ApplySettings(func(p *store.Preferences) error { p.MinDisplay = 5; return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.Tick(now.Add(time.Second))
	updated, _ := s.Read()
	if updated.Status != "choose" || len(updated.Candidates) != 2 || *updated.Candidates[0].FlightID != *c.Candidates[0].FlightID {
		t.Fatal(updated)
	}
}
