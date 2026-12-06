package netman

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gucodero/tagman"
)

func TestProblemJSON(t *testing.T) {
	for _, tt := range []struct {
		p    *Problem
		want string
	}{
		{NotFound("user %d does not exist", 7), `{"type":"about:blank","title":"Not Found","status":404,"detail":"user 7 does not exist"}`},
		{&Problem{Status: 409, Type: "https://example.com/dup", Title: "Duplicate"}, `{"type":"https://example.com/dup","title":"Duplicate","status":409}`},
		{BadParam("query", "limit", "must be an integer"), `{"type":"about:blank","title":"Bad Request","status":400,"detail":"the request has a malformed query parameter","errors":[{"in":"query","name":"limit","detail":"must be an integer"}]}`},
	} {
		got, err := json.Marshal(tt.p)
		if err != nil || string(got) != tt.want {
			t.Errorf("JSON = %s, %v\nwant %s", got, err, tt.want)
		}
	}
	cause := errors.New("db down")
	p := Conflict("taken").WithCause(cause)
	if !errors.Is(p, cause) || p.Error() != "409 Conflict: taken: db down" {
		t.Errorf("WithCause: %v", p)
	}
}

func TestInvalid(t *testing.T) {
	params := []Param{{Field: "ID", In: "path", Name: "id"}, {Field: "Body", In: "body"}, {Field: "Limit", In: "query", Name: "limit"}}
	var errs tagman.Errors
	errs.Add(tagman.Path{tagman.Field("ID")}, "min", []string{"1"}, errors.New("must be at least 1"))
	errs.Add(tagman.Path{tagman.Field("Body"), tagman.Field("items"), tagman.Index(2), tagman.Field("sku")}, "required", nil, errors.New("is required"))
	errs.Nested(nil, errors.New("end must be after start"))
	err := Invalid(errs, params)
	var p *Problem
	if !errors.As(err, &p) || p.Status != 422 {
		t.Fatalf("Invalid = %v", err)
	}
	got, _ := json.Marshal(p.Errors)
	want := `[{"in":"path","name":"id","rule":"min","params":["1"],"detail":"must be at least 1"},` +
		`{"in":"body","pointer":"#/items/2/sku","rule":"required","detail":"is required"},` +
		`{"in":"body","pointer":"#","detail":"end must be after start"}]`
	if string(got) != want {
		t.Errorf("errors:\n%s\nwant\n%s", got, want)
	}
	other := errors.New("other")
	if Invalid(other, params) != other {
		t.Error("Invalid changed an error that is not from tagman")
	}
}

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
		r := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
		if tt.ct != "" {
			r.Header.Set("Content-Type", tt.ct)
		}
		r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 64)
		var b body
		err := DecodeJSON(r, &b)
		var p *Problem
		switch {
		case tt.status == 0 && err != nil:
			t.Errorf("%s: %v", tt.desc, err)
		case tt.status != 0 && (!errors.As(err, &p) || p.Status != tt.status || tt.detail != "" && p.Detail != tt.detail):
			t.Errorf("%s: %v, want %d %q", tt.desc, err, tt.status, tt.detail)
		case tt.pointer != "" && (len(p.Errors) != 1 || p.Errors[0].In != "body" || p.Errors[0].Pointer != tt.pointer || p.Errors[0].Detail != tt.want):
			t.Errorf("%s: %+v, want %s %s", tt.desc, p.Errors, tt.pointer, tt.want)
		case tt.pointer == "" && p != nil && len(p.Errors) != 0:
			t.Errorf("%s: %+v, want no errors", tt.desc, p.Errors)
		}
	}

	// The error of a type that reads itself is the cause, for the log.
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"at":"not-a-date"}`))
	var parse *time.ParseError
	if err := DecodeJSON(r, new(body)); !errors.As(err, &parse) {
		t.Errorf("UnmarshalJSON fails: the cause of %v is not the error of time.Time", err)
	}

	// Whatever that error is, it is not one of the body.
	var syntax *json.SyntaxError
	for _, tt := range []struct {
		body  string
		cause func(error) bool
	}{
		{`{"span":"12"}`, func(err error) bool { return errors.Is(err, io.ErrUnexpectedEOF) }},
		{`{"span":"12-"}`, func(err error) bool { return errors.Is(err, io.EOF) }},
		{`{"doc":"{bad}"}`, func(err error) bool { return errors.As(err, &syntax) }},
	} {
		err := DecodeJSON(httptest.NewRequest("POST", "/", strings.NewReader(tt.body)), new(body))
		var p *Problem
		if !errors.As(err, &p) || p.Detail != "the body has a value that cannot be read" || !tt.cause(err) {
			t.Errorf("%s: %v, want a value that cannot be read, with the error of its type as the cause", tt.body, err)
		}
	}

	// A field named as the embedded struct beside it is the one that the
	// pointer shows: encoding/json does not tell them apart.
	var both struct {
		base
		Field base `json:"base"`
	}
	for _, in := range []string{`{"base":{"code":"x"}}`, `{"code":"x"}`} {
		err := DecodeJSON(httptest.NewRequest("POST", "/", strings.NewReader(in)), &both)
		var p *Problem
		if !errors.As(err, &p) || len(p.Errors) != 1 || p.Errors[0].Pointer != "#/base/code" {
			t.Errorf("%s: %v, want the pointer #/base/code", in, err)
		}
	}

	// An error of reading the body is not one of its JSON.
	broken := errors.New("connection reset")
	r = httptest.NewRequest("POST", "/", io.MultiReader(strings.NewReader(`{"name":`), errReader{broken}))
	var p *Problem
	if err := DecodeJSON(r, new(body)); !errors.As(err, &p) || p.Status != 400 || p.Detail != "the body could not be read" || !errors.Is(err, broken) {
		t.Errorf("read error: %v", err)
	}
	r = httptest.NewRequest("POST", "/", io.MultiReader(strings.NewReader(`{"name":"A"}`), errReader{broken}))
	if err := DecodeJSON(r, new(body)); !errors.As(err, &p) || p.Status != 400 || p.Detail != "the body could not be read" || !errors.Is(err, broken) {
		t.Errorf("read error after the value: %v", err)
	}
}

// errReader fails every Read with err.
type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

// logged serves one request through Handler and returns the response and
// the log.
func logged(t *testing.T, cfg Config, h http.HandlerFunc, req *http.Request) (*httptest.ResponseRecorder, string) {
	t.Helper()
	var log bytes.Buffer
	cfg.Logger = slog.New(slog.NewTextHandler(&log, nil))
	w := httptest.NewRecorder()
	Handler(cfg, h).ServeHTTP(w, req)
	return w, log.String()
}

func TestHandler(t *testing.T) {
	ok := func(w http.ResponseWriter, r *http.Request) {
		_ = WriteJSON(w, 201, map[string]string{"id": RequestID(r.Context())})
	}
	req := httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("X-Request-ID", "abc-123")
	w, log := logged(t, Config{}, ok, req)
	if w.Code != 201 || w.Header().Get("X-Request-ID") != "abc-123" || !strings.Contains(w.Body.String(), `"id":"abc-123"`) {
		t.Errorf("response: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if !strings.Contains(log, "level=INFO msg=request method=GET path=/x status=201") || !strings.Contains(log, "id=abc-123") {
		t.Errorf("log: %s", log)
	}

	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("X-Request-ID", "bad id\n")
	if w, _ := logged(t, Config{}, ok, req); len(w.Header().Get("X-Request-ID")) != 32 {
		t.Errorf("unsafe request ID kept: %q", w.Header().Get("X-Request-ID"))
	}

	boom := func(http.ResponseWriter, *http.Request) { panic("boom") }
	w, log = logged(t, Config{}, boom, httptest.NewRequest("GET", "/p", nil))
	if w.Code != 500 || w.Header().Get("Content-Type") != "application/problem+json" || strings.Contains(w.Body.String(), "boom") {
		t.Errorf("panic response: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(log, "level=ERROR") || !strings.Contains(log, "panic: boom") {
		t.Errorf("panic log: %s", log)
	}

	fail := func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, r, fmt.Errorf("querying: %w", errors.New("secret detail")))
	}
	w, log = logged(t, Config{}, fail, httptest.NewRequest("GET", "/e", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") || !strings.Contains(log, "secret detail") {
		t.Errorf("500: %d %s\nlog: %s", w.Code, w.Body, log)
	}

	notFound := func(w http.ResponseWriter, r *http.Request) { WriteError(w, r, NotFound("no user")) }
	if w, log = logged(t, Config{}, notFound, httptest.NewRequest("GET", "/n", nil)); w.Code != 404 || strings.Contains(log, "ERROR") {
		t.Errorf("404: %d\nlog: %s", w.Code, log)
	}

	// The cause of a 4xx is in the log, at the level of its status.
	taken := func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, r, Conflict("taken").WithCause(errors.New("db: unique violation")))
	}
	w, log = logged(t, Config{}, taken, httptest.NewRequest("GET", "/c", nil))
	if w.Code != 409 || strings.Contains(w.Body.String(), "unique violation") {
		t.Errorf("409 with a cause: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(log, "level=INFO") || !strings.Contains(log, `err="409 Conflict: taken: db: unique violation"`) {
		t.Errorf("409 with a cause: log: %s", log)
	}

	read := func(w http.ResponseWriter, r *http.Request) {
		var b body
		if err := DecodeJSON(r, &b); err != nil {
			WriteError(w, r, err)
		}
	}
	date := httptest.NewRequest("POST", "/b", strings.NewReader(`{"at":"not-a-date"}`))
	if w, log = logged(t, Config{}, read, date); w.Code != 400 || !strings.Contains(log, "level=INFO") || !strings.Contains(log, "not-a-date") {
		t.Errorf("400 of a value that cannot be read: %d\nlog: %s", w.Code, log)
	}
	// That error quotes what the client sent: the log takes a part of it.
	long := httptest.NewRequest("POST", "/b", strings.NewReader(`{"at":"`+strings.Repeat("x", 200_000)+`"}`))
	if w, log = logged(t, Config{}, read, long); w.Code != 400 || !strings.Contains(log, "bytes more)") || len(log) >= 4096 {
		t.Errorf("400 of a long value that cannot be read: %d\nlog of %d bytes: %.300s", w.Code, len(log), log)
	}
	// The error of a failure of the server is whole.
	huge := func(w http.ResponseWriter, r *http.Request) { WriteError(w, r, errors.New(strings.Repeat("y", 5000))) }
	if w, log = logged(t, Config{}, huge, httptest.NewRequest("GET", "/e", nil)); w.Code != 500 || !strings.Contains(log, strings.Repeat("y", 5000)) {
		t.Errorf("500 with a long error: %d\nlog of %d bytes: %.300s", w.Code, len(log), log)
	}
	big := httptest.NewRequest("POST", "/b", strings.NewReader(`{"name":"`+strings.Repeat("x", 64)+`"}`))
	if w, _ := logged(t, Config{MaxBodyBytes: 32}, read, big); w.Code != 413 {
		t.Errorf("body limit: %d %s", w.Code, w.Body)
	}
}

// TestClip checks that the text that the log takes of an error is cut at
// the start of a rune.
func TestClip(t *testing.T) {
	for _, tt := range []struct {
		s    string
		max  int
		want string
	}{
		{"abc", 3, "abc"},
		{"abcd", 3, "abc... (1 bytes more)"},
		{"ñandú", 1, "... (7 bytes more)"},
		{"ñandú", 6, "ñand... (2 bytes more)"},
	} {
		if got := clip(tt.s, tt.max); got != tt.want {
			t.Errorf("clip(%q, %d) = %q, want %q", tt.s, tt.max, got, tt.want)
		}
	}
}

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

// TestLateHandler checks, with -race, that a handler that answers after
// http.TimeoutHandler gave up on it, from another goroutine, does not race
// with the log of the request.
func TestLateHandler(t *testing.T) {
	for _, tt := range []struct {
		desc   string
		answer http.HandlerFunc
	}{
		{"response", func(w http.ResponseWriter, r *http.Request) { Respond(w, r, 200, "late") }},
		{"cause", func(w http.ResponseWriter, r *http.Request) {
			WriteError(w, r, Conflict("taken").WithCause(errors.New("late")))
		}},
		{"failure", func(w http.ResponseWriter, r *http.Request) { WriteError(w, r, errors.New("late")) }},
	} {
		done := make(chan struct{})
		h := func(w http.ResponseWriter, r *http.Request) {
			defer close(done)
			// It waits until the timeout handler gave up, which its writer
			// tells. A channel closed once the request is logged would
			// order the two goroutines, and hide the race.
			<-r.Context().Done()
			for {
				if _, err := w.Write(nil); err != nil {
					break
				}
				time.Sleep(time.Millisecond)
			}
			tt.answer(w, r)
		}
		timeout := func(next http.Handler) http.Handler { return http.TimeoutHandler(next, 10*time.Millisecond, "timeout") }
		w, log := logged(t, Config{Middlewares: []Middleware{timeout}}, h, httptest.NewRequest("GET", "/", nil))
		if w.Code != 503 || !strings.Contains(log, "status=503") {
			t.Errorf("%s: %d\nlog: %s", tt.desc, w.Code, log)
		}
		<-done
	}
}

func TestServe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release // a request in progress during the shutdown
		_ = WriteJSON(w, 200, "done")
	})
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- serve(ctx, Config{Logger: slog.New(slog.DiscardHandler)}.withDefaults(), ln, h)
	}()
	got := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			got <- err.Error()
			return
		}
		b, _ := io.ReadAll(resp.Body)
		got <- string(b)
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	time.Sleep(50 * time.Millisecond)
	close(release)
	if b := <-got; b != "\"done\"\n" {
		t.Errorf("request in progress: %q", b)
	}
	if err := <-served; err != nil {
		t.Errorf("serve: %v", err)
	}
}

// TestListenInherited checks that Serve takes the socket of netman dev.
func TestListenInherited(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	f, err := ln.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(ListenerEnv, fmt.Sprint(f.Fd()))
	got, err := listen(":0") // the address is ignored
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	if got.Addr().String() != ln.Addr().String() {
		t.Errorf("listening on %s, want %s", got.Addr(), ln.Addr())
	}
	if _, ok := os.LookupEnv(ListenerEnv); ok {
		t.Error("the variable is still set")
	}
	t.Setenv(ListenerEnv, "x")
	if _, err := listen(":0"); err == nil || !strings.Contains(err.Error(), "not a file descriptor") {
		t.Errorf("bad variable: %v", err)
	}
}

// TestWatchParent checks that the context of Serve is done when netman dev,
// which holds the other end of the pipe of ParentEnv, exits.
func TestWatchParent(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ctx, stop := watchParent(context.Background(), r, slog.New(slog.DiscardHandler))
	defer stop()
	select {
	case <-ctx.Done():
		t.Fatal("done while netman dev runs")
	case <-time.After(50 * time.Millisecond):
	}
	w.Close() // as the kernel does when netman dev exits
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("not done after netman dev exited")
	}

	if ctx, stop, err := withParent(context.Background(), nil); err != nil || ctx != context.Background() {
		t.Errorf("without the variable: %v, %v", ctx, err)
	} else {
		stop()
	}
	t.Setenv(ParentEnv, "x")
	bad, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = Serve(bad, Config{Addr: "127.0.0.1:0"}, http.NotFoundHandler())
	if err == nil || !strings.Contains(err.Error(), "not a file descriptor") {
		t.Errorf("bad variable: %v", err)
	}
}

// TestConfigMiddlewares checks that the middlewares of Config run in order,
// inside the request ID and the recovery from panics.
func TestConfigMiddlewares(t *testing.T) {
	var order []string
	mw := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				if RequestID(r.Context()) == "" {
					t.Errorf("%s runs without a request ID", name)
				}
				next.ServeHTTP(w, r)
			})
		}
	}
	h := Handler(Config{Logger: slog.New(slog.DiscardHandler), Middlewares: []Middleware{mw("a"), mw("b")}},
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if strings.Join(order, ",") != "a,b" || w.Code != 500 {
		t.Errorf("order %v, status %d", order, w.Code)
	}
}
