# Widevine License Helper

This repository contains a standalone Go helper implementing the review-draft JSON Lines protocol for an external Widevine licensing provider. It composes the reviewed Decrypt Labs adapter and bounded transport. It has been tested only with generated synthetic fixtures and an in-memory provider transport. **Actual provider behavior and audible-rs bridge interoperability have not been verified**; the protocol and integration remain subject to review.

Linux is the currently supported runtime. The process handles one session. On Linux it responds locally to `check`, advertising `cache`, and exits successfully if setup closes stdin. On unsupported platforms a valid check returns a terminal `helper_configuration_error` without reading configuration or contacting a provider. On `widevine_start`, it validates the complete Widevine PSSH box and loads its own provider configuration. A cached result ends the session; a challenge keeps the same provider session in memory until `license_response` produces keys. There is no local CDM fallback or retry. audible-rs remains responsible for authentication, the Audible license request, selected-track KID verification, media and decryption. A missing KID in cached keys is a bridge-level mismatch; this helper cannot force a fresh provider challenge.

## Configuration

Configuration loading is supported on Linux. Other platforms build but return `helper_configuration_error` to a valid check until a safe platform-specific opener is implemented. Set `WIDEVINE_HELPER_CONFIG` to the path of a private UTF-8 JSON file. Create it in a directory controlled by the account running the helper. The file must be a regular file, not a symlink, with no group or other permission bits (for example, mode `0600`); the helper reads at most 64 KiB. Protect every parent directory and any backups as well. On Linux the helper pins the inspected entry, opens the final component without following symlinks and without blocking, then verifies the opened descriptor. The environment variable contains only the file path. Do not put actual credentials, certificates, PSSHs, licenses or keys in logs or issue reports.

The file has this structure (the angle-bracketed values are placeholders, not usable configuration):

```json
{
  "api_key": "<provider credential>",
  "scheme": "ChromeCDM",
  "service": "<provider service identifier>",
  "service_certificate_b64": "<standard padded base64 certificate>",
  "get_cached_keys": true
}
```

`api_key`, `scheme`, and a nonempty canonical standard-base64 `service_certificate_b64` are required; `service` is required by the adapter for `L1` and `L2`. The supported scheme labels are `ChromeCDM`, `L3`, `Widevine`, `L1`, and `L2`. The boolean requests cache lookup, but the provider may return a cache result regardless of its value. Unknown configuration fields are rejected. Configuration is read only after a valid title request; `check` and setup EOF do not read it or contact the provider.

Build with Go 1.26 or later (a supported release; use its latest patch) using `go build -buildvcs=false .`. The executable accepts no mode arguments and uses stdin/stdout for JSON Lines. Lines are limited to 1 MiB including LF; replies are flushed per exchange. Complete standard-size and extended-size Widevine PSSH boxes (versions 0 and 1) are accepted; size-zero boxes are rejected because they do not declare a standalone extent. Terminal errors have a fixed code and contain no provider diagnostics. Provider calls use a fixed HTTPS origin, no proxy or redirects, and a 20-second HTTP timeout; there is no timeout while waiting between bridge exchanges. An output failure exits unsuccessfully, because a broken stream may already contain a partial frame.

## Verification and limitations

The implementation supports only the response shapes accepted by [the adapter](internal/decryptlabs/README.md), which are based on an unofficial reference rather than an established provider contract. The encoding accepted by the provider for PSSH, the cache response formats, provider error semantics and actual entitlement remain unverified. No track KID is selected here. The maintainer draft also notes that the current Rust manifest parser retains inner initialization data rather than the complete box this helper requires; bridge changes and an interoperability test are still needed.

Synthetic tests run the command entry point in a subprocess of the Go test binary, with an in-memory provider transport compiled only in `_test.go` files. A separate test builds the ordinary production executable and exercises its local handshake. No production build tag or environment switch injects a fake provider. On Linux with libseccomp installed, `python3 -B scripts/socket_deny_exec.py` can deny the listed socket syscalls for the command and its descendants. Its marker verifies only that creating a new IPv4 socket was denied; inherited socket descriptors and mechanisms such as io_uring are not covered, so it is not a complete network sandbox. Set a workspace-local `TMPDIR` and the desired Go cache first. Run offline checks with the installed Go toolchain:
```sh
go test -buildvcs=false -race -count=1 ./...
go vet -buildvcs=false ./...
python3 -m unittest discover -s tests -v
python3 scripts/check_repo.py
```

See [design notes](docs/design.md). This independent project is not affiliated with Audible or Decrypt Labs. Licensed under [MIT](LICENSE).
