package httpapi

import (
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skywindow/internal/app"
)

func TestDisplayETagAndNotModified(t *testing.T) {
	start := time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
	s := app.New(start, "idle")
	h := Handler(s, "8080", nil)

	getDisplay := func(ifNoneMatch string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/display.png", nil)
		if ifNoneMatch != "" {
			r.Header.Set("If-None-Match", ifNoneMatch)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// First request returns 200 OK with valid PNG and quoted revision-based ETag.
	w := getDisplay("")
	if w.Code != http.StatusOK {
		t.Fatalf("first fetch: got %d", w.Code)
	}
	etag1 := w.Header().Get("ETag")
	if !strings.HasPrefix(etag1, `"r`) || !strings.HasSuffix(etag1, `"`) {
		t.Fatalf("unexpected ETag format: %q", etag1)
	}
	if _, err := png.DecodeConfig(w.Body); err != nil {
		t.Fatalf("invalid png body: %v", err)
	}

	// Same state returns 304 Not Modified with empty body.
	for _, header := range []string{
		etag1,
		"W/" + etag1,
		`"r0-000000000000", ` + etag1,
		"*",
	} {
		w = getDisplay(header)
		if w.Code != http.StatusNotModified {
			t.Fatalf("If-None-Match %q: got %d, want 304", header, w.Code)
		}
		if w.Body.Len() != 0 {
			t.Fatalf("If-None-Match %q: expected empty body, got %d bytes", header, w.Body.Len())
		}
		if w.Header().Get("ETag") != etag1 {
			t.Fatalf("If-None-Match %q: ETag = %q, want %q", header, w.Header().Get("ETag"), etag1)
		}
	}

	// Unchanged visual frame across ticks within the same minute keeps the same ETag
	// even though Current.Revision increments.
	beforeCur, _ := s.Read()
	s.Tick(start.Add(25 * time.Second))
	afterCur, _ := s.Read()
	if afterCur.Revision <= beforeCur.Revision {
		t.Fatalf("expected revision to advance: before=%d after=%d", beforeCur.Revision, afterCur.Revision)
	}
	w = getDisplay(etag1)
	if w.Code != http.StatusNotModified {
		t.Fatalf("unchanged screensaver minute should still be 304, got %d (new ETag=%q)", w.Code, w.Header().Get("ETag"))
	}

	// Mismatched If-None-Match returns 200 OK with full image.
	w = getDisplay(`"r0-deadbeefcafe"`)
	if w.Code != http.StatusOK || w.Body.Len() == 0 {
		t.Fatalf("mismatched ETag: got code=%d len=%d", w.Code, w.Body.Len())
	}

	// Once the clock advances to the next minute, PNG changes -> 200 OK with new ETag.
	s.Tick(start.Add(60 * time.Second))
	w = getDisplay(etag1)
	if w.Code != http.StatusOK {
		t.Fatalf("next minute should return 200, got %d", w.Code)
	}
	etag2 := w.Header().Get("ETag")
	if etag2 == "" || etag2 == etag1 {
		t.Fatalf("expected new ETag after visual change, got %q (prev %q)", etag2, etag1)
	}
	if _, err := png.DecodeConfig(w.Body); err != nil {
		t.Fatalf("invalid png body after change: %v", err)
	}

	// Subsequent poll with new ETag gets 304 again.
	w = getDisplay(etag2)
	if w.Code != http.StatusNotModified {
		t.Fatalf("poll with updated ETag: got %d, want 304", w.Code)
	}
}

func TestDisplayETagChangesOnFlightSwitch(t *testing.T) {
	start := time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
	s := app.New(start, "cycle")
	h := Handler(s, "8080", nil)

	fetch := func(inm string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/display.png", nil)
		if inm != "" {
			r.Header.Set("If-None-Match", inm)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Header().Get("ETag")
	}

	code, etag1 := fetch("")
	if code != http.StatusOK || etag1 == "" {
		t.Fatalf("initial fetch: code=%d etag=%q", code, etag1)
	}

	// At +30s in cycle scenario, aircraft switches from mock-a to mock-b.
	s.Tick(start.Add(30 * time.Second))
	code, etag2 := fetch(etag1)
	if code != http.StatusOK || etag2 == "" || etag2 == etag1 {
		t.Fatalf("aircraft switch should invalidate ETag: code=%d etag1=%q etag2=%q", code, etag1, etag2)
	}

	// At +45s -> last_seen (mock-b), then +50s -> still identical last_seen frame.
	s.Tick(start.Add(45 * time.Second))
	code, etag3 := fetch(etag2)
	if code != http.StatusOK || etag3 == "" || etag3 == etag2 {
		t.Fatalf("last_seen transition should invalidate ETag: code=%d etag3=%q", code, etag3)
	}
	s.Tick(start.Add(50 * time.Second))
	code, etag4 := fetch(etag3)
	if code != http.StatusNotModified || etag4 != etag3 {
		t.Fatalf("unchanged last_seen frame should return 304: code=%d etag4=%q want=%q", code, etag4, etag3)
	}
}
