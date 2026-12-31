// Package provider supplies live adapters and a self-contained synthetic feed.
package provider

import (
	"fmt"
	"skywindow/internal/domain"
	"time"
)

func Demo() *domain.Engine {
	e, err := domain.New(domain.Home{Bearing: domain.Ptr(283.0), Timezone: "Europe/Helsinki"}, domain.Config{Radius: domain.DefaultRadiusKm, Age: 30})
	if err != nil {
		panic(err)
	}
	return e
}
func Matches(q domain.Search, generation int, now time.Time) []domain.Candidate {
	day := now.UTC().Truncate(24 * time.Hour)
	var out []domain.Candidate
	for i, no := range []string{"AY1337", "AY1337", "SK1898"} {
		from, to := "HEL", "LHR"
		if i == 2 {
			from, to = "FCO", "ARN"
		}
		if q.FlightNo != no || q.Origin != nil && *q.Origin != from {
			continue
		}
		id := fmt.Sprintf("demo-%d-%d", generation, i+1)
		out = append(out, domain.Candidate{Search: domain.Search{FlightNo: no, Origin: &from, FlightID: &id}, Destination: to, ScheduledAt: day.Add(time.Duration(570+i*360) * time.Minute)})
	}
	return out
}
func plane(now time.Time, second bool) domain.Observation {
	id, call, no, company, kind := "mock-a", "FIN1337", "AY1337", "Finnair", "Airbus A321"
	from, city, to, dest := "HEL", "Helsinki", "LHR", "London"
	height, speed, angle := 3280., 412., 13.
	if second {
		id, call, no, company, kind = "mock-b", "SAS1898", "SK1898", "SAS", "Airbus A320"
		from, city, to, dest = "FCO", "Rome", "ARN", "Stockholm"
		height, speed, angle = 1200, 365, 193
	}
	return domain.Observation{Details: domain.Details{ID: id, Callsign: &call, FlightNo: &no, Airline: &company, Type: &kind,
		Origin: &domain.Airport{Code: from, City: &city}, Destination: &domain.Airport{Code: to, City: &dest},
		Altitude: &height, Speed: &speed, Track: &angle, PositionAt: now.Add(-5 * time.Second)},
		Ground: domain.Ptr(false), Height: &height, Lat: domain.Ptr(.0216), Lon: domain.Ptr(0.)}
}

func DemoWeather(now time.Time) *domain.Weather {
	return &domain.Weather{Temp: 16, Code: 2, Condition: "Partly cloudy", WindSpeed: domain.Ptr(3.5), WindDirection: domain.Ptr(270.), ObservedAt: now.UTC().Truncate(time.Minute)}
}

// Frame generates a repeatable demonstration. In the cycle fixture, at 30s B takes over, at 45s
// the sky clears, and at 105s the screensaver replaces the last position.
func Frame(now time.Time, elapsed time.Duration, track *domain.Search, scenario string) domain.Frame {
	f := domain.Frame{Now: now, Feed: "ok", Weather: DemoWeather(now)}
	if track != nil && track.FlightID != nil {
		p := plane(now, track.FlightNo == "SK1898")
		p.FlightID = *track.FlightID
		p.Lat = domain.Ptr(1.)
		f.Planes = []domain.Observation{p}
		return f
	}
	a, b := plane(now, false), plane(now, true)
	period := 120
	if scenario == "flyby" {
		period = 150
	}
	t := int(elapsed.Seconds()) % period
	switch scenario {
	case "flyby":
		// Two straight tracks near the synthetic origin. Positions are fresh,
		// so the countdown is a function of simulated time alone.
		if t < 55 {
			a.PositionAt = now
			a.Track = domain.Ptr(180.)
			a.Lat = domain.Ptr((32 - float64(t)) * (*a.Speed / 3600) / 111.195)
			a.Lon = domain.Ptr(.008)
			f.Planes = append(f.Planes, a)
		}
		if t >= 12 && t < 60 {
			b.PositionAt = now
			b.Track = domain.Ptr(0.)
			b.Lat = domain.Ptr((float64(t) - 52) * (*b.Speed / 3600) / 111.195)
			b.Lon = domain.Ptr(-.005)
			f.Planes = append(f.Planes, b)
		}
		return f
	case "idle":
		return f
	case "offline":
		f.Feed = "offline"
		return f
	case "single":
		f.Planes = []domain.Observation{a}
		return f
	case "unknown":
		a.Origin = nil
		a.Destination = nil
		a.FlightNo = nil
		a.Airline = nil
		a.Track = nil
		f.Planes = []domain.Observation{a}
		return f
	}
	if t < 45 {
		a.Lat = domain.Ptr(.0216 + .001*float64(t))
		f.Planes = append(f.Planes, a)
		if t >= 10 {
			b.Lat = domain.Ptr(.035 - .0009*float64(t-10))
			f.Planes = append(f.Planes, b)
		}
	}
	return f
}
