package app

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"skywindow/internal/domain"
	"skywindow/internal/provider"
)

func TestRealCacheAndExpiry(t *testing.T) {
	now := time.Unix(1700000000, 0)
	e, err := domain.New(domain.Home{Timezone: "UTC"}, domain.Config{Radius: 15, Age: 30})
	if err != nil {
		t.Fatal(err)
	}
	e.Current.Source = "real"
	p := domain.Observation{Details: domain.Details{ID: "abc", Callsign: domain.Ptr("TEST1"), PositionAt: now}, Ground: domain.Ptr(false), Lat: domain.Ptr(0.), Lon: domain.Ptr(0.)}
	l := &liveState{next: now.Add(time.Hour), frame: domain.Frame{Feed: "ok", Now: now, Planes: []domain.Observation{p}}, cache: map[string]cachedRoute{"TEST1": {provider.Route{Number: domain.Ptr("AB123")}, now.Add(time.Hour)}}}
	s := &Service{engine: e, live: l}
	s.Tick(now)
	c, b := s.Read()
	if c.Status != "live" || c.Source != "real" || *c.Aircraft.FlightNo != "AB123" || len(b) == 0 {
		t.Fatal(c)
	}
	l.frame = domain.Frame{Now: now, Feed: "rate_limited"}
	s.Tick(now.Add(31 * time.Second))
	if s.current.Status != "stale" || c.Status != "live" {
		t.Fatal(s.current)
	}
	l.frame = domain.Frame{Now: now, Feed: "ok"}
	s.Tick(now.Add(32 * time.Second))
	s.Tick(now.Add(93 * time.Second))
	if s.current.Status != "idle" || s.current.Saver.Count != 1 {
		t.Fatal(s.current)
	}
}

func TestAutoIdlePolling(t *testing.T) {
	for _, tc := range []struct{ hour, interval int }{{12, 30}, {1, 60}} {
		now := time.Date(2026, 1, 1, tc.hour, 0, 0, 0, time.UTC)
		e, err := domain.New(domain.Home{Timezone: "UTC"}, domain.Config{Radius: 8, Age: 30})
		if err != nil {
			t.Fatal(err)
		}
		e.Policy.Weather = false
		sent := make(chan string, 1)
		client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
			sent <- r.URL.Path
			return jsonResp(200, fmt.Sprintf(`{"now":%d,"ac":[]}`, time.Now().Unix())), nil
		})}
		l := &liveState{client: client, lastPoll: now, frame: domain.Frame{Feed: "ok", Now: now}}
		s := &Service{engine: e, live: l}
		due := now.Add(time.Duration(tc.interval) * time.Second)
		s.Tick(due.Add(-time.Second))
		if l.lastPoll != now {
			t.Fatal("early poll", tc)
		}
		s.Tick(due)
		select {
		case <-sent:
		case <-time.After(2 * time.Second):
			t.Fatal("no poll", tc)
		}
		waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !l.fetching })
	}
}

func TestImplausibleRouteRejectedAndOverridden(t *testing.T) {
	now := time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC)
	e, err := domain.New(domain.Home{Lat: 60.3179, Lon: 24.9496, Bearing: domain.Ptr(283.), Timezone: "Europe/Helsinki"}, domain.Config{Radius: 15, Age: 30})
	if err != nil {
		t.Fatal(err)
	}
	e.Current.Source = "real"
	e.Policy.Weather = false
	p := domain.Observation{
		Details: domain.Details{
			ID:         "780123",
			Callsign:   domain.Ptr("CSN8172"),
			Type:       domain.Ptr("BOEING 787-9 Dreamliner"),
			Altitude:   domain.Ptr(1052.0),
			PositionAt: now,
		},
		Ground: domain.Ptr(false),
		Lat:    domain.Ptr(60.32),
		Lon:    domain.Ptr(24.95),
	}
	badRoute := provider.Route{
		Callsign:  domain.Ptr("CSN8172"),
		Airline:   domain.Ptr("China Southern Airlines"),
		Number:    domain.Ptr("CZ8172"),
		From:      &domain.Airport{Code: "ICN", City: domain.Ptr("Seoul")},
		To:        &domain.Airport{Code: "CGQ", City: domain.Ptr("Changchun")},
		FromCoord: &provider.GeoPoint{Lat: 37.4602, Lon: 126.4407},
		ToCoord:   &provider.GeoPoint{Lat: 43.9962, Lon: 125.6850},
	}
	dir := t.TempDir()
	l := &liveState{
		next:     now.Add(time.Hour),
		frame:    domain.Frame{Feed: "ok", Now: now, Planes: []domain.Observation{p}},
		cache:    map[string]cachedRoute{"CSN8172": {badRoute, now.Add(time.Hour)}},
		suspects: provider.NewSuspectStore(filepath.Join(dir, "suspect-routes.json")),
	}
	s := &Service{engine: e, live: l}
	s.Tick(now)

	cur, _ := s.Read()
	if cur.Aircraft == nil || cur.Aircraft.Origin != nil || cur.Aircraft.Destination != nil || cur.Aircraft.FlightNo != nil {
		t.Fatalf("implausible route should be stripped, got %+v", cur.Aircraft)
	}
	if cur.Aircraft.Airline == nil || *cur.Aircraft.Airline != "China Southern Airlines" {
		t.Fatalf("airline should be preserved, got %+v", cur.Aircraft)
	}
	suspects := s.SuspectRoutes()
	if len(suspects) != 1 || suspects[0].Callsign != "CSN8172" || suspects[0].ADSBDBFrom != "ICN" {
		t.Fatalf("expected CSN8172 in suspect routes, got %+v", suspects)
	}

	// Now attach route override and verify it replaces the bad route cleanly.
	ovPath := filepath.Join(dir, "route-overrides.json")
	if err := os.WriteFile(ovPath, []byte(`{"CSN8172":{"airline":"China Southern Airlines","number":"CZ8172","from":{"code":"HEL","city":"Helsinki"},"to":{"code":"PKX","city":"Beijing"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	l.overrides = provider.NewRouteOverrides(ovPath)
	s.Tick(now.Add(time.Second))

	cur, _ = s.Read()
	if cur.Aircraft == nil || cur.Aircraft.Origin == nil || cur.Aircraft.Origin.Code != "HEL" || cur.Aircraft.Destination == nil || cur.Aircraft.Destination.Code != "PKX" || cur.Aircraft.FlightNo == nil || *cur.Aircraft.FlightNo != "CZ8172" {
		t.Fatalf("expected override route HEL->PKX, got %+v", cur.Aircraft)
	}
	if len(s.SuspectRoutes()) != 0 {
		t.Fatalf("expected suspect list to hide overridden callsign, got %+v", s.SuspectRoutes())
	}
}
