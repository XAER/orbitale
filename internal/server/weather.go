package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Weather comes from Open-Meteo, which needs no API key. Only the server
// talks to it, so browsers on the LAN never reach out, and answers are
// cached so a wall of kiosks makes one request every few minutes.
const (
	openMeteoForecast  = "https://api.open-meteo.com/v1/forecast"
	openMeteoGeocoding = "https://geocoding-api.open-meteo.com/v1/search"
	weatherTTL         = 10 * time.Minute
)

type weatherService struct {
	forecastURL string
	geocodeURL  string
	client      *http.Client

	mu    sync.Mutex
	cache map[string]weatherEntry
}

type weatherEntry struct {
	data    *WeatherReport
	fetched time.Time
}

func newWeatherService() *weatherService {
	return &weatherService{
		forecastURL: openMeteoForecast,
		geocodeURL:  openMeteoGeocoding,
		client:      &http.Client{Timeout: 10 * time.Second},
		cache:       map[string]weatherEntry{},
	}
}

// WeatherReport is what the widget draws: now, today and the next hours.
type WeatherReport struct {
	Place   string `json:"place"`
	Units   string `json:"units"`
	Current struct {
		Temp      float64 `json:"temp"`
		Apparent  float64 `json:"apparent"`
		Humidity  float64 `json:"humidity"`
		Wind      float64 `json:"wind"`
		Code      int     `json:"code"`
		IsDay     bool    `json:"isDay"`
		Timestamp string  `json:"time"`
	} `json:"current"`
	Today struct {
		Max     float64 `json:"max"`
		Min     float64 `json:"min"`
		Precip  float64 `json:"precipProb"`
		Code    int     `json:"code"`
		Sunrise string  `json:"sunrise"`
		Sunset  string  `json:"sunset"`
	} `json:"today"`
	Hours    []WeatherHour `json:"hours"`
	Timezone string        `json:"timezone"`
	Updated  int64         `json:"updated"`
}

// WeatherHour is one hour of the forecast, in the place's local time.
type WeatherHour struct {
	Time   string  `json:"time"`
	Temp   float64 `json:"temp"`
	Code   int     `json:"code"`
	Precip float64 `json:"precipProb"`
}

type openMeteoAnswer struct {
	Timezone string `json:"timezone"`
	Current  struct {
		Time     string  `json:"time"`
		Temp     float64 `json:"temperature_2m"`
		Apparent float64 `json:"apparent_temperature"`
		Humidity float64 `json:"relative_humidity_2m"`
		Wind     float64 `json:"wind_speed_10m"`
		Code     int     `json:"weather_code"`
		IsDay    int     `json:"is_day"`
	} `json:"current"`
	Daily struct {
		Code    []int     `json:"weather_code"`
		Max     []float64 `json:"temperature_2m_max"`
		Min     []float64 `json:"temperature_2m_min"`
		Precip  []float64 `json:"precipitation_probability_max"`
		Sunrise []string  `json:"sunrise"`
		Sunset  []string  `json:"sunset"`
	} `json:"daily"`
	Hourly struct {
		Time   []string  `json:"time"`
		Temp   []float64 `json:"temperature_2m"`
		Code   []int     `json:"weather_code"`
		Precip []float64 `json:"precipitation_probability"`
	} `json:"hourly"`
}

func (ws *weatherService) getJSON(ctx context.Context, base string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Orbitale (self-hosted dashboard)")
	resp, err := ws.client.Do(req)
	if err != nil {
		return errors.New("cannot reach Open-Meteo: check that the server has internet access")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Open-Meteo answered %d", resp.StatusCode)
	}
	return json.Unmarshal(body, out)
}

// forecast returns a cached or fresh report for a place.
func (ws *weatherService) forecast(ctx context.Context, c weatherConfig, now time.Time) (*WeatherReport, error) {
	units := c.Units
	if units == "" {
		units = "metric"
	}
	key := fmt.Sprintf("%.3f,%.3f,%s", c.Lat, c.Lon, units)
	ws.mu.Lock()
	if e, ok := ws.cache[key]; ok && now.Sub(e.fetched) < weatherTTL {
		ws.mu.Unlock()
		r := *e.data
		r.Place = c.Place
		return &r, nil
	}
	ws.mu.Unlock()

	q := url.Values{
		"latitude":      {strconv.FormatFloat(c.Lat, 'f', 4, 64)},
		"longitude":     {strconv.FormatFloat(c.Lon, 'f', 4, 64)},
		"current":       {"temperature_2m,apparent_temperature,relative_humidity_2m,wind_speed_10m,weather_code,is_day"},
		"daily":         {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,sunrise,sunset"},
		"hourly":        {"temperature_2m,weather_code,precipitation_probability"},
		"forecast_days": {"2"},
		"timezone":      {"auto"},
	}
	if units == "imperial" {
		q.Set("temperature_unit", "fahrenheit")
		q.Set("wind_speed_unit", "mph")
	} else {
		q.Set("wind_speed_unit", "kmh")
	}
	var a openMeteoAnswer
	if err := ws.getJSON(ctx, ws.forecastURL, q, &a); err != nil {
		// A stale report beats an empty widget while the internet is down.
		ws.mu.Lock()
		e, ok := ws.cache[key]
		ws.mu.Unlock()
		if ok {
			r := *e.data
			r.Place = c.Place
			return &r, nil
		}
		return nil, err
	}

	r := &WeatherReport{Place: c.Place, Units: units, Timezone: a.Timezone, Updated: now.Unix()}
	r.Current.Temp, r.Current.Apparent, r.Current.Humidity = a.Current.Temp, a.Current.Apparent, a.Current.Humidity
	r.Current.Wind, r.Current.Code, r.Current.IsDay, r.Current.Timestamp = a.Current.Wind, a.Current.Code, a.Current.IsDay == 1, a.Current.Time
	if len(a.Daily.Max) > 0 {
		r.Today.Max, r.Today.Min = a.Daily.Max[0], at(a.Daily.Min, 0)
		r.Today.Code = atInt(a.Daily.Code, 0)
		r.Today.Precip = at(a.Daily.Precip, 0)
		r.Today.Sunrise, r.Today.Sunset = atStr(a.Daily.Sunrise, 0), atStr(a.Daily.Sunset, 0)
	}
	// The next 12 hours from the current one, in local time ("2026-11-30T11:00").
	hour := a.Current.Time
	if len(hour) >= 13 {
		hour = hour[:13]
	}
	for i, t := range a.Hourly.Time {
		if len(r.Hours) == 12 {
			break
		}
		if strings.Compare(t[:min(13, len(t))], hour) < 0 {
			continue
		}
		r.Hours = append(r.Hours, WeatherHour{Time: t, Temp: at(a.Hourly.Temp, i), Code: atInt(a.Hourly.Code, i), Precip: at(a.Hourly.Precip, i)})
	}

	ws.mu.Lock()
	ws.cache[key] = weatherEntry{data: r, fetched: now}
	// Places removed from widgets fall out after a day.
	for k, e := range ws.cache {
		if now.Sub(e.fetched) > 24*time.Hour {
			delete(ws.cache, k)
		}
	}
	ws.mu.Unlock()
	out := *r
	return &out, nil
}

func at(v []float64, i int) float64 {
	if i < len(v) {
		return v[i]
	}
	return 0
}

func atInt(v []int, i int) int {
	if i < len(v) {
		return v[i]
	}
	return 0
}

func atStr(v []string, i int) string {
	if i < len(v) {
		return v[i]
	}
	return ""
}

// Place is a geocoding match offered when setting up the weather widget.
type Place struct {
	Name     string  `json:"name"`
	Region   string  `json:"region,omitempty"`
	Country  string  `json:"country,omitempty"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Timezone string  `json:"timezone,omitempty"`
}

func (ws *weatherService) geocode(ctx context.Context, name, lang string) ([]Place, error) {
	var a struct {
		Results []struct {
			Name     string  `json:"name"`
			Admin1   string  `json:"admin1"`
			Country  string  `json:"country"`
			Lat      float64 `json:"latitude"`
			Lon      float64 `json:"longitude"`
			Timezone string  `json:"timezone"`
		} `json:"results"`
	}
	if lang == "" {
		lang = "en"
	}
	if err := ws.getJSON(ctx, ws.geocodeURL, url.Values{"name": {name}, "count": {"6"}, "language": {lang}, "format": {"json"}}, &a); err != nil {
		return nil, err
	}
	out := []Place{}
	for _, r := range a.Results {
		out = append(out, Place{Name: r.Name, Region: r.Admin1, Country: r.Country, Lat: r.Lat, Lon: r.Lon, Timezone: r.Timezone})
	}
	return out, nil
}

// handleWeather serves the forecast of a configured weather widget. Only
// places saved by the admin can be asked for, so this is not an open proxy.
func (s *Server) handleWeather(w http.ResponseWriter, r *http.Request) {
	list, err := s.widgets(r)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not read widgets")
		return
	}
	id := r.PathValue("id")
	for _, wd := range list {
		if wd.ID != id || wd.Type != "weather" {
			continue
		}
		var c weatherConfig
		if err := json.Unmarshal(wd.Config, &c); err != nil {
			httpError(w, http.StatusInternalServerError, "bad widget config")
			return
		}
		rep, err := s.weather.forecast(r.Context(), c, s.now())
		if err != nil {
			s.log.Warn("weather", "err", err)
			httpError(w, http.StatusBadGateway, err.Error())
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=300")
		writeJSON(w, rep)
		return
	}
	httpError(w, http.StatusNotFound, "no weather widget with this id")
}

// handleGeocode finds places by name for the widget editor (admin only).
func (s *Server) handleGeocode(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) < 2 || len([]rune(q)) > 80 {
		httpError(w, http.StatusBadRequest, "type at least 2 characters")
		return
	}
	lang := r.URL.Query().Get("lang")
	if len(lang) != 2 {
		lang = "en"
	}
	places, err := s.weather.geocode(r.Context(), q, strings.ToLower(lang))
	if err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"places": places})
}
