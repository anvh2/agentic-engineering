package environment

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNetworkWarningsNameRemotePluginsAndUncachedModules(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("GOMODCACHE", cache)
	cached := filepath.Join(cache, "cache", "download", "github.com", "!acme", "public", "@v")
	if err := os.MkdirAll(cached, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cached, "v1.0.0.zip"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module example.com/api\n\ngo 1.22\n\nrequire (\n\tgithub.com/Acme/public v1.0.0\n\tgithub.com/acme-internal/auth v1.4.0\n" +
			"\texample.com/lib v0.0.0\n)\n\nreplace example.com/lib => ../lib\n",
		"buf.gen.yaml": "version: v2\nplugins:\n  - remote: buf.build/protocolbuffers/go\n    out: gen\n  - local: protoc-gen-go\n    out: gen\n",
	})
	warnings := strings.Join(networkWarnings(dir, manifestDirectories(dir)), "\n")
	for _, want := range []string{"buf.gen.yaml uses remote Buf plugins (buf.build/protocolbuffers/go)", "github.com/acme-internal/auth v1.4.0"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("warnings miss %q:\n%s", want, warnings)
		}
	}
	for _, unwanted := range []string{"github.com/Acme/public", "example.com/lib", "protoc-gen-go"} {
		if strings.Contains(warnings, unwanted) {
			t.Errorf("warnings name %q, which needs no network:\n%s", unwanted, warnings)
		}
	}
}

func TestVendoredOrLocalOnlyRepositoriesGetNoNetworkWarning(t *testing.T) {
	t.Setenv("GOMODCACHE", t.TempDir())
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":             "module example.com/api\n\ngo 1.22\n\nrequire github.com/acme-internal/auth v1.4.0\n",
		"vendor/modules.txt": "# github.com/acme-internal/auth v1.4.0\n",
		"buf.gen.yaml":       "version: v2\nplugins:\n  - local: protoc-gen-go\n    out: gen\n",
	})
	if warnings := networkWarnings(dir, manifestDirectories(dir)); len(warnings) != 0 {
		t.Fatalf("warnings = %q", warnings)
	}
}
