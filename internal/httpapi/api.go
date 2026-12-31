package httpapi

import (
	"bytes"
	"encoding/json"
	"mime"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"skywindow/internal/app"
	"skywindow/internal/budget"
	"skywindow/internal/domain"
	"skywindow/web"
)

var flight = regexp.MustCompile("^[A-Z0-9]{2,3}[0-9]{1,4}[A-Z]?$")
var airport = regexp.MustCompile("^[A-Z]{3}$")

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code string) {
	respond(w, status, map[string]any{"error": map[string]string{"code": code, "message": http.StatusText(status)}})
}
func parse(raw map[string]json.RawMessage) (domain.Search, bool) {
	var q domain.Search
	for k, v := range raw {
		var str string
		if json.Unmarshal(v, &str) != nil || str == "" {
			return q, false
		}
		switch k {
		case "flightId":
			if len(raw) != 1 {
				return q, false
			}
			q.FlightID = &str
		case "flightNo":
			q.FlightNo = strings.ToUpper(strings.Join(strings.Fields(str), ""))
		case "origin":
			str = strings.ToUpper(str)
			if !airport.MatchString(str) {
				return q, false
			}
			q.Origin = &str
		default:
			return q, false
		}
	}
	return q, q.FlightID != nil || flight.MatchString(q.FlightNo)
}
func Handler(s *app.Service, port string, budgets *budget.DB) http.Handler {
	return BoundHandler(s, port, budgets, netip.Prefix{})
}

// BoundHandler accepts either loopback requests or peers on the selected LAN.
func BoundHandler(s *app.Service, port string, budgets *budget.DB, lan netip.Prefix) http.Handler {
	mux := http.NewServeMux()
	device := &deviceLink{}
	mux.HandleFunc("GET /api/device", func(w http.ResponseWriter, r *http.Request) {
		status := device.snapshot(time.Now())
		status.Render = s.RenderStats()
		respond(w, 200, status)
	})
	mux.HandleFunc("POST /api/device", device.command)
	mux.HandleFunc("GET /api/budget", budgetHandler(budgets))
	mux.HandleFunc("PATCH /api/budget", budgetHandler(budgets))
	mux.Handle("GET /", http.FileServerFS(web.Files))
	mux.HandleFunc("GET /api/current", func(w http.ResponseWriter, r *http.Request) { c, _ := s.Read(); respond(w, 200, c) })
	mux.HandleFunc("GET /api/report", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("period")
		if p == "" {
			p = "daily"
		}
		if p != "daily" && p != "weekly" && p != "monthly" {
			fail(w, 400, "invalid_request")
			return
		}
		respond(w, 200, s.Report(p, time.Now()))
	})
	mux.HandleFunc("GET /api/unlisted", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, s.MissingAirports(time.Now())) })
	mux.HandleFunc("GET /api/suspect-routes", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, s.SuspectRoutes()) })
	mux.HandleFunc("GET /api/today", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, s.Today(time.Now())) })
	mux.HandleFunc("GET /api/weather", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, s.Weather(time.Now())) })
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, s.Settings()) })
	mux.HandleFunc("PATCH /api/settings", patchSettings(s))
	mux.HandleFunc("GET /display.png", func(w http.ResponseWriter, r *http.Request) {
		b, etag := s.Display()
		if len(b) == 0 {
			fail(w, 503, "unavailable")
			return
		}
		forced := false
		if r.Method == http.MethodGet {
			if cmd := device.report(r.Header.Get("X-SkyWindow-Device"), time.Now()); cmd != "" {
				w.Header().Set("X-SkyWindow-Command", cmd)
				forced = true
			}
		}
		if etag != "" {
			w.Header().Set("ETag", etag)
			if !forced && etagMatches(r.Header.Get("If-None-Match"), etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(b)
	})
	write := func(w http.ResponseWriter, r *http.Request) {
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if kind != "application/json" {
			fail(w, 415, "unsupported_media_type")
			return
		}
		var raw map[string]json.RawMessage
		buf := new(bytes.Buffer)
		_, err := buf.ReadFrom(http.MaxBytesReader(w, r.Body, 4096))
		if err != nil || json.Unmarshal(buf.Bytes(), &raw) != nil || raw == nil {
			fail(w, 400, "invalid_request")
			return
		}
		if r.URL.Path == "/api/auto" {
			if len(raw) != 0 {
				fail(w, 400, "invalid_request")
				return
			}
			respond(w, 200, s.Auto(time.Now()))
			return
		}
		q, ok := parse(raw)
		if !ok {
			fail(w, 400, "invalid_request")
			return
		}
		c, ok := s.Track(time.Now(), q)
		if !ok {
			fail(w, 409, "candidate_expired")
			return
		}
		respond(w, 202, c)
	}
	mux.HandleFunc("POST /api/auto", write)
	mux.HandleFunc("POST /api/track", write)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		origin := r.Header.Get("Origin")
		allowed := r.Host == "127.0.0.1:"+port || r.Host == "localhost:"+port
		if lan.IsValid() {
			peer, err := netip.ParseAddrPort(r.RemoteAddr)
			allowed = err == nil && lan.Contains(peer.Addr()) && r.Host == lan.Addr().String()+":"+port
		}
		if !allowed || (origin != "" && origin != "http://"+r.Host) {
			fail(w, 403, "forbidden")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func etagMatches(header, etag string) bool {
	if header == "" || etag == "" {
		return false
	}
	target := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(header, ",") {
		tag := strings.TrimSpace(part)
		if tag == "*" || strings.TrimPrefix(tag, "W/") == target {
			return true
		}
	}
	return false
}
