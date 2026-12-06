package project

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"text/template"

	"github.com/gucodero/netman/gen"
)

// goBlocks returns the code of the ```go blocks of a Markdown text, without
// the indentation of their fences.
func goBlocks(md string) []string {
	var out []string
	var block []string
	indent, in := "", false
	for _, line := range strings.Split(md, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case !in && trimmed == "```go":
			indent, in, block = line[:len(line)-len(trimmed)], true, nil
		case in && trimmed == "```":
			in = false
			out = append(out, strings.Join(block, "\n")+"\n")
		case in:
			block = append(block, strings.TrimPrefix(line, indent))
		}
	}
	return out
}

// TestAgentsExamples checks that the Go code that AGENTS.md shows generates
// as it is written: an agent copies it literally. The fixture
// testdata/agents declares the types that the examples name, and a
// signature without a body gets one.
func TestAgentsExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators on the examples")
	}
	tmpl, err := template.ParseFS(templates, "template/AGENTS.md.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var md bytes.Buffer
	if err := tmpl.Execute(&md, struct{ Module, Name string }{"example.com/app", "app"}); err != nil {
		t.Fatal(err)
	}
	blocks := goBlocks(md.String())
	if len(blocks) == 0 {
		t.Fatal("AGENTS.md has no go block")
	}
	src := "package users\n\nimport \"context\"\n\n"
	for _, b := range blocks {
		b = strings.TrimRight(b, "\n")
		if !strings.HasSuffix(b, "}") {
			b += " {\n\tpanic(\"an example\")\n}"
		}
		src += b + "\n\n"
	}

	dir, err := filepath.Abs(filepath.Join("testdata", "agents"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := gen.Run(context.Background(), gen.Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		filepath.Join(dir, "users", "examples.go"): []byte(src),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) > 0 {
		t.Fatalf("the examples of AGENTS.md do not generate:\n%s\n\n%s", res.Diagnostics.Format(dir), src)
	}
	// The directives of the example are read, not skipped.
	routes := res.Program.Routes
	if len(routes) != 1 || routes[0].Method != "GET" || routes[0].Pattern != "/users/{id}" || routes[0].Status != 200 || len(routes[0].Guards) != 1 {
		t.Errorf("routes of the examples: %+v", routes)
	}
}
