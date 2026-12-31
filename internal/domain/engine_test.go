package domain

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func sample(t *testing.T) (*Engine, Frame) {
	b, err := os.ReadFile("../../testdata/scenarios/A1.json")
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Frame
		Home   Home
		Config Config
	}
	if err = json.Unmarshal(b, &data); err != nil {
		t.Fatal(err)
	}
	e, err := New(data.Home, data.Config)
	if err != nil {
		t.Fatal(err)
	}
	return e, data.Frame
}
func TestHorizontalRadius(t *testing.T) {
	e, f := sample(t)
	if DefaultRadiusKm != 8 || e.Config.Radius != DefaultRadiusKm {
		t.Fatal(e.Config.Radius)
	}
	high := f.Planes[0]
	high.Lat, high.Height, high.Altitude = Ptr(.0719), Ptr(12000.), Ptr(12000.)
	outside := high
	outside.ID, outside.Lat, outside.Height, outside.Altitude = "outside", Ptr(.072), Ptr(200.), Ptr(200.)
	f.Planes = []Observation{outside, high}
	e.Step(f)
	if e.Current.Aircraft == nil || e.Current.Aircraft.ID != high.ID || len(e.Daily.Seen) != 1 {
		t.Fatal("expected only the high aircraft just inside 8 km")
	}
}

func TestCustomSwitchPolicy(t *testing.T) {
	p := Policy{MinDisplay: 5, SwitchPercent: 50}
	list := []target{{plane: Observation{Details: Details{ID: "a"}}, distance: 6}, {plane: Observation{Details: Details{ID: "b"}}, distance: 3}}
	if p.pick(list, "a", 4*time.Second).plane.ID != "a" || p.pick(list, "a", 5*time.Second).plane.ID != "b" {
		t.Fatal("hold duration")
	}
	list[1].distance = 3.1
	if p.pick(list, "a", 6*time.Second).plane.ID != "a" {
		t.Fatal("switch threshold")
	}
}

func TestEllipsoidReferenceAndSwitch(t *testing.T) {
	e, f := sample(t)
	e.Home.EllipsoidHeight = Ptr(200.)
	a := f.Planes[0]
	a.Height = nil
	a.EllipsoidHeight = Ptr(1200.)
	a.Lat = Ptr(0.)
	b := a
	b.ID = "other"
	b.EllipsoidHeight = Ptr(1000.)
	if got := e.Home.relativeHeight(b); got == nil || *got != 800 {
		t.Fatal("wrong vertical reference")
	}
	f.Planes = []Observation{a}
	e.Step(f)
	start := f.Now
	for _, sec := range []int{29, 30} {
		f.Now = start.Add(time.Duration(sec) * time.Second)
		a.PositionAt, b.PositionAt = f.Now, f.Now
		f.Planes = []Observation{a, b}
		e.Step(f)
		if e.Current.Ranking != "spatial" || (e.Current.Aircraft.ID == b.ID) != (sec == 30) {
			t.Fatal(sec, e.Current)
		}
	}
}

func TestSelection(t *testing.T) {
	e, f := sample(t)
	a := f.Planes[0]
	e.Step(f)
	if p := e.Current.Aircraft; p.Distance != 2.4 || *p.Arrow != 90 {
		t.Fatal(p)
	}
	b := a
	b.ID = "b"
	b.Lat = Ptr(.0100)
	for _, order := range [][]Observation{{a, b}, {b, a}} {
		e.Reset(nil)
		f.Planes = order
		e.Step(f)
		if e.Current.Aircraft.Distance != 1.1 {
			t.Fatal("nearest")
		}
	}
	bad := b
	bad.Ground = Ptr(true)
	missing := b
	missing.Lat = nil
	old := b
	old.PositionAt = f.Now.Add(-31 * time.Second)
	f.Planes = []Observation{bad, missing, old, a}
	e.Step(f)
	if e.Current.Aircraft.ID != a.ID {
		t.Fatal("invalid position or ground")
	}
	a.Lat = Ptr(.009)
	a.Height = Ptr(10000.)
	b.Lat = Ptr(.027)
	b.Height = Ptr(1000.)
	for _, id := range []string{"b", a.ID} {
		e.Reset(nil)
		f.Planes = []Observation{a, b}
		e.Step(f)
		if e.Current.Aircraft.ID != id {
			t.Fatal("altitude fallback", id)
		}
		b.Height = nil
	}
	for _, tc := range []struct {
		age  int
		d    float64
		want string
	}{{29, 2, "a"}, {30, 4.75, "a"}, {31, 4.01, "a"}, {32, 4, "b"}} {
		a.ID = "a"
		got := DefaultPolicy().pick([]target{{plane: a, distance: 5}, {plane: b, distance: tc.d}}, "a", time.Duration(tc.age)*time.Second)
		if got.plane.ID != tc.want {
			t.Fatal(tc)
		}
	}
}
func TestHeading(t *testing.T) {
	e, f := sample(t)
	for track, arrow := range map[float64]float64{283: 0, 13: 90, 103: 180, 193: 270, 0: 77} {
		f.Planes[0].Track = &track
		e.Step(f)
		if *e.Current.Aircraft.Arrow != arrow {
			t.Fatal(track)
		}
	}
	e.Home.Bearing = nil
	e.Step(f)
	if e.Current.Aircraft.Arrow != nil || e.Current.Aircraft.Track == nil {
		t.Fatal("missing bearing")
	}
	f.Planes[0].Track = nil
	e.Step(f)
	if e.Current.Aircraft.Arrow != nil || e.Current.Aircraft.Track != nil {
		t.Fatal("missing track")
	}
}
func TestFeedAndRetention(t *testing.T) {
	e, f := sample(t)
	now := f.Now
	b := f.Planes[0]
	b.ID = "b"
	b.Lat = Ptr(.063)
	f.Planes = append(f.Planes, b)
	e.Step(f)
	f.Now = now.Add(10 * time.Second)
	f.Planes = []Observation{b}
	e.Step(f)
	if e.Current.Aircraft.ID != "b" {
		t.Fatal("lost target should bypass hold")
	}
	f.Feed = "offline"
	f.Now = now.Add(26 * time.Second)
	e.Step(f)
	if e.Current.Status != "stale" {
		t.Fatal(e.Current)
	}
	f.Feed = "ok"
	f.Planes[0].PositionAt = f.Now
	e.Step(f)
	if e.Current.Status != "live" {
		t.Fatal(e.Current)
	}
	f.Planes = nil
	for _, sec := range []int{0, 30, 59, 60} {
		f.Now = now.Add(time.Duration(26+sec) * time.Second)
		e.Step(f)
		if sec < 60 && e.Current.Status != "last_seen" {
			t.Fatal(sec, e.Current)
		}
	}
	if e.Current.Status != "idle" || e.Current.Saver.Count != 2 {
		t.Fatal(e.Current)
	}
	f.Now = now.Add(12 * time.Hour)
	e.Step(f)
	if e.Current.Saver.Count != 0 || e.Current.Saver.Last != nil {
		t.Fatal("midnight in Helsinki")
	}
	f.Feed = "rate_limited"
	e.Step(f)
	if e.Current.Status != "unavailable" {
		t.Fatal(e.Current)
	}
}
func TestTrackIdentity(t *testing.T) {
	e, f := sample(t)
	e.Reset(&Search{FlightID: Ptr("flight-1")})
	f.Planes[0].Lat = Ptr(1.)
	f.Planes[0].FlightID = "flight-1"
	e.Step(f)
	if e.Current.Aircraft.Distance != 111.2 {
		t.Fatal("track radius")
	}
	f.Now = f.Now.Add(24 * time.Hour)
	f.Planes[0].PositionAt = f.Now
	f.Planes[0].FlightID = "flight-2"
	e.Step(f)
	if e.Current.Status != "stale" || e.Current.Aircraft.PositionAt.Equal(f.Now) {
		t.Fatal("flight changed")
	}
}

func TestFR24URL(t *testing.T) {
	if got := FR24URL(Ptr(" fin3a "), Ptr("AY1337")); got == nil || *got != "https://fr24.com/FIN3A" {
		t.Fatal("callsign priority", got)
	}
	if got := FR24URL(Ptr("---"), Ptr("ay-1337")); got == nil || *got != "https://fr24.com/AY1337" {
		t.Fatal("flightNo fallback", got)
	}
	if got := FR24URL(nil, nil); got != nil {
		t.Fatal("expected nil", *got)
	}
	e, f := sample(t)
	f.Planes[0].Callsign = Ptr("FIN3A")
	e.Step(f)
	if e.Current.Aircraft.FR24URL == nil || *e.Current.Aircraft.FR24URL != "https://fr24.com/FIN3A" {
		t.Fatal("expected fr24Url", e.Current.Aircraft.FR24URL)
	}
	// Toggle QR off while in last_seen; must not mutate previously published Aircraft.
	prev := e.Current.Aircraft
	e.Policy.QR = false
	f.Planes = nil
	f.Now = f.Now.Add(5 * time.Second)
	e.Step(f)
	if e.Current.Status != "last_seen" || e.Current.Aircraft.FR24URL != nil {
		t.Fatal("expected nil fr24Url when qrEnabled=false", e.Current.Aircraft.FR24URL)
	}
	if prev.FR24URL == nil || *prev.FR24URL != "https://fr24.com/FIN3A" {
		t.Fatal("previous snapshot mutated")
	}
}

func TestSaverRecentAlternation(t *testing.T) {
	e, f := sample(t)
	// Start with an empty sky at an odd minute -> must stay "weather" when recent is empty.
	oddMin := time.Date(2026, 6, 15, 9, 1, 0, 0, time.UTC)
	e.Step(Frame{Now: oddMin, Feed: "ok"})
	if e.Current.Status != "idle" || e.Current.Saver.View != "weather" || e.Current.Saver.Recent == nil || len(e.Current.Saver.Recent) != 0 {
		t.Fatalf("empty recent should stay weather: %+v", e.Current.Saver)
	}

	// Observe two aircraft at different times; enrich one with route info.
	f.Now = oddMin.Add(10 * time.Second)
	a := f.Planes[0]
	a.ID = "hex-a"
	a.Callsign = Ptr("FIN101")
	a.PositionAt = f.Now
	b := f.Planes[0]
	b.ID = "hex-b"
	b.Callsign = Ptr("DLH850")
	b.PositionAt = f.Now.Add(5 * time.Second)
	f.Planes = []Observation{a}
	e.Step(f)
	e.Daily.Enrich("hex-a", Ptr("Finnair"), Ptr("AY101"), &Airport{Code: "HEL"}, &Airport{Code: "LHR"})

	f.Now = f.Now.Add(5 * time.Second)
	f.Planes = []Observation{b}
	e.Step(f)

	// Start at a full three-view cycle boundary.
	e.Policy.LastSeen = 0
	evenMin := time.Date(2026, 6, 15, 9, 3, 0, 0, time.UTC)
	e.Step(Frame{Now: evenMin, Feed: "ok"})
	if e.Current.Status != "idle" || e.Current.Saver.View != "weather" || len(e.Current.Saver.Recent) != 2 {
		t.Fatalf("even minute should be weather: %+v", e.Current.Saver)
	}
	if e.Current.Saver.Recent[0].ID != "hex-b" || e.Current.Saver.Recent[1].ID != "hex-a" {
		t.Fatalf("recent should be newest first: %+v", e.Current.Saver.Recent)
	}
	if *e.Current.Saver.Recent[1].FlightNo != "AY101" || *e.Current.Saver.Recent[1].Origin != "HEL" || *e.Current.Saver.Recent[1].Destination != "LHR" {
		t.Fatalf("enriched route missing: %+v", e.Current.Saver.Recent[1])
	}

	nextOdd := evenMin.Add(time.Minute)
	e.Step(Frame{Now: nextOdd, Feed: "ok"})
	if e.Current.Saver.View != "recent" {
		t.Fatalf("odd minute should be recent: %+v", e.Current.Saver)
	}
}
