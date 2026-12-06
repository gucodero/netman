package main

import (
	"net/http/httptest"
	"testing"

	"github.com/gucodero/netman/gen/testdata/names/admin"
)

func TestNames(t *testing.T) {
	c := newNetmanClient()
	// The package goes before the name of each one, and a number after the
	// one of the second package called users.
	for want, get := range map[string]func(struct{}) (string, error){
		"admin": c.AdminUsersControllerGet,
		"v1":    c.UsersUsersControllerGet,
		"v2":    c.UsersUsersControllerGet2,
	} {
		if got, err := get(struct{}{}); err != nil || got != want {
			t.Errorf("%q, %v; want %q", got, err, want)
		}
	}
	// The first keeps its name, and the two whose names are its
	// netmanCall and its netmanParams take a number.
	for want, get := range map[string]func(Query) (string, error){
		"plain":  c.ControllerGet,
		"call":   c.CallControllerGet2,
		"params": c.ParamsControllerGet2,
	} {
		if got, err := get(Query{}); err != nil || got != want {
			t.Errorf("%q, %v; want %q", got, err, want)
		}
	}
	// Without a netmanParams to share, a controller and the one called
	// Params and its name keep their names, whichever comes first.
	for want, get := range map[string]func(struct{}) (string, error){
		"first":        c.FirstControllerGet,
		"params first": c.ParamsFirstControllerGet,
		"last":         c.LastControllerGet,
		"params last":  c.ParamsLastControllerGet,
	} {
		if got, err := get(struct{}{}); err != nil || got != want {
			t.Errorf("%q, %v; want %q", got, err, want)
		}
	}
	w := httptest.NewRecorder()
	netmanHandler().ServeHTTP(w, httptest.NewRequest("GET", "/admin/users", nil))
	if w.Header().Get(admin.Header) != "yes" {
		t.Error("the middleware of //netman:use stamp.Stamp did not run")
	}
	w = httptest.NewRecorder()
	netmanHandler().ServeHTTP(w, httptest.NewRequest("GET", "/v1/users", nil))
	if w.Header().Get(admin.Header) != "" {
		t.Error("the middleware of admin ran in another route")
	}
}
