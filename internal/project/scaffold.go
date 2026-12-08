package project

import (
	"bytes"
	_ "embed"
	"fmt"
	"go/ast"
	"go/build"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
)

//go:embed new.go.tmpl
var scaffoldTemplates string

var scaffoldTemplate = template.Must(template.New("scaffold").Funcs(template.FuncMap{
	"lastIndex":  func(s []string) int { return len(s) - 1 },
	"sourceType": func(source string) string { return sourceTypes[source].Type },
}).Parse(scaffoldTemplates))

type sourceType struct {
	Type, Representation, FileSuffix string
}

var sourceTypes = map[string]sourceType{
	"local":    {"Local", "Row", "row"},
	"postgres": {"Postgres", "Row", "row"},
	"http":     {"HTTP", "Response", "response"},
	"cache":    {"Cache", "Entry", "entry"},
}

func dataSourceName(name, source string) string {
	return name + sourceTypes[source].Type + "DataSource"
}

type scaffoldData struct {
	Import, Feature, Name, Slug, Private string
	NotFoundDetail                       string
	Layer, Purpose                       string
	ExistingModel                        bool
	Sources                              []string
	Source, DataSource, Representation   string
}

type scaffoldFile struct {
	path, template string
	shared         bool
	data           scaffoldData
}

func scaffold(dir, module string, r NewRequest, domainFiles []string) ([]newFile, error) {
	base := filepath.Join("internal", r.Feature)
	data := scaffoldData{Import: module + "/internal/" + r.Feature, Feature: r.Feature, Name: r.Name, Sources: r.Sources, NotFoundDetail: "not found"}
	var planned []scaffoldFile
	add := func(path, tmpl string, shared bool) {
		planned = append(planned, scaffoldFile{path, tmpl, shared, data})
	}
	if r.Kind == "feature" {
		for _, layer := range []struct{ dir, pkg, purpose string }{
			{"domain", "domain", "models and rules"},
			{"usecase", "usecase", "operations"},
			{"data", "data", "repositories"},
			{"data/datasource", "datasource", "integrations"},
			{"api", "api", "HTTP endpoints"},
		} {
			data.Layer, data.Purpose = layer.pkg, layer.purpose
			add(layer.dir+"/doc.go", "doc", false)
		}
	} else {
		parts := words.FindAllString(r.Name, -1)
		stem := strings.ToLower(strings.Join(parts, "_"))
		data.Slug = strings.ReplaceAll(stem, "_", "-")
		data.Private = strings.ToLower(parts[0]) + strings.Join(parts[1:], "")
		if r.Kind != "mcp" {
			add("domain/errors.go", "errors", true)
		}
		switch r.Kind {
		case "usecase":
			add("usecase/"+productionName(stem, "usecase"), "usecase", false)
		case "mcp":
			add("api/"+stem+"_mcp.go", "mcp", false)
		case "controller":
			add("api/problems.go", "problems", true)
			add("api/"+stem+"_controller.go", "controller", false)
			add("api/"+stem+"_dto.go", "dto", false)
			add("api/"+stem+"_mapper.go", "apiMapper", false)
		case "repository":
			hasType, err := modelExists(domainFiles, r.Name)
			if err != nil {
				return nil, err
			}
			data.ExistingModel = hasType
			if !hasType {
				add("domain/"+productionName(stem, "model"), "model", false)
			}
			add("domain/"+stem+"_repository.go", "repositoryInterface", false)
			add("data/"+stem+"_repository.go", "repository", false)
			for _, source := range r.Sources {
				t := sourceTypes[source]
				data.Source = source
				data.DataSource = dataSourceName(r.Name, source)
				data.Representation = data.Private + t.Type + t.Representation
				prefix := "data/datasource/" + stem + "_" + source
				add(prefix+".go", "datasource", false)
				add(prefix+"_"+t.FileSuffix+".go", "representation", false)
				add(prefix+"_mapper.go", "dataMapper", false)
			}
		}
	}
	slices.SortFunc(planned, func(a, b scaffoldFile) int { return strings.Compare(a.path, b.path) })
	var files []newFile
	for _, f := range planned {
		rel := filepath.Join(base, filepath.FromSlash(f.path))
		exists, err := existingPath(dir, rel, false)
		if err != nil {
			return nil, err
		}
		if exists {
			if f.shared {
				continue
			}
			return nil, fmt.Errorf("%s already exists", rel)
		}
		var buf bytes.Buffer
		if err := scaffoldTemplate.ExecuteTemplate(&buf, f.template, f.data); err != nil {
			return nil, err
		}
		src, err := format.Source(buf.Bytes())
		if err != nil {
			return nil, fmt.Errorf("formatting %s: %w", rel, err)
		}
		files = append(files, newFile{rel, src})
	}
	return files, nil
}

// productionName keeps a scaffold visible to Go on every platform. A base
// ending in _test or a platform suffix would otherwise exclude it from
// some or all production builds.
func productionName(stem, role string) string {
	name := stem + ".go"
	buildContext := build.Context{
		OpenFile: func(string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("package scaffold\n")), nil
		},
	}
	if matches, _ := buildContext.MatchFile(".", name); matches && !strings.HasSuffix(stem, "_test") {
		return name
	}
	return stem + "_" + role + ".go"
}

func modelExists(files []string, name string) (bool, error) {
	fset := token.NewFileSet()
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return false, err
		}
		if file.Name.Name != "domain" {
			continue
		}
		for _, decl := range file.Decls {
			if types, ok := decl.(*ast.GenDecl); ok && types.Tok == token.TYPE {
				for _, spec := range types.Specs {
					if spec.(*ast.TypeSpec).Name.Name == name {
						return true, nil
					}
				}
			}
		}
	}
	return false, nil
}
