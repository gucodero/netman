package project

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/testmod"
)

func TestWrittenUndoKeepsNonEmptyDirectories(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "created")
	var w written
	if err := w.create(root, filepath.Join(dir, "scaffold.go"), []byte("package created\n")); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(note, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.undo(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(note); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "scaffold.go")); !os.IsNotExist(err) {
		t.Fatalf("scaffold file should have been removed: %v", err)
	}
}

func TestInitUndoFailure(t *testing.T) {
	if testing.Short() {
		t.Skip("generates an application")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	tidy := errors.New("tidy failed")
	main := filepath.Join(dir, "cmd", "server", "main.go")
	err := Init(context.Background(), Options{Dir: dir, goCmd: func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if !slices.Equal(args, []string{"mod", "tidy"}) {
			return runGo(ctx, dir, args...)
		}
		if err := os.Remove(main); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(main, "kept"), 0o755); err != nil {
			t.Fatal(err)
		}
		return nil, tidy
	}})
	if !errors.Is(err, tidy) || !strings.Contains(err.Error(), "could not remove") ||
		!strings.Contains(err.Error(), main) || strings.Contains(err.Error(), "init removed the files") {
		t.Fatalf("Init with a cleanup failure: %v", err)
	}
}

func TestInit(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	files := append(Files(), "cmd/mcp/netman_gen.go", "cmd/mcp/netman_mcp_gen.go",
		"cmd/mcp/netman_scope_gen.go", "cmd/mcp/newman_gen.go", "cmd/server/mcp_gen.go", "cmd/server/mcp.json",
		"cmd/server/netman_gen.go", "cmd/server/netman_gen_test.go",
		"cmd/server/netman_scope_gen.go", "cmd/server/openapi.json", "cmd/server/newman_gen.go",
		"internal/hello/api/newman_structs_gen.go", "internal/hello/api/tagman_gen.go",
		"internal/hello/usecase/newman_structs_gen.go", "internal/hello/data/newman_structs_gen.go",
		"internal/hello/data/datasource/newman_structs_gen.go")

	// An Init that fails at its last step takes back what it wrote, and
	// nothing else, so that it can run again.
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tidy := errors.New("no network")
	err := Init(context.Background(), Options{Dir: dir, goCmd: func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "mod tidy" {
			return nil, tidy
		}
		return runGo(ctx, dir, args...)
	}})
	if !errors.Is(err, tidy) || !strings.Contains(err.Error(), "run it again") {
		t.Fatalf("Init with a go mod tidy that fails: %v", err)
	}
	for _, f := range append(files, "internal/hello", "cmd/server", "cmd/mcp") {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("%s is left after an Init that failed", f)
		}
	}
	for _, f := range []string{"go.mod", "notes.txt"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("an Init that failed removed %s: %v", f, err)
		}
	}

	var log bytes.Buffer
	if err := Init(context.Background(), Options{Dir: dir, Log: &log}); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	attrs, err := os.ReadFile(filepath.Join(dir, ".gitattributes"))
	const wantAttrs = "*_gen.go linguist-generated\n*_gen_test.go linguist-generated\ncmd/server/openapi.json linguist-generated\n"
	if err != nil || string(attrs) != wantAttrs {
		t.Fatalf(".gitattributes: %q, %v", attrs, err)
	}
	// What the README and AGENTS.md say to run next: the generator through
	// `go run`, which needs in go.sum the modules that only it imports.
	for _, args := range [][]string{
		{"generate", "./..."},
		{"tool", "netman", "-check", "./..."},
		{"vet", "./..."},
		{"mod", "tidy", "-diff"},
		{"test", "./..."},
	} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil ||
			(args[0] == "generate" || args[0] == "tool") && len(out) != 0 {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md")); !bytes.HasPrefix(b, []byte("# app\n")) {
		t.Errorf("AGENTS.md: %.40q", b)
	}

	// An unrelated unused rule still warns in the project created by init.
	yamlPath := filepath.Join(dir, "newman.yaml")
	rules, err := os.ReadFile(yamlPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(yamlPath, append(bytes.Clone(rules), "  - structs: '*Unused'\n    lifetime: auto\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := gen.Run(t.Context(), gen.Config{Dir: dir, Patterns: []string{"./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if ds := res.Diagnostics; len(ds) != 1 || ds[0].Code != "NM603" || !strings.Contains(ds[0].Message, `structs: "*Unused"`) {
		t.Errorf("want only the unused custom rule warning:\n%s", ds.Format(dir))
	}
	if err := os.WriteFile(yamlPath, rules, 0o644); err != nil {
		t.Fatal(err)
	}

	// A second time, it writes nothing.
	err = Init(context.Background(), Options{Dir: dir})
	if err == nil || !strings.Contains(err.Error(), "already has .gitattributes, AGENTS.md, cmd/mcp/main.go") {
		t.Errorf("second init: %v", err)
	}

	goCmd := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	path := func(name string) string { return filepath.Join(dir, filepath.FromSlash(name)) }

	// An application scope is rejected before generation. The generated
	// scope on disk must stay intact.
	mainSrc, err := os.ReadFile(path("cmd/server/main.go"))
	if err != nil {
		t.Fatal(err)
	}
	withScope := strings.Replace(string(mainSrc), `import "github.com/gucodero/netman"`, `import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func NewmanScope(ctx context.Context, r *http.Request) {}`, 1)
	if err := os.WriteFile(path("cmd/server/main.go"), []byte(withScope), 0o644); err != nil {
		t.Fatal(err)
	}
	scopePath := path("cmd/server/netman_scope_gen.go")
	scope, err := os.ReadFile(scopePath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "generate", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "(NT010)") {
		t.Errorf("go generate with an application scope: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(scopePath); err != nil || string(got) != string(scope) {
		t.Errorf("generated scope changed after NT010: %v\n%s", err, got)
	}
	if err := os.WriteFile(path("cmd/server/main.go"), mainSrc, 0o644); err != nil {
		t.Fatal(err)
	}

	// main moves to cmd/app, and netman runs from the root: it removes
	// what it and newman generated in cmd/server, which would be a package
	// main without func main.
	if err := os.MkdirAll(path("cmd/app"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"main.go", "main_test.go"} {
		if err := os.Rename(path("cmd/server/"+f), path("cmd/app/"+f)); err != nil {
			t.Fatal(err)
		}
	}
	goCmd(dir, "run", Tool, "./...")
	for _, f := range []string{"netman_gen.go", "netman_gen_test.go", "netman_scope_gen.go", "openapi.json", "newman_gen.go"} {
		if _, err := os.Stat(path("cmd/server/" + f)); err == nil {
			t.Errorf("%s is left in cmd/server after main moved to cmd/app", f)
		}
		if _, err := os.Stat(path("cmd/app/" + f)); err != nil {
			t.Errorf("cmd/app/%s: %v", f, err)
		}
	}
	goCmd(dir, "build", "./...")
	goCmd(dir, "run", Tool, "-check", "./...")
}

func TestInitRejectsExistingFilesAndEntries(t *testing.T) {
	for _, c := range []struct {
		file, src, want string
	}{
		{".gitattributes", "*.txt linguist-generated\n", "already has .gitattributes"},
		{"cmd", "a regular file\n", "cmd has an unexpected file type"},
		{"cmd/server/go.mod", "module example.com/server\n", "cmd/server is a nested module"},
		{"internal/hello/data/go.mod", "module example.com/data\n", "internal/hello/data is a nested module"},
		{"server.go", "package main\nfunc main() {}\n", "already declares main in server.go"},
		{"cmd/other/server.go", "package main\nimport nm \"github.com/gucodero/netman\"\nfunc main() { nm.Run() }\n", "already calls netman.Run in cmd/other/server.go"},
		{"internal/other/server.go", "package other\nimport \"github.com/gucodero/netman\"\nfunc Serve() { netman.Run() }\n", "already calls netman.Run in internal/other/server.go"},
	} {
		t.Run(c.file, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, filepath.FromSlash(c.file))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(c.src), 0o644); err != nil {
				t.Fatal(err)
			}
			err := Init(t.Context(), Options{
				Dir: dir, Module: "example.com/app",
				goCmd: func(_ context.Context, _ string, args ...string) ([]byte, error) {
					t.Fatalf("init called go %v before rejecting %s", args, c.file)
					return nil, nil
				},
			})
			if err == nil || !strings.Contains(err.Error(), filepath.FromSlash(c.want)) {
				t.Fatalf("init with %s: %v", c.file, err)
			}
			if got, err := os.ReadFile(file); err != nil || string(got) != c.src {
				t.Fatalf("init changed %s: %q, %v", c.file, got, err)
			}
		})
	}
}

func TestInitAllowsRunReference(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "package main\nimport \"github.com/gucodero/netman\"\nvar run = netman.Run\n"
	if err := os.WriteFile(filepath.Join(dir, "other", "app.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	reachedModuleSetup := errors.New("reached module setup")
	err := Init(t.Context(), Options{
		Dir: dir, Module: "example.com/app",
		goCmd: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if !slices.Equal(args, []string{"env", "GOMOD"}) {
				t.Fatalf("unexpected go command: %v", args)
			}
			return nil, reachedModuleSetup
		},
	})
	if !errors.Is(err, reachedModuleSetup) {
		t.Fatalf("init with a reference to netman.Run: %v", err)
	}
}

func TestInitModule(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOFLAGS", "")
	err := Init(context.Background(), Options{Dir: filepath.Join(dir, "app")})
	if err == nil || !strings.Contains(err.Error(), "give the module path") {
		t.Errorf("without a module: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "app")); err == nil {
		t.Error("the directory was made for an Init that had nothing to write")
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

// TestInitNewModule follows Init in a directory without go.mod, and in one
// whose go.mod requires netman already, up to the modules it asks go for,
// with a `go get` that does not reach the network. The second `go get`
// fails: Init has written go.mod by then and none of its files, so it can
// run again.
func TestInitNewModule(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	build := &debug.BuildInfo{
		Main: debug.Module{Path: Modules[0], Version: "v0.3.0"},
		Deps: []*debug.Module{
			{Path: Modules[1], Version: "v0.6.0"},
			{Path: Modules[2], Version: "v0.2.0", Replace: &debug.Module{Path: "../tagman"}},
		},
	}
	stop := errors.New("no tool in this test")
	run := func(o Options) (gets []string, log string, err error) {
		var buf bytes.Buffer
		o.Log, o.build = &buf, build
		o.goCmd = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
			if args[0] != "get" {
				return runGo(ctx, dir, args...)
			}
			gets = append(gets, strings.Join(args, " "))
			if args[1] == "-tool" {
				return nil, stop
			}
			return nil, nil
		}
		err = Init(context.Background(), o)
		return gets, buf.String(), err
	}

	dir := filepath.Join(t.TempDir(), "app")
	gets, log, err := run(Options{Dir: dir, Module: "example.com/app"})
	if !errors.Is(err, stop) {
		t.Fatalf("Init: %v\n%s", err, log)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "go.mod")); err != nil || !bytes.HasPrefix(b, []byte("module example.com/app\n")) {
		t.Errorf("go.mod: %q, %v", b, err)
	}
	want := []string{
		"get " + Modules[0] + "@v0.3.0 " + Modules[1] + "@v0.6.0 " + Modules[2] + "@latest",
		"get -tool " + Tool + "@v0.3.0",
	}
	if !slices.Equal(gets, want) {
		t.Errorf("go get ran as\n%s\nwant\n%s", strings.Join(gets, "\n"), strings.Join(want, "\n"))
	}
	for _, line := range []string{
		"netman: written go.mod of example.com/app\n",
		"netman: required " + Modules[0] + "@v0.3.0 " + Modules[1] + "@v0.6.0 " + Modules[2] + "@latest\n",
	} {
		if !strings.Contains(log, line) {
			t.Errorf("the log has no %q:\n%s", line, log)
		}
	}
	for _, f := range Files() {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("%s written before a go get that failed", f)
		}
	}
	// And again, with the go.mod that the first run left.
	gets, log, err = run(Options{Dir: dir, Module: "example.com/app"})
	if !errors.Is(err, stop) || !slices.Equal(gets, want) || strings.Contains(log, "written go.mod") {
		t.Errorf("a second Init: %v, go get ran as\n%s\n%s", err, strings.Join(gets, "\n"), log)
	}

	// The tool is of the netman that go.mod requires, not of the one that
	// runs, and what go.mod requires is not asked for again.
	dir = t.TempDir()
	gomod := "module example.com/old\n\ngo 1.26.0\n\nrequire " + Modules[0] + " v0.2.0\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	gets, log, err = run(Options{Dir: dir})
	if !errors.Is(err, stop) {
		t.Fatalf("Init: %v\n%s", err, log)
	}
	want = []string{
		"get " + Modules[1] + "@v0.6.0 " + Modules[2] + "@latest",
		"get -tool " + Tool + "@v0.2.0",
	}
	if !slices.Equal(gets, want) {
		t.Errorf("go get ran as\n%s\nwant\n%s", strings.Join(gets, "\n"), strings.Join(want, "\n"))
	}
	if strings.Contains(log, "written go.mod") {
		t.Errorf("go.mod written again:\n%s", log)
	}
}

func TestVersion(t *testing.T) {
	const netman, newman = "github.com/gucodero/netman", "github.com/gucodero/newman"
	const pseudo = "v0.3.1-0.20261206014614-4f61f9799927"
	repository := []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.modified", Value: "false"}}
	main := func(v string, settings []debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{
			Main: debug.Module{Path: netman, Version: v}, Settings: settings,
			Deps: []*debug.Module{{Path: newman, Version: "v0.6.0"}},
		}
	}
	dep := func(m debug.Module) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Path: "example.com/other", Version: "(devel)"}, Deps: []*debug.Module{&m}, Settings: repository}
	}
	for _, c := range []struct {
		name string
		bi   *debug.BuildInfo
		mod  string
		want string
	}{
		{"no build information", nil, netman, "latest"},
		{"go install of a version", main("v0.3.0", nil), netman, "v0.3.0"},
		{"repository at a tag", main("v0.3.0", repository), netman, "v0.3.0"},
		{"repository at a prerelease", main("v1.0.0-rc.1", repository), netman, "v1.0.0-rc.1"},
		{"repository without version control", main("(devel)", nil), netman, "latest"},
		{"no version", main("", nil), netman, "latest"},
		{"repository with changes", main("v0.3.0+dirty", repository), netman, "latest"},
		{"repository at a commit without a tag", main(pseudo, repository), netman, "latest"},
		{"the same with changes", main(pseudo+"+dirty", repository), netman, "latest"},
		{"repository without tags", main("v0.0.0-20261206014614-4f61f9799927", repository), netman, "latest"},
		{"repository after a prerelease", main("v1.0.0-rc.1.0.20261206014614-4f61f9799927", repository), netman, "latest"},
		{"go run at a commit", main(pseudo, nil), netman, pseudo},
		{"dependency", main("v0.3.0", repository), newman, "v0.6.0"},
		{"dependency of a build without version", main("(devel)", nil), newman, "v0.6.0"},
		{"dependency at a commit", dep(debug.Module{Path: newman, Version: pseudo}), newman, pseudo},
		{"dependency replaced", dep(debug.Module{Path: newman, Version: "v0.6.0", Replace: &debug.Module{Path: "../newman"}}), newman, "latest"},
		{"netman as a dependency", dep(debug.Module{Path: netman, Version: "v0.3.0"}), netman, "v0.3.0"},
		{"module that is not in the build", main("v0.3.0", repository), "github.com/gucodero/tagman", "latest"},
	} {
		if got := version(c.bi, c.mod); got != c.want {
			t.Errorf("%s: version is %s, want %s", c.name, got, c.want)
		}
	}
}
