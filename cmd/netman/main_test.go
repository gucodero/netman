package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/project"
	"github.com/gucodero/netman/internal/testmod"
)

// repo returns the path of a directory of this repository: the tests run
// in the directory of their package.
func repo(t *testing.T, elem ...string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join(append([]string{"..", ".."}, elem...)...))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// netman runs the command in dir and returns its exit status and what it
// printed.
func netman(dir string, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(dir, args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// TestCheckJSON runs -check -json on the example, which is up to date, and
// -json on a fixture with errors.
func TestCheckJSON(t *testing.T) {
	code, stdout, stderr := netman(repo(t, "examples", "basic"), "-check", "-json", "./...")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
	var out jsonOutcome
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || !out.OK || out.Version != 1 || len(out.Files) != 6 {
		t.Errorf("%v: %s", err, stdout)
	}
	checkJSONShape(t, stdout)

	code, stdout, stderr = netman(repo(t, "gen", "testdata", "guards"), "-json", "./...")
	if code != 1 || stderr != "" {
		t.Fatalf("exit %d, want 1: %s", code, stderr)
	}
	out = jsonOutcome{}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.OK || len(out.Files) != 0 || !strings.Contains(stdout, `"code": "NT301"`) {
		t.Errorf("%v: %s", err, stdout)
	}
	checkJSONShape(t, stdout)
}

// TestInspect checks that -inspect describes the routes.
func TestInspect(t *testing.T) {
	code, stdout, stderr := netman(repo(t, "examples", "basic"), "-inspect", "-check", "./...")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var out jsonOutcome
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.Program == nil || len(out.Program.Routes) != 4 ||
		out.Program.Routes[0].Client != "netmanClient.UsersControllerGet" || out.Program.Newman == nil || out.Program.Tagman == nil {
		t.Errorf("%v: %s", err, stdout)
	}
	checkJSONShape(t, stdout)
}

// TestGenerate follows the generated files of a new application through
// the command without -json: what it writes and removes, what -check finds
// and what each one prints.
func TestGenerate(t *testing.T) {
	if testing.Short() {
		t.Skip("generates the code of an application several times")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	if err := project.Init(context.Background(), project.Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	path := func(name string) string { return filepath.Join(dir, filepath.FromSlash(name)) }
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(path(name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(name string) bool {
		_, err := os.Stat(path(name))
		return err == nil
	}
	// The newman.yaml of netman init has rules for types that the
	// application does not have yet: each run warns about them, before
	// what it reports of the files.
	const warning = "newman.yaml:6:5: newman: warning: "
	expect := func(what string, wantCode int, wantReport string, args ...string) string {
		t.Helper()
		code, stdout, stderr := netman(dir, args...)
		warnings, report, _ := strings.Cut(stderr, "netman: ")
		if report != "" {
			report = "netman: " + report
		}
		if code != wantCode || report != wantReport || !strings.HasPrefix(warnings, warning) || !strings.HasSuffix(warnings, "(NM603)\n") {
			t.Fatalf("%s: netman %s exited with %d and printed\n%swant %d, the warnings of newman and\n%s", what, strings.Join(args, " "), code, stderr, wantCode, wantReport)
		}
		return stdout
	}

	// A missing file is written, and nothing else is reported.
	generated := read("netman_gen.go")
	if err := os.Remove(path("netman_gen.go")); err != nil {
		t.Fatal(err)
	}
	if out := expect("a missing file", 0, "netman: written netman_gen.go\n", "./..."); out != "" {
		t.Errorf("stdout of a run that writes: %s", out)
	}
	if read("netman_gen.go") != generated {
		t.Error("netman_gen.go is not what netman init generated")
	}
	expect("up to date", 0, "", "generate", "-check", "-tags", "one, two", "./...")

	// One file of each kind that -check reports: with other content,
	// missing, and one that is no longer generated, in another package.
	header, _, _ := strings.Cut(generated, "\n")
	spec, client := read("openapi.json"), read("netman_gen_test.go")
	write("openapi.json", "{}\n")
	if err := os.Remove(path("netman_gen_test.go")); err != nil {
		t.Fatal(err)
	}
	write("hello/netman_gen.go", header+"\n\npackage hello\n")
	stale := "netman: openapi.json is out-of-date; run go generate\n" +
		"netman: netman_gen_test.go is missing; run go generate\n" +
		"netman: " + filepath.FromSlash("hello/netman_gen.go") + " is stale; run go generate\n"
	expect("-check", 1, stale, "-check", "./...")

	// -dry-run prints the files and leaves the directory as it is.
	out := expect("-dry-run", 0, "", "-dry-run", "./...")
	for _, name := range []string{"netman_gen.go", "openapi.json", "netman_gen_test.go", "newman_gen.go", "hello/tagman_gen.go"} {
		if !strings.Contains(out, "// netman: "+path(name)+"\n\n") {
			t.Errorf("-dry-run does not print %s", name)
		}
	}
	if !strings.Contains(out, generated) || !strings.Contains(out, spec) || !strings.Contains(out, client) {
		t.Error("-dry-run does not print the sources of netman")
	}
	if strings.Contains(out, path("hello/netman_gen.go")) {
		t.Error("-dry-run prints a file that is not generated")
	}
	if read("openapi.json") != "{}\n" || exists("netman_gen_test.go") || !exists("hello/netman_gen.go") {
		t.Error("-dry-run changed the files")
	}
	expect("-check after -dry-run", 1, stale, "-check", "./...")

	// Without flags, it writes the two files and removes the third.
	expect("writing", 0, "netman: written openapi.json\nnetman: written netman_gen_test.go\nnetman: removed "+filepath.FromSlash("hello/netman_gen.go")+"\n", "./...")
	if read("openapi.json") != spec || read("netman_gen_test.go") != client || exists("hello/netman_gen.go") {
		t.Error("the files are not those of netman init")
	}

	// And then there is nothing to do: no file is written again.
	before, err := os.Stat(path("netman_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	code, out, stderr := netman(dir, "-json", "./...")
	if code != 0 || stderr != "" {
		t.Fatalf("a second time: exit %d: %s", code, stderr)
	}
	var res jsonOutcome
	if err := json.Unmarshal([]byte(out), &res); err != nil || !res.OK || len(res.Files) != 6 || len(res.Diagnostics) != 4 {
		t.Fatalf("%v: %s", err, out)
	}
	for _, d := range res.Diagnostics {
		if d.Severity != "warning" || d.Code != "NM603" {
			t.Errorf("diagnostic %v, want the warnings of newman", d)
		}
	}
	for _, f := range res.Files {
		if f.Status != "up-to-date" {
			t.Errorf("%s is %s after generating", f.File, f.Status)
		}
	}
	if after, err := os.Stat(path("netman_gen.go")); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("netman_gen.go was written again: %v", err)
	}
}

// TestDiagnosticsText checks that the errors of the code go to stderr with
// their codes, and that nothing is written.
func TestDiagnosticsText(t *testing.T) {
	dir := repo(t, "gen", "testdata", "guards")
	code, stdout, stderr := netman(dir, "./...")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "(NT301)") || strings.Contains(stderr, dir) {
		t.Errorf("exit %d, stdout %q, stderr:\n%s", code, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "netman_gen.go")); err == nil {
		t.Error("netman_gen.go written with errors")
	}
}

// TestFlags checks the flags that netman rejects before it runs.
func TestFlags(t *testing.T) {
	for _, c := range []struct {
		args   []string
		stderr string
	}{
		{[]string{"-dry-run", "-check"}, "-dry-run does not go with"},
		{[]string{"-dry-run", "-json"}, "-dry-run does not go with"},
		{[]string{"-dry-run", "-inspect"}, "-dry-run does not go with"},
		{[]string{"generate", "-check", "-dry-run", "./..."}, "-dry-run does not go with"},
		{[]string{"-nope"}, "flag provided but not defined"},
		{[]string{"generate", "-nope"}, "flag provided but not defined"},
		{[]string{"-explain", "NT999"}, "unknown code NT999"},
	} {
		// The directory has no module: a run would fail with 1.
		code, stdout, stderr := netman(t.TempDir(), c.args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, c.stderr) {
			t.Errorf("netman %s: exit %d, stdout %q, stderr %q", strings.Join(c.args, " "), code, stdout, stderr)
		}
	}
}

func TestExplain(t *testing.T) {
	code, stdout, stderr := netman(t.TempDir(), "-explain", "nt201")
	if code != 0 || !strings.HasPrefix(stdout, "NT201 (error)") {
		t.Errorf("exit %d: %s%s", code, stdout, stderr)
	}
	if code, _, _ := netman(t.TempDir(), "-explain", "NM401"); code != 2 {
		t.Errorf("exit %d for a code of newman", code)
	}
}

// TestInitCommand checks the arguments of netman init; internal/project
// tests what it writes.
func TestInitCommand(t *testing.T) {
	code, _, stderr := netman(t.TempDir(), "init", "a", "b")
	if code != 2 || !strings.Contains(stderr, "usage: netman init") {
		t.Errorf("two modules: %d %s", code, stderr)
	}
	t.Setenv("GOFLAGS", "")
	// Without a module to write, it does not make the directory.
	dir := t.TempDir()
	code, _, stderr = netman(dir, "init", "-dir", "app")
	if code != 1 || !strings.Contains(stderr, "give the module path") {
		t.Errorf("without go.mod: %d %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "app")); err == nil {
		t.Errorf("init -dir app made the directory in %s and wrote nothing in it", dir)
	}
	// -dir is relative to the directory netman runs in.
	app := filepath.Join(dir, "app")
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = netman(dir, "init", "-dir", "app")
	if code != 1 || !strings.Contains(stderr, "netman: "+app+" already has main.go") {
		t.Errorf("in a directory with a main.go: %d %s", code, stderr)
	}
	if code, _, stderr := netman(t.TempDir(), "init", "-dir", t.TempDir()); code != 1 || !strings.Contains(stderr, "give the module path") {
		t.Errorf("without go.mod, in an absolute directory: %d %s", code, stderr)
	}
}

// TestDevCommand checks the arguments of netman dev; internal/dev tests
// what it does.
func TestDevCommand(t *testing.T) {
	code, _, stderr := netman(t.TempDir(), "dev", "-nope")
	if code != 2 || !strings.Contains(stderr, "usage: netman dev") {
		t.Errorf("unknown flag: %d %s", code, stderr)
	}
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	code, _, stderr = netman(t.TempDir(), "dev", "-addr", "127.0.0.1:0", "-tags", "one", "./...", "--", "-flag-of-the-application")
	if code != 1 || !strings.Contains(stderr, "netman: netman dev runs in a module") {
		t.Errorf("without go.mod: %d %s", code, stderr)
	}
}
