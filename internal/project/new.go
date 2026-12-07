package project

import (
	"context"
	"errors"
	"fmt"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/entry"
)

var (
	featureName = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z][a-z0-9]*)*$`)
	pieceName   = regexp.MustCompile(`^([A-Z][a-z0-9]+)+$`)
	words       = regexp.MustCompile(`[A-Z][a-z0-9]+`)
	deviceName  = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)
)

var pieceSuffix = map[string]string{
	"usecase": "UseCase", "repository": "Repository", "controller": "Controller",
}

// NewRequest describes a feature or piece to scaffold.
type NewRequest struct {
	Kind, Feature, Name string
	Sources             []string
}

// Validate checks command arguments independently of the module.
func (r NewRequest) Validate() error {
	if !featureName.MatchString(r.Feature) || token.Lookup(r.Feature).IsKeyword() ||
		r.Feature == "platform" || deviceName.MatchString(r.Feature) {
		return fmt.Errorf("invalid feature name %q: use lower case words separated by underscores", r.Feature)
	}
	if r.Kind == "feature" {
		return nil
	}
	suffix, ok := pieceSuffix[r.Kind]
	if !ok {
		return fmt.Errorf("unknown piece %q", r.Kind)
	}
	if !pieceName.MatchString(r.Name) || strings.HasSuffix(r.Name, suffix) || deviceName.MatchString(r.Name) {
		return fmt.Errorf("invalid %s name %q: use PascalCase without the %s suffix", r.Kind, r.Name, suffix)
	}
	if r.Kind == "repository" {
		if len(r.Sources) == 0 {
			return errors.New("--source is required for a repository")
		}
		for i, source := range r.Sources {
			if _, ok := sourceTypes[source]; !ok {
				return fmt.Errorf("invalid source %q: choose from postgres,http,cache,local", source)
			}
			if slices.Contains(r.Sources[:i], source) {
				return fmt.Errorf("repeated source %q", source)
			}
		}
	}
	return nil
}

type newFile struct {
	path string // relative to the module root
	src  []byte
}

type newPlan struct {
	dir                   string
	files                 []newFile
	yamlBefore, yamlAfter []byte
	piece                 bool
}

const newmanYAML = "newman.yaml"

// New plans the scaffold and either prints it or writes it and regenerates.
func New(ctx context.Context, cwd string, r NewRequest, dryRun bool, stdout, stderr io.Writer) error {
	if err := r.Validate(); err != nil {
		return err
	}
	p, err := planNew(ctx, cwd, r)
	if err != nil {
		return err
	}
	if dryRun {
		return p.print(stdout)
	}
	return p.apply(ctx, stdout, stderr)
}

func planNew(ctx context.Context, cwd string, r NewRequest) (newPlan, error) {
	var p newPlan
	out, err := runGo(ctx, cwd, "env", "GOMOD")
	if err != nil {
		return p, err
	}
	gomod := strings.TrimSpace(string(out))
	if gomod == "" || gomod == os.DevNull {
		return p, errNoModule
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(gomod))
	if err != nil {
		return p, err
	}
	p.dir = dir
	mod, err := readModule(dir, func(args ...string) ([]byte, error) { return runGo(ctx, dir, args...) })
	if err != nil {
		return p, err
	}
	base := filepath.Join("internal", r.Feature)
	exists, err := existingPath(dir, base, true)
	if err != nil {
		return p, err
	}
	if r.Kind == "feature" {
		if exists {
			return p, fmt.Errorf("%s already exists", base)
		}
		p.files, err = scaffold(dir, mod.Path, r, nil)
		return p, err
	}
	p.piece = true
	pkgs, err := entry.Load(ctx, dir, analysis.TagsFlag(dir, nil), 0, nil, []string{"./..."})
	if err != nil {
		return p, fmt.Errorf("netman: loading packages: %w", err)
	}
	var domainFiles []string
	for _, layer := range []string{"domain", "usecase"} {
		rel := filepath.Join(base, layer)
		exists, err := existingPath(dir, rel, true)
		if err != nil {
			return p, err
		}
		importPath := path.Join(mod.Path, filepath.ToSlash(rel))
		i := slices.IndexFunc(pkgs, func(pkg *packages.Package) bool {
			return pkg.PkgPath == importPath && pkg.Name == layer && len(pkg.GoFiles) > 0
		})
		if !exists || i < 0 {
			return p, fmt.Errorf("%s needs a package %s: create the feature first with netman new feature", rel, layer)
		}
		if layer == "domain" {
			domainFiles = pkgs[i].GoFiles
		}
	}
	outPkg, _, ds := entry.Select(token.NewFileSet(), pkgs, func(f string) []byte {
		src, _ := os.ReadFile(f)
		return src
	}, true)
	if ds.HasErrors() {
		var messages gen.Diagnostics
		for _, d := range ds {
			messages = append(messages, gen.Diagnostic{
				File: d.Pos.Filename, Line: d.Pos.Line, Column: d.Pos.Column,
				Severity: d.Severity.String(), Code: string(d.Code), Message: d.Message, Details: d.Details,
			})
		}
		return p, errors.New(messages.Format(dir))
	}
	entryDir, err := filepath.EvalSymlinks(filepath.Dir(outPkg.GoFiles[0]))
	if err != nil {
		return p, err
	}
	rel, err := filepath.Rel(dir, entryDir)
	if err != nil || !filepath.IsLocal(rel) {
		return p, fmt.Errorf("entry %s is outside module %s", entryDir, dir)
	}
	// Reject even a dangling symlink that could later shadow the root.
	for d := entryDir; d != dir; d = filepath.Dir(d) {
		f := filepath.Join(d, newmanYAML)
		if _, err := os.Lstat(f); err == nil {
			return p, fmt.Errorf("%s shadows the module configuration: consolidate it in %s", f, filepath.Join(dir, newmanYAML))
		} else if !errors.Is(err, fs.ErrNotExist) {
			return p, err
		}
	}
	p.files, err = scaffold(dir, mod.Path, r, domainFiles)
	if err != nil {
		return p, err
	}
	hasYAML, err := existingPath(dir, newmanYAML, false)
	if err != nil {
		return p, err
	}
	if hasYAML {
		p.yamlBefore, err = os.ReadFile(filepath.Join(dir, newmanYAML))
		if err != nil {
			return p, err
		}
	}
	p.yamlAfter, err = addRules(filepath.Join(dir, newmanYAML), p.yamlBefore, rulesFor(mod.Path, r))
	return p, err
}

// existingPath walks components without following symlinks. On
// case-sensitive filesystems it also catches collisions that would prevent
// checking out the feature on a case-insensitive filesystem.
func existingPath(root, rel string, directory bool) (bool, error) {
	dir := root
	parts := strings.Split(rel, string(filepath.Separator))
	for i, part := range parts {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return false, err
		}
		name := filepath.Join(dir, part)
		wantDir := directory || i < len(parts)-1
		found := false
		for _, entry := range entries {
			if !strings.EqualFold(entry.Name(), part) {
				continue
			}
			if entry.Name() != part {
				return false, fmt.Errorf("%s collides with %s", name, entry.Name())
			}
			if entry.Type()&fs.ModeSymlink != 0 {
				return false, fmt.Errorf("%s is a symbolic link", name)
			}
			if wantDir && !entry.IsDir() || !wantDir && !entry.Type().IsRegular() {
				return false, fmt.Errorf("%s has an unexpected file type", name)
			}
			found = true
		}
		if !found {
			return false, nil
		}
		if wantDir {
			if _, err := os.Lstat(filepath.Join(name, "go.mod")); err == nil {
				return false, fmt.Errorf("%s is a nested module", name)
			} else if !errors.Is(err, fs.ErrNotExist) {
				return false, err
			}
		}
		dir = name
	}
	return true, nil
}

func (p newPlan) apply(ctx context.Context, stdout, stderr io.Writer) (err error) {
	var w written
	restoreYAML := false
	defer func() {
		if err == nil {
			return
		}
		if restoreYAML {
			if restore := os.WriteFile(filepath.Join(p.dir, newmanYAML), p.yamlBefore, 0o644); restore != nil {
				err = errors.Join(err, fmt.Errorf("restoring %s: %w", newmanYAML, restore))
			}
		}
		if undo := w.undo(); undo != nil {
			err = errors.Join(err, fmt.Errorf("removing scaffold: %w", undo))
		}
	}()
	for _, f := range p.files {
		if err := w.create(p.dir, filepath.Join(p.dir, f.path), f.src); err != nil {
			return err
		}
	}
	if p.yamlAfter != nil {
		name := filepath.Join(p.dir, newmanYAML)
		if p.yamlBefore == nil {
			if err := w.create(p.dir, name, p.yamlAfter); err != nil {
				return err
			}
		} else {
			restoreYAML = true
			if err := os.WriteFile(name, p.yamlAfter, 0o644); err != nil {
				return err
			}
		}
	}
	var statuses []gen.FileStatus
	if p.piece {
		res, err := gen.Run(ctx, gen.Config{Dir: p.dir, Patterns: []string{"./..."}})
		if err != nil {
			return err
		}
		if !res.OK() {
			return fmt.Errorf("generating the code:\n%s", res.Diagnostics.Format(p.dir))
		}
		if len(res.Diagnostics) != 0 {
			fmt.Fprintln(stderr, res.Diagnostics.Format(p.dir))
		}
		// Apply may have already written part of the result when it fails.
		w, restoreYAML = written{}, false
		statuses, err = res.Apply()
		if err != nil {
			return fmt.Errorf("applying generated files: %w", err)
		}
	}
	for _, f := range p.files {
		fmt.Fprintf(stdout, "netman: created %s\n", f.path)
	}
	if p.yamlAfter != nil {
		fmt.Fprintln(stdout, "netman: updated newman.yaml")
	}
	if p.piece {
		changed := 0
		for _, s := range statuses {
			if s.Status != gen.UpToDate {
				changed++
			}
		}
		fmt.Fprintf(stdout, "netman: generated the code (%d files changed)\n", changed)
	}
	return nil
}

func (p newPlan) print(w io.Writer) error {
	var b strings.Builder
	for _, f := range p.files {
		fmt.Fprintf(&b, "--- /dev/null\n+++ %s\n%s\n", filepath.ToSlash(f.path), f.src)
	}
	if p.yamlAfter != nil {
		printYAMLDiff(&b, p.yamlBefore, p.yamlAfter)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func printYAMLDiff(w io.Writer, before, after []byte) {
	old := strings.SplitAfter(string(before), "\n")
	new := strings.SplitAfter(string(after), "\n")
	if old[len(old)-1] == "" {
		old = old[:len(old)-1]
	}
	if new[len(new)-1] == "" {
		new = new[:len(new)-1]
	}
	start := 0
	for start < min(len(old), len(new)) && old[start] == new[start] {
		start++
	}
	for len(old) > start && len(new) > start && old[len(old)-1] == new[len(new)-1] {
		old, new = old[:len(old)-1], new[:len(new)-1]
	}
	from := "a/" + newmanYAML
	if before == nil {
		from = "/dev/null"
	}
	line := func(end int) int {
		if end == start {
			return start
		}
		return start + 1
	}
	fmt.Fprintf(w, "--- %s\n+++ b/%s\n@@ -%d,%d +%d,%d @@\n",
		from, newmanYAML, line(len(old)), len(old)-start, line(len(new)), len(new)-start)
	for _, side := range []struct {
		prefix string
		lines  []string
	}{{"-", old}, {"+", new}} {
		for _, text := range side.lines[start:] {
			fmt.Fprint(w, side.prefix, text)
			if !strings.HasSuffix(text, "\n") {
				fmt.Fprint(w, "\n\\ No newline at end of file\n")
			}
		}
	}
}
