package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

const (
	policyMediaType = "application/vnd.netman.mcp-policy+json"
	policyVersion   = 1
)

type policyQuery struct {
	Version   int             `json:"version"`
	RouteIDs  []string        `json:"routeIds"`
	Action    string          `json:"action"`
	Name      string          `json:"name,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	targetID  string          // local gateway policy only
}

type policyDecision struct {
	Exposed      bool        `json:"exposed"`
	Allowed      bool        `json:"allowed"`
	Name         string      `json:"name,omitempty"`
	ContractHash string      `json:"contractHash,omitempty"`
	Description  string      `json:"description,omitempty"`
	Annotations  Annotations `json:"annotations"`
}

type policyResponse struct {
	Version   int                       `json:"version"`
	Principal Principal                 `json:"principal"`
	Routes    map[string]policyDecision `json:"routes"`
}

// contractHash identifies the pinned HTTP operation contract.
func contractHash(r Route) string {
	// Decode the registered schemas so JSON whitespace and object key order
	// do not make two equivalent descriptors disagree.
	input, _ := parseValue(r.InputSchema)
	output, _ := parseValue(r.OutputSchema)
	data, _ := json.Marshal(struct {
		Method, Pattern string
		Bindings        Bindings
		Input, Output   any
		Status          int
	}{r.Method, r.Pattern, r.Bindings, input, output, r.Status})
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func decodePolicy(data []byte, dest any) error {
	if _, err := parseValue(data); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(dest)
}

func (s *server) servePolicy(w http.ResponseWriter, r *http.Request) {
	if s.gateway || len(s.remotes) != 0 {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.Limits.Timeout)
	defer cancel()
	id := requestIdentity(ctx)
	start := time.Now()
	event := Event{Stage: "operation", Method: "netman/policy", RequestID: id.requestID, Outcome: "unavailable"}
	defer func() {
		if recover() != nil {
			http.Error(w, "policy unavailable", http.StatusInternalServerError)
		}
		event.Duration = time.Since(start)
		s.observe(event)
	}()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		http.Error(w, "server busy", http.StatusServiceUnavailable)
		return
	}
	var q policyQuery
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.Limits.MaxRequestBodyBytes)
	defer r.Body.Close()
	raw, err := io.ReadAll(r.Body)
	if err != nil || decodePolicy(raw, &q) != nil || q.Version != policyVersion || len(q.RouteIDs) == 0 ||
		(q.Action != "list" && q.Action != "call") ||
		(q.Action == "list" && (q.Name != "" || len(q.Arguments) != 0)) ||
		(q.Action == "call" && !toolName.MatchString(q.Name)) {
		http.Error(w, "invalid policy query", http.StatusBadRequest)
		return
	}
	args := map[string]any{}
	if len(q.Arguments) != 0 {
		value, err := parseValue(q.Arguments)
		var ok bool
		args, ok = value.(map[string]any)
		if err != nil || !ok {
			http.Error(w, "invalid policy arguments", http.StatusBadRequest)
			return
		}
	}
	response := policyResponse{Version: policyVersion, Principal: id.principal, Routes: make(map[string]policyDecision)}
	for _, routeID := range q.RouteIDs {
		if ctx.Err() != nil {
			break
		}
		if _, seen := response.Routes[routeID]; seen {
			continue
		}
		route, exposed := s.routesByID[routeID]
		decision := policyDecision{Exposed: exposed}
		if exposed {
			decision.Name, decision.Description = route.Name, route.Description
			decision.ContractHash = contractHash(route)
			decision.Annotations = routeAnnotations(route)
			if q.Action == "list" || (q.Name == route.Name && tenantMatches(args, id.principal.Tenant, route.TenantSelectors)) {
				op := Operation{Kind: "route", ID: routeID, Name: route.Name, Action: q.Action, Arguments: q.Arguments}
				decision.Allowed = s.allowed(ctx, op, nil)
			}
		}
		response.Routes[routeID] = decision
	}
	data, err := json.Marshal(response)
	if err != nil || ctx.Err() != nil || len(data) > s.cfg.Limits.MaxOutputBytes {
		http.Error(w, "policy unavailable", http.StatusServiceUnavailable)
		return
	}
	event.Outcome = "ok"
	w.Header().Set("Content-Type", policyMediaType)
	_, _ = w.Write(data)
}
