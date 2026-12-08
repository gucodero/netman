package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"example.com/app/internal/hello/api"
	"github.com/gucodero/netman"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yosida95/uritemplate/v3"
)

type localTransport struct{ handler http.Handler }

func (l localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	l.handler.ServeHTTP(rec, r)
	return rec.Result(), nil
}

func TestGeneratedMCP(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(newmanStart())
	t.Cleanup(func() { must(newmanClose()) })
	cfg, err := netmanConfig()
	must(err)
	router, err := netmanRouter()
	must(err)
	handler, err := composeNetmanMCP(netman.Handler(cfg, router))
	must(err)

	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &sdk.StreamableClientTransport{
		Endpoint:             "http://mcp.test/mcp",
		HTTPClient:           &http.Client{Transport: localTransport{handler}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	must(err)
	t.Cleanup(func() { must(session.Close()) })
	tools, err := session.ListTools(t.Context(), nil)
	must(err)
	if len(tools.Tools) != 2 {
		t.Fatalf("registered tools: %v", tools.Tools)
	}

	checkCatalog(t, tools.Tools)

	route, err := session.CallTool(t.Context(), &sdk.CallToolParams{
		Name:      "hello_greet",
		Arguments: map[string]any{"path": map[string]string{"name": "world"}},
	})
	must(err)
	assertText(t, route, "Hello, world!")
	if api.ClosedCalls.Load() != 1 {
		t.Fatal("route scope did not close")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hello/world", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("direct request to marked route: %d", rec.Code)
	}

	operation, err := session.CallTool(t.Context(), &sdk.CallToolParams{
		Name:      "hello_read",
		Arguments: map[string]string{"name": "world"},
	})
	must(err)
	assertText(t, operation, "Hello, world!")
	if api.ClosedCalls.Load() != 2 {
		t.Fatalf("scopes closed = %d", api.ClosedCalls.Load())
	}
	invalid, err := session.CallTool(t.Context(), &sdk.CallToolParams{
		Name:      "hello_read",
		Arguments: map[string]string{"name": ""},
	})
	must(err)
	if !invalid.IsError || api.ClosedCalls.Load() != 2 {
		t.Fatal("invalid input entered the operation scope")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "hello_greet",
			Arguments: map[string]any{"path": map[string]string{"name": "cancel"}}})
		done <- err
	}()
	select {
	case <-api.RouteEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("route scope did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("call after cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("route call did not cancel")
	}
	deadline := time.After(5 * time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for api.ClosedCalls.Load() != 3 {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatal("cancelled route scope did not close")
		}
	}
	for uri, want := range map[string]string{"hello://demo/status": "ready", "hello://demo/greetings/Ada": "Ada"} {
		result, err := session.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: uri})
		must(err)
		if len(result.Contents) != 1 || result.Contents[0].Text != want || result.Contents[0].MIMEType != "text/plain" {
			t.Fatalf("resource %s: %+v", uri, result.Contents)
		}
	}
	prompt, err := session.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "hello_welcome", Arguments: map[string]string{"name": "Ada"}})
	must(err)
	if len(prompt.Messages) != 1 {
		t.Fatalf("prompt: %+v", prompt)
	}
	text, ok := prompt.Messages[0].Content.(*sdk.TextContent)
	if !ok || text.Text != "Ada" {
		t.Fatalf("prompt content: %+v", prompt.Messages[0].Content)
	}

}

func assertText(t *testing.T, result *sdk.CallToolResult, substring string) {
	t.Helper()
	if result.IsError || len(result.Content) != 1 {
		t.Fatalf("tool call: %+v", result)
	}
	text, ok := result.Content[0].(*sdk.TextContent)
	if !ok || !bytes.Contains([]byte(text.Text), []byte(substring)) {
		t.Fatalf("tool content: %+v", result.Content)
	}
}

type descriptor = map[string]any

func checkCatalog(t *testing.T, tools []*sdk.Tool) {
	t.Helper()
	annotations := make(map[string]*sdk.ToolAnnotations)
	for _, tool := range tools {
		annotations[tool.Name] = tool.Annotations
	}
	var ops []descriptor
	for _, route := range observed.routes {
		ops = append(ops, descriptor{"kind": "tool", "id": route.RouteID, "routeId": route.RouteID,
			"name": route.Name, "description": route.Description, "method": route.Method, "path": route.Pattern,
			"status": route.Status, "bindings": route.Bindings, "inputSchema": route.InputSchema, "outputSchema": route.OutputSchema,
			"annotations": annotations[route.Name]})
	}
	// Template arguments are encoded by the generated binder. The URI carries
	// their names, and the SDK registration carries the resource descriptor.
	for _, op := range observed.operations {
		d := descriptor{"kind": op.Kind, "id": op.ID, "name": op.Name, "description": op.Description}
		if op.Kind == "tool" {
			d["inputSchema"], d["outputSchema"], d["annotations"] = op.InputSchema, op.OutputSchema, op.Annotations
		}
		if op.MIME != "" {
			delete(d, "name")
			d["uri"], d["mime"] = op.ID, op.MIME
		}
		if len(op.Arguments) > 0 {
			d["arguments"] = op.Arguments
		}
		if op.Kind == "resource_template" {
			template, err := uritemplate.New(op.ID)
			if err != nil {
				t.Fatal(err)
			}
			var args []descriptor
			for _, variable := range template.Varnames() {
				args = append(args, descriptor{"name": variable, "required": true})
			}
			d["arguments"] = args
		}
		ops = append(ops, d)
	}
	slices.SortFunc(ops, func(a, b descriptor) int {
		if order := cmp.Compare(a["kind"].(string), b["kind"].(string)); order != 0 {
			return order
		}
		return cmp.Compare(a["id"].(string), b["id"].(string))
	})
	data, err := os.ReadFile("catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		Mount      string
		Operations []json.RawMessage
	}
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if observed.mount != want.Mount || len(ops) != len(want.Operations) {
		t.Fatalf("mount or operation count differs: %s, %d", observed.mount, len(ops))
	}
	for i, op := range ops {
		gotJSON, err := json.Marshal(op)
		if err != nil {
			t.Fatal(err)
		}
		var got, expected any
		if err := json.Unmarshal(gotJSON, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(want.Operations[i], &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, expected) {
			t.Errorf("operation %s: generated %s; inspect %s", op["id"], gotJSON, want.Operations[i])
		}
	}
}

func TestGeneratedMCPProcess(t *testing.T) {
	if os.Getenv("MCP_FIXTURE_CHILD") == "1" {
		netman.RunMCP()
		return
	}
	command := func(missing string) *exec.Cmd {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		t.Cleanup(cancel)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGeneratedMCPProcess$")
		cmd.Env = append(os.Environ(), "MCP_FIXTURE_CHILD=1", "MCP_FIXTURE_MISSING="+missing)
		return cmd
	}
	for _, missing := range []string{"authenticate", "authorize"} {
		t.Run(missing, func(t *testing.T) {
			out, err := command(missing).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 ||
				!bytes.Contains(out, []byte("authenticate and authorize policies are required")) ||
				bytes.Count(out, []byte("fixture singleton closed")) != 1 || bytes.Contains(out, []byte("netman: listening")) {
				t.Fatalf("start without %s: %v\n%s", missing, err, out)
			}
		})
	}
	t.Run("shutdown", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("requires sending an interrupt to a child process")
		}
		probe, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Skipf("loopback unavailable: %v", err)
		}
		probe.Close()
		cmd := command("")
		logs, err := cmd.StderrPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		scanner := bufio.NewScanner(logs)
		addr := ""
		for scanner.Scan() {
			if strings.Contains(scanner.Text(), "netman: listening") {
				_, addr, _ = strings.Cut(scanner.Text(), "addr=")
				break
			}
		}
		if addr == "" {
			t.Fatalf("missing listener: %v", scanner.Err())
		}
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://" + addr + "/hello/world")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("marked route: %d", resp.StatusCode)
		}
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		var output strings.Builder
		for scanner.Scan() {
			output.WriteString(scanner.Text())
		}
		if err := errors.Join(scanner.Err(), cmd.Wait()); err != nil {
			t.Fatalf("shutdown: %v\n%s", err, output.String())
		}
		if strings.Count(output.String(), "fixture singleton closed") != 1 {
			t.Fatalf("missing singleton close: %s", output.String())
		}
	})
}
