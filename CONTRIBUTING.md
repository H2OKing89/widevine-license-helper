# Contributing

The helper is implemented but early, and it implements the audible-rs [Widevine helper contract v1](https://github.com/mkb79/audible-rs/blob/4e2adfe28480b25f4a73f2ed8622525f207a9da4/docs/widevine-helper-contract.md). The canonical repository is on [GitLab](https://gitlab.qking.dev/H2OKing/widevine-license-helper); [GitHub](https://github.com/H2OKing89/widevine-license-helper) is a mirror. Report problems and propose substantial changes in the [GitHub issue tracker](https://github.com/H2OKing89/widevine-license-helper/issues) before implementing them; merge requests are reviewed on GitLab.

Create a branch for your changes and open a GitLab merge request targeting `main`. The maintainer reviews and merges changes there; please do not submit changes directly to the GitHub mirror.

## Development

- Keep provider-specific behavior in this project and the audible-rs helper interface provider-neutral.
- Add focused tests using synthetic data. Tests should not require provider credentials, Audible credentials, live network access, or real media.
- Run the checks in [docs/development.md](docs/development.md): the Go tests, vet, the Python repository checks and, where you have the tools, golangci-lint, govulncheck and gitleaks.
- Build release binaries with `scripts/build.sh`, which writes the executable and its SHA-256 (the toolchain and source commit are embedded in the binary).
- Explain changes and any untested behavior in your merge request.

## Sensitive material

Never commit credentials, account files, private service certificates, signed URLs, PSSHs from real titles, challenges, license responses, content keys, or raw authenticated logs. Use clearly synthetic fixtures. Do not include secrets in issues, merge requests, terminal output, or test failures.

See [SECURITY.md](SECURITY.md) for reporting sensitive issues.
