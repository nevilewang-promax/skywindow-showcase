package domain

import (
	"sort"
	"strings"
	"time"
)

func unlisted(p *string) string {
	if p == nil {
		return ""
	}
	code := strings.ToUpper(strings.TrimSpace(*p))
	if len(code) != 3 || code == "ZZZ" || code == "XXX" || code == "UNK" {
		return ""
	}
	for _, c := range code {
		if c < 'A' || c > 'Z' {
			return ""
		}
	}
	if _, known := storyAirports[code]; known {
		return ""
	}
	return code
}

// Count destination transitions on the day's current airframe/callsign.
// An enrichment correcting the same flight replaces the previous count.
func (d *Daily) updateUnlisted(before, after *string) {
	old, next := unlisted(before), unlisted(after)
	if old == next {
		return
	}
	s := d.stats()
	if s.Unlisted == nil {
		s.Unlisted = map[string]int{}
	}
	if old != "" {
		if s.Unlisted[old] > 1 {
			s.Unlisted[old]--
		} else {
			delete(s.Unlisted, old)
		}
	}
	if next != "" {
		s.Unlisted[next]++
	}
}

type MissingAirport struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
	Last  string `json:"lastDate"`
}

func (d Daily) MissingAirports(now time.Time) []MissingAirport {
	start, end := now.AddDate(0, 0, -29).Format(time.DateOnly), now.Format(time.DateOnly)
	totals := map[string]MissingAirport{}
	for day, s := range d.History {
		if day < start || day > end {
			continue
		}
		for code, n := range s.Unlisted {
			if n <= 0 || unlisted(&code) == "" {
				continue
			}
			r := totals[code]
			r.Code = code
			r.Count += n
			r.Last = max(r.Last, day)
			totals[code] = r
		}
	}
	rows := make([]MissingAirport, 0, len(totals))
	for _, r := range totals {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if a.Last != b.Last {
			return a.Last > b.Last
		}
		return a.Code < b.Code
	})
	return rows
}
