package pathrules

import "testing"

func TestSecretGeneratedAndHiddenNamesAreNotShown(t *testing.T) {
	cases := map[string]bool{
		"main.go":                    true,
		".gitignore":                 true,
		".github/workflows/ci.yml":   true,
		"internal/build.go":          true,
		"node_modules/x/index.js":    false,
		"dist/app.js":                false,
		"app/build/bin":              false,
		"target/debug":               false,
		".env":                       false,
		".env.local":                 false,
		".worktrees/a/main.go":       false,
		".git/config":                false,
		"config/credentials.json":    false,
		"config/Secrets.json":        false,
		"keys/id_rsa":                false,
		"keys/id_ed25519":            false,
		"certs/server.pem":           false,
		"certs/server.KEY":           false,
		"certs/store.p12":            false,
		"certs/store.pfx":            false,
		"certs/release.keystore":     false,
		"odd/na\tme":                 false,
		"odd/na:me":                  false,
		"odd/\xff":                   false,
		"deep/.hidden/visible.go":    false,
		"docs/credentials.json.md":   true,
		"internal/pkg/key/key.go":    true,
		"internal/distribution/a.go": true,
	}
	for path, want := range cases {
		if got := PathAllowed(path); got != want {
			t.Errorf("PathAllowed(%q) = %t, want %t", path, got, want)
		}
	}
}
