package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Description is the documentation of a Go declaration.
type Description struct {
	Text string
	Pos  token.Position
}

// Descriptions indexes documentation by the object at its declaration.
type Descriptions map[types.Object]Description

// Lookup also works for fields of instantiated generic structs.
func (d Descriptions) Lookup(obj types.Object) Description {
	if field, ok := obj.(*types.Var); ok && field != nil {
		obj = field.Origin()
	}
	return d[obj]
}

// commentText preserves paragraphs and removes Go-style directives.
func commentText(doc *ast.CommentGroup) string {
	return strings.TrimSpace(doc.Text())
}

func collectDescriptions(roots []*packages.Package, out *packages.Package) Descriptions {
	docs := make(Descriptions)
	packages.Visit(roots, func(pkg *packages.Package) bool {
		if pkg.Module != nil && out.Module != nil && pkg.Module.Path == out.Module.Path {
			for _, file := range pkg.Syntax {
				docs.collect(pkg, file)
			}
		}
		return true
	}, nil)
	return docs
}

func (d Descriptions) collect(pkg *packages.Package, file *ast.File) {
	add := func(obj types.Object, doc *ast.CommentGroup) {
		if obj == nil {
			return
		}
		if text := commentText(doc); text != "" {
			d[obj] = Description{Text: text, Pos: pkg.Fset.Position(obj.Pos())}
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.GenDecl:
			if node.Tok == token.TYPE {
				for _, spec := range node.Specs {
					t := spec.(*ast.TypeSpec)
					doc := t.Doc
					if !node.Lparen.IsValid() {
						doc = node.Doc
					}
					add(pkg.TypesInfo.Defs[t.Name], doc)
				}
			}
		case *ast.StructType:
			st, ok := pkg.TypesInfo.TypeOf(node).(*types.Struct)
			if !ok {
				break
			}
			i := 0
			for _, field := range node.Fields.List {
				for range max(1, len(field.Names)) {
					add(st.Field(i), field.Doc)
					i++
				}
			}
		}
		return true
	})
}
