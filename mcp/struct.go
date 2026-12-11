package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/internal/mcpuri"
	"github.com/gucodero/tagman"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"github.com/yosida95/uritemplate/v3"
)

// StructOperation describes a generated operation. Applications register
// manual extensions with the AddTool, AddPrompt and AddResource methods.
type StructOperation struct {
	Kind, ID, Name, Description, MIME string
	InputSchema, OutputSchema         json.RawMessage
	Annotations                       Annotations
	Arguments                         []*sdk.PromptArgument
}

type structOperation struct {
	info StructOperation
	run  func(context.Context, json.RawMessage, map[string]string, func() error, func(any) error) error
	uri  mcpuri.URI
}

// RegisterStruct binds a generated typed adapter. The adapter calls encode
// while its scope is open and passes the resulting error to the scope closer.
func RegisterStruct[In any](cfg *Config, info StructOperation, bind func(*In, map[string]string), validate func(*In) error,
	run func(context.Context, In, func(any) error) error) error {
	op := structOperation{info: info, run: func(ctx context.Context, raw json.RawMessage, values map[string]string, check func() error, encode func(any) error) error {
		var in In
		if bind != nil {
			bind(&in, values)
		} else if len(raw) != 0 {
			req := &http.Request{Body: io.NopCloser(bytes.NewReader(raw))}
			if err := netman.DecodeJSON(req, &in); err != nil {
				var problem *netman.Problem
				if !errors.As(err, &problem) {
					return argumentProblem("#", "must be valid JSON")
				}
				if len(problem.Errors) == 0 {
					problem.Errors = []netman.InvalidParam{{In: "body", Pointer: "#", Detail: problem.Detail}}
				}
				return &structArgumentError{problem}
			}
		}
		if validate != nil {
			if err := validate(&in); err != nil {
				var fields tagman.Errors
				if !errors.As(err, &fields) {
					return argumentProblem("#", "is invalid")
				}
				return &structArgumentError{netman.Invalid(fields, nil).(*netman.Problem)}
			}
		}
		if check != nil {
			if err := check(); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return run(ctx, in, encode)
	}}
	if info.Kind == "resource" || info.Kind == "resource_template" {
		var err error
		op.uri, err = mcpuri.Parse(info.ID, info.Kind == "resource_template")
		if err != nil {
			return err
		}
	}
	cfg.structOperations = append(cfg.structOperations, op)
	return nil
}

// structArgumentError distinguishes binding failures from handler problems.
type structArgumentError struct{ *netman.Problem }

func argumentProblem(pointer, detail string) *structArgumentError {
	p := netman.BadRequest("the operation has invalid arguments")
	p.Errors = []netman.InvalidParam{{In: "body", Pointer: pointer, Detail: detail}}
	return &structArgumentError{p}
}

func argumentPointer(names ...string) string {
	var path tagman.Path
	for _, name := range names {
		path = append(path, tagman.Field(name))
	}
	return "#" + path.Pointer()
}

type duplicateProperty string

func (duplicateProperty) Error() string { return "duplicate JSON property" }

func malformedArguments(err error) *structArgumentError {
	var duplicate duplicateProperty
	if errors.As(err, &duplicate) {
		return argumentProblem(argumentPointer(string(duplicate)), "must appear only once")
	}
	return argumentProblem("#", "must be valid JSON")
}

func schemaArgumentProblem(err error) error {
	if err == nil {
		return nil
	}
	p := netman.BadRequest("the arguments do not match the input schema")
	var addFields func(*jsonschema.ValidationError)
	addFields = func(e *jsonschema.ValidationError) {
		add := func(pointer, detail string) {
			p.Errors = append(p.Errors, netman.InvalidParam{In: "body", Pointer: pointer, Detail: detail})
		}
		pointer := argumentPointer(e.InstanceLocation...)
		switch k := e.ErrorKind.(type) {
		case *kind.AdditionalProperties:
			for _, name := range slices.Sorted(slices.Values(k.Properties)) {
				add(pointer+argumentPointer(name)[1:], "is not a field of the request")
			}
		case *kind.Required:
			for _, name := range k.Missing {
				add(pointer+argumentPointer(name)[1:], "is required")
			}
		default:
			if len(e.Causes) == 0 {
				add(pointer, "does not match the input schema")
			}
		}
		for _, cause := range e.Causes {
			addFields(cause)
		}
	}
	var validation *jsonschema.ValidationError
	if errors.As(err, &validation) {
		addFields(validation)
	}
	return &structArgumentError{p}
}

var (
	errStructOutput = errors.New("invalid operation output")
	errStructLimit  = errors.New("operation output limit exceeded")
)

func (s *server) structLimit(ctx context.Context) int {
	if limit, ok := ctx.Value(outputLimitKey{}).(int); ok {
		return limit
	}
	return s.cfg.Limits.MaxOutputBytes
}

func (s *server) checkStructOutput(ctx context.Context, result sdk.Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return errStructOutput
	}
	if len(raw) > s.structLimit(ctx) {
		return errStructLimit
	}
	return nil
}

func (s *server) structError(ctx context.Context, op Operation, err error) (*sdk.CallToolResult, error) {
	var invalid *structArgumentError
	if errors.As(err, &invalid) {
		failure := s.problemFailure(ctx, op, *invalid.Problem, "")
		if op.Kind == "tool" {
			return failureResult(failure), nil
		}
		raw, err := json.Marshal(failure)
		if err != nil || len(raw) > s.structLimit(ctx) {
			raw = []byte(`{"code":"invalid_arguments","message":"The operation has invalid arguments."}`)
		}
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "invalid arguments", Data: json.RawMessage(raw)}
	}
	var problem *netman.Problem
	var failure Failure
	switch {
	case errors.Is(err, errStructLimit):
		if op.Kind == "tool" {
			return outputTooLarge(), nil
		}
		failure = Failure{Code: "output_too_large", Message: "The operation exceeded the output limit."}
	case errors.Is(err, errStructOutput):
		if op.Kind == "tool" {
			return contractError(), nil
		}
		failure = Failure{Code: "invalid_output", Message: "The operation returned an unexpected response."}
	case errors.As(err, &problem) && problem != nil && problem.Status >= 400 && problem.Status < 600 &&
		(problem.Status < 500 || problem.Type != "" && problem.Type != "about:blank"):
		failure = s.problemFailure(ctx, op, *problem, "")
		if op.Kind == "tool" {
			return failureResult(failure), nil
		}
	default:
		slog.ErrorContext(ctx, "netman/mcp: struct operation failed",
			"kind", op.Kind, "id", op.ID, "request_id", requestIdentity(ctx).requestID, "error", err)
		if op.Kind == "tool" {
			return internalError(ctx), nil
		}
		failure = Failure{Code: "internal_error", Message: "The operation failed."}
	}
	failure.Code = boundedProblemText(failure.Code)
	failure.Message = boundedProblemText(failure.Message)
	failure.Recovery = nil
	raw, _ := json.Marshal(failure)
	return nil, &jsonrpc.Error{Code: -32000, Message: failure.Message, Data: json.RawMessage(raw)}
}

func boundedProblemText(value any) string {
	const maxMessageBytes = 512
	text, _ := value.(string)
	var message strings.Builder
	for _, r := range text {
		if unicode.IsControl(r) {
			continue
		}
		if message.Len()+utf8.RuneLen(r) > maxMessageBytes {
			break
		}
		message.WriteRune(r)
	}
	return strings.TrimSpace(message.String())
}

func (s *server) registerStructs() error {
	s.structPrompts = map[string]structOperation{}
	s.structResources = map[string]structOperation{}
	for _, local := range s.cfg.structOperations {
		info := local.info
		op := Operation{Kind: info.Kind, ID: info.ID, Name: info.Name}
		switch info.Kind {
		case "tool":
			if err := s.registerTool(op, info.Description, info.InputSchema, info.OutputSchema, info.Annotations, true,
				func(ctx context.Context, op Operation, _ map[string]any, out *jsonschema.Schema, check func() error) (*sdk.CallToolResult, error) {
					var result *sdk.CallToolResult
					err := local.run(ctx, op.Arguments, nil, check, func(value any) error {
						var err error
						result, err = encodeToolResult(struct {
							Data any `json:"data"`
						}{value}, out, s.structLimit(ctx))
						if err != nil {
							return err
						}
						return s.checkStructOutput(ctx, result)
					})
					if err != nil {
						return s.structError(ctx, op, err)
					}
					return result, nil
				}); err != nil {
				return err
			}
		case "prompt":
			if s.prompts[info.Name] != nil {
				return fmt.Errorf("netman/mcp: duplicate prompt %q", info.Name)
			}
			p := &sdk.Prompt{Name: info.Name, Description: info.Description, Arguments: info.Arguments}
			s.prompts[info.Name], s.structPrompts[info.Name] = p, local
		case "resource", "resource_template":
			if err := s.registerStructResource(local); err != nil {
				return err
			}
		default:
			return fmt.Errorf("netman/mcp: invalid struct operation kind %q", info.Kind)
		}
	}
	return nil
}

func (s *server) registerStructResource(local structOperation) error {
	info := local.info
	collision := func(id string) error {
		return fmt.Errorf("netman/mcp: overlapping resource uris %q and %q", info.ID, id)
	}
	for id, other := range s.structResources {
		if local.uri.Overlaps(other.uri) {
			return collision(id)
		}
	}
	for id := range s.resources {
		if other, err := mcpuri.Parse(id, false); err == nil && local.uri.Overlaps(other) {
			return collision(id)
		}
	}
	for id, other := range s.templates {
		if restricted, err := mcpuri.Parse(id, true); err == nil && local.uri.Overlaps(restricted) ||
			info.Kind == "resource" && other.match != nil && other.match.Regexp().MatchString(info.ID) {
			return collision(id)
		}
	}
	if info.Kind == "resource" {
		s.resources[info.ID] = &sdk.Resource{URI: info.ID, Name: info.Name, Description: info.Description, MIMEType: info.MIME}
	} else {
		template, err := uritemplate.New(info.ID)
		if err != nil {
			return err
		}
		s.templates[info.ID] = registeredTemplate{info: &sdk.ResourceTemplate{URITemplate: info.ID, Name: info.Name, Description: info.Description, MIMEType: info.MIME}, match: template}
	}
	s.structResources[info.ID] = local
	return nil
}

type requestJSONKey struct{}

// The SDK decodes arguments into map[string]string before netman's
// receiving middleware. Keep the original JSON for policy and validation,
// and pass a placeholder to the SDK if it cannot decode a declared prompt.
func (s *server) preservePromptArguments(r *http.Request, raw []byte) *http.Request {
	var message map[string]json.RawMessage
	var method string
	if json.Unmarshal(raw, &message) != nil || json.Unmarshal(message["method"], &method) != nil || method != "prompts/get" {
		return r
	}
	var params map[string]json.RawMessage
	var name string
	if json.Unmarshal(message["params"], &params) != nil ||
		json.Unmarshal(params["name"], &name) != nil || s.structPrompts[name].info.Kind == "" {
		return r
	}
	r = r.WithContext(context.WithValue(r.Context(), requestJSONKey{}, raw))
	var args map[string]string
	if arguments := params["arguments"]; len(arguments) != 0 && json.Unmarshal(arguments, &args) != nil {
		params["arguments"] = json.RawMessage("{}")
		message["params"], _ = json.Marshal(params)
		body, _ := json.Marshal(message)
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
	}
	return r
}

func promptArguments(ctx context.Context, arguments map[string]string, declared bool) json.RawMessage {
	if raw, _ := ctx.Value(requestJSONKey{}).([]byte); declared && len(raw) != 0 {
		// The SDK's map[string]string turns a JSON null into an empty string.
		// Preserve the original members for authorization and validation.
		var message struct {
			Params struct {
				Arguments json.RawMessage `json:"arguments"`
			} `json:"params"`
		}
		if json.Unmarshal(raw, &message) == nil && message.Params.Arguments != nil {
			return message.Params.Arguments
		}
	}
	if declared && arguments == nil {
		return json.RawMessage("{}")
	}
	raw, _ := json.Marshal(arguments)
	return raw
}

func (s *server) getStructPrompt(ctx context.Context, op Operation, local structOperation) (sdk.Result, error) {
	invalid := func(problem *structArgumentError) (sdk.Result, error) {
		_, err := s.structError(ctx, op, problem)
		return nil, err
	}
	value, err := parseValue(op.Arguments)
	if err != nil {
		return invalid(malformedArguments(err))
	}
	object, ok := value.(map[string]any)
	if !ok {
		return invalid(argumentProblem("#", "must be an object"))
	}
	args := make(map[string]string, len(object))
	known := make(map[string]bool, len(local.info.Arguments))
	problem := netman.BadRequest("the operation has invalid arguments")
	addField := func(name, detail string) {
		problem.Errors = append(problem.Errors, netman.InvalidParam{In: "body", Pointer: argumentPointer(name), Detail: detail})
	}
	for _, arg := range local.info.Arguments {
		known[arg.Name] = true
		if _, ok := object[arg.Name]; !ok && arg.Required {
			addField(arg.Name, "is required")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(object)) {
		value, ok := object[name].(string)
		switch {
		case !known[name]:
			addField(name, "is not a field of the request")
		case !ok:
			addField(name, "must be a string")
		default:
			args[name] = value
		}
	}
	if len(problem.Errors) != 0 {
		return invalid(&structArgumentError{problem})
	}
	var result *sdk.GetPromptResult
	err = local.run(ctx, nil, args, nil, func(value any) error {
		text, ok := value.(string)
		if !ok || !utf8.ValidString(text) {
			return errStructOutput
		}
		result = &sdk.GetPromptResult{Messages: []*sdk.PromptMessage{{Role: "user", Content: &sdk.TextContent{Text: text}}}}
		return s.checkStructOutput(ctx, result)
	})
	if err != nil {
		_, err = s.structError(ctx, op, err)
		return nil, err
	}
	return result, nil
}

func (s *server) readStructResource(ctx context.Context, op Operation, args map[string]string, local structOperation) (sdk.Result, error) {
	var result *sdk.ReadResourceResult
	err := local.run(ctx, nil, args, nil, func(value any) error {
		mime := local.info.MIME
		content := &sdk.ResourceContents{URI: op.Target, MIMEType: mime}
		switch {
		case mime == "application/json":
			data, err := json.Marshal(value)
			if err != nil {
				return errStructOutput
			}
			content.Text = string(data)
		case strings.HasPrefix(mime, "text/"):
			text, ok := value.(string)
			if !ok || !utf8.ValidString(text) {
				return errStructOutput
			}
			content.Text = text
		default:
			blob, ok := value.([]byte)
			if !ok {
				return errStructOutput
			}
			if blob == nil {
				blob = []byte{}
			}
			content.Blob = blob
		}
		result = &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{content}}
		if err := s.checkStructOutput(ctx, result); err != nil {
			return err
		}
		content.Blob = slices.Clone(content.Blob)
		return nil
	})
	if err != nil {
		_, err = s.structError(ctx, op, err)
		return nil, err
	}
	return result, nil
}
