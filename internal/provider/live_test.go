package provider

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"skywindow/internal/domain"
	"testing"
	"time"
)

func TestRealFrameSpatialSelection(t *testing.T) {
	const payload = `{"now":1700000000,"ac":[
	{"hex":"high","alt_baro":1000,"alt_geom":35000,"lat":0.009,"lon":0,"seen_pos":1},
	{"hex":"low","alt_baro":35000,"alt_geom":3000,"lat":0.027,"lon":0,"seen_pos":1},
	{"hex":"outside","alt_baro":1000,"lat":0.09,"lon":0,"seen_pos":1},
	{"hex":"stale","alt_baro":500,"lat":0.001,"lon":0,"seen_pos":32}
	]}`
	var raw snapshot
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	for _, tc := range []struct {
		name          string
		ref           *float64
		geom          any
		want, ranking string
	}{
		{"complete", domain.Ptr(40.), 3000., "low", "spatial"},
		{"zero reference", domain.Ptr(0.), 3000., "low", "spatial"},
		{"missing home", nil, 3000., "high", "horizontal"},
		{"missing plane", domain.Ptr(40.), nil, "high", "horizontal"},
		{"invalid string", domain.Ptr(40.), "bad", "high", "horizontal"},
		{"invalid number", domain.Ptr(40.), 999999., "high", "horizontal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw.Ac[1].Geom = tc.geom
			f := raw.frame(now)
			e, err := domain.New(domain.Home{Timezone: "UTC", EllipsoidHeight: tc.ref}, domain.Config{Radius: 8, Age: 30})
			if err != nil {
				t.Fatal(err)
			}
			e.Step(f)
			c := e.Current
			if c.Aircraft == nil || c.Aircraft.ID != tc.want || c.Ranking != tc.ranking {
				t.Fatalf("%+v %+v", c, c.Aircraft)
			}
			if c.Ranking == "spatial" && (c.Aircraft.Distance != 3 || *c.Aircraft.Altitude != 10668) {
				t.Fatal("display units changed")
			}
			e.Step(domain.Frame{Feed: "ok", Now: now.Add(time.Second)})
			if e.Current.Ranking != "" {
				t.Fatal("ranking left on empty frame")
			}
		})
	}
}

func TestFrame(t *testing.T) {
	var s snapshot
	err := json.Unmarshal([]byte(`{"now":1700000000000,"ac":[
 {"hex":"ground","alt_baro":"ground","lat":1,"lon":1,"seen_pos":1},
 {"hex":"bad","alt_baro":40,"lat":1,"lon":1},
 {"hex":"abc","flight":"FIH10   ","category":"A7","t":"EC35","alt_baro":1000,"gs":100,"track":0,"lat":1,"lon":1,"seen_pos":1.5}]}`), &s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000002, 0)
	f := s.frame(now)
	if f.Feed != "ok" || len(f.Planes) != 1 {
		t.Fatal(f)
	}
	p := f.Planes[0]
	if !p.Helicopter || *p.Type != "EC35" || *p.Callsign != "FIH10" || *p.Track != 0 || *p.Altitude != 304.8 || math.Abs(*p.Speed-185.2) > 1e-6 || now.Sub(p.PositionAt) != 3500*time.Millisecond {
		t.Fatal(p)
	}
	if s.frame(now.Add(time.Minute)).Feed != "error" {
		t.Fatal("old snapshot accepted")
	}
}
func TestRouteNumber(t *testing.T) {
	var r routeResponse
	if err := json.Unmarshal([]byte(`{"response":{"flightroute":{"callsign":"FIN1337","callsign_icao":"FIN1337","callsign_iata":"EK33M","origin":{"iata_code":"AMD"},"destination":{"iata_code":"DXB"}}}}`), &r); err != nil {
		t.Fatal(err)
	}
	if a := r.route(); a.Number != nil || a.Callsign == nil || *a.Callsign != "FIN1337" || a.From.Code != "AMD" || a.To.Code != "DXB" {
		t.Fatal(a)
	}
	r.Response.Flightroute.Number = "EK539"
	if *r.route().Number != "EK539" {
		t.Fatal("valid number lost")
	}
}

func TestTrackEndpoints(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path)
		now := float64(time.Now().Unix())
		json.NewEncoder(w).Encode(map[string]any{
			"now": now,
			"ac": []map[string]any{{
				"hex": "461e1a", "flight": "FIN1337 ", "alt_baro": 36000, "gs": 450, "track": 240, "lat": 51.5, "lon": -0.1, "seen_pos": 1.0,
			}},
		})
	}))
	defer srv.Close()
	prev := adsbfiBase
	adsbfiBase = srv.URL
	defer func() { adsbfiBase = prev }()

	f, _, _ := TrackByCallsign(srv.Client(), "fin1337")
	if f.Feed != "ok" || len(f.Planes) != 1 || f.Planes[0].ID != "461e1a" {
		t.Fatal(f)
	}
	f, _, _ = TrackByHex(srv.Client(), "461E1A")
	if f.Feed != "ok" || len(f.Planes) != 1 {
		t.Fatal(f)
	}
	if len(seen) != 2 || seen[0] != "/v2/callsign/FIN1337" || seen[1] != "/v2/hex/461e1a" {
		t.Fatal(seen)
	}
}
func TestRetryAfter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Retry-After", "180"); w.WriteHeader(429) }))
	defer srv.Close()
	if status, delay := request(srv.Client(), srv.URL, nil); status != 429 || delay != 3*time.Minute {
		t.Fatal(status, delay)
	}
}
