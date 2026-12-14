// Package atomicfile replaces files so that a reader sees the old content
// or the new one, never a file cut short.
package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// TempInfix marks the temporary files of WriteFile: .<name>.tmp-<random>.
// A process killed between write and rename leaves one behind; IsTemp
// recognises it, so that it is not packed or uploaded.
const TempInfix = ".tmp-"

// IsTemp reports whether name is a temporary file of WriteFile.
func IsTemp(name string) bool {
	return strings.HasPrefix(name, ".") && strings.Contains(name, TempInfix)
}

// WriteFile writes data to path through a temporary file in the same
// folder, synced and renamed over it.
//
//   - A symbolic link is followed: the file it points to is replaced, the
//     link stays (a model shared by link is not forked).
//   - The file's mode is kept (perm for a new file), and its owner when
//     cpictl runs as root.
//   - A file with more than one hard link, and on Windows a file another
//     program holds open, is written in place, as os.WriteFile does.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	target := path
	if li, err := os.Lstat(path); err == nil && li.Mode()&fs.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			// a dangling link: write through it, like os.WriteFile
			return os.WriteFile(path, data, perm)
		}
		target = resolved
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
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+TempInfix+"*")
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
	if err := os.Chmod(name, perm); err != nil {
		return err
	}
	if info != nil {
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
