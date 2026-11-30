package immich

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func fake(legacy bool) *httptest.Server {
	prefix := "/api/server/"
	if legacy {
		prefix = "/api/server-info/"
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		enc := json.NewEncoder(w)
		switch r.URL.Path {
		case prefix + "version":
			enc.Encode(map[string]any{"major": 1, "minor": 120, "patch": 2})
		case prefix + "statistics":
			enc.Encode(map[string]any{"photos": 41234, "videos": 1890, "usage": 812.5e9, "usageByUser": []any{}})
		case prefix + "storage":
			enc.Encode(map[string]any{"diskSizeRaw": 4e12, "diskUseRaw": 2.6e12, "diskAvailableRaw": 1.4e12, "diskUsagePercentage": 65.02})
		case "/api/jobs":
			enc.Encode(map[string]any{
				"thumbnailGeneration": map[string]any{"jobCounts": map[string]any{"active": 1, "waiting": 40, "failed": 0, "delayed": 0}},
				"smartSearch":         map[string]any{"jobCounts": map[string]any{"active": 0, "waiting": 2, "failed": 3}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestImmich(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		srv := fake(legacy)
		inst, err := New("i", integrations.Settings{"url": srv.URL + "/api", "api_key": "k"})
		if err != nil {
			t.Fatal(err)
		}
		tr, err := inst.Test(context.Background())
		if err != nil || tr.Summary != "Immich 1.120.2" {
			t.Fatalf("legacy=%v test: %+v %v", legacy, tr, err)
		}
		res, err := inst.Poll(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]integrations.Value{}
		for _, v := range res.Values {
			got[v.Key] = v
		}
		if got["photos"].Value != "41234" || got["library.size"].Value != "812.5" || got["library.size"].Unit != "GB" ||
			got["disk.free"].Value != "1.4" || got["disk.free"].Unit != "TB" || *got["disk.used_percent"].Number != 65.02 ||
			got["jobs.queued"].Value != "43" || got["jobs.failed"].Value != "3" {
			t.Errorf("legacy=%v values: %+v", legacy, res.Values)
		}
		srv.Close()
	}
	srv := fake(false)
	defer srv.Close()
	bad, _ := New("i", integrations.Settings{"url": srv.URL, "api_key": "x"})
	if _, err := bad.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("bad key: %v", err)
	}
}
