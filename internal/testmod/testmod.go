// Package testmod prepares modules for the tests that build applications.
package testmod

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	netman = "github.com/gucodero/netman"
	newman = "github.com/gucodero/newman"
	tagman = "github.com/gucodero/tagman"
)

// Prepare writes in dir a go.mod that requires netman from this repository,
// and newman and tagman as the go.mod of this repository has them: in its
// versions, from the module cache, or from where it replaces them. So Init
// and the go command need no network when the module cache has what they
// ask for. It writes no go.sum and clears GOFLAGS, as in the module of a
// user: what the test runs must leave go.sum complete. It sets GOSUMDB and
// GOWORK for the test, and leaves GOPROXY: the `go mod tidy` of Init also
// loads the tests of what the generator imports, which a clean module cache
// does not have.
func Prepare(t testing.TB, dir string) {
	t.Helper()
	repo, err := root()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", "mod", "edit", "-json", filepath.Join(repo, "go.mod")).Output()
	if err != nil {
		t.Fatalf("go mod edit -json: %v", err)
	}
	var m goMod
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	mod, err := appMod(repo, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOSUMDB", "off") // the sums come from the module cache
	t.Setenv("GOWORK", "off")
}

// root returns the root of this repository: the directory above the one of
// the test, which the go command runs in the directory of its package, that
// has the go.mod of netman. The path of this file would not do: a test
// built with -trimpath does not have it.
func root() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		gomod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil && strings.HasPrefix(string(gomod), "module "+netman+"\n") {
			return dir, nil
		}
		if dir == filepath.Dir(dir) {
			return "", fmt.Errorf("testmod: %s is not in the repository of netman", wd)
		}
	}
}

// goMod is what `go mod edit -json` prints of a go.mod, of what appMod
// reads.
type goMod struct {
	Go      string
	Require []modVersion
	Replace []struct{ Old, New modVersion }
}

type modVersion struct{ Path, Version string }

// appMod returns the go.mod of the application of a test, from the go.mod
// of this repository, which is in the directory repo: the same version of
// Go, netman replaced with repo, newman and tagman in the versions that
// netman requires, and what replaces them, if something does. A directory
// that replaces one is relative to repo, and the application is elsewhere:
// it goes as an absolute path.
func appMod(repo string, m goMod) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "module example.com/app\n\ngo %s\n\nrequire (\n\t%s v0.0.0\n", m.Go, netman)
	found := 0
	for _, r := range m.Require {
		if r.Path == newman || r.Path == tagman {
			fmt.Fprintf(&b, "\t%s %s\n", r.Path, r.Version)
			found++
		}
	}
	if m.Go == "" || found != 2 {
		return "", errors.New("testmod: the go.mod of netman has no version of Go, or does not require newman and tagman")
	}
	fmt.Fprintf(&b, ")\n\nreplace %s => %s\n", netman, strconv.Quote(repo))
	for _, r := range m.Replace {
		if r.Old.Path != newman && r.Old.Path != tagman {
			continue
		}
		to := r.New.Path
		if r.New.Version == "" && !filepath.IsAbs(to) {
			to = filepath.Join(repo, to)
		}
		fmt.Fprintf(&b, "replace %s => %s\n", strings.TrimSpace(r.Old.Path+" "+r.Old.Version), strings.TrimSpace(strconv.Quote(to)+" "+r.New.Version))
	}
	return b.String(), nil
}
