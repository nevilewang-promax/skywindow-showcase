package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"skywindow/internal/app"
)

func TestWeatherReadOnly(t *testing.T) {
	s := app.New(time.Now(), "single")
	h := Handler(s, "8083", nil)
	before, _ := s.Read()
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8083/api/weather", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var r app.WeatherReport
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &r) != nil || r.Weather == nil || r.Source != "mock" || r.Reference != "DEMO" || *r.Weather.WindSpeed != 3.5 {
			t.Fatal(w.Body.String())
		}
	}
	after, _ := s.Read()
	if before.Revision != after.Revision || after.Saver != nil {
		t.Fatal("reading weather changed live aircraft")
	}
}
