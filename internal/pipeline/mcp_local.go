package pipeline

import (
	"context"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	newman "github.com/gucodero/newman/gen"
	tagman "github.com/gucodero/tagman/gen"
	"golang.org/x/tools/go/packages"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/diag"
	"github.com/gucodero/netman/internal/entry"
)

// LoadLocalMCP selects the importable packages and one command, then runs the
// generators with the module's rules. Other commands keep their own graphs.
func LoadLocalMCP(ctx context.Context, root, dir string, overlay map[string][]byte) (*Loaded, error) {
	tags := analysis.TagsFlag(root, nil)
	list, err := entry.Load(ctx, root, tags, packages.NeedModule, overlay, []string{"./..."})
	if err != nil {
		return nil, err
	}
	selected, targetPkg := targetPackages(list, root, dir)
	if targetPkg == nil {
		return nil, fmt.Errorf("no main package at %s", dir)
	}
	target := targetPkg.PkgPath
	patterns := packagePatterns(selected)
	blank := make(map[string][]byte)
	for _, pkg := range selected {
		for _, path := range slices.Concat(pkg.GoFiles, pkg.IgnoredFiles) {
			base := filepath.Base(path)
			if base != newman.StructsFilename && !(pkg == targetPkg && base == newman.DefaultFilename) {
				continue
			}
			if src, _ := os.ReadFile(path); newman.IsGenerated(src) {
				blank[path] = fmt.Appendf(nil, "package %s\n", pkg.Name)
			}
		}
	}
	ncfg := newman.Config{Dir: root, Patterns: patterns, TargetPackage: target, NoVerify: true}
	tres, err := tagman.Run(ctx, tagman.Config{Dir: root, Patterns: patterns, NoVerify: true,
		Overlay: merge(overlay, blank), Pending: newman.Declares(ncfg)})
	if err != nil {
		return nil, err
	}
	diags := fromTagman(tres.Diagnostics)
	if !tres.OK() {
		extra, err := configErrors(ctx, ncfg, tres.Diagnostics, overlay)
		return failed(append(diags, extra...)), err
	}
	ncfg.Overlay = merge(overlay, tres.Overlay())
	const typed = packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports | packages.NeedDeps | packages.NeedModule
	pkgs, err := entry.Load(ctx, root, tags, typed, merge(ncfg.Overlay, blank), patterns)
	if err != nil {
		return nil, err
	}
	var out *packages.Package
	for _, pkg := range pkgs {
		if pkg.PkgPath == target {
			out = pkg
			break
		}
	}
	if out == nil || out.Types == nil {
		return nil, fmt.Errorf("could not load types for %s", target)
	}
	if !localMCPEntryUsed(out) {
		return nil, fmt.Errorf("%s must call servePinnedMCP to configure and serve local MCP operations", dir)
	}
	scan, scanDiags := analysis.ScanLocalMCP(pkgs, out)
	diags = append(diags, FromList(scanDiags)...)
	if diags.HasErrors() {
		return failed(diags), nil
	}
	roots, positions := scan.Roots()
	ncfg.Roots = roots
	nres, err := newman.Run(ctx, ncfg)
	if err != nil {
		return nil, err
	}
	nres.Diagnostics = omitUnusedSharedMCP(nres.Diagnostics, targetPkg.Module)
	diags = append(diags, localNewmanDiagnostics(nres.Diagnostics, scan, positions)...)
	if diags.HasErrors() {
		return failed(diags), nil
	}
	if nres.Program.Application != nil {
		return failed(append(diags, Diagnostic{File: out.GoFiles[0], Severity: "error",
			Code: string(diag.BadMCPHook), Doc: diag.DocURL, Message: "use NetmanMCP instead of NewmanApplication in the standalone mcp command"})), nil
	}
	prog, bindDiags := scan.Bind(nres.Program)
	diags = append(diags, FromList(bindDiags)...)
	if diags.HasErrors() {
		return failed(diags), nil
	}
	return &Loaded{Program: prog, Diagnostics: sorted(diags), Tagman: tres, Newman: nres,
		Dir: root, Patterns: patterns, Tags: tags}, nil
}

// targetPackages keeps module libraries and the selected command.
func targetPackages(list []*packages.Package, root, dir string) ([]*packages.Package, *packages.Package) {
	var selected []*packages.Package
	var target *packages.Package
	for _, pkg := range list {
		if pkg.Module == nil || pkg.Module.Dir != root || len(pkg.GoFiles) == 0 {
			continue
		}
		if filepath.Dir(pkg.GoFiles[0]) == dir && pkg.Name == "main" {
			target = pkg
		} else if pkg.Name == "main" {
			continue
		}
		selected = append(selected, pkg)
	}
	return selected, target
}

func packagePatterns(pkgs []*packages.Package) []string {
	patterns := make([]string, 0, len(pkgs))
	for _, pkg := range pkgs {
		patterns = append(patterns, pkg.PkgPath)
	}
	slices.Sort(patterns)
	return patterns
}

func localMCPEntryUsed(pkg *packages.Package) bool {
	if pkg.TypesInfo == nil {
		return false
	}
	entry := pkg.Types.Scope().Lookup("servePinnedMCP")
	if entry == nil {
		return false
	}
	for _, object := range pkg.TypesInfo.Uses {
		if object == entry {
			return true
		}
	}
	return false
}

func localNewmanDiagnostics(ds newman.Diagnostics, scan *analysis.LocalMCP, positions map[string]token.Position) Diagnostics {
	out := fromNewman(ds)
	for _, d := range fromNewman(ds) {
		switch d.Code {
		case "NM409":
			key, _ := strings.CutPrefix(d.Message, "no module matches root ")
			if pos := positions[key]; pos.IsValid() {
				d.File, d.Line, d.Column = pos.Filename, pos.Line, pos.Column
			}
			if scan.IsReceiver(key) {
				d.Code, d.Doc = string(diag.MCPModule), diag.DocURL
				d.Message = "mcp receiver needs a struct module rule in newman.yaml"
				out = append(out, d)
				continue
			}
			fallthrough
		case "NM401", "NM402", "NM403", "NM408", "NM501", "NM502", "NM302", "NM303", "NM304", "NM305", "NM306", "NM410":
			d.Details = append([]string{d.Message}, d.Details...)
			d.Code, d.Doc = string(diag.MCPDependency), diag.DocURL
			d.Message = "mcp operation dependency is unavailable in this process or requires an http request"
			out = append(out, d)
		}
	}
	return out
}
