package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"skywindow/internal/app"
	"skywindow/internal/budget"
	"strings"
	"testing"
	"time"
)

func TestBudgetAPI(t *testing.T) {
	db, err := budget.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := app.New(time.Now(), "single")
	h := Handler(s, "8083", db)
	run := func(body string, status int, code string) budget.Report {
		t.Helper()
		method := "PATCH"
		if body == "" {
			method = "GET"
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:8083/api/budget", strings.NewReader(body))
		if status != 415 {
			r.Header.Set("Content-Type", "application/json")
		}
		if status == 403 {
			r.Header.Set("Origin", "http://other.invalid")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		if status != 200 {
			if !strings.Contains(w.Body.String(), code) {
				t.Fatal(w.Body.String())
			}
			return budget.Report{}
		}
		var p budget.Report
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || len(p.Sources) != 5 || p.Sources[4].ID != "open-meteo" || p.Sources[4].Limit != 200 {
			t.Fatal(w.Body.String())
		}
		return p
	}
	before := s.Settings()
	run("{}", 403, "forbidden")
	run("{}", 415, "unsupported_media_type")
	for _, bad := range []string{"{}", `{"limits":{}}`, `{"limits":{"adsb.fi":1,"adsb.fi":2}}`, `{"limits":null}`, strings.Repeat(" ", 4096) + "{}"} {
		run(bad, 400, "invalid_request")
	}
	for _, bad := range []string{`{"limits":{"adsb.fi":null}}`, `{"limits":{"adsb.fi":-1}}`, `{"limits":{"adsbdb":1.1}}`, `{"limits":{"adsb.fi":0,"other":3}}`} {
		run(bad, 400, "invalid_budget")
	}
	if p := run("", 200, ""); p.Sources[0].Limit != 10000 || p.Sources[0].Used != 0 {
		t.Fatal(p)
	}
	p := run(`{"limits":{"adsb.fi":0,"adsbdb":45}}`, 200, "")
	if p.Sources[0].Status != "paused" || p.Sources[1].Limit != 45 || s.Settings() != before {
		t.Fatal(p)
	}
	if run("", 200, "").Sources[0].Used != 0 {
		t.Fatal("GET consumed budget")
	}
	db.Close()
	run("", 503, "budget_unavailable")
}
