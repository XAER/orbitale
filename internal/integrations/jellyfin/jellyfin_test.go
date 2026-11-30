package jellyfin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func TestJellyfin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != `MediaBrowser Token="k1"` {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		enc := json.NewEncoder(w)
		switch r.URL.Path {
		case "/System/Info":
			enc.Encode(map[string]any{"ServerName": "media", "Version": "10.10.3", "ProductName": "Jellyfin Server"})
		case "/Sessions":
			enc.Encode([]map[string]any{
				{"Id": "s1", "UserName": "stefano", "Client": "Jellyfin Web", "DeviceName": "Firefox",
					"NowPlayingItem":  map[string]any{"Name": "Hello, Ms. Cobel", "SeriesName": "Severance", "ParentIndexNumber": 2, "IndexNumber": 1, "Type": "Episode", "RunTimeTicks": 1000},
					"PlayState":       map[string]any{"PositionTicks": 250, "IsPaused": false, "PlayMethod": "Transcode"},
					"TranscodingInfo": map[string]any{"Bitrate": 8000000}},
				{"Id": "s2", "UserName": "anna", "DeviceName": "TV",
					"NowPlayingItem": map[string]any{"Name": "Dune", "Type": "Movie", "ProductionYear": 2021, "RunTimeTicks": 100},
					"PlayState":      map[string]any{"PositionTicks": 50, "IsPaused": true, "PlayMethod": "DirectPlay"}},
				{"Id": "idle", "UserName": "x"},
			})
		case "/Items/Counts":
			enc.Encode(map[string]any{"MovieCount": 420, "SeriesCount": 37, "EpisodeCount": 1900})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	inst, err := New("jf", integrations.Settings{"url": srv.URL, "api_key": "k1"})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Jellyfin 10.10.3 on media" || tr.Counts["streams"] != 2 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := res.Media
	if m.Kind != integrations.MediaServer || m.App != "Jellyfin" || len(m.Streams) != 2 || len(m.Libraries) != 3 || m.Libraries[0].Type != "movies" || m.Libraries[0].Count != 420 {
		t.Fatalf("media: %+v", m)
	}
	a, s := m.Streams[0], m.Streams[1] // sorted by user
	if a.User != "anna" || !a.Paused || a.Transcode || a.Type != "movie" || a.Subtitle != "2021" || a.Progress != 50 {
		t.Errorf("movie stream: %+v", a)
	}
	if s.Subtitle != "Severance · S02E01" || !s.Transcode || s.Progress != 25 || s.Kbps != 8000 || s.Type != "episode" {
		t.Errorf("episode stream: %+v", s)
	}
	bad, _ := New("jf", integrations.Settings{"url": srv.URL, "api_key": "nope"})
	var fe *integrations.FieldError
	if _, err := bad.Poll(context.Background()); !errors.As(err, &fe) || fe.Field != "api_key" {
		t.Errorf("bad key: %v", err)
	}
}
