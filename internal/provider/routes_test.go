package provider

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"skywindow/internal/domain"
)

func routeWithCoords(fromCode string, fromLat, fromLon float64, toCode string, toLat, toLon float64) Route {
	return Route{
		From:      &domain.Airport{Code: fromCode},
		To:        &domain.Airport{Code: toCode},
		FromCoord: &GeoPoint{Lat: fromLat, Lon: fromLon},
		ToCoord:   &GeoPoint{Lat: toLat, Lon: toLon},
	}
}

func TestPlausibleRoute(t *testing.T) {
	helLat, helLon := 60.3179, 24.9496
	tests := []struct {
		name       string
		route      Route
		lat, lon   float64
		altM       *float64
		wantOK     bool
		wantReason string
	}{
		{
			name:       "CSN8172 at HEL low alt with stale ICN->CGQ",
			route:      routeWithCoords("ICN", 37.4602, 126.4407, "CGQ", 43.9962, 125.6850),
			lat:        helLat,
			lon:        helLon,
			altM:       domain.Ptr(1052.0),
			wantOK:     false,
			wantReason: "low_alt_far_from_endpoints",
		},
		{
			name:       "KLM takeoff HEL low alt with stale UK->Germany (LHR->FRA)",
			route:      routeWithCoords("LHR", 51.4700, -0.4543, "FRA", 50.0379, 8.5622),
			lat:        helLat,
			lon:        helLon,
			altM:       domain.Ptr(1800.0),
			wantOK:     false,
			wantReason: "low_alt_far_from_endpoints",
		},
		{
			name:       "KLM climbing out of HEL at 4500m with stale UK->Germany (EDI->BER)",
			route:      routeWithCoords("EDI", 55.9508, -3.3615, "BER", 52.3667, 13.5033),
			lat:        helLat,
			lon:        helLon,
			altM:       domain.Ptr(4500.0),
			wantOK:     false,
			wantReason: "off_route_corridor",
		},
		{
			name:       "low alt at HEL with bogus overflight LHR->ICN",
			route:      routeWithCoords("LHR", 51.4700, -0.4543, "ICN", 37.4602, 126.4407),
			lat:        helLat,
			lon:        helLon,
			altM:       domain.Ptr(1200.0),
			wantOK:     false,
			wantReason: "low_alt_far_from_endpoints",
		},
		{
			name:   "valid HEL->PKX departing HEL",
			route:  routeWithCoords("HEL", 60.3172, 24.9633, "PKX", 39.5098, 116.4105),
			lat:    helLat,
			lon:    helLon,
			altM:   domain.Ptr(1052.0),
			wantOK: true,
		},
		{
			name:   "valid HEL->OUL regional flight at 4000m midpoint",
			route:  routeWithCoords("HEL", 60.3172, 24.9633, "OUL", 64.9301, 25.3546),
			lat:    62.62,
			lon:    25.15,
			altM:   domain.Ptr(4000.0),
			wantOK: true,
		},
		{
			name:   "valid LHR->HND high-altitude overflight near northern Europe",
			route:  routeWithCoords("LHR", 51.4700, -0.4543, "HND", 35.5494, 139.7798),
			lat:    65.0,
			lon:    25.0,
			altM:   domain.Ptr(11000.0),
			wantOK: true,
		},
		{
			name:   "override route always trusted",
			route:  Route{Override: true, From: &domain.Airport{Code: "ICN"}, To: &domain.Airport{Code: "CGQ"}, FromCoord: &GeoPoint{37.46, 126.44}, ToCoord: &GeoPoint{43.99, 125.68}},
			lat:    helLat,
			lon:    helLon,
			altM:   domain.Ptr(1000.0),
			wantOK: true,
		},
		{
			name:   "missing coordinates accepted gracefully",
			route:  Route{From: &domain.Airport{Code: "HEL"}, To: &domain.Airport{Code: "PKX"}},
			lat:    helLat,
			lon:    helLon,
			altM:   domain.Ptr(1000.0),
			wantOK: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ok, reason, _ := PlausibleRoute(tc.route, tc.lat, tc.lon, tc.altM)
			if ok != tc.wantOK || reason != tc.wantReason {
				t.Fatalf("PlausibleRoute() = (%v, %q), want (%v, %q)", ok, reason, tc.wantOK, tc.wantReason)
			}
		})
	}
}

func TestRouteOverridesAndSuspectStore(t *testing.T) {
	dir := t.TempDir()
	ovPath := filepath.Join(dir, "route-overrides.json")
	susPath := filepath.Join(dir, "suspect-routes.json")

	sus := NewSuspectStore(susPath)
	t0 := time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC)
	badRoute := routeWithCoords("ICN", 37.46, 126.44, "CGQ", 43.99, 125.68)
	badRoute.Airline = domain.Ptr("China Southern Airlines")
	badRoute.Number = domain.Ptr("CZ8172")

	sus.Record(t0, "CSN8172", badRoute, domain.Ptr("B789"), 60.3179, 24.9496, domain.Ptr(1052.0), "low_alt_far_from_endpoints", 6500)
	// Within dedupe window: should not increment count.
	sus.Record(t0.Add(5*time.Minute), "CSN8172", badRoute, domain.Ptr("B789"), 60.3179, 24.9496, domain.Ptr(1052.0), "low_alt_far_from_endpoints", 6500)
	// After dedupe window: should increment count.
	sus.Record(t0.Add(20*time.Minute), "CSN8172", badRoute, domain.Ptr("B789"), 60.3179, 24.9496, domain.Ptr(1052.0), "low_alt_far_from_endpoints", 6500)

	// Reload from disk to verify persistence.
	reloaded := NewSuspectStore(susPath)
	list := reloaded.List(nil)
	if len(list) != 1 || list[0].Callsign != "CSN8172" || list[0].Count != 2 || list[0].ADSBDBFrom != "ICN" || list[0].ADSBDBTo != "CGQ" {
		t.Fatalf("unexpected suspect list: %+v", list)
	}

	// Write override file and verify lookup by callsign and commercial flight number.
	ovJSON := `{"CSN8172":{"airline":"China Southern Airlines","number":"CZ8172","from":{"code":"HEL","city":"Helsinki"},"to":{"code":"PKX","city":"Beijing"}}}`
	if err := os.WriteFile(ovPath, []byte(ovJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	ov := NewRouteOverrides(ovPath)
	r, ok := ov.Lookup("csn8172")
	if !ok || !r.Override || r.From == nil || r.From.Code != "HEL" || r.To == nil || r.To.Code != "PKX" || r.Number == nil || *r.Number != "CZ8172" {
		t.Fatalf("unexpected override by callsign: %+v, ok=%v", r, ok)
	}
	r2, ok := ov.Lookup("CZ8172")
	if !ok || r2.Callsign == nil || *r2.Callsign != "CSN8172" {
		t.Fatalf("unexpected override by number: %+v, ok=%v", r2, ok)
	}

	// Suspect list should hide callsigns already fixed by overrides.
	if filtered := reloaded.List(ov); len(filtered) != 0 {
		t.Fatalf("expected overridden callsign to be filtered out, got %+v", filtered)
	}
}
