package pipeline

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	newman "github.com/gucodero/newman/gen"
	"golang.org/x/tools/go/packages"
)

func TestOmitUnusedSharedMCP(t *testing.T) {
	const shared = "version: 1\nrules:\n  - structs: \"*MCP\"\n    packages: \"example.com/app/internal/*/api\"\n    lifetime: auto\n"
	tests := []struct {
		name   string
		path   string
		config string
		omit   bool
	}{
		{"shared root rule", "newman.yaml", shared, true},
		{"different structs", "newman.yaml", strings.Replace(shared, "*MCP", "*OtherMCP", 1), false},
		{"different packages", "newman.yaml", strings.Replace(shared, "internal/*/api", "internal/*/other", 1), false},
		{"different lifetime", "newman.yaml", strings.Replace(shared, "auto", "singleton", 1), false},
		{"function selector", "newman.yaml", strings.Replace(shared, "structs:", "funcs:", 1), false},
		{"extra funcs field", "newman.yaml", shared + "    funcs: \"*MCP\"\n", false},
		{"shared nested rule", "cmd/server/newman.yaml", shared, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			module := &packages.Module{Dir: t.TempDir(), Path: "example.com/app"}
			root := filepath.Join(module.Dir, "newman.yaml")
			path := filepath.Join(module.Dir, filepath.FromSlash(tt.path))
			if path != root {
				if err := os.WriteFile(root, []byte(shared), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tt.config), 0o644); err != nil {
				t.Fatal(err)
			}

			otherWarning := newman.Diagnostic{File: root, Line: 3, Column: 5, Severity: "warning", Code: "NM601", Message: "another warning"}
			candidate := newman.Diagnostic{File: path, Line: 3, Column: 5, Severity: "warning", Code: "NM603", Message: "unused rule"}
			sameCodeError := newman.Diagnostic{File: root, Line: 3, Column: 5, Severity: "error", Code: "NM603", Message: "an error"}
			otherUnused := newman.Diagnostic{File: root, Line: 2, Column: 1, Severity: "warning", Code: "NM603", Message: "another unused rule"}
			providerError := newman.Diagnostic{Severity: "error", Code: "NM401", Message: "no provider"}
			input := newman.Diagnostics{otherWarning, candidate, sameCodeError, otherUnused, providerError}
			want := newman.Diagnostics{otherWarning, sameCodeError, otherUnused, providerError}
			if !tt.omit {
				want = slices.Clone(input)
			}
			if got := omitUnusedSharedMCP(input, module); !reflect.DeepEqual(got, want) {
				t.Errorf("filtered diagnostics = %+v, want %+v", got, want)
			}
		})
	}
}
