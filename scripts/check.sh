#!/usr/bin/env bash

# -e: stop at the first command that fails.
# -u: using an unset variable is an error.
# -o pipefail: a pipe fails if any command in it fails.
set -euo pipefail

cd "$(dirname "$0")/.."

package_dirs=$(go list -f '{{.Dir}}' ./...)

unformatted=$(gofmt -l $package_dirs)
if [[ -n "$unformatted" ]]; then
  echo "Go formatting check failed. Unformatted files:" >&2
  echo "$unformatted" >&2
  exit 1
fi

# The tags take in the tests that need Pebble or Docker: vetted, not run.
go vet -tags docker,pebble ./...

# -count=1: never a cached result.
go test -race -count=1 ./...

# Builds rivet and runs it as a user would: config file, real process, signals.
go test -tags e2e -race -count=1 ./e2e
