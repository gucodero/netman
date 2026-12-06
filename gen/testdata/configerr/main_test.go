package main

import (
	"strings"
	"testing"
)

func TestConfigError(t *testing.T) {
	if code := serve(); code != 1 {
		t.Errorf("serve: %d", code)
	}
	defer func() {
		if v := recover(); v == nil || !strings.Contains(v.(string), "configuring the server: no port") {
			t.Errorf("newNetmanClient: %v", v)
		}
	}()
	newNetmanClient()
}
