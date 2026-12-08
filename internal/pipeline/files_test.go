package pipeline

import (
	"errors"
	"os"
	"testing"
)

func TestQuarantineChecksContentBeforeRemovingOrRestoring(t *testing.T) {
	for _, name := range []string{"scaffold.go", "newman.yaml", ".netman-stage"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if err := root.WriteFile(name, []byte("ours"), 0o644); err != nil {
				t.Fatal(err)
			}
			expected, err := ReadLocal(root, name)
			if err != nil {
				t.Fatal(err)
			}
			if err := root.WriteFile(name, []byte("edit"), 0); err != nil {
				t.Fatal(err)
			}
			if err := root.Chtimes(name, expected.Info.ModTime(), expected.Info.ModTime()); err != nil {
				t.Fatal(err)
			}
			applied, err := quarantineLocal(root, name, localVerifier(root, expected, nil), func() error {
				t.Error("attempted to install over a concurrent edit")
				return nil
			})
			if applied || !errors.Is(err, errFileChanged) {
				t.Fatalf("expected quarantine to reject edited bytes, got %t, %v", applied, err)
			}
			actual, err := ReadLocal(root, name)
			if err != nil || string(actual.Data) != "edit" || !os.SameFile(actual.Info, expected.Info) {
				t.Fatalf("expected the edited inode back at its original name, got %v, %v", actual, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("quarantine entry left behind: %v, %v", entries, err)
			}
		})
	}
}

func TestQuarantinePreservesNewDestination(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("dest", []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	original, err := ReadLocal(root, "dest")
	if err != nil {
		t.Fatal(err)
	}
	applied, err := quarantineLocal(root, "dest", localVerifier(root, original, nil), func() error {
		file, err := root.OpenFile("dest", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, err = file.WriteString("competing")
		return errors.Join(err, file.Close(), os.ErrExist)
	})
	var partial *RollbackError
	if applied || !errors.As(err, &partial) || len(partial.Remaining) != 1 {
		t.Fatalf("expected a recoverable quarantine entry, got %t, %v", applied, err)
	}
	for path, want := range map[string]string{"dest": "competing", partial.Remaining[0].File: "original"} {
		if got, err := root.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s: got %q, %v", path, got, err)
		}
	}
}
