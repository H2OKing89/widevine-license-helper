# Changelog

## Unreleased

- Set up the repository and document the proposed licensing-helper boundaries.
- Add a Go module (minimum Go 1.26) with a bounded JSON Lines transport: 1 MiB per line including LF, UTF-8 JSON objects only.
- Add a provisional Decrypt Labs adapter covering cached keys and a single challenge/license exchange, with a fixed HTTPS origin, no proxy or redirects, and a 20-second timeout per call.
- Add a standalone helper executable implementing the review-draft Widevine protocol (`check`, `widevine_start`, `license_response`) for one session per process.
- Add Linux-only loading of a private, owner-only JSON configuration file named by `WIDEVINE_HELPER_CONFIG`; other platforms fail closed with `helper_configuration_error`.
- Map provider HTTP 401 to `helper_configuration_error`, 403 to `provider_rejected`, and 408/429 to `provider_unavailable`; reject API keys containing control or non-ASCII characters as a configuration error.
- Treat EOF while a license response is pending as a clean bridge cancellation (exit 0, no output), matching the shared contract.
- Run Go formatting, race-enabled tests and vet in CI.
- Tested only with synthetic fixtures and an in-memory provider transport. Provider behavior and live audible-rs interoperability are unverified, and no release has been made.
- Document a synthetic cross-process test run against the audible-rs `feat/widevine-helper` branch (19 tests passed in a private harness that is not part of either repository) and remove the stale note that the audible-rs parser keeps only inner PSSH data. Live interoperability remains unverified.
