package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"

	"github.com/gucodero/netman/internal/dispatch"
)

var (
	httpToken = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
	parameter = regexp.MustCompile(`^\{([\pL_][\pL\pN_]*)(\.\.\.)?\}$`)
)

func validateRoute(r Route, mount string, reserved map[string]bool) error {
	if !httpToken.MatchString(r.Method) || !strings.HasPrefix(r.Pattern, "/") ||
		strings.ContainsAny(r.Pattern, "?# \t\r\n") || r.Pattern == mount ||
		r.Status < 200 || r.Status >= 300 {
		return errors.New("invalid method, pattern or success status")
	}
	if err := checkPattern(r.Method + " " + r.Pattern); err != nil {
		return err
	}
	if r.Bindings.Body != "" && r.Bindings.Body != "json" {
		return errors.New("unsupported body binding")
	}
	matches := make(map[string]bool)
	for _, segment := range strings.Split(r.Pattern, "/") {
		if p := parameter.FindStringSubmatch(segment); p != nil {
			matches[p[1]] = true
		}
	}
	for _, name := range r.Bindings.Path {
		if !matches[name] {
			return fmt.Errorf("unknown path parameter %q", name)
		}
		delete(matches, name)
	}
	if len(matches) != 0 {
		return errors.New("path parameter is missing a binding")
	}
	for _, entries := range []struct {
		group string
		keys  map[string]string
	}{
		{"query", r.Bindings.Query}, {"headers", r.Bindings.Headers},
	} {
		seen := make(map[string]bool)
		for property, name := range entries.keys {
			if entries.group == "headers" {
				name = textproto.CanonicalMIMEHeaderKey(name)
				if reserved[name] || !functionalHeader(name) {
					return fmt.Errorf("invalid functional header %q", name)
				}
			}
			if property == "" || name == "" || seen[name] {
				return fmt.Errorf("invalid or duplicate %s binding %q", entries.group, name)
			}
			seen[name] = true
		}
	}
	for _, selector := range r.TenantSelectors {
		if len(selector.Keys) == 0 {
			return errors.New("empty tenant selector")
		}
		switch selector.Group {
		case "path", "query":
			bindings := r.Bindings.Path
			if selector.Group == "query" {
				bindings = r.Bindings.Query
			}
			if len(selector.Keys) != 1 || bindings[selector.Keys[0]] == "" {
				return errors.New("tenant selector has no binding")
			}
		case "body":
			if r.Bindings.Body == "" {
				return errors.New("body tenant selector has no binding")
			}
		default:
			return errors.New("unsupported tenant selector group")
		}
	}
	return nil
}

func checkPattern(pattern string) (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			err = fmt.Errorf("invalid route pattern: %v", reason)
		}
	}()
	http.NewServeMux().Handle(pattern, http.NotFoundHandler())
	return nil
}

func functionalHeader(name string) bool {
	name = textproto.CanonicalMIMEHeaderKey(name)
	switch name {
	case "Authorization", "Proxy-Authorization", "Cookie", "Cookie2", "Host",
		"Connection", "Content-Length", "Content-Type", "Transfer-Encoding",
		"Trailer", "Upgrade", "Te", "Expect", "Forwarded", "X-Request-Id":
		return false
	}
	return httpToken.MatchString(name) && !strings.HasPrefix(name, "X-Forwarded-")
}

// tenantMatches runs before dispatch. Every
// declared selector must be present and match the verified tenant.
func tenantMatches(args map[string]any, tenant string, selectors []TenantSelector) bool {
	for _, selector := range selectors {
		value := args[selector.Group]
		for _, key := range selector.Keys {
			group, ok := value.(map[string]any)
			if !ok {
				return false
			}
			if selector.Group == "body" {
				for name := range group {
					if name != key && strings.EqualFold(name, key) {
						return false
					}
				}
			}
			value = group[key]
		}
		if tenant == "" || value != tenant {
			return false
		}
	}
	return true
}

func (r Route) request(ctx context.Context, args map[string]any, raw json.RawMessage, id identity) (*http.Request, error) {
	for key := range args {
		switch key {
		case "path", "query", "headers":
		case "body":
			if r.Bindings.Body == "json" {
				continue
			}
			fallthrough
		default:
			return nil, errors.New("undeclared argument group")
		}
	}
	pathValues := make(map[string]string)
	query := make(url.Values)
	header := make(http.Header)
	for _, group := range []struct {
		name string
		keys map[string]string
	}{
		{"path", r.Bindings.Path}, {"query", r.Bindings.Query}, {"headers", r.Bindings.Headers},
	} {
		if _, present := args[group.name]; !present {
			continue
		}
		values, ok := args[group.name].(map[string]any)
		if !ok || len(group.keys) == 0 {
			return nil, errors.New("invalid argument group")
		}
		for key, value := range values {
			name, ok := group.keys[key]
			if !ok {
				return nil, errors.New("undeclared argument")
			}
			items, repeated := value.([]any)
			if !repeated {
				items = []any{value}
			}
			for _, item := range items {
				var value string
				switch item := item.(type) {
				case string:
					value = item
				case bool:
					value = fmt.Sprint(item)
				case json.Number:
					value = item.String()
					// HTTP integer decoders expect decimal digits even when
					// JSON expresses the same integer with an exponent.
					if strings.ContainsAny(value, ".eE") {
						if n, ok := new(big.Rat).SetString(value); ok && n.IsInt() {
							value = n.Num().String()
						}
					}
				default:
					return nil, errors.New("invalid parameter value")
				}
				switch group.name {
				case "path":
					if repeated {
						return nil, errors.New("invalid path value")
					}
					pathValues[name] = value
				case "query":
					query.Add(name, value)
				case "headers":
					for _, char := range value {
						if (char < ' ' && char != '\t') || char == 127 {
							return nil, errors.New("invalid header value")
						}
					}
					header.Add(name, value)
				}
			}
		}
	}

	segments := strings.Split(r.Pattern, "/")
	for i, segment := range segments {
		p := parameter.FindStringSubmatch(segment)
		if p == nil {
			if segment == "{$}" {
				segments[i] = ""
			}
			continue
		}
		value, ok := pathValues[p[1]]
		if !ok || (value == "" && p[2] == "") {
			return nil, errors.New("missing or empty path value")
		}
		segments[i] = url.PathEscape(value)
		if p[2] != "" {
			segments[i] = strings.ReplaceAll(segments[i], "%2F", "/")
		}
	}
	target := strings.Join(segments, "/")
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	var body []byte
	if _, present := args["body"]; present {
		var groups map[string]json.RawMessage
		if err := json.Unmarshal(raw, &groups); err != nil {
			return nil, err
		}
		body = groups["body"]
		header.Set("Content-Type", "application/json")
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if req.URL.Host != "" {
		return nil, errors.New("invalid route target")
	}
	if id.authorization != "" {
		header.Set("Authorization", id.authorization)
	}
	if id.requestID != "" {
		header.Set("X-Request-ID", id.requestID)
	}
	req.Header = header
	req.RequestURI = req.URL.RequestURI()
	return dispatch.ForRoute(req, r.Method+" "+r.Pattern), nil
}
