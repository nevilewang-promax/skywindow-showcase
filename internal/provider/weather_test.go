package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"skywindow/internal/budget"
)

func TestWeatherConversion(t *testing.T) {
	var r weatherResponse
	if err := json.Unmarshal([]byte(`{"current_units":{"temperature_2m":"°C","wind_speed_10m":"m/s"},"current":{"time":1700000000,"temperature_2m":0,"weather_code":0,"wind_speed_10m":0,"wind_direction_10m":360}}`), &r); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1700000000, 0)
	w, status := r.normalize(at)
	if status != "ok" || w.Temp != 0 || w.Condition != "Clear" || *w.WindSpeed != 0 || *w.WindDirection != 0 {
		t.Fatal(w, status)
	}
	if _, status = r.normalize(at.Add(time.Hour + time.Second)); status != "stale" {
		t.Fatal(status)
	}
	if _, status = r.normalize(at.Add(-6 * time.Minute)); status != "error" {
		t.Fatal(status)
	}
	r.Units.Wind = "km/h"
	*r.Current.Code = 73
	w, status = r.normalize(at)
	if status != "ok" || w.Condition != "Snow" || w.WindSpeed != nil {
		t.Fatal(w, status)
	}
	*r.Current.Code = 123
	if w, _ = r.normalize(at); w != nil {
		t.Fatal("unknown code")
	}
	r.Current.Temp = nil
	if w, _ = r.normalize(at); w != nil {
		t.Fatal("missing temperature")
	}
}

type weatherStub func(*http.Request) (*http.Response, error)

func (fn weatherStub) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestWeatherBudgetAndCooldown(t *testing.T) {
	db, err := budget.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	count := 0
	client := Client(db)
	client.Transport = budget.Transport{Budget: db, Base: weatherStub(func(r *http.Request) (*http.Response, error) {
		count++
		if r.URL.Hostname() != "api.open-meteo.com" || r.URL.Query().Get("latitude") != "35.5494" || r.URL.Query().Get("wind_speed_unit") != "ms" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"900"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if _, err := db.Set(map[string]int{"open-meteo": 0}); err != nil {
		t.Fatal(err)
	}
	if _, s, _ := Weather(client, false); s != "rate_limited" || count != 0 {
		t.Fatal(s, count)
	}
	if _, err := db.Set(map[string]int{"open-meteo": 200}); err != nil {
		t.Fatal(err)
	}
	if _, s, d := Weather(client, true); s != "rate_limited" || d != 15*time.Minute || count != 1 {
		t.Fatal(s, d, count)
	}
	if _, s, _ := Weather(client, true); s != "rate_limited" || count != 1 {
		t.Fatal("cooldown ignored")
	}
	p, err := db.Report()
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range p.Sources {
		if src.ID == "open-meteo" {
			if src.Status != "cooldown" || src.Used != 1 {
				t.Fatal(src)
			}
		} else if src.Used != 0 {
			t.Fatal("unrelated budget changed")
		}
	}
}
