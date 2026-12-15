package knowledge

import (
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/external/github"
)

var (
	ErrInvalidJSON     = errors.New("not a JSON knowledge pack")
	ErrInvalidManifest = errors.New("unsupported or invalid knowledge manifest")
)

var (
	ErrInvalidURL = github.ErrInvalidURL
	ErrInvalidRef = github.ErrInvalidRef
	ErrTooLarge   = github.ErrTooLarge
)
