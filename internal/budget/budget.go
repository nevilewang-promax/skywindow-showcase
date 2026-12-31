// Package budget accounts for requests from all processes sharing a SQLite file.
// It stores no URLs, callsigns, API credentials or location data.
package budget

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
	_ "time/tzdata"

	_ "modernc.org/sqlite"
)

const DefaultFile = "data/budget.sqlite"
const zone = "Europe/Helsinki"
const window = 15 * time.Minute

type rule struct {
	host, id   string
	limit, gap int
}

var rules = []rule{
	{"opendata.adsb.fi", "adsb.fi", 10000, 1},
	{"api.adsbdb.com", "adsbdb", 2000, 1},
	{"api.adsb.lol", "adsb.lol", 400, 2},
	{"api.airplanes.live", "airplanes.live", 100, 2},
	{"api.open-meteo.com", "open-meteo", 200, 1},
}

type DB struct {
	db  *sql.DB
	loc *time.Location
	now func() time.Time
}
type Report struct {
	daySeconds  float64
	Timezone    string    `json:"timezone"`
	Date        string    `json:"date"`
	GeneratedAt time.Time `json:"generatedAt"`
	ResetsAt    time.Time `json:"resetsAt"`
	Sources     []Source  `json:"sources"`
}
type Source struct {
	ID        string     `json:"id"`
	Limit     int        `json:"dailyLimit"`
	Used      int        `json:"used"`
	Remaining int        `json:"remaining"`
	Recent    int        `json:"recentRequests"`
	Estimated *time.Time `json:"estimatedExhaustionAt"`
	Status    string     `json:"status"`
	Gap       int        `json:"minIntervalSec"`
	Retry     *time.Time `json:"retryAt"`
	Last      *time.Time `json:"lastRequestAt"`
}

func Open(path string) (*DB, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	b := &DB{db: db, loc: loc, now: time.Now}
	if err = b.init(); err != nil {
		db.Close()
		return nil, err
	}
	return b, nil
}
func (b *DB) Close() error { return b.db.Close() }
func (b *DB) init() error {
	_, err := b.db.Exec(`PRAGMA busy_timeout=2500;
 CREATE TABLE IF NOT EXISTS api_budget (
 id TEXT PRIMARY KEY, daily_limit INTEGER NOT NULL, day TEXT NOT NULL DEFAULT '',
 used INTEGER NOT NULL DEFAULT 0, last_ms INTEGER NOT NULL DEFAULT 0,
 cooldown_ms INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS api_recent (id TEXT NOT NULL, at_ms INTEGER NOT NULL);
 CREATE INDEX IF NOT EXISTS api_recent_time ON api_recent(at_ms);`)
	if err != nil {
		return err
	}
	for _, r := range rules {
		if _, err = b.db.Exec("INSERT OR IGNORE INTO api_budget(id,daily_limit) VALUES(?,?)", r.id, r.limit); err != nil {
			return err
		}
	}
	return nil
}

func (b *DB) period() Report {
	now := b.now().In(b.loc)
	y, m, d := now.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, b.loc)
	end := start.AddDate(0, 0, 1)
	return Report{daySeconds: end.Sub(start).Seconds(), Timezone: zone, Date: now.Format(time.DateOnly), GeneratedAt: now.UTC(), ResetsAt: end.UTC()}
}

type counters struct {
	day                 string
	limit, used, recent int
	last, cool          int64
}

func (c counters) source(r rule, p Report) Source {
	now := p.GeneratedAt
	s := Source{ID: r.id, Limit: c.limit, Recent: c.recent, Gap: r.gap, Status: "ok"}
	if c.day == p.Date {
		s.Used = c.used
	}
	s.Remaining = max(0, s.Limit-s.Used)
	var next time.Time
	// Only stretch the interval when consumption is ahead of the time left.
	// A normal single 10s poller can run all day under the default cap.
	if s.Remaining > 0 && s.Used*100 >= 80*s.Limit && c.last != 0 {
		// Anchor pacing at the last reservation so repeated reads cannot
		// move the retry deadline. Helsinki days may be 23 or 25 hours.
		seconds := p.ResetsAt.Sub(time.UnixMilli(c.last)).Seconds()
		if seconds*float64(s.Limit) > p.daySeconds*float64(s.Remaining) {
			s.Gap = max(s.Gap, int(math.Ceil(seconds/float64(s.Remaining+1))))
			if s.Gap > r.gap {
				s.Status = "paced"
			}
		}
	}
	if c.last != 0 {
		last := time.UnixMilli(c.last).UTC()
		s.Last = &last
		next = last.Add(time.Duration(s.Gap) * time.Second)
		if s.Gap > r.gap && next.After(p.ResetsAt) {
			next = p.ResetsAt
		}
	}
	if cool := time.UnixMilli(c.cool).UTC(); cool.After(now) {
		s.Status = "cooldown"
		if cool.After(next) {
			next = cool
		}
	}
	if s.Limit == 0 {
		s.Status = "paused"
		return s
	}
	if s.Remaining == 0 {
		s.Status = "exhausted"
		if p.ResetsAt.After(next) {
			next = p.ResetsAt
		}
	}
	if next.After(now) {
		s.Retry = &next
	}
	if s.Recent >= 3 && s.Remaining > 0 && s.Status != "cooldown" {
		estimate := now.Add(time.Duration(s.Remaining) * window / time.Duration(s.Recent))
		if estimate.Before(p.ResetsAt) {
			s.Estimated = &estimate
		}
	}
	return s
}

func (b *DB) Report() (Report, error) { return b.update(nil) }

type Invalid string

func (i Invalid) Error() string { return "invalid budget: " + string(i) }
func (b *DB) Set(limits map[string]int) (Report, error) {
	if len(limits) == 0 {
		return Report{}, errors.New("empty limits")
	}
	for id, n := range limits {
		known := false
		for _, r := range rules {
			if r.id == id {
				known = true
				break
			}
		}
		if !known || n < 0 || n > 1000000 {
			return Report{}, Invalid(id)
		}
	}
	return b.update(limits)
}
func (b *DB) update(limits map[string]int) (Report, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return Report{}, err
	}
	defer tx.Rollback()
	for id, n := range limits {
		if _, err = tx.Exec("UPDATE api_budget SET daily_limit=? WHERE id=?", n, id); err != nil {
			return Report{}, err
		}
	}
	p := b.period()
	for _, r := range rules {
		var c counters
		err = tx.QueryRow(`SELECT day,daily_limit,used,last_ms,cooldown_ms,
 (SELECT count(*) FROM api_recent WHERE id=? AND at_ms>? AND at_ms<=?) FROM api_budget WHERE id=?`,
			r.id, p.GeneratedAt.Add(-window).UnixMilli(), p.GeneratedAt.UnixMilli(), r.id).Scan(&c.day, &c.limit, &c.used, &c.last, &c.cool, &c.recent)
		if err != nil {
			return Report{}, err
		}
		p.Sources = append(p.Sources, c.source(r, p))
	}
	return p, tx.Commit()
}

// Hold is a local refusal. It must not be cached as a failed route lookup.
type Hold struct {
	Status string
	Wait   time.Duration
}

func (h *Hold) Error() string { return fmt.Sprintf("API budget %s, retry in %v", h.Status, h.Wait) }

func (b *DB) reserve(r rule) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Acquire the SQLite write lock BEFORE checking counters across processes.
	if _, err = tx.Exec("UPDATE api_budget SET used=used WHERE id=?", r.id); err != nil {
		return err
	}
	p := b.period()
	var c counters
	err = tx.QueryRow("SELECT day,daily_limit,used,last_ms,cooldown_ms FROM api_budget WHERE id=?", r.id).Scan(&c.day, &c.limit, &c.used, &c.last, &c.cool)
	if err != nil {
		return err
	}
	s := c.source(r, p)
	if s.Retry != nil || s.Status == "paused" {
		wait := time.Minute
		if s.Retry != nil {
			wait = s.Retry.Sub(p.GeneratedAt)
		}
		return &Hold{Status: s.Status, Wait: wait}
	}
	now := p.GeneratedAt.UnixMilli()
	if _, err = tx.Exec("UPDATE api_budget SET used=?,day=?,last_ms=? WHERE id=?", s.Used+1, p.Date, now, r.id); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM api_recent WHERE at_ms<=?", p.GeneratedAt.Add(-window).UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO api_recent(id,at_ms) VALUES(?,?)", r.id, now); err != nil {
		return err
	}
	return tx.Commit()
}
