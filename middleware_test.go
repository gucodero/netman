package netman

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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

// overHTTP serves one request to h, inside Handler, with a real server, and
// returns the status and the body that the client got, the error of
// getting them, and the log.
func overHTTP(t *testing.T, h http.HandlerFunc) (status int, body string, err error, log string) {
	t.Helper()
	var buf bytes.Buffer
	srv := httptest.NewServer(Handler(Config{Logger: slog.New(slog.NewTextHandler(&buf, nil))}, h))
	resp, err := srv.Client().Get(srv.URL)
	if err == nil {
		var b []byte
		b, err = io.ReadAll(resp.Body)
		resp.Body.Close()
		status, body = resp.StatusCode, string(b)
	}
	srv.Close() // waits for the handler, which logs after it answers
	return status, body, err, buf.String()
}

// TestPanicAfterResponse checks that a panic after the response started,
// which cannot be a 500, cuts the connection instead of leaving the client
// with what looks like a whole response, and that the log has the status
// that was sent.
func TestPanicAfterResponse(t *testing.T) {
	for _, tt := range []struct {
		desc   string
		h      http.HandlerFunc
		got    int // the status that reached the client before the connection was cut, if any
		logged int
	}{
		{"after Write", func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"partial":`)
			panic("boom")
		}, 0, 200},
		{"after WriteHeader", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "10")
			w.WriteHeader(201)
			panic("boom")
		}, 0, 201},
		{"after Flush of http.Flusher", func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			panic("boom")
		}, 200, 200},
		{"after Flush of http.ResponseController", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(202)
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Errorf("Flush: %v", err)
			}
			panic("boom")
		}, 202, 202},
	} {
		t.Run(tt.desc, func(t *testing.T) {
			status, body, err, log := overHTTP(t, tt.h)
			if err == nil {
				t.Errorf("the client got a whole response: %d %q", status, body)
			}
			if status != tt.got {
				t.Errorf("status %d, want %d", status, tt.got)
			}
			if strings.Contains(body, "Internal Server Error") {
				t.Errorf("a problem written after the response started: %q", body)
			}
			if !strings.Contains(log, "level=ERROR") || !strings.Contains(log, fmt.Sprintf("status=%d ", tt.logged)) || !strings.Contains(log, "panic: boom") {
				t.Errorf("log: %s", log)
			}
		})
	}

	// Without a server to cut the connection, the panic is that of
	// net/http for it.
	t.Run("the panic of Handler", func(t *testing.T) {
		defer func() {
			if v := recover(); v != http.ErrAbortHandler {
				t.Errorf("recovered %v, want http.ErrAbortHandler", v)
			}
		}()
		logged(t, Config{}, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "partial")
			panic("boom")
		}, httptest.NewRequest("GET", "/", nil))
	})
}

// TestFlushNotSupported checks that a flush that the writer of the server
// cannot do says so, and does not count as the start of the response.
func TestFlushNotSupported(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).Flush(); !errors.Is(err, http.ErrNotSupported) {
			t.Errorf("Flush: %v, want http.ErrNotSupported", err)
		}
		w.(http.Flusher).Flush()
		panic("boom")
	}
	var buf bytes.Buffer
	gone := &brokenWriter{header: http.Header{}}
	Handler(Config{Logger: slog.New(slog.NewTextHandler(&buf, nil))}, http.HandlerFunc(h)).ServeHTTP(gone, httptest.NewRequest("GET", "/", nil))
	if len(gone.codes) != 1 || gone.codes[0] != 500 || !strings.Contains(buf.String(), "status=500") {
		t.Errorf("statuses %v\nlog: %s", gone.codes, buf.String())
	}
}

// TestInformationalStatus checks that a 1xx status, which comes before that
// of the response, is neither the status of the log nor the start of the
// response.
func TestInformationalStatus(t *testing.T) {
	hints := func(w http.ResponseWriter) {
		w.Header().Set("Link", "</style.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
	}
	t.Run("then the status", func(t *testing.T) {
		status, _, err, log := overHTTP(t, func(w http.ResponseWriter, r *http.Request) {
			hints(w)
			WriteError(w, r, NotFound("no user"))
		})
		if err != nil || status != 404 || !strings.Contains(log, "status=404 ") {
			t.Errorf("%d, %v\nlog: %s", status, err, log)
		}
	})
	t.Run("then a panic", func(t *testing.T) {
		status, body, err, log := overHTTP(t, func(w http.ResponseWriter, r *http.Request) {
			hints(w)
			panic("boom")
		})
		if err != nil || status != 500 || !strings.Contains(body, `"status":500`) || !strings.Contains(log, "status=500 ") {
			t.Errorf("%d %q, %v\nlog: %s", status, body, err, log)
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
