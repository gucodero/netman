package mcpbin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/pipeline"
	"github.com/gucodero/netman/internal/project"
)

func InitOwn(cwd, target string) (err error) {
	dir, err := commandDir(cwd, target, newCommandWithParents)
	if err != nil {
		return err
	}
	root, err := moduleRoot(dir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return err
	}
	handle, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer handle.Close()
	tx := pipeline.FileTransaction{Root: handle}
	defer func() {
		if err != nil {
			err = tx.Rollback(err)
		}
	}()
	if err := tx.MakeParents(filepath.Join(rel, "main.go")); err != nil {
		return err
	}
	entries, err := fs.ReadDir(handle.FS(), rel)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("%s must be empty", dir)
	}
	for _, name := range []string{"main.go", "mcp.go"} {
		data, err := project.MCPSource(name)
		if err != nil {
			return err
		}
		if err := tx.Create(filepath.Join(rel, name), data); err != nil {
			return err
		}
	}
	return nil
}

func GenerateOwn(ctx context.Context, cwd, target string, check, inspect bool, stdout, stderr io.Writer) error {
	dir, err := commandDir(cwd, target, existingCommand)
	if err != nil {
		return err
	}
	for _, name := range []string{outputFile, manifestFile} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return errors.New("existing remote MCP command: add -remote to its //go:generate directive and run netman mcp generate -remote")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	root, err := moduleRoot(dir)
	if err != nil {
		return err
	}
	res, data, err := gen.OwnMCP(ctx, root, dir)
	if err != nil {
		return err
	}
	if !res.OK() {
		return fmt.Errorf("generating the MCP command:\n%s", res.Diagnostics.Format(root))
	}
	fmt.Fprint(stderr, res.Diagnostics.Format(root))
	if inspect {
		_, err := stdout.Write(data)
		return err
	}
	if !check {
		if err := gen.CheckAPIPeer(ctx, root, res); err != nil {
			return err
		}
		return res.Write()
	}
	statuses, err := res.Check()
	if err != nil {
		return err
	}
	var drift []error
	for _, item := range statuses {
		if item.Status != gen.UpToDate {
			drift = append(drift, fmt.Errorf("%s is %s; run netman mcp generate", item.Path, item.Status))
		}
	}
	return errors.Join(drift...)
}

// CheckOwnPeers checks the API plan against the module's own MCP commands.
func CheckOwnPeers(ctx context.Context, cwd string, api *gen.Result) error {
	dir, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return err
	}
	root, err := moduleRoot(dir)
	if err != nil {
		return err
	}
	return gen.CheckOwnMCPPeers(ctx, root, api)
}
