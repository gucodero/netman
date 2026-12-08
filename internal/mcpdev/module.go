package mcpdev

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gucodero/netman/internal/pipeline"
)

func moduleDir(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	for {
		if info, err := os.Lstat(filepath.Join(dir, "go.mod")); err == nil {
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("%s/go.mod must be a regular file", dir)
			}
			return dir, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod found; select an application module with -C")
		}
		dir = parent
	}
}

// snapshot uses contents for writes and metadata plus racy contents for catalog invalidation.
// The content walk includes assets used by go:embed and non-Go outputs.
func (d *development) snapshot(ctx context.Context, metadata bool) (map[string][32]byte, error) {
	opened, err := d.root.Stat(".")
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(d.dir)
	if err != nil {
		return nil, err
	}
	current, err := os.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if resolved != d.dir || !os.SameFile(opened, current) {
		return nil, errors.New("module directory changed; restart the development server")
	}
	files := make(map[string][32]byte)
	err = fs.WalkDir(d.root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Name() == ".git" {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if metadata && name != "." {
				if _, err := d.root.Lstat(filepath.FromSlash(name + "/go.mod")); err == nil {
					return fs.SkipDir
				} else if !errors.Is(err, fs.ErrNotExist) {
					return err
				}
			}
			return nil
		}
		config := name == "go.mod" || name == "go.sum" || name == "newman.yaml" || name == "vendor/modules.txt"
		goFile := strings.HasSuffix(name, ".go") && !ignoredGoName(entry.Name())
		if metadata && !config && !goFile {
			return nil
		}
		input := filepath.FromSlash(name)
		if entry.Type()&fs.ModeSymlink != 0 {
			if !metadata {
				// The target of a direct Go input has to be covered by the
				// content walk. Go resolves dependencies separately.
				if config || goFile {
					if _, err := d.resolve(input); err != nil {
						return err
					}
				}
				link, err := d.root.Readlink(input)
				if err != nil {
					return err
				}
				files[input] = sha256.Sum256([]byte("link\x00" + link))
				return nil
			}
			target, err := d.resolve(input)
			if err != nil {
				// A .go name can still be ignored by the build. Leave the
				// decision about diagnosing it to the Go loader.
				info, err := entry.Info()
				if err != nil {
					return err
				}
				files[input] = metadataDigest(input, info)
				return nil
			}
			input = target
		}
		info, err := d.root.Stat(input)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			if !metadata {
				return nil
			}
			return fmt.Errorf("%s must resolve to a regular file", name)
		}
		key := filepath.FromSlash(name)
		hash := sha256.New()
		if metadata {
			stamp := metadataDigest(input, info)
			_, _ = hash.Write(stamp[:])
			_, ctime, available := fileIdentity(info)
			// Use a conservative two-second tick (FAT mtime granularity).
			// Keep the same cutoff until a new catalog is loaded so racy
			// fingerprints remain comparable across requests.
			cutoff := d.stampRead.Add(-2 * time.Second)
			if available && info.ModTime().Before(cutoff) && ctime < cutoff.UnixNano() {
				files[key] = stamp
				return nil
			}
		}
		file, err := d.root.Open(input)
		if err != nil {
			return err
		}
		defer file.Close()
		_, _ = io.WriteString(hash, "file\x00")
		_, err = io.Copy(hash, contextReader{ctx, file})
		files[key] = [32]byte(hash.Sum(nil))
		return err
	})
	return files, err
}

func ignoredGoName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

func metadataDigest(path string, info fs.FileInfo) [32]byte {
	inode, ctime, _ := fileIdentity(info)
	return sha256.Sum256(fmt.Appendf(nil, "%q %d %d %d %d %d", path, info.Mode(),
		info.Size(), info.ModTime().UnixNano(), inode, ctime))
}

func sourceDigest(src []byte) [32]byte {
	hash := sha256.New()
	_, _ = io.WriteString(hash, "file\x00")
	_, _ = hash.Write(src)
	return [32]byte(hash.Sum(nil))
}

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

// resolve returns the target as a name relative to the opened module root.
func (d *development) resolve(name string) (string, error) {
	path, err := filepath.EvalSymlinks(filepath.Join(d.dir, name))
	if err != nil {
		return "", fmt.Errorf("cannot resolve %s inside the module: %w", name, err)
	}
	rel, err := filepath.Rel(d.dir, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("cannot resolve %s inside the module; target is outside", name)
	}
	return rel, nil
}

func (d *development) refresh(ctx context.Context) error {
	if d.stamp == nil {
		d.stampRead = time.Now()
	}
	stamp, err := d.snapshot(ctx, true)
	if err != nil {
		return err
	}
	if maps.Equal(d.stamp, stamp) && d.stamp != nil {
		return d.catalogErr
	}
	if d.stamp != nil {
		d.stampRead = time.Now()
		stamp, err = d.snapshot(ctx, true)
		if err != nil {
			d.stamp = nil
			return err
		}
	}
	d.catalogVersion = rand.Text()
	d.catalog, d.program, d.programErr = nil, nil, nil
	result, err := pipeline.BuildCatalog(ctx, pipeline.Config{Dir: d.dir, Patterns: []string{"./..."}})
	if ctx.Err() != nil {
		d.stamp = nil
		return ctx.Err()
	}
	if err == nil {
		switch {
		case result.Diagnostics.HasErrors():
			err = errors.New(result.Diagnostics.Format(d.dir))
		case result.Root != d.dir:
			err = fmt.Errorf("analysis resolved module %q, expected %q", result.Root, d.dir)
		}
	}
	if checkErr := d.unchanged(ctx, stamp, true); checkErr != nil {
		d.stamp = nil
		return checkErr
	}
	d.stamp, d.catalogErr = stamp, err
	if err == nil {
		d.catalog = result
	}
	return err
}

func (d *development) unchanged(ctx context.Context, before map[string][32]byte, metadata bool) error {
	after, err := d.snapshot(ctx, metadata)
	if err != nil {
		return err
	}
	if !maps.Equal(after, before) {
		return errors.New("module changed during the operation; request a new preview with the current files")
	}
	return nil
}
