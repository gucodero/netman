package openapi

import (
	"encoding/json"
	"testing"
)

// TestIsGenerated checks which files have the mark of netman: gen replaces
// those, and takes any other openapi.json as one of the application.
func TestIsGenerated(t *testing.T) {
	marked, err := json.Marshal(object{"openapi": "3.1.0", generatorKey: generatorName})
	if err != nil {
		t.Fatal(err)
	}
	for src, want := range map[string]bool{
		string(marked):                           true,
		`{"x-generator": "netman", "paths": {}}`: true,
		`{"openapi": "3.1.0", "paths": {}}`:      false, // written by hand, or by netman v0.3.0
		`{"x-generator": "another"}`:             false,
		`{"info": {"x-generator": "netman"}}`:    false,
		`{"x-generator": ["netman"]}`:            false,
		`["x-generator", "netman"]`:              false,
		`{"x-generator": "netman"`:               false,
		``:                                       false,
	} {
		if got := IsGenerated([]byte(src)); got != want {
			t.Errorf("IsGenerated(%s) = %v, want %v", src, got, want)
		}
	}
}
