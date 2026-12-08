package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStandaloneMCPCheck(t *testing.T) {
	dir := t.TempDir()
	write := func(name, value string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	run := func(want int, args ...string) string {
		t.Helper()
		code, stdout, stderr := netman(dir, append([]string{"mcp"}, args...)...)
		if code != want || stdout != "" {
			t.Fatalf("%v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
		return stderr
	}
	const manifest = `{"x-generator":"netman","version":1,"routes":[{
		"routeId":"published-id","method":"GET","path":"/hello/{name}","status":200,
		"bindings":{"path":{"name":"name"}},
		"tool":{"name":"hello_greet","inputSchema":{"type":"object"},"outputSchema":{"type":"object"},
			"annotations":{"readOnlyHint":true,"destructiveHint":false,"idempotentHint":false}}
	}]}`
	const (
		source = "cmd/server/mcp.json"
		pin    = "cmd/mcp/mcp.pinned.json"
		output = "cmd/mcp/mcp_client_gen.go"
	)
	write("go.mod", "module example.com/app\n")
	write(source, manifest)
	if err := os.Mkdir(filepath.Join(dir, "cmd/mcp"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(0, "init", "./cmd/mcp")
	if pinned := read(pin); string(pinned) != manifest {
		t.Fatal("manifest copy changed")
	}
	original := read(output)
	if !bytes.Contains(original, []byte("published-id")) || !bytes.Contains(original, []byte("SHA-256")) {
		t.Fatalf("missing compiled contract: %s", original)
	}
	run(1, "init", "./cmd/mcp")
	write(source, "upstream changed")
	run(0, "generate", "-check", "./cmd/mcp")
	write(pin, strings.Replace(manifest, "/hello/", "/greet/", 1))
	if stderr := run(1, "generate", "-check", "./cmd/mcp"); !strings.Contains(stderr, "out of date") {
		t.Fatalf("missing drift error: %s", stderr)
	}
	if !bytes.Equal(original, read(output)) {
		t.Fatal("-check changed the generated client")
	}
	run(0, "generate", "./cmd/mcp")
	run(0, "generate", "-check", "./cmd/mcp")
	write(pin, strings.Replace(manifest, `"version":1`, `"version":2`, 1))
	run(1, "generate", "./cmd/mcp")
}
