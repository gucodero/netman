package mcp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gucodero/netman/internal/mcpuri"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yosida95/uritemplate/v3"
)

func (s *server) registerExtensions() error {
	for _, p := range s.cfg.prompts {
		if s.prompts[p.info.Name] != nil {
			return fmt.Errorf("netman/mcp: duplicate prompt %q", p.info.Name)
		}
		info, err := cloneJSON(p.info)
		if err != nil {
			return err
		}
		s.prompts[info.Name] = info
	}
	for _, r := range s.cfg.resources {
		if s.resources[r.info.URI] != nil {
			return fmt.Errorf("netman/mcp: duplicate resource %q", r.info.URI)
		}
		info, err := cloneJSON(r.info)
		if err != nil {
			return err
		}
		s.resources[info.URI] = info
	}
	for _, t := range s.cfg.templates {
		if _, ok := s.templates[t.info.URITemplate]; ok {
			return fmt.Errorf("netman/mcp: duplicate resource template %q", t.info.URITemplate)
		}
		match, err := uritemplate.New(t.info.URITemplate)
		if err != nil {
			return fmt.Errorf("netman/mcp: resource template: %w", err)
		}
		info, err := cloneJSON(t.info)
		if err != nil {
			return err
		}
		s.templates[info.URITemplate] = registeredTemplate{info, match}
	}
	return nil
}

func (s *server) installExtensions() {
	for _, p := range s.cfg.prompts {
		s.protocol.AddPrompt(s.prompts[p.info.Name], beforeDeadline(p.run))
	}
	for _, r := range s.cfg.resources {
		s.protocol.AddResource(s.resources[r.info.URI], beforeDeadline(r.run))
	}
	for _, t := range s.cfg.templates {
		s.protocol.AddResourceTemplate(s.templates[t.info.URITemplate].info, beforeDeadline(t.run))
	}
}

// The SDK resolves extension handlers after the policy has run.
func beforeDeadline[Request, Result any](run func(context.Context, *Request) (*Result, error)) func(context.Context, *Request) (*Result, error) {
	return func(ctx context.Context, req *Request) (*Result, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return run(ctx, req)
	}
}

func cloneJSON[T any](value T) (*T, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var copy T
	err = json.Unmarshal(data, &copy)
	return &copy, err
}

func (s *server) readOperation(uri string) (Operation, map[string]string, bool) {
	if concrete, err := mcpuri.Parse(uri, false); err == nil {
		for id, local := range s.structResources {
			if args, ok := local.uri.Match(concrete); ok {
				if s.resources[uri] != nil && uri != id {
					return Operation{}, nil, false
				}
				for other, t := range s.templates {
					if other != id && s.structResources[other].info.Kind == "" && t.match.Regexp().MatchString(uri) {
						return Operation{}, nil, false
					}
				}
				return Operation{Kind: local.info.Kind, ID: id, Name: local.info.Name, Target: concrete.Canonical()}, args, true
			}
		}
	}
	if info := s.resources[uri]; info != nil && s.structResources[uri].info.Kind == "" {
		return Operation{Kind: "resource", ID: uri, Name: info.Name, Target: uri}, nil, true
	}
	// An ambiguous resolution has no single policy to apply.
	var op Operation
	for id, t := range s.templates {
		if s.structResources[id].info.Kind == "" && t.match.Regexp().MatchString(uri) {
			if op.ID != "" {
				return Operation{}, nil, false
			}
			op = Operation{Kind: "resource_template", ID: id, Name: t.info.Name, Target: uri}
		}
	}
	return op, nil, op.ID != ""
}

type outputLimitKey struct{}

func (s *server) receive(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (result sdk.Result, err error) {
		id := requestIdentity(ctx)
		event := Event{Stage: "operation", RequestID: id.requestID, Method: methodLabel(method)}
		start := time.Now()
		limit := s.cfg.Limits.MaxOutputBytes
		if versioned, ok := req.(interface{ ProtocolVersion() string }); ok &&
			versioned.ProtocolVersion() >= "2026-07-28" {
			limit -= s.wireOverhead
			ctx = context.WithValue(ctx, outputLimitKey{}, limit)
		}
		defer func() {
			if recover() != nil {
				if method == "tools/call" {
					result, err = internalError(ctx), nil
				} else {
					result, err = nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "operation failed"}
				}
			}
			if err == nil && result != nil {
				raw, marshalErr := json.Marshal(result)
				if marshalErr != nil || len(raw) > limit {
					if method == "tools/call" {
						result = outputTooLarge()
					} else {
						result, err = nil, &jsonrpc.Error{Code: -32000, Message: "output limit exceeded"}
					}
				}
			}
			if err != nil {
				if event.Outcome == "" {
					event.Outcome = "protocol_error"
				}
			} else if tool, ok := result.(*sdk.CallToolResult); ok && tool.IsError {
				event.Outcome = "tool_error"
			} else {
				event.Outcome = "ok"
			}
			event.Duration = time.Since(start)
			s.observe(event)
		}()

		ctx, cancel := context.WithTimeout(ctx, s.cfg.Limits.Timeout)
		defer cancel()
		switch method {
		case "tools/call", "tools/list", "prompts/get", "prompts/list",
			"resources/read", "resources/list", "resources/templates/list":
			select {
			case s.slots <- struct{}{}:
				defer func() { <-s.slots }()
			default:
				if method == "tools/call" {
					return busy(), nil
				}
				return nil, &jsonrpc.Error{Code: -32000, Message: "server busy", Data: json.RawMessage(`{"retryAfter":1}`)}
			}
			if ctx.Err() != nil {
				return operationTimeout(method)
			}
		}

		p := id.principal
		var called registeredTool
		var promptOp, resourceOp Operation
		var resourceArgs map[string]string
		switch req := req.(type) {
		case *sdk.CallToolRequest:
			if req.Params == nil {
				return nil, unavailable()
			}
			catalog := s.tools
			localStandalone := s.cfg.standaloneLocal && s.tools[req.Params.Name].info != nil
			if !localStandalone && (s.gateway || len(s.remotes) != 0) {
				catalog = s.remoteCall(ctx, req.Params.Arguments, req.Params.Name)
			}
			item, ok := catalog[req.Params.Name]
			called = item
			event.Tool = "unknown"
			if ok {
				event.Tool = item.op.Name
			}
			op := item.op
			op.Action, op.Arguments = "call", req.Params.Arguments
			if !ok || !s.allowed(ctx, op, item.authorize) ||
				(localStandalone && s.hasRemoteCollision(ctx, op.Name)) ||
				(s.gateway && item.remote != nil && !s.confirmGatewayCall(ctx, item, op.Arguments)) {
				if ctx.Err() != nil {
					return operationTimeout(method)
				}
				event.Outcome = "unavailable"
				return nil, unavailable()
			}
		case *sdk.GetPromptRequest:
			if req.Params == nil || s.prompts[req.Params.Name] == nil {
				return nil, unavailable()
			}
			name := req.Params.Name
			args := promptArguments(ctx, req.Params.Arguments, s.structPrompts[name].info.Kind != "")
			promptOp = Operation{Kind: "prompt", ID: name, Name: name, Action: "call", Arguments: args}
			if !s.allowed(ctx, promptOp, nil) {
				if ctx.Err() != nil {
					return operationTimeout(method)
				}
				return nil, unavailable()
			}
		case *sdk.ReadResourceRequest:
			if req.Params == nil {
				return nil, unavailable()
			}
			uri := req.Params.URI
			var ok bool
			resourceOp, resourceArgs, ok = s.readOperation(uri)
			resourceOp.Action = "call"
			if !ok || !s.allowed(ctx, resourceOp, nil) {
				if ctx.Err() != nil {
					return operationTimeout(method)
				}
				return nil, sdk.ResourceNotFoundError(uri)
			}
		}

		if ctx.Err() != nil {
			return operationTimeout(method)
		}
		switch req := req.(type) {
		case *sdk.ListToolsRequest:
			var cursor string
			if req.Params != nil {
				cursor = req.Params.Cursor
			}
			catalog := s.tools
			if s.gateway || len(s.remotes) != 0 {
				catalog = s.remoteTools(ctx)
			}
			items := visible(ctx, s, catalog, func(item registeredTool) Operation { return item.op })
			result, err = page(s, p, method, cursor, items, limit, func(names []string, next string) sdk.Result {
				return &sdk.ListToolsResult{Tools: project(names, catalog, func(t registeredTool) *sdk.Tool { return t.info }),
					NextCursor: next, Cacheable: privateCache()}
			})
		case *sdk.ListPromptsRequest:
			var cursor string
			if req.Params != nil {
				cursor = req.Params.Cursor
			}
			items := visible(ctx, s, s.prompts, func(info *sdk.Prompt) Operation {
				return Operation{Kind: "prompt", ID: info.Name, Name: info.Name}
			})
			result, err = page(s, p, method, cursor, items, limit, func(names []string, next string) sdk.Result {
				return &sdk.ListPromptsResult{Prompts: project(names, s.prompts, func(p *sdk.Prompt) *sdk.Prompt { return p }),
					NextCursor: next, Cacheable: privateCache()}
			})
		case *sdk.ListResourcesRequest:
			var cursor string
			if req.Params != nil {
				cursor = req.Params.Cursor
			}
			items := visible(ctx, s, s.resources, func(info *sdk.Resource) Operation {
				target := info.URI
				if local, ok := s.structResources[info.URI]; ok {
					target = local.uri.Canonical()
				}
				return Operation{Kind: "resource", ID: info.URI, Name: info.Name, Target: target}
			})
			result, err = page(s, p, method, cursor, items, limit, func(names []string, next string) sdk.Result {
				return &sdk.ListResourcesResult{Resources: project(names, s.resources, func(r *sdk.Resource) *sdk.Resource { return r }),
					NextCursor: next, Cacheable: privateCache()}
			})
		case *sdk.ListResourceTemplatesRequest:
			var cursor string
			if req.Params != nil {
				cursor = req.Params.Cursor
			}
			items := visible(ctx, s, s.templates, func(t registeredTemplate) Operation {
				return Operation{Kind: "resource_template", ID: t.info.URITemplate, Name: t.info.Name}
			})
			result, err = page(s, p, method, cursor, items, limit, func(names []string, next string) sdk.Result {
				return &sdk.ListResourceTemplatesResult{ResourceTemplates: project(names, s.templates, func(t registeredTemplate) *sdk.ResourceTemplate { return t.info }),
					NextCursor: next, Cacheable: privateCache()}
			})
		case *sdk.CallToolRequest:
			result, err = called.run(ctx, req)
			if errors.Is(err, errGatewayRouteUnavailable) {
				event.Outcome = "unavailable"
				return nil, unavailable()
			}
		case *sdk.GetPromptRequest:
			if local, ok := s.structPrompts[promptOp.ID]; ok {
				result, err = s.getStructPrompt(ctx, promptOp, local)
			} else {
				result, err = next(ctx, method, req)
			}
		case *sdk.ReadResourceRequest:
			if local, ok := s.structResources[resourceOp.ID]; ok {
				result, err = s.readStructResource(ctx, resourceOp, resourceArgs, local)
			} else {
				result, err = next(ctx, method, req)
			}
		default:
			result, err = next(ctx, method, req)
		}
		if ctx.Err() != nil {
			return operationTimeout(method)
		}
		return result, err
	}
}

func operationTimeout(method string) (sdk.Result, error) {
	if method == "tools/call" {
		return toolError("deadline_exceeded", "The operation did not complete in time."), nil
	}
	return nil, &jsonrpc.Error{Code: -32000, Message: "operation timed out"}
}

func (s *server) allowed(ctx context.Context, op Operation, local Authorizer) bool {
	p := requestIdentity(ctx).principal
	return p.Actor != "" && ctx.Err() == nil && s.cfg.Authorize(ctx, p, op) && ctx.Err() == nil &&
		(local == nil || local(ctx, p, op) && ctx.Err() == nil)
}

func visible[T any](ctx context.Context, s *server, catalog map[string]T, operation func(T) Operation) []string {
	keys := make([]string, 0, len(catalog))
	for name, item := range catalog {
		op := operation(item)
		op.Action = "list"
		var local Authorizer
		if tool, ok := any(item).(registeredTool); ok {
			local = tool.authorize
		}
		if s.allowed(ctx, op, local) {
			keys = append(keys, name)
		}
	}
	slices.Sort(keys)
	return keys
}

func project[T, V any](keys []string, catalog map[string]T, value func(T) V) []V {
	items := make([]V, 0, len(keys))
	for _, key := range keys {
		items = append(items, value(catalog[key]))
	}
	return items
}

func page(s *server, p Principal, method, cursor string, items []string, limit int,
	build func([]string, string) sdk.Result) (sdk.Result, error) {
	// Bind the offset to the actor, tenant, method and current authorized view.
	view, _ := json.Marshal([]any{p, method, items})
	mac := hmac.New(sha256.New, s.cursorKey)
	mac.Write(view)
	sign := func(offset uint64) []byte {
		data := binary.BigEndian.AppendUint64(nil, offset)
		h := hmac.New(sha256.New, mac.Sum(nil))
		h.Write(data)
		return h.Sum(data)
	}
	start := 0
	if cursor != "" {
		data, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(data) != 8+sha256.Size {
			return nil, invalidCursor()
		}
		offset := binary.BigEndian.Uint64(data)
		if offset == 0 || offset >= uint64(len(items)) || !hmac.Equal(data, sign(offset)) {
			return nil, invalidCursor()
		}
		start = int(offset)
	}
	end := start + min(len(items)-start, s.cfg.Limits.PageSize)
	for {
		next := ""
		if end < len(items) {
			next = base64.RawURLEncoding.EncodeToString(sign(uint64(end)))
		}
		result := build(items[start:end], next)
		if data, err := json.Marshal(result); err == nil && len(data) <= limit {
			return result, nil
		}
		if end <= start+1 {
			return nil, &jsonrpc.Error{Code: -32000, Message: "output limit exceeded"}
		}
		end = start + (end-start)/2
	}
}

func invalidCursor() error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "invalid cursor"}
}
