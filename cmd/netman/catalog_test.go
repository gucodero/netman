package main

import (
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/catalog"
	"github.com/gucodero/netman/internal/testmod"
)

func catalogCommand(t *testing.T, dir string, status int, args ...string) string {
	t.Helper()
	code, stdout, stderr := netman(dir, append([]string{"catalog"}, args...)...)
	if code != status || stdout != "" {
		t.Fatalf("catalog %v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
	}
	return stderr
}

func readCatalogFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func catalogGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want := readCatalogFile(t, path); !bytes.Equal(got, want) {
		t.Errorf("%s differs from golden; run go test ./cmd/netman -run TestCatalog -update to review changes", name)
	}
}

func catalogPieces(t *testing.T, src []byte) map[string]catalog.Piece {
	t.Helper()
	pieces, err := catalog.Load(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]catalog.Piece)
	type edge struct {
		from, to, evidence string
	}
	uses, usedBy := make(map[edge]string), make(map[edge]string)
	last := ""
	for _, p := range pieces {
		if p.ID <= last || p.At == "" || filepath.IsAbs(p.At) || strings.Contains(p.At, "\\") {
			t.Errorf("invalid ID order or location: %+v", p)
		}
		last = p.ID
		byID[p.ID] = p
		for _, e := range p.Uses {
			key := edge{p.ID, e.ID, e.Evidence}
			if _, exists := uses[key]; exists {
				t.Errorf("duplicate edge: %+v", key)
			}
			uses[key] = e.At
		}
		for _, e := range p.UsedBy {
			key := edge{e.ID, p.ID, e.Evidence}
			if _, exists := usedBy[key]; exists {
				t.Errorf("duplicate inverse edge: %+v", key)
			}
			usedBy[key] = e.At
		}
	}
	if !maps.Equal(uses, usedBy) {
		t.Error("usedBy is not the exact inverse of uses")
	}
	for e, at := range uses {
		if byID[e.to].ID == "" || e.evidence == "" || filepath.IsAbs(at) || strings.Contains(at, "\\") {
			t.Errorf("invalid edge: %+v at %q", e, at)
		}
	}
	return byID
}

func TestCatalog(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators")
	}
	source := filepath.Join("testdata", "catalog")
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	newGo(t, dir, "mod", "edit", "-tool=github.com/gucodero/netman/cmd/netman")
	newGo(t, dir, "mod", "tidy")
	before := newSnapshot(t, dir)
	if msg := catalogCommand(t, dir, 1, "-check", "./..."); !strings.Contains(msg, "catalog.jsonl is missing") {
		t.Fatal(msg)
	}
	if !reflect.DeepEqual(before, newSnapshot(t, dir)) {
		t.Fatal("check wrote files")
	}
	catalogCommand(t, dir, 0, "./...")
	path := filepath.Join(dir, "catalog.jsonl")
	got := readCatalogFile(t, path)
	catalogGolden(t, "catalog.jsonl", got)
	pieces := catalogPieces(t, got)

	const (
		controller = "internal/orders/api.OrdersController"
		create     = "internal/orders/usecase.CreateOrderUseCase"
		stock      = "internal/inventory/usecase.CheckStockUseCase"
		port       = "internal/orders/domain.OrderRepository"
		impl       = "internal/orders/data.SQLRepository"
		datasource = "internal/orders/data/datasource.SQLDataSource"
	)
	hasEdge := func(from, to, evidence string) bool {
		return slices.ContainsFunc(pieces[from].Uses, func(e catalog.Relation) bool {
			return e.ID == to && e.Evidence == evidence
		})
	}
	for _, e := range [][3]string{
		{"route:CreateOrder", create, "call"},
		{"route:OrdersControllerStock", stock, "call"},
		{controller, create, "injection"},
		{controller, stock, "injection"},
		{create, port, "injection"},
		{create, port, "interfaceCall"},
		{port, impl, "binding"},
		{impl, datasource, "injection"},
	} {
		if !hasEdge(e[0], e[1], e[2]) {
			t.Errorf("no %s edge from %s to %s", e[2], e[0], e[1])
		}
	}
	if hasEdge("route:CreateOrder", stock, "call") || hasEdge("route:OrdersControllerStock", create, "call") {
		t.Error("route inherited the calls of another handler")
	}
	if p := pieces["route:CreateOrder"]; p.MCPName != "orders_create" || p.Feature != "orders" {
		t.Errorf("unexpected route: %+v", p)
	}
	if p := pieces[stock]; p.Feature != "inventory" || p.Kind != "usecase" {
		t.Errorf("unexpected stock use case: %+v", p)
	}

	for id, want := range map[string]string{
		"route:CreateOrder":            "orders_create",
		"route:OrdersControllerStatus": "orders_status",
		"route:OrdersControllerStock":  "",
	} {
		if p := pieces[id]; p.ID != id || p.MCPName != want {
			t.Errorf("%s: want mcpName %q, got %+v", id, want, p)
		}
	}
	if !hasEdge(".a", ".x", "reference") || !hasEdge(".b", ".y", "reference") ||
		hasEdge(".a", ".y", "reference") || hasEdge(".b", ".x", "reference") {
		t.Error("initializers were not attributed to their own names")
	}
	if pieces[".Kept"].ID == "" {
		t.Error("unmarked _gen.go file was excluded")
	}
	if pieces["internal/orders/usecase.GeneratedUseCase"].ID != "" ||
		pieces["internal/orders/usecase.GeneratedHelper"].ID != "" ||
		hasEdge(create, "internal/orders/usecase.GeneratedUseCase", "injection") {
		t.Error("unexpected catalog of generated dependency")
	}

	const collection = "module:ext:github.com/gucodero/newman.All[internal/orders/domain.OrderRepository]"
	if pieces[collection].Kind != "collection" || !hasEdge(create, collection, "injection") {
		t.Errorf("missing collection piece or injection edge: %+v", pieces[collection])
	}

	const cache = "internal/orders/data/datasource.Cache[internal/orders/domain.Order]"
	if pieces[cache].Kind != "module" || !hasEdge(impl, cache, "injection") {
		t.Errorf("missing synthetic local type or injection edge: %+v", pieces[cache])
	}

	catalogCommand(t, dir, 0, "-md")
	// Flag paths override the default module-root destination.
	md := readCatalogFile(t, filepath.Join(dir, "catalog.md"))
	catalogGolden(t, "catalog.md", md)
	catalogCommand(t, dir, 0, "-md", "-check")
	catalogCommand(t, dir, 0, "-check", "./...")
	catalogCommand(t, dir, 0, "-out", "again.jsonl")
	if again := readCatalogFile(t, filepath.Join(dir, "again.jsonl")); !bytes.Equal(got, again) {
		t.Error("repeated run changed the catalog")
	}
	other := t.TempDir()
	if err := os.CopyFS(other, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	catalogCommand(t, filepath.Join(other, "cmd", "server"), 0, "-check", "./...", "../../internal/...", "../..")
	catalogCommand(t, other, 0, "-check", "./...")

	t.Run("linked root and external file", func(t *testing.T) {
		linked := filepath.Join(t.TempDir(), "app")
		if err := os.Symlink(other, linked); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		catalogCommand(t, linked, 0, "-check")
		external := t.TempDir()
		// A line directive may not turn an external source file into a piece.
		newWrite(t, external, "external.go", "package catalogfixture\n//line symbols.go:20\nvar External int\n")
		if err := os.Symlink(filepath.Join(external, "external.go"), filepath.Join(other, "external.go")); err != nil {
			t.Fatal(err)
		}
		// A local reference makes a successful run depend on Go loading the link.
		newWrite(t, other, "external_ref.go", "package catalogfixture\nvar _ = External\n")
		catalogCommand(t, linked, 0, "-check")
		for _, name := range []string{"external.go", "external_ref.go"} {
			if err := os.Remove(filepath.Join(other, name)); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("module rename", func(t *testing.T) {
		renamed := t.TempDir()
		if err := os.CopyFS(renamed, os.DirFS(other)); err != nil {
			t.Fatal(err)
		}
		if err := filepath.WalkDir(renamed, func(path string, ent fs.DirEntry, err error) error {
			if err != nil || ent.IsDir() {
				return err
			}
			if filepath.Ext(path) != ".go" && filepath.Ext(path) != ".yaml" && ent.Name() != "go.mod" {
				return nil
			}
			src := readCatalogFile(t, path)
			return os.WriteFile(path, bytes.ReplaceAll(src, []byte("example.com/app"), []byte("example.org/renamed")), 0o644)
		}); err != nil {
			t.Fatal(err)
		}
		catalogCommand(t, renamed, 0, "-check")
	})
	t.Run("workspace", func(t *testing.T) {
		sibling := t.TempDir()
		newWrite(t, sibling, "go.mod", "module example.com/app/other\n\ngo 1.26.0\n")
		newWrite(t, sibling, "other.go", "package other\nvar Other int\n")
		work := filepath.Join(t.TempDir(), "go.work")
		t.Setenv("GOWORK", work)
		newGo(t, filepath.Dir(work), "work", "init", other, sibling)
		catalogCommand(t, other, 0, "-check", "./...", "example.com/app/other")
	})

	t.Run("local and external generic arguments with the same relative path", func(t *testing.T) {
		app := t.TempDir()
		if err := os.CopyFS(app, os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
		external := t.TempDir()
		newWrite(t, external, "go.mod", "module example.org/lib\n\ngo 1.26.0\n")
		newWrite(t, external, "type.go", "package lib\ntype T struct{}\n")
		newWrite(t, app, "example.org/lib/type.go", "package lib\ntype T struct{}\n")
		newGo(t, app, "mod", "edit", "-require=example.org/lib@v0.0.0", "-replace=example.org/lib="+external)
		newWrite(t, app, "generic.go", `package catalogfixture

import (
	local "example.com/app/example.org/lib"
	external "example.org/lib"
)

type Store[T any] struct{}

func NewLocalStoreSingleton() *Store[local.T] { return &Store[local.T]{} }
func NewExternalStoreSingleton() *Store[external.T] { return &Store[external.T]{} }
`)
		catalogCommand(t, app, 0)
		pieces := catalogPieces(t, readCatalogFile(t, filepath.Join(app, "catalog.jsonl")))
		for id, provider := range map[string]string{
			".Store[example.org/lib.T]":     ".NewLocalStoreSingleton",
			".Store[ext:example.org/lib.T]": ".NewExternalStoreSingleton",
		} {
			piece := pieces[id]
			if piece.Kind != "module" || !slices.ContainsFunc(piece.Uses, func(r catalog.Relation) bool {
				return r.ID == provider && r.Evidence == "provider"
			}) {
				t.Errorf("%s: expected module using %s, got %+v", id, provider, piece)
			}
		}
	})

	const handlerFile = "internal/orders/api/orders.go"
	handler := readCatalogFile(t, filepath.Join(dir, handlerFile))
	newWrite(t, dir, handlerFile, strings.Replace(string(handler), "Create creates an order.", "Create places a new order.", 1))
	before = newSnapshot(t, dir)
	if msg := catalogCommand(t, dir, 1, "-check", "./..."); !strings.Contains(msg, "out-of-date") {
		t.Fatal(msg)
	}
	if !reflect.DeepEqual(before, newSnapshot(t, dir)) {
		t.Fatal("check repaired drift or wrote other files")
	}
	t.Run("route ID collision", func(t *testing.T) {
		newWrite(t, dir, handlerFile, strings.Replace(string(handler), "id=CreateOrder", "id=OrdersControllerStock", 1))
		msg := catalogCommand(t, dir, 1)
		if !strings.Contains(msg, `duplicate catalog route id "route:OrdersControllerStock"`) ||
			strings.Count(msg, handlerFile+":") != 2 {
			t.Fatal(msg)
		}
		if !bytes.Equal(got, readCatalogFile(t, path)) {
			t.Error("collision changed the destination")
		}
	})
	t.Run("broken package", func(t *testing.T) {
		newWrite(t, dir, handlerFile, string(handler))
		newWrite(t, dir, "broken.go", "package catalogfixture\nvar _ = undefinedInPackage\n")
		before := newSnapshot(t, dir)
		if msg := catalogCommand(t, dir, 1); !strings.Contains(msg, "undefinedInPackage") {
			t.Fatal(msg)
		}
		if !reflect.DeepEqual(before, newSnapshot(t, dir)) {
			t.Error("failed catalog changed the destination or another file")
		}
	})

}

func TestCatalogOrders(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators")
	}
	path := filepath.Join(t.TempDir(), "orders.jsonl")
	catalogCommand(t, repo(t, "examples", "orders"), 0, "-out", path, "./...")
	got := readCatalogFile(t, path)
	catalogGolden(t, "catalog-orders.jsonl", got)
	for _, p := range catalogPieces(t, got) {
		wantFeature := ""
		if strings.HasPrefix(p.Kind, "mcp") {
			wantFeature = "orders"
		}
		if p.Feature != wantFeature || !strings.HasPrefix(p.At, "examples/orders/") {
			t.Errorf("unexpected feature or path: %+v", p)
		}
	}
}

func TestCatalogInitAndNew(t *testing.T) {
	if testing.Short() {
		t.Skip("initializes an application and runs the generators")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	for _, args := range [][]string{
		{"init"}, {"new", "feature", "orders"}, {"new", "controller", "orders", "Orders"},
		{"new", "repository", "--source", "local", "orders", "Stock"}, {"new", "usecase", "orders", "CreateOrder"},
	} {
		if code, stdout, stderr := netman(dir, args...); code != 0 {
			t.Fatalf("%v: exit %d\n%s\n%s", args, code, stdout, stderr)
		}
	}
	catalogCommand(t, dir, 0, "./...")
	pieces := catalogPieces(t, readCatalogFile(t, filepath.Join(dir, "catalog.jsonl")))
	for suffix, kind := range map[string]string{
		"/orders/domain.ErrNotFound":                   "domainError",
		"/orders/domain.Stock":                         "entity",
		"/orders/domain.StockRepository":               "repository",
		"/orders/data.StockRepository":                 "repositoryImplementation",
		"/orders/data/datasource.StockLocalDataSource": "datasource",
		"/orders/usecase.CreateOrderUseCase":           "usecase",
		"/orders/api.OrdersController":                 "controller",
	} {
		if p := pieces["internal"+suffix]; p.Kind != kind || p.Feature != "orders" {
			t.Errorf("%s: want %s in orders, got %+v", suffix, kind, p)
		}
	}
	catalogCommand(t, dir, 0, "-check")
}
