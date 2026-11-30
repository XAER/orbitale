package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestWidgets(t *testing.T) {
	srv, c := adminClient(t)
	anon := &client{t: t, base: c.base, http: http.DefaultClient}

	if _, body := anon.do("GET", "/api/v1/widgets", nil, ""); len(body["widgets"].([]any)) != 0 {
		t.Fatalf("empty list: %v", body)
	}
	if code, _ := anon.do("PUT", "/api/v1/widgets", map[string]any{"widgets": []any{}}, ""); code != 401 {
		t.Fatal("anonymous save allowed")
	}

	bad := []struct {
		w     map[string]any
		field string
	}{
		{map[string]any{"type": "rocket"}, "type"},
		{map[string]any{"type": "note", "config": map[string]any{"text": ""}}, "text"},
		{map[string]any{"type": "note", "size": "xl", "config": map[string]any{"text": "x"}}, "size"},
		{map[string]any{"type": "clock", "config": map[string]any{"timezone": "Mars/Base"}}, "timezone"},
		{map[string]any{"type": "search", "config": map[string]any{"engine": "custom", "url": "https://s.lan/?q="}}, "url"},
		{map[string]any{"type": "search", "config": map[string]any{"engine": "custom", "url": "javascript:%s"}}, "url"},
		{map[string]any{"type": "embed", "config": map[string]any{"url": "file:///etc/passwd"}}, "url"},
		{map[string]any{"type": "embed", "config": map[string]any{"url": "https://grafana.lan", "height": 5000}}, "height"},
		{map[string]any{"type": "weather", "config": map[string]any{"place": "Roma", "lat": 120.0, "lon": 12.0}}, "place"},
		{map[string]any{"type": "metric", "config": map[string]any{"metric": "gpu"}}, "metric"},
		{map[string]any{"type": "note", "config": map[string]any{"text": "x", "colour": "red"}}, "config"},
		{map[string]any{"type": "values", "config": map[string]any{"items": []any{}}}, "items"},
		{map[string]any{"type": "values", "config": map[string]any{"items": []any{map[string]any{"instance": "ha", "key": ""}}}}, "items"},
		{map[string]any{"type": "values", "config": map[string]any{"items": []any{map[string]any{"instance": "ha", "key": "k", "format": "hex"}}}}, "items"},
	}
	for _, b := range bad {
		if code, body := c.do("PUT", "/api/v1/widgets", map[string]any{"widgets": []any{b.w}}, ""); code != 400 || body["field"] != b.field {
			t.Errorf("%v: %d %v, want field %s", b.w, code, body, b.field)
		}
	}

	good := []any{
		map[string]any{"id": "w-weather", "type": "weather", "size": "m", "config": map[string]any{"place": " Roma ", "lat": 41.89, "lon": 12.48}},
		map[string]any{"type": "clock", "size": "s", "config": map[string]any{"timezone": "Europe/Rome", "greeting": true, "name": "Stefano"}},
		map[string]any{"type": "search", "config": map[string]any{"engine": "custom", "url": "https://search.lan/?q=%s"}},
		map[string]any{"type": "note", "size": "l", "config": map[string]any{"title": "Turni", "text": "Backup NAS domenica"}},
		map[string]any{"type": "metric", "config": map[string]any{"metric": "cpu", "host": "nas"}},
		map[string]any{"type": "embed", "config": map[string]any{"url": "https://grafana.lan/d/1"}},
		map[string]any{"type": "values", "config": map[string]any{"title": " Casa ", "items": []any{map[string]any{"instance": "ha", "key": "sensor.temp", "label": " Soggiorno ", "format": "relative"}}}},
	}
	code, body := c.do("PUT", "/api/v1/widgets", map[string]any{"widgets": good}, "")
	if code != 200 {
		t.Fatalf("save: %d %v", code, body)
	}
	_, body = anon.do("GET", "/api/v1/widgets", nil, "")
	list := body["widgets"].([]any)
	if v := list[6].(map[string]any)["config"].(map[string]any); v["title"] != "Casa" || v["items"].([]any)[0].(map[string]any)["label"] != "Soggiorno" {
		t.Errorf("values widget: %v", v)
	}
	if len(list) != 7 {
		t.Fatalf("widgets %v", list)
	}
	first := list[0].(map[string]any)
	if first["id"] != "w-weather" || first["config"].(map[string]any)["place"] != "Roma" {
		t.Errorf("weather widget %v", first)
	}
	if id := list[1].(map[string]any)["id"].(string); len(id) < 8 {
		t.Errorf("new widgets get an id: %q", id)
	}
	if e := list[5].(map[string]any)["config"].(map[string]any); e["height"] != 320.0 {
		t.Errorf("embed default height: %v", e)
	}
	if list[2].(map[string]any)["size"] != "m" {
		t.Errorf("default size: %v", list[2])
	}

	// Weather: a fake Open-Meteo, hit once thanks to the cache.
	var hits atomic.Int32
	meteo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/forecast":
			hits.Add(1)
			if r.URL.Query().Get("latitude") != "41.8900" || r.URL.Query().Get("timezone") != "auto" {
				t.Errorf("forecast query %v", r.URL.RawQuery)
			}
			hours := []string{}
			temps := []float64{}
			for h := 0; h < 48; h++ {
				hours = append(hours, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC).Add(time.Duration(h)*time.Hour).Format("2006-01-02T15:04"))
				temps = append(temps, float64(h%24))
			}
			json.NewEncoder(w).Encode(map[string]any{
				"timezone": "Europe/Rome",
				"current":  map[string]any{"time": "2026-11-30T11:15", "temperature_2m": 13.4, "apparent_temperature": 11.9, "relative_humidity_2m": 70, "wind_speed_10m": 9.5, "weather_code": 2, "is_day": 1},
				"daily": map[string]any{"weather_code": []int{61, 3}, "temperature_2m_max": []float64{15.2, 14}, "temperature_2m_min": []float64{7.1, 6},
					"precipitation_probability_max": []float64{60, 10}, "sunrise": []string{"2026-11-30T07:14"}, "sunset": []string{"2026-11-30T16:39"}},
				"hourly": map[string]any{"time": hours, "temperature_2m": temps, "weather_code": make([]int, 48), "precipitation_probability": make([]float64, 48)},
			})
		case "/search":
			json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"name": "Roma", "admin1": "Lazio", "country": "Italia", "latitude": 41.89, "longitude": 12.48, "timezone": "Europe/Rome"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer meteo.Close()
	srv.weather.forecastURL = meteo.URL + "/forecast"
	srv.weather.geocodeURL = meteo.URL + "/search"

	for i := 0; i < 2; i++ {
		code, rep := anon.do("GET", "/api/v1/widgets/w-weather/weather", nil, "")
		if code != 200 {
			t.Fatalf("weather %d %v", code, rep)
		}
		cur := rep["current"].(map[string]any)
		today := rep["today"].(map[string]any)
		hours := rep["hours"].([]any)
		if rep["place"] != "Roma" || cur["temp"] != 13.4 || cur["isDay"] != true || today["max"] != 15.2 || today["precipProb"] != 60.0 || len(hours) != 12 {
			t.Fatalf("report %v", rep)
		}
		if h := hours[0].(map[string]any); h["time"] != "2026-11-30T11:00" || h["temp"] != 11.0 {
			t.Fatalf("hours start at the current hour: %v", h)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("forecast fetched %d times, want 1 (cached)", hits.Load())
	}
	if code, _ := anon.do("GET", "/api/v1/widgets/nope/weather", nil, ""); code != 404 {
		t.Error("unknown widget")
	}

	if code, _ := anon.do("GET", "/api/v1/geocode?q=Roma", nil, ""); code != 401 {
		t.Error("geocode needs admin")
	}
	code, g := c.do("GET", "/api/v1/geocode?q=Roma&lang=it", nil, "")
	if p := g["places"].([]any); code != 200 || len(p) != 1 || p[0].(map[string]any)["region"] != "Lazio" {
		t.Fatalf("geocode %d %v", code, g)
	}
}
