package netman

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gucodero/netman/internal/dispatch"
)

// Middleware wraps a handler: it runs code before and after the requests
// that reach it, or answers them itself. A function or variable of this
// type goes in //netman:use, like a Wrapper.
type Middleware func(http.Handler) http.Handler

// Wrapper is a middleware that is a module of newman, so it can depend on
// services: //netman:use puts it in front of a route, or of every route of
// a controller. netman builds it once, with the router, so it is a
// singleton; Wrap runs once per route, and the handler it returns, on every
// request.
type Wrapper interface {
	Wrap(next http.Handler) http.Handler
}

// Handler wraps h with what every request of netman goes through, outermost
// first: a request ID, the log of the request, recovering from a panic as a
// 500, the limit of the body, and cfg.Middlewares. Serve applies it; it is
// exported for tests and other servers.
//
// A panic after the response started cannot be a 500. The log records it,
// as an ERROR with the status that was sent, and Handler panics with
// http.ErrAbortHandler: the server cuts the connection, so that the client
// does not take what it got for the whole response.
func Handler(cfg Config, h http.Handler) http.Handler {
	cfg = cfg.withDefaults()
	router := h
	mux, _ := router.(*http.ServeMux)
	h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected, synthetic := dispatch.ExpectedRoute(r)
		ids := r.Header.Values(dispatch.RouteHeader)
		if synthetic || len(ids) != 0 {
			var matched string
			if mux != nil {
				_, matched = mux.Handler(r)
			}
			valid := matched != "" && (!synthetic || matched == expected)
			var remotePattern string
			if len(ids) != 0 {
				remotePattern = dispatch.RemotePattern(r, ids[0])
				valid = valid && len(ids) == 1 && remotePattern == matched
			}
			if !valid {
				failed(r, fmt.Errorf("mcp dispatch rejected: route ids %q, exposed pattern %q, expected pattern %q, selected pattern %q", ids, remotePattern, expected, matched))
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
				return
			}
			if r.Context().Err() != nil {
				return
			}
			r.Header.Del(dispatch.RouteHeader)
		}
		router.ServeHTTP(w, r)
	})
	for i := len(cfg.Middlewares) - 1; i >= 0; i-- {
		h = cfg.Middlewares[i](h)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		st := &requestState{id: requestID(r)}
		r = r.WithContext(context.WithValue(r.Context(), stateKey{}, st))
		w.Header().Set("X-Request-ID", st.id)
		rec := &recorder{ResponseWriter: w}
		if cfg.MaxBodyBytes > 0 {
			r.Body = http.MaxBytesReader(rec, r.Body, cfg.MaxBodyBytes)
		}
		defer func() {
			abort := false
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				st.set(fmt.Errorf("panic: %v\n%s", v, debug.Stack()), true)
				if abort = rec.wrote; !abort {
					WriteError(rec, r, errors.New("panic"))
				}
			}
			level := slog.LevelInfo
			attrs := []slog.Attr{
				slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Int("status", rec.status()),
				slog.Duration("duration", time.Since(start)), slog.Int64("bytes", rec.bytes), slog.String("id", st.id),
			}
			err, fault := st.get()
			if err != nil {
				text := err.Error()
				if !fault {
					text = clip(text, maxNotedErr)
				}
				attrs = append(attrs, slog.String("err", text))
			}
			if fault {
				level = slog.LevelError
			}
			cfg.Logger.LogAttrs(r.Context(), level, "request", attrs...)
			if abort {
				panic(http.ErrAbortHandler)
			}
		}()
		h.ServeHTTP(rec, r)
	})
}

type stateKey struct{}

// requestState is what the log of a request needs from inside it. A
// middleware can run the handler in another goroutine, as
// http.TimeoutHandler does, so mu guards what the handler sets.
type requestState struct {
	id string

	mu    sync.Mutex
	err   error // the error behind a 5xx, the cause of a problem, or the error of writing the response
	fault bool  // err is a failure of the server: the log shows it as an ERROR
}

// set makes err the error of the request, whatever it had.
func (st *requestState) set(err error, fault bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.err, st.fault = err, fault
}

// get returns the error of the request and whether it is a failure of the
// server.
func (st *requestState) get() (err error, fault bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.err, st.fault
}

// RequestID returns the ID of the request of ctx: the X-Request-ID header
// of the request when it has a valid one, or a random one. The response
// carries it in the same header. It is "" when ctx is not that of a request
// that went through Handler.
func RequestID(ctx context.Context) string {
	if st, ok := ctx.Value(stateKey{}).(*requestState); ok {
		return st.id
	}
	return ""
}

// failed records err in the log of the request r as a failure of the
// server: the line of the request is an ERROR.
func failed(r *http.Request, err error) { record(r, err, true) }

// noted records err in the log of the request r, which keeps its level.
func noted(r *http.Request, err error) { record(r, err, false) }

// record keeps the first error of the request r for its log.
func record(r *http.Request, err error, fault bool) {
	if st, ok := r.Context().Value(stateKey{}).(*requestState); ok {
		st.mu.Lock()
		defer st.mu.Unlock()
		if st.err == nil {
			st.err, st.fault = err, fault
		}
	}
}

// maxNotedErr is how many bytes the log of a request takes of an error that
// is not a failure of the server: its text can quote what the client sent,
// as the error of a time.Time that DecodeJSON could not read does.
const maxNotedErr = 1024

// clip returns s cut to at most max bytes, at the start of a rune, and
// tells how much it cut.
func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	n := max
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return fmt.Sprintf("%s... (%d bytes more)", s[:n], len(s)-n)
}

// requestID returns the ID of r: its header when it is short and plain, so
// that it is safe in logs, or 16 random bytes in hex.
func requestID(r *http.Request) string {
	if id := r.Header.Get("X-Request-ID"); id != "" && len(id) <= 128 && plain(id) {
		return id
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func plain(s string) bool {
	for i := range len(s) {
		c := s[i]
		if c <= ' ' || c > '~' {
			return false
		}
	}
	return true
}

// recorder remembers the status and size of a response, and whether it
// started: once it did, a panic cannot be answered with a 500.
type recorder struct {
	http.ResponseWriter
	code  int
	bytes int64
	wrote bool
}

func (r *recorder) WriteHeader(code int) {
	// An informational status, as net/http tells them, comes before that of
	// the response, which is still to be written.
	if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
		r.ResponseWriter.WriteHeader(code)
		return
	}
	if !r.wrote {
		r.code, r.wrote = code, true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	r.wrote = true
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

func (r *recorder) status() int {
	if r.code == 0 {
		return http.StatusOK
	}
	return r.code
}

// Unwrap lets http.ResponseController reach the writer of the server.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// FlushError sends what the response has so far, for
// http.ResponseController: from then on the response has started. The error
// is http.ErrNotSupported when the writer of the server cannot flush.
func (r *recorder) FlushError() error {
	err := http.NewResponseController(r.ResponseWriter).Flush()
	if !errors.Is(err, http.ErrNotSupported) {
		r.wrote = true
	}
	return err
}

// Flush makes the recorder an http.Flusher, for the code that asserts it
// instead of using http.ResponseController.
func (r *recorder) Flush() { _ = r.FlushError() }
