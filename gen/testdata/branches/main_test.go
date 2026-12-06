package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gucodero/netman"
	ausers "github.com/gucodero/netman/gen/testdata/branches/a/users"
	busers "github.com/gucodero/netman/gen/testdata/branches/b/users"
)

// patchIn is the In of ThingsController.Patch, which has no name.
type patchIn = struct {
	ID    uint    `path:"id"`
	Ratio float64 `query:"ratio"`
	Count uint    `query:"count"`
	Body  Thing
}

// TestBody checks PATCH and PUT with an In without a name: the parameters
// are read, the Body is validated alone, with its errors placed in the
// body, and the status is the one of the directive.
func TestBody(t *testing.T) {
	c := newNetmanClient()
	got, err := c.ThingsControllerPatch(patchIn{ID: 7, Ratio: 0.25, Count: 3, Body: Thing{Name: "ab", Size: 2}})
	if want := (Seen{ID: 7, Ratio: 0.25, Count: 3, Thing: Thing{Name: "ab", Size: 2}}); err != nil || got != want {
		t.Errorf("patch: %+v, %v; want %+v", got, err, want)
	}
	got, err = c.ThingsControllerPut(struct {
		ID   uint `path:"id"`
		Body Thing
	}{ID: 8, Body: Thing{Name: "cd"}})
	if want := (Seen{ID: 8, Thing: Thing{Name: "cd"}}); err != nil || got != want {
		t.Errorf("put: %+v, %v; want %+v", got, err, want)
	}

	_, err = c.ThingsControllerPatch(patchIn{ID: 7, Body: Thing{Name: "too long"}})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusUnprocessableEntity {
		t.Fatalf("patch with an invalid body: %v; want a 422", err)
	}

	h := netman.Handler(netman.Config{}, netmanHandler())
	for _, tt := range []struct {
		method, path, body string
		status             int
		want               string
	}{
		{"PATCH", "/things/7?ratio=0.25&count=3", `{"name":"ab"}`, 203, `"ratio":0.25,"count":3`},
		{"PUT", "/things/7", `{"name":"ab"}`, 202, `"id":7`},
		{"PATCH", "/things/7", `{"name":""}`, 422, `{"in":"body","pointer":"#/name","rule":"required","detail":"is required"}`},
		{"PUT", "/things/7", `{"name":"too long"}`, 422, `{"in":"body","pointer":"#/name","rule":"max","params":["5"]`},
		{"PATCH", "/things/-1", `{"name":"ab"}`, 400, `{"in":"path","name":"id","detail":"must be an integer from 0"}`},
		{"PATCH", "/things/7?count=-1", `{"name":"ab"}`, 400, `{"in":"query","name":"count","detail":"must be an integer from 0"}`},
		{"PATCH", "/things/7?ratio=x", `{"name":"ab"}`, 400, `{"in":"query","name":"ratio","detail":"must be a number"}`},
	} {
		req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s %s %s: %d %s\nwant %d with %s", tt.method, tt.path, tt.body, w.Code, w.Body, tt.status, tt.want)
		}
	}
}

// TestText checks that the client writes a parameter with a MarshalText of
// the pointer, and one without MarshalText as fmt does.
func TestText(t *testing.T) {
	got, err := newNetmanClient().ThingsControllerWhere(WhereIn{Point: Point{X: 1, Y: -2}, Code: Code{n: 5}})
	if want := (Seen{Point: "1,-2", Code: "c-5"}); err != nil || got != want {
		t.Errorf("%+v, %v; want %+v", got, err, want)
	}
}

// TestSameNames checks the two UsersController.Get of the two packages
// users: each route has its functions, its method of the client, its
// import and its component of OpenAPI.
func TestSameNames(t *testing.T) {
	c := newNetmanClient()
	a, err := c.UsersUsersControllerGet(ausers.GetIn{ID: 1})
	if want := (ausers.User{ID: 1, From: "a"}); err != nil || a != want {
		t.Errorf("a: %+v, %v; want %+v", a, err, want)
	}
	b, err := c.UsersUsersControllerGet2(busers.GetIn{ID: 2})
	if want := (busers.User{ID: 2, Where: "b"}); err != nil || b != want {
		t.Errorf("b: %+v, %v; want %+v", b, err, want)
	}
	for _, want := range []string{
		`"operationId": "UsersUsersControllerGet"`, `"operationId": "UsersUsersControllerGet2"`,
		`"$ref": "#/components/schemas/User"`, `"$ref": "#/components/schemas/UsersUser"`,
	} {
		if !strings.Contains(netmanOpenAPISpec, want) {
			t.Errorf("openapi.json has no %s", want)
		}
	}
}
