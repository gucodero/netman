// Package testmod prepares modules for the tests that build applications.
package testmod

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Prepare writes in dir a go.mod that requires netman from this repository,
// and newman and tagman from the module cache, so that Init and the go
// command work offline. It sets GOFLAGS, GOPROXY and GOWORK for the test.
func Prepare(t testing.TB, dir string) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	repo := filepath.Join(filepath.Dir(file), "..", "..")
	gomod, err := os.ReadFile(filepath.Join(repo, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	var req []string
	for _, line := range strings.Split(string(gomod), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && (f[0] == "github.com/gucodero/newman" || f[0] == "github.com/gucodero/tagman") {
			req = append(req, f[0]+" "+f[1])
		}
	}
	mod := "module example.com/app\n\ngo 1.26.0\n\nrequire (\n\tgithub.com/gucodero/netman v0.0.0\n\t" + strings.Join(req, "\n\t") +
		"\n)\n\nreplace github.com/gucodero/netman => " + repo + "\n"
	sum, err := os.ReadFile(filepath.Join(repo, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.sum"), sum, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOWORK", "off")
}
