# GitLab release pipeline

This repository's release pipeline is prepared for protected pre-release tags
such as `v0.1.0-rc1`. A plain stable tag does not match the rules: keep the
stable-release gates in [release.md](release.md) until they are met.

The pipeline runs the normal checks, builds the Linux and macOS binaries for
amd64 and arm64, and computes `SHA256SUMS`. Before building it checks that the
tag points to a commit reachable from the default branch. The release job uses
its GitLab job token to publish the files to the generic package registry and
link them to a GitLab release. Protect the `v*` tag pattern and limit who can
create tags, enable the package registry, and ensure the runner can execute
container jobs and reach the registry. A GitHub repository mirror copies Git
refs; it does not copy GitLab releases or generic-package files.

## Signing and publication gate

This pipeline does **not** currently produce signed build provenance. Public
Sigstore keyless signing trusts GitLab.com and does not directly trust the
self-managed instance. Configuring a project signing key, an independent
Sigstore deployment, or GitLab's local-CA provenance feature requires an
explicit trust and key-management setup. GitLab documents local-CA provenance
as an experimental Ultimate-tier feature; it is not available on this Free
instance, and the documented `glab` verifier does not verify local-CA
attestations. Do not present checksums as proof of origin. The existing GitHub
release workflow and its GitHub attestations are separate from this GitLab
pipeline.

Publication therefore fails by default. To intentionally publish an **unsigned
pre-release**, an administrator can set the protected GitLab CI/CD variable
`ALLOW_UNSIGNED_RELEASE` to the exact tag and full commit SHA separated by `@`,
for example `v0.1.0-rc1@0123456789012345678901234567890123456789`, before
the protected-tag pipeline runs. An exception for another tag or commit does
not authorize publication. The release notes identify the files as unsigned;
remove the variable after use. The exception applies to any eligible pipeline
for that same tag and commit while it is set. Before enabling unattended
releases, configure and test signing and a verification procedure, then replace
this override with a mandatory signing and verification gate. The protected
variable is an operational override, not a signing implementation.

For an unsigned release, downloading `SHA256SUMS` alongside the binaries and
running `sha256sum -c --ignore-missing SHA256SUMS` checks for accidental
corruption only. It cannot authenticate either the files or their source.
The release's GitLab package assets must be preserved for as long as the
release is available; job artifacts alone expire after one week.
