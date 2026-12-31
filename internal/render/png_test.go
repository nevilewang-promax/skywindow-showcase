package render

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"skywindow/design"
	"skywindow/internal/domain"
)

func TestBoardingPass(t *testing.T) {
	data, err := os.ReadFile("../../testdata/scenarios/A1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Now          time.Time
		Observations []domain.Observation
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	a := domain.Aircraft{Details: fixture.Observations[0].Details, Distance: 2.4, Arrow: domain.Ptr(90.)}
	s := domain.Current{GeneratedAt: fixture.Now, Timezone: "Europe/Helsinki", Source: "mock", Mode: "auto", Status: "live", Feed: "ok", Aircraft: &a}
	check := func(name string) []byte {
		t.Helper()
		if s.Aircraft != nil {
			s.Aircraft.FR24URL = domain.FR24URL(s.Aircraft.Callsign, s.Aircraft.FlightNo)
		}
		b := PNG(s)
		im, err := png.Decode(bytes.NewReader(b))
		if err != nil || im.Bounds().Dx() != 758 || im.Bounds().Dy() != 1024 {
			t.Fatalf("%s invalid PNG: %v", name, err)
		}
		if name == "A1" {
			for _, box := range []image.Rectangle{image.Rect(480, 60, 678, 127), image.Rect(52, 190, 309, 310), image.Rect(61, 420, 691, 610), image.Rect(95, 630, 659, 753)} {
				ink := 0
				for y := box.Min.Y; y < box.Max.Y; y++ {
					for x := box.Min.X; x < box.Max.X; x++ {
						if r, _, _, _ := im.At(x, y).RGBA(); r < 0x8000 {
							ink++
						}
					}
				}
				if ink < 500 {
					t.Errorf("missing content in %v", box)
				}
			}
		}
		if dir := os.Getenv("SKYWINDOW_PREVIEWS"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+".png"), b, 0644); err != nil {
				t.Fatal(err)
			}
		}
		return b
	}
	live := check("A1")
	a.FR24URL = nil
	off, err := png.Decode(bytes.NewReader(PNG(s)))
	if err != nil {
		t.Fatal(err)
	}
	for y := 46; y < 196; y++ {
		for x := 550; x < 698; x++ {
			if r, _, _, _ := off.At(x, y).RGBA(); r != 0xffff {
				t.Fatalf("disabled QR left ink at %d,%d", x, y)
			}
		}
	}
	a.FR24URL = domain.FR24URL(a.Callsign, a.FlightNo)
	if heading(&a) != "013°" {
		t.Fatal(heading(&a))
	}
	a.Arrow = nil
	if bytes.Equal(live, PNG(s)) {
		t.Fatal("missing arrow unchanged")
	}
	a.Track = nil
	if heading(&a) != "—" {
		t.Fatal("missing track")
	}
	a.Track = domain.Ptr(359.7)
	if heading(&a) != "000°" {
		t.Fatal("rounding")
	}
	a.Track = domain.Ptr(13.)
	a.Arrow = domain.Ptr(90.)
	s.Status = "stale"
	s.Feed = "offline"
	check("stale")
	s.Feed = "rate_limited"
	check("stale-limited")
	s.Status = "live"
	check("live-limited")
	s.Status = "stale"
	s.Mode = "track"
	s.Feed = "ok"
	check("track-lost")
	s.Mode = "auto"
	s.Status = "last_seen"
	s.Feed = "ok"
	check("last_seen")
	s.Status = "live"
	a.Type = domain.Ptr("B738")
	a.Airline = domain.Ptr("Scandinavian Airlines")
	a.Destination.City = domain.Ptr("Frankfurt am Main")
	a.Distance = 12345.6
	check("long")
	a.Type = nil
	a.Distance = 2.4
	a.Speed = nil
	a.Airline = nil
	a.FlightNo = nil
	a.Origin = nil
	a.Destination = nil
	a.Track = nil
	a.Arrow = nil
	check("missing")
	a.Callsign = nil
	check("unidentified")
	a.Callsign = domain.Ptr("FIH10")
	a.Helicopter = true
	a.Type = domain.Ptr("EC35")
	a.Speed = domain.Ptr(214.)
	a.Altitude = domain.Ptr(412.)
	a.Track = domain.Ptr(328.)
	a.Arrow = domain.Ptr(45.)
	check("helicopter")
	s.Aircraft = nil
	s.Status = "unavailable"
	s.Feed = "offline"
	offline := check("offline")
	s.Feed = "rate_limited"
	limited := check("limited")
	if bytes.Equal(offline, limited) {
		t.Fatal("feed warnings are indistinguishable")
	}
	s.Mode = "track"
	s.Track = &domain.Search{FlightNo: "AY1337"}
	check("track-limited")
	s.Mode = "auto"
	s.Track = nil
	s.Feed = "error"
	check("feed-error")
	s.Feed = "ok"
	s.Status = "idle"
	s.Saver = &domain.Saver{Count: 12, Last: domain.Ptr(fixture.Now.Add(-6 * time.Minute)), Weather: &domain.Weather{Temp: 16, Condition: "Cloudy"}}
	check("idle")
	for _, tc := range []struct {
		condition, scene string
		temp             float64
	}{
		{"Clear", "clear", 21}, {"Cloudy", "cloudy", 16}, {"Overcast", "overcast", 9},
		{"Rain", "rain", 6}, {"Snow", "snow", -8}, {"Fog", "fog", 2},
	} {
		if sky(tc.condition) != tc.scene {
			t.Fatal(tc.condition)
		}
		s.Saver.Weather = &domain.Weather{Condition: tc.condition, Temp: tc.temp}
		check("sky-" + tc.scene)
		if _, ok := tiles.Load("weather/" + tc.scene + ".png"); !ok {
			t.Fatal("missing scene", tc.scene)
		}
	}
	for _, tc := range []struct {
		hour  int
		scene string
	}{{4, "sunrise"}, {22, "sunset"}, {0, "night"}} {
		loc, _ := time.LoadLocation("Europe/Helsinki")
		now := time.Date(2026, 6, 15, tc.hour, 30, 0, 0, loc)
		if windowScene(now, "clear") != tc.scene || windowScene(now, "rain") != "rain" {
			t.Fatal(tc.scene)
		}
		s.GeneratedAt = now.UTC()
		s.Saver.Weather = &domain.Weather{Condition: "Clear", Temp: 14}
		s.Saver.Count = 0
		s.Saver.Last = nil
		check("sky-" + tc.scene)
	}
	s.GeneratedAt = fixture.Now
	s.Saver = &domain.Saver{
		View:    "recent",
		Count:   5,
		Last:    domain.Ptr(fixture.Now.Add(-2 * time.Minute)),
		Weather: &domain.Weather{Temp: 4, Condition: "Overcast", WindSpeed: domain.Ptr(7.3)},
		Recent: []domain.RecentFlight{
			{ID: "a1", FlightNo: domain.Ptr("AY1337"), Airline: domain.Ptr("Finnair"), Origin: domain.Ptr("HEL"), Destination: domain.Ptr("LHR"), Type: domain.Ptr("A321"), MinDistance: 2.4, SeenAt: fixture.Now.Add(-2 * time.Minute)},
			{ID: "a2", FlightNo: domain.Ptr("SK1898"), Airline: domain.Ptr("SAS"), Origin: domain.Ptr("FCO"), Destination: domain.Ptr("ARN"), Type: domain.Ptr("A20N"), MinDistance: 4.1, SeenAt: fixture.Now.Add(-50 * time.Minute)},
			{ID: "a3", Callsign: domain.Ptr("FIH10"), Type: domain.Ptr("EC35"), MinDistance: 1.8, SeenAt: fixture.Now.Add(-90 * time.Minute)},
		},
	}
	recentPNG := check("idle-recent")
	s.Saver.View = "weather"
	if bytes.Equal(recentPNG, PNG(s)) {
		t.Fatal("recent screensaver view identical to weather view")
	}
	s.Saver.View = "recent"
	s.Saver.Weather = nil
	check("idle-recent-noweather")
	s.Saver = &domain.Saver{}
	check("idle-empty")
	s.Saver = nil
	s.Mode = "track"
	s.Track = &domain.Search{FlightNo: "AY1337", Origin: domain.Ptr("HEL")}
	for _, status := range []string{"choose", "waiting", "loading", "not_found", "unavailable"} {
		s.Status = status
		check(status)
	}
}

func TestPositionNotice(t *testing.T) {
	for _, tc := range []struct{ status, mode, feed, want string }{
		{"live", "auto", "ok", ""}, {"live", "auto", "offline", "FEED OFFLINE"},
		{"last_seen", "auto", "ok", "LAST SEEN"}, {"stale", "auto", "offline", "POSITION EXPIRED"},
		{"stale", "track", "ok", "TRACK LOST"}, {"live", "track", "rate_limited", "RATE LIMITED"},
	} {
		if got := positionNotice(domain.Current{Status: tc.status, Mode: tc.mode, Feed: tc.feed}); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}

func TestRelatedAirlines(t *testing.T) {
	data, err := design.Assets.ReadFile("airlines/related.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]relatedAirline
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	for logo, airline := range cfg {
		// Logos are optional. If supplied, reject broken images.
		if data, err := design.Assets.ReadFile("airlines/mono/" + logo + ".png"); err == nil {
			if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
				t.Fatalf("%s: %v", logo, err)
			}
		}
		for _, code := range airline.IATA {
			a := &domain.Aircraft{}
			a.FlightNo = domain.Ptr(code + "123")
			if got := carrierCode(a); got != logo {
				t.Errorf("flight %s123: got %q, want %q", code, got, logo)
			}
		}

	}
	for _, tc := range []struct {
		airline, callsign, flightNo, want string
	}{
		{"Lufthansa City", "", "", "DLH"},
		{"China United Airlines", "", "", "CUA"},
		{"XiamenAir", "", "", "CXA"},
		{"", "CSC123", "", "CSC"},
		{"Lufthansa CityLine", "", "", "DLH"},
		{"", "CLH850", "", "DLH"},
		{"", "VLX123", "", "DLH"},
		{"", "", "VL1234", "DLH"},
		{"KLM Cityhopper", "", "", "KLM"},
		{"", "KLC1234", "", "KLM"},
		{"Norwegian Air Sweden", "", "", "NAX"},
		{"", "NSZ567", "", "NAX"},
		{"SAS Connect", "", "", "SAS"},
		{"", "SZS99", "", "SAS"},
		{"BA CityFlyer", "", "", "BAW"},
		{"", "CFE45", "", "BAW"},
		{"Air France Hop", "", "", "AFR"},
		{"Malta Air", "", "", "RYR"},
		{"J-Air", "", "", "JAL"},
		{"Finnair Norra", "", "", "FIN"},
		{"Finnair (operated by Norra)", "", "", "FIN"},
		{"Nordic Regional Airlines", "FCM123", "", "FIN"},
		{"", "FCM456", "", "FIN"},
	} {
		a := &domain.Aircraft{}
		if tc.airline != "" {
			a.Airline = domain.Ptr(tc.airline)
		}
		if tc.callsign != "" {
			a.Callsign = domain.Ptr(tc.callsign)
		}
		if tc.flightNo != "" {
			a.FlightNo = domain.Ptr(tc.flightNo)
		}
		if got := carrierCode(a); got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc, got, tc.want)
		}
	}
}

func TestRelatedAircraftModels(t *testing.T) {
	data, err := design.Assets.ReadFile("aircraft-related.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg []relatedModel
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, entry := range cfg {
		found := false
		for _, dir := range []string{"aircraft-batch1", "aircraft-batch2", "aircraft-batch3", "aircraft-generic"} {
			if _, err := design.Assets.ReadFile(dir + "/" + entry.Model + ".png"); err == nil {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing aircraft silhouette for %s", entry.Model)
		}
	}
	for _, tc := range []struct{ raw, want string }{
		{"ATR 72-212A", "AT76"},
		{"ATR 72-500", "AT75"},
		{"ATR 72", "AT76"},
		{"ATR 72-600", "AT76"},
		{"AT75", "AT75"},
		{"AT72", "AT76"},
		{"ATR 42-500", "AT76"},
		{"AIRBUS A-330-300", "A333"},
		{"A330-302", "A333"},
		{"A320-251N", "A20N"},
		{"A320-214", "A320"},
		{"A321-251NX", "A21N"},
		{"A321-231", "A321"},
		{"BOEING 737-8AS", "B738"},
		{"BOEING 737-800", "B738"},
		{"BOEING 737-8", "B38M"},
		{"BOEING 737 MAX 8", "B38M"},
		{"ERJ-190-100LR", "E190"},
		{"EMBRAER 195", "E190"},
		{"BD-500-1A11", "BCS3"},
		{"A220-300", "BCS3"},
		{"A350-941", "A359"},
	} {
		if got := modelCode(tc.raw); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestSkyRadarRenderAndSameFrame(t *testing.T) {
	now := time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
	base := func(status string, ps *domain.Pass) domain.Current {
		return domain.Current{
			GeneratedAt: now,
			Timezone:    "Europe/Helsinki",
			Source:      "real",
			Mode:        "auto",
			Status:      status,
			Feed:        "ok",
			Aircraft: &domain.Aircraft{
				Details: domain.Details{
					ID:          "461f01",
					Callsign:    domain.Ptr("FIN1337"),
					FlightNo:    domain.Ptr("AY1337"),
					Airline:     domain.Ptr("Finnair"),
					Origin:      &domain.Airport{Code: "HEL", City: domain.Ptr("Helsinki")},
					Destination: &domain.Airport{Code: "LHR", City: domain.Ptr("London")},
					Type:        domain.Ptr("Airbus A321"),
					Altitude:    domain.Ptr(3280.0),
					Speed:       domain.Ptr(412.0),
					Track:       domain.Ptr(13.0),
					PositionAt:  now.Add(-5 * time.Second),
				},
				Distance: 2.4,
				Arrow:    domain.Ptr(90.0),
				FR24URL:  domain.Ptr("https://fr24.com/FIN1337"),
				Pass:     ps,
			},
		}
	}

	savePreview := func(name string, b []byte) {
		t.Helper()
		im, err := png.Decode(bytes.NewReader(b))
		if err != nil || im.Bounds().Dx() != 758 || im.Bounds().Dy() != 1024 {
			t.Fatalf("%s invalid PNG: %v", name, err)
		}
		if dir := os.Getenv("SKYWINDOW_PREVIEWS"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+".png"), b, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Approaching with ETA & closest distance
	a1 := base("live", &domain.Pass{
		Phase:             "approaching",
		ClosestDistanceKm: domain.Ptr(1.2),
		ClosestAt:         domain.Ptr(now.Add(102 * time.Second)),
		ETASec:            domain.Ptr(102),
		ETALabel:          domain.Ptr("~2 min"),
		MinDistanceKm:     domain.Ptr(2.4),
		BearingDeg:        domain.Ptr(328.0),
		RelativeDeg:       domain.Ptr(45.0),
		RelativeSector:    domain.Ptr("RIGHT FRONT"),
	})
	// Only per-second fields (ETASec, ClosestAt, BearingDeg) change -> SameFrame must be true and PNG identical
	a2 := base("live", &domain.Pass{
		Phase:             "approaching",
		ClosestDistanceKm: domain.Ptr(1.2),
		ClosestAt:         domain.Ptr(now.Add(97 * time.Second)),
		ETASec:            domain.Ptr(97),
		ETALabel:          domain.Ptr("~2 min"),
		MinDistanceKm:     domain.Ptr(2.4),
		BearingDeg:        domain.Ptr(330.0),
		RelativeDeg:       domain.Ptr(45.0),
		RelativeSector:    domain.Ptr("RIGHT FRONT"),
	})
	p1, p2 := PNG(a1), PNG(a2)
	if !SameFrame(a1, a2) {
		t.Fatal("SameFrame should ignore ETASec, ClosestAt, and BearingDeg")
	}
	if !bytes.Equal(p1, p2) {
		t.Fatal("PNG differed when only unrendered Pass fields changed")
	}
	savePreview("radar-approaching", p1)

	// Inbound preview
	inb := base("live", &domain.Pass{
		Phase:             "approaching",
		Inbound:           true,
		ClosestDistanceKm: domain.Ptr(1.5),
		ETALabel:          domain.Ptr("~2 min"),
		RelativeDeg:       domain.Ptr(315.0),
		RelativeSector:    domain.Ptr("LEFT FRONT"),
	})
	if SameFrame(a1, inb) || bytes.Equal(p1, PNG(inb)) {
		t.Fatal("inbound state should differ from normal approaching")
	}
	savePreview("radar-inbound", PNG(inb))

	// Passing
	pass := base("live", &domain.Pass{
		Phase:          "passing",
		ETALabel:       domain.Ptr("NOW"),
		MinDistanceKm:  domain.Ptr(1.2),
		RelativeDeg:    domain.Ptr(0.0),
		RelativeSector: domain.Ptr("FRONT"),
	})
	pass.Aircraft.Distance = 1.2
	if SameFrame(a1, pass) || bytes.Equal(p1, PNG(pass)) {
		t.Fatal("passing state should differ")
	}
	savePreview("radar-passing", PNG(pass))

	// Departing
	dep := base("live", &domain.Pass{
		Phase:          "departing",
		MinDistanceKm:  domain.Ptr(1.2),
		RelativeDeg:    domain.Ptr(135.0),
		RelativeSector: domain.Ptr("RIGHT BACK"),
	})
	if SameFrame(pass, dep) || bytes.Equal(PNG(pass), PNG(dep)) {
		t.Fatal("departing state should differ")
	}
	savePreview("radar-departing", PNG(dep))

	// Last seen with MinDistanceKm
	ls := base("last_seen", &domain.Pass{
		Phase:          "departing",
		MinDistanceKm:  domain.Ptr(1.2),
		RelativeDeg:    domain.Ptr(135.0),
		RelativeSector: domain.Ptr("RIGHT BACK"),
	})
	savePreview("radar-last-seen", PNG(ls))

	// Fallback when Pass is nil
	noPass := base("live", nil)
	if SameFrame(a1, noPass) || bytes.Equal(p1, PNG(noPass)) {
		t.Fatal("nil pass should fall back to original layout")
	}
}
