//go:build unix

package project

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestNewUsesUmask(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A non-parallel test avoids changing the umask of other tests.
	old := syscall.Umask(0o002)
	defer syscall.Umask(old)
	if err := NewGuarded(context.Background(), dir, NewRequest{Kind: "feature", Feature: "orders"},
		false, io.Discard, io.Discard, nil, NewGuards{}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "internal/orders/domain/doc.go"))
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o664 {
		t.Fatalf("scaffold mode = %04o, want 0664", mode)
	}
}
