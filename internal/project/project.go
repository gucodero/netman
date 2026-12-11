// Package project scaffolds netman applications and their features.
package project

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"text/template"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/entry"
)

//go:embed template template/.gitattributes.tmpl
var templates embed.FS

// Modules are the modules an application of netman requires: their versions
// are those that the running netman was built with.
var Modules = []string{"github.com/gucodero/netman", "github.com/gucodero/newman", "github.com/gucodero/tagman"}

// Tool is the package of the generator. Init declares it as a tool of the
// module of the application, so that go.sum has what `go run` of it needs:
// no package of the application imports the generator, and without the
// tool directive `go mod tidy` drops the sums of its dependencies.
const Tool = "github.com/gucodero/netman/cmd/netman"

// Options says where to write the application.
type Options struct {
	// Dir is the directory of the application; it may not exist.
	Dir string
	// Module is the module path for go mod init, when Dir has no go.mod.
	Module string
	// Log receives what Init does, a line per step.
	Log io.Writer

	// goCmd runs the go command in a directory, and build is the build
	// information of this netman: the tests replace them.
	goCmd func(ctx context.Context, dir string, args ...string) ([]byte, error)
	build *debug.BuildInfo
}

// Files are the files that Init writes, by their path in Dir.
func Files() []string {
	var out []string
	_ = fs.WalkDir(templates, "template", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(p, "template/"), ".tmpl"))
		}
		return nil
	})
	return out
}

// Init writes a new application in o.Dir with a server and a hello feature.
// It creates go.mod if there is none and requires
// netman, newman and tagman, declares the generator as a tool of the
// module, generates the code and tidies go.mod. It writes nothing if one of
// its files exists already.
//
// Init can run again after it fails. The requirements, which need the
// network, come before its files: a failure there leaves at most go.mod,
// which the next run uses. If a later step fails, Init removes the files
// that it wrote, and only those: the ones that were not there before it ran.
func Init(ctx context.Context, o Options) (err error) {
	if o.Log == nil {
		o.Log = io.Discard
	}
	if o.goCmd == nil {
		o.goCmd = runGo
	}
	if o.build == nil {
		o.build, _ = debug.ReadBuildInfo()
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		// No directory, so no go.mod: Init makes it only to write one.
		if o.Module == "" {
			return errNeedsModule
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		var existing []string
		for _, f := range append(Files(), "main.go") {
			exists, err := existingPath(dir, filepath.FromSlash(f), false)
			if err != nil {
				return err
			}
			if exists {
				existing = append(existing, f)
			}
		}
		if len(existing) > 0 {
			return fmt.Errorf("%s already has %s: netman init writes a new application", dir, strings.Join(existing, ", "))
		}
		if err := rejectExistingEntry(dir); err != nil {
			return err
		}
	}
	goCmd := func(args ...string) ([]byte, error) { return o.goCmd(ctx, dir, args...) }

	// go.mod: the one there is, or a new one.
	mod, err := readModule(dir, goCmd)
	switch {
	case err == nil && o.Module != "" && o.Module != mod.Path:
		return fmt.Errorf("go.mod is of module %s, not %s", mod.Path, o.Module)
	case errors.Is(err, errNoModule):
		if o.Module == "" {
			return errNeedsModule
		}
		if _, err := goCmd("mod", "init", o.Module); err != nil {
			return err
		}
		fmt.Fprintf(o.Log, "netman: written go.mod of %s\n", o.Module)
		if mod, err = readModule(dir, goCmd); err != nil {
			return err
		}
	case err != nil:
		return err
	}

	// The modules of netman, in the versions of this netman, unless go.mod
	// requires them already.
	var get []string
	for _, m := range Modules {
		if !mod.requires(m) {
			get = append(get, m+"@"+version(o.build, m))
		}
	}
	if len(get) > 0 {
		if _, err := goCmd(append([]string{"get"}, get...)...); err != nil {
			return err
		}
		fmt.Fprintf(o.Log, "netman: required %s\n", strings.Join(get, " "))
	}
	if !mod.tool(Tool) {
		// The generator in the version of the netman that go.mod requires.
		v, ok := mod.Requires[Modules[0]]
		if !ok {
			v = version(o.build, Modules[0])
		}
		if _, err := goCmd("get", "-tool", Tool+"@"+v); err != nil {
			return err
		}
		fmt.Fprintf(o.Log, "netman: declared the tool %s\n", Tool)
	}

	// From here Init writes its files, and takes them back if it fails.
	var w written
	defer func() {
		if err != nil && len(w.files)+len(w.dirs) > 0 {
			if undo := w.undo(); undo != nil {
				err = errors.Join(err, fmt.Errorf("netman init could not remove all the files it had written: %w", undo))
			} else {
				err = fmt.Errorf("%w\nnetman init removed the files that it had written: run it again once this is solved", err)
			}
		}
	}()
	for _, f := range Files() {
		src, err := renderInit(f, mod.Path)
		if err != nil {
			return err
		}
		if err := w.create(dir, filepath.Join(dir, filepath.FromSlash(f)), src); err != nil {
			return err
		}
		fmt.Fprintf(o.Log, "netman: written %s\n", f)
	}

	if err := prepareMCPDependencies(goCmd, "cmd/mcp"); err != nil {
		return err
	}

	write := func(res *gen.Result, err error) error {
		if err != nil {
			return err
		}
		if !res.OK() {
			return fmt.Errorf("generating the code:\n%s", res.Diagnostics.Format(dir))
		}
		statuses, err := res.Check()
		if err != nil {
			return err
		}
		for _, s := range statuses {
			if s.Status == gen.Missing {
				w.files = append(w.files, s.Path)
			}
		}
		return res.Write()
	}
	api, err := gen.Run(ctx, gen.Config{Dir: dir, Patterns: []string{"./..."}})
	if err != nil {
		return err
	}
	if err := write(gen.WithOwnMCP(ctx, dir, api)); err != nil {
		return err
	}
	fmt.Fprintln(o.Log, "netman: generated the code")
	if _, err := goCmd("mod", "tidy"); err != nil {
		return err
	}
	fmt.Fprintln(o.Log, "netman: tidied go.mod")
	return nil
}

// rejectExistingEntry works before module setup, even if the app's
// imports cannot yet be loaded. Independent nested modules are skipped.
func rejectExistingEntry(dir string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	fset := token.NewFileSet()
	return filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name != root {
				base := d.Name()
				if base == "vendor" || base == "testdata" || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") {
					return filepath.SkipDir
				}
				if _, err := os.Stat(filepath.Join(name, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") {
			return nil
		}
		file, _ := parser.ParseFile(fset, name, nil, 0)
		if file == nil {
			return nil
		}
		if filepath.Dir(name) == root && file.Name.Name == "main" {
			if main := file.Scope.Lookup("main"); main != nil && main.Kind == ast.Fun {
				return fmt.Errorf("%s already declares main in %s: netman init writes a new application", dir, d.Name())
			}
		}
		if entry.CallsRun(file) || entry.CallsRunMCP(file) {
			rel, _ := filepath.Rel(root, name)
			name := "Run"
			if entry.CallsRunMCP(file) {
				name = "RunMCP"
			}
			return fmt.Errorf("%s already calls netman.%s in %s: netman init writes a new application", dir, name, rel)
		}
		return nil
	})
}

// MCPSource returns the shared standalone MCP scaffold source.
func MCPSource(file string) ([]byte, error) {
	return renderInit("cmd/mcp/"+file, "")
}

func renderInit(file, module string) ([]byte, error) {
	tmpl, err := scaffoldTemplate.Clone()
	if err != nil {
		return nil, err
	}
	tmpl.Funcs(template.FuncMap{
		"initRules": func(module string) string {
			var rules []layerRule
			for _, kind := range []string{"controller", "mcp", "usecase", "repository"} {
				rules = append(rules, rulesFor(module, NewRequest{Kind: kind})...)
			}
			return ruleLines(rules, "  ", "\n")
		},
		"layer": func(pkg, purpose string) scaffoldData {
			return scaffoldData{Feature: "hello", Layer: pkg, Purpose: purpose}
		},
	})
	name := "template/" + file + ".tmpl"
	tmpl, err = tmpl.ParseFS(templates, name)
	if err != nil {
		return nil, err
	}
	data := struct {
		Module, Name, Import, NotFoundDetail string
	}{module, path.Base(module), module + "/internal/hello", "nobody is not here"}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, path.Base(name), data); err != nil {
		return nil, err
	}
	if strings.HasSuffix(file, ".go") {
		src, err := format.Source(buf.Bytes())
		if err != nil {
			return nil, fmt.Errorf("formatting %s: %w", file, err)
		}
		return src, nil
	}
	return buf.Bytes(), nil
}

var errNeedsModule = errors.New("there is no go.mod: give the module path, as netman init example.com/app")

// written is what a run of Init wrote that was not there before: undo
// removes it, and so nothing that Init did not write.
type written struct {
	files []string
	dirs  []string // from the outside in
}

// create writes a file that does not exist, below root, with the
// directories it needs.
func (w *written) create(root, name string, src []byte) error {
	var missing []string
	for d := filepath.Dir(name); d != root && len(d) > len(root); d = filepath.Dir(d) {
		if _, err := os.Stat(d); errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, d)
		}
	}
	for _, d := range slices.Backward(missing) {
		if err := os.Mkdir(d, 0o755); err != nil {
			return err
		}
		w.dirs = append(w.dirs, d)
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	w.files = append(w.files, name)
	_, err = f.Write(src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// undo removes the files and any directories that are still empty.
func (w *written) undo() error {
	var errs []error
	for _, f := range w.files {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	for _, d := range slices.Backward(w.dirs) {
		// Remove reports a non-empty directory as ErrExist.
		if err := os.Remove(d); err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

var errNoModule = errors.New("no go.mod")

type module struct {
	Path string
	// Requires are the versions of the modules that go.mod requires.
	Requires map[string]string
	// Tools are the packages of its tool directives.
	Tools []string
}

func (m module) requires(p string) bool {
	_, ok := m.Requires[p]
	return ok
}

func (m module) tool(p string) bool { return slices.Contains(m.Tools, p) }

// readModule reads the go.mod of dir, not one of a parent.
func readModule(dir string, goCmd func(...string) ([]byte, error)) (module, error) {
	out, err := goCmd("env", "GOMOD")
	if err != nil {
		return module{}, err
	}
	gomod := strings.TrimSpace(string(out))
	if gomod == "" || gomod == os.DevNull || !sameDir(filepath.Dir(gomod), dir) {
		return module{}, errNoModule
	}
	out, err = goCmd("mod", "edit", "-json")
	if err != nil {
		return module{}, err
	}
	var j struct {
		Module  struct{ Path string }
		Require []struct{ Path, Version string }
		Tool    []struct{ Path string }
	}
	if err := json.Unmarshal(out, &j); err != nil {
		return module{}, err
	}
	m := module{Path: j.Module.Path, Requires: make(map[string]string)}
	for _, r := range j.Require {
		m.Requires[r.Path] = r.Version
	}
	for _, t := range j.Tool {
		m.Tools = append(m.Tools, t.Path)
	}
	return m, nil
}

// PrepareMCPDependencies resolves the imports of a scaffold already written
// at rel, a package directory relative to the module root.
func PrepareMCPDependencies(ctx context.Context, root, rel string) error {
	return prepareMCPDependencies(func(args ...string) ([]byte, error) {
		return runGo(ctx, root, args...)
	}, rel)
}

func prepareMCPDependencies(goCmd func(...string) ([]byte, error), rel string) error {
	// The MCP runtime brings imports such as jsonschema/v6 that installing
	// the generator tool alone no longer loads.
	_, err := goCmd("get", "./"+filepath.ToSlash(rel))
	return err
}

// runGo runs the go command in dir and returns its output.
func runGo(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %v\n%s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// version is the version of module m that this netman was built with, by
// its build information, for `go get` to require it in the application. It
// is latest when the build has no version that `go get` can find:
//
//   - a module that is replaced;
//   - netman built in its repository without version control: (devel);
//   - netman built in its repository at a commit without a tag, or with
//     changes: go names it with a pseudo-version, which exists nowhere if
//     the commit was not pushed, or with a version that ends in +dirty.
//
// A pseudo-version that does not come from a repository, as in
// `go run github.com/gucodero/netman/cmd/netman@main`, is one that go
// downloaded, so it stays.
func version(bi *debug.BuildInfo, m string) string {
	if bi == nil {
		return "latest"
	}
	v := ""
	if bi.Main.Path == m {
		v = bi.Main.Version
		if strings.HasSuffix(v, "+dirty") || fromRepository(bi) && pseudoVersion.MatchString(v) {
			v = ""
		}
	}
	for _, d := range bi.Deps {
		if d.Path == m {
			v = d.Version
			if d.Replace != nil {
				v = ""
			}
		}
	}
	if v == "" || v == "(devel)" {
		return "latest"
	}
	return v
}

// fromRepository reports whether the main module was built in a
// repository, which is where go takes its version from then.
func fromRepository(bi *debug.BuildInfo) bool {
	return slices.ContainsFunc(bi.Settings, func(s debug.BuildSetting) bool { return s.Key == "vcs" })
}

// pseudoVersion matches the versions that go makes up for a commit without
// a tag, such as v0.3.1-0.20261206014614-4f61f9799927: it is the pattern of
// golang.org/x/mod/module.IsPseudoVersion.
var pseudoVersion = regexp.MustCompile(`^v[0-9]+\.(0\.0-|\d+\.\d+-([^+]*\.)?0\.)\d{14}-[A-Za-z0-9]+(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func sameDir(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}
