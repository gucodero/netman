package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func (s *server) httpHandler() http.Handler {
	transport := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
		return s.protocol
	}, &sdk.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		MaxRequestBodyBytes:          s.cfg.Limits.MaxRequestBodyBytes,
		PropagateRequestCancellation: true,
		OnRequestSummary: func(ctx context.Context, summary sdk.StreamableHTTPRequestSummary) {
			s.observe(Event{Stage: "decoded", RequestID: requestIdentity(ctx).requestID, Method: methodLabel(summary.Method)})
		},
	})
	protected := http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := requestIdentity(r.Context())
		auth := r.Header.Values("Authorization")
		if len(auth) > 1 {
			http.Error(w, "ambiguous authorization", http.StatusBadRequest)
			return
		}
		p, credential, err := s.cfg.Authenticate(r)
		if err != nil || p.Actor == "" {
			w.Header().Set("WWW-Authenticate", s.cfg.Challenge)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		id.principal, id.authorization = p, credential
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, id))
		if r.Method == http.MethodPost {
			if !singleRequest(w, r, s.cfg.Limits.MaxRequestBodyBytes) {
				return
			}
		}
		transport.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != s.cfg.Path {
			if s.api == nil {
				http.NotFound(w, r)
			} else {
				s.api.ServeHTTP(w, r)
			}
			return
		}
		start := time.Now()
		id := identity{requestID: rand.Text()}
		rec := &httpStatus{ResponseWriter: w, status: http.StatusOK}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Request-ID", id.requestID)
		defer func() {
			s.observe(Event{Stage: "http", RequestID: id.requestID, Status: rec.status, Duration: time.Since(start)})
		}()
		protected.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), identityKey{}, id)))
	})
}

// Reject batches before the SDK can dispatch an element, even for versions
// that support batching. Read under the transport's limit, also for chunked bodies.
func singleRequest(w http.ResponseWriter, r *http.Request, limit int64) bool {
	if r.ContentLength > limit {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return false
	}
	if r.Body == nil {
		r.Body = http.NoBody
	}
	body := http.MaxBytesReader(w, r.Body, limit)
	defer body.Close()
	raw, err := io.ReadAll(body)
	if err != nil {
		var maxBytes *http.MaxBytesError
		if errors.As(err, &maxBytes) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "cannot read request body", http.StatusBadRequest)
		}
		return false
	}
	if bytes.HasPrefix(bytes.TrimLeft(raw, " \t\r\n"), []byte("[")) {
		http.Error(w, "JSON-RPC batches are disabled", http.StatusBadRequest)
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return true
}

func (s *server) observe(event Event) {
	if s.cfg.Telemetry != nil {
		s.cfg.Telemetry(event)
	}
}

func methodLabel(method string) string {
	switch method {
	case "initialize", "server/discover", "ping", "notifications/initialized", "notifications/cancelled",
		"tools/list", "tools/call", "prompts/list", "prompts/get",
		"resources/list", "resources/templates/list", "resources/read":
		return method
	default:
		return "unknown"
	}
}

type httpStatus struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *httpStatus) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *httpStatus) WriteHeader(status int) {
	if !w.wrote && status >= 200 {
		w.Header().Set("Cache-Control", "private, no-store")
		w.status, w.wrote = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *httpStatus) Write(p []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (w *httpStatus) FlushError() error {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
