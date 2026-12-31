package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"

	"skywindow/internal/app"
	"skywindow/internal/store"
)

// Read a single non-empty object and reject duplicate keys before merging.
func settingsObject(body io.Reader) (map[string]json.RawMessage, bool) {
	d := json.NewDecoder(body)
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		tok, err := d.Token()
		name, ok := tok.(string)
		if err != nil || !ok || fields[name] != nil {
			return nil, false
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return nil, false
		}
		fields[name] = value
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return nil, false
	}
	_, err := d.Token()
	return fields, len(fields) > 0 && err == io.EOF
}

func patchSettings(s *app.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if kind != "application/json" {
			fail(w, 415, "unsupported_media_type")
			return
		}
		fields, ok := settingsObject(http.MaxBytesReader(w, r.Body, 4096))
		if !ok {
			fail(w, 400, "invalid_request")
			return
		}
		p, err := s.ApplySettings(func(p *store.Preferences) error {
			targets := map[string]any{
				"radiusKm": &p.Radius, "viewBearingDeg": &p.Bearing, "maxAgeSec": &p.Age,
				"minDisplaySec": &p.MinDisplay, "switchPercent": &p.SwitchPercent,
				"lastSeenSec": &p.LastSeen, "pollIntervalSec": &p.PollInterval,
				"weatherEnabled": &p.Weather, "qrEnabled": &p.QR,
			}
			for key, raw := range fields {
				dst, known := targets[key]
				if !known || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, dst) != nil {
					return app.InvalidSetting(key)
				}
			}
			return nil
		})
		var invalid app.InvalidSetting
		switch {
		case err == nil:
			respond(w, 200, p)
		case errors.As(err, &invalid):
			settingError(w, "invalid_setting", string(invalid), err.Error())
		case errors.Is(err, app.ErrCoverage):
			settingError(w, "radius_outside_coverage", "radiusKm", err.Error())
		default:
			log.Printf("SQLite: %v", err)
			fail(w, 503, "settings_unavailable")
		}
	}
}
func settingError(w http.ResponseWriter, code, field, message string) {
	respond(w, 400, map[string]any{"error": map[string]string{"code": code, "field": field, "message": message}})
}
