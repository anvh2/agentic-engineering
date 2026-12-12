package knowledge

import (
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/external/github"
)

var (
	// ErrInvalidJSON reports pasted text that is not a JSON knowledge pack.
	ErrInvalidJSON = errors.New("not a JSON knowledge pack")
	// ErrInvalidManifest reports a knowledge manifest that is unsupported or
	// inconsistent with its documents.
	ErrInvalidManifest = errors.New("unsupported or invalid knowledge manifest")
)

// The GitHub source's refusals, re-exported so the desktop boundary can tell
// the Director what to correct without depending on the GitHub client.
var (
	ErrInvalidURL = github.ErrInvalidURL
	ErrInvalidRef = github.ErrInvalidRef
	ErrTooLarge   = github.ErrTooLarge
)
