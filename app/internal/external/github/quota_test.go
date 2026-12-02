package github

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckoutSizeStopsAtTheQuota(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, 1000), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if size, err := checkoutSize(context.Background(), dir, 3000); err != nil || size != 3000 {
		t.Fatalf("within the quota: %d %v", size, err)
	}
	if _, err := checkoutSize(context.Background(), dir, 2999); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over the quota: %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := checkoutSize(cancelled, dir, 1<<20); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled walk: %v", err)
	}
}
