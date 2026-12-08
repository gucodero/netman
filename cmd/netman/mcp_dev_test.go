package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/mod/semver"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gucodero/netman/internal/testmod"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPDevStdio(t *testing.T) {
	if testing.Short() {
		t.Skip("builds netman and initializes a module")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	for _, args := range [][]string{{"init"}, {"new", "feature", "orders"}, {"new", "usecase", "orders", "CreateOrder"}} {
		if status, out, stderr := netman(dir, args...); status != 0 {
			t.Fatalf("%v: %d\n%s\n%s", args, status, out, stderr)
		}
	}
	const hello = "internal/hello/api/hello_controller.go"
	src := newSnapshot(t, dir)[hello]
	newWrite(t, dir, hello, strings.Replace(src, "//netman:get", "//netman:mcp id=GreetHello\n//netman:get", 1))
	bin := filepath.Join(t.TempDir(), "netman")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	// Scaffolding and checking spawn generators repeatedly, including during
	// the concurrent-change cases. Allow time when other packages run in parallel.
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	cmd := exec.Command(bin, "mcp", "dev", "-C", filepath.Join(dir, "cmd/server"))
	// testmod uses an external replace for netman. An invalid external workspace
	// would prevent every Go subprocess from loading that replacement.
	outside := t.TempDir()
	newWrite(t, outside, "go.work", "invalid workspace file\n")
	t.Setenv("GOWORK", filepath.Join(outside, "go.work"))
	if runtime.GOOS != "windows" {
		mutationShim(t, cmd, dir, outside)
	} else {
		cmd.Env = os.Environ()
	}
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "netman-dev-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	// A local build reports (devel), or a pseudo-version when Go stamps VCS data.
	if version := session.InitializeResult().ServerInfo.Version; version != "(devel)" && !semver.IsValid(version) {
		t.Fatalf("local build reported version %q", version)
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"check", "explain", "feature", "find", "new", "route"}
	if len(tools.Tools) != len(names) {
		t.Fatalf("tools: %v", tools.Tools)
	}
	for i, tool := range tools.Tools {
		write := tool.Name == "new"
		a := tool.Annotations
		if tool.Name != names[i] || tool.InputSchema == nil || tool.OutputSchema == nil ||
			a == nil || a.ReadOnlyHint == write || a.DestructiveHint == nil || *a.DestructiveHint != write ||
			a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Fatalf("invalid tool declaration: %+v", tool)
		}
	}
	call := func(name string, args map[string]any, wantError string) string {
		t.Helper()
		if args == nil {
			args = map[string]any{}
		}
		out, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if wantError != "" {
			if !out.IsError || len(out.Content) != 1 {
				t.Fatalf("%s: expected tool error, got %+v", name, out)
			}
			body, ok := out.Content[0].(*mcp.TextContent)
			if !ok || !strings.Contains(body.Text, wantError) {
				t.Fatalf("%s: expected %q, got %+v", name, wantError, out.Content[0])
			}
			if out.StructuredContent == nil {
				return ""
			}
			data, err := json.Marshal(out.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		if out.IsError || out.StructuredContent == nil {
			t.Fatalf("%s: unexpected result: %+v", name, out.Content[0])
		}
		data, err := json.Marshal(out.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	assertContains := func(result, want string) {
		t.Helper()
		if !strings.Contains(result, want) {
			t.Fatalf("expected %q in %s", want, result)
		}
	}

	find := map[string]any{"query": "hello", "limit": 1}
	first := call("find", find, "")
	assertContains(first, `"more":true`)
	if first != call("find", find, "") {
		t.Fatal("find changed order")
	}
	var searchPage struct{ NextCursor string }
	if err := json.Unmarshal([]byte(first), &searchPage); err != nil || searchPage.NextCursor == "" {
		t.Fatalf("expected a search cursor: %s, %v", first, err)
	}
	newWrite(t, dir, hello, src)
	find["cursor"] = searchPage.NextCursor
	call("find", find, "catalog changed; start again without a cursor")
	delete(find, "cursor")
	newWrite(t, dir, hello, strings.Replace(src, "//netman:get", "//netman:mcp id=GreetHello\n//netman:get", 1))
	call("find", map[string]any{"query": "hello", "limit": 101}, "100")
	assertContains(call("feature", map[string]any{"feature": "orders"}, ""), `"feature":"orders"`)
	route := func(selector string) string {
		return call("route", map[string]any{"selector": selector}, "")
	}
	first = route("GreetHello")
	assertContains(first, `"evidence":"handler"`)
	assertContains(first, `"client":"netmanClient.`)
	for _, selector := range []string{"hello_greet", "GET /hello/{name}"} {
		if first != route(selector) {
			t.Fatalf("selector %q returned a different route", selector)
		}
	}
	drift := call("check", nil, "")
	assertContains(drift, `"file":"cmd/server/mcp.json","status":"out-of-date"`)
	assertContains(drift, `"file":"cmd/mcp/netman_mcp_gen.go","status":"out-of-date"`)
	args := map[string]any{"kind": "controller", "feature": "orders", "name": "Orders"}
	before := newSnapshot(t, dir)
	var plan struct{ Revision string }
	if err := json.Unmarshal([]byte(call("new", args, "")), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Revision == "" || !reflect.DeepEqual(before, newSnapshot(t, dir)) {
		t.Fatal("preview did not preserve the module")
	}
	args["apply"] = true
	call("new", args, "requires a revision")
	args["revision"] = plan.Revision
	args["name"] = "OtherOrders"
	call("new", args, "scaffold arguments changed")
	args["name"] = "Orders"
	newWrite(t, dir, "changed.go", "package app\n")
	call("new", args, "changed since preview")
	if err := os.Remove(filepath.Join(dir, "changed.go")); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		for _, file := range []string{"go.mod", "newman.yaml", "cmd/server/openapi.json", "cmd/server/mcp.json", "cmd/server/netman_gen.go"} {
			preApply := newSnapshot(t, dir)
			newWrite(t, outside, "mutation", file+"\n")
			call("new", args, "module changed during")
			suffix := "\n"
			switch file {
			case "go.mod":
				suffix += "// developer edit\n"
			case "newman.yaml":
				suffix += "# developer edit\n"
			}
			want := preApply[file] + suffix
			preApply[file] = want
			if got := newSnapshot(t, dir); !reflect.DeepEqual(got, preApply) {
				t.Fatalf("concurrent change to %s was not the sole change after rollback", file)
			}
			if original, exists := before[file]; exists {
				newWrite(t, dir, file, original)
			} else if err := os.Remove(filepath.Join(dir, file)); err != nil {
				t.Fatal(err)
			}
		}
		// Make the controller rule absent so this operation must write YAML
		// before the competing edit. The protocol must report the YAML it
		// could not restore while removing the scaffold it still owns.
		yaml := strings.Replace(before["newman.yaml"], "*Controller", "UnmatchedController", 1)
		newWrite(t, dir, "newman.yaml", yaml)
		delete(args, "apply")
		var yamlPlan struct{ Revision string }
		if err := json.Unmarshal([]byte(call("new", args, "")), &yamlPlan); err != nil {
			t.Fatal(err)
		}
		args["apply"], args["revision"] = true, yamlPlan.Revision
		newWrite(t, outside, "mutation", "newman.yaml\n")
		assertContains(call("new", args, "rollback incomplete"),
			`"remaining":[{"file":"newman.yaml","status":"changed-concurrently"}]`)
		current := newSnapshot(t, dir)
		if current["newman.yaml"] == yaml || !strings.HasSuffix(current["newman.yaml"], "# developer edit\n") {
			t.Fatal("rollback lost the concurrent YAML edit")
		}
		newWrite(t, dir, "newman.yaml", before["newman.yaml"])
		if !reflect.DeepEqual(newSnapshot(t, dir), before) {
			t.Fatal("rollback left changes outside the concurrently edited YAML")
		}
		args["revision"] = plan.Revision
	}
	assertContains(call("new", args, ""), `"applied":true`)
	assertContains(call("feature", map[string]any{"feature": "orders"}, ""), `"pattern":"/orders/{id}"`)
	assertContains(call("check", nil, ""), `"ok":true`)
	delete(args, "revision")
	call("new", args, "requires a revision")
	delete(args, "apply")
	call("new", args, "already exists")

	mcpArgs := map[string]any{"kind": "mcp", "feature": "orders", "name": "Orders"}
	var mcpPlan struct{ Revision string }
	planned := call("new", mcpArgs, "")
	assertContains(planned, "internal/orders/api/orders_mcp.go")
	if err := json.Unmarshal([]byte(planned), &mcpPlan); err != nil {
		t.Fatal(err)
	}
	mcpArgs["apply"], mcpArgs["revision"] = true, mcpPlan.Revision
	assertContains(call("new", mcpArgs, ""), `"applied":true`)
	mcpSrc := newSnapshot(t, dir)["internal/orders/api/orders_mcp.go"]
	newWrite(t, dir, "internal/orders/api/orders_mcp.go", strings.Replace(mcpSrc, "package api", "package api\nimport \"context\"", 1)+`
// Status describes the demo order service.
//
//netman:resource orders://shop/status
func (*OrdersMCP) Status(context.Context) (string, error) { return "ok", nil }
`)
	server := newSnapshot(t, dir)["cmd/server/main.go"]
	newWrite(t, dir, "cmd/server/main.go", strings.Replace(server, "package main", "//netman:mcp /mcp\npackage main", 1))
	newWrite(t, dir, "cmd/server/mcp.go", `package main
import "github.com/gucodero/netman/mcp"
func NetmanMCP(*mcp.Config) error { return nil }
`)
	assertContains(call("find", map[string]any{"query": "orders://shop/status"}, ""), `"kind":"mcpResource"`)
	assertContains(call("feature", map[string]any{"feature": "orders"}, ""), `"kind":"mcpStruct"`)
	assertContains(call("explain", map[string]any{"code": "NT512"}, ""), "NT512")
	call("new", map[string]any{"kind": "feature", "feature": "../outside", "apply": true}, "invalid feature")
	if err := os.Symlink(outside, filepath.Join(dir, "internal", "linked")); err != nil {
		t.Fatal(err)
	}
	call("find", find, "")
	call("new", map[string]any{"kind": "feature", "feature": "linked"}, "symbolic link")
	if err := os.Remove(filepath.Join(dir, "internal", "linked")); err != nil {
		t.Fatal(err)
	}
	newWrite(t, dir, "cmd/server/broken.go", "package main\nvar _ = DoesNotExist\n")
	call("find", find, "DoesNotExist")
	assertContains(call("check", nil, ""), "DoesNotExist")
	assertContains(call("explain", map[string]any{"code": "nt201"}, ""), "NT201")
	if _, err := os.Stat(filepath.Join(dir, "catalog.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("catalog should stay in memory: %v", err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	assertStdioFrames(t, ctx, bin, dir)
}

// The shim changes a file exactly once, on the first Go command after the
// scaffold exists. The marker is outside the application and its snapshot.
func mutationShim(t *testing.T, cmd *exec.Cmd, dir, outside string) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(outside, "go")
	const script = `#!/bin/sh
set -eu
if [ -f "$MCP_TEST_APP/internal/orders/api/orders_controller.go" ] && [ -f "$MCP_TEST_MARKER" ]; then
    read -r file < "$MCP_TEST_MARKER"
    rm "$MCP_TEST_MARKER"
    case "$file" in
        go.mod) printf '\n// developer edit\n' >> "$MCP_TEST_APP/$file" ;;
        newman.yaml) printf '\n# developer edit\n' >> "$MCP_TEST_APP/$file" ;;
        *) printf '\n' >> "$MCP_TEST_APP/$file" ;;
    esac
fi
exec "$MCP_TEST_GO" "$@"
`
	if err := os.WriteFile(shim, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(),
		"PATH="+outside+string(os.PathListSeparator)+os.Getenv("PATH"),
		"MCP_TEST_GO="+goBin,
		"MCP_TEST_APP="+dir,
		"MCP_TEST_MARKER="+filepath.Join(outside, "mutation"),
	)
}

func assertStdioFrames(t *testing.T, ctx context.Context, bin, dir string) {
	t.Helper()
	failed := exec.CommandContext(ctx, bin, "mcp", "dev", "-C", filepath.Join(dir, "missing"))
	var stderr bytes.Buffer
	failed.Stderr = &stderr
	if out, err := failed.Output(); err == nil || len(out) != 0 || stderr.Len() == 0 {
		t.Fatalf("invalid startup: stdout %q stderr %q err %v", out, stderr.String(), err)
	}
	cmd := exec.CommandContext(ctx, bin, "mcp", "dev", "-C", dir)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	scanner := bufio.NewScanner(out)
	readFrame := func(id int) {
		t.Helper()
		var frame struct {
			JSONRPC string
			ID      int
		}
		if !scanner.Scan() {
			t.Fatalf("missing frame %d: %v", id, scanner.Err())
		}
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil || frame.JSONRPC != "2.0" || frame.ID != id {
			t.Fatalf("unexpected stdout bytes: %q", scanner.Bytes())
		}
	}
	send := func(message string) {
		t.Helper()
		if _, err := fmt.Fprintln(in, message); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"raw","version":"1"}}}`)
	readFrame(1)
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"explain","arguments":{"code":"invalid"}}}`)
	readFrame(2)
	if !bytes.Contains(scanner.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("expected a tool error: %q", scanner.Bytes())
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if scanner.Scan() || scanner.Err() != nil {
		t.Fatalf("unexpected shutdown stdout: %q, %v", scanner.Bytes(), scanner.Err())
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}
