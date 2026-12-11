package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/testmod"
)

func TestOwnMCPInit(t *testing.T) {
	if testing.Short() {
		t.Skip("resolves the scaffold's module dependencies")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir) // Starts without MCP requirements or go.sum.
	const target = "./commands/mcp"
	if code, _, err := netman(dir, "mcp", "init", target); code != 0 {
		t.Fatalf("init: %d %s", code, err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "list", "-mod=readonly", "-deps", target)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("scaffold dependencies are incomplete: %v\n%s", err, out)
	}
	main := filepath.Join(dir, target, "main.go")
	src, err := os.ReadFile(main)
	if err != nil || !bytes.Contains(src, []byte("netman.RunMCP()")) || !bytes.Contains(src, []byte("mcp generate .")) {
		t.Fatalf("entry point: %s, %v", src, err)
	}
	if code, _, err := netman(dir, "mcp", "init", target); code != 1 || !strings.Contains(err, "must be empty") {
		t.Fatalf("init in an occupied directory: %d %s", code, err)
	}
	if now, err := os.ReadFile(main); err != nil || !bytes.Equal(now, src) {
		t.Fatalf("init changed the entry point: %v", err)
	}
}
