package analysis

import (
	"os"
	"strings"
	"testing"
)

// TestVocabulary checks that each directive is declared once, with a place,
// and that the README documents it.
func TestVocabulary(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for _, v := range vocabulary {
		if seen[v.name] {
			t.Errorf("//netman:%s is declared twice", v.name)
		}
		seen[v.name] = true
		if v.place == 0 || v.place&^(onMethod|onType|onMain) != 0 {
			t.Errorf("//netman:%s has no place, or one that is not in places", v.name)
		}
		if v.verb != "" && !goes(v.name, onMethod) {
			t.Errorf("//netman:%s: a directive of route goes above a method", v.name)
		}
		if !strings.Contains(string(readme), "//netman:"+v.name) && !strings.Contains(string(readme), "`"+v.name+"`") {
			t.Errorf("the README does not document //netman:%s", v.name)
		}
	}
	var all place
	for _, p := range places {
		all |= p.place
	}
	if all != onMethod|onType|onMain {
		t.Errorf("places does not name every place")
	}
	if got := routeNames(); got != "get, post, put, patch or delete" {
		t.Errorf("routeNames() = %q", got)
	}
}

func TestList(t *testing.T) {
	for _, c := range []struct {
		items []string
		want  string
	}{
		{nil, ""},
		{[]string{"a"}, "a"},
		{[]string{"a", "b"}, "a and b"},
		{[]string{"a", "b", "c"}, "a, b and c"},
	} {
		if got := list(c.items, "and"); got != c.want {
			t.Errorf("list(%v) = %q, want %q", c.items, got, c.want)
		}
	}
}
