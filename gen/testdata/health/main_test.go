package main

import (
	"strings"
	"testing"
)

func TestHealth(t *testing.T) {
	c := newNetmanClient()
	got, err := c.HealthControllerGet(struct{}{})
	if err != nil || got["status"] != "ok" {
		t.Errorf("%v, %v", got, err)
	}
	if ready, err := c.HealthControllerReady(struct{}{}); err != nil || !ready {
		t.Errorf("%v, %v", ready, err)
	}
	if !strings.Contains(spec(), `"/health"`) {
		t.Errorf("the spec has no /health: %.80s", spec())
	}
}
