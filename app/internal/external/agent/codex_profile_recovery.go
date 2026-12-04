package agent

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// DiscoverUnlockedCodexProfiles reports recovery candidates, not proof of
// process termination. An unlocked marker alone never authorizes deletion.
func DiscoverUnlockedCodexProfiles(home string) ([]string, error) {
	if !filepath.IsAbs(home) {
		return nil, errors.New("Codex home must be absolute")
	}
	info, err := os.Lstat(home)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return nil, errors.New("Codex home must be private")
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		return nil, err
	}
	var candidates []string
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".lease")
		if !strings.HasSuffix(entry.Name(), ".lease") || !strings.HasPrefix(name, "ae-otel-") {
			continue
		}
		nonce, err := hex.DecodeString(strings.TrimPrefix(name, "ae-otel-"))
		if err != nil || len(nonce) != 16 {
			continue
		}
		path := filepath.Join(home, entry.Name())
		fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ELOOP) {
			continue
		}
		if err != nil {
			return nil, err
		}
		file := os.NewFile(uintptr(fd), path)
		stat, err := file.Stat()
		if err != nil {
			return nil, errors.Join(err, file.Close())
		}
		owner, ok := stat.Sys().(*syscall.Stat_t)
		if !stat.Mode().IsRegular() || stat.Mode().Perm() != 0600 || !ok || owner.Uid != uint32(os.Getuid()) {
			if err := file.Close(); err != nil {
				return nil, err
			}
			continue
		}
		err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		closeErr := file.Close()
		if closeErr != nil {
			return nil, closeErr
		}
		if errors.Is(err, syscall.EWOULDBLOCK) {
			continue
		}
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, name)
	}
	return candidates, nil
}
