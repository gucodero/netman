package analysis

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/gucodero/netman/internal/diag"
	"golang.org/x/tools/go/packages"
)

var featureName = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z][a-z0-9]*)*$`)

func isFeature(name string) bool {
	return name != "platform" && !token.IsKeyword(name) && featureName.MatchString(name)
}

// hasLayers looks at the module tree independently of the loaded packages
// and the build constraints. ReadDir does not follow directory symlinks.
func hasLayers(root string) bool {
	internal := filepath.Join(root, "internal")
	if info, err := os.Lstat(internal); err != nil || !info.IsDir() {
		return false
	}
	features, _ := os.ReadDir(internal)
	if hasModuleFile(internal) {
		return false
	}
	fset := token.NewFileSet()
	for _, feature := range features {
		if !feature.IsDir() || !isFeature(feature.Name()) {
			continue
		}
		base := filepath.Join(internal, feature.Name())
		dir := filepath.Join(base, "usecase")
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() || hasModuleFile(base) || hasModuleFile(dir) {
			continue
		}
		files, _ := os.ReadDir(dir)
		for _, file := range files {
			name := file.Name()
			if !file.Type().IsRegular() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
				strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				continue
			}
			src, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.PackageClauseOnly|parser.ParseComments)
			if err == nil && src.Name.Name == "usecase" && !ast.IsGenerated(src) {
				return true
			}
		}
	}
	return false
}

func hasModuleFile(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, "go.mod"))
	return err == nil
}

// layerOf also classifies descendants, which inherit the import boundary
// but do not emit warnings of their own.
func layerOf(path string) (feature, layer string, direct bool) {
	parts := strings.Split(path, "/")
	if len(parts) < 3 || parts[0] != "internal" || !isFeature(parts[1]) {
		return "", "", false
	}
	switch parts[2] {
	case "domain", "usecase", "data", "api":
		if parts[2] == "data" && len(parts) >= 4 && parts[3] == "datasource" {
			return parts[1], "data/datasource", len(parts) == 4
		}
		return parts[1], parts[2], len(parts) == 3
	}
	return "", "", false
}

func under(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

const narrowStd = "standard library except net/http and database/sql (including their subpackages)"

var allowedLayerImports = map[string]string{
	"domain":          narrowStd + ", internal/platform/clock, and any domain",
	"usecase":         narrowStd + ", any domain, and another feature's usecase",
	"data":            narrowStd + ", its own domain and datasource, and internal/platform",
	"data/datasource": "standard library, its own domain, internal/platform, and external dependencies",
	"api":             "standard library, any domain or usecase, and the netman runtime",
}

func allowsLayerImport(feature, layer, path, local string, std, external bool) bool {
	if std {
		return layer == "api" || layer == "data/datasource" ||
			!under(path, "net/http") && !under(path, "database/sql")
	}
	target, dest, _ := layerOf(local)
	switch layer {
	case "domain":
		return dest == "domain" || under(local, "internal/platform/clock")
	case "usecase":
		return dest == "domain" || dest == "usecase" && target != feature
	case "data":
		return target == feature && (dest == "domain" || dest == "data/datasource") || under(local, "internal/platform")
	case "data/datasource":
		return external || target == feature && dest == "domain" || under(local, "internal/platform")
	case "api":
		return dest == "domain" || dest == "usecase" || path == runtimePath || path == runtimePath+"/mcp"
	}
	return false
}

func (a *analyzer) checkLayers(pkgs []*packages.Package) {
	mod := a.out.Module
	if mod == nil || mod.Dir == "" || !hasLayers(mod.Dir) {
		return
	}

	for _, pkg := range pkgs {
		if pkg.Module == nil || pkg.Module.Path != mod.Path {
			continue
		}
		relative, inModule := strings.CutPrefix(pkg.PkgPath, mod.Path+"/")
		if !inModule {
			continue
		}
		feature, layer, direct := layerOf(relative)
		if !direct {
			continue
		}
		syntax := make(map[string]*ast.File, len(pkg.Syntax))
		for _, file := range pkg.Syntax {
			syntax[pkg.Fset.PositionFor(file.Pos(), false).Filename] = file
		}
		for _, path := range pkg.GoFiles {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			file := syntax[path]
			if file == nil {
				// cgo can replace the original AST with generated files.
				var src any
				if data, ok := a.cfg.Overlay[path]; ok {
					src = data
				}
				var err error
				file, err = parser.ParseFile(pkg.Fset, path, src, parser.ParseComments)
				if err != nil {
					continue
				}
			}
			if ast.IsGenerated(file) {
				continue
			}
			for _, imp := range file.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				dep := pkg.Imports[path]
				if dep == nil || len(dep.GoFiles) == 0 {
					continue
				}
				// In module mode, standard packages have files but no module.
				std := dep.Module == nil
				own := !std && dep.Module.Path == mod.Path
				local := ""
				if own {
					if relative, ok := strings.CutPrefix(dep.PkgPath, mod.Path+"/"); ok {
						local = relative
					}
				}
				if !allowsLayerImport(feature, layer, path, local, std, !own) {
					d := a.diags.Report(diag.LayerImport, pkg.Fset.Position(imp.Path.Pos()), "layer %s cannot import %s", layer, path)
					d.Details = []string{fmt.Sprintf("feature %s: %s allows %s", feature, layer, allowedLayerImports[layer])}
				}
			}
			if layer == "domain" {
				a.checkDomainTags(pkg.Fset, file)
			}
		}
	}
}

func (a *analyzer) checkDomainTags(fset *token.FileSet, file *ast.File) {
	ast.Inspect(file, func(node ast.Node) bool {
		st, ok := node.(*ast.StructType)
		if !ok {
			return true
		}
		for _, field := range st.Fields.List {
			if field.Tag == nil {
				continue
			}
			tag, _ := strconv.Unquote(field.Tag.Value)
			for _, key := range []string{"json", "db"} {
				if _, ok := reflect.StructTag(tag).Lookup(key); ok {
					a.diags.Report(diag.DomainTag, fset.Position(field.Tag.Pos()), "domain field declares a %s tag; move it to an api or datasource type", key)
				}
			}
		}
		return true
	})
}
