package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

type fakeSpeedtest struct {
	calls atomic.Int32
	err   error
}

func (f *fakeSpeedtest) Test(context.Context) (integrations.TestResult, error) {
	return integrations.TestResult{}, nil
}
func (f *fakeSpeedtest) Poll(context.Context) (integrations.Result, error) {
	return integrations.Result{}, nil
}
func (f *fakeSpeedtest) SpeedtestHistory(_ context.Context, from, to time.Time) ([]integrations.SpeedtestPoint, error) {
	f.calls.Add(1)
	if f.err != nil {
		return nil, f.err
	}
	d := 900.5
	return []integrations.SpeedtestPoint{{T: to.Unix() - 60, Download: &d}}, nil
}

func TestSpeedtestEndpoint(t *testing.T) {
	srv, ts := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.mgr = integrations.NewManager(srv, srv.log)
	ok, old := &fakeSpeedtest{}, &fakeSpeedtest{err: integrations.ErrNoHistory}
	def := integrations.Definition{Type: "speedtest", DefaultInterval: time.Hour}
	srv.mgr.Start(ctx, "st-1", def, ok, 0)
	srv.mgr.Start(ctx, "st-old", def, old, 0)

	get := func(path string) (int, speedtestResponse) {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out speedtestResponse
		json.NewDecoder(resp.Body).Decode(&out) //nolint:errcheck
		return resp.StatusCode, out
	}
	code, body := get("/api/v1/speedtest/st-1?range=7d")
	if code != 200 || len(body.Points) != 1 || *body.Points[0].Download != 900.5 || body.To-body.From != 7*86400 {
		t.Fatalf("history %d %+v", code, body)
	}
	get("/api/v1/speedtest/st-1?range=7d")
	if n := ok.calls.Load(); n != 1 {
		t.Errorf("second read within a minute should be cached, got %d calls", n)
	}
	if code, body := get("/api/v1/speedtest/st-old?range=24h"); code != 200 || !body.Unsupported || body.Points == nil {
		t.Errorf("unsupported %d %+v", code, body)
	}
	if code, _ := get("/api/v1/speedtest/nope?range=24h"); code != 404 {
		t.Errorf("unknown instance: %d", code)
	}
}
