package render

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/draw"
	"skywindow/internal/domain"
)

// Preview only. Set SKYWINDOW_REPORT_PREVIEWS to an output directory.
func TestReportMockups(t *testing.T) {
	dir := os.Getenv("SKYWINDOW_REPORT_PREVIEWS")
	if dir == "" {
		t.Skip("preview export disabled")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	save := func(name string, im image.Image) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, im); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	selected := page{image.NewGray(image.Rect(0, 0, 1434, 632))}
	selected.rect(0, 0, 1434, 632, image.White)
	for i, period := range []string{"daily", "weekly", "monthly"} {
		r := domain.SkyReport{Period: period, Start: []string{"2026-05-31", "2026-05-25", "2026-05-01"}[i], End: "2026-05-31", Airlines: []int{18, 32, 49}[i], Types: []int{24, 41, 58}[i], Closest: domain.Ptr([]float64{1.8, 0.7, 0.2}[i]), Lowest: domain.Ptr([]int{426, 304, 198}[i]), Peak: domain.Ptr(17),
			Hours: [24]int{1, 0, 0, 0, 0, 1, 3, 7, 10, 6, 5, 4, 7, 5, 6, 8, 11, 16, 12, 8, 4, 3, 1, 0}}
		for h, n := range r.Hours {
			r.Hours[h] = n*[]int{1, 6, 28}[i] + i*((h*7+1)%9)
			r.Flights += r.Hours[h]
		}
		im := renderReportPNG(t, &r)
		x := 12 + i*474
		draw.CatmullRom.Scale(selected.Gray, image.Rect(x, 4, x+462, 628), im, im.Bounds(), draw.Src, nil)
		board := page{image.NewGray(image.Rect(0, 0, 1434, 720))}
		board.rect(0, 0, 1434, 720, image.White)
		for j, layout := range []string{"A", "B", "C"} {
			p := page{image.NewGray(frame().Bounds())}
			copy(p.Pix, frame().Pix)
			p.mockReport(r, layout)
			save(layout+"-"+period, p.Gray)
			x := 12 + j*474
			draw.CatmullRom.Scale(board.Gray, image.Rect(x, 4, x+462, 628), p.Gray, p.Bounds(), draw.Src, nil)
			board.text(x+231, 665, 25, 440, []string{"A   /   SKY LOG", "B   /   FLIGHT TICKET", "C   /   24H DIAL"}[j], mono)
		}
		save(period, board.Gray)
	}
	save("selected", selected.Gray)
}

func renderReportPNG(t *testing.T, r *domain.SkyReport) image.Image {
	t.Helper()
	s := domain.Current{Mode: "auto", Feed: "ok", Saver: &domain.Saver{View: r.Period, Report: r}}
	im, err := png.Decode(bytes.NewReader(PNG(s)))
	if err != nil {
		t.Fatal(err)
	}
	return im
}

func TestReportScreensaver(t *testing.T) {
	for _, period := range []string{"daily", "weekly", "monthly"} {
		r := domain.SkyReport{Period: period, Start: "2026-05-31", End: "2026-05-31", Flights: 1}
		l := labelsForReport(&r)
		if l.peak != "—" || l.near != "—" || l.low != "—" {
			t.Fatal(l)
		}
		for i := 0; i < 2; i++ {
			got := renderReportPNG(t, &r)
			want := page{image.NewGray(frame().Bounds())}
			copy(want.Pix, frame().Pix)
			if period == "daily" {
				want.reportDial(&r, l)
			} else {
				want.reportTicket(&r, l)
			}
			g, ok := got.(*image.Gray)
			if !ok || !bytes.Equal(g.Pix, want.Pix) {
				t.Fatalf("incorrect %s report, case %d", period, i)
			}
			r.Peak, r.Lowest, r.Closest = domain.Ptr(0), domain.Ptr(0), domain.Ptr(0.0)
			r.Hours[0] = 1
			l = labelsForReport(&r)
			if l.peak != "00:00" || l.near != "0.0 km" || l.low != "0 m" {
				t.Fatal(l)
			}
		}
	}
}

func TestReportDate(t *testing.T) {
	for _, tc := range []struct{ start, end, want string }{
		{"2026-05-31", "2026-05-31", "31 MAY 2026"},
		{"2026-05-01", "2026-05-31", "01–31 MAY 2026"},
		{"2026-06-29", "2026-07-05", "29 JUN–05 JUL 2026"},
		{"2026-12-28", "2027-01-03", "28 DEC 2026–03 JAN 2027"},
	} {
		if got := reportDate(tc.start, tc.end); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func (p page) mockReport(r domain.SkyReport, layout string) {
	l := labelsForReport(&r)
	switch layout {
	case "A":
		line := func(y, w int) { p.rect(59, y, 640, w, image.Black) }

		p.textLeft(61, 74, 26, 300, l.title, mono, image.Black)
		p.textRight(697, 74, 26, 310, l.date, mono, image.Black)
		line(106, 4)
		line(115, 1)
		p.text(379, 214, 178, 620, l.flights, serif)
		p.text(379, 311, 32, 630, "A I R C R A F T   S E E N", serif)
		p.art(image.Rect(65, 336, 693, 532), "AT75", aircraftDirs...)
		line(546, 3)
		p.text(217, 595, 35, 298, l.airlines+" AIRLINES", serif)
		p.rect(378, 566, 2, 56, image.Black)
		p.text(536, 595, 35, 295, l.types+" TYPES", serif)
		line(641, 3)
		p.reportBars(&r, l.high, 758, 91, false)
		line(838, 4)
		line(847, 1)
		p.reportStat(164, 883, 44, "CLOSEST", l.near)
		p.reportStat(379, 883, 44, "LOWEST", l.low)
		p.reportStat(594, 883, 44, "PEAK HOUR", l.peak)

	case "B":
		p.reportTicket(&r, l)
	case "C":
		p.reportDial(&r, l)
	}
}
