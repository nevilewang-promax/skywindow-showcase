package store

import (
	"database/sql"
	"path/filepath"
	"skywindow/internal/domain"
	"testing"
	"time"
)

func TestMigrateV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.sqlite")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`
	CREATE TABLE preferences(source TEXT PRIMARY KEY,radius_km REAL NOT NULL,max_age_sec INTEGER NOT NULL,bearing_deg REAL NOT NULL);
	INSERT INTO preferences VALUES('real',7.5,35,0);
	CREATE TABLE daily(source TEXT PRIMARY KEY,local_day TEXT NOT NULL,last_ns INTEGER);
	INSERT INTO daily VALUES('real','2026-06-15',123);
	CREATE TABLE seen(source TEXT,aircraft_id TEXT,PRIMARY KEY(source,aircraft_id));
	INSERT INTO seen VALUES('real','plane');
	PRAGMA user_version=1;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path, "real")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := db.Preferences(Preferences{})
	if err != nil || p.Radius != 7.5 || p.Age != 35 || p.Bearing != 0 || p.Policy != domain.DefaultPolicy() {
		t.Fatal(p, err)
	}
	day, err := db.Load("2026-06-15")
	if err != nil || !day.Seen["plane"] || day.Last.UnixNano() != 123 {
		t.Fatal(day, err)
	}
}

func TestMigrateV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.sqlite")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`
	CREATE TABLE preferences(source TEXT PRIMARY KEY,radius_km REAL NOT NULL,max_age_sec INTEGER NOT NULL,bearing_deg REAL NOT NULL,min_display_sec INTEGER NOT NULL DEFAULT 30,switch_percent INTEGER NOT NULL DEFAULT 20,last_seen_sec INTEGER NOT NULL DEFAULT 60,poll_interval_sec INTEGER NOT NULL DEFAULT 10,weather_enabled INTEGER NOT NULL DEFAULT 1);
	INSERT INTO preferences VALUES('real',12,45,180,15,25,90,30,0);
	CREATE TABLE daily(source TEXT PRIMARY KEY,local_day TEXT NOT NULL,last_ns INTEGER);
	CREATE TABLE seen(source TEXT,aircraft_id TEXT,PRIMARY KEY(source,aircraft_id));
	PRAGMA user_version=2;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path, "real")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := db.Preferences(Preferences{})
	if err != nil || p.Radius != 12 || p.Age != 45 || p.Bearing != 180 || p.MinDisplay != 15 || p.SwitchPercent != 25 || p.LastSeen != 90 || p.PollInterval != 30 || p.Weather || !p.QR {
		t.Fatal(p, err)
	}
}

func TestIsolationAndRollover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.sqlite")
	open := func(source string) *DB {
		d, err := Open(path, source)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		return d
	}
	mock, real := open("mock"), open("real")
	now := time.Now().UTC()
	day := now.Format(time.DateOnly)
	next := now.AddDate(0, 0, 1).Format(time.DateOnly)
	prefs := Preferences{Config: domain.Config{Radius: 16, Age: 20}, Bearing: 283, Policy: domain.DefaultPolicy()}
	if err := mock.SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
	invalid := prefs
	invalid.Bearing = 360
	if err := mock.SavePreferences(invalid); err == nil {
		t.Fatal("accepted invalid bearing")
	}
	if p, err := mock.Preferences(prefs); err != nil || p != prefs {
		t.Fatal(p, err)
	}
	defaults := prefs
	defaults.Radius = 10
	if p, err := real.Preferences(defaults); err != nil || p != defaults {
		t.Fatal(p, err)
	}
	state, err := mock.Load(day)
	if err != nil {
		t.Fatal(err)
	}
	state.Seen["a"] = true
	state.Last = &now
	if err = mock.Save(state); err != nil {
		t.Fatal(err)
	}
	if err = mock.Save(state); err != nil {
		t.Fatal(err)
	}
	if other, err := real.Load(day); err != nil || len(other.Seen) != 0 || other.Last != nil {
		t.Fatal(other, err)
	}
	if _, err = real.Load(next); err != nil {
		t.Fatal(err)
	}
	if got, err := mock.Load(day); err != nil || !got.Seen["a"] || len(got.Seen) != 1 || !got.Last.Equal(now) {
		t.Fatal(got, err)
	}
	if got, err := mock.Load(next); err != nil || len(got.Seen) != 0 || got.Last != nil {
		t.Fatal(got, err)
	}
}

func TestAtomicRetry(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "retry.sqlite"), "mock")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	state, err := db.Load("2026-06-15")
	if err != nil {
		t.Fatal(err)
	}
	state.Seen["b"] = true
	state.Last = domain.Ptr(time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC))
	if _, err = db.db.Exec("CREATE TRIGGER broken BEFORE UPDATE ON daily BEGIN SELECT RAISE(ABORT,'test failure'); END"); err != nil {
		t.Fatal(err)
	}
	if err = db.Save(state); err == nil {
		t.Fatal("expected write error")
	}
	var count int
	if err = db.db.QueryRow("SELECT count(*) FROM seen").Scan(&count); err != nil || count != 0 {
		t.Fatal("partial transaction", count, err)
	}
	if _, err = db.db.Exec("DROP TRIGGER broken"); err != nil {
		t.Fatal(err)
	}
	if err = db.Save(state); err != nil {
		t.Fatal(err)
	}
	if got, err := db.Load(state.Day); err != nil || !got.Seen["b"] || !got.Last.Equal(*state.Last) {
		t.Fatal(got, err)
	}
}

func TestRecentPersistenceAndMigrateV3(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3.sqlite")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`
	CREATE TABLE preferences(source TEXT PRIMARY KEY,radius_km REAL NOT NULL,max_age_sec INTEGER NOT NULL,bearing_deg REAL NOT NULL,min_display_sec INTEGER NOT NULL DEFAULT 30,switch_percent INTEGER NOT NULL DEFAULT 20,last_seen_sec INTEGER NOT NULL DEFAULT 60,poll_interval_sec INTEGER NOT NULL DEFAULT 10,weather_enabled INTEGER NOT NULL DEFAULT 1,qr_enabled INTEGER NOT NULL DEFAULT 1);
	INSERT INTO preferences VALUES('real',10,30,283,30,20,60,10,1,0);
	CREATE TABLE daily(source TEXT PRIMARY KEY,local_day TEXT NOT NULL,last_ns INTEGER);
	CREATE TABLE seen(source TEXT,aircraft_id TEXT,PRIMARY KEY(source,aircraft_id));
	PRAGMA user_version=3;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path, "real")
	if err != nil {
		t.Fatal(err)
	}
	p, err := db.Preferences(Preferences{})
	if err != nil || p.Radius != 10 || p.QR {
		t.Fatal(p, err)
	}
	day := "2026-06-15"
	state, err := db.Load(day)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 6, 15, 10, 5, 0, 0, time.UTC)
	state.Record(domain.Observation{
		Details: domain.Details{ID: "461f06", Callsign: domain.Ptr("FIN121"), Type: domain.Ptr("A333"), PositionAt: at},
	}, 4.32)
	state.Enrich("461f06", domain.Ptr("Finnair"), domain.Ptr("AY121"), &domain.Airport{Code: "HEL"}, &domain.Airport{Code: "DEL"})
	if err = db.Save(state); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path, "real")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.Load(day)
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := got.Recent["461f06"]
	if !ok || rec.MinDistance != 4.3 || !rec.SeenAt.Equal(at) || *rec.FlightNo != "AY121" || *rec.Origin != "HEL" || *rec.Destination != "DEL" {
		t.Fatalf("lost recent record after restart: %+v", got.Recent)
	}
	next, err := reopened.Load("2026-06-16")
	if err != nil || len(next.Recent) != 0 {
		t.Fatalf("expected recent cleared on rollover: %+v %v", next.Recent, err)
	}
}

func TestReportsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reports.sqlite")
	db, err := Open(path, "mock")
	if err != nil {
		t.Fatal(err)
	}
	e, err := domain.New(domain.Home{Timezone: "UTC"}, domain.Config{Radius: 8, Age: 30})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 5, 31, 19, 0, 0, 0, time.UTC)
	e.Step(domain.Frame{Feed: "ok", Now: now, Planes: []domain.Observation{{Details: domain.Details{ID: "abc", PositionAt: now, Altitude: domain.Ptr(412.), Destination: &domain.Airport{Code: "LHR"}}, Lat: domain.Ptr(.02), Lon: domain.Ptr(0.), Ground: domain.Ptr(false)}}})
	if err = db.Save(e.Daily); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path, "mock")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d, err := db.Load("2026-05-31")
	if err != nil || d.DisplayedID != "abc" {
		t.Fatal(err, d)
	}
	d, err = db.Load("2026-06-01")
	if err != nil || d.DisplayedID != "" || len(d.Recent) != 0 {
		t.Fatal(err, d)
	}
	if r := d.Report("daily", now); r.Flights != 1 || *r.Lowest != 412 || *r.Peak != 19 {
		t.Fatal(r)
	}
	if r := d.Report("monthly", now.AddDate(0, 0, 1)); r.Flights != 0 || r.Peak != nil {
		t.Fatal(r)
	}
}

func TestUnlistedRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "airport.sqlite")
	now := time.Now().UTC()
	for i := 0; i < 2; i++ {
		db, err := Open(path, "real")
		if err != nil {
			t.Fatal(err)
		}
		d, err := db.Load(now.Format(time.DateOnly))
		if err != nil {
			t.Fatal(err)
		}
		d.Record(domain.Observation{Details: domain.Details{ID: "abc", PositionAt: now, Destination: &domain.Airport{Code: "SFO"}}}, 2)
		if rows := d.MissingAirports(now); len(rows) != 1 || rows[0].Count != 1 {
			t.Fatal(rows)
		}
		if err = db.Save(d); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	db, err := Open(path, "mock")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d, err := db.Load(now.Format(time.DateOnly))
	if err != nil || len(d.MissingAirports(now)) > 0 {
		t.Fatal(err, d)
	}
}
