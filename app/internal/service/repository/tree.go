package repository

import (
	"io"
	"io/fs"
	"os"
	"path"
	"syscall"
)

// tree reads the files of one worktree under its root without following links:
// os.Root keeps every access inside the root, even when a path is replaced
// while it is read.
type tree struct {
	root    *os.Root
	folders map[string]bool
}

func openTree(dir string) (*tree, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &tree{root: root, folders: map[string]bool{".": true}}, nil
}

func (t *tree) Close() error { return t.root.Close() }

// realFolder reports whether dir and every parent of it is a directory and not
// a link to one.
func (t *tree) realFolder(dir string) bool {
	if known, ok := t.folders[dir]; ok {
		return known
	}
	real := t.realFolder(path.Dir(dir))
	if real {
		info, err := t.root.Lstat(dir)
		real = err == nil && info.IsDir()
	}
	t.folders[dir] = real
	return real
}

// stat describes a regular file, given slash-separated and relative, that is
// reached without a link.
func (t *tree) stat(relative string) (fs.FileInfo, bool) {
	if !fs.ValidPath(relative) || !t.realFolder(path.Dir(relative)) {
		return nil, false
	}
	info, err := t.root.Lstat(relative)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	return info, true
}

// read returns at most limit bytes of the file stat described. A path that
// names another file by now, such as a link swapped in, is refused.
func (t *tree) read(relative string, seen fs.FileInfo, limit int64) ([]byte, bool) {
	// O_NONBLOCK keeps a pipe swapped in from holding the open.
	file, err := t.root.OpenFile(relative, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(seen, info) {
		return nil, false
	}
	content, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return nil, false
	}
	return content, true
}
