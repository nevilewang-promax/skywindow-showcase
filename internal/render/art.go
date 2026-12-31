package render

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"sort"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	"skywindow/design"
	"skywindow/internal/domain"
)

func key(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToUpper(s))
}

type relatedModel struct {
	Model    string   `json:"model"`
	Exact    []string `json:"exact"`
	Contains []string `json:"contains"`
}

var (
	modelOnce  sync.Once
	modelExact map[string]string
	modelRules []relatedModel
)

func loadModels() {
	modelOnce.Do(func() {
		modelExact = make(map[string]string)
		data, err := design.Assets.ReadFile("aircraft-related.json")
		if err != nil {
			return
		}
		var cfg []relatedModel
		if json.Unmarshal(data, &cfg) != nil {
			return
		}
		for _, entry := range cfg {
			m := key(entry.Model)
			if m == "" {
				continue
			}
			for _, ex := range entry.Exact {
				if k := key(ex); k != "" {
					modelExact[k] = m
				}
			}
			var cleaned []string
			for _, sub := range entry.Contains {
				if k := key(sub); k != "" {
					cleaned = append(cleaned, k)
				}
			}
			modelRules = append(modelRules, relatedModel{Model: m, Contains: cleaned})
		}
	})
}

func modelCode(name string) string {
	loadModels()
	k := key(name)
	if k == "" {
		return ""
	}
	for _, prefix := range []string{"AIRBUS", "BOEING", "EMBRAER", "BOMBARDIER", "AEROSPATIALE", "DEHAVILLANDCANADA", "CANADAIR"} {
		k = strings.TrimPrefix(k, prefix)
	}
	if m := modelExact[k]; m != "" {
		return m
	}
	for _, rule := range modelRules {
		for _, sub := range rule.Contains {
			if strings.Contains(k, sub) {
				return rule.Model
			}
		}
	}
	return ""
}

func aircraftArt(a *domain.Aircraft) string {
	code := modelCode(label(a.Type))
	if a.Helicopter && code != "EC35" && code != "EC45" {
		return "HELI"
	}
	return code
}

func isRotorcraft(a *domain.Aircraft) bool {
	switch aircraftArt(a) {
	case "HELI", "EC35", "EC45":
		return true
	}
	return false
}

type relatedAirline struct {
	Names    []string `json:"names"`
	Contains []string `json:"contains"`
	ICAO     []string `json:"icao"`
	IATA     []string `json:"iata"`
}

type brandRule struct {
	keyword string
	logo    string
}

var (
	airlineOnce sync.Once
	byName      map[string]string
	byICAO      map[string]string
	byIATA      map[string]string
	byKeyword   []brandRule
)

func airlineNameKey(name string) string {
	if normalized := key(name); normalized != "" {
		return normalized
	}
	return strings.TrimSpace(name)
}

func loadAirlines() {
	airlineOnce.Do(func() {
		byName = make(map[string]string)
		byICAO = make(map[string]string)
		byIATA = make(map[string]string)
		data, err := design.Assets.ReadFile("airlines/related.json")
		if err != nil {
			return
		}
		var cfg map[string]relatedAirline
		if json.Unmarshal(data, &cfg) != nil {
			return
		}
		for logo, entry := range cfg {
			code := key(logo)
			if code == "" {
				continue
			}
			for _, name := range entry.Names {
				if k := airlineNameKey(name); k != "" {
					byName[k] = code
				}
			}
			for _, kw := range entry.Contains {
				if k := airlineNameKey(kw); k != "" {
					byKeyword = append(byKeyword, brandRule{keyword: k, logo: code})
				}
			}
			for _, pfx := range entry.ICAO {
				if k := key(pfx); len(k) == 3 {
					byICAO[k] = code
				}
			}
			for _, pfx := range entry.IATA {
				if k := key(pfx); len(k) == 2 {
					byIATA[k] = code
				}
			}
		}
		sort.Slice(byKeyword, func(i, j int) bool {
			if len(byKeyword[i].keyword) != len(byKeyword[j].keyword) {
				return len(byKeyword[i].keyword) > len(byKeyword[j].keyword)
			}
			return byKeyword[i].keyword < byKeyword[j].keyword
		})
	})
}

func carrierCode(a *domain.Aircraft) string {
	loadAirlines()
	name := airlineNameKey(label(a.Airline))
	if c := byName[name]; c != "" {
		return c
	}
	if name != "" {
		for _, rule := range byKeyword {
			if strings.Contains(name, rule.keyword) {
				return rule.logo
			}
		}
	}
	if call := key(label(a.Callsign)); len(call) > 3 {
		if c := byICAO[call[:3]]; c != "" {
			return c
		}
	}
	if fno := key(label(a.FlightNo)); len(fno) >= 3 && fno[2] >= '0' && fno[2] <= '9' {
		if c := byIATA[fno[:2]]; c != "" {
			return c
		}
	}
	return ""
}

// Cache only the scaled, white-backed tiles for this fixed screen size.
var tiles sync.Map
var aircraftDirs = []string{"aircraft-batch1", "aircraft-batch2", "aircraft-batch3", "aircraft-generic", "aircraft-v1"}

func hasAircraftTile(a *domain.Aircraft) bool {
	code := aircraftArt(a)
	for _, dir := range aircraftDirs {
		if _, ok := tiles.Load(dir + "/" + code + ".png"); ok {
			return true
		}
	}
	return false
}

func (p page) art(box image.Rectangle, code string, folders ...string) bool {
	if code == "" {
		return false
	}
	for _, dir := range folders {
		path := dir + "/" + code + ".png"
		cached, ok := tiles.Load(path)
		if !ok {
			data, err := design.Assets.ReadFile(path)
			if err != nil {
				continue
			}
			src, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				continue
			}
			b := src.Bounds()
			w, h := box.Dx(), box.Dy()
			if w*b.Dy() > h*b.Dx() {
				w = h * b.Dx() / b.Dy()
			} else {
				h = w * b.Dy() / b.Dx()
			}
			tile := image.NewGray(image.Rect(0, 0, w, h))
			draw.Draw(tile, tile.Bounds(), image.White, image.Point{}, draw.Src)
			draw.CatmullRom.Scale(tile, tile.Bounds(), src, b, draw.Over, nil)
			cached, _ = tiles.LoadOrStore(path, tile)
		}
		tile := cached.(*image.Gray)
		pos := box.Min.Add(box.Size().Sub(tile.Bounds().Size()).Div(2))
		draw.Draw(p.Gray, tile.Bounds().Add(pos), tile, image.Point{}, draw.Src)
		return true
	}
	return false
}
