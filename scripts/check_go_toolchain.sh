#!/usr/bin/env bash
# CI releases must use the exact Go patch version scanned by govulncheck.
set -eu
version=$(cat .go-version)
if [[ ! "$version" =~ ^1\.[0-9]+\.[0-9]+$ ]]; then
    echo 'Expected an exact Go patch version in .go-version.' >&2
    exit 1
fi
actual=$(go env GOVERSION)
if [ "$actual" != "go$version" ]; then
    echo "Go version mismatch: expected go$version, got $actual" >&2
    exit 1
fi
