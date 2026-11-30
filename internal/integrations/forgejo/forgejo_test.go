package forgejo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func TestParseRepos(t *testing.T) {
	r, err := ParseRepos("xaer/orbitale\nhttps://git.lan/xaer/vinyl.git, # comment\nxaer/Orbitale")
	if err != nil || len(r) != 2 || r[1] != "xaer/vinyl" {
		t.Fatalf("%v %v", r, err)
	}
	if _, err := ParseRepos("orbitale"); err == nil {
		t.Error("want error for a name without owner")
	}
}

func TestForgejo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token t0k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		enc := json.NewEncoder(w)
		switch r.URL.Path {
		case "/api/v1/version":
			enc.Encode(map[string]any{"version": "9.0.3+gitea-1.22.0"})
		case "/api/v1/user":
			enc.Encode(map[string]any{"login": "xaer"})
		case "/api/v1/repos/issues/search":
			n := 3
			if r.URL.Query().Get("type") == "issues" {
				n = 7
			}
			list := make([]map[string]any, n)
			for i := range list {
				list[i] = map[string]any{"id": i}
			}
			enc.Encode(list)
		case "/api/v1/notifications/new":
			enc.Encode(map[string]any{"new": 2})
		case "/api/v1/repos/xaer/orbitale/actions/tasks":
			enc.Encode(map[string]any{"total_count": 1, "workflow_runs": []map[string]any{{"name": "build", "status": "failure", "updated_at": "2026-11-30T20:00:00Z"}}})
		case "/api/v1/repos/xaer/site/actions/tasks":
			enc.Encode(map[string]any{"workflow_runs": []map[string]any{{"name": "deploy", "status": "success", "updated_at": "2026-11-30T19:00:00Z"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	inst, err := New("f", integrations.Settings{"url": srv.URL + "/api/v1", "token": "t0k", "repos": "xaer/orbitale\nxaer/site\nxaer/old"})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || !strings.HasPrefix(tr.Summary, "Forgejo 9.0.3+gitea-1.22.0 as xaer") || !strings.Contains(tr.Summary, "xaer/old") {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]integrations.Value{}
	for _, v := range res.Values {
		got[v.Key] = v
	}
	if *got["pulls.open"].Number != 3 || *got["issues.open"].Number != 7 || got["notifications.new"].Value != "2" {
		t.Errorf("counters: %+v", res.Values)
	}
	if v := got["actions.xaer/orbitale"]; v.State != "on" || v.Value != "failure" || v.DeviceClass != "problem" {
		t.Errorf("failed run: %+v", v)
	}
	if v := got["actions.xaer/site"]; v.State != "off" {
		t.Errorf("passing run: %+v", v)
	}
	if v := got["actions.xaer/old"]; v.State != "unavailable" {
		t.Errorf("missing repo: %+v", v)
	}
	if got["actions.xaer/orbitale:time"].Value != "2026-11-30T20:00:00Z" || *got["actions.failing"].Number != 1 {
		t.Errorf("time or failing: %+v", res.Values)
	}
	if len(res.Warnings) != 1 {
		t.Errorf("warnings: %v", res.Warnings)
	}

	bad, _ := New("f", integrations.Settings{"url": srv.URL, "token": "nope"})
	if _, err := bad.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "refused the token") {
		t.Errorf("bad token: %v", err)
	}
}
