package httpapi

import (
	"encoding/json"
	"image/png"
	"net/http/httptest"
	"skywindow/internal/app"
	"skywindow/internal/domain"
	"strings"
	"testing"
	"time"
)

func TestDemo(t *testing.T) {
	start := time.Now()
	s := app.New(start, "cycle")
	h := Handler(s, "8080", nil)
	req := func(method, path, data, kind string, code int) domain.Current {
		r := httptest.NewRequest(method, "http://127.0.0.1:8080/"+path, strings.NewReader(data))
		r.Header.Set("Content-Type", kind)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %d: %s", path, w.Code, w.Body.String())
		}
		var c domain.Current
		if path == "display.png" {
			cfg, err := png.DecodeConfig(w.Body)
			if err != nil || cfg.Width != 758 || cfg.Height != 1024 {
				t.Fatal(cfg, err)
			}
		} else if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	read := func() domain.Current { return req("GET", "api/current", "", "", 200) }
	post := func(data string, code int) domain.Current {
		return req("POST", "api/track", data, "application/json", code)
	}
	for _, step := range []struct {
		sec       int
		state, id string
	}{{0, "live", "mock-a"}, {29, "live", "mock-a"}, {30, "live", "mock-b"}, {45, "last_seen", "mock-b"}, {104, "last_seen", "mock-b"}, {105, "idle", ""}, {120, "live", "mock-a"}} {
		s.Tick(start.Add(time.Duration(step.sec) * time.Second))
		c := read()
		if c.Status != step.state || step.id != "" && c.Aircraft.ID != step.id {
			t.Fatal(step, c)
		}
		req("GET", "display.png", "", "", 200)
		if read().Revision != c.Revision {
			t.Fatal("read changed state")
		}
	}
	req("POST", "api/auto", "{}", "text/plain", 415)
	for _, bad := range []string{"null", "{}", `{"flightNo":"AY1337","flightId":"abc"}`, `{"flightNo":"AY1337","departureDate":"2026-02-28"}`} {
		post(bad, 400)
	}
	if read().Mode != "auto" {
		t.Fatal("bad request changed mode")
	}
	search := `{"flightNo":"ay 1337","origin":"HEL"}`
	post(search, 202)
	s.Tick(start)
	c := read()
	if c.Status != "choose" || len(c.Candidates) != 2 {
		t.Fatal(c)
	}
	selectID := `{"flightId":"` + *c.Candidates[1].FlightID + `"}`
	if post(selectID, 202).Status != "waiting" {
		t.Fatal("waiting")
	}
	s.Tick(start)
	if c = read(); c.Status != "live" || c.Aircraft.Distance != 111.2 {
		t.Fatal(c)
	}
	post(search, 202)
	s.Tick(start)
	post(selectID, 409)
	post(`{"flightNo":"XX999"}`, 202)
	s.Tick(start)
	if read().Status != "not_found" {
		t.Fatal("no results")
	}
	post(`{"flightNo":"SK1898"}`, 202)
	s.Tick(start)
	s.Tick(start)
	if read().Status != "live" {
		t.Fatal("unique match")
	}
	post(search, 202)
	req("POST", "api/auto", "{}", "application/json", 200)
	s.Tick(start)
	post(selectID, 409)
	if read().Mode != "auto" {
		t.Fatal("late result")
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/today", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("today status %d: %s", w.Code, w.Body.String())
	}
	var today domain.Today
	if err := json.Unmarshal(w.Body.Bytes(), &today); err != nil || today.Count < 1 || len(today.Aircraft) < 1 {
		t.Fatalf("unexpected today payload: %v %+v", err, today)
	}
}

func TestReportsEndpoint(t *testing.T) {
	s := app.New(time.Now(), "single")
	h := Handler(s, "8080", nil)
	for _, p := range []string{"", "daily", "weekly", "monthly", "bad"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/report?period="+p, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if p == "bad" {
			if w.Code != 400 {
				t.Fatal(w.Code)
			}
			continue
		}
		if p == "" {
			p = "daily"
		}
		var v domain.SkyReport
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Period != p || v.Flights != 1 || v.Peak == nil || v.Lowest == nil {
			t.Fatal(w.Body.String())
		}
	}
}
