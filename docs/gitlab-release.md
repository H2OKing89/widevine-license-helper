# GitLab release pipeline

Protected pre-release tags such as `v0.1.0-alpha.1` run the normal checks and
build Linux and macOS binaries for amd64 and arm64. Stable tags do not publish;
the stable-release gates in [release.md](release.md) still apply.

The release job signs `SHA256SUMS` using the project release key and verifies the
signature before publishing. `SHA256SUMS` covers the binaries and `BUILDINFO.txt`,
which records the tag, commit, pipeline URL and Go version. The signing key is
stored as the protected, masked `RELEASE_SIGNING_KEY_B64` GitLab variable scoped
to the `release-signing` environment. Only protected-tag pipelines run the job.
Restrict changes to CI configuration and access to the runner: either can expose
the key. Keep a secure offline backup and rotate the key if it is compromised.

## Verify a GitLab download

Obtain `release-signing-public.pub` from a trusted copy of the repository, and
independently verify its fingerprint through a trusted channel before use:

```sh
openssl pkey -pubin -in release-signing-public.pub -outform DER | sha256sum
openssl dgst -sha256 -verify release-signing-public.pub -signature SHA256SUMS.sig SHA256SUMS
sha256sum -c SHA256SUMS
```

For `v0.1.0-alpha.1`, the SHA-256 fingerprint of the DER-encoded public key is
`29b53b9b33c1e07c84c5e960eea7aa126c2a5ee5c957a6cdace620d687b1bc57`.
Confirm it independently; this document and the key are in the same repository.

Run these commands with all release files in the current directory. If you
downloaded only one binary, use `sha256sum -c --ignore-missing SHA256SUMS` and
confirm that both your binary and `BUILDINFO.txt` show `OK`; `--ignore-missing`
alone also passes when your binary is missing. The
[beginner's guide](getting-started.md#3-verify-the-download) has a
single-binary check that prints a clear pass or fail.

Confirm the tag, commit, pipeline and Go version in `BUILDINFO.txt` match
expectations. For `v0.1.0-alpha.1` it contains:

```text
tag=v0.1.0-alpha.1
commit=5124bad29a791f7308bfd09f3e4d3c43a2efcfa8
pipeline=https://gitlab.qking.dev/quentin/widevine-license-helper/-/pipelines/193
go=1.26.12
```

The pipeline URL uses the project's earlier namespace, which now redirects to
`H2OKing/widevine-license-helper`; it is part of the signed file, so it is
not changed. The
signature authenticates the checksum list and the included build metadata as
statements made with this key. It is not independent SLSA provenance or proof
that a trusted runner built the binaries. A public key downloaded from the same
untrusted location as the release does not independently establish identity.

The GitLab job uploads assets to the generic package registry. Keep backing
packages for as long as the release is available; job artifacts expire after one
week. If an upload fails, inspect the release and package assets before retrying.
GitHub mirroring copies Git refs, not release assets or signatures.

## Key loss or compromise

If the private key is lost or suspected compromised, stop publishing and
announce the revoked fingerprint through a trusted channel independent of the
downloads. Tell users not to trust artifacts or build metadata signed by that
fingerprint until each affected release is independently checked and replaced.
When the time of compromise is unknown, treat all releases signed with that key
as potentially affected. Changing the CI variable alone does not revoke a key
already trusted by downloaders.

Create a new key, update the protected CI variable and public key through a
reviewed change, and distribute its fingerprint independently. A tag's checkout
fixes its public key: if its key is retired before publication, do not move the
tag or retry it with the new key. Create a new reviewed commit and pre-release
tag instead. Inspect any partial packages or release links from the failed run
and remove or clearly mark affected artifacts as appropriate.
