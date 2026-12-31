package provider

import (
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"skywindow/internal/domain"
)

const (
	earthRadiusKm        = 6371.0
	lowAltThresholdM     = 3000.0
	lowAltMaxEndpointKm  = 250.0
	minCorridorMarginKm  = 500.0
	maxCorridorMarginKm  = 1000.0
	corridorRouteRatio   = 0.15
	suspectDedupeWindow  = 15 * time.Minute
	overrideReloadWindow = 5 * time.Second
)

type vec3 struct{ x, y, z float64 }

func toVec3(latDeg, lonDeg float64) vec3 {
	const rad = math.Pi / 180
	lat, lon := latDeg*rad, lonDeg*rad
	c := math.Cos(lat)
	return vec3{x: c * math.Cos(lon), y: c * math.Sin(lon), z: math.Sin(lat)}
}

func dot(a, b vec3) float64 { return a.x*b.x + a.y*b.y + a.z*b.z }

func cross(a, b vec3) vec3 {
	return vec3{
		x: a.y*b.z - a.z*b.y,
		y: a.z*b.x - a.x*b.z,
		z: a.x*b.y - a.y*b.x,
	}
}

func norm(a vec3) float64 { return math.Sqrt(dot(a, a)) }

func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	p1, p2 := lat1*rad, lat2*rad
	s := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusKm * math.Asin(math.Min(1, math.Sqrt(s)))
}

// pointToGreatCircleSegmentKm returns the shortest spherical distance in km
// from point (lat, lon) to the minor great-circle arc connecting A and B.
func pointToGreatCircleSegmentKm(lat, lon, latA, lonA, latB, lonB float64) float64 {
	dA := haversineKm(lat, lon, latA, lonA)
	dB := haversineKm(lat, lon, latB, lonB)
	a, b, p := toVec3(latA, lonA), toVec3(latB, lonB), toVec3(lat, lon)
	n := cross(a, b)
	nLen := norm(n)
	if nLen < 1e-9 {
		return min(dA, dB)
	}
	n = vec3{x: n.x / nLen, y: n.y / nLen, z: n.z / nLen}
	// p projects onto the minor arc AB iff it lies on the inward side of both endpoint normals.
	if dot(cross(n, a), p) >= 0 && dot(cross(b, n), p) >= 0 {
		return earthRadiusKm * math.Asin(math.Min(1, math.Abs(dot(p, n))))
	}
	return min(dA, dB)
}

// PlausibleRoute checks whether an ADSBDB-supplied route is geographically
// consistent with the aircraft's live position and altitude.
func PlausibleRoute(r Route, lat, lon float64, altM *float64) (bool, string, float64) {
	if r.Override || r.From == nil || r.To == nil || r.FromCoord == nil || r.ToCoord == nil {
		return true, "", 0
	}
	dFrom := haversineKm(lat, lon, r.FromCoord.Lat, r.FromCoord.Lon)
	dTo := haversineKm(lat, lon, r.ToCoord.Lat, r.ToCoord.Lon)
	minEnd := min(dFrom, dTo)
	if altM != nil && *altM < lowAltThresholdM && minEnd > lowAltMaxEndpointKm {
		return false, "low_alt_far_from_endpoints", math.Round(minEnd)
	}
	routeDist := haversineKm(r.FromCoord.Lat, r.FromCoord.Lon, r.ToCoord.Lat, r.ToCoord.Lon)
	segDist := pointToGreatCircleSegmentKm(lat, lon, r.FromCoord.Lat, r.FromCoord.Lon, r.ToCoord.Lat, r.ToCoord.Lon)
	limit := max(minCorridorMarginKm, min(maxCorridorMarginKm, routeDist*corridorRouteRatio))
	if segDist > limit {
		return false, "off_route_corridor", math.Round(segDist)
	}
	return true, "", math.Round(segDist)
}

type OverrideAirport struct {
	Code string `json:"code"`
	City string `json:"city,omitempty"`
}

type RouteOverrideEntry struct {
	Airline   string           `json:"airline,omitempty"`
	Number    string           `json:"number,omitempty"`
	From      *OverrideAirport `json:"from,omitempty"`
	To        *OverrideAirport `json:"to,omitempty"`
	UpdatedAt string           `json:"updatedAt,omitempty"`
	Note      string           `json:"note,omitempty"`
}

// RouteOverrides hot-reloads a local JSON map of callsign -> verified route.
type RouteOverrides struct {
	mu          sync.Mutex
	path        string
	lastCheck   time.Time
	lastModTime time.Time
	byCallsign  map[string]Route
	byNumber    map[string]Route
}

func NewRouteOverrides(path string) *RouteOverrides {
	ro := &RouteOverrides{
		path:       path,
		byCallsign: map[string]Route{},
		byNumber:   map[string]Route{},
	}
	ro.reloadLocked(time.Now())
	return ro
}

func (ro *RouteOverrides) Lookup(key string) (Route, bool) {
	if ro == nil || ro.path == "" {
		return Route{}, false
	}
	k := strings.ToUpper(strings.TrimSpace(key))
	if k == "" {
		return Route{}, false
	}
	ro.mu.Lock()
	defer ro.mu.Unlock()
	if now := time.Now(); now.Sub(ro.lastCheck) >= overrideReloadWindow {
		ro.reloadLocked(now)
	}
	if r, ok := ro.byCallsign[k]; ok {
		return r, true
	}
	if r, ok := ro.byNumber[k]; ok {
		return r, true
	}
	return Route{}, false
}

func (ro *RouteOverrides) Has(callsign string) bool {
	_, ok := ro.Lookup(callsign)
	return ok
}

func (ro *RouteOverrides) reloadLocked(now time.Time) {
	ro.lastCheck = now
	if ro.path == "" {
		return
	}
	info, err := os.Stat(ro.path)
	if err != nil {
		if os.IsNotExist(err) && !ro.lastModTime.IsZero() {
			ro.lastModTime = time.Time{}
			ro.byCallsign = map[string]Route{}
			ro.byNumber = map[string]Route{}
		}
		return
	}
	if !info.ModTime().After(ro.lastModTime) && !ro.lastModTime.IsZero() {
		return
	}
	raw, err := os.ReadFile(ro.path)
	if err != nil {
		log.Printf("route overrides read failed (%s): %v", ro.path, err)
		return
	}
	var parsed map[string]RouteOverrideEntry
	if err := json.Unmarshal(raw, &parsed); err != nil {
		log.Printf("route overrides parse failed (%s): %v", ro.path, err)
		return
	}
	byCall := make(map[string]Route, len(parsed))
	byNum := make(map[string]Route, len(parsed))
	for k, e := range parsed {
		call := strings.ToUpper(strings.TrimSpace(k))
		if !callPattern.MatchString(call) {
			continue
		}
		r := Route{
			Callsign: domain.Ptr(call),
			Airline:  optional(e.Airline),
			Override: true,
		}
		if num := strings.ToUpper(strings.TrimSpace(e.Number)); ticketPattern.MatchString(num) {
			r.Number = &num
		}
		if e.From != nil && e.To != nil {
			fc := strings.ToUpper(strings.TrimSpace(e.From.Code))
			tc := strings.ToUpper(strings.TrimSpace(e.To.Code))
			if len(fc) == 3 && len(tc) == 3 {
				r.From = &domain.Airport{Code: fc, City: optional(e.From.City)}
				r.To = &domain.Airport{Code: tc, City: optional(e.To.City)}
			}
		}
		byCall[call] = r
		if r.Number != nil {
			byNum[*r.Number] = r
		}
	}
	ro.byCallsign = byCall
	ro.byNumber = byNum
	ro.lastModTime = info.ModTime()
}

type SuspectRoute struct {
	Callsign     string    `json:"callsign"`
	FlightNo     *string   `json:"flightNo,omitempty"`
	Airline      *string   `json:"airline,omitempty"`
	ADSBDBFrom   string    `json:"adsbdbFrom"`
	ADSBDBTo     string    `json:"adsbdbTo"`
	AircraftType *string   `json:"aircraftType,omitempty"`
	Reason       string    `json:"reason"`
	OffRouteKm   float64   `json:"offRouteKm"`
	LastLat      float64   `json:"lastLat"`
	LastLon      float64   `json:"lastLon"`
	LastAltM     *float64  `json:"lastAltM,omitempty"`
	Count        int       `json:"count"`
	FirstSeenAt  time.Time `json:"firstSeenAt"`
	LastSeenAt   time.Time `json:"lastSeenAt"`
}

// SuspectStore records geographically implausible ADSBDB routes for periodic review.
type SuspectStore struct {
	mu    sync.Mutex
	path  string
	items map[string]SuspectRoute
}

func NewSuspectStore(path string) *SuspectStore {
	s := &SuspectStore{
		path:  path,
		items: map[string]SuspectRoute{},
	}
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			var list []SuspectRoute
			if json.Unmarshal(raw, &list) == nil {
				for _, it := range list {
					if call := strings.ToUpper(strings.TrimSpace(it.Callsign)); call != "" {
						it.Callsign = call
						s.items[call] = it
					}
				}
			}
		}
	}
	return s
}

func (s *SuspectStore) Record(now time.Time, callsign string, r Route, aircraftType *string, lat, lon float64, altM *float64, reason string, offKm float64) {
	if s == nil || r.From == nil || r.To == nil {
		return
	}
	call := strings.ToUpper(strings.TrimSpace(callsign))
	if call == "" {
		return
	}
	now = now.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, exists := s.items[call]
	if exists && prev.ADSBDBFrom == r.From.Code && prev.ADSBDBTo == r.To.Code && now.Sub(prev.LastSeenAt) < suspectDedupeWindow {
		return
	}
	rec := SuspectRoute{
		Callsign:     call,
		FlightNo:     r.Number,
		Airline:      r.Airline,
		ADSBDBFrom:   r.From.Code,
		ADSBDBTo:     r.To.Code,
		AircraftType: aircraftType,
		Reason:       reason,
		OffRouteKm:   offKm,
		LastLat:      math.Round(lat*10000) / 10000,
		LastLon:      math.Round(lon*10000) / 10000,
		Count:        1,
		FirstSeenAt:  now,
		LastSeenAt:   now,
	}
	if altM != nil {
		rec.LastAltM = domain.Ptr(math.Round(*altM))
	}
	if exists {
		rec.Count = prev.Count + 1
		rec.FirstSeenAt = prev.FirstSeenAt
	}
	s.items[call] = rec
	s.saveLocked()
}

func (s *SuspectStore) List(overrides *RouteOverrides) []SuspectRoute {
	if s == nil {
		return []SuspectRoute{}
	}
	s.mu.Lock()
	out := make([]SuspectRoute, 0, len(s.items))
	for _, it := range s.items {
		if overrides != nil && overrides.Has(it.Callsign) {
			continue
		}
		out = append(out, it)
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastSeenAt.Equal(out[j].LastSeenAt) {
			return out[i].LastSeenAt.After(out[j].LastSeenAt)
		}
		return out[i].Callsign < out[j].Callsign
	})
	return out
}

func (s *SuspectStore) saveLocked() {
	if s.path == "" {
		return
	}
	out := make([]SuspectRoute, 0, len(s.items))
	for _, it := range s.items {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastSeenAt.Equal(out[j].LastSeenAt) {
			return out[i].LastSeenAt.After(out[j].LastSeenAt)
		}
		return out[i].Callsign < out[j].Callsign
	})
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		log.Printf("suspect routes mkdir failed: %v", err)
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		log.Printf("suspect routes write failed: %v", err)
		return
	}
	if err := os.Rename(tmp, s.path); err != nil {
		log.Printf("suspect routes rename failed: %v", err)
	}
}
