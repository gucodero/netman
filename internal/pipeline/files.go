package pipeline

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/gucodero/netman/internal/analysis"
)

func MCPOwner(path string) func([]byte) bool {
	switch filepath.Base(path) {
	case analysis.MCPManifest:
		return OwnsMCPManifest
	case analysis.MCPFilename:
		return func(src []byte) bool { return bytes.HasPrefix(src, []byte(analysis.Header+"\n")) }
	}
	return nil
}

// LocalPath checks every component of a write destination without following links.
func LocalPath(root *os.Root, path string) (string, error) {
	name, err := filepath.Rel(root.Name(), path)
	if err != nil || !filepath.IsLocal(name) || name == "." {
		return "", fmt.Errorf("generated path %q is outside the module", path)
	}
	return name, validatePath(root, name)
}

func validatePath(root *os.Root, name string) error {
	if err := validateParents(root, name); err != nil {
		return err
	}
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file without symbolic links", name)
	}
	return nil
}

func validateParents(root *os.Root, name string) error {
	if !filepath.IsLocal(name) || name == "." {
		return fmt.Errorf("%q must be a path relative to the module", name)
	}
	for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
		info, err := root.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%s must be a directory without symbolic links", dir)
		}
	}
	return nil
}

type FileState struct {
	Data []byte
	Info fs.FileInfo
}

func ReadLocal(root *os.Root, name string) (FileState, error) {
	if err := validateParents(root, name); err != nil {
		return FileState{}, err
	}
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return FileState{}, nil
	}
	if err != nil {
		return FileState{}, err
	}
	if !info.Mode().IsRegular() {
		return FileState{}, fmt.Errorf("%s must be a regular file", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return FileState{}, err
	}
	defer file.Close()
	return readOpened(name, info, file)
}

func readOpened(name string, info fs.FileInfo, file *os.File) (FileState, error) {
	opened, err := file.Stat()
	if err != nil {
		return FileState{}, err
	}
	if !sameFileStamp(info, opened) {
		return FileState{}, fmt.Errorf("%s %w", name, errFileChanged)
	}
	data, err := io.ReadAll(io.NewSectionReader(file, 0, math.MaxInt64))
	if err != nil {
		return FileState{}, err
	}
	after, err := file.Stat()
	if err != nil {
		return FileState{}, err
	}
	if !sameFileStamp(opened, after) {
		return FileState{}, fmt.Errorf("%s %w", name, errFileChanged)
	}
	return FileState{Data: data, Info: after}, nil
}

func FileStatus(source, current []byte, exists bool) string {
	switch {
	case source == nil && exists:
		return "stale"
	case source != nil && !exists:
		return "missing"
	case !bytes.Equal(source, current):
		return "out-of-date"
	default:
		return "up-to-date"
	}
}

type fileChange struct {
	name          string
	before, after FileState
	hash          [sha256.Size]byte
}

type RemainingChange struct {
	File   string `json:"file"`
	Status string `json:"status"`
}

type RollbackError struct {
	Cause     error
	Remaining []RemainingChange
}

func (e *RollbackError) Error() string {
	return fmt.Sprintf("%v; rollback incomplete (%d paths)", e.Cause, len(e.Remaining))
}
func (e *RollbackError) Unwrap() error { return e.Cause }

type FileTransaction struct {
	Root    *os.Root
	changes []fileChange
	dirs    []fileChange
}

func (t *FileTransaction) MakeParents(name string) error {
	if !filepath.IsLocal(name) {
		return fmt.Errorf("%q must be a path relative to the module", name)
	}
	dir := filepath.Dir(name)
	if dir == "." {
		return nil
	}
	if err := t.MakeParents(dir); err != nil {
		return err
	}
	info, err := t.Root.Lstat(dir)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s must be a directory without symbolic links", dir)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := t.Root.Mkdir(dir, 0o755); err != nil {
		return err
	}
	info, err = t.Root.Lstat(dir)
	t.dirs = append(t.dirs, fileChange{name: dir, after: FileState{Info: info}})
	return err
}

// Create uses the caller's umask for new scaffold files.
func (t *FileTransaction) Create(name string, data []byte) error {
	return t.set(name, FileState{}, data, 0o666, true)
}

func (t *FileTransaction) Set(name string, before FileState, data []byte, mode fs.FileMode) error {
	return t.set(name, before, data, mode, false)
}

func (t *FileTransaction) set(name string, before FileState, data []byte, mode fs.FileMode, useUmask bool) error {
	after, applied, err := replaceLocal(t.Root, name, before, data, mode, useUmask, localVerifier(t.Root, before, nil))
	if applied {
		t.changes = append(t.changes, fileChange{name: name, before: before, after: FileState{Info: after.Info}, hash: sha256.Sum256(after.Data)})
	}
	return err
}

func sameState(a, b FileState) bool {
	if a.Info == nil || b.Info == nil {
		return a.Info == nil && b.Info == nil
	}
	return sameFileStamp(a.Info, b.Info) && bytes.Equal(a.Data, b.Data)
}

func sameFileStamp(a, b fs.FileInfo) bool {
	return os.SameFile(a, b) && a.Mode() == b.Mode() && a.Size() == b.Size() &&
		a.ModTime().Equal(b.ModTime())
}

func verifyState(name string, expected FileState, read func(string) (FileState, error)) error {
	current, err := read(name)
	if err != nil || !sameState(current, expected) {
		return errors.Join(errFileChanged, err)
	}
	return nil
}

func localVerifier(root *os.Root, expected FileState, hash *[sha256.Size]byte) func(string) error {
	return func(name string) error {
		if hash == nil {
			return verifyState(name, expected, func(path string) (FileState, error) {
				return ReadLocal(root, path)
			})
		}
		current, err := ReadLocal(root, name)
		if errors.Is(err, fs.ErrPermission) {
			// The umask can deny reopening an inode we just created.
			// Compare the quarantined entry without following links.
			current.Info, err = root.Lstat(name)
			if err == nil && current.Info.Mode().IsRegular() && sameFileStamp(current.Info, expected.Info) {
				return nil
			}
		} else if err == nil && current.Info != nil && sameFileStamp(current.Info, expected.Info) &&
			sha256.Sum256(current.Data) == *hash {
			return nil
		}
		return errors.Join(errFileChanged, err)
	}
}

var errFileChanged = errors.New("changed during the operation; request a new preview")

// Move the destination before checking it, so a replacement at its old name
// cannot be removed. An open descriptor could still modify the quarantined
// inode between verification and removal. The random sibling name keeps this
// window limited to writers that already opened the file or find that name.
// This protects editors saving at the destination path without requiring
// file locks that unrelated processes would have to honor.
func quarantineLocal(root *os.Root, name string, verify func(string) error, commit func() error) (applied bool, err error) {
	if err := validateParents(root, name); err != nil {
		return false, err
	}
	quarantine := filepath.Join(filepath.Dir(name), ".netman-"+rand.Text())
	if err := root.Rename(name, quarantine); err != nil {
		return false, err
	}
	report := func(path, status string, cause error) error {
		return &RollbackError{Cause: cause, Remaining: []RemainingChange{{filepath.ToSlash(path), status}}}
	}
	defer func() {
		if !applied {
			// Link restores the original entry without replacing a new file
			// that appeared at the destination during verification.
			if restoreErr := root.Link(quarantine, name); restoreErr != nil {
				err = report(quarantine, "restore-failed", errors.Join(err, restoreErr))
				return
			}
		}
		if removeErr := root.Remove(quarantine); removeErr != nil {
			err = report(quarantine, "remove-temporary-failed", errors.Join(err, removeErr))
		}
	}()
	if err := verify(quarantine); err != nil {
		return false, fmt.Errorf("%s %w", name, err)
	}
	if err := commit(); err != nil {
		return false, err
	}
	return true, nil
}

func replaceLocal(root *os.Root, name string, before FileState, data []byte, mode fs.FileMode, useUmask bool, verifyBefore func(string) error) (_ FileState, applied bool, err error) {
	if err := validatePath(root, name); err != nil {
		return FileState{}, false, err
	}
	if data == nil {
		applied, err := quarantineLocal(root, name, verifyBefore, func() error { return nil })
		return FileState{}, applied, err
	}

	temp := filepath.Join(filepath.Dir(name), ".netman-"+rand.Text())
	createMode := fs.FileMode(0o600)
	if useUmask {
		createMode = mode
	}
	f, err := root.OpenFile(temp, os.O_RDWR|os.O_CREATE|os.O_EXCL, createMode)
	if err != nil {
		return FileState{}, false, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	// Use the staging descriptor to verify contents even when the umask
	// leaves a file that cannot be reopened for reading.
	readStaged := func(path string) (FileState, error) {
		info, err := root.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return FileState{}, errors.Join(errFileChanged, err)
		}
		return readOpened(path, info, f)
	}
	n, writeErr := f.Write(data)
	if writeErr == nil && !useUmask {
		writeErr = f.Chmod(mode)
	}
	info, statErr := f.Stat()
	staged := FileState{Data: data[:n], Info: info}
	defer func() {
		cleaned, cleanupErr := quarantineLocal(root, temp, func(path string) error { return verifyState(path, staged, readStaged) }, func() error { return nil })
		if !cleaned && cleanupErr != nil {
			var partial *RollbackError
			if !errors.As(cleanupErr, &partial) {
				status := "remove-temporary-failed"
				if errors.Is(cleanupErr, errFileChanged) {
					status = "changed-concurrently"
				}
				cleanupErr = &RollbackError{
					Cause:     cleanupErr,
					Remaining: []RemainingChange{{filepath.ToSlash(temp), status}},
				}
			}
		}
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
	}()
	if err = errors.Join(writeErr, statErr); err != nil {
		return FileState{}, false, err
	}

	install := func() error {
		current, err := readStaged(temp)
		if err != nil {
			return err
		}
		if !sameState(current, staged) {
			return fmt.Errorf("%s changed during the operation; request a new preview", temp)
		}
		return root.Link(temp, name)
	}
	if before.Info == nil {
		err = install()
		applied = err == nil
	} else {
		applied, err = quarantineLocal(root, name, verifyBefore, install)
	}
	return staged, applied, err
}

func (t *FileTransaction) Rollback(cause error) error {
	var remaining []RemainingChange
	var collect func(error)
	collect = func(err error) {
		switch err := err.(type) {
		case *RollbackError:
			remaining = append(remaining, err.Remaining...)
			collect(err.Cause)
		case interface{ Unwrap() []error }:
			for _, child := range err.Unwrap() {
				collect(child)
			}
		case interface{ Unwrap() error }:
			collect(err.Unwrap())
		}
	}
	collect(cause)
	for _, change := range slices.Backward(t.changes) {
		current, err := ReadLocal(t.Root, change.name)
		if err == nil && sameState(current, change.before) {
			continue
		}
		// A symlink or a new entry in place of a deleted file is already
		// known to be foreign. Otherwise check again after moving the file.
		existenceChanged := (change.after.Info == nil) != (current.Info == nil)
		unreadable := change.after.Info != nil && errors.Is(err, fs.ErrPermission)
		if !unreadable && (err != nil || existenceChanged) {
			remaining = append(remaining, RemainingChange{filepath.ToSlash(change.name), "changed-concurrently"})
			continue
		}
		var mode fs.FileMode
		if change.before.Info != nil {
			mode = change.before.Info.Mode().Perm()
		}
		n := len(remaining)
		verify := localVerifier(t.Root, change.after, &change.hash)
		_, restored, err := replaceLocal(t.Root, change.name, change.after, change.before.Data, mode, false, verify)
		collect(err)
		if !restored && len(remaining) == n {
			status := "restore-failed"
			if errors.Is(err, errFileChanged) {
				status = "changed-concurrently"
			}
			remaining = append(remaining, RemainingChange{filepath.ToSlash(change.name), status})
		}
	}
	for _, dir := range slices.Backward(t.dirs) {
		if err := validateParents(t.Root, dir.name); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			remaining = append(remaining, RemainingChange{filepath.ToSlash(dir.name), "changed-concurrently"})
			continue
		}
		info, err := t.Root.Lstat(dir.name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		status := "remove-directory-failed"
		if err == nil {
			if dir.after.Info == nil || !os.SameFile(info, dir.after.Info) {
				status = "changed-concurrently"
			} else if err = t.Root.Remove(dir.name); err == nil {
				continue
			}
		}
		remaining = append(remaining, RemainingChange{filepath.ToSlash(dir.name), status})
	}
	if len(remaining) == 0 {
		return cause
	}
	return &RollbackError{Cause: cause, Remaining: remaining}
}
