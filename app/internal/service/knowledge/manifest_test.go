package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

// A pack whose declared sha256 does not match a document is refused when it is
// connected, not accepted and then failed on every Execute.
func TestImportChecksDeclaredDigests(t *testing.T) {
	pack := func(digest string) string {
		raw, err := json.Marshal(map[string]any{
			"schemaVersion": 1, "id": "pack", "version": "1.0.0", "status": "approved",
			"entries": []any{map[string]any{"id": "ENGINEERING.md", "path": "ENGINEERING.md", "kind": "engineering", "load": "bootstrap",
				"status": "approved", "title": "DNA", "sha256": digest, "content": "# DNA\n"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if _, err := NewSource(t.TempDir(), nil).ImportJSON(context.Background(), pack(strings.Repeat("0", 64))); err == nil || !strings.Contains(err.Error(), "checksum mismatch: ENGINEERING.md") {
		t.Fatalf("a wrong digest was not refused at import: %v", err)
	}
	sum := sha256.Sum256([]byte("# DNA\n"))
	if _, err := NewSource(t.TempDir(), nil).ImportJSON(context.Background(), pack(hex.EncodeToString(sum[:]))); err != nil {
		t.Fatalf("a matching digest was refused: %v", err)
	}
}
