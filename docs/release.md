# Releases

There is no stable release yet. GitLab is the intended source of truth, and
GitHub is intended as a mirror. The first stable `v0.1.0` waits for the gates
below. The GitLab release pipeline has been prepared but has not yet been
validated on a runner; see [GitLab release setup](gitlab-release.md). Check
the relevant release page for actual availability.

## Versioning

- Tags are `vMAJOR.MINOR.PATCH`, with a pre-release suffix (`v0.1.0-rc1`) until the gates are met.
- Both release configurations accept only tags with a pre-release suffix, so a plain `v0.1.0` tag does not publish until the configuration is changed on purpose.
- What audible-rs depends on is the protocol **contract number**, the `contract` field of `check_ok` (currently `1`), not the helper's version. State it in every release's notes, and bump the contract, not just the version, when the protocol changes incompatibly.

## What a release contains

Built for `linux` and `darwin` on `amd64` and `arm64` by `scripts/build.sh` (the same flags as a local build: `-trimpath`, `CGO_ENABLED=0`):

- `widevine-license-helper-<os>-<arch>` for each target;
- `SHA256SUMS` covering all four.

The configurations run tests before building. The GitLab pipeline blocks
publication by default because it does not yet generate signed provenance; its
documented override deliberately publishes unsigned assets. The separate
GitHub workflow is configured to generate signed GitHub build-provenance
attestations for its binaries. GitLab mirroring must deliver the tag to GitHub,
and GitHub Actions must be operational, before that workflow can run. Verify
the release and its attestation rather than assuming either exists.

## Verifying a download

For GitLab releases, see [GitLab release setup](gitlab-release.md). For a
binary published by the GitHub workflow, verify the checksum and GitHub
attestation against the expected repository:

```sh
sha256sum -c --ignore-missing SHA256SUMS
gh attestation verify widevine-license-helper-linux-amd64 --repo H2OKing89/widevine-license-helper
```

The checksum only shows the file matches the release; a successfully verified
attestation identifies where it was built. Neither says the code is correct.

## Cutting a pre-release

1. Move the relevant "Unreleased" changelog entries under the new version.
2. Once the GitLab project, protected tag policy, runners, and release
   signing are configured and validated, tag the reviewed commit and push
   the tag to GitLab:

   ```sh
   git tag -s v0.1.0-rc1 -m "v0.1.0-rc1"
   git push <gitlab-remote> v0.1.0-rc1
   ```

3. Check the GitLab pipeline and release page, then download and verify one
   binary. If GitHub mirroring and Actions are configured, also check the
   GitHub workflow and release separately; mirroring does not copy release
   assets or attestations.

## Gates for the first stable release

- Both provider paths (cached keys and a fresh license exchange) have been verified live with diagnostics on.
- The cross-process tests have been rerun against audible-rs `main`, with the commit recorded in [test-evidence.md](test-evidence.md).

Settled: the protocol is audible-rs's Widevine helper contract v1, merged in audible-rs PR #173, so the helper no longer tracks a draft.

## macOS

The macOS configuration loader and binaries are cross-compiled but have never been run on a Mac, and nobody currently tests them. The release workflows are configured to publish them with release notes saying so, because the loader is a small, separately tested Unix code path. Treat macOS as unverified until someone runs `go test ./...` and a real session there and reports back.
