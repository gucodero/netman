package project

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/pipeline"
)

func TestScaffoldRepositoryFormat(t *testing.T) {
	dir := t.TempDir()
	w := written{}
	if err := w.create(dir, filepath.Join(dir, "internal/orders/domain/doc.go"), []byte("package domain\n")); err != nil {
		t.Fatal(err)
	}
	files, err := scaffold(dir, "example.com/app", NewRequest{
		Kind: "repository", Feature: "orders", Name: "Stock", Sources: []string{"postgres", "http"},
	}, []string{filepath.Join(dir, "internal/orders/domain/doc.go")})
	if err != nil {
		t.Fatal(err)
	}
	const want = `package data

import (
	"context"
	"errors"

	"example.com/app/internal/orders/data/datasource"
	"example.com/app/internal/orders/domain"
)

// StockRepository reads from its configured sources.
//
//newman:bind domain.StockRepository
type StockRepository struct {
	postgres *datasource.StockPostgresDataSource
	http     *datasource.StockHTTPDataSource
}

// Find looks up the given ID in the configured sources.
func (r *StockRepository) Find(ctx context.Context, id string) (domain.Stock, error) {
	value, err := r.postgres.Find(ctx, id)
	if !errors.Is(err, domain.ErrNotFound) {
		return value, err
	}
	return r.http.Find(ctx, id)
}
`
	for _, file := range files {
		if filepath.ToSlash(file.path) == "internal/orders/data/stock_repository.go" {
			if string(file.src) != want {
				t.Fatalf("repository formatting:\n%s\nwant:\n%s", file.src, want)
			}
			return
		}
	}
	t.Fatal("repository was not scaffolded")
}

// Make a competing writer occupy a destination after planning, before the
// scaffold starts. Neither the competing file nor its siblings may be changed.
func TestNewRejectsLateCollision(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOWORK", "off")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const other = "package domain\n// competing writer\n"
	domain := filepath.Join(dir, "internal", "orders", "domain")
	file := filepath.Join(domain, "doc.go")
	request := NewRequest{Kind: "feature", Feature: "orders"}
	err := NewGuarded(context.Background(), dir, request, false, io.Discard, io.Discard, nil, NewGuards{Before: func(_ string) error {
		if err := os.MkdirAll(domain, 0o755); err != nil {
			return err
		}
		return os.WriteFile(file, []byte(other), 0o644)
	}})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected a collision, got %v", err)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != other {
		t.Fatalf("competing file changed: %q, %v", got, err)
	}
	if entries, err := os.ReadDir(filepath.Dir(domain)); err != nil || len(entries) != 1 {
		t.Fatalf("scaffold changed the feature: %v, %v", entries, err)
	}
}

func TestGeneratedRollback(t *testing.T) {
	for _, replaceScaffold := range []bool{false, true} {
		t.Run(fmt.Sprintf("concurrent-scaffold-%t", replaceScaffold), func(t *testing.T) {
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			write := func(name, contents string) {
				t.Helper()
				if err := root.WriteFile(name, []byte(contents), 0o640); err != nil {
					t.Fatal(err)
				}
			}
			read := func(name string) pipeline.FileState {
				t.Helper()
				state, err := pipeline.ReadLocal(root, name)
				if err != nil {
					t.Fatal(err)
				}
				return state
			}
			for name, contents := range map[string]string{
				"newman.yaml": "original yaml", "first_gen.go": "old first",
				"stale_gen.go": "old stale", "last_gen.go": "old last",
			} {
				write(name, contents)
			}
			txn := &pipeline.FileTransaction{Root: root}
			if err := txn.Set("scaffold.go", pipeline.FileState{}, []byte("scaffold"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := txn.Set("newman.yaml", read("newman.yaml"), []byte("new yaml"), 0o640); err != nil {
				t.Fatal(err)
			}
			files := []gen.File{
				{Path: filepath.Join(dir, "first_gen.go"), Source: []byte("new first")},
				{Path: filepath.Join(dir, "stale_gen.go")},
				{Path: filepath.Join(dir, "last_gen.go"), Source: []byte("new last")},
			}
			count, err := applyGenerated(txn, files, func() error {
				write("last_gen.go", "competing last")
				return nil
			})
			if count != 2 || err == nil || !strings.Contains(err.Error(), "changed during") {
				t.Fatalf("wanted a failure after two writes, got %d, %v", count, err)
			}
			if replaceScaffold {
				// Even identical contents at this path belong to the other writer.
				write("replacement.go", "scaffold")
				if err := root.Rename("replacement.go", "scaffold.go"); err != nil {
					t.Fatal(err)
				}
			}
			rollback := txn.Rollback(err)
			var incomplete *pipeline.RollbackError
			if replaceScaffold {
				want := []pipeline.RemainingChange{{File: "scaffold.go", Status: "changed-concurrently"}}
				if !errors.As(rollback, &incomplete) || !reflect.DeepEqual(incomplete.Remaining, want) || string(read("scaffold.go").Data) != "scaffold" {
					t.Fatalf("expected preserved replacement and structured status: %v", rollback)
				}
			} else if rollback != err || read("scaffold.go").Info != nil {
				t.Fatalf("scaffold survived rollback: %v", rollback)
			}
			for name, want := range map[string]string{
				"newman.yaml": "original yaml", "first_gen.go": "old first",
				"stale_gen.go": "old stale", "last_gen.go": "competing last",
			} {
				got := read(name)
				if string(got.Data) != want || got.Info.Mode().Perm() != 0o640 {
					t.Errorf("%s after rollback: %+v", name, got)
				}
			}
		})
	}
}

func TestGeneratedRejectsLinks(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const name = "netman_gen.go"
	if err := os.WriteFile(filepath.Join(outside, name), []byte("original"), 0o640); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ link, target, path string }{
		{"linked", outside, filepath.Join("linked", name)},
		{name, filepath.Join(outside, name), name},
		{"inside", ".", filepath.Join("inside", name)},
	} {
		if err := os.Symlink(test.target, filepath.Join(dir, test.link)); err != nil {
			t.Fatal(err)
		}
		txn := &pipeline.FileTransaction{Root: root}
		if _, err := applyGenerated(txn, []gen.File{{Path: filepath.Join(dir, test.path), Source: []byte("overwritten")}}, func() error { return nil }); err == nil {
			t.Errorf("accepted generated destination through %s", test.link)
		}
	}
	if data, err := os.ReadFile(filepath.Join(outside, name)); err != nil || string(data) != "original" {
		t.Fatalf("external file changed: %q, %v", data, err)
	}
}

func TestGeneratedRestorePermissionFailure(t *testing.T) {
	if os.Geteuid() <= 0 {
		t.Skip("requires Unix directory permissions")
	}
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const deleted = "pkg/stale_gen.go"
	parent := filepath.Join(dir, "pkg")
	if err := os.Mkdir(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(deleted, []byte("original"), 0o640); err != nil {
		t.Fatal(err)
	}
	old, err := pipeline.ReadLocal(root, deleted)
	if err != nil {
		t.Fatal(err)
	}
	txn := &pipeline.FileTransaction{Root: root}
	if err := txn.Set("scaffold.go", pipeline.FileState{}, []byte("scaffold"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := txn.Set(deleted, old, nil, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(parent, 0o755)
	cause := errors.New("application failed")
	var partial *pipeline.RollbackError
	err = txn.Rollback(cause)
	want := []pipeline.RemainingChange{{File: deleted, Status: "restore-failed"}}
	if !errors.Is(err, cause) || !errors.As(err, &partial) || !reflect.DeepEqual(partial.Remaining, want) {
		t.Fatalf("expected one remaining deletion: %v", err)
	}
	for _, name := range []string{deleted, "scaffold.go"} {
		if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: expected an absent path, got %v", name, err)
		}
	}
}
