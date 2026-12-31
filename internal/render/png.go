// Package render draws the monochrome SkyWindow boarding pass.
package render

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"reflect"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
	"skywindow/internal/domain"
)

var bold, _ = opentype.Parse(gobold.TTF)
var italic, _ = opentype.Parse(gobolditalic.TTF)
var mono, _ = opentype.Parse(gomonobold.TTF)

type page struct{ *image.Gray }

func label(p *string) string {
	if p == nil || strings.TrimSpace(*p) == "" {
		return "—"
	}
	return strings.TrimSpace(*p)
}
func num(p *float64, unit string) string {
	if p == nil {
		return "—"
	}
	return fmt.Sprintf("%.0f %s", *p, unit)
}

// Centre on the ink bounds so that numerals, airport codes and units align.
func (p page) text(x, y, size, width int, s string, f *opentype.Font) {
	p.ink(x, y, size, width, s, f, image.Black)
}
func (p page) ink(x, y, size, width int, s string, f *opentype.Font, src image.Image) {
	for size >= 12 {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return
		}
		bounds, _ := font.BoundString(face, s)
		w := (bounds.Max.X - bounds.Min.X).Ceil()
		if w <= width {
			d := font.Drawer{Dst: p.Gray, Src: src, Face: face, Dot: fixed.P(x, y).Sub(bounds.Min.Add(bounds.Max).Div(fixed.I(2)))}
			d.DrawString(s)
			face.Close()
			return
		}
		face.Close()
		if size == 12 {
			r := []rune(s)
			s = string(r[:len(r)*width/w*9/10]) + "…"
		} else {
			size = max(12, size*width/w)
		}
	}
}

func (p page) center(y, size int, s string) { p.text(379, y, size, 634, s, mono) }
func (p page) rect(x, y, w, h int, c image.Image) {
	draw.Draw(p.Gray, image.Rect(x, y, x+w, y+h), c, image.Point{}, draw.Src)
}
func (p page) round(x, y, w, h, r int, c image.Image) {
	for i := 0; i < h; i++ {
		d := max(0, r-1-min(i, h-i-1))
		inset := r - int(math.Round(math.Sqrt(float64(r*r-d*d))))
		p.rect(x+inset, y+i, w-2*inset, 1, c)
	}
}
func (p page) dots(y int) {
	for x := 59; x <= 699; x += 16 {
		p.round(x-3, y-3, 7, 7, 3, image.Black)
	}
}

// Vertices are relative to the centre, with zero pointing up.
func (p page) icon(x, y, r int, degrees float64, points ...int) {
	z := vector.NewRasterizer(2*r, 2*r)
	sn, cs := math.Sincos(degrees * math.Pi / 180)
	for i := 0; i < len(points); i += 2 {
		a, b := float64(points[i]), float64(points[i+1])
		u, v := float32(float64(r)+a*cs-b*sn), float32(float64(r)+a*sn+b*cs)
		if i == 0 {
			z.MoveTo(u, v)
		} else {
			z.LineTo(u, v)
		}
	}
	z.ClosePath()
	z.Draw(p.Gray, image.Rect(x-r, y-r, x+r, y+r), image.Black, image.Point{})
}
func (p page) plane(y int) {
	p.icon(379, y, 52, 90, 0, -48, 5, -45, 8, -38, 8, -14, 44, 12, 44, 21, 8, 7, 6, 33, 18, 42, 18, 47, 0, 43, -18, 47, -18, 42, -6, 33, -8, 7, -44, 21, -44, 12, -8, -14, -8, -38, -5, -45)
}

func heading(a *domain.Aircraft) string {
	if a.Track == nil {
		return "—"
	}
	return fmt.Sprintf("%03d°", int(math.Round(*a.Track))%360)
}

func (p page) arrow(x, y, r int, degrees float64) {
	scale := float64(r) / 27.0
	pts := []int{0, -24, 20, -4, 15, 1, 4, -10, 4, 23, -4, 23, -4, -10, -15, 1, -20, -4}
	sp := make([]int, len(pts))
	for i, v := range pts {
		sp[i] = int(math.Round(float64(v) * scale))
	}
	p.icon(x, y, r, degrees, sp...)
}

func passRibbon(s domain.Current) string {
	if s.Aircraft == nil || s.Aircraft.Pass == nil {
		return ""
	}
	ps := s.Aircraft.Pass
	if s.Status == "last_seen" {
		if ps.MinDistanceKm != nil {
			return fmt.Sprintf("CLOSEST PASS  ·  %.1f km", *ps.MinDistanceKm)
		}
		return ""
	}
	var parts []string
	switch ps.Phase {
	case "approaching":
		tag := "APPROACHING"
		if ps.Inbound {
			tag = "INBOUND"
		}
		parts = append(parts, tag)
		if ps.ETALabel != nil && strings.TrimSpace(*ps.ETALabel) != "" {
			parts = append(parts, strings.TrimSpace(*ps.ETALabel))
		}
		if ps.ClosestDistanceKm != nil {
			parts = append(parts, fmt.Sprintf("EST. CLOSEST %.1f km", *ps.ClosestDistanceKm))
		}
	case "passing":
		parts = append(parts, "PASSING NOW")
		if ps.MinDistanceKm != nil {
			parts = append(parts, fmt.Sprintf("CLOSEST %.1f km", *ps.MinDistanceKm))
		} else if ps.ClosestDistanceKm != nil {
			parts = append(parts, fmt.Sprintf("EST. CLOSEST %.1f km", *ps.ClosestDistanceKm))
		}
	case "departing":
		parts = append(parts, "DEPARTING")
		if ps.MinDistanceKm != nil {
			parts = append(parts, fmt.Sprintf("CLOSEST %.1f km", *ps.MinDistanceKm))
		}
	default:
		return ""
	}
	return strings.Join(parts, "  ·  ")
}

func (p page) flight(s domain.Current, loc *time.Location) {
	a := s.Aircraft
	heli := isRotorcraft(a)
	name := strings.ToUpper(label(a.Airline))
	if heli {
		name = "HELICOPTER"
	} else if name == "—" {
		name = "SKY WINDOW"
	}
	ribbon := passRibbon(s)
	hasRibbon := ribbon != ""
	artBox := image.Rect(56, 48, 436, 104)
	nameY, badgeY, badgeH, qrTop := 78, 118, 58, 46
	if hasRibbon {
		artBox = image.Rect(56, 46, 436, 100)
		nameY, badgeY, badgeH, qrTop = 75, 114, 56, 44
	}
	if heli || !p.art(artBox, carrierCode(a), "airlines/mono") {
		p.text(246, nameY, 56, 380, name, italic)
	}
	no := label(a.FlightNo)
	if no == "—" {
		no = label(a.Callsign)
	}
	if a.Origin == nil && a.Destination == nil && label(a.FlightNo) == "—" && label(a.Callsign) != "—" {
		no = "CALLSIGN"
	}
	p.badge(56, badgeY, 248, badgeH, no)
	if u := a.FR24URL; u != nil && *u != "" {
		if dim := p.qr(624, qrTop, 128, *u); dim > 0 {
			p.text(624, qrTop+dim+16, 19, 140, "FR24", bold)
		}
	}
	if hasRibbon {
		p.round(52, 200, 654, 48, 10, image.Black)
		p.ink(379, 224, 24, 626, ribbon, bold, image.White)
		p.routeAt(a, loc, true)
		p.dots(434)
	} else {
		p.dots(204)
		p.routeAt(a, loc, false)
		p.dots(422)
	}
	p.position(s, loc, hasRibbon)
	p.dots(826)
	p.text(206, 866, 49, 302, num(a.Altitude, "m"), mono)
	p.text(552, 866, 49, 302, num(a.Speed, "km/h"), mono)
	x := 206
	if a.Track != nil && a.Arrow != nil {
		p.arrow(146, 925, 27, *a.Arrow)
		x += 30
	}
	p.text(x, 925, 40, 180, heading(a), mono)
	p.text(552, 925, 38, 302, label(a.Type), mono)
}

func (p page) badge(x, y, w, h int, no string) {
	p.round(x, y, w, h, 12, image.Black)
	p.round(x+4, y+4, w-8, h-8, 8, image.White)
	p.text(x+w/2, y+h/2, 42, w-24, no, mono)
}

func (p page) ticket(no string) {
	p.round(455, 50, 247, 88, 14, image.Black)
	p.round(459, 54, 239, 80, 10, image.White)
	for _, x := range []int{455, 702} {
		p.round(x-13, 81, 26, 26, 13, image.Black)
		p.round(x-9, 85, 18, 18, 9, image.White)
		if x == 455 {
			p.rect(x-14, 80, 14, 28, image.White)
		} else {
			p.rect(x, 80, 14, 28, image.White)
		}
	}
	p.text(579, 94, 54, 201, no, mono)
	p.dots(161)
}

func (p page) routeAt(a *domain.Aircraft, loc *time.Location, compact bool) {
	codeY, codeSize, cityY, citySize, idY, capY := 294, 140, 382, 38, 288, 378
	if compact {
		codeY, codeSize, cityY, citySize, idY, capY = 316, 136, 398, 36, 310, 394
	}
	airport := func(x int, v *domain.Airport) {
		code, city := "—", "—"
		if v != nil && v.Code != "" {
			code, city = v.Code, label(v.City)
		}
		p.text(x, codeY, codeSize, 260, code, bold)
		p.text(x, cityY, citySize, 298, city, mono)
	}
	if a.Origin == nil && a.Destination == nil {
		id, caption := label(a.Callsign), "ROUTE UNKNOWN"
		if isRotorcraft(a) {
			caption = "OBSERVED  " + a.PositionAt.In(loc).Format("15:04:05")
		}
		if id == "—" {
			id = label(a.Type)
			if id == "—" {
				id = "UNIDENTIFIED"
			}
		}
		p.text(379, idY, 96, 624, id, bold)
		p.center(capY, 32, caption)
	} else {
		airport(181, a.Origin)
		airport(577, a.Destination)
		if isRotorcraft(a) {
			p.icon(379, codeY, 40, 90, 0, -36, 28, -8, 21, -1, 5, -17, 5, 34, -5, 34, -5, -17, -21, -1, -28, -8)
		} else {
			p.plane(codeY)
		}
	}
}

func (p page) position(s domain.Current, loc *time.Location, compact bool) {
	a := s.Aircraft
	banner := positionNotice(s)
	artTop := 430
	if compact {
		artTop = 442
	}
	box := image.Rect(50, artTop, 708, 636)
	hasArt := false
	if feedNotice(s.Feed) != "" {
		p.feedPanel(s, loc, artTop+6)
	} else if banner != "" {
		p.band(artTop+66, banner)
		p.center(artTop+156, 36, "OBSERVED  "+a.PositionAt.In(loc).Format("02 Jan 15:04:05"))
	} else {
		if isRotorcraft(a) {
			box = image.Rect(80, artTop, 678, 622)
		}
		hasArt = p.art(box, aircraftArt(a), aircraftDirs...)
	}
	y := 696
	if !hasArt && banner == "" {
		y = 568
	}
	p.text(379, y, 152, 622, fmt.Sprintf("%.1f km", a.Distance), bold)
	if banner == "" && a.Pass != nil && a.Pass.RelativeSector != nil && strings.TrimSpace(*a.Pass.RelativeSector) != "" {
		ref := "HOME"
		if s.Reference == "HND" {
			ref = "HND"
		}
		text := strings.TrimSpace(*a.Pass.RelativeSector) + "  ·  FROM " + ref
		capY := y + 88
		if a.Pass.RelativeDeg != nil {
			const size, arrowR, gap = 27, 17, 14
			w := 0
			if face, err := opentype.NewFace(mono, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull}); err == nil {
				bounds, _ := font.BoundString(face, text)
				w = min(560, (bounds.Max.X - bounds.Min.X).Ceil())
				face.Close()
			}
			total := arrowR*2 + gap + w
			startX := 379 - total/2
			p.arrow(startX+arrowR, capY, arrowR, *a.Pass.RelativeDeg)
			p.textLeft(startX+arrowR*2+gap, capY, size, 560, text, mono, image.Black)
		} else {
			p.center(capY, 27, text)
		}
	} else {
		caption := "F R O M   H O M E"
		if s.Reference == "HND" {
			caption = "FROM HANEDA AIRPORT"
		}
		if banner != "" {
			caption = "LAST DISTANCE FROM HOME"
			if s.Reference == "HND" {
				caption = "LAST DISTANCE FROM HND"
			}
		}
		p.center(y+90, 29, caption)
	}
	if !hasArt && banner == "" {
		p.center(730, 30, "LAST REPORT  "+a.PositionAt.In(loc).Format("15:04:05"))
	}
}

var frame = sync.OnceValue(func() *image.Gray {
	p := page{image.NewGray(image.Rect(0, 0, 758, 1024))}
	p.rect(0, 0, 758, 1024, image.White)
	p.round(21, 21, 716, 982, 28, image.Black)
	p.round(26, 26, 706, 972, 23, image.White)

	return p.Gray
})

// SameFrame ignores metadata that is never drawn. All snapshots are immutable.
func SameFrame(a, b domain.Current) bool {
	project := func(s domain.Current) domain.Current {
		s.Revision, s.Version, s.Ranking, s.Candidates = 0, 0, "", nil
		if s.Aircraft != nil || (s.Saver == nil && feedNotice(s.Feed) == "") {
			s.GeneratedAt = time.Time{}
		} else {
			s.GeneratedAt = s.GeneratedAt.Truncate(time.Minute)
		}
		if s.Aircraft != nil {
			s.Track = nil
			x := *s.Aircraft
			x.PositionAt = x.PositionAt.Truncate(time.Second)
			// Without an illustration the fallback caption shows LAST REPORT.
			if positionNotice(s) == "" && !isRotorcraft(&x) && hasAircraftTile(&x) {
				x.PositionAt = time.Time{}
			}
			if x.Pass != nil {
				ps := *x.Pass
				// Ignore per-second countdown fields that are never drawn on e-ink.
				ps.ClosestAt = nil
				ps.ETASec = nil
				ps.BearingDeg = nil
				if positionNotice(s) != "" {
					ps.RelativeDeg = nil
					ps.RelativeSector = nil
				}
				x.Pass = &ps
			}
			s.Aircraft = &x
		}
		if s.Saver != nil {
			v := *s.Saver
			if v.View != "recent" {
				v.Recent = nil
			}
			if v.Weather != nil {
				w := *v.Weather
				w.ObservedAt = time.Time{}
				v.Weather = &w
			}
			s.Saver = &v
		}
		return s
	}
	return reflect.DeepEqual(project(a), project(b))
}

func PNG(s domain.Current) []byte {
	bg := frame()
	p := page{image.NewGray(bg.Bounds())}
	copy(p.Pix, bg.Pix)
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		loc = time.UTC
	}
	top := strings.ToUpper(s.Mode)
	if s.Source == "mock" {
		top = "DEMO  /  " + top
	}
	if s.Reference == "HND" {
		top += "  /  TOKYO HND"
	}
	if s.Feed != "ok" && s.Feed != "" && feedNotice(s.Feed) == "" {
		top += "  /  " + strings.ToUpper(strings.ReplaceAll(s.Feed, "_", " "))
	}
	// The control page carries the provider attribution and clickable links.
	if feedNotice(s.Feed) != "" && s.Aircraft == nil {
		p.window(s.GeneratedAt.In(loc), "cloudy")
		p.rect(52, 738, 654, 3, image.Black)
		p.feedPanel(s, loc, 742)
		p.rect(52, 929, 654, 3, image.Black)
		if s.Track != nil {
			top += "  /  " + s.Track.FlightNo
		}
		p.center(963, 25, top)
	} else if s.Saver != nil && s.Aircraft == nil {
		p.screensaver(s, loc, top)
	} else {
		p.center(970, 21, top)
		if a := s.Aircraft; a != nil {
			p.flight(s, loc)
		} else {
			p.notice(s)
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, p.Gray) != nil {
		return nil
	}
	return buf.Bytes()
}
