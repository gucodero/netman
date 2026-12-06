package main

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gucodero/netman"
)

func TestBodyValidate(t *testing.T) {
	h := netman.Handler(netman.Config{}, netmanHandler())
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/items", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := post(`{"name":"ana"}`); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"name":"ana"}` {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	// The error of the Validate of Body is placed in the body.
	if w := post(`{"name":""}`); w.Code != 422 || !strings.Contains(w.Body.String(), `"in":"body","pointer":"#/name","rule":"required"`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}

	// The error of a parameter has its name in the request, not the one of
	// its json tag.
	_, err := newNetmanClient().ItemsControllerSearch(SearchIn{})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != 422 || len(p.Errors) != 1 || p.Errors[0].In != "query" || p.Errors[0].Name != "q" {
		t.Errorf("%+v", err)
	}
	if got, err := newNetmanClient().ItemsControllerSearch(SearchIn{Query: "x"}); err != nil || got != "x" {
		t.Errorf("%q, %v", got, err)
	}
}
