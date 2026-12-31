package render

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	"skywindow/design"
	"skywindow/internal/domain"
)

// Pick one composition for the life of the service, preserving SameFrame.
var storyLayout = strings.ToUpper(strings.TrimSpace(os.Getenv("SKYWINDOW_STORY_LAYOUT")))

type cityTile struct {
	name string
	size image.Point
}

var cityTiles sync.Map

// A single illustration has different target dimensions in the three layouts.
func (p page) cityArt(box image.Rectangle, name string) {
	if name == "generic" || name == "" {
		p.cityFallback(box)
		return
	}
	k := cityTile{name, box.Size()}
	cached, ok := cityTiles.Load(k)
	if !ok {
		data, err := design.Assets.ReadFile("cities/" + name + ".png")
		if err != nil {
			p.cityFallback(box)
			return
		}
		src, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			p.cityFallback(box)
			return
		}
		w, h := box.Dx(), box.Dy()
		b := src.Bounds()
		if w*b.Dy() > h*b.Dx() {
			w = h * b.Dx() / b.Dy()
		} else {
			h = w * b.Dy() / b.Dx()
		}
		tile := image.NewGray(image.Rect(0, 0, w, h))
		draw.Draw(tile, tile.Bounds(), image.White, image.Point{}, draw.Src)
		draw.CatmullRom.Scale(tile, tile.Bounds(), src, b, draw.Over, nil)
		cached, _ = cityTiles.LoadOrStore(k, tile)
	}
	tile := cached.(*image.Gray)
	pos := box.Min.Add(box.Size().Sub(tile.Bounds().Size()).Div(2))
	draw.Draw(p.Gray, tile.Bounds().Add(pos), tile, image.Point{}, draw.Src)
}

// Airline emblem with an orbit around a wireframe globe.
func (p page) cityFallback(box image.Rectangle) {
	y := (box.Min.Y + box.Max.Y) / 2
	radius := float64(box.Dy()) * .397
	for i := 0; i < 1200; i++ {
		sn, cs := math.Sincos(float64(i) * math.Pi / 600)
		for j := -2; j <= 2; j++ {
			lat := float64(j) * math.Pi / 6
			x := 379 + int(radius*math.Cos(lat)*cs)
			v := y + int(radius*(math.Sin(lat)*.96+math.Cos(lat)*sn*.28))
			p.round(x-1, v-1, 3, 3, 1, image.Black)
			x = 379 + int(radius*math.Sin(lat)*cs)
			v = y + int(radius*sn)
			p.round(x-1, v-1, 3, 3, 1, image.Black)
		}
		p.round(376+int(cs*radius), y-3+int(sn*radius), 7, 7, 3, image.Black)
	}
	for i := 0; i < 2; i++ {
		for j := 0; j < 90; j++ {
			sn, cs := math.Sincos(float64(j) * math.Pi / 45)
			x, v := 379+int(radius*1.52*cs), y+int(radius*(.36*sn-.56*cs))
			if i == 0 {
				p.round(x-9, v-9, 19, 19, 9, image.White)
			} else {
				p.round(x-4, v-4, 9, 9, 4, image.Black)
			}
		}
	}
	px, py := 379+int(radius*.78), y-int(radius*.59)
	p.round(px-60, py-60, 120, 120, 60, image.White)
	p.icon(px, py, 58, 66, 0, -54, 5, -50, 8, -40, 8, -13, 49, 11, 49, 20, 8, 6, 6, 36, 19, 46, 19, 50, 0, 45, -19, 50, -19, 46, -6, 36, -8, 6, -49, 20, -49, 11, -8, -13, -8, -40, -5, -50)
}

func routeText(st *domain.Story) string {
	if st.Origin == "" {
		return "TO " + st.Airport
	}
	return st.Origin + " → " + st.Airport
}

func routeDistance(st *domain.Story) string {
	return fmt.Sprintf("%d km", st.DistanceKm)
}

func countryWeather(st *domain.Story) string {
	line := strings.ToUpper(st.Country)
	if st.Weather != nil {
		line += fmt.Sprintf("  ·  %.0f°C", st.Weather.Temp)
	}
	return line
}

func (p page) storyCaption(st *domain.Story, y int) {
	if st.Caption == "" {
		p.center(y, 29, "LOCAL DATE   "+st.LocalDate)
		return
	}
	// Choose the closest space to the midpoint, keeping the lines balanced.
	cut := 0
	for i, c := range st.Caption {
		if c == ' ' && math.Abs(float64(2*i-len(st.Caption))) < math.Abs(float64(2*cut-len(st.Caption))) {
			cut = i
		}
	}
	if cut == 0 || len(st.Caption) < 34 {
		p.text(379, y, 33, 616, st.Caption, serif)
		return
	}
	p.text(379, y-19, 32, 618, st.Caption[:cut], serif)
	p.text(379, y+19, 32, 618, st.Caption[cut+1:], serif)
}

func (p page) story(st *domain.Story, layout string) {
	switch layout {
	case "A":
		p.storyPoster(st)
	case "C":
		p.storyClock(st)
	default:
		p.storyTicket(st)
	}
}

func (p page) storyPoster(st *domain.Story) {
	p.rect(62, 78, 149, 3, image.Black)
	p.rect(547, 78, 149, 3, image.Black)
	p.center(79, 24, "S K Y   P O S T")
	p.text(379, 173, 136, 640, strings.ToUpper(st.City), serif)
	p.center(265, 31, countryWeather(st))
	p.cityArt(image.Rect(46, 299, 712, 743), st.Art)
	p.storyCaption(st, 787)
	p.rect(60, 851, 638, 4, image.Black)
	p.rect(60, 861, 638, 1, image.Black)
	p.textLeft(64, 901, 25, 206, st.Flight, mono, image.Black)
	p.textLeft(64, 946, 38, 218, routeText(st), bold, image.Black)
	if st.DistanceKm > 0 {
		p.text(409, 901, 23, 176, "DISTANCE", mono)
		p.text(409, 946, 36, 185, routeDistance(st), bold)
	}
	p.textRight(695, 901, 23, 185, "LOCAL TIME", mono, image.Black)
	p.textRight(695, 946, 49, 188, st.LocalTime, bold, image.Black)
}

func (p page) storyTicket(st *domain.Story) {
	p.round(45, 45, 668, 91, 16, image.Black)
	p.textLeft(70, 91, 40, 397, "LAST FLIGHT", italic, image.White)
	p.textRight(684, 91, 43, 222, st.Flight, mono, image.White)
	origin := st.Origin
	if origin == "" {
		origin = "—"
	}
	p.text(192, 225, 122, 254, origin, bold)
	p.plane(225)
	p.text(566, 225, 122, 254, st.Airport, bold)
	p.dots(314)
	p.cityArt(image.Rect(109, 333, 649, 693), st.Art)
	p.text(379, 750, 54, 626, st.City+" · "+st.Country, bold)
	p.storyCaption(st, 834)
	p.rect(62, 892, 634, 3, image.Black)
	p.textLeft(63, 939, 26, 100, "LOCAL", mono, image.Black)
	p.text(233, 939, 47, 134, st.LocalTime, bold)
	if st.Weather != nil {
		p.rect(331, 915, 3, 48, image.Black)
		p.text(412, 939, 38, 132, fmt.Sprintf("%.0f°C", st.Weather.Temp), mono)
	}
	if st.DistanceKm > 0 {
		p.rect(490, 915, 3, 48, image.Black)
		p.textRight(694, 939, 38, 179, routeDistance(st), mono, image.Black)
	}
}

func (p page) storyClock(st *domain.Story) {
	p.center(79, 26, "LOCAL TIME  /  "+countryWeather(st))
	p.text(379, 191, 186, 618, st.LocalTime, serif)
	p.cityArt(image.Rect(80, 339, 678, 737), st.Art)
	// White mask and index marks form the rim of an oval aircraft window.
	const rx, ry = 283, 210
	for y := -ry; y <= ry; y++ {
		dx := int(math.Round(rx * math.Sqrt(1-float64(y*y)/(ry*ry))))
		p.rect(76, 538+y, 303-dx, 1, image.White)
		p.rect(379+dx, 538+y, 304-dx, 1, image.White)
	}
	for i := 0; i < 60; i++ {
		t := float64(i) * math.Pi / 30
		sn, cs := math.Sincos(t)
		r := 3
		if i%5 == 0 {
			r = 6
		}
		p.round(379+int(math.Round((rx+14)*sn))-r, 538+int(math.Round((ry+14)*cs))-r, r*2, r*2, r, image.Black)
	}
	p.text(379, 816, 74, 616, st.City, serif)
	p.storyCaption(st, 897)
	line := routeText(st)
	if st.Flight != "" {
		line = st.Flight + "  ·  " + line
	}
	if st.DistanceKm > 0 {
		line += "  ·  " + routeDistance(st)
	}
	p.center(959, 27, line)
}
