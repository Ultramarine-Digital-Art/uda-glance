#!/usr/bin/env bash
# Local mirror of .github/workflows/uda-ci.yml, step for step (UDA-007). Change both together.
# Needs Go at the version in go.mod and git.
set -euo pipefail
cd "$(dirname "$0")/.."

echo "== format (gofmt -l, Go files changed from upstream/main or the last commit)"
base="$(git merge-base HEAD upstream/main 2>/dev/null || git rev-parse HEAD~1)"
files="$( { git diff --name-only --diff-filter=ACMR "$base" -- '*.go'; git ls-files --others --exclude-standard -- '*.go'; } | sort -u)"
if [ -n "$files" ]; then
  # Compare with LF endings, as committed (core.autocrlf may check files out with CRLF).
  bad=""
  for f in $files; do
    if [ -n "$(tr -d '' < "$f" | gofmt -l)" ]; then bad="$bad $f"; fi
  done
  if [ -n "$bad" ]; then echo "not gofmt-formatted:$bad"; exit 1; fi
fi
echo "== vet (go vet ./...)"
go vet ./...
echo "== test (go test ./...)"
go test ./...
echo "== build (go build)"
CGO_ENABLED=0 go build -o /dev/null .
echo "== deploy hooks (sh -n)"
sh -n deploy/uda-vm/hooks.sh
echo "== whitespace (git diff --check against upstream)"
git diff --check "$base"

echo
echo "All CI steps ran locally and passed."
