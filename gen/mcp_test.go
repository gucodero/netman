package gen

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/analysis"
)

func TestMCPGuideExample(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join("..", "site", "src", "content", "docs", "mcp", "exponer-rutas.mdx"))
	if err != nil {
		t.Fatal(err)
	}
	example, err := os.ReadFile(filepath.Join("..", "examples", "orders", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	_, orders, _ := strings.Cut(string(guide), "## Argumentos, resultados e IDs\n")
	_, afterFence, found := strings.Cut(orders, "```go\n")
	block, _, closed := strings.Cut(afterFence, "\n```")
	if !found || !closed || !strings.Contains(string(example), "\n"+block+"\n") {
		t.Fatal("the orders Go block in the MCP guide must match examples/orders/main.go")
	}
}

func TestMCPGeneration(t *testing.T) {
	slow(t)
	dir, err := filepath.Abs(filepath.Join("..", "examples", "orders"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Dir: dir, Patterns: []string{"./..."}}
	run := func() *Result {
		t.Helper()
		res, err := Run(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !res.OK() {
			t.Fatal(res.Diagnostics.Format(dir))
		}
		return res
	}
	res := run()
	check := func(want map[string]Status) {
		t.Helper()
		statuses, err := res.Check()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range statuses {
			name := filepath.Base(s.Path)
			if status, ok := want[name]; ok {
				if status != s.Status {
					t.Errorf("%s: got %s, want %s", name, s.Status, status)
				}
				delete(want, name)
			} else if s.Status != UpToDate {
				t.Errorf("%s unexpectedly %s", name, s.Status)
			}
		}
		if len(want) != 0 {
			t.Fatalf("files absent from check: %v", want)
		}
	}
	check(map[string]Status{analysis.MCPFilename: UpToDate, analysis.MCPManifest: UpToDate})
	if got := res.Program.Routes[0].MCP; got == nil || got.Name != "orders_create" || got.RouteID != "OrdersControllerCreate" {
		t.Fatalf("MCP selection = %+v", got)
	}
	mainFile := filepath.Join(dir, "main.go")
	src, err := os.ReadFile(mainFile)
	if err != nil {
		t.Fatal(err)
	}
	// OAuth metadata conflicts must be checked against HTTP-only routes too.
	withMetadata := bytes.Replace(src, []byte("//netman:mcp /mcp\n"),
		[]byte("//netman:openapi /spec\n//netman:mcp /mcp\n"), 1)
	withMetadata = append(withMetadata, []byte(`
//netman:delete /.well-known/oauth-protected-resource
func (*OrdersController) Metadata(_ context.Context, _ struct{}) (OrderOut, error) {
	return OrderOut{}, nil
}
`)...)
	cfg.Overlay = map[string][]byte{mainFile: withMetadata}
	generated := string(file(t, run(), analysis.MCPFilename).Source)
	_, composition, found := strings.Cut(generated, "return cfg.ComposeWithRoutes(api,")
	if !found || !strings.Contains(composition, `"/.well-known/oauth-protected-resource"`) ||
		!strings.Contains(composition, `"/spec"`) {
		t.Fatalf("compose does not check all HTTP routes:\n%s", generated)
	}

	base := res
	structFile := filepath.Join(dir, "internal", "orders", "api", "orders_mcp.go")
	structSrc, err := os.ReadFile(structFile)
	if err != nil {
		t.Fatal(err)
	}
	withoutStructs := bytes.ReplaceAll(structSrc, []byte("//netman:"), []byte("// formerly netman:"))
	cfg.Overlay = map[string][]byte{structFile: withoutStructs}
	res = run()
	check(map[string]Status{analysis.MCPFilename: OutOfDate})
	for _, name := range []string{analysis.Filename, "netman_gen_test.go", "openapi.json", analysis.MCPManifest} {
		if !bytes.Equal(file(t, base, name).Source, file(t, res, name).Source) {
			t.Errorf("%s changes when MCP declarations are removed", name)
		}
	}
	// With a mount and only struct operations, the v1 manifest lists no routes.
	cfg.Overlay = map[string][]byte{mainFile: bytes.ReplaceAll(src, []byte("//netman:mcp\n"), nil)}
	res = run()
	if manifest := string(file(t, res, analysis.MCPManifest).Source); !strings.Contains(manifest, `"routes": []`) ||
		len(res.Program.MCPOperations) < 4 {
		t.Fatalf("struct-only manifest or inspection: %s, %+v", manifest, res.Program.MCPOperations)
	}
	// Keep the named selection without a transport.
	src = bytes.ReplaceAll(src, []byte("//netman:mcp /mcp\n"), nil)
	cfg.Overlay = map[string][]byte{mainFile: src, structFile: withoutStructs}
	res = run()
	check(map[string]Status{analysis.Filename: OutOfDate, analysis.MCPFilename: OutOfDate, analysis.MCPManifest: UpToDate})
	// A controller opt-in with a local exclusion leaves no selected routes.
	src = bytes.ReplaceAll(src, []byte("type OrdersController struct"), []byte("//netman:mcp\ntype OrdersController struct"))
	cfg.Overlay[mainFile] = bytes.ReplaceAll(src, []byte("//netman:mcp\nfunc"), []byte("//netman:mcp -\nfunc"))
	res = run()
	check(map[string]Status{analysis.Filename: OutOfDate, analysis.MCPFilename: OutOfDate, analysis.MCPManifest: Stale})
	if res.Program.Routes[0].MCP != nil || len(file(t, res, analysis.MCPManifest).Source) != 0 {
		t.Fatal("the local exclusion kept the MCP route")
	}
	if got := file(t, res, analysis.MCPFilename).Source; string(got) != analysis.Header+"\n\npackage main\n" {
		t.Fatalf("retired Go file = %s", got)
	}
	// Applying the two MCP results leaves the extension in place.
	dst := t.TempDir()
	if err := os.CopyFS(dst, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	retired := &Result{}
	for _, name := range []string{analysis.MCPFilename, analysis.MCPManifest} {
		retired.Files = append(retired.Files, File{Path: filepath.Join(dst, name), Source: file(t, res, name).Source})
	}
	if err := retired.Write(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, analysis.MCPManifest)); !os.IsNotExist(err) {
		t.Fatalf("retired manifest still present: %v", err)
	}
	original, err := fs.ReadFile(os.DirFS(dir), "mcp.go")
	if err != nil {
		t.Fatal(err)
	}
	extension, err := os.ReadFile(filepath.Join(dst, "mcp.go"))
	if err != nil || !bytes.Equal(extension, original) {
		t.Fatalf("MCP extension changed: %v", err)
	}
	// Protect a user file created after the generation plan was computed.
	manifest := filepath.Join(dst, analysis.MCPManifest)
	foreign := []byte(`{"X-GENERATOR":"netman","owner":"application"}`)
	if err := os.WriteFile(manifest, foreign, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := retired.Write(); err == nil {
		t.Fatal("retirement accepted an unmarked replacement manifest")
	}
	if got, err := os.ReadFile(manifest); err != nil || !bytes.Equal(got, foreign) {
		t.Fatalf("unmarked replacement manifest changed: %q, %v", got, err)
	}
}

func TestMCPStructScopes(t *testing.T) { runFixture(t, "mcpstruct") }
