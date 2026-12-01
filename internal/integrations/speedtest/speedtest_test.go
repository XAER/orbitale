package speedtest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

func values(t *testing.T, inst integrations.Instance) map[string]integrations.Value {
	t.Helper()
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]integrations.Value{}
	for _, v := range res.Values {
		got[v.Key] = v
	}
	return got
}

func TestSpeedtestV1(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/results/latest" || r.Header.Get("Authorization") != "Bearer tk" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"data":{"id":9,"ping":11.873,"download":117500000,"upload":5250000,"download_bits":940000000,"upload_bits":42000000,"healthy":false,"status":"completed","created_at":"2026-11-30T21:00:05.000000Z"}}`))
	}))
	defer srv.Close()
	inst, _ := New("s", integrations.Settings{"url": srv.URL, "token": "tk"})
	tr, err := inst.Test(context.Background())
	if err != nil || !strings.Contains(tr.Summary, "940 Mbit/s") {
		t.Fatalf("test: %+v %v", tr, err)
	}
	got := values(t, inst)
	if got["download"].Value != "940" || got["upload"].Value != "42" || got["ping"].Value != "11.9" || got["tested_at"].Value != "2026-11-30T21:00:05Z" {
		t.Errorf("values: %+v", got)
	}
	if h := got["healthy"]; h.State != "on" || h.Value != "below threshold" {
		t.Errorf("healthy: %+v", h)
	}
	bad, _ := New("s", integrations.Settings{"url": srv.URL, "token": "x"})
	if _, err := bad.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("bad token: %v", err)
	}
}

func TestSpeedtestLegacy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/speedtest/latest" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"message":"ok","data":{"id":3,"ping":"8.2","download":512.34,"upload":98.76,"failed":false,"created_at":"2026-11-30T20:00:00+01:00"}}`))
	}))
	defer srv.Close()
	inst, _ := New("s", integrations.Settings{"url": srv.URL})
	res, err := inst.Poll(context.Background())
	if err == nil {
		got := map[string]integrations.Value{}
		for _, v := range res.Values {
			got[v.Key] = v
		}
		if got["download"].Value != "512.3" || got["healthy"].State != "off" {
			t.Errorf("values: %+v", got)
		}
	}
	// Some versions send ping as a string: it must not break the poll.
	if err != nil {
		t.Fatalf("legacy poll: %v", err)
	}
}

// The v1 API of recent versions sends created_at as "2006-01-02 15:04:05"
// (UTC, no zone): it must not break the poll.
func TestSpeedtestLaravelTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"id":12,"ping":9.1,"download":117500000,"upload":5250000,"status":"completed","created_at":"2026-12-01 13:09:08","updated_at":"2026-12-01 13:09:30"}}`))
	}))
	defer srv.Close()
	inst, _ := New("s", integrations.Settings{"url": srv.URL, "token": "tk"})
	if _, err := inst.Test(context.Background()); err != nil {
		t.Fatalf("test: %v", err)
	}
	if got := values(t, inst)["tested_at"].Value; got != "2026-12-01T13:09:08Z" {
		t.Errorf("tested_at = %q", got)
	}
}

func TestSpeedtestHistory(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/results" || r.Header.Get("Authorization") != "Bearer tk" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		queries = append(queries, r.URL.RawQuery)
		switch r.URL.Query().Get("page") {
		case "1":
			w.Write([]byte(`{"data":[
				{"id":4,"ping":10.04,"download_bits":930000000,"upload_bits":41000000,"healthy":true,"status":"completed","created_at":"2026-12-01 12:00:00","data":{"ping":{"jitter":1.26},"server":{"name":"Fastweb","location":"Milano"}}},
				{"id":3,"ping":null,"download":null,"upload":null,"status":"failed","created_at":"2026-12-01 11:00:00","data":"{}"}
			],"meta":{"current_page":1,"last_page":3}}`))
		case "2":
			w.Write([]byte(`{"data":[
				{"id":2,"ping":12,"download":100000000,"upload":5000000,"healthy":false,"status":"completed","created_at":"2026-12-01 10:00:00"},
				{"id":1,"ping":12,"download":100000000,"upload":5000000,"status":"completed","created_at":"2026-11-29 10:00:00"}
			],"meta":{"current_page":2,"last_page":3}}`))
		default:
			t.Errorf("page 3 should not be read: %s", r.URL.RawQuery)
		}
	}))
	defer srv.Close()
	inst, _ := New("s", integrations.Settings{"url": srv.URL, "token": "tk"})
	h := inst.(integrations.SpeedtestHistory)
	from := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	pts, err := h.SpeedtestHistory(context.Background(), from, from.Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 3 || len(queries) != 2 {
		t.Fatalf("points %+v queries %v", pts, queries)
	}
	if !strings.Contains(queries[0], "filter%5Bstart_at%5D=2026-11-30") || !strings.Contains(queries[0], "sort=-created_at") {
		t.Errorf("query %s", queries[0])
	}
	unhealthy, failed, ok := pts[0], pts[1], pts[2]
	if *unhealthy.Download != 800 || !unhealthy.Unhealthy || unhealthy.T >= failed.T {
		t.Errorf("unhealthy %+v", unhealthy)
	}
	if !failed.Failed || failed.Download != nil || failed.Ping != nil {
		t.Errorf("failed %+v", failed)
	}
	if *ok.Download != 930 || *ok.Upload != 41 || *ok.Ping != 10 || *ok.Jitter != 1.3 || ok.Server != "Fastweb · Milano" || ok.Unhealthy {
		t.Errorf("ok %+v", ok)
	}

	legacy, _ := New("s", integrations.Settings{"url": srv.URL})
	if _, err := legacy.(integrations.SpeedtestHistory).SpeedtestHistory(context.Background(), from, from.Add(time.Hour)); !errors.Is(err, integrations.ErrNoHistory) {
		t.Errorf("legacy: %v", err)
	}
}
