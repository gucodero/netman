package netman

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type body struct {
	Name  string  `json:"name"`
	Age   int     `json:"age"`
	Score float64 `json:"score"`
	Ok    bool    `json:"ok"`
	Inner struct {
		N int `json:"n"`
	} `json:"inner"`
	Items []struct {
		Sku string `json:"sku"`
		base
	} `json:"items"`
	At    time.Time `json:"at"`
	Odd   int       `json:"a/b~c"`
	Span  span      `json:"span"`
	Doc   nested    `json:"doc"`
	Named base      `json:"named"`
	base
}

// base is embedded: its fields, and those of the struct it embeds, are in
// JSON those of the struct that embeds it.
type base struct {
	Code int `json:"code"`
	*Deep
}

type Deep struct {
	Depth int `json:"depth"`
}

// span reads itself with fmt.Sscanf, whose errors for a short text are
// io.ErrUnexpectedEOF and io.EOF.
type span struct{ from, to int }

func (s *span) UnmarshalText(text []byte) error {
	_, err := fmt.Sscanf(string(text), "%d-%d", &s.from, &s.to)
	return err
}

// nested is a string that holds JSON: the error of reading it is a
// json.SyntaxError that is not about the body.
type nested struct{ v any }

func (n *nested) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	return json.Unmarshal([]byte(s), &n.v)
}

func TestDecodeJSON(t *testing.T) {
	for _, tt := range []struct {
		desc, ct, body string
		status         int
		detail         string
		pointer, want  string // of its one InvalidParam, when it has a pointer
	}{
		{"valid", "application/json", `{"name":"Ana","age":30}`, 0, "", "", ""},
		{"no content type", "", `{"name":"Ana"}`, 0, "", "", ""},
		{"+json", "application/merge-patch+json; charset=utf-8", `{}`, 0, "", "", ""},
		{"other type", "text/plain", `{}`, 415, "", "", ""},
		{"empty", "application/json", ``, 400, "the body is empty; it must be JSON", "", ""},
		{"two values", "application/json", `{}{}`, 400, "the body must hold one JSON value", "", ""},
		{"syntax", "application/json", `{"name":}`, 400, "the body is not valid JSON at byte 9", "", ""},
		{"truncated", "application/json", `{"name":"A`, 400, "the body ends before its JSON value does", "", ""},
		{"too large", "application/json", `{"name":"` + strings.Repeat("x", 100) + `"}`, 413, "the body is larger than 64 bytes", "", ""},
		{"too large after the value", "application/json", `{}` + strings.Repeat(" ", 100), 413, "the body is larger than 64 bytes", "", ""},

		{"unknown field", "application/json", `{"nmae":"Ana"}`, 400, "the body has a field that the request does not take", "#/nmae", "is not a field of the request"},
		// encoding/json names the field alone, not where it is.
		{"unknown field inside", "application/json", `{"inner":{"zzz":1}}`, 400, "the body has a field that the request does not take", "#/zzz", "is not a field of the request"},
		{"unknown field to escape", "application/json", `{"a\"b/c~d":1}`, 400, "the body has a field that the request does not take", `#/a"b~1c~0d`, "is not a field of the request"},
		// Its name is one key, whatever it holds.
		{"unknown field without a name", "application/json", `{"":1}`, 400, "the body has a field that the request does not take", "#/", "is not a field of the request"},
		{"unknown field with a dot", "application/json", `{"a.b":1}`, 400, "the body has a field that the request does not take", "#/a.b", "is not a field of the request"},

		{"wrong type", "application/json", `{"inner":{"n":"x"}}`, 400, "the body has a value of the wrong type", "#/inner/n", "must be an integer"},
		{"array at the root", "application/json", `[]`, 400, "the body has a value of the wrong type", "#", "must be an object"},
		{"string at the root", "application/json", `"x"`, 400, "the body has a value of the wrong type", "#", "must be an object"},
		{"not a string", "application/json", `{"name":1}`, 400, "the body has a value of the wrong type", "#/name", "must be a string"},
		{"not a number", "application/json", `{"score":"x"}`, 400, "the body has a value of the wrong type", "#/score", "must be a number"},
		{"not a boolean", "application/json", `{"ok":"x"}`, 400, "the body has a value of the wrong type", "#/ok", "must be true or false"},
		{"not an array", "application/json", `{"items":{}}`, 400, "the body has a value of the wrong type", "#/items", "must be an array"},
		{"not an object", "application/json", `{"inner":[]}`, 400, "the body has a value of the wrong type", "#/inner", "must be an object"},
		// encoding/json does not say which element of the array it is.
		{"wrong type in an array", "application/json", `{"items":[{"sku":"a"},{"sku":"b"},{"sku":3}]}`, 400, "the body has a value of the wrong type", "#/items/sku", "must be a string"},
		{"wrong type to escape", "application/json", `{"a/b~c":"x"}`, 400, "the body has a value of the wrong type", "#/a~1b~0c", "must be an integer"},
		// An embedded struct is not in the JSON, so not in the pointer.
		{"wrong type in an embedded struct", "application/json", `{"code":"x"}`, 400, "the body has a value of the wrong type", "#/code", "must be an integer"},
		{"wrong type two embedded structs down", "application/json", `{"depth":"x"}`, 400, "the body has a value of the wrong type", "#/depth", "must be an integer"},
		{"wrong type in a struct embedded in an array", "application/json", `{"items":[{"depth":"x"}]}`, 400, "the body has a value of the wrong type", "#/items/depth", "must be an integer"},
		{"wrong type in a field of the embedded type", "application/json", `{"named":{"code":"x"}}`, 400, "the body has a value of the wrong type", "#/named/code", "must be an integer"},

		{"UnmarshalJSON fails", "application/json", `{"at":"not-a-date"}`, 400, "the body has a value that cannot be read", "", ""},
		{"UnmarshalJSON takes another type", "application/json", `{"at":5}`, 400, "the body has a value that cannot be read", "", ""},
		// The limit of the body is reached in the read that brings the value.
		{"UnmarshalJSON fails before the limit", "application/json", `{"at":"x"}` + strings.Repeat(" ", 100), 400, "the body has a value that cannot be read", "", ""},
		// The JSON of these is valid and whole, whatever the error of the type.
		{"UnmarshalText fails with io.ErrUnexpectedEOF", "application/json", `{"span":"12"}`, 400, "the body has a value that cannot be read", "", ""},
		{"UnmarshalText fails with io.EOF", "application/json", `{"span":"12-"}`, 400, "the body has a value that cannot be read", "", ""},
		{"UnmarshalJSON fails with a json.SyntaxError", "application/json", `{"doc":"{bad}"}`, 400, "the body has a value that cannot be read", "", ""},
	} {
		t.Run(tt.desc, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
			if tt.ct != "" {
				r.Header.Set("Content-Type", tt.ct)
			}
			r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 64)
			var b body
			err := DecodeJSON(r, &b)
			if tt.status == 0 {
				if err != nil {
					t.Error(err)
				}
				return
			}
			var p *Problem
			if !errors.As(err, &p) || p.Status != tt.status || tt.detail != "" && p.Detail != tt.detail {
				t.Fatalf("%v, want %d %q", err, tt.status, tt.detail)
			}
			switch {
			case tt.pointer == "" && len(p.Errors) != 0:
				t.Errorf("%+v, want no errors", p.Errors)
			case tt.pointer != "" && (len(p.Errors) != 1 || p.Errors[0].In != "body" || p.Errors[0].Pointer != tt.pointer || p.Errors[0].Detail != tt.want):
				t.Errorf("%+v, want %s %s", p.Errors, tt.pointer, tt.want)
			}
		})
	}
}

// TestDecodeJSONCause checks that the error of a type that reads itself is
// the cause of the problem, for the log, and is not taken for an error of
// the body, whatever it is.
func TestDecodeJSONCause(t *testing.T) {
	var (
		parse  *time.ParseError
		syntax *json.SyntaxError
	)
	for _, tt := range []struct {
		body  string
		cause func(error) bool
	}{
		{`{"at":"not-a-date"}`, func(err error) bool { return errors.As(err, &parse) }},
		{`{"span":"12"}`, func(err error) bool { return errors.Is(err, io.ErrUnexpectedEOF) }},
		{`{"span":"12-"}`, func(err error) bool { return errors.Is(err, io.EOF) }},
		{`{"doc":"{bad}"}`, func(err error) bool { return errors.As(err, &syntax) }},
	} {
		t.Run(tt.body, func(t *testing.T) {
			err := DecodeJSON(httptest.NewRequest("POST", "/", strings.NewReader(tt.body)), new(body))
			var p *Problem
			if !errors.As(err, &p) || p.Detail != "the body has a value that cannot be read" || !tt.cause(err) {
				t.Errorf("%v, want a value that cannot be read, with the error of its type as the cause", err)
			}
		})
	}
}

// TestDecodeJSONEmbedded checks that a field named as the embedded struct
// beside it is the one that the pointer shows: encoding/json does not tell
// them apart.
func TestDecodeJSONEmbedded(t *testing.T) {
	var both struct {
		base
		Field base `json:"base"`
	}
	for _, in := range []string{`{"base":{"code":"x"}}`, `{"code":"x"}`} {
		t.Run(in, func(t *testing.T) {
			err := DecodeJSON(httptest.NewRequest("POST", "/", strings.NewReader(in)), &both)
			var p *Problem
			if !errors.As(err, &p) || len(p.Errors) != 1 || p.Errors[0].Pointer != "#/base/code" {
				t.Errorf("%v, want the pointer #/base/code", err)
			}
		})
	}
}

// TestDecodeJSONReadError checks that an error of reading the body is not
// one of its JSON.
func TestDecodeJSONReadError(t *testing.T) {
	broken := errors.New("connection reset")
	for _, tt := range []struct{ desc, sent string }{
		{"in the value", `{"name":`},
		{"after the value", `{"name":"A"}`},
	} {
		t.Run(tt.desc, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", io.MultiReader(strings.NewReader(tt.sent), errReader{broken}))
			var p *Problem
			if err := DecodeJSON(r, new(body)); !errors.As(err, &p) || p.Status != 400 || p.Detail != "the body could not be read" || !errors.Is(err, broken) {
				t.Errorf("%v", err)
			}
		})
	}
}

// errReader fails every Read with err.
type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

// TestWriteErrorStatus checks that a problem whose status is not that of an
// error is a 500 without details, with the problem in the log.
func TestWriteErrorStatus(t *testing.T) {
	for _, status := range []int{0, 99, 200, 302, 399, 600, 1000} {
		h := func(w http.ResponseWriter, r *http.Request) {
			WriteError(w, r, &Problem{Status: status, Detail: "private"})
		}
		w, log := logged(t, Config{}, h, httptest.NewRequest("GET", "/", nil))
		want := `{"type":"about:blank","title":"Internal Server Error","status":500}` + "\n"
		if w.Code != 500 || w.Header().Get("Content-Type") != "application/problem+json" || w.Body.String() != want {
			t.Errorf("status %d: %d %v %s", status, w.Code, w.Header(), w.Body)
		}
		if !strings.Contains(log, "level=ERROR") || !strings.Contains(log, "status=500") || !strings.Contains(log, "private") ||
			!strings.Contains(log, fmt.Sprintf("status %d", status)) || strings.Contains(log, "panic") {
			t.Errorf("status %d: log: %s", status, log)
		}
	}
	for _, status := range []int{400, 599} {
		w := httptest.NewRecorder()
		WriteError(w, httptest.NewRequest("GET", "/", nil), &Problem{Status: status})
		if w.Code != status {
			t.Errorf("status %d: %d", status, w.Code)
		}
	}
}

// TestRespond checks that a value that cannot be encoded is a 500 with the
// error in the log, and that a response that cannot be written is not
// answered again.
func TestRespond(t *testing.T) {
	respond := func(v any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { Respond(w, r, 201, v) }
	}
	w, log := logged(t, Config{}, respond(map[string]string{"a": "<b>"}), httptest.NewRequest("GET", "/", nil))
	if w.Code != 201 || w.Header().Get("Content-Type") != "application/json" || w.Body.String() != `{"a":"<b>"}`+"\n" {
		t.Errorf("response: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if !strings.Contains(log, "level=INFO") || strings.Contains(log, "err=") {
		t.Errorf("log: %s", log)
	}

	nan := map[string]float64{"x": math.NaN()}
	w, log = logged(t, Config{}, respond(nan), httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || w.Header().Get("Content-Type") != "application/problem+json" || !strings.Contains(w.Body.String(), `"status":500`) {
		t.Errorf("value that cannot be encoded: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if !strings.Contains(log, "level=ERROR") || !strings.Contains(log, "status=500") || !strings.Contains(log, "encoding the response") {
		t.Errorf("value that cannot be encoded: log: %s", log)
	}

	// WriteJSON returns that error before it writes anything.
	rec := httptest.NewRecorder()
	if err := WriteJSON(rec, 201, nan); err == nil || rec.Code != 200 || len(rec.Header()) != 0 || rec.Body.Len() != 0 {
		t.Errorf("WriteJSON: %v, %d %v %s", err, rec.Code, rec.Header(), rec.Body)
	}

	// The client is gone: the status is sent once, and the log has the
	// error without becoming an ERROR.
	var buf bytes.Buffer
	gone := &brokenWriter{header: http.Header{}}
	Handler(Config{Logger: slog.New(slog.NewTextHandler(&buf, nil))}, respond("x")).ServeHTTP(gone, httptest.NewRequest("GET", "/", nil))
	if len(gone.codes) != 1 || gone.codes[0] != 201 {
		t.Errorf("response that cannot be written: statuses %v", gone.codes)
	}
	if log := buf.String(); !strings.Contains(log, "level=INFO") || !strings.Contains(log, "status=201") || !strings.Contains(log, `err="netman: writing the response: broken pipe"`) {
		t.Errorf("response that cannot be written: log: %s", log)
	}
}

// brokenWriter is the response of a client that is gone: it takes the
// status and fails to write the body.
type brokenWriter struct {
	header http.Header
	codes  []int
}

func (w *brokenWriter) Header() http.Header       { return w.header }
func (w *brokenWriter) WriteHeader(code int)      { w.codes = append(w.codes, code) }
func (w *brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }
