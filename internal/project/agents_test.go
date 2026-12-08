package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/testmod"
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

// TestAgentsExamples checks that the complete Go examples can replace
// their corresponding files in a new application and still generate.
func TestAgentsExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators on the examples")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	if err := Init(t.Context(), Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	files := []string{"data/greeting_repository.go", "usecase/greet.go", "api/hello_controller.go"}
	blocks := goBlocks(string(md))
	if len(blocks) != len(files) {
		t.Fatalf("AGENTS.md has %d Go blocks, want %d", len(blocks), len(files))
	}
	overlay := make(map[string][]byte)
	for i, file := range files {
		overlay[filepath.Join(dir, "internal", "hello", filepath.FromSlash(file))] = []byte(blocks[i])
	}
	res, err := gen.Run(t.Context(), gen.Config{Dir: dir, Patterns: []string{"./..."}, Overlay: overlay})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != "NM603" ||
		!strings.Contains(res.Diagnostics[0].Message, `structs: "*MCP"`) {
		t.Fatalf("the examples of AGENTS.md do not generate:\n%s", res.Diagnostics.Format(dir))
	}
	routes := res.Program.Routes
	if len(routes) != 1 || routes[0].Method != "GET" || routes[0].Pattern != "/hello/{name}" || routes[0].Status != 200 {
		t.Errorf("routes of the examples: %+v", routes)
	}
}
