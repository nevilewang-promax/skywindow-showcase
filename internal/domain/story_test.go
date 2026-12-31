package domain

import (
	"testing"
	"time"
)

func TestStoryDestinations(t *testing.T) {
	now := time.Date(2026, 1, 1, 20, 45, 0, 0, time.UTC)
	for _, dest := range []*string{nil, Ptr(""), Ptr(" hel "), Ptr("ZZZ")} {
		if s := DestinationStory(RecentFlight{Destination: dest}, now); s != nil {
			t.Fatal(s)
		}
	}
	for k, a := range storyAirports {
		if k == "HEL" {
			continue
		}
		s := DestinationStory(RecentFlight{Origin: Ptr("HEL"), Destination: &k}, now)
		if s == nil || s.DistanceKm <= 0 || s.City != a.city || s.Country == "" || len(s.LocalTime) != 5 {
			t.Fatal(k, s)
		}
		if s.Art == "generic" || s.Art == "" || (s.Landmark == "" || s.Caption == "" || len(s.Caption) > 66) {
			t.Fatal(k, s)
		}
	}
	r := RecentFlight{Origin: Ptr(" hel "), Destination: Ptr("hnd"), FlightNo: Ptr(" ay61 "), Callsign: Ptr("FIN61")}
	s := DestinationStory(r, now)
	if s.Art != "tokyo" || s.LocalDate != "2026-01-02" || s.LocalTime != "05:45" || s.DistanceKm < 7700 || s.DistanceKm > 8000 || s.Flight != "AY61" {
		t.Fatal(s)
	}
	r.Origin = nil
	r.FlightNo = nil
	r.Destination = Ptr("JFK")
	if s = DestinationStory(r, now); s.LocalTime != "15:45" || s.DistanceKm != 0 || s.Flight != "FIN61" {
		t.Fatal(s)
	}
	if s = DestinationStory(r, now.AddDate(0, 6, 0)); s.LocalTime != "16:45" {
		t.Fatal(s)
	}
}

func TestStoryAliases(t *testing.T) {
	for k, v := range map[string]string{"PKX": "PEK", "SAW": "IST", "CRL": "BRU", "WMI": "WAW"} {
		a, b := storyAirports[k], storyAirports[v]
		if a.city != b.city || a.art != b.art || a.zone != b.zone || a.lat == b.lat {
			t.Fatal(k, a, b)
		}
	}
}
func TestMissingAirports(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	d := Daily{Day: "2026-01-01"}
	o := Observation{Details: Details{ID: "one", Callsign: Ptr("TEST1"), PositionAt: now}}
	d.Record(o, 1)
	for _, code := range []string{"HEL", "PKX", "XXX", "UNK", "???", "ZZZ", "123", "AB"} {
		d.Enrich("one", nil, nil, nil, &Airport{Code: code})
		if len(d.MissingAirports(now)) != 0 {
			t.Fatal(code)
		}
	}
	for i := 0; i < 5; i++ {
		d.Enrich("one", nil, nil, nil, &Airport{Code: " sfo "})
		d.Record(o, 1)
	}
	if rows := d.MissingAirports(now); len(rows) != 1 || rows[0].Count != 1 || rows[0].Code != "SFO" {
		t.Fatal(rows)
	}
	d.Enrich("one", nil, nil, nil, &Airport{Code: "CAN"})
	o.Callsign = Ptr("TEST2")
	o.Destination = &Airport{Code: "CAN"}
	d.Record(o, 2)
	o.ID = "two"
	o.Destination = &Airport{Code: "SFO"}
	d.Record(o, 2)
	if rows := d.MissingAirports(now.AddDate(0, 0, 29)); len(rows) != 2 || rows[0].Code != "CAN" || rows[0].Count != 2 || rows[1].Count != 1 {
		t.Fatal(rows)
	}
	if len(d.MissingAirports(now.AddDate(0, 0, 30))) != 0 {
		t.Fatal("expired")
	}
}
