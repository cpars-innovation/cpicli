// Package statefile writes the files cpictl keeps in a .cpi folder
// (discovery, graph, component catalogue, pending deployments, snapshot
// state, lint baseline, MCP loop records). A repository can commit .cpi with
// symbolic links in it; a check before writing that resolves paths by itself
// can disagree with the kernel. So every path with a .cpi component is
// written through os.Root opened on the folder that holds .cpi: links are
// resolved as the kernel does, and one leading out of that folder fails the
// write (cpicli#101). Other paths (named on the command line) are written as
// given.
package statefile

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// root opens the folder holding the last .cpi component of path, and
// returns path relative to it; ok is false for a path without .cpi.
func root(path string) (r *os.Root, rel string, ok bool, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, "", false, err
	}
	parts := strings.Split(filepath.ToSlash(abs), "/")
	at := -1
	for j := len(parts) - 1; j >= 0; j-- {
		if parts[j] == ".cpi" {
			at = j
			break
		}
	}
	if at <= 0 {
		return nil, "", false, nil
	}
	dir := filepath.FromSlash(strings.Join(parts[:at], "/"))
	if dir == "" || strings.HasSuffix(dir, ":") {
		dir += string(filepath.Separator)
	}
	// the folder holding .cpi is the caller's own path: create it as given
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", false, err
	}
	r, err = os.OpenRoot(dir)
	if err != nil {
		return nil, "", false, err
	}
	return r, filepath.FromSlash(strings.Join(parts[at:], "/")), true, nil
}

// explain names the link when a write would leave the folder holding .cpi.
func explain(path string, r *os.Root, err error) error {
	if err != nil && strings.Contains(err.Error(), "path escapes from parent") {
		return fmt.Errorf("%s leads outside %s through a symbolic link under .cpi: replace the link with a folder or file of its own (%w)", path, r.Name(), err)
	}
	return err
}

// WriteFile writes data to path, creating its folder first.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	r, rel, ok, err := root(path)
	if err != nil {
		return err
	}
	if !ok {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, data, perm)
	}
	defer r.Close()
	if err := r.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		return explain(path, r, err)
	}
	return explain(path, r, r.WriteFile(rel, data, perm))
}

// OpenFile opens path like os.OpenFile, creating its folder first.
func OpenFile(path string, flag int, perm fs.FileMode) (*os.File, error) {
	r, rel, ok, err := root(path)
	if err != nil {
		return nil, err
	}
	if !ok {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		return os.OpenFile(path, flag, perm)
	}
	defer r.Close()
	if err := r.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		return nil, explain(path, r, err)
	}
	file, err := r.OpenFile(rel, flag, perm)
	return file, explain(path, r, err)
}

// MkdirAll creates the folder path.
func MkdirAll(path string, perm fs.FileMode) error {
	r, rel, ok, err := root(path)
	if err != nil {
		return err
	}
	if !ok {
		return os.MkdirAll(path, perm)
	}
	defer r.Close()
	return explain(path, r, r.MkdirAll(rel, perm))
}
