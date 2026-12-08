package mcpdev

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gucodero/netman/internal/catalog"
	"github.com/gucodero/netman/internal/pipeline"
	"github.com/gucodero/netman/internal/project"
)

func testModule(t *testing.T) *development {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	if err := root.WriteFile("go.mod", []byte("module example.com/app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &development{dir: dir, root: root}
}

func TestCatalogPages(t *testing.T) {
	ctx := context.Background()
	d := testModule(t)
	relations := make([]catalog.Relation, 400)
	for i := range relations {
		relations[i] = catalog.Relation{ID: fmt.Sprintf("id-%03d", i), Evidence: strings.Repeat(`"\`, 140)}
	}
	d.catalog = &pipeline.CatalogResult{Pieces: catalog.Catalog{
		{ID: "orders:a", Feature: "orders", Uses: relations[:300], UsedBy: relations[300:]},
		{ID: "orders:b", Feature: "orders"},
	}}
	d.catalogVersion = "fixture"
	d.stampRead = time.Now()
	var err error
	d.stamp, err = d.snapshot(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []func(string) (piecesOutput, error){
		func(cursor string) (piecesOutput, error) {
			return d.find(ctx, findInput{Query: "orders", Limit: 1, Cursor: cursor})
		},
		func(cursor string) (piecesOutput, error) {
			return d.feature(ctx, featureInput{Feature: "orders", Limit: 1, Cursor: cursor})
		},
	} {
		first, err := tool("")
		if err != nil || len(first.Pieces) != 1 || first.NextCursor == "" {
			t.Fatalf("expected first page and next cursor, got %v", err)
		}
		piece := first.Pieces[0]
		if !piece.Truncated || piece.RelationCursor == "" || piece.ID != "orders:a" {
			t.Fatalf("expected truncated piece, got %v", piece.ID)
		}
		var ids []string
		add := func(p pieceOutput) {
			for _, rel := range append(p.Uses, p.UsedBy...) {
				ids = append(ids, rel.ID)
			}
		}
		add(piece)
		for cursor := piece.RelationCursor; cursor != ""; {
			page, err := tool(cursor)
			if err != nil || len(page.Pieces) != 1 {
				t.Fatalf("relation page %s: %v", cursor, err)
			}
			if _, size := response(ctx, page); size > maxResult {
				t.Fatalf("oversized relation page: %d", size)
			}
			piece = page.Pieces[0]
			add(piece)
			if piece.RelationCursor == cursor {
				t.Fatal("relation cursor failed to advance")
			}
			cursor = piece.RelationCursor
		}
		if len(ids) != len(relations) {
			t.Fatalf("received %d of %d relations", len(ids), len(relations))
		}
		for i, id := range ids {
			if id != relations[i].ID {
				t.Fatalf("relationship %d: %s", i, id)
			}
		}
		if err := d.root.WriteFile("unrelated.json", []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := d.root.Chmod("unrelated.json", 0); err != nil {
			t.Fatal(err)
		}
		second, err := tool(first.NextCursor)
		if err := d.root.Remove("unrelated.json"); err != nil {
			t.Fatal(err)
		}
		if err != nil || len(second.Pieces) != 1 || second.Pieces[0].ID != "orders:b" || second.More {
			t.Fatalf("expected final page, got %+v, %v", second, err)
		}
		if _, err := d.find(ctx, findInput{Query: "b", Cursor: first.Pieces[0].RelationCursor}); err == nil {
			t.Fatal("accepted a relation cursor for another query")
		}
		version := d.catalogVersion
		d.catalogVersion = "reloaded"
		for _, cursor := range []string{first.NextCursor, first.Pieces[0].RelationCursor} {
			if _, err := tool(cursor); err == nil || !strings.Contains(err.Error(), "start again without a cursor") {
				t.Fatalf("accepted a cursor from the previous catalog: %v", err)
			}
		}
		d.catalogVersion = version
	}
}

func TestCatalogMetadataAndFailedLoad(t *testing.T) {
	d := testModule(t)
	ctx := context.Background()
	stamp, err := d.snapshot(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), filepath.Join(d.dir, "unrelated.json")); err != nil {
		t.Fatal(err)
	}
	if err := d.unchanged(ctx, stamp, true); err != nil {
		t.Fatal(err)
	}
	d.stamp = stamp
	failure := errors.New("cached load failure")
	d.catalogErr = failure
	if err := d.refresh(ctx); err != failure {
		t.Fatalf("cached failure ignored: %v", err)
	}
	if err := d.root.WriteFile("newman.yaml", []byte("rules: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := d.unchanged(ctx, stamp, true); err == nil {
		t.Fatal("configuration change ignored")
	}
	if err := d.refresh(ctx); errors.Is(err, failure) {
		t.Fatal("configuration change did not discard the failed load")
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := d.snapshot(ctx, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("uncancellable walk: %v", err)
	}
}

func TestLargeResponseFragments(t *testing.T) {
	ctx := context.WithValue(context.Background(), responseIDSize{}, 9000)
	out := routeOutput{}
	out.Piece = &catalog.Piece{ID: "test", Doc: strings.Repeat(`"\`, 80000)}
	want, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var all []byte
	for cursor := ""; ; {
		part, err := fragmentResponse(ctx, out, cursor, "catalog")
		if err != nil || part == nil {
			t.Fatalf("fragment %q: %v", cursor, err)
		}
		if _, size := response(ctx, routeOutput{Fragment: part}); size > maxResult {
			t.Fatalf("oversized fragment: %d", size)
		}
		all = append(all, part.JSONFragment...)
		if part.NextCursor == "" {
			break
		}
		if _, err := fragmentResponse(ctx, out, part.NextCursor, "reloaded"); err == nil {
			t.Fatal("accepted a route fragment cursor from a previous catalog")
		}
		cursor = part.NextCursor
	}
	if !bytes.Equal(all, want) {
		t.Fatal("fragments did not reconstruct the result")
	}
}

func TestCatalogFingerprintTracksRacyFilesAndReplacements(t *testing.T) {
	d := testModule(t)
	ctx := context.Background()
	const path = "source.go"
	if err := d.root.WriteFile(path, []byte("package a"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := d.root.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	d.stampRead = info.ModTime()
	stamp, err := d.snapshot(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if stamp[path] == metadataDigest(path, info) {
		t.Fatal("racy file fingerprint omits content")
	}

	d.stampRead = time.Now().Add(time.Hour)
	stamp, err = d.snapshot(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	_, _, available := fileIdentity(info)
	if available && stamp[path] != metadataDigest(path, info) {
		t.Fatal("old file should use metadata alone")
	}
	edit := func(name string) {
		t.Helper()
		if err := d.root.WriteFile(name, []byte("package b"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := d.root.Chtimes(name, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
	}
	edit(path)
	if err := d.unchanged(ctx, stamp, true); err == nil {
		t.Fatal("same-size edit with restored mtime did not invalidate the catalog")
	}
	if !available {
		return
	}
	edit("replacement")
	if err := d.root.Rename("replacement", path); err != nil {
		t.Fatal(err)
	}
	if err := d.unchanged(ctx, stamp, true); err == nil {
		t.Fatal("replacement with the same size and mtime did not invalidate the catalog")
	}
}

func TestNewRejectsUnissuedRevision(t *testing.T) {
	d := testModule(t)
	ctx := context.Background()
	files, err := d.snapshot(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	req := project.NewRequest{Kind: "feature", Feature: "orders"}
	data, err := json.Marshal(struct {
		Request project.NewRequest
		Files   map[string][32]byte
	}{req, files})
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	otherKey := revisionKey
	otherKey[0] ^= 1
	for _, token := range []string{hex.EncodeToString(digest[:]), scaffoldRevision(otherKey, data)} {
		got, err := d.new(ctx, newInput{Kind: req.Kind, Feature: req.Feature, Apply: true, Revision: token})
		if err == nil || got.Applied || !strings.Contains(err.Error(), "request a new preview") {
			t.Fatalf("accepted an unissued revision: %+v, %v", got, err)
		}
		if err := d.unchanged(ctx, files, false); err != nil {
			t.Fatal(err)
		}
	}
}
