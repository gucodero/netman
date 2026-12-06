package netman

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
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
	Name  string `json:"name"`
	Age   int    `json:"age"`
	Inner struct {
		N int `json:"n"`
	} `json:"inner"`
}

func TestDecodeJSON(t *testing.T) {
	for _, tt := range []struct {
		desc, ct, body string
		status         int
		detail         string
	}{
		{"valid", "application/json", `{"name":"Ana","age":30}`, 0, ""},
		{"no content type", "", `{"name":"Ana"}`, 0, ""},
		{"+json", "application/merge-patch+json; charset=utf-8", `{}`, 0, ""},
		{"other type", "text/plain", `{}`, 415, ""},
		{"empty", "application/json", ``, 400, "the body is empty; it must be JSON"},
		{"two values", "application/json", `{}{}`, 400, "the body must hold one JSON value"},
		{"syntax", "application/json", `{"name":}`, 400, "the body is not valid JSON at byte 9"},
		{"truncated", "application/json", `{"name":"A`, 400, "the body ends before its JSON value does"},
		{"unknown field", "application/json", `{"nmae":"Ana"}`, 400, "the body has a field that the request does not take"},
		{"wrong type", "application/json", `{"inner":{"n":"x"}}`, 400, "the body has a value of the wrong type"},
		{"too large", "application/json", `{"name":"` + strings.Repeat("x", 100) + `"}`, 413, "the body is larger than 64 bytes"},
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
		}
		if tt.desc == "wrong type" && (len(p.Errors) != 1 || p.Errors[0].Pointer != "#/inner/n" || p.Errors[0].Detail != "must be an integer") {
			t.Errorf("wrong type: %+v", p.Errors)
		}
		if tt.desc == "unknown field" && (len(p.Errors) != 1 || p.Errors[0].Pointer != "#/nmae") {
			t.Errorf("unknown field: %+v", p.Errors)
		}
	}
}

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

	read := func(w http.ResponseWriter, r *http.Request) {
		var b body
		if err := DecodeJSON(r, &b); err != nil {
			WriteError(w, r, err)
		}
	}
	big := httptest.NewRequest("POST", "/b", strings.NewReader(`{"name":"`+strings.Repeat("x", 64)+`"}`))
	if w, _ := logged(t, Config{MaxBodyBytes: 32}, read, big); w.Code != 413 {
		t.Errorf("body limit: %d %s", w.Code, w.Body)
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
