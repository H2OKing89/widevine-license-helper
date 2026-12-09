# Releases

There is no stable release yet. The tag-triggered workflow is configured to publish pre-release binaries; check the repository's release page for availability. The first stable `v0.1.0` waits for the gates below.

## Versioning

- Tags are `vMAJOR.MINOR.PATCH`, with a pre-release suffix (`v0.1.0-rc1`) until the gates are met.
- The `.github/workflows/release.yml` workflow runs only for tags with a suffix, so a plain `v0.1.0` tag does nothing until the workflow is changed on purpose.
- What audible-rs depends on is the protocol **contract number**, the `contract` field of `check_ok` (currently `1`), not the helper's version. State it in every release's notes, and bump the contract, not just the version, when the protocol changes incompatibly.

## What a release contains

Built for `linux` and `darwin` on `amd64` and `arm64` by `scripts/build.sh` (the same flags as a local build: `-trimpath`, `CGO_ENABLED=0`):

- `widevine-license-helper-<os>-<arch>` for each target;
- `SHA256SUMS` covering all four.

The tests run before anything is built. Each binary has a signed build-provenance attestation from GitHub that ties it to the commit and workflow that built it.

## Verifying a download

```sh
sha256sum -c --ignore-missing SHA256SUMS
gh attestation verify widevine-license-helper-linux-amd64 --repo H2OKing89/widevine-license-helper
```

The checksum only shows the file matches the release; the attestation shows where it was built. Neither says the code is correct.

## Cutting a pre-release

1. Move the relevant "Unreleased" changelog entries under the new version.
2. Tag the reviewed commit and push the tag:

   ```sh
   git tag -s v0.1.0-rc1 -m "v0.1.0-rc1"
   git push origin v0.1.0-rc1
   ```

3. Check the workflow run and the release page, then download one binary and verify it as above.

## Gates for the first stable release

- Both provider paths (cached keys and a fresh license exchange) have been verified live with diagnostics on.
- The cross-process tests have been rerun against audible-rs `main`, with the commit recorded in [test-evidence.md](test-evidence.md).

Settled: the protocol is audible-rs's Widevine helper contract v1, merged in audible-rs PR #173, so the helper no longer tracks a draft.

## macOS

The macOS configuration loader and binaries are cross-compiled but have never been run on a Mac, and nobody currently tests them. The release workflow is configured to publish them with release notes saying so, because the loader is a small, separately tested Unix code path. Treat macOS as unverified until someone runs `go test ./...` and a real session there and reports back.
