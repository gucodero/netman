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
	main := filepath.Join(dir, "main.go")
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
	files := append(Files(), "netman_gen.go", "netman_gen_test.go", "netman_scope_gen.go", "openapi.json", "newman_gen.go", "hello/newman_structs_gen.go", "hello/tagman_gen.go")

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
	for _, f := range append(files, "hello") {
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

	// The new application generates without a warning: what netman init
	// writes is the first thing that its user reads.
	generate := func() gen.Diagnostics {
		t.Helper()
		res, err := gen.Run(context.Background(), gen.Config{Dir: dir, Patterns: []string{"./..."}})
		if err != nil {
			t.Fatal(err)
		}
		return res.Diagnostics
	}
	if diags := generate(); len(diags) > 0 {
		t.Errorf("the new application generates with diagnostics:\n%s", diags.Format(dir))
	}
	// The rules that newman.yaml has commented out are rules: uncommented,
	// each one warns only because the application has no type for it yet.
	yaml, err := os.ReadFile(filepath.Join(dir, "newman.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	all := strings.NewReplacer("  # - structs:", "  - structs:", "  #   lifetime:", "    lifetime:").Replace(string(yaml))
	if err := os.WriteFile(filepath.Join(dir, "newman.yaml"), []byte(all), 0o644); err != nil {
		t.Fatal(err)
	}
	diags := generate()
	var rules []string
	for _, d := range diags {
		if d.Code != "NM603" || d.IsError() {
			t.Fatalf("with every rule of newman.yaml:\n%s", diags.Format(dir))
		}
		rules = append(rules, d.Message[strings.Index(d.Message, `"`):strings.LastIndex(d.Message, `"`)+1])
	}
	if want := []string{`"*Service"`, `"*Repository"`, `"*Guard"`, `"*Middleware"`}; !slices.Equal(rules, want) {
		t.Errorf("the rules commented out in newman.yaml are %s, want %s", rules, want)
	}
	if err := os.WriteFile(filepath.Join(dir, "newman.yaml"), yaml, 0o644); err != nil {
		t.Fatal(err)
	}

	// A second time, it writes nothing.
	err = Init(context.Background(), Options{Dir: dir})
	if err == nil || !strings.Contains(err.Error(), "already has AGENTS.md, hello/hello.go, main.go") {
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

	// main.go declares NewmanScope again, as the one of netman v0.4 or an
	// agent that follows an AGENTS.md of then: netman warns (NT010) and
	// keeps netman_scope_gen.go, without NewmanScope. go generate reads the
	// files of the package after main.go, where it runs netman, and stops
	// on one that netman removed.
	mainSrc, err := os.ReadFile(path("main.go"))
	if err != nil {
		t.Fatal(err)
	}
	withScope := strings.Replace(string(mainSrc), `import "github.com/gucodero/netman"`, `import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func NewmanScope(ctx context.Context, r *http.Request) {}`, 1)
	if err := os.WriteFile(path("main.go"), []byte(withScope), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := goCmd(dir, "generate", "./..."); !strings.Contains(out, "(NT010)") {
		t.Errorf("go generate with the NewmanScope of the application:\n%s", out)
	}
	if _, err := os.Stat(path("netman_scope_gen.go")); err != nil {
		t.Errorf("netman_scope_gen.go: %v", err)
	}
	goCmd(dir, "build", "./...")
	if err := os.WriteFile(path("main.go"), mainSrc, 0o644); err != nil {
		t.Fatal(err)
	}

	// main moves to cmd/app, and netman runs from the root: it removes
	// what it and newman generated in the root, which would be a package
	// main without func main.
	if err := os.MkdirAll(path("cmd/app"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"main.go", "main_test.go"} {
		if err := os.Rename(path(f), path("cmd/app/"+f)); err != nil {
			t.Fatal(err)
		}
	}
	goCmd(dir, "run", Tool, "./...")
	for _, f := range []string{"netman_gen.go", "netman_gen_test.go", "netman_scope_gen.go", "openapi.json", "newman_gen.go"} {
		if _, err := os.Stat(path(f)); err == nil {
			t.Errorf("%s is left in the root after main moved to cmd/app", f)
		}
		if _, err := os.Stat(path("cmd/app/" + f)); err != nil {
			t.Errorf("cmd/app/%s: %v", f, err)
		}
	}
	goCmd(dir, "build", "./...")
	goCmd(dir, "run", Tool, "-check", "./...")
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
