package pipeline

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"

	"golang.org/x/mod/modfile"

	newman "github.com/gucodero/newman/gen"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/codegen"
)

func ownMCPHeader(root, path string) []byte {
	header := analysis.Header
	switch filepath.Base(path) {
	case newman.DefaultFilename:
		header = newman.Header
	case analysis.Filename, analysis.MCPOwnFilename, codegen.ScopeFilename:
	default:
		return nil
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	gomod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil
	}
	module := modfile.ModulePath(gomod)
	if module == "" {
		return nil
	}
	return []byte(header + "\n// netman: mcp command " + module + "/" + filepath.ToSlash(rel) + ".\n")
}

// MarkOwnMCP binds private generated files to their command and reserved name.
func MarkOwnMCP(root, path string, src []byte) []byte {
	_, rest, _ := bytes.Cut(src, []byte("\n"))
	return append(ownMCPHeader(root, path), rest...)
}

// OwnsMCPPrivate checks the destination, generator header and package clause.
func OwnsMCPPrivate(root, path string, src []byte) bool {
	header := ownMCPHeader(root, path)
	if header == nil || !bytes.HasPrefix(src, header) {
		return false
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, src, parser.PackageClauseOnly)
	return err == nil && file.Name.Name == "main"
}

var ownMCPPrivateNames = [...]string{analysis.Filename, analysis.MCPOwnFilename, codegen.ScopeFilename, newman.DefaultFilename}

// hasMCPDestination keeps private files out of the API's cleanup even when
// their marker names another owner. It does not authorize any write or removal.
func hasMCPDestination(dir string, read func(string) []byte) bool {
	for _, base := range ownMCPPrivateNames {
		header, rest, _ := bytes.Cut(read(filepath.Join(dir, base)), []byte("\n"))
		if string(header) != analysis.Header && string(header) != newman.Header {
			continue
		}
		marker, _, _ := bytes.Cut(rest, []byte("\n"))
		if bytes.HasPrefix(marker, []byte("// netman: mcp command ")) || string(marker) == "// netman: mcp command." {
			return true
		}
	}
	return false
}

func ownedMCPFiles(root, dir string, read func(string) []byte) []string {
	var files []string
	for _, base := range ownMCPPrivateNames {
		path := filepath.Join(dir, base)
		if OwnsMCPPrivate(root, path, read(path)) {
			files = append(files, path)
		}
	}
	return files
}
