package analysis

import (
	"os"
	"strings"
	"testing"
)

// TestREADMEPlaces checks that the table of directives of the README puts
// each directive where the vocabulary does: the column "Va sobre" of its row
// names a method, the type of a controller or the package of main. The
// directives of route share the row of //netman:get.
func TestREADMEPlaces(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	words := []struct {
		place place
		word  string
	}{{onMethod, "método"}, {onType, "tipo"}, {onMain, "`main`"}}
	for _, v := range vocabulary {
		row := v.name
		if v.verb != "" {
			row = "get"
		}
		var cells []string
		for line := range strings.SplitSeq(string(readme), "\n") {
			if strings.HasPrefix(line, "| `//netman:"+row+" ") {
				cells = strings.Split(line, "|")
			}
		}
		if len(cells) != 5 {
			t.Errorf("the table of directives of the README has no row of three columns for //netman:%s", v.name)
			continue
		}
		for _, w := range words {
			if got, want := strings.Contains(cells[2], w.word), goes(v.name, w.place); got != want {
				t.Errorf("//netman:%s: the README says that it goes above %q, and the vocabulary disagrees about %s", v.name, strings.TrimSpace(cells[2]), w.word)
			}
		}
	}
}
