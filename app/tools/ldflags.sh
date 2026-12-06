#!/bin/sh
# Prints the -ldflags that stamp the source revision into a desktop build.
# Wails builds with -buildvcs=false, so without this the running app reports
# revision=unknown (D-17). Run from anywhere inside the checkout:
#   wails dev   -ldflags "$(tools/ldflags.sh)"
#   wails build -ldflags "$(tools/ldflags.sh)"
set -eu
revision=$(git rev-parse HEAD)
modified=false
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
	modified=true
fi
pkg=github.com/anvh2/agentic-engineering/app/internal/pkg/buildinfo
printf '%s' "-X $pkg.stampRevision=$revision -X $pkg.stampModified=$modified"
