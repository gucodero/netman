package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/testmod"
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

// TestREADMERules checks that the README shows the active init rules
// for the documented module.
func TestREADMERules(t *testing.T) {
	data, err := renderInit("newman.yaml", "example.com/app")
	if err != nil {
		t.Fatal(err)
	}
	_, rules, _ := strings.Cut(string(data), "\n") // skip the schema comment
	if got := readmeRules(t); got != rules {
		t.Errorf("the newman.yaml of the README is not the one of netman init; it has:\n%s\nand init writes:\n%s", got, rules)
	}
}

// TestREADMEExample checks that the first example of the README generates
// with the newman.yaml of the README: someone who writes an application by
// hand copies both. The fixture testdata/readme declares the types that the
// example names. Write the README rules and its optional guard rule to disk
// for newman.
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
	users := imports(blocks[0], "api", "context", "example.com/app/internal/users/usecase")
	users = strings.ReplaceAll(users, "{ ... }", "{ panic(\"an example\") }")
	main := imports(blocks[1], "main", "github.com/gucodero/netman")

	dir := t.TempDir()
	testmod.Prepare(t, dir)
	if _, err := runGo(t.Context(), dir, "get", "-tool", Tool+"@v0.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(dir, os.DirFS("testdata/readme")); err != nil {
		t.Fatal(err)
	}
	rules := readmeRules(t) + "  - structs: \"*Guard\"\n    lifetime: auto\n"
	if err := os.WriteFile(filepath.Join(dir, "newman.yaml"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := gen.Run(context.Background(), gen.Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		filepath.Join(dir, "cmd", "server", "main.go"):               []byte(main),
		filepath.Join(dir, "internal", "users", "api", "example.go"): []byte(users),
	}})
	if err != nil {
		t.Fatal(err)
	}
	// This example has no repositories or data sources.
	const wantDiagnostics = `newman.yaml:12:5: newman: warning: rule structs: "*Repository" of newman.yaml matches no type of the scanned packages (NM603)
newman.yaml:15:5: newman: warning: rule structs: "*DataSource" of newman.yaml matches no type of the scanned packages (NM603)`
	if got := res.Diagnostics.Format(dir); got != wantDiagnostics {
		t.Fatalf("diagnostics of the README example:\n%s\nwant:\n%s", got, wantDiagnostics)
	}
	var got []string
	for _, r := range res.Program.Routes {
		got = append(got, r.Method+" "+r.Pattern)
	}
	if want := "GET /users/{id}, POST /users"; strings.Join(got, ", ") != want {
		t.Errorf("routes of the example: %v, want %s", got, want)
	}
}
