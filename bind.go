package netman

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/gucodero/tagman"
)

// DecodeJSON reads the body of r into v, strictly: it must be JSON by its
// Content-Type, hold one value, and name no field that v lacks. A request
// without a Content-Type is read as JSON. Its failures are Problems: 415
// for another media type, 413 past the body limit of the server, and 400
// for malformed JSON, a value of the wrong type or one that its type cannot
// read. Generated code calls it.
//
// A value of the wrong type and a field that v lacks are an InvalidParam
// with the Pointer that encoding/json allows: "#" for the root, the names
// of the fields down to the value without the index of an array or the key
// of a map ("#/items/sku", not "#/items/2/sku"), and only its own name for
// a field that v lacks, wherever it is.
func DecodeJSON(r *http.Request, v any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		mt, _, err := mime.ParseMediaType(ct)
		if err != nil || mt != "application/json" && !strings.HasSuffix(mt, "+json") {
			return NewProblem(http.StatusUnsupportedMediaType, "the body must be JSON, with Content-Type application/json")
		}
	}
	// The value is read from the body before v reads it, so that the error
	// of a type that reads itself, whatever it is, is not taken for one of
	// the body.
	body := &bodyReader{r: r.Body}
	dec := json.NewDecoder(body)
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return bodyProblem(err)
	}
	val := json.NewDecoder(bytes.NewReader(raw))
	val.DisallowUnknownFields()
	if err := val.Decode(v); err != nil {
		return valueProblem(err, reflect.TypeOf(v))
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			return bodyProblem(err)
		case body.err != nil && errors.Is(err, body.err):
			return BadRequest("the body could not be read").WithCause(err)
		}
		return BadRequest("the body must hold one JSON value")
	}
	return nil
}

// bodyReader remembers the error of reading the body, which tells a body
// that could not be read from one that holds more than a value.
type bodyReader struct {
	r   io.Reader
	err error
}

func (b *bodyReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil && err != io.EOF {
		b.err = err
	}
	return n, err
}

// bodyProblem explains to the client err, the error of reading the JSON
// value of the body with encoding/json.
func bodyProblem(err error) *Problem {
	var (
		tooLarge *http.MaxBytesError
		syntax   *json.SyntaxError
	)
	switch {
	case errors.As(err, &tooLarge):
		return NewProblem(http.StatusRequestEntityTooLarge, "the body is larger than %d bytes", tooLarge.Limit)
	case errors.Is(err, io.EOF):
		return BadRequest("the body is empty; it must be JSON")
	case errors.Is(err, io.ErrUnexpectedEOF):
		return BadRequest("the body ends before its JSON value does")
	case errors.As(err, &syntax):
		return BadRequest("the body is not valid JSON at byte %d", syntax.Offset)
	}
	// What is left is the error of reading the body.
	return BadRequest("the body could not be read").WithCause(err)
}

// valueProblem explains to the client err, the error of decoding the JSON
// value of the body, which is valid, into a value of type into.
func valueProblem(err error, into reflect.Type) *Problem {
	var typ *json.UnmarshalTypeError
	switch {
	case errors.As(err, &typ):
		p := BadRequest("the body has a value of the wrong type")
		p.Errors = []InvalidParam{{In: "body", Pointer: bodyPointer(typ.Field, into), Detail: "must be " + jsonKind(typ.Type.Kind().String())}}
		return p
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		// encoding/json has no type for this error: it quotes the name,
		// which is one key of an object, whatever it holds.
		field := strings.TrimPrefix(err.Error(), "json: unknown field ")
		if name, uErr := strconv.Unquote(field); uErr == nil {
			field = name
		}
		p := BadRequest("the body has a field that the request does not take")
		p.Errors = []InvalidParam{{In: "body", Pointer: "#" + tagman.Path{tagman.Field(field)}.Pointer(), Detail: "is not a field of the request"}}
		return p
	}
	// What is left is the error of a type that reads itself, with
	// UnmarshalJSON or UnmarshalText.
	return BadRequest("the body has a value that cannot be read").WithCause(err)
}

// bodyPointer is the JSON Pointer in the body of the field that
// encoding/json names in a value of type t: the names down to it, joined
// with dots, or "" for the root. Among them are the Go names of the
// embedded structs on the way, which are not in the JSON and are left out.
func bodyPointer(field string, t reflect.Type) string {
	var path tagman.Path
	if field != "" {
		names := strings.Split(field, ".")
		for i, name := range names {
			var embedded bool
			t, embedded = jsonField(t, name)
			if embedded && i < len(names)-1 {
				continue
			}
			path = append(path, tagman.Field(name))
		}
	}
	return "#" + path.Pointer()
}

// jsonField returns the type of what encoding/json calls name in a value of
// type t, or in its elements, and whether it is a struct embedded in t
// without a name in JSON, whose fields are in JSON those of t. A field with
// that name in JSON comes first: encoding/json does not tell them apart.
// The type is nil when t is, or has nothing with that name.
func jsonField(t reflect.Type, name string) (reflect.Type, bool) {
	for t != nil && (t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map) {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil, false
	}
	var embedded reflect.Type
	for i := range t.NumField() {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case tag == "" && f.Name == name && f.Anonymous && structOrPointer(f.Type):
			embedded = f.Type
		case tag == name, tag == "" && f.Name == name:
			return f.Type, false
		}
	}
	return embedded, embedded != nil
}

// structOrPointer tells whether t is a struct or a pointer to one.
func structOrPointer(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Struct
}

// jsonKind names a reflect.Kind as JSON would.
func jsonKind(kind string) string {
	switch {
	case strings.HasPrefix(kind, "int"), strings.HasPrefix(kind, "uint"):
		return "an integer"
	case strings.HasPrefix(kind, "float"):
		return "a number"
	case kind == "bool":
		return "true or false"
	case kind == "string":
		return "a string"
	case kind == "slice", kind == "array":
		return "an array"
	}
	return "an object"
}

// WriteJSON writes v as the JSON body of a response with status. It returns
// the error of encoding v, before it writes anything, or that of writing
// the response, after it sent the status: Respond handles both.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	body, err := encodeJSON(v)
	if err != nil {
		return err
	}
	return writeJSON(w, status, body)
}

// Respond writes v as the JSON body of a response with status, as WriteJSON
// does, and handles its errors. When v cannot be encoded, the response is
// the 500 of WriteError, with the error in the log of the request. When
// the response cannot be written, as when the client is gone, the log
// records the error, without changing the level of the line. Generated
// code calls it.
func Respond(w http.ResponseWriter, r *http.Request, status int, v any) {
	body, err := encodeJSON(v)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := writeJSON(w, status, body); err != nil {
		noted(r, fmt.Errorf("netman: writing the response: %w", err))
	}
}

// encodeJSON returns v as the JSON body of a response.
func encodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("netman: encoding the response: %w", err)
	}
	return buf.Bytes(), nil
}

// writeJSON writes body, which is JSON, as a response with status.
func writeJSON(w http.ResponseWriter, status int, body []byte) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, err := w.Write(body)
	return err
}

// WriteError writes err as a problem: a *Problem with its status, and any
// other error as a 500 without details, as is a *Problem whose status is
// not from 400 to 599. The log of the request records, in its attribute
// err, the error of a 5xx, as an ERROR, and up to 1 KiB of that of any
// other problem with a Cause, without changing the level of the line.
// Generated code calls it, and so does a Middleware that answers with a
// problem of its own.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var p *Problem
	switch {
	case !errors.As(err, &p):
		p = &Problem{Status: http.StatusInternalServerError, Cause: err}
	case p.Status < 400 || p.Status > 599:
		err = fmt.Errorf("netman: a problem with status %d, which is not from 400 to 599: %w", p.Status, err)
		p = &Problem{Status: http.StatusInternalServerError, Cause: err}
	}
	switch {
	case p.Status >= 500:
		failed(r, err)
	case p.Cause != nil:
		noted(r, err)
	}
	status := p.Status
	body, mErr := json.Marshal(p)
	if mErr != nil {
		status, body = http.StatusInternalServerError, []byte(`{"type":"about:blank","title":"Internal Server Error","status":500}`)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}
