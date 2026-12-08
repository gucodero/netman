package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gucodero/netman/internal/dispatch"
	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func (s *server) httpHandler(inProcess bool) http.Handler {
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
	var authenticated http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := requestIdentity(r.Context())
		id.incoming = r.Header.Get("Authorization")
		var p Principal
		var credential string
		var incomingToken string
		if s.oauth != nil {
			p = auth.TokenInfoFromContext(r.Context()).Extra["principal"].(Principal)
			if s.cfg.Authenticate != nil {
				incomingToken = strings.Fields(r.Header.Get("Authorization"))[1]
				id.principal = p
				r = r.WithContext(context.WithValue(r.Context(), identityKey{}, id))
			}
		}
		if hook := s.cfg.Authenticate; hook != nil {
			hookPrincipal, forwarded, err := hook(r)
			switch {
			case s.oauth != nil && (err != nil || hookPrincipal != p):
				http.Error(w, "access denied", http.StatusForbidden)
				return
			case s.oauth == nil && (err != nil || hookPrincipal.Actor == ""):
				w.Header().Set("WWW-Authenticate", s.cfg.Challenge)
				http.Error(w, "authentication required", http.StatusUnauthorized)
				return
			}
			if s.oauth != nil {
				fields := strings.Fields(forwarded)
				if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") && fields[1] == incomingToken {
					slog.ErrorContext(r.Context(), "netman/mcp: authenticate returned the incoming oauth bearer token for the api", "request_id", id.requestID)
					http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
					return
				}
			}
			p, credential = hookPrincipal, forwarded
		}
		id.principal, id.authorization = p, credential
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, id))
		if r.Method == http.MethodPost && r.Header.Get("Content-Type") == policyMediaType {
			s.servePolicy(w, r)
			return
		}
		if r.Method == http.MethodPost {
			raw, ok := singleRequest(w, r, s.cfg.Limits.MaxRequestBodyBytes)
			if !ok {
				return
			}
			if len(s.structPrompts) != 0 {
				r = s.preservePromptArguments(r, raw)
			}
		}
		transport.ServeHTTP(w, r)
	})
	if s.oauth != nil {
		authenticated = s.oauth.requireBearer(authenticated)
	}
	protected := http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.oauth != nil {
			if malformedBearer(r.Header.Values("Authorization")) {
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_request", resource_metadata="`+s.oauth.metadataURL.String()+`"`)
				http.Error(w, "invalid authorization", http.StatusBadRequest)
				return
			}
		} else if len(r.Header.Values("Authorization")) > 1 {
			http.Error(w, "ambiguous authorization", http.StatusBadRequest)
			return
		}
		authenticated.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids := r.Header.Values(dispatch.RouteHeader)
		mcpPath := r.URL.Path == s.cfg.Path
		metadataPath := s.oauth != nil && (r.URL.Path == resourceMetadataPath || r.URL.Path == s.oauth.metadataURL.Path)
		if len(ids) != 0 && (mcpPath || metadataPath) {
			slog.ErrorContext(r.Context(), "netman/mcp: dispatch targeted a reserved endpoint", "path", r.URL.Path)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		if metadataPath {
			s.oauth.metadata.ServeHTTP(w, r)
			return
		}
		if !mcpPath {
			if inProcess || s.api == nil {
				http.NotFound(w, r)
			} else {
				if len(ids) != 0 && len(s.remotes) == 0 && !s.gateway {
					r = dispatch.WithRouteLookup(r, s.routePattern)
				}
				s.api.ServeHTTP(w, r)
			}
			return
		}
		if inProcess && r.Method == http.MethodPost && r.Header.Get("Content-Type") == policyMediaType {
			http.NotFound(w, r)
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

func (s *server) routePattern(id string) string {
	route, exposed := s.routesByID[id]
	if !exposed {
		return ""
	}
	return route.Method + " " + route.Pattern
}

// Reject batches before the SDK can dispatch an element, even for versions
// that support batching. Read under the transport's limit, also for chunked bodies.
func singleRequest(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	if r.ContentLength > limit {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return nil, false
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
		return nil, false
	}
	if bytes.HasPrefix(bytes.TrimLeft(raw, " \t\r\n"), []byte("[")) {
		http.Error(w, "JSON-RPC batches are disabled", http.StatusBadRequest)
		return nil, false
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return raw, true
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
