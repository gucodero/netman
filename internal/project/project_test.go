package project

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/testmod"
)

func TestInit(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	var log bytes.Buffer
	if err := Init(context.Background(), Options{Dir: dir, Log: &log}); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	for _, f := range append(Files(), "netman_gen.go", "netman_gen_test.go", "openapi.json", "newman_gen.go", "hello/newman_structs_gen.go", "hello/tagman_gen.go") {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	// What the README and AGENTS.md say to run next: the generator through
	// `go run`, which needs in go.sum the modules that only it imports.
	for _, args := range [][]string{
		{"generate", "./..."},
		{"run", Tool, "-check", "./..."},
		{"mod", "tidy", "-diff"},
		{"test", "./..."},
	} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md")); !bytes.HasPrefix(b, []byte("# app\n")) {
		t.Errorf("AGENTS.md: %.40q", b)
	}

	// A second time, it writes nothing.
	err := Init(context.Background(), Options{Dir: dir})
	if err == nil || !strings.Contains(err.Error(), "already has AGENTS.md, hello/hello.go, main.go") {
		t.Errorf("second init: %v", err)
	}
}

func TestInitModule(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOFLAGS", "")
	err := Init(context.Background(), Options{Dir: filepath.Join(dir, "app")})
	if err == nil || !strings.Contains(err.Error(), "give the module path") {
		t.Errorf("without a module: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Init(context.Background(), Options{Dir: dir, Module: "example.com/b"}); err == nil || !strings.Contains(err.Error(), "not example.com/b") {
		t.Errorf("another module: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "main.go")); err == nil {
		t.Error("main.go written after an error")
	}
}
