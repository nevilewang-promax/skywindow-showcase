package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"mime"
	"net/http"

	"skywindow/internal/budget"
)

func budgetHandler(db *budget.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if db == nil {
			fail(w, 503, "budget_unavailable")
			return
		}
		var report budget.Report
		var err error
		if r.Method == http.MethodPatch {
			kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if kind != "application/json" {
				fail(w, 415, "unsupported_media_type")
				return
			}
			obj, ok := settingsObject(http.MaxBytesReader(w, r.Body, 4096))
			if !ok || len(obj) != 1 {
				fail(w, 400, "invalid_request")
				return
			}
			fields, ok := settingsObject(bytes.NewReader(obj["limits"]))
			if !ok {
				fail(w, 400, "invalid_request")
				return
			}
			limits := map[string]int{}
			for id, raw := range fields {
				var n int
				if bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &n) != nil {
					settingError(w, "invalid_budget", id, budget.Invalid(id).Error())
					return
				}
				limits[id] = n
			}
			report, err = db.Set(limits)
		} else {
			report, err = db.Report()
		}
		var invalid budget.Invalid
		switch {
		case err == nil:
			respond(w, 200, report)
		case errors.As(err, &invalid):
			settingError(w, "invalid_budget", string(invalid), err.Error())
		default:
			log.Printf("API budget: %v", err)
			fail(w, 503, "budget_unavailable")
		}
	}
}
