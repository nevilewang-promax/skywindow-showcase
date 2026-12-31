package domain

import (
	"testing"
	"time"
)

func TestFormatETALabel(t *testing.T) {
	for _, tc := range []struct {
		sec  int
		want string
	}{
		{0, "NOW"}, {15, "NOW"}, {16, "< 30s"}, {30, "< 30s"},
		{31, "~1 min"}, {90, "~1 min"}, {91, "~2 min"}, {150, "~2 min"},
		{151, "~3 min"}, {210, "~4 min"},
	} {
		if got := FormatETALabel(tc.sec); got != tc.want {
			t.Errorf("FormatETALabel(%d) = %q, want %q", tc.sec, got, tc.want)
		}
	}
}

func TestSkyRadarPassLifecycle(t *testing.T) {
	// Home at (0,0) facing 283° (WNW).
	e, err := New(Home{Lat: 0, Lon: 0, Bearing: Ptr(283.0), Timezone: "UTC"}, Config{Radius: 8, Age: 30})
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)

	// 1. Aircraft 15 km north, flying south (180°) at 540 km/h (0.15 km/s) -> 100s until CPA (~2 min).
	// Outside 8 km radius, but enters 8 km circle within 2 min -> early inbound preview!
	obs := Observation{
		Details: Details{ID: "a350", Callsign: Ptr("FIN5"), Speed: Ptr(540.), Track: Ptr(180.), PositionAt: t0},
		Ground:  Ptr(false),
		Lat:     Ptr(15.0 / 111.2),
		Lon:     Ptr(0.),
	}
	e.Step(Frame{Now: t0, Feed: "ok", Planes: []Observation{obs}})
	c := e.Current
	if c.Status != "live" || c.Aircraft == nil || c.Aircraft.Pass == nil {
		t.Fatalf("expected early inbound preview: %+v", c)
	}
	p := c.Aircraft.Pass
	if p.Phase != "approaching" || !p.Inbound || p.ETALabel == nil || *p.ETALabel != "~2 min" || p.MinDistanceKm != nil {
		t.Fatalf("unexpected inbound pass: %+v", p)
	}
	// Bearing from home (0,0) to north is 0°; relative to 283° is 77° -> "RIGHT".
	if p.RelativeSector == nil || *p.RelativeSector != "RIGHT" {
		t.Fatalf("expected RIGHT sector, got %+v", p)
	}
	// Must NOT count toward aircraftToday until entering search radius.
	if len(e.Daily.Seen) != 0 {
		t.Fatalf("inbound preview should not increment aircraftToday: %d", len(e.Daily.Seen))
	}

	// 2. If inbound preview turns away before entering radius -> goes straight to idle (no last_seen).
	away := obs
	away.Track = Ptr(0.)
	away.PositionAt = t0.Add(5 * time.Second)
	e.Step(Frame{Now: t0.Add(5 * time.Second), Feed: "ok", Planes: []Observation{away}})
	if e.Current.Status != "idle" || e.Current.Aircraft != nil {
		t.Fatalf("aborted inbound should return to idle: %+v", e.Current)
	}

	// 3. Aircraft enters radius: 5 km north, flying south at 540 km/h (33s to CPA -> approaching, ~1 min).
	t1 := t0.Add(10 * time.Second)
	in := obs
	in.Lat = Ptr(5.0 / 111.2)
	in.PositionAt = t1
	e.Step(Frame{Now: t1, Feed: "ok", Planes: []Observation{in}})
	p = e.Current.Aircraft.Pass
	if p.Phase != "approaching" || p.Inbound || p.ETALabel == nil || *p.ETALabel != "~1 min" || p.MinDistanceKm == nil || *p.MinDistanceKm != 5.0 {
		t.Fatalf("unexpected in-radius approaching: %+v", p)
	}
	if len(e.Daily.Seen) != 1 {
		t.Fatalf("expected aircraftToday=1, got %d", len(e.Daily.Seen))
	}

	// 4. Aircraft reaches 0.6 km north (within passing window -> passing / NOW, minDistance updated).
	t2 := t1.Add(30 * time.Second)
	pass := in
	pass.Lat = Ptr(0.6 / 111.2)
	pass.PositionAt = t2
	e.Step(Frame{Now: t2, Feed: "ok", Planes: []Observation{pass}})
	p = e.Current.Aircraft.Pass
	if p.Phase != "passing" || p.ETALabel == nil || *p.ETALabel != "NOW" || *p.MinDistanceKm != 0.6 {
		t.Fatalf("unexpected passing state: %+v", p)
	}

	// 5. Aircraft is now 4 km south, still flying south (180°) -> departing, minDistance still 0.6 km!
	t3 := t2.Add(30 * time.Second)
	dep := pass
	dep.Lat = Ptr(-4.0 / 111.2)
	dep.PositionAt = t3
	e.Step(Frame{Now: t3, Feed: "ok", Planes: []Observation{dep}})
	p = e.Current.Aircraft.Pass
	if p.Phase != "departing" || p.ETASec != nil || p.ETALabel != nil || p.ClosestAt != nil || *p.MinDistanceKm != 0.6 {
		t.Fatalf("unexpected departing state: %+v", p)
	}

	// 6. Aircraft leaves radius -> last_seen preserves minDistanceKm = 0.6 km!
	t4 := t3.Add(20 * time.Second)
	e.Step(Frame{Now: t4, Feed: "ok"})
	if e.Current.Status != "last_seen" || e.Current.Aircraft.Pass == nil || *e.Current.Aircraft.Pass.MinDistanceKm != 0.6 {
		t.Fatalf("last_seen should preserve minDistanceKm: %+v", e.Current.Aircraft)
	}
}
