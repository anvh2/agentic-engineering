package tools

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var buildConstraint = regexp.MustCompile(`(?m)^//go:build .*$`)

// testLayoutViolations lists the test files under root/dirs that are not the
// one test of a code file: <file>_test.go beside <file>.go, built under the
// same constraint. Tests of anything wider live in the tests directory.
func testLayoutViolations(root string, dirs ...string) ([]string, error) {
	var violations []string
	check := func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		code := strings.TrimSuffix(path, "_test.go") + ".go"
		source, err := os.ReadFile(code)
		if errors.Is(err, fs.ErrNotExist) {
			violations = append(violations, fmt.Sprintf("%s has no code file %s", path, filepath.Base(code)))
			return nil
		}
		if err != nil {
			return err
		}
		test, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(buildConstraint.Find(test)) != string(buildConstraint.Find(source)) {
			violations = append(violations, fmt.Sprintf("%s and %s have different build constraints", path, filepath.Base(code)))
		}
		return nil
	}
	for _, dir := range dirs {
		if err := filepath.WalkDir(filepath.Join(root, dir), check); err != nil {
			return nil, err
		}
	}
	return violations, nil
}
