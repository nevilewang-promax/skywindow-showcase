package app

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"skywindow/internal/domain"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for async live track state")
}

func TestLiveTrackResolvePollAndLock(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	hexCallsign := "FIN1337 "

	client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		calls = append(calls, r.URL.Host+r.URL.Path)
		cs := hexCallsign
		mu.Unlock()
		now := float64(time.Now().Unix())
		switch r.URL.Path {
		case "/v0/callsign/AY1337":
			return jsonResp(200, `{"response":{"flightroute":{"callsign":"FIN1337","callsign_icao":"FIN1337","callsign_iata":"AY1337","airline":{"name":"Finnair"},"origin":{"iata_code":"HEL","municipality":"Helsinki"},"destination":{"iata_code":"LHR","municipality":"London"}}}}`), nil
		case "/api/v2/callsign/FIN1337":
			return jsonResp(200, fmt.Sprintf(`{"now":%.1f,"ac":[{"hex":"461e1a","flight":"FIN1337 ","alt_baro":36000,"gs":450,"track":240,"lat":51.5,"lon":-0.1,"seen_pos":1}]}`, now)), nil
		case "/api/v2/hex/461e1a":
			return jsonResp(200, fmt.Sprintf(`{"now":%.1f,"ac":[{"hex":"461e1a","flight":%q,"alt_baro":35000,"gs":440,"track":245,"lat":51.6,"lon":-0.2,"seen_pos":1}]}`, now, cs)), nil
		case "/v0/callsign/XX999":
			return jsonResp(404, `{}`), nil
		case "/api/v2/callsign/XX999":
			return jsonResp(200, fmt.Sprintf(`{"now":%.1f,"ac":[]}`, now)), nil
		default:
			return jsonResp(404, `{}`), nil
		}
	})}

	e, err := domain.New(domain.Home{Lat: 60.3179, Lon: 24.9496, Bearing: domain.Ptr(283.), Timezone: "Europe/Helsinki"}, domain.Config{Radius: 8, Age: 30})
	if err != nil {
		t.Fatal(err)
	}
	e.Current.Source = "real"
	s := &Service{engine: e, start: time.Now(), live: &liveState{client: client, cache: map[string]cachedRoute{}}}

	now := time.Now().UTC()
	c, ok := s.Track(now, domain.Search{FlightNo: "AY1337"})
	if !ok || c.Mode != "track" || c.Status != "loading" || c.Source != "real" {
		t.Fatal(c, ok)
	}
	waitFor(t, func() bool {
		cur, _ := s.Read()
		return cur.Status == "live"
	})
	cur, _ := s.Read()
	if cur.Aircraft == nil || cur.Aircraft.ID != "461e1a" || cur.Aircraft.Origin == nil || cur.Aircraft.Origin.Code != "HEL" || cur.Aircraft.Distance < 1000 {
		t.Fatalf("unexpected live track aircraft: %+v", cur.Aircraft)
	}
	if cur.Aircraft.FR24URL == nil || *cur.Aircraft.FR24URL != "https://fr24.com/FIN1337" {
		t.Fatalf("unexpected fr24Url: %v", cur.Aircraft.FR24URL)
	}

	// Next poll after pollIntervalSec should query /v2/hex/461e1a.
	// If the same airframe changes callsign (different flight), status must become stale.
	mu.Lock()
	hexCallsign = "FIN1338 "
	mu.Unlock()
	s.Tick(time.Now().UTC().Add(15 * time.Second))
	waitFor(t, func() bool {
		cur, _ := s.Read()
		return cur.Status == "stale"
	})

	// Unknown flight -> not_found.
	s.Track(time.Now().UTC(), domain.Search{FlightNo: "XX999"})
	waitFor(t, func() bool {
		cur, _ := s.Read()
		return cur.Status == "not_found"
	})

	// Switching back to Auto preserves Source="real".
	back := s.Auto(time.Now().UTC())
	if back.Mode != "auto" || back.Source != "real" {
		t.Fatalf("auto lost real source: %+v", back)
	}
}

func TestLiveTrackWaitingThenAirborne(t *testing.T) {
	var mu sync.Mutex
	airborne := false

	client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		up := airborne
		mu.Unlock()
		now := float64(time.Now().Unix())
		switch r.URL.Path {
		case "/v0/callsign/SK1898":
			return jsonResp(200, `{"response":{"flightroute":{"callsign":"SAS1898","callsign_icao":"SAS1898","callsign_iata":"SK1898","airline":{"name":"SAS"},"origin":{"iata_code":"FCO","municipality":"Rome"},"destination":{"iata_code":"ARN","municipality":"Stockholm"}}}}`), nil
		case "/api/v2/callsign/SAS1898":
			if !up {
				return jsonResp(200, fmt.Sprintf(`{"now":%.1f,"ac":[]}`, now)), nil
			}
			return jsonResp(200, fmt.Sprintf(`{"now":%.1f,"ac":[{"hex":"4ac8a1","flight":"SAS1898 ","alt_baro":28000,"gs":410,"track":15,"lat":55.0,"lon":15.0,"seen_pos":1}]}`, now)), nil
		default:
			return jsonResp(404, `{}`), nil
		}
	})}

	e, err := domain.New(domain.Home{Lat: 60.3179, Lon: 24.9496, Bearing: domain.Ptr(283.), Timezone: "Europe/Helsinki"}, domain.Config{Radius: 8, Age: 30})
	if err != nil {
		t.Fatal(err)
	}
	e.Current.Source = "real"
	s := &Service{engine: e, start: time.Now(), live: &liveState{client: client, cache: map[string]cachedRoute{}}}

	s.Track(time.Now().UTC(), domain.Search{FlightNo: "SK1898"})
	waitFor(t, func() bool {
		cur, _ := s.Read()
		return cur.Status == "waiting"
	})

	mu.Lock()
	airborne = true
	mu.Unlock()
	s.Tick(time.Now().UTC().Add(15 * time.Second))
	waitFor(t, func() bool {
		cur, _ := s.Read()
		return cur.Status == "live"
	})
	cur, _ := s.Read()
	if cur.Aircraft == nil || cur.Aircraft.ID != "4ac8a1" || cur.Aircraft.Destination.Code != "ARN" {
		t.Fatalf("expected locked aircraft after takeoff: %+v", cur.Aircraft)
	}
}

func TestLiveTrackFirstRequestBackoff(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.Path, "/v0/") {
			return jsonResp(404, "{}"), nil
		}
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			resp := jsonResp(429, "{}")
			resp.Header.Set("Retry-After", "120")
			return resp, nil
		}
		return jsonResp(200, fmt.Sprintf(`{"now":%d,"ac":[{"hex":"461e1a","flight":"FIN3A","alt_baro":36000,"lat":51.5,"lon":-0.1,"seen_pos":1}]}`, time.Now().Unix())), nil
	})}
	e, err := domain.New(domain.Home{Timezone: "UTC"}, domain.Config{Radius: 8, Age: 30})
	if err != nil {
		t.Fatal(err)
	}
	e.Policy.Weather = false
	s := &Service{engine: e, live: &liveState{client: client, cache: map[string]cachedRoute{}}}
	now := time.Now().UTC()
	s.Track(now, domain.Search{FlightNo: "FIN3A"})
	waitFor(t, func() bool { c, _ := s.Read(); return c.Status == "unavailable" })
	s.Tick(now.Add(90 * time.Second))
	s.mu.Lock()
	early := s.live.trackResolving || s.current.Status != "unavailable"
	s.mu.Unlock()
	if early {
		t.Fatal("ignored Retry-After")
	}
	s.Tick(now.Add(121 * time.Second))
	waitFor(t, func() bool { c, _ := s.Read(); return c.Status == "live" })
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Fatal(calls)
	}
}
