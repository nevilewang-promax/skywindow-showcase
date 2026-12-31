package domain

import (
	"fmt"
	"math"
	"time"
)

var relativeSectors = [8]string{
	"FRONT", "RIGHT FRONT", "RIGHT", "RIGHT BACK",
	"BACK", "LEFT BACK", "LEFT", "LEFT FRONT",
}

func bearingRad(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	p1, p2, dLon := lat1*rad, lat2*rad, (lon2-lon1)*rad
	return math.Atan2(math.Sin(dLon)*math.Cos(p2), math.Cos(p1)*math.Sin(p2)-math.Sin(p1)*math.Cos(p2)*math.Cos(dLon))
}

func sectorName(relDeg float64) string {
	idx := int(math.Floor((math.Mod(relDeg+360, 360)+22.5)/45)) % 8
	return relativeSectors[idx]
}

// FormatETALabel quantizes seconds until closest approach into e-ink friendly
// buckets so Kindle ETag/304 refreshes stay calm instead of ticking every second.
func FormatETALabel(etaSec int) string {
	switch {
	case etaSec <= 15:
		return "NOW"
	case etaSec <= 30:
		return "< 30s"
	case etaSec <= 90:
		return "~1 min"
	case etaSec <= 150:
		return "~2 min"
	default:
		return fmt.Sprintf("~%d min", (etaSec+30)/60)
	}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// inboundApproach reports whether an out-of-radius aircraft with valid speed
// and ground track is projected to enter the search radius within 2 minutes,
// returning the estimated seconds until closest point of approach.
func (e *Engine) inboundApproach(o Observation, d float64) (float64, bool) {
	if o.Speed == nil || *o.Speed <= 0 || o.Track == nil || *o.Track < 0 || *o.Track >= 360 {
		return 0, false
	}
	reach := *o.Speed / 30 // 2 minutes in km (km/h / 30)
	if reach <= 0 || d > e.Config.Radius+reach {
		return 0, false
	}
	const rad = math.Pi / 180
	toHome := bearingRad(*o.Lat, *o.Lon, e.Home.Lat, e.Home.Lon)
	along := d * math.Cos(*o.Track*rad-toHome)
	if along <= 0 {
		return 0, false
	}
	travel := min(along, reach)
	if d*d-2*travel*along+travel*travel > e.Config.Radius*e.Config.Radius {
		return 0, false
	}
	return along / (*o.Speed / 3600), true
}

func (h Home) predictPass(o Observation, d float64, now time.Time, inbound bool, minDist *float64) *Pass {
	p := &Pass{Inbound: inbound}
	if o.Lat != nil && o.Lon != nil {
		brg := math.Mod(bearingRad(h.Lat, h.Lon, *o.Lat, *o.Lon)*180/math.Pi+360, 360)
		p.BearingDeg = Ptr(round1(brg))
		if h.Bearing != nil {
			rel := math.Mod(brg-*h.Bearing+360, 360)
			p.RelativeDeg = Ptr(round1(rel))
			p.RelativeSector = Ptr(sectorName(rel))
		}
	}
	if minDist != nil {
		p.MinDistanceKm = Ptr(round1(*minDist))
	}
	if o.Speed == nil || *o.Speed <= 0 || o.Track == nil || *o.Track < 0 || *o.Track >= 360 || o.Lat == nil || o.Lon == nil {
		return p
	}
	const rad = math.Pi / 180
	toHome := bearingRad(*o.Lat, *o.Lon, h.Lat, h.Lon)
	along := d * math.Cos(*o.Track*rad-toHome)
	speedKms := *o.Speed / 3600
	elapsed := math.Max(0, now.Sub(o.PositionAt).Seconds())
	remAlong := along - speedKms*elapsed
	closestKm := math.Sqrt(math.Max(0, d*d-along*along))

	if inbound {
		eta := max(0, int(math.Round(remAlong/speedKms)))
		at := now.Add(time.Duration(eta) * time.Second).UTC()
		p.Phase = "approaching"
		p.ClosestDistanceKm = Ptr(round1(closestKm))
		p.ClosestAt = &at
		p.ETASec = &eta
		p.ETALabel = Ptr(FormatETALabel(eta))
		return p
	}

	if remAlong > 0 {
		eta := max(0, int(math.Round(remAlong/speedKms)))
		at := now.Add(time.Duration(eta) * time.Second).UTC()
		p.ClosestDistanceKm = Ptr(round1(closestKm))
		p.ClosestAt = &at
		p.ETASec = &eta
		if eta <= 15 || remAlong <= 1.0 {
			p.Phase = "passing"
			p.ETALabel = Ptr("NOW")
		} else {
			p.Phase = "approaching"
			p.ETALabel = Ptr(FormatETALabel(eta))
		}
		return p
	}

	if -remAlong <= 1.0 {
		zero := 0
		p.Phase = "passing"
		p.ETASec = &zero
		p.ETALabel = Ptr("NOW")
		return p
	}

	p.Phase = "departing"
	return p
}

func (e *Engine) clearPass() {
	e.passID = ""
	e.passMin = 0
	e.passInbound = false
}
