#!/bin/sh
set -eu
revision=$(git rev-parse HEAD)
modified=false
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
	modified=true
fi
pkg=github.com/anvh2/agentic-engineering/app/internal/pkg/buildinfo
printf '%s' "-X $pkg.stampRevision=$revision -X $pkg.stampModified=$modified"
