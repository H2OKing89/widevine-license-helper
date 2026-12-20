# Releases

The first alpha, [v0.1.0-alpha.1](https://gitlab.qking.dev/H2OKing/widevine-license-helper/-/releases/v0.1.0-alpha.1),
was built and published by the [GitLab tag pipeline](https://gitlab.qking.dev/H2OKing/widevine-license-helper/-/pipelines/193).
Its signed checksum list and four binaries were downloaded and verified after
publication. There is no stable release yet; the first stable `v0.1.0` waits
for the gates below. GitLab is the source of truth and GitHub is a mirror.

**Releases are published on GitLab only.** GitHub Actions is turned off for
the mirror, so the GitHub release workflow described below does not run, and
there are no GitHub release assets or build-provenance attestations. The
workflow files are kept so the path can be restored if Actions becomes
available again; until then, skip every GitHub step in this page.

## Versioning

- Tags are `vMAJOR.MINOR.PATCH`, with a pre-release suffix (`v0.1.0-rc1`) until the gates are met.
- Both release configurations accept only tags with a pre-release suffix, so a plain `v0.1.0` tag does not publish until the configuration is changed on purpose.
- What audible-rs depends on is the protocol **contract number**, the `contract` field of `check_ok` (currently `1`), not the helper's version. State it in every release's notes, and bump the contract, not just the version, when the protocol changes incompatibly.

## What a release contains

Built for `linux` and `darwin` on `amd64` and `arm64` by `scripts/build.sh` (the same flags as a local build: `-trimpath`, `CGO_ENABLED=0`):

- `widevine-license-helper-<os>-<arch>` for each target;
- `SHA256SUMS` covering all four and the GitLab build metadata, plus
  `SHA256SUMS.sig` and `BUILDINFO.txt` for GitLab releases.

The configurations run tests before building. The GitLab pipeline signs the
checksum list and build metadata; see [GitLab release setup](gitlab-release.md)
for verification and the limits of that signature. A mirrored tag
does not automatically publish on GitHub. The separate GitHub workflow must be
dispatched manually on the default branch and checks the protected GitLab tag,
commit and completed pipeline before building and again before publishing. It
requires the tag to point to the GitHub workflow dispatch commit and to the
protected GitLab `main` tip sampled during each check. If GitLab `main` has
advanced before the final check, the workflow refuses the older tag; historical
releases need a separate verified process. The final check and publication are
not atomic: a reviewed merge can advance GitLab `main` after that check and
before publication. This aligns the provenance commit with the source actually
built and establishes the policy tip only at the time it is sampled. GitLab's
branch protection settings must continue to block direct pushes.
The workflow
requires the named Go, repository, lint, secret, vulnerability and Trivy jobs
and the release build and publication to pass; the nonblocking Semgrep
evaluation may fail. Other failed or incomplete jobs block
publication. Both hosts verify the exact Go patch version in `.go-version` for
the GitLab vulnerability scan and release builds and the GitHub release build.
The workflow is configured to generate signed GitHub
build-provenance attestations. It needs a working GitHub runner and read access
to the GitLab API; verify the release and attestation rather than assuming
either exists.

The old GitHub workflow at `.github/workflows/release.yml` is disabled at the
repository level because historical tags can contain its tag-push trigger.
Keep it disabled even after the new `.github/workflows/gitlab-release.yml` is
merged and registered as a separate workflow. Before dispatching a release,
verify that the new workflow has a distinct ID and is enabled, and that the
old workflow remains disabled. A repository administrator can re-enable the old
workflow, which would restore the historical automatic publication path.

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

3. Check the completed GitLab tag pipeline. Only while GitHub Actions is
   available (it currently is not): once the tag has mirrored to GitHub, an authorized maintainer may manually run the GitHub `GitLab-gated release`
   workflow on the default branch and supply that exact pre-release tag.
   Check its result and verify the downloaded binary and attestation. Mirroring
   does not copy release assets or attestations.

Protect release tags on both hosts and do not move or delete them. The GitHub
workflow rechecks the GitLab gate and the GitHub tag's commit immediately
before publication, but these checks cannot make tag updates and release
publication atomic. Tag protection is needed to prevent a tag changing between
the check and the release operation.

## Gates for the first stable release

- Both provider paths (cached keys and a fresh license exchange) have been verified live with diagnostics on. Met: see the December 8 and December 19 entries in [test-evidence.md](test-evidence.md).
- The cross-process tests have been rerun against audible-rs `main`, with the commit recorded in [test-evidence.md](test-evidence.md).

Settled: the protocol is audible-rs's Widevine helper contract v1, merged in audible-rs PR #173, so the helper no longer tracks a draft.

## macOS

The macOS configuration loader and binaries are cross-compiled but have never been run on a Mac, and nobody currently tests them. The release workflows are configured to publish them with release notes saying so, because the loader is a small, separately tested Unix code path. Treat macOS as unverified until someone runs `go test ./...` and a real session there and reports back.
