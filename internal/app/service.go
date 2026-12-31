package app

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"log"
	"sync"
	"time"

	"skywindow/internal/domain"
	"skywindow/internal/provider"
	"skywindow/internal/render"
	"skywindow/internal/store"
)

// One serialized writer publishes a matching JSON snapshot and PNG.
type Service struct {
	live       *liveState
	mu         sync.Mutex
	engine     *domain.Engine
	start      time.Time
	generation int
	scenario   string
	current    domain.Current
	png        []byte
	pngETag    string
	renders    RenderStats
	db         *store.DB
	retryAt    time.Time
}

// New is for isolated, in-memory tests.
func New(now time.Time, scenario string) *Service {
	s := &Service{engine: provider.Demo(), start: now, scenario: scenario}
	s.Tick(now)
	return s
}

// Persistent restores today's counters before the first simulated frame.
// The caller owns the database connection.
func Persistent(now time.Time, scenario string, db *store.DB, overrides func(*store.Preferences)) (*Service, error) {
	return persistent(now, scenario, db, overrides, provider.Demo(), nil)
}
func persistent(now time.Time, scenario string, db *store.DB, overrides func(*store.Preferences), e *domain.Engine, live *liveState) (*Service, error) {
	p, err := db.Preferences(store.Preferences{Config: e.Config, Bearing: *e.Home.Bearing, Policy: e.Policy})
	if err != nil {
		return nil, err
	}
	if overrides != nil {
		overrides(&p)
	}
	if !covered(live, e.Home, p.Radius) {
		return nil, ErrCoverage
	}
	if err = db.SavePreferences(p); err != nil {
		return nil, err
	}
	e.Config = p.Config
	e.Policy = p.Policy
	e.Home.Bearing = &p.Bearing
	e.Daily, err = db.Load(now.In(e.Loc).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	s := &Service{engine: e, start: now, scenario: scenario, db: db, live: live}
	if live != nil {
		e.Current.Source = "real"
		if live.hnd {
			e.Current.Reference = "HND"
		}
		s.publish(now)
	}
	s.Tick(now)
	return s, nil
}

func (s *Service) persist(now time.Time) {
	if s.db == nil || now.Before(s.retryAt) {
		return
	}
	if err := s.db.Save(s.engine.Daily); err != nil {
		log.Printf("SQLite statistics write failed, retrying in 5s: %v", err)
		s.retryAt = now.Add(5 * time.Second)
	} else {
		s.retryAt = time.Time{}
	}
}
func (s *Service) publish(now time.Time) domain.Current {
	previous := s.current
	s.current = s.engine.Publish(now)
	if len(s.png) > 0 && render.SameFrame(previous, s.current) {
		s.renders.Skipped++
		return s.current
	}
	started := time.Now()
	next := render.PNG(s.current)
	s.renders.Count++
	s.renders.LastMicros = time.Since(started).Microseconds()
	s.renders.TotalMicros += s.renders.LastMicros
	if len(next) == 0 {
		s.png = nil
		s.pngETag = ""
	} else if !bytes.Equal(next, s.png) {
		s.png = next
		sum := sha256.Sum256(next)
		s.pngETag = fmt.Sprintf(`"r%d-%x"`, s.current.Revision, sum[:6])
	}
	return s.current
}
func (s *Service) Read() (domain.Current, []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current, s.png
}
func (s *Service) Today(now time.Time) domain.Today {
	s.mu.Lock()
	defer s.mu.Unlock()
	day := now.In(s.engine.Loc).Format(time.DateOnly)
	if s.engine.Daily.Day != day {
		return domain.Today{Timezone: s.engine.Home.Timezone, Date: day, Aircraft: []domain.RecentFlight{}}
	}
	return domain.Today{
		Timezone: s.engine.Home.Timezone,
		Date:     s.engine.Daily.Day,
		Count:    len(s.engine.Daily.Seen),
		Last:     s.engine.Daily.Last,
		Aircraft: s.engine.Daily.AllRecent(),
	}
}

// Display returns the latest rendered PNG along with its revision-based ETag.
// The ETag only advances when the rendered image bytes actually change, so
// e-ink clients can skip redundant refreshes across unchanged ticks.
func (s *Service) Display() ([]byte, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.png, s.pngETag
}
func (s *Service) Tick(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.live != nil {
		s.tickLive(now.UTC())
		return
	}
	s.advance(now.UTC())
}
func (s *Service) advance(now time.Time) domain.Current {
	s.engine.RollDay(now)
	defer s.persist(now)
	q := s.engine.Current.Track
	if q != nil && q.FlightID == nil {
		if s.engine.Current.Status != "loading" {
			return s.current
		}
		s.engine.Resolve(provider.Matches(*q, s.generation, now))
	} else {
		s.engine.Step(provider.Frame(now, now.Sub(s.start), q, s.scenario))
	}
	return s.publish(now)
}
func (s *Service) Auto(now time.Time) domain.Current {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine.Current.Mode == "auto" {
		return s.current
	}
	s.generation++
	s.engine.Reset(nil)
	s.start = now
	if s.live != nil {
		s.live.track = nil
		s.live.trackCandidates = nil
		s.live.trackResolving = false
		s.live.frame = domain.Frame{}
		s.live.lastPoll = time.Time{}
		out := s.publish(now.UTC())
		s.tickLive(now.UTC())
		return out
	}
	return s.advance(now.UTC())
}
func (s *Service) Track(now time.Time, q domain.Search) (domain.Current, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if q.FlightID != nil {
		for _, c := range s.current.Candidates {
			if *c.FlightID == *q.FlightID {
				s.engine.Reset(&c.Search)
				s.engine.Resolve([]domain.Candidate{c})
				if s.live != nil {
					if target, ok := s.live.trackCandidates[*q.FlightID]; ok {
						cp := target
						s.live.track = &cp
					}
					s.live.trackCandidates = nil
					s.live.frame = domain.Frame{}
					s.live.lastPoll = time.Time{}
					out := s.publish(now.UTC())
					s.tickLive(now.UTC())
					return out, true
				}
				return s.publish(now), true
			}
		}
		return s.current, false
	}
	s.generation++
	s.engine.Reset(&q)
	if s.live != nil {
		s.live.track = nil
		s.live.trackCandidates = nil
		s.live.trackResolving = false
		s.live.frame = domain.Frame{}
		s.live.lastPoll = time.Time{}
		out := s.publish(now.UTC())
		s.startLiveTrackResolve(now.UTC())
		return out, true
	}
	return s.publish(now), true
}

type RenderStats struct {
	Count       uint64 `json:"count"`
	Skipped     uint64 `json:"skipped"`
	LastMicros  int64  `json:"lastMicros"`
	TotalMicros int64  `json:"totalMicros"`
}

func (s *Service) RenderStats() RenderStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.renders
}

func (s *Service) Report(period string, now time.Time) domain.SkyReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.engine.Daily.Report(period, now.In(s.engine.Loc))
}

func (s *Service) MissingAirports(now time.Time) []domain.MissingAirport {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.engine.Daily.MissingAirports(now.In(s.engine.Loc))
}

func (s *Service) SuspectRoutes() []provider.SuspectRoute {
	s.mu.Lock()
	l := s.live
	s.mu.Unlock()
	if l == nil || l.suspects == nil {
		return []provider.SuspectRoute{}
	}
	return l.suspects.List(l.overrides)
}
