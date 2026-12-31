package app

import (
	"testing"
	"time"
)

// Drive the public demo without sleeping, live data or a device.
func TestFlybyTour(t *testing.T) {
	start := time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
	s := New(start, "flyby")
	first, _ := s.Read()
	a := first.Aircraft
	if a == nil || a.Pass == nil || a.Pass.Phase != "approaching" || a.Pass.ETASec == nil || *a.Pass.ETASec != 32 {
		t.Fatalf("expected a 32-second approach, got %+v", a)
	}
	for _, step := range []struct {
		sec        int
		status, id string
	}{
		{12, "live", "mock-a"}, {32, "live", "mock-b"},
		{55, "live", "mock-b"}, {60, "last_seen", "mock-b"},
		{121, "idle", ""}, {150, "live", "mock-a"},
	} {
		now := start.Add(time.Duration(step.sec) * time.Second)
		s.Tick(now)
		c, png := s.Read()
		if c.Status != step.status || len(png) == 0 || step.id != "" && (c.Aircraft == nil || c.Aircraft.ID != step.id) {
			t.Fatalf("at %ds: %+v", step.sec, c)
		}
		if step.sec == 55 && s.Report("daily", now).Flights != 2 {
			t.Fatal("expected exactly two sightings")
		}
	}
}
