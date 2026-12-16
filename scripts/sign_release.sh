#!/bin/sh
# Sign checksums and build metadata with the protected release key.
set -eu
umask 077
: "${RELEASE_SIGNING_KEY_B64:?Missing release signing key}"
: "${CI_COMMIT_TAG:?Missing release tag}"
: "${CI_COMMIT_SHA:?Missing release commit}"
: "${CI_PIPELINE_URL:?Missing pipeline URL}"
key=$(mktemp)
trap 'rm -f "$key"' EXIT HUP INT TERM
printf '%s' "$RELEASE_SIGNING_KEY_B64" | base64 -d > "$key"
printf 'tag=%s\ncommit=%s\npipeline=%s\ngo=%s\n' \
  "$CI_COMMIT_TAG" "$CI_COMMIT_SHA" "$CI_PIPELINE_URL" "$(cat .go-version)" > dist/BUILDINFO.txt
(cd dist && sha256sum BUILDINFO.txt >> SHA256SUMS && sha256sum -c SHA256SUMS)
openssl dgst -sha256 -sign "$key" -out dist/SHA256SUMS.sig dist/SHA256SUMS
openssl dgst -sha256 -verify release-signing-public.pub -signature dist/SHA256SUMS.sig dist/SHA256SUMS
