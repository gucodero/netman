package catalog

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	const record = `{"id":".Symbol","kind":"type"}`
	if _, err := Load(strings.NewReader(record + "\n{")); err == nil || !strings.Contains(err.Error(), "catalog line 2") {
		t.Fatalf("invalid JSON: %v", err)
	}
	doc := strings.Repeat("A", 100_000)
	pieces, err := Load(strings.NewReader(record + "\n" + `{"id":".Other","kind":"type","doc":"` + doc + `"}`))
	if err != nil || len(pieces) != 2 || pieces[1].Doc != doc {
		t.Fatalf("long unterminated record: got %d pieces, err %v", len(pieces), err)
	}
}

func TestRelationsUseFirstLocation(t *testing.T) {
	pieces := New(map[string]*Piece{
		".A": {ID: ".A", Uses: []Relation{
			{ID: ".B", Evidence: "call", At: "last.go:1"},
			{ID: ".B", Evidence: "call", At: "first.go:10"},
			{ID: ".B", Evidence: "call", At: "first.go:9"},
			{ID: ".B", Evidence: "injection"},
		}},
		".B": {ID: ".B"},
	})
	if uses, inverse := pieces[0].Uses, pieces[1].UsedBy; len(uses) != 2 || len(inverse) != 2 ||
		uses[0] != (Relation{ID: ".B", Evidence: "call", At: "first.go:9"}) ||
		inverse[0] != (Relation{ID: ".A", Evidence: "call", At: "first.go:9"}) {
		t.Fatalf("uses = %+v, usedBy = %+v", uses, inverse)
	}
}

func TestMarkdown(t *testing.T) {
	got := string(Catalog{{ID: ".Symbol", Kind: "type", Doc: "1. Item\n\n# Heading\n~~~\n<a> [link](url)"}}.Markdown())
	for _, want := range []string{"## `.Symbol`", "1\\. Item # Heading \\~\\~\\~ \\<a\\> \\[link\\](url)"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
