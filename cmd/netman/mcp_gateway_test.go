package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPGateway(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "gateway")
	run := func(cwd string, wantCode int, args ...string) string {
		t.Helper()
		var stderr bytes.Buffer
		if code := runMCP(cwd, args, &stderr); code != wantCode {
			t.Fatalf("%v: exit %d, want %d: %s", args, code, wantCode, stderr.String())
		}
		return stderr.String()
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	run(parent, 0, "gateway", "init", "gateway")
	run(parent, 1, "gateway", "init", "gateway")
	run(dir, 0, "gateway", "generate", "-check")
	if !strings.Contains(read("go.mod"), "module example.com/mcp-gateway") {
		t.Fatal("gateway does not have its own module")
	}
	route := func(id, name string) string {
		return fmt.Sprintf(`{"routeId":%q,"method":"GET","path":"/a","status":204,"bindings":{},"tool":{"name":%q,"inputSchema":{"type":"object"},"outputSchema":{"type":"object"}}}`, id, name)
	}
	manifest := func(routes ...string) string {
		return `{"x-generator":"netman","version":1,"routes":[` + strings.Join(routes, ",") + "]}"
	}
	write("orders.json", manifest(route("shared", "get"), route("order.private", "secret"), route("not-included", "skip"), route("order.keep", "keep")))
	write("stock.json", manifest(route("shared", "get"), route("stock.count", "count")))
	const cfg = `services:
  - name: orders
    url: ${ORDERS_URL}
    manifest: orders.json
    prefix: orders
    include: [shared, "order.*"]
    exclude: ["*.private"]
  - name: stock
    url: https://stock.invalid
    manifest: stock.json
    prefix: stock
    include: []
`
	write("gateway.yaml", cfg)
	const generated = "mcp_gateway_gen.go"
	before := read(generated)
	run(dir, 1, "gateway", "generate", "-check")
	if read(generated) != before {
		t.Fatal("-check changed the output")
	}
	run(dir, 0, "gateway", "generate")
	src := read(generated)
	for _, id := range []string{"order.private", "not-included"} {
		if strings.Contains(src, id) {
			t.Errorf("generated an excluded route %q", id)
		}
	}
	for _, id := range []string{"order.keep", "stock.count"} {
		if !strings.Contains(src, id) {
			t.Errorf("missing generated route %q", id)
		}
	}
	run(parent, 0, "gateway", "generate", "-check", "gateway")
	for _, tc := range []struct{ old, replacement, diagnostic string }{
		{"    prefix: stock\n", "", "invalid prefix"},
		{"prefix: stock", "prefix: orders", "duplicate prefix"},
		{"prefix: stock", "prefix: orders.stock", "invalid prefix"},
		{"prefix: stock", "prefix: STOCK", "invalid prefix"},
		{"include: []", "include: ['bad[']", "invalid route id pattern"},
		{`exclude: ["*.private"]`, `exclude: ["["]`, "invalid route id pattern"},
		{"${ORDERS_URL}", "${ORDERS_URL", "invalid url environment reference"},
		{"${ORDERS_URL}", "${1ORDERS}", "invalid url environment reference"},
		{"${ORDERS_URL}", "$ORDERS_URL", "invalid url environment reference"},
		{"${ORDERS_URL}", "https://${ORDERS_URL}", "invalid url environment reference"},
	} {
		write("gateway.yaml", strings.Replace(cfg, tc.old, tc.replacement, 1))
		out := run(dir, 1, "gateway", "generate", "-check")
		if !strings.Contains(out, tc.diagnostic) || read(generated) != src {
			t.Errorf("generate -check with %q: %s", tc.replacement, out)
		}
	}
	write("gateway.yaml", cfg)
	if strings.Count(read(generated), `\"RouteID\":\"shared\"`) != 2 {
		t.Fatal("route IDs should be scoped to the service")
	}
	run(dir, 0, "gateway", "generate", "-check")
	write("stock.json", manifest(route("shared", "current"), route("stock.count", "count")))
	run(dir, 1, "gateway", "generate", "-check")
	run(dir, 0, "gateway", "generate")
	if testing.Short() {
		return
	}

	root := repo(t)
	build := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, out)
		}
	}
	build("mod", "edit", "-replace", "github.com/gucodero/netman="+root)
	write("gateway_test.go", `package main

import (
	"os"
	"strings"
	"testing"
)

func TestMissingServiceURL(t *testing.T) {
	t.Setenv("ORDERS_URL", "")
	for _, unset := range []bool{false, true} {
		if unset {
			if err := os.Unsetenv("ORDERS_URL"); err != nil {
				t.Fatal(err)
			}
		}
		if err := run(); err == nil || !strings.Contains(err.Error(), "gateway service \"orders\": environment variable ORDERS_URL is unset or empty") {
			t.Fatalf("run = %v", err)
		}
	}
}
`)
	build("test", "-mod=mod", ".")
	build("run", "-mod=mod", "github.com/gucodero/netman/cmd/netman", "mcp", "gateway", "generate", "-check")
}
