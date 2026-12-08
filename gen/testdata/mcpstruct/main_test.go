package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gucodero/netman/gen/testdata/mcpstruct/internal/orders/api"
	"github.com/gucodero/netman/mcp"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, cfg *mcp.Config, actor, tenant string) *sdk.ClientSession {
	t.Helper()
	client, server := sdk.NewInMemoryTransports()
	s, err := cfg.Connect(t.Context(), nil, server, mcp.Principal{Actor: actor, Tenant: tenant})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	c, err := sdk.NewClient(&sdk.Implementation{Name: actor, Version: "1"}, nil).Connect(t.Context(), client, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// Run generated adapters over the SDK’s in-memory transport.
func TestStructScopes(t *testing.T) {
	if err := newmanStart(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := newmanClose(); err != nil {
			t.Error(err)
		}
	})
	cfg := mcp.NewConfig("/mcp")
	if err := netmanRegisterMCPStructs(cfg); err != nil {
		t.Fatal(err)
	}
	if err := NetmanMCP(cfg); err != nil {
		t.Fatal(err)
	}
	alice, bob := connect(t, cfg, "alice", "east"), connect(t, cfg, "bob", "west")

	awaitClose := func(wantError bool) {
		t.Helper()
		select {
		case err := <-api.Closed:
			if (err != nil) != wantError {
				t.Fatalf("scope closed with %v, want error=%t", err, wantError)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("scope was not closed")
		}
	}
	call := func(ctx context.Context, c *sdk.ClientSession, name, arguments string) (*sdk.CallToolResult, error) {
		return c.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(arguments)})
	}
	first, err := alice.ListTools(t.Context(), nil)
	if err != nil || len(first.Tools) != 1 || first.Tools[0].Name != "orders_echo" || first.NextCursor == "" {
		t.Fatalf("alice first page: %+v, %v", first, err)
	}
	second, err := alice.ListTools(t.Context(), &sdk.ListToolsParams{Cursor: first.NextCursor})
	if err != nil || len(second.Tools) != 1 || second.Tools[0].Name != "orders_secret" {
		t.Fatalf("alice second page: %+v, %v", second, err)
	}
	bobList, err := bob.ListTools(t.Context(), nil)
	if err != nil || len(bobList.Tools) != 1 || bobList.NextCursor != "" {
		t.Fatalf("bob list: %+v, %v", bobList, err)
	}
	checkExtensionPages(t, alice, bob, func() { revoked.Store(true) })
	if _, err := call(t.Context(), alice, "orders_secret", "{}"); err == nil {
		t.Fatal("revoked call succeeded")
	}
	if _, err := alice.ListTools(t.Context(), &sdk.ListToolsParams{Cursor: first.NextCursor}); err == nil {
		t.Fatal("revoked cursor succeeded")
	}
	if _, err := bob.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "orders://store/tenant/east"}); err == nil {
		t.Fatal("cross-tenant resource call succeeded")
	}
	for _, uri := range []string{"orders://orders/a%20b", "orders://orders/%61%20%62", "ORDERS://Orders/a%20%62"} {
		_, err := alice.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: uri})
		var rpc *jsonrpc.Error
		if !errors.As(err, &rpc) || rpc.Code != sdk.CodeResourceNotFound {
			t.Fatalf("alice read %s: %v", uri, err)
		}
	}
	for _, tc := range []struct{ raw, code, pointer, rule string }{
		{`{}`, "http_422", "#/mode", "required"},
		{`{"mode":"ok","unknown":0}`, "http_400", "#/unknown", ""},
		{`{"mode":""}`, "http_422", "#/mode", "required"},
		{`{"mode":"` + strings.Repeat("a", 50) + `"}`, "http_422", "#/mode", "max"},
		{`{"mode":"ok","count":"wrong"}`, "http_400", "#/count", ""},
		{`{"mode":"ok","mode":"other"}`, "http_400", "#/mode", ""},
	} {
		got, err := call(t.Context(), bob, "orders_echo", tc.raw)
		if err != nil || !got.IsError || got.StructuredContent != nil || len(got.Content) != 1 {
			t.Fatalf("invalid args %s: %+v, %v", tc.raw, got, err)
		}
		var failure mcp.Failure
		if err := json.Unmarshal([]byte(got.Content[0].(*sdk.TextContent).Text), &failure); err != nil {
			t.Fatal(err)
		}
		if failure.Code != tc.code || failure.Recovery == nil || len(failure.Recovery.Fields) != 1 ||
			failure.Recovery.Fields[0].Pointer != tc.pointer || failure.Recovery.Fields[0].Rule != tc.rule {
			t.Fatalf("invalid args %s: %+v", tc.raw, got.Content[0])
		}
	}
	for _, tc := range []struct{ method, target, value, pointer string }{
		{"prompt", "orders_failed", "too-long", "#/mode"},
		{"resource", "orders://orders/too-long", "", "#/id"},
	} {
		var err error
		if tc.method == "prompt" {
			_, err = bob.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: tc.target, Arguments: map[string]string{"mode": tc.value}})
		} else {
			_, err = bob.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: tc.target})
		}
		var rpc *jsonrpc.Error
		var failure mcp.Failure
		if !errors.As(err, &rpc) || rpc.Code != -32602 || json.Unmarshal(rpc.Data, &failure) != nil ||
			failure.Code != "http_422" || failure.Recovery == nil || len(failure.Recovery.Fields) != 1 ||
			failure.Recovery.Fields[0].Pointer != tc.pointer || failure.Recovery.Fields[0].Rule != "max" {
			t.Fatalf("invalid %s arguments: %v (%+v)", tc.method, err, failure)
		}
	}
	if api.Opened.Load() != 0 {
		t.Fatal("list, denial or invalid arguments constructed the receiver")
	}

	for _, tc := range []struct {
		principal  string
		c          *sdk.ClientSession
		args, want string
	}{
		{"alice", alice, `{"mode":"ok","count":0}`, `"count":0`},
		{"bob", bob, `{"mode":"ok"}`, `"count":null`},
	} {
		got, err := call(t.Context(), tc.c, "orders_echo", tc.args)
		if err != nil || got.IsError {
			t.Fatalf("echo: %+v, %v", got, err)
		}
		raw, _ := json.Marshal(got.StructuredContent)
		if !bytes.Contains(raw, []byte(tc.want)) || !bytes.Contains(raw, []byte(`"actor":"`+tc.principal+`"`)) {
			t.Fatalf("echo result: %s", raw)
		}
		awaitClose(false)
	}
	for mode, want := range map[string]string{"problem": "public detail", "opaque": "internal_error", "panic": "internal_error", "oversized": "output_too_large"} {
		got, err := call(t.Context(), bob, "orders_echo", `{"mode":"`+mode+`"}`)
		if err != nil || !got.IsError || got.StructuredContent != nil ||
			!strings.Contains(got.Content[0].(*sdk.TextContent).Text, want) ||
			strings.Contains(got.Content[0].(*sdk.TextContent).Text, "private") {
			t.Fatalf("%s: %+v, %v", mode, got, err)
		}
		awaitClose(true)
	}
	if result, err := call(t.Context(), bob, "orders_echo", `{"mode":"close_error"}`); err != nil || !result.IsError ||
		result.StructuredContent != nil || !strings.Contains(result.Content[0].(*sdk.TextContent).Text, "internal_error") {
		t.Fatalf("close error exposed a success: %+v, %v", result, err)
	}
	awaitClose(false)
	blob, err := bob.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "orders://store/report"})
	if err != nil || len(blob.Contents) != 1 || !bytes.Equal(blob.Contents[0].Blob, []byte{0, 128, 255}) {
		t.Fatalf("blob: %+v, %v", blob, err)
	}
	awaitClose(false)

	_, err = bob.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "orders://store/report-large"})
	var rpc *jsonrpc.Error
	if !errors.As(err, &rpc) || rpc.Code != -32000 || !strings.Contains(string(rpc.Data), `"code":"output_too_large"`) {
		t.Fatalf("expected output_too_large for a 1500-byte blob with an 1800-byte limit: %v", err)
	}
	awaitClose(true)

	for _, uri := range []string{"orders://orders/a%20b", "ORDERS://Orders/%61%20%62"} {
		got, err := bob.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: uri})
		if err != nil || len(got.Contents) != 1 || got.Contents[0].URI != "orders://orders/a%20b" || got.Contents[0].Text != "a b" {
			t.Fatalf("bob read %s: %+v, %v", uri, got, err)
		}
		awaitClose(false)
	}

	for mode, want := range map[string]string{"problem": "public prompt detail", "opaque": "operation failed"} {
		_, err := bob.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "orders_failed", Arguments: map[string]string{"mode": mode}})
		var rpc *jsonrpc.Error
		if !errors.As(err, &rpc) || rpc.Code != -32000 || !strings.Contains(strings.ToLower(rpc.Message), want) ||
			strings.Contains(rpc.Message, "private") {
			t.Fatalf("prompt %s: %v", mode, err)
		}
		awaitClose(true)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	async := func(ctx context.Context, c *sdk.ClientSession) <-chan error {
		done := make(chan error, 1)
		go func() {
			r, err := call(ctx, c, "orders_echo", `{"mode":"wait"}`)
			if err == nil && r.IsError {
				err = errors.New(r.Content[0].(*sdk.TextContent).Text)
			}
			done <- err
		}()
		return done
	}
	cancelled, finishing := async(ctx, bob), async(t.Context(), alice)
	for range 2 {
		select {
		case <-api.Waiting:
		case <-time.After(5 * time.Second):
			t.Fatal("calls did not receive separate scopes")
		}
	}
	cancel()
	if err := <-cancelled; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call: %v", err)
	}
	awaitClose(true)
	api.Release <- struct{}{}
	if err := <-finishing; err != nil {
		t.Fatal(err)
	}
	awaitClose(false)
	if got := api.Opened.Load(); got != 15 {
		t.Errorf("opened scopes = %d, want 15", got)
	}
}

func checkExtensionPages(t *testing.T, alice, bob *sdk.ClientSession, revoke func()) {
	t.Helper()
	type listFunc func(*sdk.ClientSession, string) ([]string, string, error)
	lists := []struct {
		name, first, second string
		list                listFunc
	}{
		{"resources", "orders://store/report", "orders://store/report-large", func(c *sdk.ClientSession, cursor string) ([]string, string, error) {
			page, err := c.ListResources(t.Context(), &sdk.ListResourcesParams{Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			var ids []string
			for _, entry := range page.Resources {
				ids = append(ids, entry.URI)
			}
			return ids, page.NextCursor, nil
		}},
		{"templates", "orders://orders/{id}", "orders://store/tenant/{tenant}", func(c *sdk.ClientSession, cursor string) ([]string, string, error) {
			page, err := c.ListResourceTemplates(t.Context(), &sdk.ListResourceTemplatesParams{Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			var ids []string
			for _, entry := range page.ResourceTemplates {
				ids = append(ids, entry.URITemplate)
			}
			return ids, page.NextCursor, nil
		}},
		{"prompts", "orders_failed", "orders_summary", func(c *sdk.ClientSession, cursor string) ([]string, string, error) {
			page, err := c.ListPrompts(t.Context(), &sdk.ListPromptsParams{Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			var ids []string
			for _, entry := range page.Prompts {
				ids = append(ids, entry.Name)
			}
			return ids, page.NextCursor, nil
		}},
	}
	cursors := make(map[string]string)
	check := func(name string, list listFunc, session *sdk.ClientSession, cursor, want string, more bool) string {
		t.Helper()
		ids, next, err := list(session, cursor)
		if err != nil || len(ids) != 1 || ids[0] != want || (next != "") != more {
			t.Fatalf("%s: got %v, cursor %q, err %v; want %q, more=%t", name, ids, next, err, want, more)
		}
		return next
	}
	checkInvalid := func(name string, list listFunc, session *sdk.ClientSession, cursor string) {
		t.Helper()
		_, _, err := list(session, cursor)
		var rpc *jsonrpc.Error
		if !errors.As(err, &rpc) || rpc.Code != -32602 || rpc.Message != "invalid cursor" {
			t.Fatalf("%s: expected invalid cursor, got %v", name, err)
		}
	}
	for _, entry := range lists {
		cursor := check(entry.name, entry.list, alice, "", entry.first, true)
		cursors[entry.name] = cursor
		check(entry.name, entry.list, alice, cursor, entry.second, false)
		check(entry.name, entry.list, bob, "", entry.first, false)
		checkInvalid(entry.name, entry.list, bob, cursor)
	}
	revoke()
	for _, entry := range lists {
		checkInvalid(entry.name, entry.list, alice, cursors[entry.name])
		check(entry.name, entry.list, alice, "", entry.first, false)
		check(entry.name, entry.list, bob, "", entry.first, false)
	}
}
