// Package atomicfile replaces files so that a reader sees the old content
// or the new one, never a file cut short.
package atomicfile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
)

// TempInfix marks the temporary files of WriteFile: .<name>.tmp-<random>.
// A process killed between write and rename leaves one behind; IsTemp
// recognises it, so that it is not packed or uploaded.
const TempInfix = ".tmp-"

// IsTemp reports whether name is a temporary file of WriteFile.
func IsTemp(name string) bool {
	return strings.HasPrefix(name, ".") && strings.Contains(name, TempInfix)
}

// confinedRoot is the folder of Confine, as given (absolute) and with its
// links resolved.
type confinedRoot struct{ abs, resolved string }

var confined atomic.Pointer[confinedRoot]

// Confine keeps writes inside root from leaving it: a file requested inside
// root whose target (links followed; for a new file, its folder) resolves
// outside it is refused. cpictl mcp serves one folder, and a link in it
// must not lead a write outside. Files requested outside root (cpictl's own
// scratch folders) are not affected. An empty root lifts it.
func Confine(root string) error {
	if root == "" {
		confined.Store(nil)
		return nil
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	c := &confinedRoot{abs: abs, resolved: abs}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		c.resolved = resolved
	}
	confined.Store(c)
	return nil
}

// within reports whether p is root or below it.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ErrOutside is a write inside the confined folder whose file resolves
// outside it.
var ErrOutside = errors.New("leads outside the folder writes are confined to")

// WriteFile writes data to path through a temporary file in the same
// folder, synced and renamed over it.
//
//   - A symbolic link is followed: the file it points to is replaced, the
//     link stays (a model shared by link is not forked). A link to nothing
//     is an error.
//   - The file's mode is kept, and its owner when cpictl runs as root; a
//     new file gets perm less the umask.
//   - A file with more than one hard link, and on Windows a file another
//     program holds open, is written in place, as os.WriteFile does.
//   - Under Confine, a file inside the folder that resolves outside it is
//     refused.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	target := path
	if li, err := os.Lstat(path); err == nil && li.Mode()&fs.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return &fs.PathError{Op: "write", Path: path, Err: fmt.Errorf("a link to nothing: %w", err)}
		}
		target = resolved
	}
	if err := inside(path, target); err != nil {
		return err
	}
	info, err := os.Stat(target)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() {
			return &fs.PathError{Op: "write", Path: path, Err: errors.New("not a regular file")}
		}
		perm = info.Mode().Perm()
		if links(info) > 1 {
			return os.WriteFile(target, data, perm) // a rename would break the hard links
		}
	case errors.Is(err, fs.ErrNotExist):
		info = nil
	default:
		return err
	}
	tmp, err := createTemp(target, perm)
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name) // after a failure; gone after the rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if info != nil {
		// the old file's mode, exactly (a new one has perm less the umask)
		if err := os.Chmod(name, perm); err != nil {
			return err
		}
		keepOwner(name, info)
	}
	if err := os.Rename(name, target); err != nil {
		if runtime.GOOS == "windows" && info != nil {
			// the file is open in another program: in place, as before
			return os.WriteFile(target, data, perm)
		}
		return err
	}
	return nil
}

// createTemp creates the temporary file next to target with perm (the
// umask applies, as for os.WriteFile).
func createTemp(target string, perm fs.FileMode) (*os.File, error) {
	for range 100 {
		var b [8]byte
		_, _ = rand.Read(b[:])
		name := filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+TempInfix+hex.EncodeToString(b[:]))
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
		if !errors.Is(err, fs.ErrExist) {
			return f, err
		}
	}
	return nil, &fs.PathError{Op: "createtemp", Path: target, Err: fs.ErrExist}
}

// inside checks a write requested inside the confined folder: its target
// (links resolved; for a new file, its folder) must be inside it too.
func inside(path, target string) error {
	root := confined.Load()
	if root == nil {
		return nil
	}
	req, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if !within(root.abs, req) && !within(root.resolved, req) {
		return nil // not a file of the folder (a scratch folder of cpictl)
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	} else if dir, derr := filepath.EvalSymlinks(filepath.Dir(abs)); derr == nil {
		abs = filepath.Join(dir, filepath.Base(abs))
	}
	if !within(root.resolved, abs) {
		return &fs.PathError{Op: "write", Path: path, Err: ErrOutside}
	}
	return nil
}
