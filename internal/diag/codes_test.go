package diag

import (
	"os"
	"strings"
	"testing"
)

// TestREADME checks that the table of codes in the README is up to date.
func TestREADME(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok1 := strings.Cut(string(data), "<!-- diagnostics:begin -->\n")
	table, _, ok2 := strings.Cut(rest, "<!-- diagnostics:end -->")
	if !ok1 || !ok2 {
		t.Fatal("README has no diagnostics table markers")
	}
	if table != Table() {
		t.Errorf("README diagnostics table is out of date; want:\n%s", Table())
	}
}

func TestCodesUnique(t *testing.T) {
	seen := make(map[Code]bool)
	for _, i := range Codes() {
		if seen[i.Code] {
			t.Errorf("code %s registered twice", i.Code)
		}
		seen[i.Code] = true
	}
}
