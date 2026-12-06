package netman

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// Problem is an error that the client sees, written as an RFC 9457 problem
// in application/problem+json:
//
//	{"type":"about:blank","title":"Not Found","status":404,"detail":"user 7 does not exist"}
type Problem struct {
	// Status is the HTTP status code, from 400 to 599: WriteError answers
	// a Problem with any other, such as one without Status, as a 500.
	Status int
	// Type is a URI that identifies the kind of problem; "" is
	// "about:blank", a problem that its status explains.
	Type string
	// Title is a short summary of the kind of problem; "" is the text of
	// Status, such as "Not Found".
	Title string
	// Detail explains this occurrence of the problem, for the client.
	Detail string
	// Errors are the parts of the request that are not valid, for a 400 or
	// a 422.
	Errors []InvalidParam
	// Cause is the error behind the problem, which is logged but not sent.
	Cause error
}

// InvalidParam is a part of the request that is not valid: a field of the
// JSON body, at Pointer, or a parameter In the path, query, headers or
// cookies, called Name.
//
// Pointer is exact for a value that fails its validation. For one that
// DecodeJSON cannot read it is what encoding/json tells, which has no index
// of an array or key of a map ("#/items/sku"), and for a field that the
// request does not take, only the name of the field ("#/sku").
type InvalidParam struct {
	In      string   `json:"in"`                // "body", "path", "query", "header" or "cookie"
	Name    string   `json:"name,omitempty"`    // a parameter
	Pointer string   `json:"pointer,omitempty"` // in the body: "#/items/2/sku", or "#" for all of it
	Rule    string   `json:"rule,omitempty"`    // the tagman rule that failed
	Params  []string `json:"params,omitempty"`
	Detail  string   `json:"detail"`
}

func (p *Problem) Error() string {
	msg := fmt.Sprintf("%d %s", p.Status, p.title())
	if p.Detail != "" {
		msg += ": " + p.Detail
	}
	if p.Cause != nil {
		msg += ": " + p.Cause.Error()
	}
	return msg
}

// Unwrap returns Cause, for errors.Is and errors.As.
func (p *Problem) Unwrap() error { return p.Cause }

// WithCause returns a copy of p with cause, which the log shows.
func (p *Problem) WithCause(cause error) *Problem {
	c := *p
	c.Cause = cause
	return &c
}

func (p *Problem) title() string {
	if p.Title != "" {
		return p.Title
	}
	return http.StatusText(p.Status)
}

// MarshalJSON writes p as the body of its response. Its receiver is a
// value so that a Problem that is not a pointer, as in a slice or a map, is
// written in the same way, without its Cause.
func (p Problem) MarshalJSON() ([]byte, error) {
	typ := p.Type
	if typ == "" {
		typ = "about:blank"
	}
	// The members are named as the fields of Problem, in lower case, which
	// is how encoding/json reads this body back into a Problem: the client
	// that netman generates for tests does. problemSchema, in
	// internal/openapi, describes them in openapi.json.
	return json.Marshal(struct {
		Type   string         `json:"type"`
		Title  string         `json:"title"`
		Status int            `json:"status"`
		Detail string         `json:"detail,omitempty"`
		Errors []InvalidParam `json:"errors,omitempty"`
	}{typ, p.title(), p.Status, p.Detail, p.Errors})
}

// NewProblem returns a Problem with status and a detail that format and
// args write, as fmt.Sprintf does.
func NewProblem(status int, format string, args ...any) *Problem {
	return &Problem{Status: status, Detail: fmt.Sprintf(format, args...)}
}

// BadRequest is a 400: the request is malformed.
func BadRequest(format string, args ...any) *Problem {
	return NewProblem(http.StatusBadRequest, format, args...)
}

// Unauthorized is a 401: the request has no valid credentials.
func Unauthorized(format string, args ...any) *Problem {
	return NewProblem(http.StatusUnauthorized, format, args...)
}

// Forbidden is a 403: the credentials do not allow the request.
func Forbidden(format string, args ...any) *Problem {
	return NewProblem(http.StatusForbidden, format, args...)
}

// NotFound is a 404: what the request names does not exist.
func NotFound(format string, args ...any) *Problem {
	return NewProblem(http.StatusNotFound, format, args...)
}

// Conflict is a 409: the request conflicts with the current state, such as
// a duplicate.
func Conflict(format string, args ...any) *Problem {
	return NewProblem(http.StatusConflict, format, args...)
}

// Unprocessable is a 422: the request is well formed but its content is
// not valid, beyond what the validate tags check.
func Unprocessable(format string, args ...any) *Problem {
	return NewProblem(http.StatusUnprocessableEntity, format, args...)
}

// TooManyRequests is a 429: the client sent too many requests.
func TooManyRequests(format string, args ...any) *Problem {
	return NewProblem(http.StatusTooManyRequests, format, args...)
}
