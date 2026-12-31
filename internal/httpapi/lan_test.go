package httpapi

import (
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"skywindow/internal/app"
)

func TestLANAccess(t *testing.T) {
	h := BoundHandler(app.New(time.Now(), "cycle"), "8084", nil, netip.MustParsePrefix("192.0.2.10/24"))
	const host = "192.0.2.10:8084"
	for _, tc := range []struct {
		peer, host, origin string
		want               int
	}{
		{"192.0.2.20:1234", host, "http://" + host, 200},
		{"198.51.100.20:1234", host, "", 403},
		{"192.0.2.20:1234", "localhost:8084", "", 403},
		{"192.0.2.20:1234", host, "http://other.invalid", 403},
	} {
		r := httptest.NewRequest("GET", "http://"+tc.host+"/api/settings", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v got %d", tc, w.Code)
		}
	}
}
