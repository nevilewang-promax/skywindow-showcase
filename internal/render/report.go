package render

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"skywindow/internal/domain"
)

func reportDate(start, end string) string {
	last, err := time.Parse(time.DateOnly, end)
	if err != nil {
		return "—"
	}
	date := last.Format("02 Jan 2006")
	if first, err := time.Parse(time.DateOnly, start); err == nil && first.Before(last) {
		format := "02"
		if first.Year() != last.Year() {
			format = "02 Jan 2006"
		} else if first.Month() != last.Month() {
			format = "02 Jan"
		}
		date = first.Format(format) + "–" + date
	}
	return strings.ToUpper(date)
}

type reportLabels struct {
	title, date, peak, low, near string
	flights, airlines, types     string
	high                         int
}

func labelsForReport(r *domain.SkyReport) reportLabels {
	peak, low, near := "—", "—", "—"
	if r.Peak != nil {
		peak = fmt.Sprintf("%02d:00", *r.Peak)
	}
	if r.Lowest != nil {
		low = fmt.Sprintf("%d m", *r.Lowest)
	}
	if r.Closest != nil {
		near = fmt.Sprintf("%.1f km", *r.Closest)
	}
	high := 0
	for _, n := range r.Hours {
		high = max(n, high)
	}

	return reportLabels{
		title: strings.ToUpper(r.Period) + " REPORT", date: reportDate(r.Start, r.End),
		peak: peak, low: low, near: near, high: high,
		flights: fmt.Sprint(r.Flights), airlines: fmt.Sprint(r.Airlines), types: fmt.Sprint(r.Types),
	}
}

func (p page) report(r *domain.SkyReport) {
	labels := labelsForReport(r)
	if r.Period == "daily" {
		p.reportDial(r, labels)
	} else {
		p.reportTicket(r, labels)
	}
}

func (p page) reportStat(x, y, size int, label, value string) {
	p.text(x, y, 26, 196, label, mono)
	p.text(x, y+64, size, 192, value, bold)
}

func (p page) reportBars(r *domain.SkyReport, high, y, height int, grid bool) {
	// Reserve a gutter so the first two hours cannot cover the scale.
	left, step := 67, 26
	if grid {
		left, step = 108, 24
	}
	if grid && high > 0 {
		for _, n := range []int{high / 2, high} {
			if n == 0 {
				continue
			}
			yy := y - height*n/high
			for x := left; x < left+24*step; x += 12 {
				p.rect(x, yy, 5, 2, image.Black)
			}
			p.textRight(left-8, yy, 21, 48, fmt.Sprint(n), mono, image.Black)
		}
	}
	for h, n := range r.Hours {
		x := left + step*h
		if n > 0 {
			v := max(3, n*height/max(1, high))
			p.rect(x+3, y-v, step-6, v, image.Black)
		}
	}
	p.rect(left, y, 24*step+2, 3, image.Black)
	for h := 0; h <= 24; h += 6 {
		x := left + h*step
		p.rect(x, y, 2, 11, image.Black)
		p.text(x, y+35, 24, 52, fmt.Sprintf("%02d", h), mono)
	}
}

func (p page) reportTicket(r *domain.SkyReport, l reportLabels) {
	p.round(45, 45, 668, 91, 16, image.Black)
	p.textLeft(68, 91, 38, 309, l.title, italic, image.White)
	p.textRight(689, 91, 32, 294, l.date, mono, image.White)
	p.text(231, 269, 164, 338, l.flights, bold)
	p.text(231, 381, 32, 330, "AIRCRAFT SEEN", mono)
	p.rect(427, 174, 3, 224, image.Black)
	p.reportStat(565, 190, 61, "AIRLINES", l.airlines)
	p.reportStat(565, 313, 61, "TYPES", l.types)
	p.dots(441)
	p.textLeft(64, 499, 30, 315, "BY LOCAL HOUR", mono, image.Black)
	p.round(438, 468, 257, 62, 10, image.Black)
	p.ink(566, 499, 32, 236, "PEAK "+l.peak, mono, image.White)
	p.reportBars(r, l.high, 739, 168, true)
	p.dots(822)
	p.rect(378, 855, 3, 106, image.Black)
	p.reportStat(216, 868, 56, "CLOSEST", l.near)
	p.reportStat(540, 868, 56, "LOWEST", l.low)
}

func (p page) reportDial(r *domain.SkyReport, l reportLabels) {
	line := func(y, w int) { p.rect(59, y, 640, w, image.Black) }

	p.text(379, 84, 53, 630, l.title, serif)
	p.center(147, 28, l.date)
	p.rect(65, 146, 153, 2, image.Black)
	p.rect(540, 146, 153, 2, image.Black)
	const cy = 474
	for i := 0; i < 120; i++ {
		a := float64(i) * math.Pi / 60
		dot := 3
		if i%5 == 0 {
			dot = 7
		}
		x, y := 379+int(math.Round(262*math.Sin(a))), cy-int(math.Round(262*math.Cos(a)))
		p.round(x-dot/2, y-dot/2, dot, dot, dot/2, image.Black)
		if i%15 == 0 {
			p.text(379+int(292*math.Sin(a)), cy-int(292*math.Cos(a)), 25, 53, fmt.Sprintf("%02d", i/5), mono)
		}
	}
	for h, n := range r.Hours {
		angle := float64(h)*15 + 7.5
		p.icon(379, cy, 254, angle, -15, -147, 15, -147, 15, -152, -15, -152)
		if n == 0 {
			continue
		}
		v := 156 + 92*n/max(1, l.high)
		w := int(float64(v) * .105)
		p.icon(379, cy, 254, angle, -16, -155, 16, -155, w, -v, -w, -v)
	}
	p.text(379, cy-16, 122, 239, l.flights, serif)
	p.text(379, cy+63, 23, 215, "AIRCRAFT SEEN", mono)
	line(795, 3)
	p.text(217, 837, 30, 301, l.airlines+" AIRLINES", bold)
	p.text(539, 837, 30, 301, l.types+" TYPES", bold)
	p.rect(378, 813, 2, 48, image.Black)
	line(878, 2)
	for i, v := range []string{l.peak, l.near, l.low} {
		x := 164 + 215*i
		p.text(x, 908, 23, 192, []string{"PEAK HOUR", "CLOSEST", "LOWEST"}[i], mono)
		p.text(x, 955, 42, 190, v, serif)
	}
}
