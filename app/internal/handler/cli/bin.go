package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// BinaryName is the command agents run.
const BinaryName = "antra"

// BinDir returns the directory to prepend to PATH so that `antra` resolves
// to this application: Contents/Resources/bin of a macOS bundle that ships
// the antra link, otherwise <dataDir>/bin, which InstallShim maintains.
func BinDir(dataDir string) string {
	exe, err := os.Executable()
	if err != nil {
		return filepath.Join(dataDir, "bin")
	}
	return binDir(dataDir, exe)
}

func binDir(dataDir, exe string) string {
	if dir, ok := bundleBin(exe); ok {
		return dir
	}
	return filepath.Join(dataDir, "bin")
}

// bundleBin finds Contents/Resources/bin/antra next to Contents/MacOS/<exe>.
func bundleBin(exe string) (string, bool) {
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	macos := filepath.Dir(exe)
	contents := filepath.Dir(macos)
	if filepath.Base(macos) != "MacOS" || filepath.Base(contents) != "Contents" {
		return "", false
	}
	dir := filepath.Join(contents, "Resources", "bin")
	if _, err := os.Lstat(filepath.Join(dir, BinaryName)); err != nil {
		return "", false
	}
	return dir, true
}

// InstallShim makes `antra` in BinDir(dataDir) resolve to the running
// executable and returns that directory. A macOS bundle already ships the
// link, so nothing is written there.
func InstallShim(dataDir string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate the Antra executable: %w", err)
	}
	return installShim(dataDir, exe)
}

func installShim(dataDir, exe string) (string, error) {
	if dir, ok := bundleBin(exe); ok {
		return dir, nil
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Join(dataDir, "bin")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create the antra link directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", fmt.Errorf("restrict the antra link directory: %w", err)
	}
	link := filepath.Join(dir, BinaryName)
	if target, err := os.Readlink(link); err == nil && target == exe {
		return dir, nil
	}
	staged := link + ".tmp"
	if err := os.Remove(staged); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("remove a stale antra link: %w", err)
	}
	if err := os.Symlink(exe, staged); err != nil {
		return "", fmt.Errorf("link antra: %w", err)
	}
	if err := os.Rename(staged, link); err != nil {
		return "", errors.Join(fmt.Errorf("install the antra link: %w", err), os.Remove(staged))
	}
	return dir, nil
}
