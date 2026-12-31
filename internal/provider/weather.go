package provider

import (
	"fmt"
	"net/http"
	"time"

	"skywindow/internal/domain"
)

const WeatherTTL = time.Hour

// Only public airport coordinates are sent. Do not construct these from Home.
func weatherURL(hnd bool) string {
	point := "latitude=60.3179&longitude=24.9496"
	if hnd {
		point = "latitude=35.5494&longitude=139.7798"
	}
	return forecastURL(point)
}
func forecastURL(point string) string {
	return "https://api.open-meteo.com/v1/forecast?" + point +
		"&current=temperature_2m,weather_code,wind_speed_10m,wind_direction_10m&wind_speed_unit=ms&timeformat=unixtime&timezone=GMT"
}

type weatherResponse struct {
	Units struct {
		Temp string `json:"temperature_2m"`
		Wind string `json:"wind_speed_10m"`
	} `json:"current_units"`
	Current struct {
		Time      int64    `json:"time"`
		Temp      *float64 `json:"temperature_2m"`
		Code      *int     `json:"weather_code"`
		Speed     *float64 `json:"wind_speed_10m"`
		Direction *float64 `json:"wind_direction_10m"`
	} `json:"current"`
}

var conditions = map[int]string{
	0: "Clear", 1: "Mainly clear", 2: "Partly cloudy", 3: "Overcast",
	45: "Fog", 48: "Rime fog",
	51: "Light drizzle", 53: "Drizzle", 55: "Heavy drizzle", 56: "Freezing drizzle", 57: "Freezing drizzle",
	61: "Light rain", 63: "Rain", 65: "Heavy rain", 66: "Freezing rain", 67: "Freezing rain",
	71: "Light snow", 73: "Snow", 75: "Heavy snow", 77: "Snow grains",
	80: "Rain showers", 81: "Rain showers", 82: "Heavy showers",
	85: "Snow showers", 86: "Snow showers",
	95: "Thunderstorm", 96: "Storm with hail", 99: "Storm with hail",
}

func (r weatherResponse) normalize(now time.Time) (*domain.Weather, string) {
	v := r.Current
	if v.Time <= 0 || v.Temp == nil || v.Code == nil || conditions[*v.Code] == "" || r.Units.Temp != "°C" || *v.Temp < -100 || *v.Temp > 70 {
		return nil, "error"
	}
	at := time.Unix(v.Time, 0).UTC()
	if at.After(now.Add(5 * time.Minute)) {
		return nil, "error"
	}
	if now.Sub(at) > WeatherTTL {
		return nil, "stale"
	}
	w := &domain.Weather{Temp: *v.Temp, Code: *v.Code, Condition: conditions[*v.Code], ObservedAt: at}
	if v.Speed != nil && *v.Speed >= 0 && r.Units.Wind == "m/s" {
		w.WindSpeed = v.Speed
	}
	if v.Direction != nil && *v.Direction >= 0 && *v.Direction <= 360 {
		w.WindDirection = v.Direction
		if *v.Direction == 360 {
			w.WindDirection = domain.Ptr(0.)
		}
	}
	return w, "ok"
}

// Weather returns the cache entry, independent source status and retry delay.
func Weather(client *http.Client, hnd bool) (*domain.Weather, string, time.Duration) {
	return fetchWeather(client, weatherURL(hnd))
}
func StoryWeather(client *http.Client, code string) (*domain.Weather, string, time.Duration) {
	lat, lon, ok := domain.StoryAirportPoint(code)
	if !ok {
		return nil, "unknown", 0
	}
	return fetchWeather(client, forecastURL(fmt.Sprintf("latitude=%.2f&longitude=%.2f", lat, lon)))
}
func fetchWeather(client *http.Client, url string) (*domain.Weather, string, time.Duration) {
	var r weatherResponse
	code, wait := request(client, url, &r)
	retry := max(wait, 5*time.Minute)
	switch code {
	case http.StatusOK:
		w, status := r.normalize(time.Now().UTC())
		if w != nil {
			return w, status, 15 * time.Minute
		}
		return nil, status, retry
	case localHold:
		return nil, "rate_limited", max(wait, time.Minute)
	case http.StatusTooManyRequests:
		return nil, "rate_limited", retry
	case 0:
		return nil, "offline", retry
	default:
		return nil, "error", retry
	}
}
