package issues

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEnvironmentPreflightRejectsUnsupportedNodeBeforeInference(t *testing.T) {
	dir, tools := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{"node": "#!/bin/sh\necho v20.0.0\n", "npm": "#!/bin/sh\nexit 0\n"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"test":"node --experimental-strip-types --test"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := environmentCheck(context.Background(), dir, tools, time.Second); err == nil {
		t.Fatal("unsupported Node accepted")
	}
	if err := os.WriteFile(filepath.Join(tools, "node"), []byte("#!/bin/sh\necho v22.14.0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := environmentCheck(context.Background(), dir, tools, time.Second); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, ".ae-preflight-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("probe leaked: %v %v", files, err)
	}
}

func TestNodeRequirements(t *testing.T) {
	for _, tc := range []struct {
		version, requirement string
		ok                   bool
	}{
		{"v22.14.0", ">=22", true}, {"v20.1.0", ">=22", false}, {"v22.14.0", "^22.0.0", true},
		{"v22.14.0", ">=20 <23", true}, {"v24.1.0", ">=20 <23", false}, {"v22.14.0", "20 || 22", true},
		{"v22.14.0", "banana", false}, {"v22.14.0", "~22.13.0", false},
	} {
		if got := checkNodeEngine(tc.version, tc.requirement) == nil; got != tc.ok {
			t.Errorf("%s %s: %v", tc.version, tc.requirement, got)
		}
	}
}
