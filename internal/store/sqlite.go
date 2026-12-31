// Package store keeps local preferences and the current day's Auto statistics.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
	"skywindow/internal/domain"
)

type DB struct {
	db     *sql.DB
	source string
	// Owned by the service writer. Only advance after a successful transaction.
	saved domain.Daily
}

type Preferences struct {
	domain.Config
	domain.Policy
	Bearing float64 `json:"viewBearingDeg"`
}

func (p Preferences) InvalidField() string {
	switch {
	case !(p.Radius > 0 && p.Radius <= 20015):
		return "radiusKm"
	case p.Age < 1 || p.Age > 86400:
		return "maxAgeSec"
	case !(p.Bearing >= 0 && p.Bearing < 360):
		return "viewBearingDeg"
	case p.MinDisplay < 0 || p.MinDisplay > 600:
		return "minDisplaySec"
	case p.SwitchPercent < 0 || p.SwitchPercent > 100:
		return "switchPercent"
	case p.LastSeen < 0 || p.LastSeen > 3600:
		return "lastSeenSec"
	case p.PollInterval < 10 || p.PollInterval > 3600:
		return "pollIntervalSec"
	}
	return ""
}

func (p Preferences) validate() error {
	if field := p.InvalidField(); field != "" {
		return fmt.Errorf("invalid setting: %s", field)
	}
	return nil
}

func Open(path, source string) (*DB, error) {
	if source != "mock" && source != "real" {
		return nil, errors.New("invalid data source")
	}
	if path == "" {
		return nil, errors.New("empty database path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	d := &DB{db: db, source: source}
	if err = d.init(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open SQLite: %w", err)
	}
	return d, nil
}

func (d *DB) Close() error { return d.db.Close() }

func (d *DB) init() error {
	if _, err := d.db.Exec("PRAGMA busy_timeout=1000"); err != nil {
		return err
	}
	var version int
	if err := d.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if _, err := d.db.Exec("CREATE TABLE IF NOT EXISTS sky_reports(source TEXT PRIMARY KEY, payload BLOB NOT NULL)"); err != nil {
		return err
	}
	if version == 4 {
		return nil
	}
	if version != 0 && version != 1 && version != 2 && version != 3 {
		return fmt.Errorf("unsupported schema version %d", version)
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if version == 0 {
		_, err = tx.Exec(`
 CREATE TABLE IF NOT EXISTS preferences (
 source TEXT PRIMARY KEY, radius_km REAL NOT NULL, max_age_sec INTEGER NOT NULL, bearing_deg REAL NOT NULL
 );
 CREATE TABLE IF NOT EXISTS daily (
 source TEXT PRIMARY KEY, local_day TEXT NOT NULL, last_ns INTEGER
 );
 CREATE TABLE IF NOT EXISTS seen (
 source TEXT NOT NULL, aircraft_id TEXT NOT NULL,
 PRIMARY KEY(source,aircraft_id)
 ) WITHOUT ROWID;
 `)
		if err != nil {
			return err
		}
	}
	if version < 2 {
		_, err = tx.Exec(`
 ALTER TABLE preferences ADD COLUMN min_display_sec INTEGER NOT NULL DEFAULT 30;
 ALTER TABLE preferences ADD COLUMN switch_percent INTEGER NOT NULL DEFAULT 20;
 ALTER TABLE preferences ADD COLUMN last_seen_sec INTEGER NOT NULL DEFAULT 60;
 ALTER TABLE preferences ADD COLUMN poll_interval_sec INTEGER NOT NULL DEFAULT 10;
 ALTER TABLE preferences ADD COLUMN weather_enabled INTEGER NOT NULL DEFAULT 1;`)
		if err != nil {
			return err
		}
	}
	if version < 3 {
		_, err = tx.Exec(`
 ALTER TABLE preferences ADD COLUMN qr_enabled INTEGER NOT NULL DEFAULT 1;`)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(`
 CREATE TABLE IF NOT EXISTS recent (
 source TEXT NOT NULL,
 aircraft_id TEXT NOT NULL,
 callsign TEXT,
 flight_no TEXT,
 airline TEXT,
 origin TEXT,
 destination TEXT,
 aircraft_type TEXT,
 min_distance_km REAL NOT NULL,
 seen_ns INTEGER NOT NULL,
 PRIMARY KEY(source,aircraft_id)
 ) WITHOUT ROWID;
 PRAGMA user_version=4;`)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) Preferences(defaults Preferences) (Preferences, error) {
	p := defaults
	err := d.db.QueryRow(`SELECT radius_km,max_age_sec,bearing_deg,min_display_sec,switch_percent,
 last_seen_sec,poll_interval_sec,weather_enabled,qr_enabled FROM preferences WHERE source=?`, d.source).Scan(
		&p.Radius, &p.Age, &p.Bearing, &p.MinDisplay, &p.SwitchPercent, &p.LastSeen, &p.PollInterval, &p.Weather, &p.QR)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults, defaults.validate()
	}
	if err != nil {
		return p, err
	}
	return p, p.validate()
}
func (d *DB) SavePreferences(p Preferences) error {
	if err := p.validate(); err != nil {
		return err
	}
	_, err := d.db.Exec(`INSERT INTO preferences(source,radius_km,max_age_sec,bearing_deg,min_display_sec,
 switch_percent,last_seen_sec,poll_interval_sec,weather_enabled,qr_enabled) VALUES(?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(source) DO UPDATE SET radius_km=excluded.radius_km,max_age_sec=excluded.max_age_sec,
 bearing_deg=excluded.bearing_deg,min_display_sec=excluded.min_display_sec,switch_percent=excluded.switch_percent,
 last_seen_sec=excluded.last_seen_sec,poll_interval_sec=excluded.poll_interval_sec,weather_enabled=excluded.weather_enabled,
 qr_enabled=excluded.qr_enabled`,
		d.source, p.Radius, p.Age, p.Bearing, p.MinDisplay, p.SwitchPercent, p.LastSeen, p.PollInterval, p.Weather, p.QR)
	return err
}

func nullStr(s sql.NullString) *string {
	if !s.Valid || s.String == "" {
		return nil
	}
	v := s.String
	return &v
}

func sqlStr(p *string) any {
	if p == nil || *p == "" {
		return nil
	}
	return *p
}

func (d *DB) Load(day string) (domain.Daily, error) {
	state := domain.Daily{Day: day, Seen: map[string]bool{}, Recent: map[string]domain.RecentFlight{}}
	tx, err := d.db.Begin()
	if err != nil {
		return state, err
	}
	defer tx.Rollback()
	var payload []byte
	var archive reportArchive
	err = tx.QueryRow("SELECT payload FROM sky_reports WHERE source=?", d.source).Scan(&payload)
	if err == nil {
		if err = json.Unmarshal(payload, &archive); err != nil {
			return state, err
		}
		state.History = archive.History
		date, _ := time.Parse(time.DateOnly, day)
		cutoff := date.AddDate(0, 0, -31).Format(time.DateOnly)
		for key := range state.History {
			if key > day || key < cutoff {
				delete(state.History, key)
			}
		}
		if archive.Day == day {
			state.DisplayedID = archive.DisplayedID
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return state, err
	}
	var stored string
	var last sql.NullInt64
	err = tx.QueryRow("SELECT local_day,last_ns FROM daily WHERE source=?", d.source).Scan(&stored, &last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return state, err
	}
	if day != stored {
		if err = d.roll(tx, day); err != nil {
			return state, err
		}
	} else {
		if last.Valid {
			state.Last = domain.Ptr(time.Unix(0, last.Int64).UTC())
		}
		rows, err := tx.Query("SELECT aircraft_id FROM seen WHERE source=?", d.source)
		if err != nil {
			return state, err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				return state, err
			}
			state.Seen[id] = true
		}
		if err = rows.Err(); err != nil {
			return state, err
		}
		rrows, err := tx.Query(`SELECT aircraft_id,callsign,flight_no,airline,origin,destination,aircraft_type,min_distance_km,seen_ns
 FROM recent WHERE source=?`, d.source)
		if err != nil {
			return state, err
		}
		defer rrows.Close()
		for rrows.Next() {
			var id string
			var call, fno, airline, orig, dest, kind sql.NullString
			var dist float64
			var seenNS int64
			if err = rrows.Scan(&id, &call, &fno, &airline, &orig, &dest, &kind, &dist, &seenNS); err != nil {
				return state, err
			}
			state.Recent[id] = domain.RecentFlight{
				ID:          id,
				Callsign:    nullStr(call),
				FlightNo:    nullStr(fno),
				Airline:     nullStr(airline),
				Origin:      nullStr(orig),
				Destination: nullStr(dest),
				Type:        nullStr(kind),
				MinDistance: dist,
				SeenAt:      time.Unix(0, seenNS).UTC(),
			}
		}
		if err = rrows.Err(); err != nil {
			return state, err
		}
	}
	if err = tx.Commit(); err != nil {
		return state, err
	}
	state.RestoreStats()
	d.saved = cloneDaily(state)
	return state, nil
}

type reportArchive struct {
	Day         string
	DisplayedID string
	History     map[string]*domain.DayStats
}

func cloneDaily(state domain.Daily) domain.Daily {
	cp := domain.Daily{
		Day:     state.Day,
		Seen:    make(map[string]bool, len(state.Seen)),
		Last:    state.Last,
		Recent:  make(map[string]domain.RecentFlight, len(state.Recent)),
		Version: state.Version,
	}
	for id := range state.Seen {
		cp.Seen[id] = true
	}
	for id, r := range state.Recent {
		cp.Recent[id] = r
	}
	return cp
}

func (d *DB) roll(tx *sql.Tx, day string) error {
	if _, err := tx.Exec("DELETE FROM seen WHERE source=?", d.source); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM recent WHERE source=?", d.source); err != nil {
		return err
	}
	_, err := tx.Exec("INSERT OR REPLACE INTO daily(source,local_day,last_ns) VALUES(?,?,NULL)", d.source, day)
	return err
}

func recentEqual(a, b domain.RecentFlight) bool {
	eq := func(x, y *string) bool {
		if x == nil || y == nil {
			return x == y
		}
		return *x == *y
	}
	return a.ID == b.ID && a.MinDistance == b.MinDistance && a.SeenAt.Equal(b.SeenAt) &&
		eq(a.Callsign, b.Callsign) && eq(a.FlightNo, b.FlightNo) && eq(a.Airline, b.Airline) &&
		eq(a.Origin, b.Origin) && eq(a.Destination, b.Destination) && eq(a.Type, b.Type)
}

// Save writes only new IDs, updated recent summaries, and the latest observation.
// The engine's set grows monotonically until local midnight, including while Track is active.
func (d *DB) Save(state domain.Daily) error {
	rollover := state.Day != d.saved.Day
	if !rollover && state.Version == d.saved.Version && len(state.Seen) == len(d.saved.Seen) && len(state.Recent) == len(d.saved.Recent) && state.Last == d.saved.Last {
		return nil
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if rollover {
		if err = d.roll(tx, state.Day); err != nil {
			return err
		}
	}
	if rollover || len(state.Seen) != len(d.saved.Seen) {
		for id := range state.Seen {
			if !rollover && d.saved.Seen[id] {
				continue
			}
			if _, err = tx.Exec("INSERT OR IGNORE INTO seen(source,aircraft_id) VALUES(?,?)", d.source, id); err != nil {
				return err
			}
		}
	}
	for id, r := range state.Recent {
		if prev, ok := d.saved.Recent[id]; !rollover && ok && recentEqual(prev, r) {
			continue
		}
		_, err = tx.Exec(`INSERT INTO recent(source,aircraft_id,callsign,flight_no,airline,origin,destination,aircraft_type,min_distance_km,seen_ns)
 VALUES(?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(source,aircraft_id) DO UPDATE SET callsign=excluded.callsign,flight_no=excluded.flight_no,
 airline=excluded.airline,origin=excluded.origin,destination=excluded.destination,
 aircraft_type=excluded.aircraft_type,min_distance_km=excluded.min_distance_km,seen_ns=excluded.seen_ns`,
			d.source, r.ID, sqlStr(r.Callsign), sqlStr(r.FlightNo), sqlStr(r.Airline),
			sqlStr(r.Origin), sqlStr(r.Destination), sqlStr(r.Type), r.MinDistance, r.SeenAt.UnixNano())
		if err != nil {
			return err
		}
	}
	if state.Last != nil {
		if _, err = tx.Exec("UPDATE daily SET last_ns=? WHERE source=? AND local_day=? AND (last_ns IS NULL OR last_ns<?)", state.Last.UnixNano(), d.source, state.Day, state.Last.UnixNano()); err != nil {
			return err
		}
	}
	payload, err := json.Marshal(reportArchive{state.Day, state.DisplayedID, state.History})
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO sky_reports(source,payload) VALUES(?,?)", d.source, payload); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	d.saved = cloneDaily(state)
	return nil
}
