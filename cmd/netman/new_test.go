package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/testmod"
)

func newWrite(t *testing.T, dir, name, contents string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			files[rel+"/"] = ""
			return nil
		}
		data, err := os.ReadFile(path)
		files[rel] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestNewUsage(t *testing.T) {
	for _, args := range [][]string{
		{}, {"unknown"}, {"feature", "Platform"}, {"feature", "platform"}, {"feature", "func"},
		{"feature", "aux"}, {"feature", "a__b"}, {"feature", "../orders"}, {"feature", "a/b"},
		{"usecase", "orders", "CreateOrderUseCase"}, {"usecase", "orders", "HTTPClient"},
		{"repository", "orders", "Stock"}, {"repository", "--source", "http,", "orders", "Stock"},
		{"repository", "--source", "http,http", "orders", "Stock"},
		{"repository", "--source", "postgres, http", "orders", "Stock"},
		{"repository", "--source", "sqlite", "orders", "Stock"},
		{"controller", "orders", "Con"}, {"controller", "orders", "Orders", "-dry-run"},
	} {
		code, stdout, stderr := netman(t.TempDir(), append([]string{"new"}, args...)...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
}

func TestNewFeature(t *testing.T) {
	dir := t.TempDir()
	newWrite(t, dir, "go.mod", "module example.com/app\n\ngo 1.26.0\n")
	newWrite(t, dir, "newman.yaml", "invalid YAML: [\n")
	before := newSnapshot(t, dir)
	code, out, stderr := netman(dir, "new", "feature", "-dry-run", "orders")
	if code != 0 || stderr != "" || strings.Count(out, "+++ internal/orders/") != 5 ||
		strings.Index(out, "api/doc.go") > strings.Index(out, "usecase/doc.go") ||
		!reflect.DeepEqual(before, newSnapshot(t, dir)) {
		t.Fatalf("dry-run: %d\n%s\n%s", code, out, stderr)
	}
	code, out, stderr = netman(dir, "new", "feature", "orders")
	after := newSnapshot(t, dir)
	if code != 0 || stderr != "" || strings.Count(out, "netman: created ") != 5 ||
		after["newman.yaml"] != before["newman.yaml"] || len(after) != len(before)+12 {
		t.Fatalf("scaffold: %d\n%s\n%s\n%v", code, out, stderr, after)
	}
	for _, layer := range []string{"api", "data", "data/datasource", "domain", "usecase"} {
		path := "internal/orders/" + layer + "/doc.go"
		if !strings.Contains(after[path], "package "+filepath.Base(layer)) {
			t.Errorf("%s: %s", path, after[path])
		}
	}
	for _, args := range [][]string{
		{"new", "feature", "orders"},
		{"new", "usecase", "missing", "CreateOrder"},
	} {
		if code, _, _ := netman(dir, args...); code != 1 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if !reflect.DeepEqual(after, newSnapshot(t, dir)) {
		t.Fatal("failed command changed the module")
	}
	if err := os.Symlink(filepath.Join(dir, "internal/orders"), filepath.Join(dir, "internal/linked")); err != nil {
		t.Fatal(err)
	}
	if code, _, msg := netman(dir, "new", "feature", "linked"); code != 1 || !strings.Contains(msg, "symbolic link") {
		t.Fatalf("symlink: %d %s", code, msg)
	}
	if err := os.Mkdir(filepath.Join(dir, "internal/Capitalized"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, msg := netman(dir, "new", "feature", "capitalized"); code != 1 || !strings.Contains(msg, "collides") {
		t.Fatalf("case collision: %d %s", code, msg)
	}
}

const newMain = `package main

import "github.com/gucodero/netman"

func main() { netman.Run() }
`

func newApp(t *testing.T, entry string) string {
	t.Helper()
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	newWrite(t, dir, filepath.Join(entry, "main.go"), newMain)
	newGo(t, dir, "mod", "download", "github.com/gucodero/newman", "github.com/gucodero/tagman")
	if code, _, msg := netman(dir, "new", "feature", "orders"); code != 0 {
		t.Fatalf("new feature: %s", msg)
	}
	return dir
}

func newGo(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func TestNewPieces(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators and compiles the resulting application")
	}
	for _, c := range []struct {
		kind, name, entry, file string
		flags                   []string
	}{
		{"usecase", "CreateOrder", ".", "usecase/create_order.go", nil},
		{"usecase", "RunTest", ".", "usecase/run_test_usecase.go", nil},
		{"repository", "Stock", "cmd/server", "data/stock_repository.go", []string{"--source", "postgres,http,cache"}},
		{"repository", "Greeting", "cmd/server", "data/greeting_repository.go", []string{"--source", "local"}},
		{"controller", "Orders", "cmd/server", "api/orders_controller.go", nil},
		{"mcp", "Orders", "cmd/server", "api/orders_mcp.go", nil},
		{"repository", "ProductLinux", ".", "data/product_linux_repository.go", []string{"--source", "http"}},
	} {
		t.Run(c.kind+"/"+c.name, func(t *testing.T) {
			dir := newApp(t, c.entry)
			if c.name == "Stock" {
				newWrite(t, dir, "internal/orders/domain/inventory.go", "package domain\n\ntype Stock string\n")
				newWrite(t, dir, "internal/orders/domain/errors.go", "package domain\n\nimport \"errors\"\n\nvar ErrNotFound = errors.New(\"missing\")\nvar ErrNotImplemented = errors.New(\"pending\")\n")
			}
			beforeYAML := "version: 1 # keep version\r\nrules: [] # keep rules\r\n# keep footer"
			newWrite(t, dir, "newman.yaml", beforeYAML)
			before := newSnapshot(t, dir)
			args := append([]string{"new", c.kind, "-dry-run"}, c.flags...)
			args = append(args, "orders", c.name)
			cwd := filepath.Join(dir, "internal/orders/usecase")
			code, out, msg := netman(cwd, args...)
			if code != 0 || msg != "" || !strings.Contains(out, "+++ b/newman.yaml") ||
				!strings.Contains(out, "-rules: [] # keep rules") ||
				!reflect.DeepEqual(before, newSnapshot(t, dir)) {
				t.Fatalf("dry-run: %d\n%s\n%s", code, out, msg)
			}
			args = append(args[:2], args[3:]...)
			code, out, msg = netman(cwd, args...)
			if code != 0 || !strings.Contains(out, "netman: updated newman.yaml") ||
				!strings.Contains(out, "netman: generated the code") ||
				strings.Contains(msg, "NM603") || strings.Contains(msg, "NT401") || strings.Contains(msg, "NT402") {
				t.Fatalf("new %s: %d\n%s\n%s", c.kind, code, out, msg)
			}
			after := newSnapshot(t, dir)
			if after["internal/orders/"+c.file] == "" || !strings.Contains(after["newman.yaml"], "# keep rules\r\n") ||
				!strings.Contains(after["newman.yaml"], "# keep footer") {
				t.Fatalf("missing scaffold or comments: %s", after["newman.yaml"])
			}
			if c.kind == "mcp" {
				if !strings.Contains(after["newman.yaml"], `structs: "*MCP"`) ||
					!strings.Contains(after["newman.yaml"], "/internal/*/api") {
					t.Fatalf("missing shared MCP rule: %s", after["newman.yaml"])
				}
				code, out, msg := netman(cwd, "new", "mcp", "orders", "Inventory")
				second := newSnapshot(t, dir)
				if code != 0 || strings.Contains(msg, "NM603") || strings.Contains(out, "updated newman.yaml") ||
					second["newman.yaml"] != after["newman.yaml"] || second["internal/orders/api/inventory_mcp.go"] == "" {
					t.Fatalf("second MCP scaffold: %d\n%s\n%s", code, out, msg)
				}
			}
			if c.name == "Stock" {
				if _, ok := after["internal/orders/domain/stock.go"]; ok ||
					after["internal/orders/domain/inventory.go"] != before["internal/orders/domain/inventory.go"] ||
					after["internal/orders/domain/errors.go"] != before["internal/orders/domain/errors.go"] {
					t.Fatal("repository changed existing domain files")
				}
				repo := after["internal/orders/data/stock_repository.go"]
				if strings.Index(repo, "r.postgres.Find") >= strings.Index(repo, "r.http.Find") ||
					strings.Index(repo, "r.http.Find") >= strings.Index(repo, "r.cache.Find") {
					t.Fatal(repo)
				}
				code, out, msg := netman(cwd, "new", "repository", "--source", "http,cache", "orders", "Product")
				if code != 0 || strings.Contains(msg, "NM603") || strings.Contains(out, "updated newman.yaml") {
					t.Fatalf("second repository: exit %d\n%s\n%s", code, out, msg)
				}
				second := newSnapshot(t, dir)
				if second["newman.yaml"] != after["newman.yaml"] || second["internal/orders/data/product_repository.go"] == "" {
					t.Fatal("expected the second repository to reuse the original rules")
				}
			}
			if c.name == "ProductLinux" {
				model := after["internal/orders/domain/product_linux_model.go"]
				repo := after["internal/orders/data/product_linux_repository.go"]
				mapper := after["internal/orders/data/datasource/product_linux_http_mapper.go"]
				if !strings.Contains(model, "type ProductLinux struct{ ID string }") ||
					strings.Contains(repo, `"errors"`) || !strings.Contains(mapper, "domain.ProductLinux{ID: r.ID}") {
					t.Fatalf("single source repository: %s\n%s\n%s", model, repo, mapper)
				}
			}
			if c.name == "Greeting" {
				base := "internal/orders/data/datasource/greeting_local"
				if !strings.Contains(after[base+".go"], "type GreetingLocalDataSource struct{}") ||
					!strings.Contains(after[base+"_row.go"], "type greetingLocalRow struct") ||
					!strings.Contains(after[base+"_mapper.go"], "func (r greetingLocalRow) toDomain() domain.Greeting") {
					t.Fatal("missing local source, row or mapper")
				}
			}
			if c.kind == "controller" {
				newWrite(t, dir, filepath.Join(c.entry, "route_test.go"), newRouteTest)
			}
			newGo(t, dir, "test", "./...")
			if code, _, msg := netman(cwd, args...); code != 1 || !strings.Contains(msg, "already exists") {
				t.Fatalf("collision: %d %s", code, msg)
			}
		})
	}
}

func TestNewPiecesAfterInit(t *testing.T) {
	if testing.Short() {
		t.Skip("initializes and compiles an application")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	for _, args := range [][]string{
		{"init"},
		{"new", "feature", "orders"},
	} {
		if code, out, msg := netman(dir, args...); code != 0 {
			t.Fatalf("%v: exit %d\n%s\n%s", args, code, out, msg)
		}
	}
	yamlPath := filepath.Join(dir, "newman.yaml")
	before, err := os.ReadFile(yamlPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"new", "mcp", "orders", "Orders"},
		{"new", "usecase", "orders", "CreateOrder"},
		{"new", "repository", "--source", "postgres,http,cache", "orders", "Stock"},
		{"new", "controller", "orders", "Orders"},
	} {
		if code, out, msg := netman(dir, args...); code != 0 || msg != "" {
			t.Fatalf("%v: exit %d\n%s\n%s", args, code, out, msg)
		}
	}
	after, err := os.ReadFile(yamlPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("new pieces changed newman.yaml:\n%s", after)
	}
	newWrite(t, dir, "cmd/server/route_test.go", newRouteTest)
	// Runs the new route test and the hello route test written by init.
	newGo(t, dir, "test", "./...")
}

const newRouteTest = `package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestScaffoldRoute(t *testing.T) {
	w := httptest.NewRecorder()
	netmanHandler().ServeHTTP(w, httptest.NewRequest("GET", "/orders/123", nil))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("GET /orders/123: status %d, body %s", w.Code, w.Body.String())
	}
}
`

func TestNewFailures(t *testing.T) {
	if testing.Short() {
		t.Skip("loads application packages or runs the generators")
	}
	for _, c := range []struct {
		name, want string
		prepare    func(*testing.T, string)
	}{
		{"two entries", "netman new needs exactly one application calling netman.Run in the module", func(t *testing.T, dir string) {
			newWrite(t, dir, "cmd/other/main.go", newMain)
		}},
		{"no explicit entry", "no package main", func(t *testing.T, dir string) {
			newWrite(t, dir, "cmd/server/main.go", "package main\n\nfunc main() {}\nfunc NewmanScope() {}\n")
		}},
		{"nested config", "shadows", func(t *testing.T, dir string) {
			newWrite(t, dir, "cmd/server/newman.yaml", "version: 1\n")
		}},
		{"invalid yaml", "NM601", func(t *testing.T, dir string) {
			newWrite(t, dir, "newman.yaml", "rules: [\n")
		}},
		{"overlap", "NM602", func(t *testing.T, dir string) {
			newWrite(t, dir, "newman.yaml", "# exact bytes\r\nversion: 1\r\nrules:\r\n  - structs: 'LegacyController' # overlaps the rule to be added\r\n    lifetime: auto")
			newWrite(t, dir, "internal/orders/api/legacy_controller.go", "package api\n\ntype LegacyController struct{}\n")
		}},
		{"route collision", "NT103", func(t *testing.T, dir string) {
			newWrite(t, dir, "newman.yaml", "version: 1\nrules:\n  - structs: '*Controller'\n    packages: example.com/app/internal/*/api\n    lifetime: auto\n")
			newWrite(t, dir, "internal/legacy/api/controller.go", `package api

import "context"

type LegacyController struct{}

//netman:get /orders/{name}
func (*LegacyController) Get(context.Context, LegacyIn) (struct{}, error) { return struct{}{}, nil }

type LegacyIn struct {
	Name string `+"`path:\"name\"`"+`
}
`)
		}},
		{"generation with new yaml", "ErrNotImplemented", func(t *testing.T, dir string) {
			newWrite(t, dir, "internal/orders/domain/errors.go", "package domain\n")
		}},
		{"apply", "applying generated files", func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, "cmd/server/netman_gen.go"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := newApp(t, "cmd/server")
			c.prepare(t, dir)
			before := newSnapshot(t, dir)
			if c.name == "overlap" {
				code, out, msg := netman(dir, "new", "controller", "-dry-run", "orders", "Orders")
				if code != 0 || msg != "" || !strings.Contains(out, `+  - structs: "*Controller"`) {
					t.Fatalf("expected a rule insertion: exit %d\n%s\n%s", code, out, msg)
				}
			}
			code, out, msg := netman(dir, "new", "controller", "orders", "Orders")
			if code != 1 || out != "" || !strings.Contains(msg, c.want) || strings.Contains(msg, "name the packages") {
				t.Fatalf("exit %d, stdout %q, stderr %s", code, out, msg)
			}
			after := newSnapshot(t, dir)
			if c.name == "apply" {
				if after["newman.yaml"] == "" || after["internal/orders/api/orders_controller.go"] == "" {
					t.Fatal("Apply failure lost the scaffold")
				}
			} else if !reflect.DeepEqual(before, after) {
				t.Fatal("failure changed the module")
			}
		})
	}
}

func TestNewRepositoryPartialCoverage(t *testing.T) {
	if testing.Short() {
		t.Skip("loads application packages")
	}
	dir := newApp(t, "cmd/server")
	newWrite(t, dir, "newman.yaml", "version: 1\nrules:\n  # cover only HTTP\n  - structs: 'StockHTTPDataSource'\n    lifetime: factory\n")
	before := newSnapshot(t, dir)
	for _, flags := range [][]string{nil, {"-dry-run"}} {
		args := append([]string{"new", "repository"}, flags...)
		args = append(args, "--source", "http,cache", "orders", "Stock")
		code, out, msg := netman(dir, args...)
		if code != 1 || out != "" ||
			!strings.Contains(msg, "StockHTTPDataSource matched by ") || !strings.Contains(msg, "newman.yaml:4") ||
			!strings.Contains(msg, "no rule for StockCacheDataSource") ||
			!strings.Contains(msg, `use one rule that covers all these types, such as structs: "*DataSource" with packages: "example.com/app/internal/*/data/datasource"`) {
			t.Fatalf("%v: exit %d, stdout %q, stderr %s", args, code, out, msg)
		}
		if !reflect.DeepEqual(before, newSnapshot(t, dir)) {
			t.Fatalf("%v changed the module", args)
		}
	}
}

func TestNewRepositoryBuildConstraints(t *testing.T) {
	if testing.Short() {
		t.Skip("loads application packages")
	}
	dir := newApp(t, "cmd/server")
	newWrite(t, dir, "internal/orders/domain/inventory.go", "//go:build scaffoldstock\n\npackage domain\n\ntype Stock string\n")
	before := newSnapshot(t, dir)
	for _, tc := range []struct {
		flags string
		model bool
	}{
		{"", true},
		{"-tags=scaffoldstock", false},
	} {
		t.Setenv("GOFLAGS", tc.flags)
		code, out, msg := netman(dir, "new", "repository", "-dry-run", "--source", "http", "orders", "Stock")
		if code != 0 || msg != "" || strings.Contains(out, "+++ internal/orders/domain/stock.go\n") != tc.model ||
			!reflect.DeepEqual(before, newSnapshot(t, dir)) {
			t.Fatalf("GOFLAGS=%q: exit %d\n%s\n%s", tc.flags, code, out, msg)
		}
	}
}

func TestNewYAMLValidation(t *testing.T) {
	if testing.Short() {
		t.Skip("loads application packages")
	}
	dir := newApp(t, "cmd/server")
	for _, tc := range []struct {
		name, yaml, want, position string
	}{
		{"syntax", "rules: [\n", "invalid YAML", "newman.yaml:"},
		{"schema", "version: 1\nrules:\n  - structs: '*Service'\n    lifetime: invalid\n", "unknown lifetime", "newman.yaml:4:"},
		{"structs list", "version: 1\nrules:\n  - structs: []\n    lifetime: auto\n", "is not a valid pattern", "newman.yaml:3:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newWrite(t, dir, "newman.yaml", tc.yaml)
			before := newSnapshot(t, dir)
			for _, args := range [][]string{
				{"new", "controller", "-dry-run", "orders", "Orders"},
				{"new", "controller", "orders", "Orders"},
			} {
				code, out, msg := netman(dir, args...)
				if code != 1 || out != "" || !strings.Contains(msg, "NM601") ||
					!strings.Contains(msg, tc.want) || !strings.Contains(msg, tc.position) {
					t.Fatalf("%v: exit %d, stdout %q, stderr %s", args, code, out, msg)
				}
				if !reflect.DeepEqual(before, newSnapshot(t, dir)) {
					t.Fatalf("%v changed the module", args)
				}
			}
		})
	}
}

func TestNewControllerReusesGlob(t *testing.T) {
	if testing.Short() {
		t.Skip("loads application packages and runs the generators")
	}
	dir := newApp(t, "cmd/server")
	const config = "version: 1\nrules:\n  - structs: 'Orders?ontroller'\n    lifetime: auto\n"
	newWrite(t, dir, "newman.yaml", config)
	code, out, msg := netman(dir, "new", "controller", "orders", "Orders")
	if code != 0 || msg != "" || strings.Contains(out, "updated newman.yaml") {
		t.Fatalf("new controller: exit %d, stdout %q, stderr %s", code, out, msg)
	}
	after := newSnapshot(t, dir)
	if after["newman.yaml"] != config || after["internal/orders/api/orders_controller.go"] == "" {
		t.Fatal("expected the controller and the original newman.yaml")
	}
}
