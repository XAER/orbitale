package integrations

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWebSocketRoundTrip(t *testing.T) {
	sizes := []int{5, 200, 70000}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test") != "1" {
			t.Error("API headers must be sent with the handshake")
		}
		ws, err := AcceptWS(w, r)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.writeFrame(0x9, []byte("ping")) // the client must answer and carry on
		for {
			msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			ws.WriteText(append([]byte("echo:"), msg...))
		}
	}))
	defer srv.Close()
	api, err := NewAPI(Settings{"url": srv.URL, "insecure_tls": true}, "", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	api.Header.Set("X-Test", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, err := api.DialWS(ctx, "/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	for _, n := range sizes {
		p := bytes.Repeat([]byte("x"), n)
		if err := ws.WriteText(p); err != nil {
			t.Fatal(err)
		}
		got, err := ws.ReadMessage()
		if err != nil || len(got) != n+5 || !bytes.HasPrefix(got, []byte("echo:x")) {
			t.Fatalf("size %d: %d bytes, %v", n, len(got), err)
		}
	}
}
