package analysis

import (
	"slices"
	"testing"
)

// TestWildcards checks the one reading of a pattern of net/http, which the
// analysis, the client of the tests and openapi.json share.
func TestWildcards(t *testing.T) {
	for pattern, want := range map[string][]Wildcard{
		"/users":           nil,
		"/users/{id}":      {{Start: 7, End: 11, Name: "id"}},
		"/files/{path...}": {{Start: 7, End: 16, Name: "path", Multi: true}},
		"/items/{id}/{$}":  {{Start: 7, End: 11, Name: "id"}, {Start: 12, End: 15, Anchor: true}},
		"/{$}":             {{Start: 1, End: 4, Anchor: true}},
		"/orgs/{org}/users/{id}": {
			{Start: 6, End: 11, Name: "org"},
			{Start: 18, End: 22, Name: "id"},
		},
	} {
		got := Wildcards(pattern)
		if !slices.Equal(got, want) {
			t.Errorf("Wildcards(%q) = %+v, want %+v", pattern, got, want)
		}
		for _, w := range got {
			if text := pattern[w.Start:w.End]; text[0] != '{' || text[len(text)-1] != '}' {
				t.Errorf("Wildcards(%q): %q is not a wildcard", pattern, text)
			}
		}
	}
}
