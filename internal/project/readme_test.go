package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/netman/gen"
)

// readmeSection returns the text of the README under heading, up to the
// next heading of its level.
func readmeSection(t *testing.T, heading string) string {
	t.Helper()
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(data), "\n"+heading+"\n")
	if !ok {
		t.Fatalf("the README has no heading %q", heading)
	}
	level, _, _ := strings.Cut(heading, " ")
	section, _, _ := strings.Cut(rest, "\n"+level+" ")
	return section
}

// readmeRules returns the newman.yaml that the README shows.
func readmeRules(t *testing.T) string {
	t.Helper()
	_, rest, ok := strings.Cut(readmeSection(t, "### newman.yaml"), "```yaml\n")
	rules, _, ok2 := strings.Cut(rest, "```")
	if !ok || !ok2 {
		t.Fatal("the section newman.yaml of the README has no yaml block")
	}
	return rules
}

// TestREADMERules checks that the newman.yaml of the README is the one that
// netman init writes with every rule on: init comments out the rules that
// match no type of the new application, and the README shows them all. A
// suffix added to one of them goes in the other.
func TestREADMERules(t *testing.T) {
	data, err := templates.ReadFile("template/newman.yaml.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var written strings.Builder
	for line := range strings.Lines(string(data)) {
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		rest, commented := strings.CutPrefix(line[len(indent):], "# ")
		switch {
		case !strings.HasPrefix(line[len(indent):], "#"):
			written.WriteString(line)
		case commented && (strings.HasPrefix(rest, "- ") || strings.HasPrefix(rest, "  ")):
			written.WriteString(indent + rest) // a rule that is commented out
		}
	}
	if got := readmeRules(t); got != written.String() {
		t.Errorf("the newman.yaml of the README is not the one of netman init; it has:\n%s\nand init writes:\n%s", got, written.String())
	}
}

// TestREADMEExample checks that the first example of the README generates
// with the newman.yaml of the README: someone who writes an application by
// hand copies both. The fixture testdata/readme declares the types that the
// example names, and its newman.yaml is a copy, because newman reads it
// from the disk.
func TestREADMEExample(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators on the example of the README")
	}
	blocks := goBlocks(readmeSection(t, "## Cómo se ve"))
	if len(blocks) != 2 {
		t.Fatalf("the example of the README has %d go blocks, want the package of the controller and the one of main", len(blocks))
	}
	// The example leaves out the imports and the bodies.
	imports := func(src, pkg string, paths ...string) string {
		clause := "package " + pkg + "\n"
		if strings.Count(src, clause) != 1 {
			t.Fatalf("the block has no %q:\n%s", strings.TrimSpace(clause), src)
		}
		decl := clause
		for _, p := range paths {
			decl += "\nimport \"" + p + "\""
		}
		return strings.Replace(src, clause, decl+"\n", 1)
	}
	users := imports(blocks[0], "users", "context")
	users = strings.ReplaceAll(users, "{ ... }", "{ panic(\"an example\") }")
	main := imports(blocks[1], "main", "context", "net/http", "github.com/gucodero/netman")

	dir, err := filepath.Abs(filepath.Join("testdata", "readme"))
	if err != nil {
		t.Fatal(err)
	}
	rules, err := os.ReadFile(filepath.Join(dir, "newman.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if want := readmeRules(t); string(rules) != want {
		t.Fatalf("testdata/readme/newman.yaml is not the newman.yaml of the README; copy it:\n%s", want)
	}

	res, err := gen.Run(context.Background(), gen.Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		filepath.Join(dir, "main.go"):             []byte(main),
		filepath.Join(dir, "users", "example.go"): []byte(users),
	}})
	if err != nil {
		t.Fatal(err)
	}
	// The example has no repository and no middleware: newman warns about
	// their rules, and nothing else is wrong.
	for _, d := range res.Diagnostics {
		if d.Code != "NM603" {
			t.Errorf("the example of the README does not generate:\n%s\n\n%s", res.Diagnostics.Format(dir), users)
			break
		}
	}
	if !res.OK() {
		t.FailNow()
	}
	var got []string
	for _, r := range res.Program.Routes {
		got = append(got, r.Method+" "+r.Pattern)
	}
	if want := "GET /users/{id}, POST /users"; strings.Join(got, ", ") != want {
		t.Errorf("routes of the example: %v, want %s", got, want)
	}
}
