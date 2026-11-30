package plex

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/XAER/orbitale/internal/integrations"
)

func TestPlex(t *testing.T) {
	libCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != "tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mc := func(v map[string]any) { json.NewEncoder(w).Encode(map[string]any{"MediaContainer": v}) }
		switch r.URL.Path {
		case "/":
			mc(map[string]any{"friendlyName": "plexbox", "version": "1.41.3.9314-a0bfb8370"})
		case "/status/sessions":
			mc(map[string]any{"size": 2, "Metadata": []map[string]any{
				{"sessionKey": "1", "title": "Pilot", "grandparentTitle": "The Bear", "parentIndex": 1, "index": 1, "type": "episode", "duration": 1800000, "viewOffset": 900000,
					"User": map[string]any{"title": "stefano"}, "Player": map[string]any{"title": "Living Room", "product": "Plex for LG", "state": "playing"},
					"Session": map[string]any{"id": "abc", "bandwidth": 12000}, "TranscodeSession": map[string]any{"videoDecision": "transcode"}},
				{"sessionKey": "2", "title": "So What", "grandparentTitle": "Miles Davis", "parentTitle": "Kind of Blue", "type": "track", "duration": 100, "viewOffset": 10,
					"User": map[string]any{"title": "anna"}, "Player": map[string]any{"title": "iPhone", "state": "paused"}},
			}})
		case "/library/sections":
			libCalls++
			mc(map[string]any{"Directory": []map[string]any{{"key": "1", "title": "Film", "type": "movie"}, {"key": "2", "title": "Serie TV", "type": "show"}}})
		case "/library/sections/1/all":
			mc(map[string]any{"totalSize": 812, "size": 0})
		case "/library/sections/2/all":
			mc(map[string]any{"totalSize": 64, "size": 0})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	inst, err := New("px", integrations.Settings{"url": srv.URL, "token": "tok"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	inst.(*Client).now = func() time.Time { return now }
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Summary != "Plex 1.41.3 on plexbox" || tr.Counts["streams"] != 2 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := res.Media
	if len(m.Libraries) != 2 || m.Libraries[0].Name != "Film" || m.Libraries[0].Count != 812 || m.Libraries[1].Type != "shows" {
		t.Errorf("libraries: %+v", m.Libraries)
	}
	a, s := m.Streams[0], m.Streams[1]
	if a.User != "anna" || !a.Paused || a.Type != "music" || a.Subtitle != "Miles Davis · Kind of Blue" {
		t.Errorf("track: %+v", a)
	}
	if s.ID != "abc" || !s.Transcode || s.Subtitle != "The Bear · S01E01" || s.Progress != 50 || s.Kbps != 12000 || s.Device != "Living Room" {
		t.Errorf("episode: %+v", s)
	}
	inst.Poll(context.Background())
	if libCalls != 1 {
		t.Errorf("libraries are cached between polls, read %d times", libCalls)
	}
	now = now.Add(11 * time.Minute)
	inst.Poll(context.Background())
	if libCalls != 2 {
		t.Errorf("libraries refresh after 10 minutes, read %d times", libCalls)
	}
	bad, _ := New("px", integrations.Settings{"url": srv.URL, "token": "x"})
	var fe *integrations.FieldError
	if _, err := bad.Poll(context.Background()); !errors.As(err, &fe) || fe.Field != "token" {
		t.Errorf("bad token: %v", err)
	}
}
