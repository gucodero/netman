package netman

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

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
	read := func(w http.ResponseWriter, r *http.Request) {
		var b body
		if err := DecodeJSON(r, &b); err != nil {
			WriteError(w, r, err)
		}
	}

	t.Run("request ID of the client", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/x", nil)
		req.Header.Set("X-Request-ID", "abc-123")
		w, log := logged(t, Config{}, ok, req)
		if w.Code != 201 || w.Header().Get("X-Request-ID") != "abc-123" || !strings.Contains(w.Body.String(), `"id":"abc-123"`) {
			t.Errorf("response: %d %v %s", w.Code, w.Header(), w.Body)
		}
		if !strings.Contains(log, "level=INFO msg=request method=GET path=/x status=201") || !strings.Contains(log, "id=abc-123") {
			t.Errorf("log: %s", log)
		}
	})

	t.Run("unsafe request ID", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/x", nil)
		req.Header.Set("X-Request-ID", "bad id\n")
		if w, _ := logged(t, Config{}, ok, req); len(w.Header().Get("X-Request-ID")) != 32 {
			t.Errorf("unsafe request ID kept: %q", w.Header().Get("X-Request-ID"))
		}
	})

	t.Run("no request ID outside Handler", func(t *testing.T) {
		if id := RequestID(context.Background()); id != "" {
			t.Errorf("RequestID = %q", id)
		}
	})

	t.Run("panic", func(t *testing.T) {
		boom := func(http.ResponseWriter, *http.Request) { panic("boom") }
		w, log := logged(t, Config{}, boom, httptest.NewRequest("GET", "/p", nil))
		if w.Code != 500 || w.Header().Get("Content-Type") != "application/problem+json" || strings.Contains(w.Body.String(), "boom") {
			t.Errorf("response: %d %s", w.Code, w.Body)
		}
		if !strings.Contains(log, "level=ERROR") || !strings.Contains(log, "panic: boom") {
			t.Errorf("log: %s", log)
		}
	})

	t.Run("500", func(t *testing.T) {
		fail := func(w http.ResponseWriter, r *http.Request) {
			WriteError(w, r, fmt.Errorf("querying: %w", errors.New("secret detail")))
		}
		w, log := logged(t, Config{}, fail, httptest.NewRequest("GET", "/e", nil))
		if w.Code != 500 || strings.Contains(w.Body.String(), "secret") || !strings.Contains(log, "secret detail") {
			t.Errorf("%d %s\nlog: %s", w.Code, w.Body, log)
		}
	})

	t.Run("404", func(t *testing.T) {
		notFound := func(w http.ResponseWriter, r *http.Request) { WriteError(w, r, NotFound("no user")) }
		if w, log := logged(t, Config{}, notFound, httptest.NewRequest("GET", "/n", nil)); w.Code != 404 || strings.Contains(log, "ERROR") {
			t.Errorf("%d\nlog: %s", w.Code, log)
		}
	})

	// The cause of a 4xx is in the log, at the level of its status.
	t.Run("4xx with a cause", func(t *testing.T) {
		taken := func(w http.ResponseWriter, r *http.Request) {
			WriteError(w, r, Conflict("taken").WithCause(errors.New("db: unique violation")))
		}
		w, log := logged(t, Config{}, taken, httptest.NewRequest("GET", "/c", nil))
		if w.Code != 409 || strings.Contains(w.Body.String(), "unique violation") {
			t.Errorf("response: %d %s", w.Code, w.Body)
		}
		if !strings.Contains(log, "level=INFO") || !strings.Contains(log, `err="409 Conflict: taken: db: unique violation"`) {
			t.Errorf("log: %s", log)
		}
	})

	t.Run("value that cannot be read", func(t *testing.T) {
		date := httptest.NewRequest("POST", "/b", strings.NewReader(`{"at":"not-a-date"}`))
		if w, log := logged(t, Config{}, read, date); w.Code != 400 || !strings.Contains(log, "level=INFO") || !strings.Contains(log, "not-a-date") {
			t.Errorf("%d\nlog: %s", w.Code, log)
		}
	})

	// That error quotes what the client sent: the log takes a part of it.
	t.Run("long value that cannot be read", func(t *testing.T) {
		long := httptest.NewRequest("POST", "/b", strings.NewReader(`{"at":"`+strings.Repeat("x", 200_000)+`"}`))
		if w, log := logged(t, Config{}, read, long); w.Code != 400 || !strings.Contains(log, "bytes more)") || len(log) >= 4096 {
			t.Errorf("%d\nlog of %d bytes: %.300s", w.Code, len(log), log)
		}
	})

	// The error of a failure of the server is whole.
	t.Run("500 with a long error", func(t *testing.T) {
		huge := func(w http.ResponseWriter, r *http.Request) { WriteError(w, r, errors.New(strings.Repeat("y", 5000))) }
		if w, log := logged(t, Config{}, huge, httptest.NewRequest("GET", "/e", nil)); w.Code != 500 || !strings.Contains(log, strings.Repeat("y", 5000)) {
			t.Errorf("%d\nlog of %d bytes: %.300s", w.Code, len(log), log)
		}
	})

	t.Run("body limit", func(t *testing.T) {
		big := httptest.NewRequest("POST", "/b", strings.NewReader(`{"name":"`+strings.Repeat("x", 64)+`"}`))
		if w, _ := logged(t, Config{MaxBodyBytes: 32}, read, big); w.Code != 413 {
			t.Errorf("%d %s", w.Code, w.Body)
		}
	})

	t.Run("no body limit", func(t *testing.T) {
		big := httptest.NewRequest("POST", "/b", strings.NewReader(`{"name":"`+strings.Repeat("x", 2<<20)+`"}`))
		if w, _ := logged(t, Config{MaxBodyBytes: -1}, read, big); w.Code != 200 {
			t.Errorf("%d %s", w.Code, w.Body)
		}
	})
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
		t.Run(tt.desc, func(t *testing.T) {
			done := make(chan struct{})
			h := func(w http.ResponseWriter, r *http.Request) {
				defer close(done)
				// It waits until the timeout handler gave up, which its
				// writer tells. A channel closed once the request is logged
				// would order the two goroutines, and hide the race.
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
				t.Errorf("%d\nlog: %s", w.Code, log)
			}
			<-done
		})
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
