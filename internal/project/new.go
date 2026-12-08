package project

import (
	"bytes"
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
	"github.com/gucodero/netman/internal/pipeline"
)

var (
	featureName = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z][a-z0-9]*)*$`)
	pieceName   = regexp.MustCompile(`^([A-Z][a-z0-9]+)+$`)
	words       = regexp.MustCompile(`[A-Z][a-z0-9]+`)
	deviceName  = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)
)

var pieceSuffix = map[string]string{
	"usecase": "UseCase", "repository": "Repository", "controller": "Controller", "mcp": "MCP",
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
	return NewGuarded(ctx, cwd, r, dryRun, stdout, stderr, nil, NewGuards{})
}

// NewGuards validate the module after planning, before generation, and
// immediately before committing generated files.
type NewGuards struct {
	Before func(string) error
	Verify func(map[string][]byte) error
}

func NewGuarded(ctx context.Context, cwd string, r NewRequest, dryRun bool, stdout, stderr io.Writer, root *os.Root, guards NewGuards) error {
	if err := r.Validate(); err != nil {
		return err
	}
	p, err := planNew(ctx, cwd, r)
	if err != nil {
		return err
	}
	if guards.Before != nil {
		if err := guards.Before(p.dir); err != nil {
			return err
		}
	}
	if dryRun {
		return p.print(stdout)
	}
	return p.apply(ctx, stdout, stderr, root, guards)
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
	outPkg, ds := entry.Select(token.NewFileSet(), pkgs, func(f string) []byte {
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
	p.yamlAfter, err = addRules(filepath.Join(dir, newmanYAML), p.yamlBefore, rulesFor(mod.Path, r), pkgs)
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

func (p newPlan) apply(ctx context.Context, stdout, stderr io.Writer, root *os.Root, guards NewGuards) (err error) {
	// Recheck collisions and the configuration before touching the plan.
	for _, f := range p.files {
		exists, err := existingPath(p.dir, f.path, false)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("%s already exists", f.path)
		}
	}
	if p.yamlAfter != nil {
		exists, err := existingPath(p.dir, newmanYAML, false)
		if err != nil {
			return err
		}
		if exists != (p.yamlBefore != nil) {
			return fmt.Errorf("%s changed while planning; retry", newmanYAML)
		}
		if exists {
			current, err := os.ReadFile(filepath.Join(p.dir, newmanYAML))
			if err != nil {
				return err
			}
			if !bytes.Equal(current, p.yamlBefore) {
				return fmt.Errorf("%s changed while planning; retry", newmanYAML)
			}
		}
	}
	if root == nil {
		root, err = os.OpenRoot(p.dir)
		if err != nil {
			return err
		}
		defer root.Close()
	}
	txn := pipeline.FileTransaction{Root: root}
	rollback := true
	defer func() {
		if err != nil && rollback {
			err = txn.Rollback(err)
		}
	}()
	verify := func(expected map[string][]byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if guards.Verify != nil {
			return guards.Verify(expected)
		}
		return nil
	}
	if err := verify(nil); err != nil {
		return err
	}
	expected := make(map[string][]byte, len(p.files)+1)
	for _, f := range p.files {
		if err := txn.MakeParents(f.path); err != nil {
			return err
		}
		if err := txn.Create(f.path, f.src); err != nil {
			return err
		}
		expected[f.path] = f.src
	}
	if p.yamlAfter != nil && !bytes.Equal(p.yamlBefore, p.yamlAfter) {
		current, err := pipeline.ReadLocal(root, newmanYAML)
		if err != nil {
			return err
		}
		if (current.Info != nil) != (p.yamlBefore != nil) || !bytes.Equal(current.Data, p.yamlBefore) {
			return fmt.Errorf("%s changed during the operation; request a new preview", newmanYAML)
		}
		var writeErr error
		if current.Info == nil {
			writeErr = txn.Create(newmanYAML, p.yamlAfter)
		} else {
			writeErr = txn.Set(newmanYAML, current, p.yamlAfter, current.Info.Mode().Perm())
		}
		if writeErr != nil {
			return writeErr
		}
		expected[newmanYAML] = p.yamlAfter
	}
	if err := verify(expected); err != nil {
		return err
	}
	changed := 0
	if p.piece {
		res, err := gen.RunAPI(ctx, p.dir)
		if err == nil {
			res, err = gen.WithOwnMCP(ctx, p.dir, res)
		}
		if checkErr := verify(expected); checkErr != nil {
			return checkErr
		}
		if err != nil {
			return err
		}
		if !res.OK() {
			return fmt.Errorf("generating the code:\n%s", res.Diagnostics.Format(p.dir))
		}
		if len(res.Diagnostics) != 0 {
			fmt.Fprintln(stderr, res.Diagnostics.Format(p.dir))
		}
		// The CLI keeps the scaffold once it reaches generated output.
		// An MCP apply treats the whole operation as one transaction.
		rollback = guards.Verify != nil
		var beforeGenerated func() error
		if rollback {
			beforeGenerated = func() error { return verify(expected) }
		}
		changed, err = applyGenerated(&txn, res.Files, beforeGenerated, res.CheckFileOwner)
		if err != nil {
			return fmt.Errorf("applying generated files: %w", err)
		}
		if guards.Verify != nil {
			for _, f := range res.Files {
				name, err := filepath.Rel(p.dir, f.Path)
				if err != nil {
					return err
				}
				expected[name] = f.Source
			}
			if err := verify(expected); err != nil {
				return err
			}
		}
	}
	for _, f := range p.files {
		fmt.Fprintf(stdout, "netman: created %s\n", f.path)
	}
	if p.yamlAfter != nil {
		fmt.Fprintln(stdout, "netman: updated newman.yaml")
	}
	if p.piece {
		fmt.Fprintf(stdout, "netman: generated the code (%d files changed)\n", changed)
	}
	return nil
}

// With a guard, capture all destinations before verifying the module. The CLI
// instead applies each output in order as it did before guarded writes.
func applyGenerated(txn *pipeline.FileTransaction, files []gen.File, verify func() error, owner ...func(string, pipeline.FileState) error) (int, error) {
	type update struct {
		name   string
		before pipeline.FileState
		source []byte
	}
	var updates []update
	changed := 0
	write := func(f update) error {
		if err := txn.Set(f.name, f.before, f.source, 0o644); err != nil {
			return err
		}
		changed++
		return nil
	}
	for _, f := range files {
		name, err := pipeline.LocalPath(txn.Root, f.Path)
		if err != nil {
			return changed, err
		}
		before, err := pipeline.ReadLocal(txn.Root, name)
		if err != nil {
			return changed, err
		}
		if len(owner) > 0 {
			if err := owner[0](f.Path, before); err != nil {
				return changed, err
			}
		} else if before.Info != nil {
			if owns := pipeline.MCPOwner(name); owns != nil && !owns(before.Data) {
				return changed, fmt.Errorf("netman: %s was not generated by netman; move it or rename it", f.Path)
			}
		}
		if pipeline.FileStatus(f.Source, before.Data, before.Info != nil) == string(gen.UpToDate) {
			continue
		}
		file := update{name, before, f.Source}
		if verify != nil {
			updates = append(updates, file)
		} else if err := write(file); err != nil {
			return changed, err
		}
	}
	if verify != nil {
		if err := verify(); err != nil {
			return changed, err
		}
	}
	for _, f := range updates {
		if err := write(f); err != nil {
			return changed, err
		}
	}
	return changed, nil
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
