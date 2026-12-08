package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gucodero/netman"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStructRegistrationConflicts(t *testing.T) {
	noop := func(context.Context, struct{}, func(any) error) error { return nil }
	tests := []struct {
		name, errorText string
		local           StructOperation
		hook            func(*Config) error
	}{
		{
			name: "tool added by hook", errorText: "duplicate tool",
			local: StructOperation{Kind: "tool", Name: "shared", ID: "shared",
				InputSchema: []byte(`{"type":"object"}`), OutputSchema: []byte(`{"type":"object"}`)},
			hook: func(c *Config) error {
				return c.AddTool(Tool{Name: "shared", InputSchema: []byte(`{"type":"object"}`), OutputSchema: []byte(`{"type":"object"}`),
					Authorize: func(context.Context, Principal, Operation) bool { return true },
					Handler:   func(context.Context, Principal, json.RawMessage) (any, error) { return nil, nil },
				})
			},
		},
		{
			name: "prompt added by hook", errorText: "duplicate prompt",
			local: StructOperation{Kind: "prompt", Name: "shared", ID: "shared"},
			hook: func(c *Config) error {
				return c.AddPrompt(sdk.Prompt{Name: "shared"}, func(context.Context, *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) { return nil, nil })
			},
		},
		{
			name: "overlapping resource added by hook", errorText: "overlapping resource uris",
			local: StructOperation{Kind: "resource_template", Name: "shared", ID: "orders://store/{id}"},
			hook: func(c *Config) error {
				return c.AddResource(sdk.Resource{Name: "resource", URI: "orders://store/%66ixed"}, func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) { return nil, nil })
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := NewConfig("/mcp")
			cfg.Authenticate = func(*http.Request) (Principal, string, error) { return Principal{Actor: "actor"}, "", nil }
			cfg.Authorize = func(context.Context, Principal, Operation) bool { return true }
			if err := RegisterStruct(cfg, tc.local, nil, nil, noop); err != nil {
				t.Fatal(err)
			}
			if err := tc.hook(cfg); err != nil {
				t.Fatal(err)
			}
			if _, err := cfg.Compose(http.NotFoundHandler()); err == nil || !strings.Contains(err.Error(), tc.errorText) {
				t.Fatalf("compose = %v, want %q", err, tc.errorText)
			}
		})
	}
}

func TestStructResourceAdvancedOverlap(t *testing.T) {
	cfg := NewConfig("/mcp")
	cfg.Authenticate = func(*http.Request) (Principal, string, error) { return Principal{Actor: "actor"}, "", nil }
	cfg.Authorize = func(context.Context, Principal, Operation) bool { return true }
	if err := RegisterStruct(cfg, StructOperation{Kind: "resource_template", Name: "item", ID: "orders://store/items/{item}"},
		nil, nil, func(context.Context, struct{}, func(any) error) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := cfg.AddResourceTemplate(sdk.ResourceTemplate{Name: "advanced", URITemplate: "orders://store/{+path}"},
		func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	s, err := cfg.build(nil)
	if err != nil {
		t.Fatal(err)
	}
	if op, _, ok := s.readOperation("orders://store/items/42"); ok {
		t.Fatalf("ambiguous resource resolved to %+v", op)
	}
	if op, _, ok := s.readOperation("orders://store/other"); !ok || op.Name != "advanced" {
		t.Fatalf("unambiguous resource resolved to %+v, %t", op, ok)
	}
}

func TestMalformedStructToolArguments(t *testing.T) {
	cfg := NewConfig("/mcp")
	cfg.MapProblem = func(_ context.Context, _ Operation, _ netman.Problem, f Failure) Failure {
		f.Message = "Public message."
		return f
	}
	op := StructOperation{Kind: "tool", Name: "example"}
	if err := RegisterStruct(cfg, op, nil, nil, func(context.Context, struct{}, func(any) error) error {
		t.Fatal("handler ran with malformed JSON")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	err := cfg.structOperations[0].run(t.Context(), json.RawMessage(`{"name":`), nil, nil, nil)
	s := server{cfg: *cfg}
	result, err := s.structError(t.Context(), Operation{Kind: op.Kind, Name: op.Name}, err)
	if err != nil || !result.IsError {
		t.Fatalf("malformed tool arguments: %+v, %v", result, err)
	}
	var failure Failure
	if err := json.Unmarshal([]byte(result.Content[0].(*sdk.TextContent).Text), &failure); err != nil {
		t.Fatal(err)
	}
	if failure.Code != "http_400" || failure.Message != "Public message." ||
		failure.Recovery == nil || len(failure.Recovery.Fields) != 1 || failure.Recovery.Fields[0].Pointer != "#" {
		t.Fatalf("malformed tool arguments: %+v", failure)
	}
}
