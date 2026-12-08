// Package mcpdev serves a local development module over MCP stdio.
package mcpdev

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/buildversion"
	"github.com/gucodero/netman/internal/catalog"
	"github.com/gucodero/netman/internal/diag"
	"github.com/gucodero/netman/internal/pipeline"
	"github.com/gucodero/netman/internal/project"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxMatches = 100
	maxResult  = 128 << 10
)

var revisionKey = func() [32]byte {
	var key [32]byte
	rand.Read(key[:])
	return key
}()

type development struct {
	dir                    string
	root                   *os.Root
	stderr                 io.Writer
	gate                   chan struct{}
	stamp                  map[string][32]byte
	stampRead              time.Time
	catalogVersion         string
	catalogErr, programErr error
	catalog                *pipeline.CatalogResult
	program                *gen.Program
	recovery               *rollbackReport
}

func Serve(ctx context.Context, dir string, stdin io.ReadCloser, stdout, stderr io.Writer) error {
	dir, err := moduleDir(dir)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	d := &development{dir: dir, root: root, stderr: stderr, gate: make(chan struct{}, 1)}
	// Start indexing immediately without delaying the protocol handshake.
	ctx, cancel := context.WithCancel(ctx)
	indexed := make(chan struct{})
	d.gate <- struct{}{}
	go func() {
		defer close(indexed)
		defer func() { <-d.gate }()
		if err := d.refresh(ctx); err != nil && ctx.Err() == nil {
			fmt.Fprintln(stderr, "netman mcp dev:", boundedError(err))
		}
	}()
	defer func() {
		cancel()
		<-indexed
	}()
	s := mcp.NewServer(&mcp.Implementation{Name: "netman-dev", Version: buildversion.Netman()}, &mcp.ServerOptions{
		Logger: slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn})),
	})
	register(s, d, "find", "Search IDs, documentation, HTTP routes and MCP names in the local catalog. Returns matches in catalog ID order.", true, d.find)
	register(s, d, "feature", "List pieces and HTTP routes for a feature, with observed uses and usedBy relations. Use cursor to page through results.", true, d.feature)
	register(s, d, "route", "Inspect one HTTP route by routeId, MCP name, or METHOD /pattern. Includes handler, binding and catalog relations.", true, d.route)
	register(s, d, "new", "Preview a scaffold using netman new. Set apply to true to create files, update configuration and regenerate as the CLI does. Applying requires the preview's revision and the same scaffold arguments.", false, d.new)
	register(s, d, "check", "Check generated files for drift without writing. Returns generator diagnostics and missing, out-of-date or stale files.", true, d.check)
	register(s, nil, "explain", "Look up a netman NT diagnostic and its correction reference. Works even when the module does not compile.", true, explain)
	return s.Run(ctx, &mcp.IOTransport{Reader: stdin, Writer: writeCloser{stdout}, MaxLineLength: 64 << 10})
}

type writeCloser struct{ io.Writer }

func (writeCloser) Close() error { return nil }

func boundedError(err error) error {
	if message := err.Error(); len(message) > 8192 {
		return errors.New(message[:8192] + "…")
	}
	return err
}

func register[In, Out any](s *mcp.Server, d *development, name, description string, readOnly bool, call func(context.Context, In) (Out, error)) {
	closed, destructive := false, !readOnly
	mcp.AddTool(s, &mcp.Tool{
		Name: name, Description: description,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint: readOnly, IdempotentHint: readOnly,
			OpenWorldHint: &closed, DestructiveHint: &destructive,
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest, input In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		if d != nil {
			select {
			case d.gate <- struct{}{}:
				defer func() { <-d.gate }()
			case <-ctx.Done():
				return nil, zero, ctx.Err()
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, zero, err
		}
		id, _ := json.Marshal(req.ID.Raw())
		ctx = context.WithValue(ctx, responseIDSize{}, len(id))
		out, err := call(ctx, input)
		if err != nil {
			var rollback *pipeline.RollbackError
			if errors.As(err, &rollback) {
				result := &mcp.CallToolResult{
					IsError: true, StructuredContent: out,
					Content: []mcp.Content{&mcp.TextContent{Text: boundedError(err).Error()}},
				}
				return result, zero, nil
			}
			return nil, zero, boundedError(err)
		}
		result, size := response(ctx, out)
		if size > maxResult {
			return nil, zero, errors.New("result exceeds 128 KiB")
		}
		return result, out, nil
	})
}

// Include the structured value, its escaped text copy, and the JSON-RPC
// envelope when deciding whether another item fits.
type responseIDSize struct{}

func response(ctx context.Context, out any) (*mcp.CallToolResult, int) {
	data, _ := json.Marshal(out)
	result := &mcp.CallToolResult{StructuredContent: json.RawMessage(data),
		Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}
	wire, _ := json.Marshal(result)
	idSize, _ := ctx.Value(responseIDSize{}).(int)
	// The SDK can also append a resultType for newer protocol versions.
	const envelope = len(`{"jsonrpc":"2.0","id":,"result":}`) + 64
	return result, len(wire) + envelope + idSize
}

type findInput struct {
	Query  string `json:"query" jsonschema:"Case-insensitive text to search for"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum matches from 1 to 100; default 20"`
	Cursor string `json:"cursor,omitempty" jsonschema:"Next cursor or relation cursor from the previous response"`
}

type featureInput struct {
	Feature string `json:"feature" jsonschema:"Feature name, e.g. orders"`
	Offset  int    `json:"offset,omitempty" jsonschema:"Number of matching pieces to skip when no cursor is supplied"`
	Limit   int    `json:"limit,omitempty" jsonschema:"Maximum pieces from 1 to 100; default 20"`
	Cursor  string `json:"cursor,omitempty" jsonschema:"Next cursor or relation cursor from the previous response"`
}

type pieceOutput struct {
	catalog.Piece
	Truncated      bool   `json:"truncated,omitempty"`
	RelationCursor string `json:"relationCursor,omitempty"`
	Detail         string `json:"detail,omitempty"`
}

type piecesOutput struct {
	Pieces     []pieceOutput `json:"pieces"`
	More       bool          `json:"more"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

type catalogCursor struct {
	Version  string `json:"v"`
	Scope    string `json:"s"`
	ID       string `json:"id"`
	Relation int    `json:"r,omitempty"`
}

func (c catalogCursor) encode() string {
	data, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(data)
}

func (d *development) pieces(ctx context.Context, cursor, scope string, offset, limit int, matches func(catalog.Piece) bool) (piecesOutput, error) {
	if offset < 0 || limit < 0 || limit > maxMatches {
		return piecesOutput{}, fmt.Errorf("offset must be nonnegative and limit must be between 1 and %d when set", maxMatches)
	}
	scope = fmt.Sprintf("%x", sha256.Sum256([]byte(scope)))
	page := catalogCursor{Scope: scope}
	if cursor != "" {
		data, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(data, &page) != nil || page.ID == "" || page.Relation < 0 || page.Scope != scope {
			return piecesOutput{}, errors.New("invalid cursor; use a cursor from the same query or feature")
		}
		offset = 0
	}
	if limit == 0 {
		limit = 20
	}
	err := d.refresh(ctx)
	if cursor != "" && (page.Version != d.catalogVersion || err != nil) {
		return piecesOutput{}, errors.New("catalog changed; start again without a cursor")
	}
	if err != nil {
		return piecesOutput{}, err
	}
	out := piecesOutput{Pieces: []pieceOutput{}}
	last := catalogCursor{Version: d.catalogVersion, Scope: scope}
	for _, piece := range d.catalog.Pieces {
		if err := ctx.Err(); err != nil {
			return piecesOutput{}, err
		}
		if !matches(piece) {
			continue
		}
		key := last
		key.ID = piece.ID
		if page.Relation > 0 {
			if piece.ID == page.ID {
				if page.Relation >= len(piece.Uses)+len(piece.UsedBy) {
					break
				}
				out.Pieces = append(out.Pieces, trimPiece(ctx, piece, key, page.Relation))
				return out, nil
			}
			continue
		}
		if piece.ID <= page.ID {
			continue
		}
		if offset > 0 {
			offset--
			continue
		}
		if len(out.Pieces) == limit {
			out.More, out.NextCursor = true, last.encode()
			return out, nil
		}
		out.Pieces = append(out.Pieces, pieceOutput{Piece: piece})
		test := out
		test.More, test.NextCursor = true, key.encode()
		if _, size := response(ctx, test); size > maxResult {
			if len(out.Pieces) > 1 {
				out.Pieces = out.Pieces[:len(out.Pieces)-1]
				out.More, out.NextCursor = true, last.encode()
				return out, nil
			}
			out.Pieces[0] = trimPiece(ctx, piece, key, 0)
		}
		last = key
	}
	if page.Relation > 0 {
		return piecesOutput{}, errors.New("invalid relation cursor; start again without a cursor")
	}
	return out, nil
}

func trimText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}

func trimPiece(ctx context.Context, piece catalog.Piece, key catalogCursor, offset int) pieceOutput {
	uses, usedBy := piece.Uses, piece.UsedBy
	piece.Uses, piece.UsedBy = []catalog.Relation{}, []catalog.Relation{}
	piece.Doc = trimText(piece.Doc, 512)
	piece.ID = trimText(piece.ID, 1024)
	piece.At = trimText(piece.At, 512)
	piece.Feature = trimText(piece.Feature, 128)
	piece.Method = trimText(piece.Method, 32)
	piece.Pattern = trimText(piece.Pattern, 1024)
	piece.MCPName = trimText(piece.MCPName, 128)
	piece.URI = trimText(piece.URI, 1024)
	out := pieceOutput{Piece: piece, Truncated: true,
		Detail: "Pass relationCursor as cursor with the same query or feature for more relations. See the source at at for full text."}
	next := min(offset, len(uses)+len(usedBy))
	for ; next < len(uses)+len(usedBy); next++ {
		target, index := &out.Uses, next
		relations := uses
		if next >= len(uses) {
			target, index, relations = &out.UsedBy, next-len(uses), usedBy
		}
		relation := relations[index]
		*target = append(*target, relation)
		relationKey := key
		relationKey.Relation = next + 1
		out.RelationCursor = relationKey.encode()
		page := piecesOutput{Pieces: []pieceOutput{out}, More: true, NextCursor: key.encode()}
		if _, size := response(ctx, page); size <= maxResult {
			continue
		}
		last := len(*target) - 1
		if next > offset {
			*target = (*target)[:last]
			break
		}
		// Keep the page advancing even if one relation alone is enormous.
		relation.ID = trimText(relation.ID, 768)
		relation.At = trimText(relation.At, 512)
		relation.Evidence = trimText(relation.Evidence, 256)
		(*target)[last] = relation
	}
	out.RelationCursor = ""
	if next < len(uses)+len(usedBy) {
		key.Relation = next
		out.RelationCursor = key.encode()
	}
	return out
}

func (d *development) find(ctx context.Context, in findInput) (piecesOutput, error) {
	query := strings.ToLower(strings.TrimSpace(in.Query))
	if query == "" {
		return piecesOutput{}, errors.New("query must contain search text")
	}
	return d.pieces(ctx, in.Cursor, "find:"+query, 0, in.Limit, func(p catalog.Piece) bool {
		return strings.Contains(strings.ToLower(strings.Join([]string{p.ID, p.Doc, p.Kind, p.Feature, p.Method + " " + p.Pattern, p.MCPName, p.URI}, "\n")), query)
	})
}

func (d *development) feature(ctx context.Context, in featureInput) (piecesOutput, error) {
	if in.Feature == "" {
		return piecesOutput{}, errors.New("feature name is required")
	}
	return d.pieces(ctx, in.Cursor, "feature:"+in.Feature, in.Offset, in.Limit, func(p catalog.Piece) bool { return p.Feature == in.Feature })
}

type routeInput struct {
	Cursor   string `json:"cursor,omitempty" jsonschema:"Next cursor for a large response"`
	Selector string `json:"selector" jsonschema:"A routeId (optionally with route: prefix), MCP name, or METHOD /pattern"`
}

type routeOutput struct {
	Route *gen.Route     `json:"route,omitempty"`
	Piece *catalog.Piece `json:"piece,omitempty"`
	*Fragment
}

func (d *development) route(ctx context.Context, in routeInput) (routeOutput, error) {
	if err := d.refresh(ctx); err != nil {
		return routeOutput{}, err
	}
	selector := strings.TrimSpace(in.Selector)
	if method, pattern, ok := strings.Cut(selector, " "); ok {
		selector = strings.ToUpper(method) + " " + strings.TrimSpace(pattern)
	}
	var found *catalog.Piece
	for _, p := range d.catalog.Pieces {
		if p.Kind != "route" || selector == "" {
			continue
		}
		if selector == p.ID || selector == strings.TrimPrefix(p.ID, "route:") || selector == p.MCPName || selector == p.Method+" "+p.Pattern {
			if found != nil {
				return routeOutput{}, fmt.Errorf("ambiguous route %q; use its route: ID", selector)
			}
			found = &p
		}
	}
	if found == nil {
		return routeOutput{}, fmt.Errorf("no route matches %q", selector)
	}
	if d.program == nil && d.programErr == nil {
		res, err := d.generate(ctx)
		if checkErr := d.unchanged(ctx, d.stamp, true); checkErr != nil {
			return routeOutput{}, checkErr
		}
		if err == nil && !res.OK() {
			err = errors.New(res.Diagnostics.Format(d.dir))
		}
		d.programErr = err
		if err == nil {
			d.program = res.Program
		}
	}
	if d.programErr != nil {
		return routeOutput{}, d.programErr
	}
	for _, route := range d.program.Routes {
		if route.Method == found.Method && route.Pattern == found.Pattern {
			rel, err := filepath.Rel(d.dir, route.File)
			if err != nil || !filepath.IsLocal(rel) {
				return routeOutput{}, fmt.Errorf("route file %q is outside the module", route.File)
			}
			if _, err := d.resolve(rel); err != nil {
				return routeOutput{}, err
			}
			route.File = filepath.ToSlash(rel)
			out := routeOutput{Route: &route, Piece: found}
			part, err := fragmentResponse(ctx, out, in.Cursor, d.catalogVersion)
			if part != nil {
				return routeOutput{Fragment: part}, err
			}
			return out, err
		}
	}
	return routeOutput{}, fmt.Errorf("no inspect data for %s", found.ID)
}

type newInput struct {
	Kind     string   `json:"kind" jsonschema:"feature, usecase, repository, controller or mcp"`
	Feature  string   `json:"feature" jsonschema:"Feature name in lower case with underscores"`
	Name     string   `json:"name,omitempty" jsonschema:"PascalCase piece name without the kind suffix"`
	Sources  []string `json:"sources,omitempty" jsonschema:"Ordered repository sources: postgres, http, cache or local"`
	Apply    bool     `json:"apply,omitempty" jsonschema:"Explicitly apply the scaffold; defaults to a read-only preview"`
	Revision string   `json:"revision,omitempty" jsonschema:"Revision from a preview; required when apply is true"`
	Cursor   string   `json:"cursor,omitempty" jsonschema:"Next cursor for the latest incomplete rollback report"`
}

type newOutput struct {
	Applied    bool                       `json:"applied"`
	Revision   string                     `json:"revision,omitempty"`
	Output     string                     `json:"output"`
	Remaining  []pipeline.RemainingChange `json:"remaining,omitempty"`
	NextCursor string                     `json:"nextCursor,omitempty"`
}

type rollbackReport struct {
	key string
	err *pipeline.RollbackError
}

func (r *rollbackReport) page(ctx context.Context, offset int) (newOutput, error) {
	out := newOutput{Output: boundedError(r.err).Error()}
	for i := offset; i < len(r.err.Remaining); i++ {
		out.Remaining = r.err.Remaining[offset : i+1]
		out.NextCursor = ""
		if i+1 < len(r.err.Remaining) {
			out.NextCursor = fmt.Sprintf("%s:%d", r.key, i+1)
		}
		if _, size := response(ctx, out); size > maxResult && i > offset {
			out.Remaining = r.err.Remaining[offset:i]
			out.NextCursor = fmt.Sprintf("%s:%d", r.key, i)
			break
		}
	}
	return out, r.err
}

func (d *development) new(ctx context.Context, in newInput) (newOutput, error) {
	if in.Cursor != "" {
		key, position, ok := strings.Cut(in.Cursor, ":")
		offset, err := strconv.Atoi(position)
		if !ok || err != nil || d.recovery == nil || key != d.recovery.key ||
			offset <= 0 || offset >= len(d.recovery.err.Remaining) {
			return newOutput{}, errors.New("invalid or expired rollback cursor")
		}
		return d.recovery.page(ctx, offset)
	}
	request := project.NewRequest{Kind: in.Kind, Feature: in.Feature, Name: in.Name, Sources: in.Sources}
	if err := request.Validate(); err != nil {
		return newOutput{}, err
	}
	if in.Apply && in.Revision == "" {
		return newOutput{}, errors.New("apply requires a revision; request a preview first")
	}
	before, err := d.snapshot(ctx, false)
	if err != nil {
		return newOutput{}, err
	}
	// JSON encodes the ordered arguments and sorts snapshot keys.
	data, err := json.Marshal(struct {
		Request project.NewRequest
		Files   map[string][32]byte
	}{request, before})
	if err != nil {
		return newOutput{}, err
	}
	revision := scaffoldRevision(revisionKey, data)
	if in.Apply && !hmac.Equal([]byte(in.Revision), []byte(revision)) {
		return newOutput{}, errors.New("module or scaffold arguments changed since preview; request a new preview")
	}
	var output strings.Builder
	err = project.NewGuarded(ctx, d.dir, request, !in.Apply, &output, d.stderr, d.root, project.NewGuards{
		Before: func(dir string) error {
			if dir != d.dir {
				return fmt.Errorf("scaffold resolved module %q, expected %q", dir, d.dir)
			}
			return d.unchanged(ctx, before, false)
		},
		Verify: func(writes map[string][]byte) error {
			expected := maps.Clone(before)
			for name, src := range writes {
				if src == nil {
					delete(expected, name)
				} else {
					expected[name] = sourceDigest(src)
				}
			}
			return d.unchanged(ctx, expected, false)
		},
	})
	if in.Apply {
		d.stamp, d.program = nil, nil
		revision = ""
	}
	if err != nil {
		var rollback *pipeline.RollbackError
		if errors.As(err, &rollback) {
			d.recovery = &rollbackReport{key: rand.Text(), err: rollback}
			return d.recovery.page(ctx, 0)
		}
		return newOutput{}, err
	}
	return newOutput{Applied: in.Apply, Revision: revision, Output: output.String()}, nil
}

func scaffoldRevision(key [32]byte, preview []byte) string {
	mac := hmac.New(sha256.New, key[:])
	_, _ = mac.Write(preview)
	return hex.EncodeToString(mac.Sum(nil))
}

func (d *development) generate(ctx context.Context) (*gen.Result, error) {
	return gen.Run(ctx, gen.Config{Dir: d.dir, Patterns: []string{"./..."}})
}

type driftFile struct {
	File   string     `json:"file"`
	Status gen.Status `json:"status"`
}

type checkOutput struct {
	OK          bool            `json:"ok"`
	Diagnostics gen.Diagnostics `json:"diagnostics"`
	Drift       []driftFile     `json:"drift"`
	*Fragment
}

type checkInput struct {
	Cursor string `json:"cursor,omitempty" jsonschema:"Next cursor for a large response"`
}

func (d *development) check(ctx context.Context, in checkInput) (checkOutput, error) {
	out, err := d.checkFiles(ctx)
	if err != nil {
		return out, err
	}
	part, err := fragmentResponse(ctx, out, in.Cursor, "")
	if part != nil {
		return checkOutput{OK: out.OK, Fragment: part}, err
	}
	return out, err
}

func (d *development) checkFiles(ctx context.Context) (checkOutput, error) {
	before, err := d.snapshot(ctx, false)
	if err != nil {
		return checkOutput{}, err
	}
	res, err := gen.RunAPI(ctx, d.dir)
	if err != nil {
		return checkOutput{}, err
	}
	res, err = gen.WithOwnMCP(ctx, d.dir, res)
	if err != nil {
		return checkOutput{}, err
	}
	if err := d.unchanged(ctx, before, false); err != nil {
		return checkOutput{}, err
	}
	out := checkOutput{Diagnostics: append(gen.Diagnostics{}, res.Diagnostics...), Drift: []driftFile{}}
	if !res.OK() {
		return out, nil
	}
	for _, file := range res.Files {
		name, err := pipeline.LocalPath(d.root, file.Path)
		if err != nil {
			return checkOutput{}, err
		}
		current, err := pipeline.ReadLocal(d.root, name)
		if err != nil {
			return checkOutput{}, err
		}
		status := gen.Status(pipeline.FileStatus(file.Source, current.Data, current.Info != nil))
		if status != gen.UpToDate {
			out.Drift = append(out.Drift, driftFile{File: filepath.ToSlash(name), Status: status})
		}
	}
	out.OK = len(out.Drift) == 0
	return out, nil
}

// Large single results can be reconstructed losslessly from fragments.
type Fragment struct {
	Truncated    bool   `json:"truncated,omitempty"`
	JSONFragment []byte `json:"jsonFragment,omitempty"`
	NextCursor   string `json:"nextCursor,omitempty"`
	Detail       string `json:"detail,omitempty"`
}

func fragmentResponse(ctx context.Context, out any, cursor, version string) (*Fragment, error) {
	if _, size := response(ctx, out); size <= maxResult && cursor == "" {
		return nil, nil
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	_, _ = io.WriteString(hash, version)
	_, _ = hash.Write(data)
	digest := hex.EncodeToString(hash.Sum(nil))
	offset := 0
	if cursor != "" {
		stamp, start, ok := strings.Cut(cursor, ":")
		offset, err = strconv.Atoi(start)
		if !ok || err != nil || stamp != digest || offset <= 0 || offset >= len(data) {
			return nil, errors.New("result changed or cursor is invalid; repeat the call without a cursor")
		}
	}
	idSize, _ := ctx.Value(responseIDSize{}).(int)
	// Base64 uses 4 bytes per 3 input bytes, once in each representation.
	end := min(len(data), offset+max(1, (maxResult-idSize-2048)*3/8))
	part := &Fragment{Truncated: true, JSONFragment: data[offset:end],
		Detail: "Base64-decode and concatenate jsonFragment values. Pass nextCursor as cursor with the same arguments for the next fragment."}
	if end != len(data) {
		part.NextCursor = fmt.Sprintf("%s:%d", digest, end)
	}
	return part, nil
}

type explainInput struct {
	Code string `json:"code" jsonschema:"Netman diagnostic code, e.g. NT201"`
}

type explainOutput struct {
	Code        string `json:"code"`
	Severity    string `json:"severity"`
	Explanation string `json:"explanation"`
	Correction  string `json:"correction"`
	Doc         string `json:"doc"`
}

func explain(_ context.Context, in explainInput) (explainOutput, error) {
	code := diag.Code(strings.ToUpper(strings.TrimSpace(in.Code)))
	info, ok := diag.Explain(code)
	if !ok {
		return explainOutput{}, fmt.Errorf("unknown netman diagnostic code %q; run netman -explain all to list codes", code)
	}
	return explainOutput{
		Code: string(info.Code), Severity: info.Severity.String(), Explanation: info.Title,
		Correction: info.Correction,
		Doc:        diag.DocURL,
	}, nil
}
