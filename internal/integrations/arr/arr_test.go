package arr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

var now = time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)

// fakeArr serves one app at its API prefix.
func fakeArr(t *testing.T, app, prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		enc := json.NewEncoder(w)
		p, ok := strings.CutPrefix(r.URL.Path, prefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		tomorrow := now.Add(24 * time.Hour).Format(time.RFC3339)
		lastYear := now.Add(-365 * 24 * time.Hour).Format(time.RFC3339)
		switch p {
		case "/system/status":
			enc.Encode(map[string]any{"appName": app, "version": "4.0.11.2680"})
		case "/queue":
			enc.Encode(map[string]any{"totalRecords": 2, "records": []map[string]any{
				{"title": "Show.S01E02.1080p", "status": "downloading", "trackedDownloadStatus": "ok", "trackedDownloadState": "downloading", "size": 1000, "sizeleft": 250, "timeleft": "00:05:00",
					"series": map[string]any{"title": "Severance"}, "episode": map[string]any{"seasonNumber": 1, "episodeNumber": 2},
					"movie": map[string]any{"title": "Dune", "year": 2021}, "artist": map[string]any{"artistName": "Muse"}, "album": map[string]any{"title": "Drones"}},
				{"title": "Broken.Release", "status": "completed", "trackedDownloadStatus": "warning", "trackedDownloadState": "importPending", "size": 10, "sizeleft": 0,
					"statusMessages": []map[string]any{{"title": "x", "messages": []string{"No files found are eligible for import"}}}},
			}})
		case "/calendar":
			if !strings.Contains(r.URL.RawQuery, "start=") {
				t.Error("calendar without a window")
			}
			switch app {
			case "Sonarr":
				enc.Encode([]map[string]any{{"title": "Woe's Hollow", "seasonNumber": 1, "episodeNumber": 7, "airDateUtc": tomorrow, "hasFile": false, "series": map[string]any{"title": "Severance"}}})
			case "Radarr":
				enc.Encode([]map[string]any{{"title": "Dune: Part Two", "year": 2024, "inCinemas": lastYear, "digitalRelease": tomorrow, "hasFile": false}})
			case "Lidarr":
				enc.Encode([]map[string]any{{"title": "Drones", "releaseDate": tomorrow, "artist": map[string]any{"artistName": "Muse"}}})
			}
		case "/wanted/missing":
			if app == "Radarr" {
				http.NotFound(w, r)
				return
			}
			enc.Encode(map[string]any{"totalRecords": 12})
		case "/movie":
			enc.Encode([]map[string]any{{"monitored": true, "hasFile": false, "isAvailable": true}, {"monitored": true, "hasFile": true, "isAvailable": true}, {"monitored": true, "hasFile": false, "isAvailable": false}})
		case "/health":
			enc.Encode([]map[string]any{{"type": "warning", "message": "Indexers unavailable due to failures"}, {"type": "notice", "message": "ignored"}})
		default:
			http.NotFound(w, r)
		}
	})
}

func poll(t *testing.T, app, prefix string) *integrations.Media {
	t.Helper()
	srv := httptest.NewServer(fakeArr(t, app, prefix))
	t.Cleanup(srv.Close)
	inst, err := New("a", integrations.Settings{"url": srv.URL, "api_key": "k"})
	if err != nil {
		t.Fatal(err)
	}
	inst.(*Client).now = func() time.Time { return now }
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != app+" 4.0.11.2680" || tr.Counts["queue"] != 2 {
		t.Fatalf("%s test: %+v %v", app, tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := res.Media
	if m.Kind != integrations.MediaArr || m.App != app || len(m.Queue) != 2 || m.Queue[0].Progress != 75 || m.Queue[1].Problem != "No files found are eligible for import" || m.Queue[1].Status != "importpending" {
		t.Fatalf("%s queue: %+v", app, m.Queue)
	}
	if len(m.Health) != 1 || m.Health[0].Level != "warning" {
		t.Errorf("%s health: %+v", app, m.Health)
	}
	if len(m.Upcoming) != 1 || m.Upcoming[0].At != now.Add(24*time.Hour).Unix() {
		t.Errorf("%s upcoming: %+v", app, m.Upcoming)
	}
	return m
}

func TestSonarr(t *testing.T) {
	m := poll(t, "Sonarr", "/api/v3")
	if m.Queue[0].Title != "Severance · S01E02" || m.Upcoming[0].Title != "Severance" || m.Upcoming[0].Subtitle != "S01E07 · Woe's Hollow" || *m.Missing != 12 {
		t.Errorf("sonarr: %+v %+v %d", m.Queue[0], m.Upcoming[0], *m.Missing)
	}
}

func TestRadarr(t *testing.T) {
	m := poll(t, "Radarr", "/api/v3")
	if m.Queue[0].Title != "Dune (2021)" || m.Upcoming[0].Title != "Dune: Part Two (2024)" || m.Upcoming[0].Subtitle != "digital" || *m.Missing != 1 {
		t.Errorf("radarr: %+v %+v %d", m.Queue[0], m.Upcoming[0], *m.Missing)
	}
}

func TestLidarr(t *testing.T) {
	m := poll(t, "Lidarr", "/api/v1")
	if m.Queue[0].Title != "Muse · Drones" || m.Upcoming[0].Title != "Muse · Drones" || *m.Missing != 12 {
		t.Errorf("lidarr: %+v %+v", m.Queue[0], m.Upcoming[0])
	}
}

func TestArrErrors(t *testing.T) {
	srv := httptest.NewServer(fakeArr(t, "Prowlarr", "/api/v1"))
	defer srv.Close()
	inst, _ := New("a", integrations.Settings{"url": srv.URL, "api_key": "k"})
	if _, err := inst.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "Prowlarr is not supported") {
		t.Errorf("prowlarr: %v", err)
	}
	bad, _ := New("a", integrations.Settings{"url": srv.URL, "api_key": "x"})
	var fe *integrations.FieldError
	if _, err := bad.Poll(context.Background()); !errors.As(err, &fe) {
		t.Errorf("bad key: %v", err)
	}
	none := httptest.NewServer(http.NotFoundHandler())
	defer none.Close()
	inst, _ = New("a", integrations.Settings{"url": none.URL, "api_key": "k"})
	if _, err := inst.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "no *arr API") {
		t.Errorf("nothing: %v", err)
	}
}
