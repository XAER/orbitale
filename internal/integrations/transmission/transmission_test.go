package transmission

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func TestTransmission(t *testing.T) {
	conflicts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/transmission/rpc" {
			http.NotFound(w, r)
			return
		}
		if u, p, _ := r.BasicAuth(); u != "tr" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Transmission-Session-Id") != "S1" {
			conflicts++
			w.Header().Set("X-Transmission-Session-Id", "S1")
			w.WriteHeader(http.StatusConflict)
			return
		}
		var req struct{ Method string }
		json.NewDecoder(r.Body).Decode(&req)
		reply := func(args any) { json.NewEncoder(w).Encode(map[string]any{"result": "success", "arguments": args}) }
		switch req.Method {
		case "session-get":
			reply(map[string]any{"version": "4.0.6 (38c1649)"})
		case "session-stats":
			reply(map[string]any{"downloadSpeed": 1000, "uploadSpeed": 200, "torrentCount": 3})
		case "torrent-get":
			reply(map[string]any{"torrents": []map[string]any{
				{"name": "a", "status": 4, "percentDone": 0.5, "rateDownload": 1000, "eta": 60, "totalSize": 100},
				{"name": "b", "status": 6, "percentDone": 1, "rateUpload": 200, "eta": -1, "totalSize": 100},
				{"name": "c", "status": 0, "percentDone": 1, "totalSize": 100, "error": 3},
			}})
		default:
			json.NewEncoder(w).Encode(map[string]any{"result": "method name not recognized"})
		}
	}))
	defer srv.Close()
	inst, err := New("tm", integrations.Settings{"url": srv.URL + "/transmission/web/", "username": "tr", "password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Transmission 4.0.6" || tr.Counts["torrents"] != 3 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tt := res.Media.Transfer
	if tt.DownBps != 1000 || tt.Downloading != 1 || tt.Seeding != 1 || tt.Errored != 1 || len(res.Media.Torrents) != 3 || res.Media.Torrents[0].Name != "c" {
		t.Errorf("transfer: %+v %+v", tt, res.Media.Torrents)
	}
	if conflicts != 1 {
		t.Errorf("the session id must be reused, got %d conflicts", conflicts)
	}
	bad, _ := New("tm", integrations.Settings{"url": srv.URL, "username": "tr", "password": "x"})
	var fe *integrations.FieldError
	if _, err := bad.Poll(context.Background()); !errors.As(err, &fe) {
		t.Errorf("bad password: %v", err)
	}
}
