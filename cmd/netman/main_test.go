package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

// TestCheckJSON runs -check -json on the example, which is up to date, and
// on a fixture with errors.
func TestCheckJSON(t *testing.T) {
	chdir(t, filepath.Join("..", "..", "examples", "basic"))
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-check", "-json", "./..."}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s%s", code, stdout.String(), stderr.String())
	}
	var out jsonOutcome
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || !out.OK || out.Version != 1 || len(out.Files) != 6 {
		t.Errorf("%v: %s", err, stdout.String())
	}

	chdir(t, filepath.Join("..", "..", "gen", "testdata", "guards"))
	stdout.Reset()
	if code := run([]string{"-json", "./..."}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || out.OK || !strings.Contains(stdout.String(), `"code": "NT301"`) {
		t.Errorf("%v: %s", err, stdout.String())
	}
}

// TestInspect checks that -inspect describes the routes.
func TestInspect(t *testing.T) {
	chdir(t, filepath.Join("..", "..", "examples", "basic"))
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-inspect", "-check", "./..."}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var out jsonOutcome
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || out.Program == nil || len(out.Program.Routes) != 4 ||
		out.Program.Routes[0].Client != "netmanClient.UsersControllerGet" || out.Program.Newman == nil || out.Program.Tagman == nil {
		t.Errorf("%v: %s", err, stdout.String())
	}
}

func TestExplain(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-explain", "nt201"}, &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "NT201 (error)") {
		t.Errorf("exit %d: %s%s", code, stdout.String(), stderr.String())
	}
	if code := run([]string{"-explain", "NM401"}, &stdout, &stderr); code != 2 {
		t.Errorf("exit %d for a code of newman", code)
	}
}

// TestInitCommand checks the arguments of netman init; internal/project
// tests what it writes.
func TestInitCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", "a", "b"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "usage: netman init") {
		t.Errorf("two modules: %d %s", code, stderr.String())
	}
	stderr.Reset()
	dir := t.TempDir()
	t.Setenv("GOFLAGS", "")
	if code := run([]string{"init", "-dir", dir}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "give the module path") {
		t.Errorf("without go.mod: %d %s", code, stderr.String())
	}
}
