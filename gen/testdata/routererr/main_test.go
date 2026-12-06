package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gucodero/netman"
)

func TestRouterError(t *testing.T) {
	if _, err := netmanRouter(); err == nil || !strings.Contains(err.Error(), "middleware BrokenMiddleware: ") || !strings.Contains(err.Error(), "no config") {
		t.Errorf("netmanRouter: %v", err)
	}
	if code := serve(); code != 1 {
		t.Errorf("serve: %d", code)
	}
	w := httptest.NewRecorder()
	netman.Handler(netman.Config{}, netmanHandler()).ServeHTTP(w, httptest.NewRequest("GET", "/a", nil))
	if w.Code != 500 {
		t.Errorf("netmanHandler: %d %s", w.Code, w.Body)
	}
	defer func() {
		if v := recover(); v == nil || !strings.Contains(v.(string), "no config") {
			t.Errorf("newNetmanClient: %v", v)
		}
	}()
	newNetmanClient()
}
