package app

import (
	"net/http"
	"path/filepath"
	"skywindow/internal/budget"
	"skywindow/internal/domain"
	"skywindow/internal/provider"
	"skywindow/internal/store"
	"strings"
	"time"
)

func covered(l *liveState, h domain.Home, radius float64) bool {
	if l == nil {
		return true
	}
	if l.hnd {
		return radius <= 92.6
	}
	return h.WithinHEL(radius)
}

type cachedRoute struct {
	r       provider.Route
	expires time.Time
}
type trackTarget struct {
	flightID string
	hex      string
	callsign string
	route    provider.Route
}
type liveState struct {
	cities                      map[string]*domain.Weather
	nextCity                    time.Time
	weather                     weatherCache
	client                      *http.Client
	hnd                         bool
	frame                       domain.Frame
	next, lookupAfter, lastPoll time.Time
	fetching, looking           bool
	cache                       map[string]cachedRoute
	overrides                   *provider.RouteOverrides
	suspects                    *provider.SuspectStore
	track                       *trackTarget
	trackCandidates             map[string]trackTarget
	trackResolving              bool
}

func Live(now time.Time, db *store.DB, override func(*store.Preferences), hnd bool, budgets *budget.DB, dataDir string) (*Service, error) {
	// RJTT AD 2.2: elevation 21 ft + geoid undulation 117.6 ft.
	h := domain.Home{Lat: 35.5494, Lon: 139.7798, Bearing: domain.Ptr(0.), Timezone: "Asia/Tokyo", EllipsoidHeight: domain.Ptr((21 + 117.6) * 0.3048)}
	if !hnd {
		var err error
		h, err = provider.Home("home.local.json")
		if err != nil {
			return nil, err
		}
	}
	radius := domain.DefaultRadiusKm
	if hnd {
		radius = 15 // Keep the independent Haneda preview unchanged.
	}
	e, err := domain.New(h, domain.Config{Radius: radius, Age: 30})
	if err != nil {
		return nil, err
	}
	ls := &liveState{
		client:   provider.Client(budgets),
		hnd:      hnd,
		cache:    make(map[string]cachedRoute),
		suspects: provider.NewSuspectStore(""),
	}
	if dataDir != "" && !hnd {
		ls.overrides = provider.NewRouteOverrides(filepath.Join(dataDir, "route-overrides.json"))
		ls.suspects = provider.NewSuspectStore(filepath.Join(dataDir, "suspect-routes.json"))
	}
	return persistent(now, "", db, override, e, ls)
}

// All state changes run under Service.mu. Neither HTTP request holds the lock.
func (s *Service) tickLive(now time.Time) {
	l := s.live
	s.tickWeather(now)
	if s.engine.Current.Mode == "track" {
		s.tickLiveTrack(now)
		return
	}
	if !l.fetching && l.due(now, s.engine.Policy.PollInterval) && l.due(now, s.engine.AutoInterval(l.frame, now)) {
		l.fetching = true
		l.lastPoll = now
		gen := s.generation
		go func() {
			f, wait, blocked := provider.Positions(l.client, l.hnd)
			s.mu.Lock()
			defer s.mu.Unlock()
			l.fetching = false
			if gen != s.generation {
				return
			}
			l.next = f.Now.Add(wait)
			if blocked {
				l.lastPoll = time.Time{}
				// A brief collision with another instance is not an outage.
				if wait <= time.Second && l.frame.Feed == "ok" {
					return
				}
			}
			l.frame = f
			s.updateLive(time.Now().UTC())
		}()
	}
	if !l.frame.Now.IsZero() {
		s.updateLive(now)
	}
}
func (l *liveState) due(now time.Time, interval int) bool {
	return !now.Before(l.next) && !now.Before(l.lastPoll.Add(time.Duration(interval)*time.Second))
}
func (s *Service) updateLive(now time.Time) {
	l := s.live
	f := l.frame
	f.Now = now
	f.Weather = l.weather.current(now)
	s.engine.Step(f)
	s.storyWeather(now)
	a := s.engine.Current.Aircraft
	if a != nil && a.Callsign != nil {
		call := *a.Callsign
		if r, ok := l.overrides.Lookup(call); ok {
			copy := *a
			copy.Airline, copy.FlightNo = r.Airline, r.Number
			copy.Origin, copy.Destination = r.From, r.To
			s.engine.Current.Aircraft = &copy
			if rec, ok := s.engine.Daily.Recent[a.ID]; ok && rec.Callsign != nil && *rec.Callsign == call {
				s.engine.Daily.Enrich(a.ID, r.Airline, r.Number, r.From, r.To)
			}
		} else if hit, ok := l.cache[call]; ok && now.Before(hit.expires) {
			r := s.sanitizeRoute(now, call, hit.r, a)
			copy := *a
			copy.Airline, copy.FlightNo = r.Airline, r.Number
			copy.Origin, copy.Destination = r.From, r.To
			s.engine.Current.Aircraft = &copy
			if rec, ok := s.engine.Daily.Recent[a.ID]; ok && rec.Callsign != nil && *rec.Callsign == call {
				s.engine.Daily.Enrich(a.ID, r.Airline, r.Number, r.From, r.To)
			}
		} else if s.engine.Current.Status == "live" && !l.looking && !now.Before(l.lookupAfter) {
			l.looking = true
			id, day := a.ID, s.engine.Daily.Day
			lat, lon, alt := s.aircraftPos(a)
			acType := a.Type
			go func() {
				r, ttl, wait := provider.Lookup(l.client, call)
				s.mu.Lock()
				defer s.mu.Unlock()
				now := time.Now().UTC()
				l.looking = false
				l.lookupAfter = now.Add(max(wait, 2*time.Second))
				for k, v := range l.cache {
					if !now.Before(v.expires) {
						delete(l.cache, k)
					}
				}
				if ttl > 0 {
					l.cache[call] = cachedRoute{r, now.Add(ttl)}
					// Preserve a late route lookup even if the display has already entered idle.
					enriched := s.sanitizeRouteAt(now, call, r, acType, lat, lon, alt)
					daily := &s.engine.Daily
					if prev, ok := daily.Recent[id]; ok && daily.Day == day && prev.Callsign != nil && *prev.Callsign == call {
						daily.Enrich(id, enriched.Airline, enriched.Number, enriched.From, enriched.To)
					}
				}
				if s.engine.Current.Mode == "auto" {
					s.updateLive(now)
				}
			}()
		}
	}
	s.persist(now)
	s.publish(now)
}

func hasRoute(r provider.Route) bool {
	return r.Callsign != nil || r.From != nil || r.To != nil || r.Airline != nil || r.Number != nil
}

func normCode(p *string) string {
	if p == nil {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(*p))
}

func trackCandidate(q domain.Search, flightID string, r provider.Route, at time.Time) domain.Candidate {
	search := q
	search.FlightID = domain.Ptr(flightID)
	if r.From != nil {
		search.Origin = domain.Ptr(r.From.Code)
	}
	dest := ""
	if r.To != nil {
		dest = r.To.Code
	}
	return domain.Candidate{Search: search, Destination: dest, ScheduledAt: at.UTC()}
}

func (s *Service) startLiveTrackResolve(now time.Time) {
	l := s.live
	c := s.engine.Current
	if l.client == nil || l.trackResolving || c.Mode != "track" || c.Track == nil || c.Track.FlightID != nil {
		return
	}
	if c.Status != "loading" && c.Status != "unavailable" {
		return
	}
	l.trackResolving = true
	gen := s.generation
	q := *s.engine.Current.Track
	client := l.client
	var cached *provider.Route
	if r, ok := l.overrides.Lookup(q.FlightNo); ok {
		cached = &r
	} else if hit, ok := l.cache[q.FlightNo]; ok && now.Before(hit.expires) {
		r := hit.r
		cached = &r
	}
	go func() {
		var route provider.Route
		var routeTTL time.Duration
		if cached != nil {
			route = *cached
		} else {
			route, routeTTL, _ = provider.Lookup(client, q.FlightNo)
		}
		originMismatch := q.Origin != nil && route.From != nil && route.From.Code != *q.Origin
		var f domain.Frame
		var wait time.Duration
		usedCall := q.FlightNo
		if !originMismatch {
			if route.Callsign != nil && *route.Callsign != "" {
				usedCall = *route.Callsign
			}
			f, wait, _ = provider.TrackByCallsign(client, usedCall)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if gen != s.generation {
			return
		}
		l.trackResolving = false
		doneNow := time.Now().UTC()
		if cached == nil && routeTTL > 0 {
			l.cache[q.FlightNo] = cachedRoute{r: route, expires: doneNow.Add(routeTTL)}
		}
		if originMismatch {
			s.engine.Resolve(nil)
			s.publish(doneNow)
			return
		}
		if f.Feed != "ok" {
			l.next = f.Now.Add(max(wait, time.Second))
			l.frame = f
			s.engine.Step(f)
			s.publish(doneNow)
			return
		}
		switch len(f.Planes) {
		case 0:
			if hasRoute(route) {
				call := usedCall
				if route.Callsign != nil && *route.Callsign != "" {
					call = *route.Callsign
				}
				fid := "callsign:" + call
				l.track = &trackTarget{flightID: fid, callsign: call, route: route}
				s.engine.Resolve([]domain.Candidate{trackCandidate(q, fid, route, doneNow)})
				l.lastPoll = doneNow
				s.publish(doneNow)
			} else {
				s.engine.Resolve(nil)
				s.publish(doneNow)
			}
		case 1:
			o := f.Planes[0]
			call := normCode(o.Callsign)
			if call == "" {
				call = usedCall
			}
			hex := strings.ToLower(o.ID)
			fid := "hex:" + hex + ":" + call
			o.FlightID = fid
			f.Planes[0] = o
			l.track = &trackTarget{flightID: fid, hex: hex, callsign: call, route: route}
			s.engine.Resolve([]domain.Candidate{trackCandidate(q, fid, route, o.PositionAt)})
			l.frame = f
			l.lastPoll = doneNow
			s.updateLiveTrack(doneNow)
		default:
			cands := make([]domain.Candidate, 0, len(f.Planes))
			l.trackCandidates = make(map[string]trackTarget, len(f.Planes))
			for _, o := range f.Planes {
				call := normCode(o.Callsign)
				if call == "" {
					call = usedCall
				}
				hex := strings.ToLower(o.ID)
				fid := "hex:" + hex + ":" + call
				l.trackCandidates[fid] = trackTarget{flightID: fid, hex: hex, callsign: call, route: route}
				cands = append(cands, trackCandidate(q, fid, route, o.PositionAt))
			}
			s.engine.Resolve(cands)
			s.publish(doneNow)
		}
	}()
}

func (s *Service) tickLiveTrack(now time.Time) {
	l := s.live
	if l.track == nil && (s.engine.Current.Status == "loading" || s.engine.Current.Status == "unavailable") {
		if !now.Before(l.next) {
			s.startLiveTrackResolve(now)
		}
		return
	}
	if l.client == nil || l.track == nil {
		return
	}
	if !l.fetching && l.due(now, s.engine.Policy.PollInterval) {
		l.fetching = true
		l.lastPoll = now
		gen := s.generation
		target := *l.track
		client := l.client
		go func() {
			var f domain.Frame
			var wait time.Duration
			var blocked bool
			if target.hex != "" {
				f, wait, blocked = provider.TrackByHex(client, target.hex)
			} else {
				f, wait, blocked = provider.TrackByCallsign(client, target.callsign)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			l.fetching = false
			if gen != s.generation || l.track == nil {
				return
			}
			l.next = f.Now.Add(wait)
			if blocked {
				l.lastPoll = time.Time{}
				if wait <= time.Second && l.frame.Feed == "ok" {
					return
				}
			}
			if f.Feed == "ok" {
				matched := f.Planes[:0]
				for _, o := range f.Planes {
					if l.track.hex != "" {
						if !strings.EqualFold(o.ID, l.track.hex) {
							continue
						}
						// Same airframe operating a different callsign is a different flight.
						if call := normCode(o.Callsign); call != "" && l.track.callsign != "" && call != l.track.callsign {
							continue
						}
					} else {
						l.track.hex = strings.ToLower(o.ID)
						if call := normCode(o.Callsign); call != "" {
							l.track.callsign = call
						}
					}
					o.FlightID = l.track.flightID
					matched = append(matched, o)
					break
				}
				f.Planes = matched
			}
			l.frame = f
			s.updateLiveTrack(time.Now().UTC())
		}()
	}
	if !l.frame.Now.IsZero() {
		s.updateLiveTrack(now)
	}
}

func (s *Service) updateLiveTrack(now time.Time) {
	l := s.live
	f := l.frame
	f.Now = now
	f.Weather = l.weather.current(now)
	s.engine.Step(f)
	a := s.engine.Current.Aircraft
	if a != nil && l.track != nil {
		r := l.track.route
		if a.Callsign != nil {
			if ov, ok := l.overrides.Lookup(*a.Callsign); ok {
				r = ov
			} else if !hasRoute(r) {
				if hit, ok := l.cache[*a.Callsign]; ok && now.Before(hit.expires) {
					r = hit.r
				}
			}
		}
		if hasRoute(r) {
			call := l.track.callsign
			if a.Callsign != nil && strings.TrimSpace(*a.Callsign) != "" {
				call = *a.Callsign
			}
			r = s.sanitizeRoute(now, call, r, a)
			cp := *a
			if cp.Airline == nil {
				cp.Airline = r.Airline
			}
			if cp.FlightNo == nil {
				cp.FlightNo = r.Number
			}
			if cp.Origin == nil {
				cp.Origin = r.From
			}
			if cp.Destination == nil {
				cp.Destination = r.To
			}
			s.engine.Current.Aircraft = &cp
		}
	}
	s.persist(now)
	s.publish(now)
}

func (s *Service) aircraftPos(a *domain.Aircraft) (float64, float64, *float64) {
	if s.live != nil {
		for _, o := range s.live.frame.Planes {
			if o.ID == a.ID && o.Lat != nil && o.Lon != nil {
				alt := o.Altitude
				if alt == nil {
					alt = a.Altitude
				}
				return *o.Lat, *o.Lon, alt
			}
		}
	}
	return s.engine.Home.Lat, s.engine.Home.Lon, a.Altitude
}

func (s *Service) sanitizeRoute(now time.Time, call string, r provider.Route, a *domain.Aircraft) provider.Route {
	lat, lon, alt := s.aircraftPos(a)
	return s.sanitizeRouteAt(now, call, r, a.Type, lat, lon, alt)
}

func (s *Service) sanitizeRouteAt(now time.Time, call string, r provider.Route, acType *string, lat, lon float64, alt *float64) provider.Route {
	if r.Override || r.From == nil || r.To == nil {
		return r
	}
	ok, reason, offKm := provider.PlausibleRoute(r, lat, lon, alt)
	if ok {
		return r
	}
	if s.live != nil && s.live.suspects != nil {
		s.live.suspects.Record(now, call, r, acType, lat, lon, alt, reason, offKm)
	}
	r.Number = nil
	r.From = nil
	r.To = nil
	r.FromCoord = nil
	r.ToCoord = nil
	return r
}
