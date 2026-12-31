package domain

import (
	"math"
	"strings"
	"time"
)

type SkyReport struct {
	Period   string   `json:"period"`
	Start    string   `json:"startDate"`
	End      string   `json:"endDate"`
	Flights  int      `json:"flights"`
	Airlines int      `json:"airlines"`
	Types    int      `json:"aircraftTypes"`
	Closest  *float64 `json:"closestKm"`
	Lowest   *int     `json:"lowestM"`
	Peak     *int     `json:"busiestHour"`
	Hours    [24]int  `json:"hourly"`
}

type DayStats struct {
	Unlisted        map[string]int `json:"unlisted,omitempty"`
	Flights         int
	Airlines, Types map[string]bool
	Closest         *float64
	Lowest          *int
	Hours           [24]int
}

func (d *Daily) stats() *DayStats {
	if d.History == nil {
		d.History = map[string]*DayStats{}
	}
	if d.History[d.Day] == nil {
		d.History[d.Day] = &DayStats{Airlines: map[string]bool{}, Types: map[string]bool{}}
	}
	return d.History[d.Day]
}

func addName(set map[string]bool, value *string) bool {
	if value == nil {
		return false
	}
	key := strings.ToUpper(strings.TrimSpace(*value))
	if key == "" || set[key] {
		return false
	}
	set[key] = true
	return true
}

func (d *Daily) observe(o Observation, km float64, loc *time.Location) {
	stats := d.stats()
	if !d.Seen[o.ID] {
		stats.Hours[o.PositionAt.In(loc).Hour()]++
	}
	d.Record(o, km)
	stats.Flights = len(d.Seen)
	addName(stats.Airlines, o.Airline)
	addName(stats.Types, o.Type)
	if stats.Closest == nil || km < *stats.Closest {
		stats.Closest = Ptr(math.Round(km*10) / 10)
	}
	if o.Altitude != nil {
		m := int(math.Round(*o.Altitude))
		if stats.Lowest == nil || m < *stats.Lowest {
			stats.Lowest = Ptr(m)
			d.Version++
		}
	}
}

// Older databases lack first-seen hours and altitude. Leave those unknown.
func (d *Daily) RestoreStats() {
	if d.History[d.Day] != nil || len(d.Seen) == 0 {
		return
	}
	s := d.stats()
	s.Flights = len(d.Seen)
	for _, r := range d.Recent {
		addName(s.Airlines, r.Airline)
		addName(s.Types, r.Type)
		if s.Closest == nil || r.MinDistance < *s.Closest {
			s.Closest = Ptr(r.MinDistance)
		}
	}
}

func (d Daily) Report(period string, now time.Time) SkyReport {
	start := now
	switch period {
	case "weekly":
		start = now.AddDate(0, 0, -(int(now.Weekday())+6)%7)
	case "monthly":
		start = now.AddDate(0, 0, 1-now.Day())
	}
	r := SkyReport{Period: period, Start: start.Format(time.DateOnly), End: now.Format(time.DateOnly)}
	airlines, types := map[string]bool{}, map[string]bool{}
	for day, s := range d.History {
		if day < r.Start || day > r.End {
			continue
		}
		r.Flights += s.Flights
		for k := range s.Airlines {
			airlines[k] = true
		}
		for k := range s.Types {
			types[k] = true
		}
		for i, n := range s.Hours {
			r.Hours[i] += n
		}
		if s.Closest != nil && (r.Closest == nil || *s.Closest < *r.Closest) {
			r.Closest = s.Closest
		}
		if s.Lowest != nil && (r.Lowest == nil || *s.Lowest < *r.Lowest) {
			r.Lowest = s.Lowest
		}
	}
	r.Airlines = len(airlines)
	r.Types = len(types)
	for i, n := range r.Hours {
		if n > 0 && (r.Peak == nil || n > r.Hours[*r.Peak]) {
			r.Peak = Ptr(i)
		}
	}
	return r
}

func (d Daily) rotate(v *Saver, now time.Time) {
	views := []string{"weather"}
	if len(v.Recent) > 0 {
		views = append(views, "recent")
	}
	story := DestinationStory(d.Recent[d.DisplayedID], now)
	if story != nil {
		views = append(views, "destination")
	}
	if now.Hour() >= 22 && d.Report("daily", now).Flights > 0 {
		views = append(views, "daily")
	}
	if now.Weekday() == time.Sunday && now.Hour() >= 18 && d.Report("weekly", now).Flights > 0 {
		views = append(views, "weekly")
	}
	if now.AddDate(0, 0, 1).Day() == 1 && d.Report("monthly", now).Flights > 0 {
		views = append(views, "monthly")
	}
	v.View = views[(now.Hour()*60+now.Minute())%len(views)]
	switch v.View {
	case "destination":
		v.Story = story
	case "daily", "weekly", "monthly":
		v.Report = Ptr(d.Report(v.View, now))
	}
}
