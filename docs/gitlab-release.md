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

Run these commands with all release files in the current directory. Confirm the
tag, commit, pipeline and Go version in `BUILDINFO.txt` match expectations. The
signature authenticates the checksum list and the included build metadata as
statements made with this key. It is not independent SLSA provenance or proof
that a trusted runner built the binaries. A public key downloaded from the same
untrusted location as the release does not independently establish identity.

The GitLab job uploads assets to the generic package registry. Keep backing
packages for as long as the release is available; job artifacts expire after one
week. If an upload fails, inspect the release and package assets before retrying.
GitHub mirroring copies Git refs, not release assets or signatures.
