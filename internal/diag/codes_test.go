package diag

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestREADME checks that the table of codes in the README is up to date,
// that the README has the heading that DocURL points at, and that the
// paragraph after the table names the warnings.
func TestREADME(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok1 := strings.Cut(string(data), "<!-- diagnostics:begin -->\n")
	table, after, ok2 := strings.Cut(rest, "<!-- diagnostics:end -->\n")
	if !ok1 || !ok2 {
		t.Fatal("README has no diagnostics table markers")
	}
	var want strings.Builder
	want.WriteString("| Código | Qué pasa | Severidad |\n|---|---|---|\n")
	for _, i := range Codes() {
		severity := "error"
		switch {
		case i.Severity == Retired:
			severity = "retirado"
		case i.Severity == Warning:
			severity = "aviso"
		}
		fmt.Fprintf(&want, "| %s | %s | %s |\n", i.Code, i.Title, severity)
	}
	if table != want.String() {
		t.Errorf("README diagnostics table is out of date; want:\n%s", want.String())
	}

	// GitHub makes the anchor of a heading from its text in lower case.
	_, anchor, _ := strings.Cut(DocURL, "#")
	if !strings.Contains(strings.ToLower(string(data)), "\n## "+anchor+"\n") {
		t.Errorf("README has no heading for #%s, where DocURL points", anchor)
	}

	named, _, ok := strings.Cut(strings.TrimLeft(after, "\n"), " son avisos")
	if !ok || strings.Contains(named, "\n") {
		t.Fatal("the paragraph after the diagnostics table of the README does not start with the warnings: \"NT006, ... son avisos\"")
	}
	for _, i := range Codes() {
		if strings.Contains(named, string(i.Code)) != (i.Severity == Warning) {
			t.Errorf("%s is a %s, and the paragraph after the diagnostics table of the README, which names the warnings, says otherwise: %q", i.Code, i.Severity, named)
		}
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

// noFixture are the codes that no fixture of gen reports, and why.
var noFixture = map[Code]string{
	NoPackages:  "tagman loads the packages first and reports the patterns without packages; see TestNoPackages of gen and TestLoadErrors of internal/analysis",
	Internal:    "it reports a bug of netman, and none is known",
	NotAnalyzed: "a fixture is one directory analyzed with ./..., and the package left out is outside it or needs other patterns; see TestUnanalyzed of gen",
}

// TestEveryCodeHasFixture checks that each code is in the diagnostics.golden
// of a fixture of gen, so that a test fixes when netman reports it and with
// which message.
func TestEveryCodeHasFixture(t *testing.T) {
	goldens, err := filepath.Glob("../../gen/testdata/*/diagnostics.golden")
	if err != nil || len(goldens) == 0 {
		t.Fatalf("no diagnostics.golden in gen/testdata: %v", err)
	}
	var all strings.Builder
	for _, g := range goldens {
		data, err := os.ReadFile(g)
		if err != nil {
			t.Fatal(err)
		}
		all.Write(data)
	}
	for _, i := range Codes() {
		found := strings.Contains(all.String(), "("+string(i.Code)+")")
		_, excused := noFixture[i.Code]
		switch {
		case i.Severity == Retired:
			if found {
				t.Errorf("a fixture reports retired code %s", i.Code)
			}
		case !found && !excused:
			t.Errorf("no fixture of gen/testdata reports %s; add a case to one, or say why not in noFixture", i.Code)
		case found && excused:
			t.Errorf("a fixture reports %s; remove it from noFixture", i.Code)
		}
	}
}
