package domain

import (
	"math"
	"time"
)

// AutoInterval uses the last successful observation, not its age at the next
// tick. An aircraft must not cause a longer wait simply by aging out.
func (e *Engine) AutoInterval(f Frame, now time.Time) int {
	base := e.Policy.PollInterval
	if f.Feed != "ok" || f.Now.IsZero() {
		return base
	}
	hour := now.In(e.Loc).Hour()
	idle := 30
	if hour < 6 {
		idle = 60
	}
	if base >= idle {
		return base
	}
	for _, o := range f.Planes {
		if o.Ground == nil || *o.Ground || !o.valid(f.Now, e.Config) {
			continue
		}
		d := e.Home.distance(o)
		if d <= e.Config.Radius || e.inbound(o, d) {
			return base
		}
	}
	return idle
}

// Estimate whether the straight ground track intersects the search circle
// within two minutes. With missing motion data, keep a small buffer.
func (e *Engine) inbound(o Observation, d float64) bool {
	if o.Speed == nil || o.Track == nil || *o.Track < 0 || *o.Track >= 360 {
		return d <= e.Config.Radius+5
	}
	reach := *o.Speed / 30
	if reach <= 0 || d > e.Config.Radius+reach {
		return false
	}
	const rad = math.Pi / 180
	lat, home, delta := *o.Lat*rad, e.Home.Lat*rad, (e.Home.Lon-*o.Lon)*rad
	toHome := math.Atan2(math.Sin(delta)*math.Cos(home), math.Cos(lat)*math.Sin(home)-math.Sin(lat)*math.Cos(home)*math.Cos(delta))
	along := d * math.Cos(*o.Track*rad-toHome)
	if along <= 0 {
		return false
	}
	travel := min(along, reach)
	return d*d-2*travel*along+travel*travel <= e.Config.Radius*e.Config.Radius
}
