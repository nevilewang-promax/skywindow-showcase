package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skywindow/internal/app"
)

func TestDeviceLink(t *testing.T) {
	d := &deviceLink{}
	now := time.Now()
	for _, bad := range []string{"", "v1", "v1 1 1 1 1 1 1 0 -", "v2 1 1 1 1 1 1 5 -"} {
		d.report(bad, now)
	}
	if d.snapshot(now).Seen != nil {
		t.Fatal("bad heartbeat accepted")
	}
	d.report("v1 87 0 -59 456 12 23 5 -", now)
	s := d.snapshot(now)
	if !s.Online || *s.Battery != 87 || *s.Charging || *s.Signal != -59 || *s.Uptime != 456 || !s.Sync.Equal(now.Add(-12*time.Second)) || !s.Full.Equal(now.Add(-23*time.Second)) {
		t.Fatal(s)
	}
	if d.snapshot(now.Add(31 * time.Second)).Online {
		t.Fatal("stale")
	}
	d.report("v1 500 - 0 - - - 60 -", now)
	s = d.snapshot(now.Add(time.Minute))
	if !s.Online || s.Battery != nil || s.Charging != nil || s.Full != nil || s.Sync != nil || s.Signal != nil || s.Uptime != nil {
		t.Fatal(s)
	}
	d.state.Pending = "refresh"
	d.expires = now
	if d.snapshot(now).Result != "expired" {
		t.Fatal("timeout")
	}
}
func TestDeviceCommands(t *testing.T) {
	s := app.New(time.Now(), "idle")
	h := Handler(s, "8080", nil)
	_, tag := s.Display()
	req := func(method, path, body, hb string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:8080/"+path, strings.NewReader(body))
		r.Header.Set("If-None-Match", tag)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-SkyWindow-Device", hb)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s got %d want %d", path, w.Code, code)
		}
		return w
	}
	req("POST", "api/device", `{"action":"other"}`, "", 400)
	req("POST", "api/device", `{"action":"refresh","action":"refresh"}`, "", 400)
	for _, cmd := range []string{"refresh", "reconnect"} {
		body := `{"action":"` + cmd + `"}`
		req("POST", "api/device", body, "", 202)
		req("POST", "api/device", body, "", 409)
		req("GET", "display.png", "", "", 304)
		const hb = "v1 88 1 -42 120 3 19 5 "
		w := req("GET", "display.png", "", hb+"-", 200)
		header := w.Header().Get("X-SkyWindow-Command")
		parts := strings.Fields(header)
		if len(parts) != 2 || parts[0] != cmd {
			t.Fatal(header)
		}
		if req("GET", "display.png", "", hb+"wrong", 200).Header().Get("X-SkyWindow-Command") != header {
			t.Fatal("lost command")
		}
		req("GET", "display.png", "", hb+parts[1], 304)
		status := req("GET", "api/device", "", "", 200).Body.String()
		if !strings.Contains(status, `"result":"done"`) || !strings.Contains(status, `"online":true`) {
			t.Fatal(status)
		}
	}
}
