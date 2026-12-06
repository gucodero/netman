// Package project writes a new netman application: netman init.
package project

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"text/template"

	"github.com/gucodero/netman/gen"
)

//go:embed template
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

// Init writes a new application in o.Dir: go.mod if there is none, main.go,
// newman.yaml, a first controller, a test and AGENTS.md. Then it requires
// netman, newman and tagman, declares the generator as a tool of the
// module, generates the code and tidies go.mod. It writes nothing if one of
// its files exists already.
func Init(ctx context.Context, o Options) error {
	if o.Log == nil {
		o.Log = io.Discard
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return err
	}
	var existing []string
	for _, f := range Files() {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
			existing = append(existing, f)
		}
	}
	if len(existing) > 0 {
		return fmt.Errorf("%s already has %s: netman init writes a new application", dir, strings.Join(existing, ", "))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	goCmd := func(args ...string) ([]byte, error) {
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

	// go.mod: the one there is, or a new one.
	mod, err := readModule(dir, goCmd)
	switch {
	case err == nil && o.Module != "" && o.Module != mod.Path:
		return fmt.Errorf("go.mod is of module %s, not %s", mod.Path, o.Module)
	case errors.Is(err, errNoModule):
		if o.Module == "" {
			return errors.New("there is no go.mod: give the module path, as netman init example.com/app")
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

	data := struct{ Module, Name string }{mod.Path, path.Base(mod.Path)}
	for _, f := range Files() {
		tmpl, err := template.ParseFS(templates, "template/"+f+".tmpl")
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, data); err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, buf.Bytes(), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(o.Log, "netman: written %s\n", f)
	}

	// The modules of netman, in the versions of this netman, unless go.mod
	// requires them already.
	var get []string
	for _, m := range Modules {
		if !mod.requires(m) {
			get = append(get, m+"@"+version(m))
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
			v = version(Modules[0])
		}
		if _, err := goCmd("get", "-tool", Tool+"@"+v); err != nil {
			return err
		}
		fmt.Fprintf(o.Log, "netman: declared the tool %s\n", Tool)
	}

	res, err := gen.Run(ctx, gen.Config{Dir: dir, Patterns: []string{"./..."}})
	if err != nil {
		return err
	}
	if !res.OK() {
		return fmt.Errorf("generating the code:\n%s", res.Diagnostics.Format(dir))
	}
	if err := res.Write(); err != nil {
		return err
	}
	fmt.Fprintln(o.Log, "netman: generated the code")
	if _, err := goCmd("mod", "tidy"); err != nil {
		return err
	}
	fmt.Fprintln(o.Log, "netman: tidied go.mod")
	return nil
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

// version is the version of module m that this netman was built with, or
// latest when it is not known, as in a build of the repository of netman.
func version(m string) string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "latest"
	}
	v := ""
	if bi.Main.Path == m {
		v = bi.Main.Version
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

func sameDir(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}
