package testmod

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRoot checks that the repository is found from the directory of the
// test, which is all that a test built with -trimpath knows of it.
func TestRoot(t *testing.T) {
	repo, err := root()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "internal", "testmod", "testmod.go")); err != nil {
		t.Errorf("root() = %s, which is not this repository: %v", repo, err)
	}
	t.Chdir(t.TempDir())
	if _, err := root(); err == nil || !strings.Contains(err.Error(), "not in the repository of netman") {
		t.Errorf("outside the repository: %v", err)
	}
}

// TestAppMod checks the go.mod of the application of a test: the go
// command reads it, also when the repository is in a path with a space,
// and what replaces newman or tagman in the go.mod of netman replaces it
// in the application too, from wherever it is.
func TestAppMod(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "my repos", "netman")
	requires := []modVersion{{newman, "v0.6.0"}, {tagman, "v0.2.0"}, {"golang.org/x/tools", "v0.53.0"}}
	type replace = struct{ Old, New modVersion }
	read := func(m goMod) goMod {
		t.Helper()
		mod, err := appMod(repo, m)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "go.mod")
		if err := os.WriteFile(file, []byte(mod), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("go", "mod", "edit", "-json", file).Output()
		if err != nil {
			t.Fatalf("the go command does not read the go.mod: %v\n%s", err, mod)
		}
		var got goMod
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	got := read(goMod{Go: "1.26.0", Require: requires})
	want := []modVersion{{netman, "v0.0.0"}, {newman, "v0.6.0"}, {tagman, "v0.2.0"}}
	if got.Go != "1.26.0" || len(got.Require) != 3 || got.Require[0] != want[0] || got.Require[1] != want[1] || got.Require[2] != want[2] {
		t.Errorf("go %s and requires %v, want go 1.26.0 and %v", got.Go, got.Require, want)
	}
	if len(got.Replace) != 1 || got.Replace[0] != (replace{modVersion{Path: netman}, modVersion{Path: repo}}) {
		t.Errorf("replaces %v, want netman with %s", got.Replace, repo)
	}

	// A directory, a directory for one version, and another module.
	got = read(goMod{Go: "1.27.0", Require: requires, Replace: []replace{
		{modVersion{Path: newman}, modVersion{Path: "../newman"}},
		{modVersion{tagman, "v0.2.0"}, modVersion{"example.com/fork/tagman", "v0.2.1"}},
		{modVersion{Path: "golang.org/x/tools"}, modVersion{Path: "../tools"}},
	}})
	wantReplace := []replace{
		{modVersion{Path: netman}, modVersion{Path: repo}},
		{modVersion{Path: newman}, modVersion{Path: filepath.Join(filepath.Dir(repo), "newman")}},
		{modVersion{tagman, "v0.2.0"}, modVersion{"example.com/fork/tagman", "v0.2.1"}},
	}
	if got.Go != "1.27.0" || len(got.Replace) != len(wantReplace) {
		t.Fatalf("go %s and replaces %v, want go 1.27.0 and %v", got.Go, got.Replace, wantReplace)
	}
	for i, w := range wantReplace {
		if got.Replace[i] != w {
			t.Errorf("replace %d is %v, want %v", i, got.Replace[i], w)
		}
	}

	if _, err := appMod(repo, goMod{Go: "1.26.0", Require: requires[:1]}); err == nil {
		t.Error("a go.mod that does not require tagman made a go.mod")
	}
}
