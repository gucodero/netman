package analysis

import (
	"os"
	"regexp"
	"slices"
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
	}
	for _, name := range undocumented(string(readme)) {
		t.Errorf("the README does not document //netman:%s", name)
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

// undocumented returns the directives that readme does not document. The
// README writes each one as //netman:name, but for those of route, which it
// lists by name in the row of //netman:get of the table of directives. A
// bare `name` does not count anywhere else: `status` and `version` are also
// fields of the output of -json.
func undocumented(readme string) []string {
	var routes string
	for line := range strings.SplitSeq(readme, "\n") {
		if strings.HasPrefix(line, "| `//netman:get ") {
			routes = line
		}
	}
	var out []string
	for _, v := range vocabulary {
		documented := regexp.MustCompile(`//netman:` + regexp.QuoteMeta(v.name) + `\b`).MatchString(readme)
		if v.verb != "" {
			documented = strings.Contains(routes, "`"+v.name+"`")
		}
		if !documented {
			out = append(out, v.name)
		}
	}
	return out
}

// TestUndocumented checks that TestVocabulary notices a directive that the
// README does not document, though it has the name for something else.
func TestUndocumented(t *testing.T) {
	const documented = "| `//netman:get /users/{id}` | ruta del handler: `get`, `post`, `put`, `patch` o `delete` |\n" +
		"| `//netman:status 201` | status |\n" +
		"`//netman:use`, `//netman:prefix /users`\n" +
		"//netman:title Users API\n//netman:version 1.2.0\n//netman:openapi /openapi.json\n//netman:mcp /mcp\n//netman:tool readonly\n//netman:resource shop://orders\n//netman:prompt preview\n"
	for _, c := range []struct {
		name, readme string
		want         []string
	}{
		{"every directive", documented, nil},
		{"fields of the output of -json", strings.NewReplacer("//netman:status 201", "`status`", "//netman:version 1.2.0", "`version`").Replace(documented),
			[]string{"status", "version"}},
		{"a route named outside its row", strings.Replace(documented, "`put`, `patch` o", "o", 1) + "`put` and `patch` are methods of HTTP\n//netman:put /users\n",
			[]string{"put", "patch"}},
		{"no row of routes", "`get`, `post`, `put`, `patch` o `delete`\n" + strings.Replace(documented, "| `//netman:get", "//netman:get", 1),
			[]string{"get", "post", "put", "patch", "delete"}},
		{"a longer name", strings.Replace(documented, "//netman:title Users API", "//netman:titles", 1), []string{"title"}},
	} {
		if got := undocumented(c.readme); !slices.Equal(got, c.want) {
			t.Errorf("%s: undocumented = %v, want %v", c.name, got, c.want)
		}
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
