package budget

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// Transport is shared by the live lookup clients and the standalone probe.
// Refuse unregistered hosts so new providers cannot accidentally bypass accounting.
type Transport struct {
	Budget *DB
	Base   http.RoundTripper
}

func (t Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	var source rule
	for _, r := range rules {
		if req.URL.Hostname() == r.host {
			source = r
			break
		}
	}
	if source.id == "" || t.Budget == nil {
		return nil, errors.New("missing API budget or unknown host")
	}
	if err := t.Budget.reserve(source); err != nil {
		return nil, fmt.Errorf("reserve %s: %w", source.id, err)
	}
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	res, err := base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	now := t.Budget.now()
	wait := RetryAfter(res, now)
	if wait > 0 {
		_, err = t.Budget.db.Exec("UPDATE api_budget SET cooldown_ms=max(cooldown_ms,?) WHERE id=?", now.Add(wait).UnixMilli(), source.id)
		if err != nil {
			res.Body.Close()
			return nil, fmt.Errorf("save cooldown: %w", err)
		}
	}
	return res, nil
}

func RetryAfter(res *http.Response, now time.Time) time.Duration {
	var wait time.Duration
	if res.StatusCode == http.StatusTooManyRequests {
		wait = time.Minute
	}
	header := res.Header.Get("Retry-After")
	if n, err := strconv.ParseUint(header, 10, 32); err == nil {
		wait = max(wait, time.Duration(n)*time.Second)
	} else if date, err := http.ParseTime(header); err == nil {
		wait = max(wait, date.Sub(now))
	}
	return wait
}
