package app

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"skywindow/internal/domain"
	"skywindow/internal/store"
)

func TestIndependentWeatherCache(t *testing.T) {
	now := time.Now().UTC()
	s := New(now, "idle")
	s.engine.Current.Source = "real"
	s.live = &liveState{hnd: true, frame: domain.Frame{Feed: "ok", Now: now}, next: now.Add(4 * time.Hour)}
	if r := s.Weather(now); r.Status != "loading" || r.Reference != "HND" || r.Weather != nil {
		t.Fatal(r)
	}
	w := &domain.Weather{Temp: 5, ObservedAt: now, Condition: "Rain", Code: 63}
	s.live.weather.finish(now, w, "ok", 15*time.Minute)
	s.Tick(now)
	c, _ := s.Read()
	if c.Saver.Weather != w || s.Weather(now).Weather != w {
		t.Fatal("idle weather missing")
	}
	s.live.weather.finish(now.Add(15*time.Minute), nil, "offline", 5*time.Minute)
	s.Tick(now.Add(15 * time.Minute))
	c, _ = s.Read()
	r := s.Weather(now.Add(15 * time.Minute))
	if c.Feed != "ok" || c.Saver.Weather != w || r.Status != "offline" || !r.FetchedAt.Equal(now) {
		t.Fatal(c, r)
	}
	s.Tick(now.Add(61 * time.Minute))
	c, _ = s.Read()
	r = s.Weather(now.Add(61 * time.Minute))
	if c.Saver.Weather != nil || r.Weather != nil || r.Status != "stale" {
		t.Fatal("stale data visible")
	}
	_, err := s.ApplySettings(func(p *store.Preferences) error { p.Weather = false; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if r = s.Weather(now); r.Enabled || r.Status != "disabled" || r.Weather != nil || r.NextAttemptAt != nil {
		t.Fatal(r)
	}
}

func TestStoryWeatherCache(t *testing.T) {
	now := time.Now().UTC()
	s := New(now, "idle")
	client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("latitude") != "51.47" {
			t.Error("wrong airport")
		}
		return jsonResp(200, fmt.Sprintf(`{"current_units":{"temperature_2m":"°C"},"current":{"time":%d,"temperature_2m":18,"weather_code":1}}`, now.Unix())), nil
	})}
	s.live = &liveState{client: client}
	st := &domain.Story{Airport: "LHR"}
	s.engine.Current.Saver = &domain.Saver{View: "destination", Story: st}
	s.storyWeather(now)
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.live.cities["LHR"] != nil })
	s.mu.Lock()
	defer s.mu.Unlock()
	s.storyWeather(now.Add(time.Second))
	if st.Weather == nil || st.Weather.Temp != 18 {
		t.Fatal(st)
	}
	s.engine.Policy.Weather = false
	s.engine.Current.Saver.Story = &domain.Story{Airport: "LHR"}
	s.storyWeather(now.Add(2 * time.Second))
	if s.engine.Current.Saver.Story.Weather != nil {
		t.Fatal("disabled weather")
	}
}
