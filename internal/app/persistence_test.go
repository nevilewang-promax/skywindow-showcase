package app

import (
	"path/filepath"
	"testing"
	"time"

	"skywindow/internal/domain"
	"skywindow/internal/store"
)

func TestPersistentRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tést", "skywindow.sqlite")
	now := time.Date(2026, 6, 15, 20, 58, 0, 123, time.UTC)
	open := func(at time.Time, scenario string, overrides func(*store.Preferences)) (*Service, *store.DB) {
		db, err := store.Open(path, "mock")
		if err != nil {
			t.Fatal(err)
		}
		s, err := Persistent(at, scenario, db, overrides)
		if err != nil {
			db.Close()
			t.Fatal(err)
		}
		return s, db
	}
	s, db := open(now, "cycle", func(p *store.Preferences) { p.Radius = 18; p.Bearing = 0; p.Age = 40 })
	s.Tick(now.Add(12 * time.Second))
	c, _ := s.Read()
	if c.Aircraft.ID != "mock-a" || *c.Aircraft.Arrow != 13 {
		t.Fatal(c.Aircraft)
	}
	s.Track(now.Add(13*time.Second), domain.Search{FlightNo: "SK1898"})
	s.Tick(now.Add(14 * time.Second))
	s.Tick(now.Add(15 * time.Second))
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, db = open(now.Add(20*time.Second), "idle", nil)
	c, _ = s.Read()
	if c.Mode != "auto" || c.Track != nil || c.Aircraft != nil || c.Saver.Count != 2 || !c.Saver.Last.Equal(now.Add(7*time.Second)) {
		t.Fatalf("restart: %+v %+v", c, c.Saver)
	}
	if s.engine.Config.Radius != 18 || s.engine.Config.Age != 40 || *s.engine.Home.Bearing != 0 {
		t.Fatal("preferences lost")
	}
	s.Track(now.Add(time.Minute), domain.Search{FlightNo: "AY1337"})
	s.Tick(now.Add(61 * time.Second))
	s.Tick(now.Add(2 * time.Minute)) // choose screen at Helsinki midnight
	if len(s.engine.Daily.Seen) != 0 {
		t.Fatal("did not roll day in Track")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, db = open(now.Add(3*time.Minute), "idle", nil)
	defer db.Close()
	c, _ = s.Read()
	if c.Saver.Count != 0 || c.Saver.Last != nil {
		t.Fatal(c.Saver)
	}
}
