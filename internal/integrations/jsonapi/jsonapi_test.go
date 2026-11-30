package jsonapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/XAER/orbitale/internal/integrations"
)

func TestJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "s3" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/v1/status" || r.URL.Query().Get("units") != "metric" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"current":{"temperature":21.5,"ok":true,"note":null},"users":[{"name":"a"},{"name":"b"}],"version":"1.2","big":12345678901234567890,"nested":{"a":[1,2,3]}}`))
	}))
	defer srv.Close()
	s := integrations.Settings{"url": srv.URL + "/v1/status?units=metric", "header_name": "X-Api-Key", "header_value": "s3",
		"values": "Temperature = current.temperature °C\n# a comment\nusers.#\nUltimo = users[-1].name\n$.version\ncurrent.ok\nnested.a\nmissing.path\ncurrent.note"}
	inst, err := New("j", s)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := inst.Test(context.Background())
	if err != nil || tr.Counts["values"] != 7 {
		t.Fatalf("test: %+v %v", tr, err)
	}
	res, err := inst.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	v := res.Values
	if len(v) != 8 {
		t.Fatalf("values: %+v", v)
	}
	if v[0].Label != "Temperature" || v[0].Number == nil || *v[0].Number != 21.5 || v[0].Unit != "°C" {
		t.Errorf("temperature: %+v", v[0])
	}
	if v[1].Label != "users" || v[1].Value != "2" || v[1].Number == nil {
		t.Errorf("count: %+v", v[1])
	}
	if v[2].Value != "b" || v[2].Label != "Ultimo" || v[2].Key != "users.-1.name" {
		t.Errorf("last user: %+v", v[2])
	}
	if v[3].Value != "1.2" || v[3].Number != nil || v[3].Label != "version" {
		t.Errorf("string without unit stays text: %+v", v[3])
	}
	if v[4].State != "on" || v[5].Value != "[1,2,3]" || v[6].State != "unavailable" || v[7].State != "unavailable" {
		t.Errorf("rest: %+v", v[4:])
	}
	if len(res.Warnings) != 1 {
		t.Errorf("warnings: %v", res.Warnings)
	}

	var fe *integrations.FieldError
	s["header_value"] = "wrong"
	bad, _ := New("j", s)
	if _, err := bad.Poll(context.Background()); !errors.As(err, &fe) || fe.Field != "header_value" {
		t.Errorf("bad header: %v", err)
	}
	s["header_value"] = "s3"
	s["values"] = "nope.nope"
	none, _ := New("j", s)
	if _, err := none.Test(context.Background()); !errors.As(err, &fe) || fe.Field != "values" {
		t.Errorf("no path: %v", err)
	}
}

func TestParseLines(t *testing.T) {
	for _, bad := range []string{"", "# only a comment", "a..b", "Label = ", "x = a.b this-unit-is-way-too-long"} {
		if _, err := ParseLines(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err := New("j", integrations.Settings{"url": "http://x", "values": "a", "header_value": "v"}); err == nil {
		t.Error("header value without a name accepted")
	}
}
