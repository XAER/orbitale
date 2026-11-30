package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func fake() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		enc := json.NewEncoder(w)
		switch r.URL.Path {
		case "/api/config":
			enc.Encode(map[string]any{"location_name": "Casa", "version": "2026.11.2"})
		case "/api/states":
			enc.Encode([]map[string]any{
				{"entity_id": "sensor.living_temperature", "state": "21.4", "last_changed": "2026-11-30T10:00:00+00:00",
					"attributes": map[string]any{"friendly_name": "Living temperature", "unit_of_measurement": "°C", "device_class": "temperature"}},
				{"entity_id": "sensor.kitchen_temperature", "state": "unavailable", "attributes": map[string]any{"unit_of_measurement": "°C"}},
				{"entity_id": "binary_sensor.front_door", "state": "off", "attributes": map[string]any{"friendly_name": "Front door", "device_class": "door"}},
				{"entity_id": "climate.studio", "state": "heat", "attributes": map[string]any{"friendly_name": "Studio", "current_temperature": 19.5}},
				{"entity_id": "lock.gate", "state": "unlocked", "attributes": map[string]any{}},
				{"entity_id": "sun.sun", "state": "above_horizon", "attributes": map[string]any{"friendly_name": "Sun"}},
				{"entity_id": "event.feeder", "state": "2026-11-30T19:04:59.749+00:00", "attributes": map[string]any{"friendly_name": "Feeder", "event_type": "feed", "Feed number": 4.0, "event_types": []any{"feed"}, "extra": map[string]any{"a": 1}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestHomeAssistant(t *testing.T) {
	srv := fake()
	defer srv.Close()
	inst, err := New("ha", integrations.Settings{"url": srv.URL, "token": "tok", "entities": "binary_sensor.front_door\nsensor.*_temperature, climate.studio\nlock.gate\nsun.sun\nsensor.gone"})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Counts["entities"] != 6 || tr.Summary != "Home Assistant 2026.11.2 on Casa (not found: sensor.gone)" {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	v := res.Values
	if len(v) != 6 || v[0].Key != "binary_sensor.front_door" || v[1].Key != "sensor.kitchen_temperature" || v[2].Key != "sensor.living_temperature" {
		t.Fatalf("order: %+v", v)
	}
	if v[0].State != "off" || v[0].Label != "Front door" || v[0].DeviceClass != "door" || v[0].Number != nil {
		t.Errorf("door: %+v", v[0])
	}
	if v[1].State != "unavailable" || v[1].Label != "sensor.kitchen_temperature" || v[1].Number != nil {
		t.Errorf("unavailable: %+v", v[1])
	}
	if v[2].Number == nil || *v[2].Number != 21.4 || v[2].Unit != "°C" || v[2].Changed == 0 {
		t.Errorf("temperature: %+v", v[2])
	}
	if v[3].Number == nil || *v[3].Number != 19.5 || v[3].State != "on" {
		t.Errorf("climate: %+v", v[3])
	}
	if v[4].State != "on" || v[5].Value != "above_horizon" || v[5].State != "" {
		t.Errorf("lock and sun: %+v %+v", v[4], v[5])
	}
	if len(res.Warnings) != 1 {
		t.Errorf("warnings: %v", res.Warnings)
	}

	bad, _ := New("ha", integrations.Settings{"url": srv.URL, "token": "nope", "entities": "sun.sun"})
	var fe *integrations.FieldError
	if _, err := bad.Poll(context.Background()); !errors.As(err, &fe) || fe.Field != "token" {
		t.Errorf("bad token: %v", err)
	}
	none, _ := New("ha", integrations.Settings{"url": srv.URL, "token": "tok", "entities": "light.nothing"})
	if _, err := none.Test(context.Background()); !errors.As(err, &fe) || fe.Field != "entities" {
		t.Errorf("nothing matches: %v", err)
	}
}

func TestParsePatterns(t *testing.T) {
	for _, bad := range []string{"", "  \n# comment", "living room", "sensor.[bad", "kitchen"} {
		if _, err := ParsePatterns(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	p, err := ParsePatterns(" Sensor.A \nsensor.a\n# note\nlight.*")
	if err != nil || len(p) != 2 || p[0].Glob != "sensor.a" {
		t.Errorf("parse: %v %v", p, err)
	}
}

func TestAttributes(t *testing.T) {
	srv := fake()
	defer srv.Close()
	inst, err := New("ha", integrations.Settings{"url": srv.URL, "token": "tok", "entities": "event.feeder: feed number, Event type\nsun.sun: *"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, v := range res.Values {
		keys = append(keys, v.Key)
	}
	if len(keys) != 4 || keys[0] != "event.feeder" || keys[1] != "event.feeder:Feed number" || keys[2] != "event.feeder:event_type" || keys[3] != "sun.sun" {
		t.Fatalf("keys: %v", keys)
	}
	if v := res.Values[1]; v.Number == nil || *v.Number != 4 || v.Label != "Feeder · Feed number" {
		t.Errorf("feed number: %+v", v)
	}
	if v := res.Values[2]; v.Value != "feed" || v.Label != "Feeder · Event type" {
		t.Errorf("event type: %+v", v)
	}
	all, _ := New("ha", integrations.Settings{"url": srv.URL, "token": "tok", "entities": "event.feeder: *"})
	res, _ = all.Poll(context.Background())
	if len(res.Values) != 4 || res.Values[3].Value != `{"a":1}` {
		t.Errorf("all attributes, without event_types and friendly_name: %+v", res.Values)
	}
	if _, err := ParsePatterns("event.feeder:"); err == nil {
		t.Error("colon without attributes accepted")
	}
}
