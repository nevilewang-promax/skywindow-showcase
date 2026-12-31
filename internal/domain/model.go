package domain

import (
	"math"
	"strings"
	"time"
	_ "time/tzdata"
)

func Ptr[T any](v T) *T { return &v }

type Airport struct {
	Code string  `json:"code"`
	City *string `json:"city"`
}

type Details struct {
	Helicopter  bool      `json:"helicopter,omitempty"`
	ID          string    `json:"aircraftId"`
	Callsign    *string   `json:"callsign"`
	FlightNo    *string   `json:"flightNo"`
	Airline     *string   `json:"airline"`
	Origin      *Airport  `json:"origin"`
	Destination *Airport  `json:"destination"`
	Type        *string   `json:"aircraftType"`
	Altitude    *float64  `json:"altitudeM"`
	Speed       *float64  `json:"speedKmh"`
	Track       *float64  `json:"groundTrackDeg"`
	PositionAt  time.Time `json:"positionAt"`
}
type Observation struct {
	Details
	FlightID        string   `json:"flightId"`
	Lat             *float64 `json:"latitude"`
	Lon             *float64 `json:"longitude"`
	Ground          *bool    `json:"onGround"`
	Height          *float64 `json:"relativeHeightM"`
	EllipsoidHeight *float64 `json:"ellipsoidHeightM,omitempty"`
}
type Pass struct {
	Phase             string     `json:"phase,omitempty"`
	Inbound           bool       `json:"inbound,omitempty"`
	ClosestDistanceKm *float64   `json:"closestDistanceKm"`
	ClosestAt         *time.Time `json:"closestAt"`
	ETASec            *int       `json:"etaSec"`
	ETALabel          *string    `json:"etaLabel"`
	MinDistanceKm     *float64   `json:"minDistanceKm"`
	BearingDeg        *float64   `json:"bearingDeg"`
	RelativeDeg       *float64   `json:"relativeDeg"`
	RelativeSector    *string    `json:"relativeSector"`
}

type Aircraft struct {
	Details
	Distance float64  `json:"distanceKm"`
	Arrow    *float64 `json:"arrowDeg"`
	FR24URL  *string  `json:"fr24Url"`
	Pass     *Pass    `json:"pass,omitempty"`
}

// FR24URL builds a short Flightradar24 tracking URL from callsign (preferred)
// or commercial flight number. Returns nil when no usable identifier exists.
func FR24URL(callsign, flightNo *string) *string {
	for _, src := range []*string{callsign, flightNo} {
		if src == nil {
			continue
		}
		code := strings.Map(func(r rune) rune {
			if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, strings.ToUpper(strings.TrimSpace(*src)))
		if code != "" {
			return Ptr("https://fr24.com/" + code)
		}
	}
	return nil
}

type Search struct {
	FlightNo string  `json:"flightNo"`
	Origin   *string `json:"origin"`
	FlightID *string `json:"flightId"`
}
type Candidate struct {
	Search
	Destination string    `json:"destination"`
	ScheduledAt time.Time `json:"scheduledAt"`
}
type Weather struct {
	Code          int       `json:"weatherCode"`
	WindSpeed     *float64  `json:"windSpeedMs"`
	WindDirection *float64  `json:"windDirectionDeg"`
	Temp          float64   `json:"temperatureC"`
	Condition     string    `json:"condition"`
	ObservedAt    time.Time `json:"observedAt"`
}
type RecentFlight struct {
	ID          string    `json:"aircraftId"`
	Callsign    *string   `json:"callsign"`
	FlightNo    *string   `json:"flightNo"`
	Airline     *string   `json:"airline"`
	Origin      *string   `json:"origin"`
	Destination *string   `json:"destination"`
	Type        *string   `json:"aircraftType"`
	MinDistance float64   `json:"minDistanceKm"`
	SeenAt      time.Time `json:"seenAt"`
}

type Saver struct {
	Story   *Story         `json:"story,omitempty"`
	Report  *SkyReport     `json:"report,omitempty"`
	View    string         `json:"view"`
	Weather *Weather       `json:"weather"`
	Count   int            `json:"aircraftToday"`
	Last    *time.Time     `json:"lastSeenAt"`
	Recent  []RecentFlight `json:"recentAircraft"`
}

type Today struct {
	Timezone string         `json:"timezone"`
	Date     string         `json:"date"`
	Count    int            `json:"count"`
	Last     *time.Time     `json:"lastSeenAt"`
	Aircraft []RecentFlight `json:"aircraft"`
}
type Current struct {
	Ranking     string      `json:"ranking,omitempty"`
	Reference   string      `json:"reference,omitempty"`
	Version     int         `json:"version"`
	Revision    uint64      `json:"revision"`
	GeneratedAt time.Time   `json:"generatedAt"`
	Timezone    string      `json:"timezone"`
	Source      string      `json:"source"`
	Mode        string      `json:"mode"`
	Status      string      `json:"status"`
	Saver       *Saver      `json:"screensaver"`
	Feed        string      `json:"feed"`
	Track       *Search     `json:"track"`
	Candidates  []Candidate `json:"candidates"`
	Aircraft    *Aircraft   `json:"aircraft"`
}

type Home struct {
	EllipsoidHeight *float64 `json:"ellipsoidHeightM,omitempty"`
	Lat             float64  `json:"latitude"`
	Lon             float64  `json:"longitude"`
	Bearing         *float64 `json:"viewBearingDeg"`
	Timezone        string   `json:"timezone"`
}

const DefaultRadiusKm = 8.0

type Config struct {
	Radius float64 `json:"radiusKm"`
	Age    int     `json:"maxAgeSec"`
}
type Frame struct {
	Now     time.Time     `json:"now"`
	Feed    string        `json:"feed"`
	Planes  []Observation `json:"observations"`
	Weather *Weather      `json:"weather"`
}

// A mock or normalized provider can supply a relative height directly.
// Pressure altitude is display-only and cannot substitute for either input.
func (h Home) relativeHeight(o Observation) *float64 {
	if o.Height != nil {
		return o.Height
	}
	if h.EllipsoidHeight == nil || o.EllipsoidHeight == nil {
		return nil
	}
	return Ptr(*o.EllipsoidHeight - *h.EllipsoidHeight)
}

func (h Home) distance(o Observation) float64 {
	const rad = math.Pi / 180
	a, b := math.Sin((*o.Lat-h.Lat)*rad/2), math.Sin((*o.Lon-h.Lon)*rad/2)
	return 12742 * math.Asin(math.Sqrt(math.Min(1, a*a+math.Cos(h.Lat*rad)*math.Cos(*o.Lat*rad)*b*b)))
}
func (h Home) WithinHEL(radius float64) bool {
	return h.distance(Observation{Lat: Ptr(60.3179), Lon: Ptr(24.9496)})+radius <= 185.2
}
func (o Observation) valid(now time.Time, c Config) bool {
	age := now.Sub(o.PositionAt)
	return o.ID != "" && o.Lat != nil && o.Lon != nil && math.Abs(*o.Lat) <= 90 && math.Abs(*o.Lon) <= 180 && age >= 0 && age <= time.Duration(c.Age)*time.Second
}
func (h Home) display(o Observation, d float64) *Aircraft {
	a := &Aircraft{Details: o.Details, Distance: math.Round(d*10) / 10}
	a.PositionAt = a.PositionAt.UTC()
	if a.Speed != nil {
		a.Speed = Ptr(math.Round(*a.Speed))
	}
	if a.Altitude != nil {
		a.Altitude = Ptr(math.Round(*a.Altitude))
	}
	if a.Track != nil {
		if *a.Track < 0 || *a.Track >= 360 {
			a.Track = nil
		} else if h.Bearing != nil {
			a.Arrow = Ptr(math.Mod(*a.Track-*h.Bearing+360, 360))
		}
	}
	return a
}
