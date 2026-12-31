package domain

import (
	"testing"
	"time"
)

func TestAutoInterval(t *testing.T) {
	e, err := New(Home{Timezone: "Asia/Tokyo"}, Config{Radius: 8, Age: 30})
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	night := day.Add(12 * time.Hour)
	f := Frame{Now: day, Feed: "ok"}
	check := func(now time.Time, want int) {
		t.Helper()
		if got := e.AutoInterval(f, now); got != want {
			t.Fatalf("got %d want %d", got, want)
		}
	}
	check(day, 30)
	check(night, 60)
	f.Planes = []Observation{{Details: Details{ID: "test", PositionAt: day, Speed: Ptr(600.), Track: Ptr(180.)}, Ground: Ptr(false), Lat: Ptr(.18), Lon: Ptr(0.)}}
	check(day, 10)
	check(night, 10)
	p := &f.Planes[0]
	p.Track = Ptr(0.)
	check(day, 30)
	p.Track = Ptr(90.)
	check(day, 30)
	p.Lat = Ptr(.02)
	check(night, 10)
	p.Ground = Ptr(true)
	check(night, 60)
	p.Ground = Ptr(false)
	p.PositionAt = day.Add(-31 * time.Second)
	check(day, 30)
	e.Policy.PollInterval = 90
	check(day, 90)
	e.Policy.PollInterval = 10
	f.Feed = "rate_limited"
	check(night, 10)
}
