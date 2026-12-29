#!/bin/sh
set -eu
revision=$(git rev-parse HEAD)
modified=false
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
	modified=true
fi
pkg=github.com/anvh2/agentic-engineering/app/internal/pkg/buildinfo
# ANTRA_VERSION is the release label (a tag, or dev-<sha>) set by the release workflow.
version=${ANTRA_VERSION:-}
case "$version" in *[!A-Za-z0-9._+-]*) echo "ANTRA_VERSION has unexpected characters" >&2; exit 1 ;; esac
printf '%s' "-X $pkg.stampRevision=$revision -X $pkg.stampModified=$modified -X $pkg.stampVersion=$version"
