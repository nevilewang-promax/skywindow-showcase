package app

import (
	"time"

	"skywindow/internal/domain"
	"skywindow/internal/provider"
)

type WeatherReport struct {
	Enabled       bool            `json:"enabled"`
	Source        string          `json:"source"`
	Reference     string          `json:"reference"`
	Timezone      string          `json:"timezone"`
	Status        string          `json:"status"`
	FetchedAt     *time.Time      `json:"fetchedAt"`
	NextAttemptAt *time.Time      `json:"nextAttemptAt"`
	Weather       *domain.Weather `json:"weather"`
}

type weatherCache struct {
	entry         *domain.Weather
	fetched, next time.Time
	status        string
	fetching      bool
}

func (c *weatherCache) finish(now time.Time, w *domain.Weather, status string, delay time.Duration) {
	c.fetching = false
	c.next = now.Add(delay)
	c.status = status
	if w != nil {
		c.entry = w
		c.fetched = now
	}
}

func (c *weatherCache) current(now time.Time) *domain.Weather {
	if c.entry == nil || now.Sub(c.entry.ObservedAt) > provider.WeatherTTL || c.entry.ObservedAt.After(now.Add(5*time.Minute)) {
		return nil
	}
	return c.entry
}

// Caller holds Service.mu. Scheduling is independent of aircraft feed state.
func (s *Service) tickWeather(now time.Time) {
	l := s.live
	c := &l.weather
	if !s.engine.Policy.Weather || l.client == nil || c.fetching || now.Before(c.next) {
		return
	}
	c.fetching = true
	go func() {
		w, status, delay := provider.Weather(l.client, l.hnd)
		s.mu.Lock()
		defer s.mu.Unlock()
		c.finish(time.Now().UTC(), w, status, delay)
	}()
}

// Weather is a cache-only read, even when called outside the screensaver.
func (s *Service) Weather(now time.Time) WeatherReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	now = now.UTC()
	r := WeatherReport{Enabled: s.engine.Policy.Weather, Timezone: s.engine.Home.Timezone, Status: "disabled", Source: "mock", Reference: "DEMO"}
	if s.live != nil {
		r.Source = "open-meteo"
		r.Reference = "HEL"
		if s.live.hnd {
			r.Reference = "HND"
		}
	}
	if !r.Enabled {
		return r
	}
	if s.live == nil {
		r.Status = "ok"
		r.Weather = provider.DemoWeather(s.current.GeneratedAt)
		return r
	}
	c := s.live.weather
	r.Status = c.status
	r.Weather = c.current(now)
	if !c.fetched.IsZero() {
		r.FetchedAt = &c.fetched
	}
	if !c.fetching && !c.next.IsZero() {
		r.NextAttemptAt = &c.next
	}
	if c.status == "" {
		r.Status = "loading"
	} else if c.entry != nil && r.Weather == nil {
		r.Status = "stale"
	}
	return r
}

// Attach weather only to a newly constructed story, never mutate a published one.
func (s *Service) storyWeather(now time.Time) {
	v := s.engine.Current.Saver
	l := s.live
	if v == nil || v.Story == nil || !s.engine.Policy.Weather || l.client == nil {
		return
	}
	code := v.Story.Airport
	if w := l.cities[code]; w != nil && now.Sub(w.ObservedAt) < provider.WeatherTTL {
		v.Story.Weather = w
		return
	}
	if now.Before(l.nextCity) || l.weather.fetching {
		return
	}
	l.nextCity = now.Add(20 * time.Minute)
	go func() {
		w, status, delay := provider.StoryWeather(l.client, code)
		s.mu.Lock()
		defer s.mu.Unlock()
		if status == "rate_limited" {
			l.nextCity = time.Now().Add(max(20*time.Minute, delay))
		}
		if w != nil {
			if l.cities == nil {
				l.cities = map[string]*domain.Weather{}
			}
			l.cities[code] = w
		}
	}()
}
