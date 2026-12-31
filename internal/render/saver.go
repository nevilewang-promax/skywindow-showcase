package render

import (
	_ "embed"
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"skywindow/internal/domain"
)

//go:embed fonts/Tinos-Bold.ttf
var tinos []byte
var serif, _ = opentype.Parse(tinos)

func sky(condition string) string {
	c := strings.ToLower(condition)
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(c, word) {
				return true
			}
		}
		return false
	}
	switch {
	case has("snow", "sleet", "blizzard", "flurr"):
		return "snow"
	case has("rain", "shower", "drizzle", "storm"):
		return "rain"
	case has("fog", "mist", "haze"):
		return "fog"
	case has("overcast"):
		return "overcast"
	case has("cloud"):
		return "cloudy"
	case has("clear", "sun"):
		return "clear"
	}
	return "cloudy"
}

// Use city centres, never private coordinates. Approximate solar time with
// the annual equation of time and solar declination, in minutes and radians.
func windowScene(now time.Time, weather string) string {
	if weather != "clear" && weather != "cloudy" {
		return weather
	}
	h := float64(now.Hour()) + float64(now.Minute())/60
	rise, set := 7., 19.
	var lat, lon float64
	switch now.Location().String() {
	case "Europe/Helsinki":
		lat, lon = 60.17, 24.94
	case "Asia/Tokyo":
		lat, lon = 35.55, 139.78
	}
	if lat != 0 {
		g := 2 * math.Pi * float64(now.YearDay()-1) / 365
		eq := 229.18 * (.000075 + .001868*math.Cos(g) - .032077*math.Sin(g) - .014615*math.Cos(2*g) - .040849*math.Sin(2*g))
		dec := .006918 - .399912*math.Cos(g) + .070257*math.Sin(g) - .006758*math.Cos(2*g) + .000907*math.Sin(2*g) - .002697*math.Cos(3*g) + .00148*math.Sin(3*g)
		lat *= math.Pi / 180
		half := 12 / math.Pi * math.Acos((math.Sin(-.833*math.Pi/180)-math.Sin(lat)*math.Sin(dec))/(math.Cos(lat)*math.Cos(dec)))
		_, offset := now.Zone()
		noon := 12 + float64(offset)/3600 - lon/15 - eq/60
		rise, set = noon-half, noon+half
	}
	switch {
	case math.Abs(h-rise) <= .75:
		return "sunrise"
	case math.Abs(h-set) <= .75:
		return "sunset"
	case h < rise || h > set:
		return "night"
	}
	return weather
}

func (p page) weatherIcon(k string, x, y int) {
	circle := func(a, b, r int, c image.Image) { p.round(x+a-r, y+b-r, r*2, r*2, r, c) }
	switch k {
	case "night":
		circle(0, 0, 24, image.Black)
		circle(10, -8, 21, image.White)
	case "clear":
		circle(0, 0, 15, image.Black)
		circle(0, 0, 11, image.White)
		for i := 0; i < 8; i++ {
			p.icon(x, y, 31, float64(i*45), -2, -29, 2, -29, 2, -20, -2, -20)
		}
	case "snow":
		for i := 0; i < 6; i++ {
			p.icon(x, y, 31, float64(i*60), -2, 1, -2, -14, -10, -21, -7, -24, -2, -19, -2, -29, 2, -29, 2, -19, 7, -24, 10, -21, 2, -14, 2, 1)
		}
	case "fog":
		for i := -2; i <= 2; i++ {
			p.round(x-28+4*(i%2), y+i*9-2, 56, 4, 2, image.Black)
		}
	default:
		if k == "rain" {
			y -= 7
		}
		if k == "overcast" {
			circle(14, -8, 15, image.Black)
			circle(14, -8, 11, image.White)
		}
		for i, c := range []image.Image{image.Black, image.White} {
			n := 4 * i
			circle(-17, 5, 14-n, c)
			circle(-1, -2, 18-n, c)
			circle(17, 5, 14-n, c)
			p.rect(x-17, y+2, 34, 17-n, c)
		}
		if k == "rain" {
			for i := -1; i <= 1; i++ {
				p.icon(x+15*i, y+26, 9, 20, -2, -5, 2, -5, 2, 6, -2, 6)
			}
		}
	}
}

func (p page) window(now time.Time, scene string) {
	title := func(y, size int, text string) { p.text(379, y, size, 658, text, serif) }
	title(59, 38, "SKY WINDOW")
	title(192, 295, now.Format("15:04"))
	title(323, 49, strings.ToUpper(now.Format("Mon 02 Jan 2006")))
	p.art(image.Rect(26, 361, 732, 721), scene, "weather")
}

func (p page) textLeft(x, y, size, width int, s string, f *opentype.Font, src image.Image) {
	for size >= 12 {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return
		}
		bounds, _ := font.BoundString(face, s)
		w := (bounds.Max.X - bounds.Min.X).Ceil()
		if w <= width {
			midY := (bounds.Min.Y + bounds.Max.Y) / 2
			d := font.Drawer{Dst: p.Gray, Src: src, Face: face, Dot: fixed.P(x, y).Sub(fixed.Point26_6{X: bounds.Min.X, Y: midY})}
			d.DrawString(s)
			face.Close()
			return
		}
		face.Close()
		if size == 12 {
			r := []rune(s)
			s = string(r[:max(1, len(r)*width/w*9/10)]) + "…"
		} else {
			size = max(12, size*width/w)
		}
	}
}

func (p page) textRight(x, y, size, width int, s string, f *opentype.Font, src image.Image) {
	for size >= 12 {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return
		}
		bounds, _ := font.BoundString(face, s)
		w := (bounds.Max.X - bounds.Min.X).Ceil()
		if w <= width {
			midY := (bounds.Min.Y + bounds.Max.Y) / 2
			d := font.Drawer{Dst: p.Gray, Src: src, Face: face, Dot: fixed.P(x, y).Sub(fixed.Point26_6{X: bounds.Max.X, Y: midY})}
			d.DrawString(s)
			face.Close()
			return
		}
		face.Close()
		if size == 12 {
			r := []rune(s)
			s = string(r[:max(1, len(r)*width/w*9/10)]) + "…"
		} else {
			size = max(12, size*width/w)
		}
	}
}

func weatherCondition(w *domain.Weather, k string) string {
	condition := strings.TrimSpace(w.Condition)
	for _, r := range condition {
		if r > 127 {
			return strings.ToUpper(k[:1]) + k[1:]
		}
	}
	return condition
}

func (p page) recentScreensaver(s domain.Current, loc *time.Location, footer string) {
	v := s.Saver
	now := s.GeneratedAt.In(loc)
	p.textLeft(56, 62, 30, 300, "SKY WINDOW", serif, image.Black)
	p.textRight(702, 62, 26, 360, strings.ToUpper(now.Format("Mon 02 Jan 2006")), serif, image.Black)
	p.rect(52, 88, 654, 3, image.Black)

	if w := v.Weather; w != nil {
		k := sky(w.Condition)
		scene := windowScene(now, k)
		iconKey := k
		if scene == "night" && k == "clear" {
			iconKey = "night"
		}
		p.textLeft(56, 184, 172, 385, now.Format("15:04"), serif, image.Black)
		p.rect(456, 114, 3, 140, image.Black)
		p.weatherIcon(iconKey, 524, 152)
		p.textLeft(572, 152, 48, 130, fmt.Sprintf("%d°C", int(math.Round(w.Temp))), serif, image.Black)
		p.text(580, 206, 28, 224, weatherCondition(w, k), serif)
		if w.WindSpeed != nil {
			p.text(580, 240, 24, 224, fmt.Sprintf("%.1f m/s", *w.WindSpeed), mono)
		}
	} else {
		p.text(379, 184, 190, 640, now.Format("15:04"), serif)
	}

	p.rect(52, 276, 654, 4, image.Black)
	p.textLeft(56, 314, 30, 420, "RECENT FLIGHTS", bold, image.Black)
	p.textRight(702, 314, 26, 240, fmt.Sprintf("%d TODAY", v.Count), mono, image.Black)
	p.rect(52, 344, 654, 2, image.Black)

	ref := "HOME"
	if s.Reference == "HND" {
		ref = "HND"
	}
	n := min(len(v.Recent), 5)
	for i := 0; i < n; i++ {
		f := v.Recent[i]
		y := 404 + i*118
		if i > 0 {
			p.dots(y - 59)
		}
		id := label(f.FlightNo)
		if id == "—" {
			id = label(f.Callsign)
		}
		if id == "—" {
			id = label(f.Type)
		}
		if id == "—" {
			id = "UNKNOWN"
		}
		route, routeSize, routeFont := "ROUTE UNKNOWN", 26, mono
		if f.Origin != nil || f.Destination != nil {
			route, routeSize, routeFont = label(f.Origin)+" → "+label(f.Destination), 40, bold
		}
		var parts []string
		if al := strings.ToUpper(label(f.Airline)); al != "—" {
			parts = append(parts, al)
		}
		if tp := label(f.Type); tp != "—" && tp != id {
			parts = append(parts, tp)
		}
		sub := strings.Join(parts, " · ")
		if sub == "" {
			if cs := label(f.Callsign); cs != "—" && cs != id {
				sub = cs
			} else {
				sub = "NEARBY AIRCRAFT"
			}
		}
		tm := f.SeenAt.In(loc).Format("15:04")
		dist := fmt.Sprintf("%.1f km FROM %s", f.MinDistance, ref)

		if i == 0 {
			p.round(52, y-40, 654, 82, 12, image.Black)
			p.textLeft(72, y-12, 38, 175, id, bold, image.White)
			p.ink(388, y-12, routeSize, 260, route, routeFont, image.White)
			p.textRight(686, y-12, 32, 130, tm, mono, image.White)
			p.textLeft(72, y+22, 22, 350, sub, mono, image.White)
			p.textRight(686, y+22, 22, 210, dist, mono, image.White)
		} else {
			p.textLeft(62, y-12, 36, 175, id, bold, image.Black)
			p.text(388, y-12, min(routeSize, 38), 260, route, routeFont)
			p.textRight(696, y-12, 30, 130, tm, mono, image.Black)
			p.textLeft(62, y+22, 22, 350, sub, mono, image.Black)
			p.textRight(696, y+22, 22, 210, dist, mono, image.Black)
		}
	}

	if s.Source == "mock" || s.Reference != "" || (s.Feed != "" && s.Feed != "ok") {
		p.center(970, 17, footer)
	}
}

func (p page) screensaver(s domain.Current, loc *time.Location, footer string) {
	v := s.Saver
	if v.View == "destination" && v.Story != nil {
		p.story(v.Story, storyLayout)
		return
	}
	if v.View == "recent" && len(v.Recent) > 0 {
		p.recentScreensaver(s, loc, footer)
		return
	}
	if v.Report != nil {
		p.report(v.Report)
		return
	}
	k := "cloudy"
	if v.Weather != nil {
		k = sky(v.Weather.Condition)
	}
	now := s.GeneratedAt.In(loc)
	scene := windowScene(now, k)
	p.window(now, scene)
	if w := v.Weather; w != nil {
		condition := weatherCondition(w, k)
		label := fmt.Sprintf("%d°C   %s", int(math.Round(w.Temp)), condition)
		if w.WindSpeed != nil {
			label += fmt.Sprintf("   %.1f m/s", *w.WindSpeed)
		}
		width := 526
		if face, err := opentype.NewFace(serif, &opentype.FaceOptions{Size: 47, DPI: 72, Hinting: font.HintingFull}); err == nil {
			width = min(width, font.MeasureString(face, label).Ceil())
			face.Close()
		}
		if scene == "night" && k == "clear" {
			k = "night"
		}
		p.weatherIcon(k, 367-width/2, 762)
		p.text(422, 762, 47, 526, label, serif)
	}
	line := func(y int) { p.rect(52, y, 654, 3, image.Black) }
	top := 807
	if v.Weather == nil {
		top = 738
	}
	line(top)
	line(929)
	p.rect(378, top+12, 3, 905-top, image.Black)
	last := "—"
	if v.Last != nil {
		last = v.Last.In(loc).Format("15:04")
	}
	for i, item := range []struct{ name, value string }{{"AIRCRAFT TODAY", fmt.Sprint(v.Count)}, {"LAST SEEN", last}} {
		x := 215 + i*328
		p.text(x, top+(929-top)/4, 31, 306, item.name, serif)
		p.text(x, top+(929-top)*2/3, 86, 301, item.value, serif)
	}
	if s.Source == "mock" || s.Reference != "" || (s.Feed != "" && s.Feed != "ok") {
		p.text(379, 957, 31, 658, "NO AIRCRAFT NEARBY", serif)
		p.center(984, 17, footer)
	} else {
		p.text(379, 965, 31, 658, "NO AIRCRAFT NEARBY", serif)
	}
}
