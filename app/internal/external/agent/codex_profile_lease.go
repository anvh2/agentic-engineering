package agent

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

type profileLease struct {
	file *os.File
	path string
	once sync.Once
	err  error
}

func createProfileLease(home, name string) (*profileLease, error) {
	path := filepath.Join(home, name+".lease")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(err, file.Close(), os.Remove(path))
	}
	return &profileLease{file: file, path: path}, nil
}

func (l *profileLease) close() error {
	l.once.Do(func() {
		l.err = errors.Join(os.Remove(l.path), l.file.Close())
	})
	return l.err
}

func (l *profileLease) removeProfile(path string) error {
	err := os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		// Retain the ownership marker for subsequent recovery.
		l.once.Do(func() { l.err = l.file.Close() })
		return errors.Join(err, l.err)
	}
	return l.close()
}
