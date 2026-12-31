package render

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"skywindow/design"
	"skywindow/internal/domain"
)

func TestAircraftLibrary(t *testing.T) {
	groups := map[string]string{
		"batch1":  "A319 A320 A20N A321 A21N A333 A359 B738 B38M E190 AT75 AT76 BCS3",
		"batch2":  "A332 A339 A35K A388 B744 B748 B752 B763 B772 B77W B788 B789 B78X",
		"batch3":  "C172 C208 PC12 B350 CRJ9 E295 DH8D EC35 EC45 GLF6",
		"generic": "SINGLE TWIN NARROW WIDE BIZJET HELI",
	}
	for group, list := range groups {
		for _, code := range strings.Fields(list) {
			if got := modelCode(code); got != code {
				t.Errorf("%s matched %q", code, got)
			}
			data, err := design.Assets.ReadFile("aircraft-" + group + "/" + code + ".png")
			if err != nil {
				t.Error(err)
				continue
			}
			im, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Error(code, err)
				continue
			}
			// Allow one 8-bit alpha step of rounding noise in transparent pixels.
			for _, x := range []int{0, im.Bounds().Dx() - 1} {
				for _, y := range []int{0, im.Bounds().Dy() - 1} {
					if _, _, _, a := im.At(x, y).RGBA(); a > 0x101 {
						t.Errorf("%s: corner (%d,%d) alpha %d", code, x, y, a)
					}
				}
			}
		}
	}
}

func TestAircraftNames(t *testing.T) {
	for name, want := range map[string]string{
		"Airbus A330-900neo": "A339", "Boeing 777-300ER": "B77W", "Boeing 787-10": "B78X",
		"Airbus H145": "EC45", "Cessna 208 Caravan": "C208", "Embraer E195-E2": "E295",
		"Dash 8 Q400": "DH8D", "Business jet": "BIZJET", "Boeing 787": "WIDE", "unknown": "",
	} {
		if got := modelCode(name); got != want {
			t.Errorf("%s: got %q want %q", name, got, want)
		}
	}
	a := domain.Aircraft{}
	a.Helicopter = true
	if aircraftArt(&a) != "HELI" {
		t.Error("missing helicopter fallback")
	}
	a.Type = domain.Ptr("EC35")
	if aircraftArt(&a) != "EC35" {
		t.Error("generic illustration replaced H135")
	}
}
