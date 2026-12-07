package acpadapter

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"strings"
)

// Digest is a pinned checksum: "sha256:<hex>" (GitHub release digests,
// nodejs.org SHASUMS256) or "sha512-<base64>" (npm's published integrity).
type Digest string

func (d Digest) hasher() (hash.Hash, []byte, error) {
	switch {
	case strings.HasPrefix(string(d), "sha256:"):
		want, err := hex.DecodeString(strings.TrimPrefix(string(d), "sha256:"))
		if err != nil || len(want) != sha256.Size {
			return nil, nil, errors.New("malformed sha256 digest")
		}
		return sha256.New(), want, nil
	case strings.HasPrefix(string(d), "sha512-"):
		want, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(string(d), "sha512-"))
		if err != nil || len(want) != sha512.Size {
			return nil, nil, errors.New("malformed sha512 digest")
		}
		return sha512.New(), want, nil
	}
	return nil, nil, fmt.Errorf("unsupported digest %q", string(d))
}

// matches reports whether sum is this digest's value; the hash must have been
// created by hasher.
func equalSum(sum, want []byte) bool {
	if len(sum) != len(want) {
		return false
	}
	var diff byte
	for i := range sum {
		diff |= sum[i] ^ want[i]
	}
	return diff == 0
}
