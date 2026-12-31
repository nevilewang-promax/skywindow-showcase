package domain

import (
	"strings"
	"testing"
	"time"
)

func TestReportsRotation(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Helsinki")
	now := time.Date(2026, 5, 31, 18, 0, 0, 0, loc) // Sunday and month end
	e, f := sample(t)
	e.Policy.LastSeen = 0
	o := f.Planes[0]
	for _, days := range []int{-8, -1, 0, 0} {
		at := now.AddDate(0, 0, days)
		o.PositionAt = at
		e.Step(Frame{Now: at, Feed: "ok", Planes: []Observation{o}})
	}
	for period, n := range map[string]int{"daily": 1, "weekly": 2, "monthly": 3} {
		r := e.Daily.Report(period, now)
		if r.Flights != n || r.Airlines != 1 || r.Types != 1 || *r.Peak != 18 || r.Hours[18] != n || *r.Lowest != 3280 || *r.Closest != 2.4 {
			t.Fatal(r)
		}
	}
	now = now.Add(4 * time.Hour)
	for i, want := range []string{"weather", "recent", "destination", "daily", "weekly", "monthly"} {
		e.Step(Frame{Now: now.Add(time.Duration(i) * time.Minute), Feed: "ok"})
		v := e.Current.Saver
		if v.View != want || (v.Story != nil) != (i == 2) || (v.Report != nil) != (i >= 3) {
			t.Fatalf("%d: %+v", i, v)
		}
	}
	r := e.Daily.Recent[o.ID]
	r.Destination = Ptr("HEL")
	e.Daily.Recent[o.ID] = r
	for i := 6; i < 16; i++ {
		e.Step(Frame{Now: now.Add(time.Duration(i) * time.Minute), Feed: "ok"})
		if e.Current.Saver.View == "destination" {
			t.Fatal("HEL story")
		}
	}
}

func TestReportWindows(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Helsinki")
	d := Daily{History: map[string]*DayStats{"2026-05-30": {Flights: 1}, "2026-05-31": {Flights: 1}}}
	for _, tc := range []struct {
		day, hour int
		want      string
	}{
		{30, 21, "weather"}, {30, 22, "weather daily"}, {31, 0, "weather monthly"}, {31, 17, "weather monthly"}, {31, 18, "weather weekly monthly"}, {31, 21, "weather weekly monthly"}, {31, 22, "weather daily weekly monthly"},
	} {
		now := time.Date(2026, 5, tc.day, tc.hour, 0, 0, 0, loc)
		views := strings.Fields(tc.want)
		for i := 0; i < 12; i++ {
			v := &Saver{}
			d.rotate(v, now.Add(time.Duration(i)*time.Minute))
			if v.View != views[i%len(views)] {
				t.Fatalf("%v minute %d: %s", tc, i, v.View)
			}
		}
	}
}
