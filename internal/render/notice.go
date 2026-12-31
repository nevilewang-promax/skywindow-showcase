package render

import (
	"image"
	"strings"
	"time"

	"skywindow/internal/domain"
)

func (p page) band(y int, title string) {
	p.round(55, y-46, 648, 92, 10, image.Black)
	p.ink(379, y, 52, 604, title, bold, image.White)
}

func feedNotice(feed string) string {
	switch feed {
	case "offline":
		return "FEED OFFLINE"
	case "rate_limited":
		return "RATE LIMITED"
	case "error":
		return "FEED ERROR"
	}
	return ""
}

// Keep the reason for the interruption visible even after the position expires.
func (p page) feedPanel(s domain.Current, loc *time.Location, top int) {
	x, y := 122, top+92
	p.round(x-55, y-55, 110, 110, 55, image.Black)
	hint := "Flight data unavailable"
	switch s.Feed {
	case "rate_limited":
		for _, dx := range []int{-21, 7} {
			p.round(x+dx, y-24, 14, 48, 3, image.White)
		}
		hint = "Too many requests"
	case "offline":
		for i := 0; i < 4; i++ {
			h := 13 + i*13
			p.rect(x-31+i*17, y+26-h, 10, h, image.White)
		}
		p.icon(x, y, 49, 45, -8, -42, 8, -42, 8, 42, -8, 42)
		for i := -29; i <= 29; i++ {
			p.rect(x+i-4, y-i, 9, 1, image.White)
		}
		hint = "Cannot reach flight service"
	default:
		p.ink(x, y, 78, 65, "!", bold, image.White)
	}
	line := "Automatic retry"
	if s.Aircraft != nil {
		line = s.Aircraft.PositionAt.In(loc).Format("02 Jan   15:04:05")
		switch s.Status {
		case "stale":
			hint = "Last position expired"
		case "last_seen":
			hint = "Last seen"
		default:
			hint = "Last position received"
		}
	}
	p.text(445, top+43, 51, 486, feedNotice(s.Feed), bold)
	p.text(445, top+102, 34, 486, hint, serif)
	p.text(445, top+151, 26, 486, strings.ToUpper(line), mono)
}

// The engine owns the 60-second hold. PositionAt is the observation
// timestamp, not the time at which the aircraft left the search area.
func positionNotice(s domain.Current) string {
	switch s.Status {
	case "last_seen":
		return "LAST SEEN"
	case "stale":
		if s.Mode == "track" {
			return "TRACK LOST"
		}
		return "POSITION EXPIRED"
	}
	return feedNotice(s.Feed)
}

func (p page) notice(s domain.Current) {
	p.text(244, 94, 58, 370, "SKY WINDOW", italic)
	p.ticket(strings.ToUpper(s.Mode))
	title, hint, action := "SEARCHING", "Checking nearby aircraft", "AUTO REFRESH"
	if s.Track != nil {
		hint = "Looking up flight"
	}
	switch s.Status {
	case "choose":
		title, hint, action = "SELECT FLIGHT", "Multiple flights found", "CHOOSE ON YOUR PHONE"
	case "waiting":
		title, hint = "WAITING", "No position received yet"
	case "not_found":
		title, hint, action = "NOT FOUND", "Check flight number or callsign", "EDIT ON YOUR PHONE"
	case "unavailable":
		title = "NO DATA"
		hint, action = "No position available", "RETRYING AUTOMATICALLY"
	}
	if v := s.Track; v != nil {
		p.text(379, 310, 138, 626, v.FlightNo, bold)
		if v.Origin != nil {
			p.center(427, 34, "FROM  "+*v.Origin)
		}
	} else {
		p.plane(308)
		p.center(425, 34, "NEARBY AIRCRAFT")
	}
	p.dots(496)
	p.band(610, title)
	p.center(724, 35, hint)
	p.dots(809)
	p.center(891, 30, action)
}
