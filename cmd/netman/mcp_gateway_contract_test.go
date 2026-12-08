package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type contractOfflineTransport struct{ t *testing.T }

func (rt contractOfflineTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rt.t.Errorf("generation attempted an HTTP request to %s", r.URL)
	return nil, fmt.Errorf("generation must be offline")
}

func TestMCPGatewayContractCheck(t *testing.T) {
	transport := http.DefaultTransport
	http.DefaultTransport = contractOfflineTransport{t}
	t.Cleanup(func() { http.DefaultTransport = transport })
	parent := t.TempDir()
	dir := filepath.Join(parent, "gateway")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const cfg = `services:
  - name: external
    url: https://api.invalid
    prefix: ext
    openapi: api.yaml
    operations:
      - {operationId: lookup, id: item.lookup}
`
	contract := func(method, schema string) string {
		return fmt.Sprintf(`openapi: 3.1.0
paths:
  /items:
    %s:
      operationId: lookup
      responses:
        "200":
          content:
            application/json:
              schema: %s
`, method, schema)
	}
	run := func(want string, flags ...string) {
		t.Helper()
		var stderr bytes.Buffer
		code := runMCP(dir, append([]string{"gateway", "generate"}, flags...), io.Discard, &stderr)
		if (want == "" && code != 0) || (want != "" && (code != 1 || !strings.Contains(stderr.String(), want))) {
			t.Fatalf("exit %d, diagnostic %q, want %q", code, stderr.String(), want)
		}
	}
	api := filepath.Join(dir, "api.yaml")
	write(filepath.Join(dir, "gateway.yaml"), cfg)
	valid := contract("get", "{type: string}")
	write(api, valid)
	run("")
	run("", "-check")
	output := filepath.Join(dir, "mcp_gateway_gen.go")
	before, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	// Put a valid referenced schema on disk. Check must reject the reference
	// itself, regardless of whether the referenced document exists.
	write(filepath.Join(dir, "external.yaml"), "type: string\n")

	const head = "components:\n  schemas:\n"
	var chain strings.Builder
	chain.WriteString(head)
	for i := range 240 {
		fmt.Fprintf(&chain, "    R%d: {$ref: \"#/components/schemas/R%d\"}\n", i, i+1)
	}
	chain.WriteString("    R240: {type: string}\n")
	components := chain.String()
	ref := `{$ref: "#/components/schemas/R0"}`
	// Each individual route is well within the budget. Reusing the same
	// chain as the response schema for many operations exhausts it.
	manyRoutes := contract("get", ref)
	manyPins := cfg
	for i := range 24 {
		id := fmt.Sprintf("lookup%d", i)
		next := strings.ReplaceAll(contract("get", ref), "lookup", id)
		next = strings.Replace(next, "/items:", "/items/"+id+":", 1)
		_, path, _ := strings.Cut(next, "paths:\n")
		manyRoutes += path
		manyPins += fmt.Sprintf("      - {operationId: %s, id: item.%s}\n", id, id)
	}
	security := "components:\n  securitySchemes:\n    Key: {type: apiKey, in: header, name: " +
		strings.Repeat("x", 128<<10) + "}\n"
	for i := range 4 {
		security += fmt.Sprintf("    Key%d: {$ref: '#/components/securitySchemes/Key'}\n", i)
	}
	tests := []struct{ name, data, want string }{
		{"local ref", contract("get", `{$ref: "external.yaml"}`), `unsupported or cyclic reference "external.yaml"`},
		{"remote ref", contract("get", `{$ref: "https://reference.invalid/schema.json"}`), `unsupported or cyclic reference "https://reference.invalid/schema.json"`},
		{"ref cycle", contract("get", ref) + head + "    R0: " + ref + "\n", "cyclic reference"},
		{"recursive schema", contract("get", ref) + head + "    R0: {type: object, properties: {next: " + ref + "}}\n", "recursive or excessively complex schema"},
		{"shared ref budget", manyRoutes + components, "exceeds the work limit"},
		{"shared security header budget", valid + security, "exceeds the work limit"},
		{"decode work", valid + "x-extension: [" + strings.Repeat("0, ", 10000) + "0]\n", "exceeds the work limit"},
		{"bytes before decode", strings.Repeat("[", (1<<20)+1), "exceeds 1048576 bytes"},
		{"anchor", valid + "x-extension: &base {type: string}\n", "YAML aliases, anchors, and merges are unsupported"},
		{"alias", valid + "x-extension: &base {type: string}\nx-alias: *base\n", "YAML aliases, anchors, and merges are unsupported"},
		{"merge", valid + "x-extension: {<<: {name: test}}\n", "YAML aliases, anchors, and merges are unsupported"},
		{"TRACE", contract("trace", "{type: string}"), `operationId "lookup": unsupported HTTP method TRACE`},
		{"CONNECT", contract("connect", "{type: string}"), `operationId "lookup": unsupported HTTP method CONNECT`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			config := cfg
			if tc.name == "shared ref budget" {
				config = manyPins
			}
			write(filepath.Join(dir, "gateway.yaml"), config)
			write(api, tc.data)
			run(tc.want, "-check")
		})
	}

	write(filepath.Join(dir, "gateway.yaml"), cfg)
	write(api, contract("get", ref)+components)
	run("out of date", "-check") // A long, finite chain still fits once.
	if err := os.Remove(api); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(api, 0o755); err != nil {
		t.Fatal(err)
	}
	run("regular file", "-check")
	if err := os.Remove(api); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(parent, "outside.yaml"), valid)
	t.Run("symlink outside module", func(t *testing.T) {
		if err := os.Symlink("../outside.yaml", api); err != nil {
			t.Skipf("cannot create a symlink: %v", err)
		}
		run("api.yaml", "-check")
	})
	after, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("generate -check changed its output")
	}
}
