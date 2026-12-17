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
	"slices"
	"strings"
	"sync"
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

var (
	confined  atomic.Pointer[string] // the folder of Confine, links resolved
	scratchMu sync.Mutex
	scratch   []string // cpictl's own temporary folders, links resolved
)

// Confine keeps every write in root: a file whose target (links followed,
// for a new file its folder) resolves outside root, or outside a scratch
// folder of MkdirTemp, is refused. cpictl mcp serves one folder, and
// neither a link in it nor a path from its configuration may lead a write
// outside. An empty root lifts it.
func Confine(root string) error {
	if root == "" {
		confined.Store(nil)
		return nil
	}
	resolved, err := resolveDir(root)
	if err != nil {
		return err
	}
	confined.Store(&resolved)
	return nil
}

// MkdirTemp is os.MkdirTemp for cpictl's own scratch folders (downloads,
// the tenant side of compare): writes in them are allowed under Confine.
func MkdirTemp(dir, pattern string) (string, error) {
	name, err := os.MkdirTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	if resolved, err := resolveDir(name); err == nil {
		scratchMu.Lock()
		scratch = append(scratch, resolved)
		scratchMu.Unlock()
	}
	return name, nil
}

// RemoveTemp removes a folder of MkdirTemp and everything in it, and takes
// it off the scratch folders: a later folder at the same path is not one of
// cpictl's.
func RemoveTemp(dir string) error {
	resolved, rerr := resolveDir(dir)
	err := os.RemoveAll(dir)
	if rerr == nil {
		scratchMu.Lock()
		scratch = slices.DeleteFunc(scratch, func(d string) bool { return d == resolved })
		scratchMu.Unlock()
	}
	return err
}

// MkdirAll is os.MkdirAll that, under Confine, refuses a folder resolving
// outside the confined folder before it creates anything.
func MkdirAll(path string, perm fs.FileMode) error {
	if confined.Load() != nil {
		target, err := resolveNew(path)
		if err != nil {
			return err
		}
		if err := inside(path, target); err != nil {
			return err
		}
	}
	return os.MkdirAll(path, perm)
}

// separators are the path separators of the system ("/" also on Windows).
var separators = string(filepath.Separator) + "/"

// resolveNew is where path resolves once its missing folders are created:
// the longest leading part of it that exists, taken as the system takes it
// (systemPath: on Unix not cleaned, "link/.." leaves the link's target),
// with its links resolved, then the rest, which has no links yet.
func resolveNew(path string) (string, error) {
	path = systemPath(path)
	cur, rest := path, ""
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		}
		vol := filepath.VolumeName(cur)
		trimmed := strings.TrimRight(cur[len(vol):], separators)
		if li, err := os.Lstat(vol + trimmed); err == nil && li.Mode()&fs.ModeSymlink != 0 {
			// "dl/" of a link to nothing: not a missing folder to create
			return "", &fs.PathError{Op: "mkdir", Path: path, Err: errors.New("a link to nothing")}
		}
		i := strings.LastIndexAny(trimmed, separators)
		rest = filepath.Join(trimmed[i+1:], rest)
		if i < 0 {
			cur = vol // the current folder (of the drive)
			if cur == "" {
				cur = "."
			}
			break
		}
		cur = vol + trimmed[:i+1]
	}
	resolved, err := resolveDir(cur)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, rest), nil
}

// systemPath is path as the system reads it before any link: Windows
// removes ".." by the text of the path ("link\.." is the folder holding the
// link, and "new\.." needs no folder new), Unix leaves it to the folders.
func systemPath(path string) string {
	if runtime.GOOS == "windows" {
		return filepath.Clean(path)
	}
	return path
}

// resolveDir is dir absolute, with its links resolved as the system
// resolves them: links first, then absolute (filepath.Abs first would clean
// "link/.." away before the link is followed).
func resolveDir(dir string) (string, error) {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}

// within reports whether p is root or below it.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ErrOutside is a write whose file resolves outside the confined folder.
var ErrOutside = errors.New("outside the folder writes are confined to")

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
//   - The path is resolved as the system resolves it (on Unix a ".."
//     after a link leaves the link's target; Windows removes ".." by the
//     text of the path first), and the file is written where it resolves.
//   - Under Confine, a file that resolves outside the folder is refused.
//     The check and the rename are separate steps: a process that can
//     change links inside the folder between them can still redirect the
//     write. Confine guards against paths and links cpictl is given, not
//     against a concurrent attacker on the same machine (that would need
//     openat2 with RESOLVE_BENEATH on Linux and has no portable equivalent).
//   - A path ending in a separator, ".", or ".." names no file and is an
//     error.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	if base := filepath.Base(path); path == "" || strings.ContainsRune(separators, rune(path[len(path)-1])) || base == "." || base == ".." {
		return &fs.PathError{Op: "write", Path: path, Err: errors.New("not a file name")}
	}
	target, err := resolve(path)
	if err != nil {
		return err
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

// resolve is the file path names: absolute, links resolved as the system
// resolves them (the path as given, not cleaned first). A link to nothing
// is an error; for a new file the folder must exist.
func resolve(path string) (string, error) {
	path = systemPath(path)
	if li, err := os.Lstat(path); err == nil && li.Mode()&fs.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", &fs.PathError{Op: "write", Path: path, Err: fmt.Errorf("a link to nothing: %w", err)}
		}
		return filepath.Abs(resolved)
	}
	base := filepath.Base(path)
	dir := strings.TrimSuffix(path, base) // as given: "a/link/../" stays
	if dir == "" {
		dir = "."
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return "", err
	}
	return filepath.Join(abs, base), nil
}

// inside checks a resolved target against the confined folder and the
// scratch folders.
func inside(path, target string) error {
	root := confined.Load()
	if root == nil || within(*root, target) {
		return nil
	}
	scratchMu.Lock()
	defer scratchMu.Unlock()
	for _, d := range scratch {
		if within(d, target) {
			return nil
		}
	}
	return &fs.PathError{Op: "write", Path: path, Err: ErrOutside}
}
