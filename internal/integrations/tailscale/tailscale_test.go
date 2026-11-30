package tailscale

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

func TestTailscale(t *testing.T) {
	now := time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tskey-api-x" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v2/tailnet/-/devices" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"devices":[
 {"name":"nas.tail1234.ts.net","hostname":"nas","os":"linux","lastSeen":"2026-11-30T21:59:30Z","expires":"2027-05-01T00:00:00Z","connectedToControl":true},
 {"name":"iphone.tail1234.ts.net","hostname":"iPhone","os":"iOS","lastSeen":"2026-11-30T12:00:00Z","expires":"2026-12-05T00:00:00Z","updateAvailable":true,"connectedToControl":false},
 {"name":"pve.tail1234.ts.net","hostname":"","os":"linux","lastSeen":"2026-11-30T21:58:00Z","keyExpiryDisabled":true,"expires":"0001-01-01T00:00:00Z"}
]}`))
	}))
	defer srv.Close()
	inst, err := New("t", integrations.Settings{"url": srv.URL, "api_key": "tskey-api-x"})
	if err != nil {
		t.Fatal(err)
	}
	inst.(*Client).now = func() time.Time { return now }
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Tailscale, 2 of 3 devices online" {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, _ := inst.Poll(context.Background())
	got := map[string]integrations.Value{}
	for _, v := range res.Values {
		got[v.Key] = v
	}
	if got["devices.online"].Value != "2" || got["keys.expiring"].Value != "1" || got["keys.expiring.names"].Value != "iPhone" || got["updates.available"].Value != "1" {
		t.Errorf("summary: %+v", res.Values)
	}
	if v := got["device.iphone"]; v.State != "off" || v.DeviceClass != "connectivity" || v.Label != "iPhone" {
		t.Errorf("iphone: %+v", v)
	}
	if v := got["device.pve"]; v.State != "on" { // no connectedToControl: lastSeen 2 min ago
		t.Errorf("pve: %+v", v)
	}
	if got["device.nas:seen"].Value != "2026-11-30T21:59:30Z" {
		t.Errorf("seen: %+v", got["device.nas:seen"])
	}
	bad, _ := New("t", integrations.Settings{"url": srv.URL, "api_key": "nope"})
	if _, err := bad.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("bad key: %v", err)
	}
}
