// Package mcpbin scaffolds and generates a project's MCP command.
package mcpbin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type commandDirectoryMode int

const (
	existingCommand commandDirectoryMode = iota
	newCommandWithParents
)

func commandDir(cwd, target string, mode commandDirectoryMode) (string, error) {
	cwd, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", err
	}
	root, err := moduleRoot(cwd)
	if err != nil {
		return "", err
	}
	dir := target
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cwd, dir)
	}
	dir = filepath.Clean(dir)
	parent := dir
	if mode != existingCommand {
		parent = filepath.Dir(dir)
	}
	resolved, err := filepath.EvalSymlinks(parent)
	if mode == newCommandWithParents {
		for errors.Is(err, os.ErrNotExist) {
			parent = filepath.Dir(parent)
			resolved, err = filepath.EvalSymlinks(parent)
		}
	}
	if err != nil {
		return "", err
	}
	if mode == newCommandWithParents && parent != resolved {
		return "", fmt.Errorf("%s must be a directory without symbolic links", parent)
	}
	suffix, err := filepath.Rel(parent, dir)
	if err != nil {
		return "", err
	}
	dir = filepath.Join(resolved, suffix)
	module, err := moduleRoot(dir)
	rel, relErr := filepath.Rel(root, dir)
	if err != nil || module != root || relErr != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", errors.New("mcp command must be in a subdirectory of the current Go module")
	}

	return dir, nil
}

func moduleRoot(dir string) (string, error) {
	for {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod found")
		}
		dir = parent
	}
}
