# Changelog

## Unreleased

- Add a beginner Linux setup guide and troubleshooting page, simplify the README,
  and update the release and testing references for the published alpha.
- Record a live fresh license exchange and audible-rs decryption with the published alpha, and update the guide's test caveats.
- Release builds now ignore file-mode-only differences from the Docker executor's checkout and fail unless the tree and every binary are clean; `v0.1.0-alpha.1` binaries report `+dirty` (`vcs.modified=true`) because of those mode-only differences.
- Publish releases on GitLab only: GitHub Actions is off for the mirror, so its release workflow is dormant. Remove Dependabot, which Renovate on GitLab replaces.

## 0.1.0-alpha.1

- Published the first alpha with signed GitLab checksums and build metadata. The signature is not independent build provenance; macOS runtime and a live fresh-license exchange remain unverified.
- Sign GitLab release checksums and build metadata with a protected project key; verify the signature before publication.
- Update the default and GitLab CI Go toolchain to 1.26.12 after a scan found reachable vulnerabilities in 1.26.11.
- Document that audible-rs v0.1.0-alpha.13 includes the Widevine helper bridge, add setup guidance, and distinguish the later live cached-key branch test from the offline Alpha 13 setup check.
- Set up the repository and document the proposed licensing-helper boundaries.
- Add a Go module (minimum Go 1.26) with a bounded JSON Lines transport: 1 MiB per line including LF, UTF-8 JSON objects only.
- Add a provisional Decrypt Labs adapter covering cached keys and a single challenge/license exchange, with a fixed HTTPS origin, no proxy or redirects, and a 20-second timeout per call.
- Add a standalone helper executable implementing the review-draft Widevine protocol (`check`, `widevine_start`, `license_response`) for one session per process.
- Add loading of a private, owner-only JSON configuration file named by `WIDEVINE_HELPER_CONFIG`. Linux pins the inspected inode before opening; other Unix systems open once and check the opened file; platforms without Unix permissions (Windows) fail closed with `helper_configuration_error`.
- Map provider HTTP 401 to `helper_configuration_error`, 403 to `provider_rejected`, and 408/429 to `provider_unavailable`; reject API keys containing control or non-ASCII characters as a configuration error.
- Treat EOF while a license response is pending as a clean bridge cancellation (exit 0, no output), matching the shared contract.
- Run Go formatting, race-enabled tests and vet in CI.
- At that point the helper had been tested only with synthetic fixtures and an in-memory provider transport and no release had been made (historical; see the live-test and alpha entries).
- Document a synthetic cross-process test run against the audible-rs `feat/widevine-helper` branch (19 tests passed in a private harness that is not part of either repository) and remove the stale note that the audible-rs parser keeps only inner PSSH data. Live interoperability was unverified at that point (historical; see the live-test entry below).
- Add optional, off-by-default diagnostics. When `WIDEVINE_HELPER_DIAGNOSTICS_DIR` names an existing private directory, each helper process writes one new `0600` JSON Lines file. Records are versioned, use only allowlisted fields and categories, and record which provider branch was observed. If enabled but unusable, the helper answers `check` with `helper_configuration_error`. Protocol output is unchanged.
- Add a separate security workflow: a gitleaks scan of the full history and a govulncheck scan, run on pushes, pull requests and weekly. A narrow `.gitleaks.toml` allowlists one synthetic test key in one file.
- Add golangci-lint (errcheck, govet, ineffassign, staticcheck, unused, gofmt) as its own CI job, and make deliberately ignored `Close` errors explicit.
- Pin all workflow actions to commit SHAs, stop persisting checkout credentials, and add Dependabot for GitHub Actions and Go modules.
- Expose the HTTP status of the adapter's latest provider request as a number: the status if it was not 200, otherwise 0. It resets before each request, so a successful request clears an earlier non-200 status. Returned errors are unchanged.
- Add `scripts/build.sh`, which originally defaulted to the then-verified Go 1.26.11 toolchain, uses `-trimpath` and `CGO_ENABLED=0`, and writes the executable and its SHA-256. The source commit and toolchain are read from the binary with `go version -m`.
- Add Go fuzz tests for the bridge framing, strict JSON validation, PSSH box validation and provider key parsing. Plain `go test` runs their seed inputs.
- Update SECURITY.md and CONTRIBUTING.md, which still described the project as unimplemented, and point vulnerability reports to GitHub private vulnerability reporting, now enabled.
- Document one live test with audible-rs `85778fc` and helper `a787dfe`, in which an AAC and a spatial-audio download succeeded, and its limits: provider path not recorded, media capture unverified, playable output produced by a separate remux tool. Provider behavior beyond that run remains unverified.
- Add a tag-triggered release workflow that tests, builds Linux and macOS (amd64 and arm64) binaries with `scripts/build.sh`, attests their build provenance and publishes them with `SHA256SUMS` as a pre-release. Only pre-release tags (`v0.1.0-rc1`) trigger it. `scripts/build.sh` now honors `GOOS` and `GOARCH`. See `docs/release.md`.
- Update documentation for audible-rs's merged Widevine helper contract v1 (audible-rs PR #173): the protocol is no longer a review draft. Earlier entries above describe the draft-era work and test runs and are left as written. macOS support is documented as cross-compiled and unverified at run time.
