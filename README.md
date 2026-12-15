# Widevine License Helper

A small standalone program that obtains Widevine content keys from an external licensing provider on behalf of [audible-rs](https://github.com/mkb79/audible-rs). audible-rs starts the helper and exchanges JSON Lines messages with it over stdin/stdout. The helper talks to the provider; audible-rs keeps everything to do with Audible.

The canonical repository is on [GitLab](https://gitlab.qking.dev/quentin/widevine-license-helper); [GitHub](https://github.com/H2OKing89/widevine-license-helper) is a mirror. Please propose changes through a GitLab merge request. See [CONTRIBUTING.md](CONTRIBUTING.md) for the development workflow and [SECURITY.md](SECURITY.md) for private vulnerability reporting.

The first and only provider so far is Decrypt Labs. The protocol and project name are provider-neutral.

> **Status: early.** The helper implements audible-rs's [Widevine helper contract v1](https://github.com/mkb79/audible-rs/blob/4e2adfe28480b25f4a73f2ed8622525f207a9da4/docs/widevine-helper-contract.md), merged in [PR #173](https://github.com/mkb79/audible-rs/pull/173) and included in [audible-rs v0.1.0-alpha.13](https://github.com/mkb79/audible-rs/releases/tag/v0.1.0-alpha.13). Live tests have succeeded with pre-release branch builds, including one recorded provider-cache hit; see [test evidence](docs/test-evidence.md) for their limits. The Alpha 13 setup has been checked offline, but a live exchange with that release has not been verified. This helper has no stable release yet; see [releases](docs/release.md).

## How it fits together

| audible-rs (the bridge) | This helper |
| --- | --- |
| Audible login and authentication | Provider credentials and configuration |
| The authenticated Audible license request | Provider session state, kept in memory |
| Choosing the track and checking its key ID (KID) | Turning a PSSH box into cached keys or a challenge |
| Downloading media and decrypting it | Turning Audible's license response into keys |

The helper never sees Audible credentials, and audible-rs never sees provider credentials. audible-rs's existing local `.wvd` device workflow is unaffected; this helper is an optional alternative.

## Requirements

- **Linux, macOS or another Unix.** Linux has the most careful configuration loader and is the only platform whose behavior the tests exercise at run time. Other Unix systems use a simpler loader (single open, then checks on the opened file) that is cross-compiled but untested at run time. Optional [diagnostics](#diagnostics-optional) are Linux-only: if you enable them elsewhere the helper refuses to work. On Windows and other non-Unix platforms the helper builds, but it answers a valid `check` with `helper_configuration_error` because safe configuration loading isn't implemented.
- **Go 1.26 or later** to build (use the latest patch release).
- A Decrypt Labs API key and the provider settings described below.
- audible-rs v0.1.0-alpha.13 or a compatible newer build, with an Android-registered account for Widevine downloads.

## Build

```sh
scripts/build.sh [OUTPUT_DIR]
```

This builds with Go `go1.26.12` by default (overridable through `GOTOOLCHAIN`), `-trimpath` and `CGO_ENABLED=0`, and writes to `dist/` (or `OUTPUT_DIR`):

- `widevine-license-helper`, the executable;
- `widevine-license-helper.sha256`, its SHA-256 in `sha256sum` format. Check it with `sha256sum -c widevine-license-helper.sha256` from that directory.

Set `GOOS` and `GOARCH` to cross-compile; the files are then named `widevine-license-helper-<os>-<arch>`. The tag-triggered workflow is configured to publish pre-release binaries for Linux and macOS; check [releases](docs/release.md) for availability and verification instructions.

Go embeds the source commit, a modified flag and the build settings in the binary. Read them with `go version -m widevine-license-helper`; `vcs.modified=true` means the tree had uncommitted changes. The script has no locking, rollback or provenance checks. Builds from other machines or toolchains aren't compared, and nothing signs the output.

The executable takes no command-line arguments; audible-rs runs it and talks to it over stdin/stdout.

## Configuration

Point `WIDEVINE_HELPER_CONFIG` at a JSON file. The values below are placeholders:

```json
{
  "api_key": "<provider API key>",
  "scheme": "ChromeCDM",
  "service": "<provider service identifier>",
  "service_certificate_b64": "<service certificate, standard padded base64>",
  "get_cached_keys": true
}
```

| Field | Required | Notes |
| --- | --- | --- |
| `api_key` | Yes | Visible ASCII only. |
| `scheme` | Yes | One of `ChromeCDM`, `L3`, `Widevine`, `L1`, `L2`. |
| `service_certificate_b64` | Yes | Canonical standard base64, non-empty. |
| `service` | For `L1` and `L2` | Optional for other schemes. |
| `get_cached_keys` | No | Asks the provider to return cached keys if it has them. The provider may return cached keys either way. |

Unknown fields are rejected. The file is read only when a title is actually requested, so audible-rs's setup check works without it.

**Keep the file private.** The helper refuses to read it unless all of these are true:

- it is a regular file, not a symlink;
- it has no group or other permissions (for example `chmod 600`);
- it is no larger than 64 KiB.

Keep its directory and any backups private too; file permission checks can't protect against an untrusted parent directory.

### Configure audible-rs

After building or installing the helper and preparing the private configuration file, register the command with audible-rs. Adjust both paths for your installation:

```sh
audible account widevine set --helper 'WIDEVINE_HELPER_CONFIG="$HOME/.config/widevine-license-helper/config.json" "$HOME/.local/bin/widevine-license-helper"'
```

Use `--account NAME` if needed. audible-rs runs a local protocol handshake before saving the command; that check does **not** load the provider configuration or contact the provider. A successful setup check alone does not establish that the credentials or a live licensing exchange work.

An account can use a local `.wvd` CDM **or** a helper, not both. If a CDM is already configured, the command refuses to replace it. To switch intentionally, first run `audible account widevine remove`, then register the helper. The remove operation clears the configuration and leaves the `.wvd` file on disk. There is no automatic fallback to that CDM.

For example, request an owned title through Widevine with `audible download --asin ASIN --widevine`. Add `--decrypt` to have audible-rs decrypt it after the download; the helper only obtains keys. audible-rs normally saves the selected content key in a private `.wvkey` sidecar beside the encrypted `.cenc` file, so keep that sidecar secret. Its decryption backends pass key material in process arguments while they run. See audible-rs's own documentation for download, decryption and source-retention options.

## Diagnostics (optional)

The helper can write a small diagnostic record of each session to a private directory. It is **off by default**; with it off, nothing is written and behavior is unchanged. It never writes to stdout (reserved for the protocol) or stderr (which audible-rs discards). Records contain only fixed event names, categories and bounded numbers, never credentials, keys, PSSH boxes, certificates, URLs or provider text.

To opt in, create a directory only you can access (`install -d -m 700 /path/to/private/helper-diagnostics`) and set `WIDEVINE_HELPER_DIAGNOSTICS_DIR` to its absolute path. **If diagnostics are enabled but unusable, the helper refuses to work.** Diagnostics are Linux-only.

The setup steps, file format, record fields, limits and what the records do and don't show are in [docs/diagnostics.md](docs/diagnostics.md).

## Protocol overview

Each message is one UTF-8 JSON object per line, at most 1 MiB including the newline, in the form `{"version":1,"message":"...","data":{...}}`. Binary values are standard padded base64.

A session with a fresh license exchange looks like this (`→` is audible-rs to helper, `←` is helper to audible-rs):

```text
→ {"version":1,"message":"check","data":{"api":"widevine"}}
← {"version":1,"message":"check_ok","data":{"api":"widevine","capabilities":["cache"],"contract":1}}
→ {"version":1,"message":"widevine_start","data":{"asin":"<ASIN>","pssh_b64":"<complete PSSH box>"}}
← {"version":1,"message":"license_request","data":{"challenge_b64":"<challenge>"}}
→ {"version":1,"message":"license_response","data":{"license_b64":"<Audible license response>"}}
← {"version":1,"message":"keys","data":{"keys":[{"kid_b64":"<KID>","key_b64":"<key>"}]}}
```

- **Setup only:** if stdin closes after `check_ok`, the helper exits successfully.
- **Cache hit:** the helper answers `widevine_start` with `cached_keys` (same `keys` shape) and the session ends there.
- **One session per process.** Start a new process for each title.
- `pssh_b64` must be a complete Widevine PSSH box (version 0 or 1), not just its inner initialization data.
- The helper validates every returned KID and key (16 bytes each) but does not check them against the selected track. That is audible-rs's job. If cached keys don't include the track's KID, the helper can't force a fresh exchange.

### Errors

On failure the helper writes one error message and exits with status 1:

```text
← {"version":1,"message":"error","error_code":"provider_unavailable"}
```

| `error_code` | Meaning |
| --- | --- |
| `invalid_request` | A malformed, out-of-order or unexpected message from audible-rs. |
| `helper_configuration_error` | Missing or unsafe config file, bad settings, an unsupported platform, or the provider reported invalid credentials (HTTP 401). |
| `provider_unavailable` | Network failure, timeout, rate limiting (HTTP 408/429) or a provider server error. |
| `provider_rejected` | The provider declined the request, including HTTP 403 and other 4xx statuses not listed above. |
| `invalid_provider_response` | The provider's reply was malformed, ambiguous or too large. |

Error messages never include provider diagnostics or sensitive values. Other exit behavior:

- the helper exits 0 after sending `cached_keys` or `keys`, or when stdin closes after `check_ok`;
- it also exits 0, with no further output, if stdin closes while it is waiting for `license_response`. audible-rs can use this to cancel a session, for example when Audible declines the license request.

A clean exit on stdin closing requires the close to fall between messages. If stdin closes partway through a message (no trailing newline), the helper sends `invalid_request` and exits 1.

Each provider call has a 20-second timeout and is never retried. The helper doesn't time out while waiting for audible-rs's next message.

## Known limitations

- The Decrypt Labs adapter is based on an unofficial API reference. One live cached-key response succeeded, but provider formats, behavior, error cases and entitlement are not comprehensively verified. See [the adapter notes](internal/decryptlabs/README.md).
- audible-rs requires a complete Widevine PSSH box: it stops before starting the helper when the manifest supplies only raw initialization data (contract v1, section 4).
- The recorded live cache-hit test did not exercise a fresh challenge or audible-rs's built-in decryption. Neither that test nor the offline Alpha 13 setup check establishes live compatibility with the Alpha 13 release. See [test evidence](docs/test-evidence.md).
- There is no local CDM fallback and no automatic retry.

## Test evidence

Live tests with pre-release audible-rs branch builds include AAC and spatial downloads with the provider path unrecorded, and a later AAC download with a recorded provider-cache hit. The Alpha 13 release has been checked offline only. The exact revisions, scope and limitations are in [docs/test-evidence.md](docs/test-evidence.md).

## Development

The code is laid out as follows:

- `cmd/widevine-license-helper/` holds the executable and its tests.
- `internal/transport/` holds the size-bounded JSON Lines reader and writer.
- `internal/decryptlabs/` holds the provider adapter.

All checks run offline with synthetic data; no credentials, Audible account or network access are needed:

```sh
go test -buildvcs=false -race -count=1 ./...
go vet -buildvcs=false ./...
python3 -m unittest discover -s tests -v
python3 scripts/check_repo.py
```

Fuzzing, linting, vulnerability and secret scans, and the test design are in [docs/development.md](docs/development.md).

**Never commit or post** real API keys, certificates, PSSHs, challenges, licenses or content keys, including in issues and logs. See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## More

- [Design notes](docs/design.md): session lifecycle, size limits and safety details.
- [Diagnostics](docs/diagnostics.md), [development and checks](docs/development.md), [test evidence](docs/test-evidence.md), [releases](docs/release.md)
- [Changelog](CHANGELOG.md)

This is an independent project, not affiliated with Audible or Decrypt Labs. Licensed under [MIT](LICENSE).
