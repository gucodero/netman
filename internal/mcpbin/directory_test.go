package mcpbin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCommandDirectoryParents(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const target = "nested/commands/mcp"
	if _, err := commandDir(root, target, newCommand); !os.IsNotExist(err) {
		t.Fatalf("B accepted missing parents: %v", err)
	}
	if _, err := commandDir(root, target, existingCommand); !os.IsNotExist(err) {
		t.Fatalf("generation accepted a missing command: %v", err)
	}
	if err := InitOwn(root, target); err != nil {
		t.Fatal(err)
	}
	if dir, err := commandDir(root, target, existingCommand); err != nil || dir != filepath.Join(root, target) {
		t.Fatalf("resolved %q: %v", dir, err)
	}
	if err := InitOwn(root, target); err == nil {
		t.Fatal("scaffold accepted an occupied directory")
	}
	if err := InitOwn(root, filepath.Join(t.TempDir(), "outside")); err == nil {
		t.Fatal("scaffold accepted a destination outside the module")
	}
	nested := filepath.Join(root, "nested", "go.mod")
	if err := os.WriteFile(nested, []byte("module example.com/nested\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InitOwn(root, "nested/another/mcp"); err == nil {
		t.Fatal("scaffold accepted a destination in another Go module")
	}
}
