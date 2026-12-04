package agent

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// RemoveConfirmedCodexOrphan requires an independently established absence
// of native users. The callback runs under the exclusive lease; callers must
// not infer absence solely from an unlocked descriptor. No automatic caller
// is installed until native liveness can be established reliably.
func RemoveConfirmedCodexOrphan(home, name string, confirmed func() (bool, error)) (bool, error) {
	nonce, err := hex.DecodeString(strings.TrimPrefix(name, "ae-otel-"))
	if !filepath.IsAbs(home) || !strings.HasPrefix(name, "ae-otel-") || err != nil || len(nonce) != 16 || confirmed == nil {
		return false, errors.New("invalid profile recovery request")
	}
	info, err := os.Lstat(home)
	if err != nil {
		return false, err
	}
	if !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return false, errors.New("unsafe Codex home")
	}
	marker := filepath.Join(home, name+".lease")
	fd, err := syscall.Open(marker, syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if errors.Is(err, syscall.ENOENT) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	file := os.NewFile(uintptr(fd), marker)
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return false, err
	}
	if !privateOwnedFile(stat) {
		return false, errors.New("unsafe recovery marker")
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return false, nil
		}
		return false, err
	}
	ok, err := confirmed()
	if err != nil || !ok {
		return false, err
	}
	current, err := os.Lstat(marker)
	if err != nil || !os.SameFile(stat, current) {
		return false, errors.New("recovery marker changed")
	}
	profile := filepath.Join(home, name+".config.toml")
	info, err = os.Lstat(profile)
	if err == nil {
		if !privateOwnedFile(info) {
			return false, errors.New("unsafe recovery profile")
		}
		if err := os.Remove(profile); err != nil {
			return false, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := os.Remove(marker); err != nil {
		return false, err
	}
	return true, nil
}

func privateOwnedFile(info os.FileInfo) bool {
	owner, ok := info.Sys().(*syscall.Stat_t)
	return ok && owner.Uid == uint32(os.Getuid()) && owner.Nlink == 1 &&
		info.Mode().IsRegular() && info.Mode().Perm() == 0600
}
