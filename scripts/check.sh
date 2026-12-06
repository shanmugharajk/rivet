#!/usr/bin/env bash

# -e: stop at the first command that fails.
# -u: using an unset variable is an error.
# -o pipefail: a pipe fails if any command in it fails.
set -euo pipefail

root_folder=$(git rev-parse --show-toplevel)
cd "$root_folder"

package_dirs=$(go list -f '{{.Dir}}' ./...)

unformatted=$(gofmt -l $package_dirs)
if [[ -n "$unformatted" ]]; then
  echo "Go formatting check failed. Unformatted files:" >&2
  echo "$unformatted" >&2
  exit 1
fi

go vet ./...

go test ./...
