//go:build unix

package pipeline

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestRollbackWithUnreadableScaffold(t *testing.T) {
	for _, edited := range []bool{false, true} {
		name := "intact"
		if edited {
			name = "edited"
		}
		t.Run(name, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			txn := FileTransaction{Root: root}
			const path = "scaffold.go"
			// Keep owner write access and mask all read bits.
			old := syscall.Umask(0o477)
			err = txn.Create(path, []byte("package scaffold\n"))
			syscall.Umask(old)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := root.ReadFile(path); err == nil && os.Geteuid() == 0 {
				t.Skip("root can reopen unreadable files")
			} else if !errors.Is(err, fs.ErrPermission) {
				t.Fatalf("expected permission denied reopening the scaffold: %v", err)
			}

			cause := errors.New("scaffold verification failed")
			if edited {
				info, err := root.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				mtime := info.ModTime().Add(time.Minute)
				if err := root.Chtimes(path, mtime, mtime); err != nil {
					t.Fatal(err)
				}
				var partial *RollbackError
				err = txn.Rollback(cause)
				if !errors.As(err, &partial) || len(partial.Remaining) != 1 ||
					partial.Remaining[0] != (RemainingChange{path, "changed-concurrently"}) {
					t.Fatalf("expected the edited file in remaining, got %v", err)
				}
			} else if err := txn.Rollback(cause); err != cause {
				t.Fatalf("rollback left changes: %v", err)
			}
			entries, err := fs.ReadDir(root.FS(), ".")
			if err != nil {
				t.Fatal(err)
			}
			if edited {
				if len(entries) != 1 || entries[0].Name() != path {
					t.Fatalf("expected only the edited file, got %v", entries)
				}
			} else if len(entries) != 0 {
				t.Fatalf("expected a clean module, got %v", entries)
			}
		})
	}
}
