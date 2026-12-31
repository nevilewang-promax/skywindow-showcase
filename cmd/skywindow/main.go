package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"skywindow/internal/app"
	"skywindow/internal/budget"
	"skywindow/internal/domain"
	"skywindow/internal/httpapi"
	"skywindow/internal/store"
)

func main() {
	budgetFile := flag.String("budget-db", budget.DefaultFile, "shared SQLite API budget file")
	hnd := flag.Bool("hnd", false, "live Tokyo Haneda preview, isolated statistics")
	live := flag.Bool("live", false, "real Auto via adsb.fi and ADSBDB")
	port := flag.Int("port", 8080, "HTTP port")
	lanIP := flag.String("lan-ip", "", "listen on a specific private IPv4 interface instead of loopback")
	path := flag.String("db", "data/skywindow.sqlite", "local SQLite file")
	radius := flag.Float64("radius-km", domain.DefaultRadiusKm, "save Auto horizontal search radius in km")
	age := flag.Int("max-age-sec", 30, "save maximum position age in seconds")
	bearing := flag.Float64("bearing", 283, "save viewing direction in degrees clockwise from north")
	scenario := flag.String("scenario", "flyby", "flyby, cycle, single, unknown, idle, offline")
	flag.Parse()
	// A demo must never share stored observations or quotas with a live instance.
	if !*live && !*hnd {
		explicit := map[string]bool{}
		flag.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
		if !explicit["db"] {
			*path = ":memory:"
		}
		if !explicit["budget-db"] {
			*budgetFile = ":memory:"
		}
	}
	if *hnd {
		*live = true
		*path = ":memory:"
	}
	switch *scenario {
	case "flyby", "cycle", "single", "unknown", "idle", "offline":
	default:
		log.Fatal("unknown scenario")
	}
	p := strconv.Itoa(*port)
	addr, lan, err := listenAddress(*lanIP, p)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	budgets, err := budget.Open(*budgetFile)
	if err != nil {
		log.Fatal(err)
	}
	defer budgets.Close()
	source := "mock"
	open := app.Persistent
	if *live {
		source = "real"
		dataDir := ""
		if !*hnd && *path != "" && *path != ":memory:" {
			dataDir = filepath.Dir(*path)
		}
		open = func(now time.Time, _ string, db *store.DB, override func(*store.Preferences)) (*app.Service, error) {
			return app.Live(now, db, override, *hnd, budgets, dataDir)
		}
	}
	db, err := store.Open(*path, source)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	s, err := open(time.Now(), *scenario, db, func(pref *store.Preferences) {
		flag.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "radius-km":
				pref.Radius = *radius
			case "max-age-sec":
				pref.Age = *age
			case "bearing":
				pref.Bearing = *bearing
			}
		})
	})
	if err != nil {
		log.Fatal(err)
	}
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			s.Tick(time.Now())
		}
	}()
	srv := http.Server{Addr: addr, Handler: httpapi.BoundHandler(s, p, budgets, lan), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	log.Printf("SkyWindow %s http://%s SQLite %s", source, srv.Addr, *path)
	if err = srv.Serve(listener); err != nil {
		log.Print(err)
	}
}
