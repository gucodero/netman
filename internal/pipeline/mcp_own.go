package pipeline

import (
	"go/token"
	"path/filepath"
	"slices"
	"strings"

	newman "github.com/gucodero/newman/gen"
	"golang.org/x/tools/go/packages"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/diag"
)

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

func ownMCPNewmanDiagnostics(ds newman.Diagnostics, scan *analysis.MCPRoots, positions map[string]token.Position) Diagnostics {
	out := fromNewman(ds)
	for _, d := range out {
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
