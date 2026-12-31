package httpapi

import (
	"encoding/json"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"skywindow/internal/app"
)

// One in-memory link per server. Only a tagged Kindle pull is a heartbeat.
// A browser preview (including a conditional GET) must never consume a command.
type deviceLink struct {
	mu       sync.Mutex
	state    deviceStatus
	expires  time.Time
	id       string
	interval int
}
type deviceStatus struct {
	Now      time.Time       `json:"now"`
	Online   bool            `json:"online"`
	Seen     *time.Time      `json:"seenAt"`
	Sync     *time.Time      `json:"syncedAt"`
	Full     *time.Time      `json:"fullAt"`
	Battery  *int            `json:"battery"`
	Charging *bool           `json:"charging"`
	Signal   *int            `json:"signalDbm"`
	Uptime   *int            `json:"uptimeSec"`
	Pending  string          `json:"pending"`
	Result   string          `json:"result"`
	Render   app.RenderStats `json:"render"`
}

func (d *deviceLink) expire(now time.Time) {
	if d.state.Pending != "" && !now.Before(d.expires) {
		d.state.Pending = ""
		d.state.Result = "expired"
	}
}
func (d *deviceLink) snapshot(now time.Time) deviceStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.expire(now)
	s := d.state
	s.Now = now
	s.Online = s.Seen != nil && now.Sub(*s.Seen) <= time.Duration(max(30, 3*d.interval))*time.Second
	return s
}

func (d *deviceLink) report(raw string, now time.Time) string {
	if len(raw) > 128 {
		return ""
	}
	f := strings.Fields(raw)
	if len(f) != 9 || f[0] != "v1" {
		return ""
	}
	number := func(i, low, high int) *int {
		n, err := strconv.Atoi(f[i])
		if err != nil || n < low || n > high {
			return nil
		}
		return &n
	}
	interval := number(7, 1, 3600)
	if interval == nil {
		return ""
	}
	// Relative ages avoid depending on the Kindle's wall clock.
	timestamp := func(i int) *time.Time {
		age := number(i, 0, 315360000)
		if age == nil {
			return nil
		}
		at := now.Add(-time.Duration(*age) * time.Second)
		return &at
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.expire(now)
	s := &d.state
	d.interval = *interval
	s.Seen = &now
	s.Battery = number(1, 0, 100)
	s.Charging = nil
	if c := number(2, 0, 1); c != nil {
		v := *c == 1
		s.Charging = &v
	}
	s.Signal = number(3, -127, -1)
	s.Uptime = number(4, 0, 2147483647)
	s.Sync, s.Full = timestamp(5), timestamp(6)
	if s.Pending != "" {
		if f[8] == d.id {
			s.Pending = ""
			s.Result = "done"
		} else {
			return s.Pending + " " + d.id
		}
	}
	return ""
}

func (d *deviceLink) command(w http.ResponseWriter, r *http.Request) {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" {
		fail(w, 415, "unsupported_media_type")
		return
	}
	fields, ok := settingsObject(http.MaxBytesReader(w, r.Body, 512))
	var action string
	if !ok || len(fields) != 1 || json.Unmarshal(fields["action"], &action) != nil || (action != "refresh" && action != "reconnect") {
		fail(w, 400, "invalid_request")
		return
	}
	now := time.Now()
	d.mu.Lock()
	d.expire(now)
	if d.state.Pending != "" {
		d.mu.Unlock()
		fail(w, 409, "device_busy")
		return
	}
	d.state.Pending = action
	d.state.Result = ""
	d.id = strconv.FormatInt(now.UnixNano(), 10)
	d.expires = now.Add(time.Duration(max(180, d.interval*3)) * time.Second)
	d.mu.Unlock()
	respond(w, 202, map[string]string{"pending": action})
}
