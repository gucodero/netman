package mcpbin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandDirectoryParents(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("invalid module file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const target = "nested/commands/mcp"
	if _, err := commandDir(root, target, existingCommand); !os.IsNotExist(err) {
		t.Fatalf("generation accepted a missing command: %v", err)
	}
	if err := InitOwn(t.Context(), root, target); err == nil || !strings.Contains(err.Error(), "go get ./"+target) {
		t.Fatalf("init did not reach dependency preparation: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "nested")); !os.IsNotExist(err) {
		t.Fatalf("failed init did not remove the scaffold and its parents: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, target, "main.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if dir, err := commandDir(root, target, existingCommand); err != nil || dir != filepath.Join(root, target) {
		t.Fatalf("resolved %q: %v", dir, err)
	}
	if err := InitOwn(t.Context(), root, target); err == nil {
		t.Fatal("scaffold accepted an occupied directory")
	}
	if err := InitOwn(t.Context(), root, filepath.Join(t.TempDir(), "outside")); err == nil {
		t.Fatal("scaffold accepted a destination outside the module")
	}
	nested := filepath.Join(root, "nested", "go.mod")
	if err := os.WriteFile(nested, []byte("module example.com/nested\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InitOwn(t.Context(), root, "nested/another/mcp"); err == nil {
		t.Fatal("scaffold accepted a destination in another Go module")
	}
}
