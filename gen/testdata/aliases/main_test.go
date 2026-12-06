package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAliases(t *testing.T) {
	for token, want := range map[string]int{"": http.StatusUnauthorized, "t": http.StatusOK} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/items", nil)
		r.Header.Set("X-Token", token)
		netmanHandler().ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("with the token %q: status %d, want %d", token, w.Code, want)
		}
		if w.Header().Get("X-Stamp") != "yes" {
			t.Errorf("with the token %q: the middleware did not run", token)
		}
	}
}
