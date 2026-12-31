package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"skywindow/internal/app"
	"skywindow/internal/store"
)

func TestSettingsAPI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "phone.sqlite")
	now := time.Now()
	open := func() (*app.Service, *store.DB) {
		db, err := store.Open(path, "mock")
		if err != nil {
			t.Fatal(err)
		}
		s, err := app.Persistent(now, "single", db, nil)
		if err != nil {
			db.Close()
			t.Fatal(err)
		}
		return s, db
	}
	s, db := open()
	h := Handler(s, "8082", nil)
	request := func(method, body string, status int, code string) store.Preferences {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:8082/api/settings", strings.NewReader(body))
		if status != 415 {
			r.Header.Set("Content-Type", "application/json; charset=utf-8")
		}
		if status == 403 {
			r.Header.Set("Origin", "http://other.invalid")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		if status != 200 {
			var res struct{ Error struct{ Code string } }
			if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || res.Error.Code != code {
				t.Fatal(w.Body.String())
			}
			return store.Preferences{}
		}
		var p store.Preferences
		var fields map[string]any
		if json.Unmarshal(w.Body.Bytes(), &p) != nil || json.Unmarshal(w.Body.Bytes(), &fields) != nil || len(fields) != 9 {
			t.Fatal(w.Body.String())
		}
		return p
	}
	initial := request("GET", "", 200, "")
	if initial.Radius != 8 || initial.Bearing != 283 || initial.PollInterval != 10 || !initial.Weather || !initial.QR {
		t.Fatal(initial)
	}
	for _, body := range []string{"{}", "null", "[]", `{"radiusKm":1,"radiusKm":2}`, `{"radiusKm":1}{}`, strings.Repeat(" ", 4096) + "{}"} {
		request("PATCH", body, 400, "invalid_request")
	}
	for _, body := range []string{`{"radiusKm":7,"viewBearingDeg":360}`, `{"radiusKm":null}`, `{"radiusKm":0}`, `{"latitude":1}`, `{"pollIntervalSec":9}`, `{"switchPercent":101}`, `{"maxAgeSec":0}`, `{"minDisplaySec":1.5}`, `{"lastSeenSec":-1}`, `{"weatherEnabled":"true"}`, `{"qrEnabled":"true"}`} {
		request("PATCH", body, 400, "invalid_setting")
	}
	request("PATCH", "{}", 415, "unsupported_media_type")
	request("PATCH", "{}", 403, "forbidden")
	if initial != s.Settings() {
		t.Fatal("failed patch changed settings")
	}
	p := request("PATCH", `{"viewBearingDeg":0,"minDisplaySec":0,"switchPercent":0,"lastSeenSec":0,"weatherEnabled":false,"qrEnabled":false,"pollIntervalSec":90,"maxAgeSec":40}`, 200, "")
	if p.Bearing != 0 || p.Radius != 8 || p.MinDisplay != 0 || p.SwitchPercent != 0 || p.LastSeen != 0 || p.Weather || p.QR || p.PollInterval != 90 || p.Age != 40 {
		t.Fatal(p)
	}
	s.Tick(now.Add(time.Second))
	c, _ := s.Read()
	if c.Aircraft == nil || *c.Aircraft.Arrow != 13 || c.Aircraft.FR24URL != nil {
		t.Fatal("bearing or qrEnabled not applied")
	}
	p = request("PATCH", `{"radiusKm":1}`, 200, "")
	s.Tick(now.Add(2 * time.Second))
	c, _ = s.Read()
	if c.Status != "idle" || c.Saver.Weather != nil || c.Saver.Count != 1 {
		t.Fatal(c)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	request("PATCH", `{"radiusKm":7}`, 503, "settings_unavailable")
	if s.Settings() != p {
		t.Fatal("failed storage changed runtime")
	}
	restored, db := open()
	defer db.Close()
	if restored.Settings() != p {
		t.Fatal("lost settings after restart")
	}
}
