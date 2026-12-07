package netman

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// TestDependencies checks what the README says of the runtime: it imports
// only the standard library and the runtime of tagman, so the dependencies
// of the generator do not reach the binary of an application.
func TestDependencies(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v\n%s", err, out)
	}
	const self, tagman = "github.com/gucodero/netman", "github.com/gucodero/tagman"
	for _, pkg := range strings.Fields(string(out)) {
		if pkg != self && pkg != self+"/internal/dispatch" && pkg != tagman && !strings.HasPrefix(pkg, tagman+"/") {
			t.Errorf("the runtime imports %s: it may only import the standard library and tagman", pkg)
		}
	}
}

// TestGoVersion checks that the README names the Go version of go.mod.
func TestGoVersion(t *testing.T) {
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^go (\d+\.\d+)`).FindSubmatch(mod)
	if m == nil {
		t.Fatal("go.mod has no go directive")
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Go " + string(m[1]) + " o superior"; !strings.Contains(string(readme), want) {
		t.Errorf("the README does not say %q, the version of go.mod", want)
	}
}
