package speedtest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
