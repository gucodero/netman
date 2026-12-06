package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gucodero/netman"
)

func TestParams(t *testing.T) {
	h := netman.Handler(netman.Config{}, netmanHandler())
	req := httptest.NewRequest("GET", "/p/ana/a/b?verbose=true&count=7&ratio=0.5&level=-3&color=red&c=blue&c=green&slug=a-b", nil)
	req.Header.Add("X-Id", "1")
	req.Header.Add("X-Id", "2")
	req.Header.Add("X-Code", "7")
	req.Header.Add("X-Code", "8")
	req.Header.Set("X-Token", "t")
	req.AddCookie(&http.Cookie{Name: "session", Value: "s1"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	want := In{Verbose: true, Count: 7, Ratio: 0.5, Level: -3, Color: Color{"red"}, Colors: []Color{{"blue"}, {"green"}},
		IDs: []int64{1, 2}, Token: "t", Session: "s1", Name: "ana", Rest: "a/b", Slug: "a-b", Codes: Codes{7, 8}}
	body, _ := json.Marshal(want)
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != string(body) {
		t.Errorf("%d %s\nwant %s", w.Code, w.Body, body)
	}
	if w.Header().Get("X-Echoed") != "yes" {
		t.Error("the middleware did not run")
	}
	got, err := newNetmanClient().ParamsControllerEcho(want)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("client: %+v, %v\nwant %+v", got, err, want)
	}

	for query, want := range map[string]string{
		"verbose=maybe": `"name":"verbose","detail":"must be true or false"`,
		"count=-1":      `"name":"count","detail":"must be an integer from 0 to 65535"`,
		"level=200":     `"name":"level","detail":"must be an integer from -128 to 127"`,
		"ratio=x":       `"name":"ratio","detail":"must be a number"`,
		"color=RED":     `"name":"color","detail":"is not valid"`,
		"c=ok&c=BAD":    `"name":"c","detail":"is not valid"`,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/p/ana/x?"+query, nil))
		if w.Code != 400 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s", query, w.Code, w.Body)
		}
	}

	// A response that cannot be encoded, as JSON has no NaN, is a 500, not
	// an empty 200.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/p/ana/x?ratio=NaN", nil))
	if w.Code != 500 || w.Header().Get("Content-Type") != "application/problem+json" || !strings.Contains(w.Body.String(), `"status":500`) {
		t.Errorf("ratio=NaN: %d %v %s", w.Code, w.Header(), w.Body)
	}
}
