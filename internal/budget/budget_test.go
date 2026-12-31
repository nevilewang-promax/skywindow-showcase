package budget

import (
	"errors"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func shared(t *testing.T) (*DB, *DB, *time.Time) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "budget.sqlite")
	now := time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
	open := func() *DB {
		b, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		b.now = func() time.Time { return now }
		t.Cleanup(func() { b.Close() })
		return b
	}
	return open(), open(), &now
}
func state(t *testing.T, b *DB) Source {
	t.Helper()
	p, err := b.Report()
	if err != nil {
		t.Fatal(err)
	}
	return p.Sources[0]
}
func TestSharedLastSlot(t *testing.T) {
	a, b, now := shared(t)
	if _, err := a.Set(map[string]int{"adsb.fi": 1}); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 12)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(db *DB) { defer wg.Done(); errs <- db.reserve(rules[0]) }([]*DB{a, b}[i%2])
	}
	wg.Wait()
	close(errs)
	sent := 0
	for err := range errs {
		if err == nil {
			sent++
			continue
		}
		var hold *Hold
		if !errors.As(err, &hold) || hold.Status != "exhausted" {
			t.Fatal(err)
		}
	}
	s := state(t, b)
	if sent != 1 || s.Used != 1 || s.Remaining != 0 || s.Recent != 1 || s.Status != "exhausted" {
		t.Fatal(sent, s)
	}
	if _, err := a.Set(map[string]int{"adsb.fi": 0}); err != nil {
		t.Fatal(err)
	}
	if b.reserve(rules[0]) == nil || state(t, b).Status != "paused" {
		t.Fatal("pause")
	}
	*now = now.Add(2 * time.Second)
	if _, err := b.Set(map[string]int{"adsb.fi": 20}); err != nil {
		t.Fatal(err)
	}
	if err := a.reserve(rules[0]); err != nil {
		t.Fatal(err)
	}
	if state(t, b).Used != 2 {
		t.Fatal("limit change reset count")
	}
	if err := b.reserve(rules[1]); err != nil {
		t.Fatal(err)
	}
}
func TestProjectionAndPacing(t *testing.T) {
	a, b, now := shared(t)
	if _, err := a.Set(map[string]int{"adsb.fi": 5}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := b.reserve(rules[0]); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(10 * time.Second)
	}
	s := state(t, a)
	if s.Status != "paced" || s.Remaining != 1 || s.Gap <= 10 || s.Estimated == nil || !s.Estimated.Equal(now.Add(225*time.Second)) {
		t.Fatal(s)
	}
	if err := a.reserve(rules[0]); err == nil {
		t.Fatal("not slowed")
	}
	*now = now.Add(16 * time.Minute)
	later := state(t, a)
	if later.Recent != 0 || later.Estimated != nil || !later.Retry.Equal(*s.Retry) {
		t.Fatal(later)
	}
	*now = *s.Retry
	if err := b.reserve(rules[0]); err != nil {
		t.Fatal(err)
	}
	if state(t, a).Status != "exhausted" {
		t.Fatal("not stopped")
	}
}

type stub func(*http.Request) (*http.Response, error)

func (fn stub) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }
func TestCooldownSurvivesMidnight(t *testing.T) {
	a, b, now := shared(t)
	*now = time.Date(2026, 3, 28, 21, 59, 50, 0, time.UTC)
	calls := 0
	tr := Transport{Budget: a, Base: stub(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"180"}}, Body: http.NoBody}, nil
	})}
	req, _ := http.NewRequest("GET", "https://opendata.adsb.fi/test", nil)
	if _, err := tr.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	tr.Budget = b
	*now = now.Add(11 * time.Second)
	if _, err := tr.RoundTrip(req); err == nil || calls != 1 {
		t.Fatal("cooldown not shared")
	}
	p, err := b.Report()
	if err != nil {
		t.Fatal(err)
	}
	s := p.Sources[0]
	if s.Status != "cooldown" || s.Used != 0 || s.Retry.Sub(*now) != 169*time.Second || p.daySeconds != 23*3600 {
		t.Fatal(p)
	}
	*now = *s.Retry
	tr.Base = stub(func(*http.Request) (*http.Response, error) { return nil, errors.New("timeout") })
	if _, err := tr.RoundTrip(req); err == nil || state(t, a).Used != 1 {
		t.Fatal("attempt not counted")
	}
	if _, err := b.Set(map[string]int{"adsb.fi": 20, "unknown": 0}); err == nil || state(t, a).Limit != 10000 {
		t.Fatal("non-atomic limits")
	}
}
func TestRetryAfter(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	r := &http.Response{StatusCode: 429, Header: make(http.Header)}
	if RetryAfter(r, now) != time.Minute {
		t.Fatal("default cooldown")
	}
	r.Header.Set("Retry-After", now.Add(4*time.Minute).Format(http.TimeFormat))
	if RetryAfter(r, now) != 4*time.Minute {
		t.Fatal("HTTP date")
	}
}
