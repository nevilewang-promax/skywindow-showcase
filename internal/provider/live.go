package provider

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"skywindow/internal/budget"
	"skywindow/internal/domain"
	"strings"
	"time"
)

// Keep the household coordinates local. Use the same public HEL query as the probe.
var (
	adsbfiBase = "https://opendata.adsb.fi/api"
	routeURL   = "https://api.adsbdb.com/v0/callsign/"
)

func Client(db *budget.DB) *http.Client {
	return &http.Client{Transport: budget.Transport{Budget: db}, Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func Home(path string) (domain.Home, error) {
	var h domain.Home
	b, err := os.ReadFile(path)
	if err != nil {
		return h, err
	}
	if json.Unmarshal(b, &h) != nil || h.Timezone == "" || math.Abs(h.Lat) > 90 || math.Abs(h.Lon) > 180 || h.Lat == 0 || h.Lon == 0 {
		return h, errors.New("invalid home.local.json")
	}
	if h.Bearing == nil {
		h.Bearing = domain.Ptr(283.0)
	}
	if h.EllipsoidHeight != nil && (*h.EllipsoidHeight < -600 || *h.EllipsoidHeight > 9000) {
		h.EllipsoidHeight = nil
	}
	return h, nil
}

const localHold = -2

func request(client *http.Client, url string, v any) (int, time.Duration) {
	res, e := client.Get(url)
	if e != nil {
		var hold *budget.Hold
		if errors.As(e, &hold) {
			// Check local policy again soon in case the user raises a cap.
			return localHold, min(hold.Wait, 10*time.Second)
		}
		return 0, 0
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return res.StatusCode, budget.RetryAfter(res, time.Now())
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(v) != nil {
		return -1, 0
	}
	return 200, 0
}

type rawPlane struct {
	Hex, Flight, T, Desc, Category string
	Lat, Lon, GS, Track            *float64
	Seen                           *float64 `json:"seen_pos"`
	Alt                            any      `json:"alt_baro"`
	Geom                           any      `json:"alt_geom"`
}
type snapshot struct {
	Now          float64
	Ac, Aircraft []rawPlane
}

func optional(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
func (s snapshot) frame(now time.Time) domain.Frame {
	f := domain.Frame{Now: now, Feed: "error"}
	if s.Ac == nil {
		s.Ac = s.Aircraft
	}
	if s.Now > 1e11 {
		s.Now /= 1000
	}
	at := time.UnixMilli(int64(s.Now * 1000))
	if s.Ac == nil || s.Now <= 0 || at.After(now.Add(5*time.Second)) || now.Sub(at) > 30*time.Second {
		return f
	}
	f.Feed = "ok"
	for _, a := range s.Ac {
		ft, air := a.Alt.(float64)
		if !air || a.Seen == nil || *a.Seen < 0 || *a.Seen > 86400 || a.Lat == nil || a.Lon == nil || a.Hex == "" {
			continue
		}
		d := domain.Details{ID: a.Hex, Callsign: optional(a.Flight), Altitude: domain.Ptr(ft * .3048), Track: a.Track, PositionAt: at.Add(-time.Duration(*a.Seen * 1e9)).UTC(), Type: optional(a.Desc), Helicopter: a.Category == "A7"}
		if d.PositionAt.After(now) {
			d.PositionAt = now
		}
		if d.Type == nil {
			d.Type = optional(a.T)
		}
		if a.GS != nil {
			d.Speed = domain.Ptr(*a.GS * 1.852)
		}
		o := domain.Observation{Details: d, Lat: a.Lat, Lon: a.Lon, Ground: domain.Ptr(false)}
		// readsb alt_geom is WGS84 height in feet. Reject implausible
		// values without dropping a valid horizontal position.
		if geom, ok := a.Geom.(float64); ok && geom >= -2000 && geom <= 100000 {
			o.EllipsoidHeight = domain.Ptr(geom * 0.3048)
		}
		f.Planes = append(f.Planes, o)
	}
	return f
}

func fetchPositions(client *http.Client, url string) (domain.Frame, time.Duration, bool) {
	var s snapshot
	status, wait := request(client, url, &s)
	f := s.frame(time.Now().UTC())
	switch status {
	case localHold:
		f.Feed = "rate_limited"
		return f, wait, true
	case 0:
		f.Feed = "offline"
	case 429:
		f.Feed = "rate_limited"
	}
	if f.Feed != "ok" {
		wait = max(wait, time.Minute)
	}
	return f, wait, false
}

func Positions(client *http.Client, hnd bool) (domain.Frame, time.Duration, bool) {
	url := adsbfiBase + "/v3/lat/60.3179/lon/24.9496/dist/100"
	if hnd {
		url = adsbfiBase + "/v3/lat/35.5494/lon/139.7798/dist/50"
	}
	return fetchPositions(client, url)
}

var hexPattern = regexp.MustCompile("^[a-fA-F0-9]{6}$")

func TrackByCallsign(client *http.Client, callsign string) (domain.Frame, time.Duration, bool) {
	call := strings.ToUpper(strings.TrimSpace(callsign))
	if !callPattern.MatchString(call) {
		return domain.Frame{Now: time.Now().UTC(), Feed: "ok"}, 0, false
	}
	return fetchPositions(client, adsbfiBase+"/v2/callsign/"+call)
}

func TrackByHex(client *http.Client, hex string) (domain.Frame, time.Duration, bool) {
	h := strings.ToLower(strings.TrimSpace(hex))
	if !hexPattern.MatchString(h) {
		return domain.Frame{Now: time.Now().UTC(), Feed: "ok"}, 0, false
	}
	return fetchPositions(client, adsbfiBase+"/v2/hex/"+h)
}

type endpoint struct {
	Code         string   `json:"iata_code"`
	Municipality string
	Latitude     *float64 `json:"latitude"`
	Longitude    *float64 `json:"longitude"`
}
type routeResponse struct {
	Response struct {
		Flightroute struct {
			Callsign            string `json:"callsign"`
			CallsignICAO        string `json:"callsign_icao"`
			Number              string `json:"callsign_iata"`
			Airline             struct{ Name string }
			Origin, Destination endpoint
		}
	}
}
type GeoPoint struct {
	Lat, Lon float64
}
type Route struct {
	Callsign           *string
	Airline, Number    *string
	From, To           *domain.Airport
	FromCoord, ToCoord *GeoPoint
	Override           bool
}

var callPattern = regexp.MustCompile("^[A-Z0-9]{2,8}$")
var ticketPattern = regexp.MustCompile("^[A-Z0-9]{2}[0-9]{1,4}$")

func validCoord(lat, lon *float64) *GeoPoint {
	if lat == nil || lon == nil {
		return nil
	}
	if math.IsNaN(*lat) || math.IsNaN(*lon) || math.Abs(*lat) > 90 || math.Abs(*lon) > 180 {
		return nil
	}
	if *lat == 0 && *lon == 0 {
		return nil
	}
	return &GeoPoint{Lat: *lat, Lon: *lon}
}

func (r routeResponse) route() Route {
	f := r.Response.Flightroute
	out := Route{Airline: optional(f.Airline.Name)}
	if c := strings.ToUpper(strings.TrimSpace(f.CallsignICAO)); callPattern.MatchString(c) {
		out.Callsign = &c
	} else if c := strings.ToUpper(strings.TrimSpace(f.Callsign)); callPattern.MatchString(c) {
		out.Callsign = &c
	}
	if ticketPattern.MatchString(f.Number) {
		out.Number = &f.Number
	}
	if len(f.Origin.Code) == 3 && len(f.Destination.Code) == 3 {
		out.From = &domain.Airport{Code: f.Origin.Code, City: optional(f.Origin.Municipality)}
		out.To = &domain.Airport{Code: f.Destination.Code, City: optional(f.Destination.Municipality)}
		out.FromCoord = validCoord(f.Origin.Latitude, f.Origin.Longitude)
		out.ToCoord = validCoord(f.Destination.Latitude, f.Destination.Longitude)
	}
	return out
}
func Lookup(client *http.Client, call string) (Route, time.Duration, time.Duration) {
	if !callPattern.MatchString(call) || call == "UNIDENT" {
		return Route{}, time.Hour, 0
	}
	var r routeResponse
	status, wait := request(client, routeURL+call, &r)
	switch status {
	case localHold:
		return Route{}, 0, wait
	case 200:
		return r.route(), 6 * time.Hour, 0
	case 400, 404:
		return Route{}, 30 * time.Minute, wait
	default:
		return Route{}, time.Minute, max(wait, time.Minute)
	}
}
