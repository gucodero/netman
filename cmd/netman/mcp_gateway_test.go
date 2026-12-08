package main

import (
	"bytes"
	"fmt"
	"io"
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
		if code := runMCP(cwd, args, io.Discard, &stderr); code != wantCode {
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
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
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
	write("shipping.json", `{"openapi":"3.1.0","paths":{"/shipments":{"get":{"operationId":"shipments","responses":{"204":{"description":"empty"}}}}}}`)
	write("gateway.yaml", cfg+`  - name: shipping
    url: https://shipping.invalid
    openapi: shipping.json
    prefix: shipping
    operations:
      - {operationId: shipments, id: shipping.list}
`)
	run(dir, 0, "gateway", "generate")
	build("test", "-mod=mod", ".")
	build("run", "-mod=mod", "github.com/gucodero/netman/cmd/netman", "mcp", "gateway", "generate", "-check")
}

func TestMCPGatewayOpenAPI(t *testing.T) {
	dir := t.TempDir()
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(want int, flags ...string) string {
		t.Helper()
		var stderr bytes.Buffer
		args := append([]string{"gateway", "generate"}, flags...)
		if got := runMCP(dir, args, io.Discard, &stderr); got != want {
			t.Fatalf("%v: exit %d, want %d: %s", args, got, want, &stderr)
		}
		return stderr.String()
	}
	const contract = `openapi: 3.0.3
servers: [{url: "https://document.invalid"}]
paths:
  /items/{key}:
    servers: [{url: "https://path.invalid"}]
    parameters:
      - {name: key, in: path, required: true, schema: {type: string}}
    get:
      operationId: getItem
      servers: [{url: "https://operation.invalid"}]
      parameters:
        - name: counts
          in: query
          schema: {type: array, items: {type: integer}}
      responses:
        "200":
          content:
            application/json:
              schema: {$ref: "#/components/schemas/Item"}
    head:
      operationId: headItem
      responses:
        "200": {description: found}
  /items:
    post:
      operationId: createItem
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: "#/components/schemas/Item"}
      responses:
        "204": {description: saved}
    put:
      operationId: formItem
      requestBody:
        content:
          multipart/form-data:
            schema: {type: object}
      responses:
        "204": {description: saved}
    patch:
      operationId: patchItem
      parameters:
        - {name: X-Key, in: header, schema: {type: string}}
      responses:
        "204": {description: saved}
    delete:
      operationId: deleteItem
      responses:
        "200":
          content:
            application/json:
              schema: {oneOf: [{type: string}, {type: number}]}
components:
  schemas:
    Item:
      type: object
      properties:
        price: {type: number, nullable: true, minimum: 0, exclusiveMinimum: true}
  securitySchemes:
    key: {type: apiKey, in: header, name: x-key}
`
	const cfg = `services:
  - name: external
    url: ${EXTERNAL_URL}
    prefix: ext
    openapi: api.yaml
    operations:
      - {operationId: getItem, id: items.get, name: find}
      - {operationId: headItem, id: items.head}
      - operationId: createItem
        id: items.create
        annotations: {title: Create item, idempotentHint: true}
  - name: native
    url: https://native.invalid
    prefix: native
    manifest: mcp.json
`
	write("api.yaml", contract)
	write("mcp.json", `{"x-generator":"netman","version":1,"routes":[]}`)
	write("gateway.yaml", cfg)
	run(0)
	run(0, "-check")
	generated := filepath.Join(dir, "mcp_gateway_gen.go")
	before, err := os.ReadFile(generated)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"OpenAPI SHA-256 (external)", "Manifest SHA-256 (native)", `\"OpenAPI\":true`,
		`\"RouteID\":\"items.get\"`, `\"Name\":\"find\"`, `\"Body\":\"json\"`,
		`\"destructiveHint\":false`, `\"readOnlyHint\":true`, `\"destructiveHint\":true`,
		`\"title\":\"Create item\"`, `\"exclusiveMinimum\":0`, `\"minItems\":1`,
	} {
		if !strings.Contains(string(before), want) {
			t.Errorf("generated gateway is missing %s", want)
		}
	}
	for _, host := range []string{"document.invalid", "path.invalid", "operation.invalid"} {
		if bytes.Contains(before, []byte(host)) {
			t.Errorf("generated gateway includes ignored server %s", host)
		}
	}
	if strings.Contains(string(before), "formItem") {
		t.Error("an unpinned operation was included")
	}
	write("api.yaml", contract+"# drift\n")
	run(1, "-check")
	write("api.yaml", contract)
	write("gateway.yaml", strings.Replace(cfg, "  - name: native", `      - {operationId: formItem, id: items.form}
      - {operationId: patchItem, id: items.patch}
      - {operationId: deleteItem, id: items.delete}
      - {operationId: absent, id: items.absent}
  - name: native`, 1))
	out := run(1)
	for _, want := range []string{`"formItem": request body`, `"patchItem": header parameter "X-Key": reserved or security header`,
		`"deleteItem": response 200: unsupported schema keyword "oneOf"`, `"absent": operationId must identify`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing diagnostic %s: %s", want, out)
		}
	}
	write("gateway.yaml", strings.Replace(cfg, "id: items.get, ", "", 1))
	if out := run(1); !strings.Contains(out, `"getItem": invalid or duplicate explicit route id`) {
		t.Fatal(out)
	}
	after, err := os.ReadFile(generated)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("failed generation changed the previous output")
	}
	write("api.json", `{"openapi":"3.1.0","paths":{"/":{"get":{"operationId":"index","responses":{"200":{"content":{"application/json":{"schema":{"type":["string","null"]}}}}}}}}}`)
	write("gateway.yaml", `services:
  - name: external
    url: https://external.invalid
    prefix: ext
    openapi: api.json
    operations:
      - {operationId: index, id: index}
`)
	run(0)
	run(0, "-check")
}
