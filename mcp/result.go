package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gucodero/netman"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Failure is the public payload of an MCP tool error.
type Failure struct {
	Code      string    `json:"code"`
	Message   string    `json:"message"`
	Recovery  *Recovery `json:"recovery,omitempty"`
	RequestID string    `json:"requestId,omitempty"`
}

// Recovery contains public details the client can use on its next attempt.
// RetryAfter is an HTTP-date string or a number of seconds.
type Recovery struct {
	Suggestion string                `json:"suggestion,omitempty"`
	Fields     []netman.InvalidParam `json:"fields,omitempty"`
	RetryAfter any                   `json:"retryAfter,omitempty"`
}

// ProblemMapper can customize or redact the public translation of a Problem.
// The Problem's server-side cause is never included in the default result.
type ProblemMapper func(context.Context, Operation, netman.Problem, Failure) Failure

func failureResult(f Failure) *sdk.CallToolResult {
	payload, err := json.Marshal(f)
	if err != nil {
		return toolError("internal_error", "The operation failed.")
	}
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: string(payload)}}}
}

func toolError(code, message string) *sdk.CallToolResult {
	return failureResult(Failure{Code: code, Message: message})
}

func outputTooLarge() *sdk.CallToolResult {
	return toolError("output_too_large", "The operation exceeded the output limit.")
}

func contractError() *sdk.CallToolResult {
	return toolError("invalid_output", "The operation returned an unexpected response.")
}

func busy() *sdk.CallToolResult {
	return failureResult(Failure{Code: "busy", Message: "The server is busy.",
		Recovery: &Recovery{RetryAfter: 1}})
}

func (s *server) problem(ctx context.Context, op Operation, p netman.Problem, retry string) *sdk.CallToolResult {
	return failureResult(s.problemFailure(ctx, op, p, retry))
}

func (s *server) problemFailure(ctx context.Context, op Operation, p netman.Problem, retry string) Failure {
	code := p.Type
	if code == "" || code == "about:blank" {
		code = fmt.Sprintf("http_%d", p.Status)
	}
	message := p.Detail
	if message == "" {
		message = p.Title
		if message == "" {
			message = http.StatusText(p.Status)
		}
	}
	f := Failure{Code: code, Message: message}
	var after any
	if n, err := strconv.ParseUint(retry, 10, 64); err == nil {
		after = n
	} else if _, err := http.ParseTime(retry); err == nil {
		after = retry
	}
	if after != nil || len(p.Errors) != 0 {
		f.Recovery = &Recovery{Fields: p.Errors, RetryAfter: after}
	}
	if s.cfg.MapProblem != nil {
		f = s.cfg.MapProblem(ctx, op, p, f)
	}
	return f
}

func internalError(ctx context.Context) *sdk.CallToolResult {
	return failureResult(Failure{Code: "internal_error", Message: "The operation failed.",
		RequestID: requestIdentity(ctx).requestID})
}

func parseValue(raw []byte) (any, error) {
	if !json.Valid(raw) {
		return nil, errors.New("invalid JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return readValue(dec)
}

// readValue rejects duplicate object members before binding. Otherwise a
// typed HTTP decoder could merge duplicate objects after schema validation.
func readValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token := token.(type) {
	case json.Delim:
		var value any
		switch token {
		case '{':
			items := make(map[string]any)
			for dec.More() {
				key, err := dec.Token()
				if err != nil {
					return nil, err
				}
				name := key.(string) // json.Valid checked the object syntax.
				if _, exists := items[name]; exists {
					return nil, duplicateProperty(name)
				}
				item, err := readValue(dec)
				if err != nil {
					return nil, err
				}
				items[name] = item
			}
			value = items
		case '[':
			items := []any{}
			for dec.More() {
				item, err := readValue(dec)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
			}
			value = items
		default:
			return nil, io.ErrUnexpectedEOF
		}
		_, err := dec.Token()
		return value, err
	case json.Number:
		// Bound the size of the numerator or denominator that exact
		// schema validation can allocate, relative to the input size.
		if i := strings.IndexAny(token.String(), "eE"); i >= 0 {
			exponent, err := strconv.Atoi(string(token[i+1:]))
			if err != nil || exponent < -len(token)-324 || exponent > len(token)+324 {
				return nil, errors.New("number exponent out of range")
			}
		}
		return token, nil
	default:
		return token, nil
	}
}

func compileSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	value, err := parseValue(raw)
	if err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok || object["type"] != "object" {
		return nil, errors.New("schema must describe an object")
	}
	const location = "https://netman.invalid/schema"
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	if err := compiler.AddResource(location, value); err != nil {
		return nil, err
	}
	return compiler.Compile(location)
}

func success(value any, schema *jsonschema.Schema, limit int) *sdk.CallToolResult {
	result, err := encodeToolResult(value, schema, limit)
	switch err {
	case errStructLimit:
		return outputTooLarge()
	case nil:
		return result
	default:
		return contractError()
	}
}

func encodeToolResult(value any, schema *jsonschema.Schema, limit int) (*sdk.CallToolResult, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, errStructOutput
	}
	if len(payload) > limit {
		return nil, errStructLimit
	}
	v, err := parseValue(payload)
	if err != nil || schema.Validate(v) != nil {
		return nil, errStructOutput
	}
	return &sdk.CallToolResult{
		StructuredContent: json.RawMessage(payload),
		Content:           []sdk.Content{&sdk.TextContent{Text: string(payload)}},
	}, nil
}

func openAPIClientError(w *capture, limit int) *sdk.CallToolResult {
	if w.overflow {
		return outputTooLarge()
	}
	code := fmt.Sprintf("http_%d", w.status)
	if mediaType(w) == "application/problem+json" {
		value, err := parseValue(w.body.Bytes())
		if p, ok := value.(map[string]any); err == nil && ok && validOpenAPIProblem(p, w.status) {
			message := openAPIProblemMessage(p["detail"])
			if message == "" {
				message = openAPIProblemMessage(p["title"])
			}
			if message != "" {
				result := toolError(code, message)
				if raw, err := json.Marshal(result); err == nil && len(raw) <= limit {
					return result
				}
			}
		}
	}
	return toolError(code, http.StatusText(w.status))
}

func openAPIProblemMessage(value any) string {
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

func validOpenAPIProblem(p map[string]any, status int) bool {
	if value, present := p["status"]; present && value != json.Number(strconv.Itoa(status)) {
		return false
	}
	for _, field := range []string{"type", "instance", "detail", "title"} {
		if value, present := p[field]; present {
			if _, ok := value.(string); !ok {
				return false
			}
		}
	}
	return true
}

func (s *server) routeResult(ctx context.Context, op Operation, r Route, w *capture, schema *jsonschema.Schema) *sdk.CallToolResult {
	if w.overflow {
		return outputTooLarge()
	}
	if w.status >= 400 && w.status <= 599 {
		var p netman.Problem
		if mediaType(w) == "application/problem+json" && json.Unmarshal(w.body.Bytes(), &p) == nil &&
			p.Status == w.status && (p.Status < 500 || (p.Type != "" && p.Type != "about:blank")) {
			return s.problem(ctx, op, p, w.sent.Get("Retry-After"))
		}
		return internalError(ctx)
	}
	if w.status != r.Status {
		return contractError()
	}
	if r.Status == http.StatusNoContent {
		return s.acknowledge(w, schema)
	}
	if mediaType(w) != "application/json" || !json.Valid(w.body.Bytes()) {
		return contractError()
	}
	return success(struct {
		Data json.RawMessage `json:"data"`
	}{w.body.Bytes()}, schema, s.cfg.Limits.MaxOutputBytes)
}

func (s *server) acknowledge(w *capture, schema *jsonschema.Schema) *sdk.CallToolResult {
	if w.overflow {
		return outputTooLarge()
	}
	if w.body.Len() != 0 {
		return contractError()
	}
	return success(map[string]int{"status": w.status}, schema, s.cfg.Limits.MaxOutputBytes)
}

func mediaType(w *capture) string {
	typ, _, _ := mime.ParseMediaType(w.sent.Get("Content-Type"))
	return typ
}

type capture struct {
	header      http.Header
	sent        http.Header
	body        bytes.Buffer
	status      int
	limit       int
	overflow    bool
	wroteHeader bool
}

func (w *capture) Header() http.Header { return w.header }

func (w *capture) WriteHeader(status int) {
	if w.wroteHeader || status < 200 && status != http.StatusSwitchingProtocols {
		return
	}
	w.status = status
	w.wroteHeader = true
	w.sent = w.header.Clone()
}

func (w *capture) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		if w.header.Get("Content-Type") == "" && len(p) != 0 {
			w.header.Set("Content-Type", http.DetectContentType(p))
		}
		w.WriteHeader(http.StatusOK)
	}
	if w.overflow || len(p) > w.limit-w.body.Len() {
		w.overflow = true
		w.body.Reset()
		// Writes succeed from the route's perspective. The capture discards
		// subsequent bytes and the caller receives only output_too_large.
		return len(p), nil
	}
	return w.body.Write(p)
}
