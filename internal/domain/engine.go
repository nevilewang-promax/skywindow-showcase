package domain

import (
	"math"
	"sort"
	"time"
)

// Engine is driven by the caller's clock. Published snapshots are never mutated.
type Engine struct {
	Home        Home
	Config      Config
	Policy      Policy
	Loc         *time.Location
	Current     Current
	since, left time.Time
	passID      string
	passMin     float64
	passInbound bool
	Daily       Daily
}

const MaxRecentFlights = 8

// Daily holds today's observations and a rolling month of aggregates.
// The service owns it under its writer lock; never expose Seen in Current.
type Daily struct {
	History     map[string]*DayStats
	DisplayedID string
	Day         string
	Seen        map[string]bool
	Last        *time.Time
	Recent      map[string]RecentFlight
	Version     uint64
}

func (d *Daily) Record(o Observation, distKm float64) {
	if d.Seen == nil {
		d.Seen = make(map[string]bool)
	}
	if d.Recent == nil {
		d.Recent = make(map[string]RecentFlight)
	}
	changed := false
	if !d.Seen[o.ID] {
		d.Seen[o.ID] = true
		changed = true
	}
	at := o.PositionAt.UTC()
	if d.Last == nil || at.After(*d.Last) {
		d.Last = Ptr(at)
		changed = true
	}
	rounded := math.Round(distKm*10) / 10
	rec, exists := d.Recent[o.ID]
	oldDest := rec.Destination
	if !exists {
		rec = RecentFlight{ID: o.ID, MinDistance: rounded, SeenAt: at}
		changed = true
	} else {
		if rounded < rec.MinDistance {
			rec.MinDistance = rounded
			changed = true
		}
		if at.After(rec.SeenAt) {
			rec.SeenAt = at
			changed = true
		}
	}
	setStr := func(dst **string, src *string) {
		if src != nil && *src != "" && (*dst == nil || **dst != *src) {
			cp := *src
			*dst = &cp
			changed = true
		}
	}
	// A returning airframe with a new callsign must not inherit the previous destination.
	if o.Callsign != nil && rec.Callsign != nil && *o.Callsign != "" && *o.Callsign != *rec.Callsign {
		rec.FlightNo, rec.Airline, rec.Origin, rec.Destination = nil, nil, nil, nil
		oldDest = nil
	}
	setStr(&rec.Callsign, o.Callsign)
	setStr(&rec.FlightNo, o.FlightNo)
	setStr(&rec.Airline, o.Airline)
	setStr(&rec.Type, o.Type)
	if o.Origin != nil && o.Origin.Code != "" {
		setStr(&rec.Origin, &o.Origin.Code)
	}
	if o.Destination != nil && o.Destination.Code != "" {
		setStr(&rec.Destination, &o.Destination.Code)
	}
	d.Recent[o.ID] = rec
	if changed {
		d.updateUnlisted(oldDest, rec.Destination)
		d.Version++
	}
}

func (d *Daily) Enrich(id string, airline, flightNo *string, from, to *Airport) {
	if d.Recent == nil {
		return
	}
	rec, ok := d.Recent[id]
	if !ok {
		return
	}
	changed := false
	setStr := func(dst **string, src *string) {
		if src != nil && *src != "" && (*dst == nil || **dst != *src) {
			cp := *src
			*dst = &cp
			changed = true
		}
	}
	setStr(&rec.Airline, airline)
	if addName(d.stats().Airlines, airline) {
		changed = true
	}
	setStr(&rec.FlightNo, flightNo)
	if from != nil && from.Code != "" {
		setStr(&rec.Origin, &from.Code)
	}
	if to != nil && to.Code != "" {
		setStr(&rec.Destination, &to.Code)
	}
	if changed {
		d.updateUnlisted(d.Recent[id].Destination, rec.Destination)
		d.Recent[id] = rec
		d.Version++
	}
}

func (d Daily) recentList(limit int) []RecentFlight {
	capHint := len(d.Recent)
	if limit > 0 && limit < capHint {
		capHint = limit
	}
	out := make([]RecentFlight, 0, capHint)
	for _, r := range d.Recent {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].SeenAt.Equal(out[j].SeenAt) {
			return out[i].SeenAt.After(out[j].SeenAt)
		}
		return out[i].ID < out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (d Daily) AllRecent() []RecentFlight { return d.recentList(0) }

func (e *Engine) RollDay(now time.Time) {
	day := now.In(e.Loc).Format(time.DateOnly)
	if day != e.Daily.Day {
		history := e.Daily.History
		for key := range history {
			if key < now.In(e.Loc).AddDate(0, 0, -31).Format(time.DateOnly) {
				delete(history, key)
			}
		}
		e.Daily = Daily{History: history, Day: day, Seen: make(map[string]bool), Recent: make(map[string]RecentFlight), Version: e.Daily.Version + 1}
	}
}

func New(h Home, c Config) (*Engine, error) {
	loc, err := time.LoadLocation(h.Timezone)
	if err != nil {
		return nil, err
	}
	e := &Engine{Home: h, Config: c, Loc: loc, Policy: DefaultPolicy()}
	e.Reset(nil)
	return e, nil
}
func (e *Engine) Reset(q *Search) {
	mode := "auto"
	if q != nil {
		mode = "track"
	}
	source := e.Current.Source
	if source == "" {
		source = "mock"
	}
	e.Current = Current{Version: 1, Revision: e.Current.Revision, Source: source, Reference: e.Current.Reference, Timezone: e.Home.Timezone, Mode: mode, Status: "loading", Feed: "pending", Track: q, Candidates: []Candidate{}}
	e.since = time.Time{}
	e.left = time.Time{}
	e.clearPass()
}
func (e *Engine) Resolve(matches []Candidate) {
	s := &e.Current
	s.Feed = "ok"
	switch len(matches) {
	case 0:
		s.Status = "not_found"
	case 1:
		s.Status = "waiting"
		s.Track = &matches[0].Search
	default:
		s.Status = "choose"
		s.Candidates = matches
	}
}
func (e *Engine) Publish(now time.Time) Current {
	e.syncQR()
	e.Current.GeneratedAt = now.UTC()
	e.Current.Revision++
	return e.Current
}

type target struct {
	spatial         bool
	plane           Observation
	distance, score float64
}

type Policy struct {
	MinDisplay    int  `json:"minDisplaySec"`
	SwitchPercent int  `json:"switchPercent"`
	LastSeen      int  `json:"lastSeenSec"`
	PollInterval  int  `json:"pollIntervalSec"`
	Weather       bool `json:"weatherEnabled"`
	QR            bool `json:"qrEnabled"`
}

func DefaultPolicy() Policy {
	return Policy{MinDisplay: 30, SwitchPercent: 20, LastSeen: 60, PollInterval: 10, Weather: true, QR: true}
}

func (e *Engine) syncQR() {
	a := e.Current.Aircraft
	if a == nil {
		return
	}
	var want *string
	if e.Policy.QR {
		want = FR24URL(a.Callsign, a.FlightNo)
	}
	same := (a.FR24URL == nil && want == nil) || (a.FR24URL != nil && want != nil && *a.FR24URL == *want)
	if same {
		return
	}
	cp := *a
	cp.FR24URL = want
	e.Current.Aircraft = &cp
}

func (p Policy) pick(list []target, current string, elapsed time.Duration) target {
	spatial := true
	for _, t := range list {
		if t.plane.Height == nil {
			spatial = false
		}
	}
	var best, old target
	for _, t := range list {
		t.score = t.distance
		t.spatial = spatial
		if spatial {
			t.score = math.Hypot(t.distance, *t.plane.Height/1000)
		}
		if t.plane.ID == current {
			old = t
		}
		if best.plane.ID == "" || t.score < best.score || (t.score == best.score && t.plane.ID < best.plane.ID) {
			best = t
		}
	}
	if old.plane.ID != "" && (elapsed < time.Duration(p.MinDisplay)*time.Second || best.score >= old.score || best.score*100 > float64(100-p.SwitchPercent)*old.score) {
		return old
	}
	return best
}
func (e *Engine) Step(f Frame) {
	defer e.syncQR()
	retention := time.Duration(e.Policy.LastSeen) * time.Second
	e.RollDay(f.Now)
	s := &e.Current
	s.Feed = f.Feed
	s.Ranking = ""
	s.Saver = nil
	if f.Feed != "ok" {
		if s.Aircraft == nil {
			s.Status = "unavailable"
		} else if s.Status != "last_seen" && f.Now.Sub(s.Aircraft.PositionAt) > time.Duration(e.Config.Age)*time.Second || s.Status == "last_seen" && f.Now.Sub(e.left) >= retention {
			s.Status = "stale"
		}
		return
	}
	if s.Track != nil {
		if s.Track.FlightID == nil {
			return
		}
		var latest *Aircraft
		var latestObs Observation
		var latestDist float64
		for _, o := range f.Planes {
			if o.FlightID == *s.Track.FlightID && o.valid(f.Now, e.Config) && (latest == nil || o.PositionAt.After(latest.PositionAt)) {
				latestDist = e.Home.distance(o)
				latestObs = o
				latest = e.Home.display(o, latestDist)
			}
		}
		if latest != nil {
			if latestObs.ID != e.passID {
				e.passID = latestObs.ID
				e.passMin = latestDist
			} else if latestDist < e.passMin {
				e.passMin = latestDist
			}
			e.passInbound = false
			latest.Pass = e.Home.predictPass(latestObs, latestDist, f.Now, false, &e.passMin)
			s.Status = "live"
			s.Aircraft = latest
		} else if s.Aircraft != nil {
			s.Status = "stale"
		} else {
			s.Status = "waiting"
		}
		return
	}
	daily := &e.Daily
	var list []target
	var approaching []target
	for _, o := range f.Planes {
		if !o.valid(f.Now, e.Config) || o.Ground == nil || *o.Ground {
			continue
		}
		d := e.Home.distance(o)
		if d > e.Config.Radius {
			if eta, ok := e.inboundApproach(o, d); ok {
				approaching = append(approaching, target{plane: o, distance: d, score: eta})
			}
			continue
		}
		o.Height = e.Home.relativeHeight(o)
		list = append(list, target{plane: o, distance: d})
		if o.PositionAt.In(e.Loc).Format(time.DateOnly) == daily.Day {
			daily.observe(o, d, e.Loc)
		}
	}
	if len(list) > 0 {
		id := ""
		if s.Status == "live" && !e.passInbound {
			id = s.Aircraft.ID
		}
		t := e.Policy.pick(list, id, f.Now.Sub(e.since))
		s.Ranking = "horizontal"
		if t.spatial {
			s.Ranking = "spatial"
		}
		if id != t.plane.ID {
			e.since = f.Now
		}
		if t.plane.ID != e.passID || e.passInbound {
			e.passID = t.plane.ID
			e.passMin = t.distance
		} else if t.distance < e.passMin {
			e.passMin = t.distance
		}
		e.passInbound = false
		e.left = time.Time{}
		s.Status = "live"
		a := e.Home.display(t.plane, t.distance)
		a.Pass = e.Home.predictPass(t.plane, t.distance, f.Now, false, &e.passMin)
		if daily.DisplayedID != a.ID && daily.Seen[a.ID] {
			daily.DisplayedID = a.ID
			daily.Version++
		}
		s.Aircraft = a
		return
	}
	if len(approaching) > 0 && (s.Aircraft == nil || e.passInbound) {
		best := approaching[0]
		for _, c := range approaching[1:] {
			if c.score < best.score || (c.score == best.score && (c.distance < best.distance || (c.distance == best.distance && c.plane.ID < best.plane.ID))) {
				best = c
			}
		}
		if !e.passInbound || e.passID != best.plane.ID {
			e.since = f.Now
		}
		e.passID = best.plane.ID
		e.passMin = best.distance
		e.passInbound = true
		e.left = time.Time{}
		s.Status = "live"
		a := e.Home.display(best.plane, best.distance)
		a.Pass = e.Home.predictPass(best.plane, best.distance, f.Now, true, nil)
		s.Aircraft = a
		return
	}
	if s.Aircraft != nil && !e.passInbound {
		if e.left.IsZero() {
			e.left = f.Now
		}
		if f.Now.Sub(e.left) < retention {
			s.Status = "last_seen"
			if s.Aircraft.Pass != nil {
				cp := *s.Aircraft
				p := *s.Aircraft.Pass
				p.Phase = "departing"
				p.Inbound = false
				p.ClosestAt = nil
				p.ETASec = nil
				p.ETALabel = nil
				p.ClosestDistanceKm = nil
				p.MinDistanceKm = Ptr(round1(e.passMin))
				cp.Pass = &p
				s.Aircraft = &cp
			}
			return
		}
	}
	e.clearPass()
	s.Status = "idle"
	s.Aircraft = nil
	if !e.Policy.Weather {
		f.Weather = nil
	}
	recent := daily.recentList(MaxRecentFlights)
	s.Saver = &Saver{View: "weather", Weather: f.Weather, Count: len(daily.Seen), Last: daily.Last, Recent: recent}
	daily.rotate(s.Saver, f.Now.In(e.Loc))
}
