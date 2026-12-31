package render

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"skywindow/design"
	"skywindow/internal/domain"
	"testing"
	"time"
)

func TestStoryLayouts(t *testing.T) {
	for _, dest := range []string{"LHR", "CDG", "NRT", "FCO", "JFK", "PVG", "ARN"} {
		st := domain.DestinationStory(domain.RecentFlight{Origin: domain.Ptr("HEL"), Destination: &dest, FlightNo: domain.Ptr("AY1337")}, time.Date(2026, 12, 29, 16, 42, 0, 0, time.UTC))
		if st == nil {
			t.Fatal(dest)
		}
		if st.Art != "generic" {
			if _, err := design.Assets.ReadFile("cities/" + st.Art + ".png"); err != nil {
				t.Fatal(err)
			}
		}
		if dest != "LHR" && dest != "ARN" {
			continue
		}
		if dest == "LHR" {
			st.Weather = &domain.Weather{Temp: 18}
		}
		for _, layout := range []string{"A", "B", "C"} {
			p := page{image.NewGray(frame().Bounds())}
			copy(p.Pix, frame().Pix)
			p.story(st, layout)
			if dir := os.Getenv("SKYWINDOW_STORY_PREVIEWS"); dir != "" && dest == "LHR" {
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(dir, layout+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, p.Gray); err != nil {
					t.Fatal(err)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestStoryGallery(t *testing.T) {
	dir := os.Getenv("SKYWINDOW_CITY_PREVIEWS")
	if dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	files, err := design.Assets.ReadDir("cities")
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{"LHR", "CDG", "NRT", "PVG", "JFK", "FCO", "ARN", "OSL", "CPH", "KEF", "OUL", "RVN", "IVL", "KTT", "TLL", "RIX", "VNO", "WAW", "BER", "FRA", "MUC", "AMS", "BRU", "ZRH", "VIE", "PRG", "DUB", "MAD", "BCN", "AGP", "LIS", "ATH", "IST", "DOH", "DXB", "DEL", "BKK", "SIN", "HKG", "PEK", "ICN", "KIX", "LAX", "SEA", "ORD", "DFW", "JOE", "JYV", "KAJ", "KEM", "KOK", "KUO", "KAO", "MHQ", "POR", "SVL", "TMP", "TKU", "VAA", "BGO", "SVG", "TOS", "GOT", "UME", "TAY", "BUD", "HAM", "EDI", "GDN", "KRK", "GVA", "MXP", "NCE", "NGO", "HKT", "MIA", "DUS", "MAN", "LUX", "INN", "TRN", "ALC", "AYT", "CHQ", "FNC", "PMI", "VCE", "BLQ", "VRN", "NAP", "DBV", "SPU", "LJU", "OTP", "RHO", "TFS", "SZG", "PSA", "OPO", "FAO", "JTR", "CFU", "HER", "LCA", "LPA", "BOJ", "TRD", "VBY", "BOO", "KKN", "URE", "FLR", "VLC", "SOF", "MLA", "YYZ"}
	if len(files) != len(codes) {
		t.Fatalf("expected %d assets, found %d", len(codes), len(files))
	}
	for _, code := range codes {
		st := domain.DestinationStory(domain.RecentFlight{Origin: domain.Ptr("HEL"), Destination: &code}, time.Date(2026, 6, 9, 10, 0, 0, 0, time.UTC))
		if st == nil {
			t.Fatal(code)
		}
		file, err := design.Assets.Open("cities/" + st.Art + ".png")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(file)
		file.Close()
		if err != nil || cfg.Width < 400 || cfg.Height < 235 {
			t.Fatal(code, cfg, err)
		}
		if dir == "" {
			continue
		}
		p := page{image.NewGray(frame().Bounds())}
		copy(p.Pix, frame().Pix)
		p.story(st, "B")
		out, err := os.Create(filepath.Join(dir, code+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(out, p.Gray)
		out.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
