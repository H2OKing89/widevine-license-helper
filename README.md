# Widevine License Helper

A small standalone program that obtains Widevine content keys from an external licensing provider on behalf of [audible-rs](https://github.com/mkb79/audible-rs). audible-rs starts the helper and exchanges JSON Lines messages with it over stdin/stdout. The helper talks to the provider; audible-rs keeps everything to do with Audible.

The first and only provider so far is Decrypt Labs. The protocol and project name are provider-neutral.

> **Status: early, unverified.** The helper implements the audible-rs maintainer's *review-draft* protocol. It has been tested only with synthetic data and a fake in-memory provider. That includes synthetic cross-process tests against an audible-rs feature branch, run in a private harness that is not part of either repository (see the [design notes](docs/design.md)). Real provider behavior and live interoperability with audible-rs have **not** been verified, and the protocol may still change. There is no release yet.

## How it fits together

| audible-rs (the bridge) | This helper |
| --- | --- |
| Audible login and authentication | Provider credentials and configuration |
| The authenticated Audible license request | Provider session state, kept in memory |
| Choosing the track and checking its key ID (KID) | Turning a PSSH box into cached keys or a challenge |
| Downloading media and decrypting it | Turning Audible's license response into keys |

The helper never sees Audible credentials, and audible-rs never sees provider credentials. audible-rs's existing local `.wvd` device workflow is unaffected; this helper is an optional alternative.

## Requirements

- **Linux.** On other platforms the helper builds, but it answers a valid `check` with `helper_configuration_error` because safe configuration loading is only implemented for Linux.
- **Go 1.26 or later** to build (use the latest patch release).
- A Decrypt Labs API key and the provider settings described below.

## Build

```sh
go build -buildvcs=false ./cmd/widevine-license-helper
```

This writes a `widevine-license-helper` executable to the current directory. It takes no command-line arguments; audible-rs runs it and talks to it over stdin/stdout.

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

- The Decrypt Labs adapter is based on an unofficial API reference. The PSSH encoding it sends, the cached-key formats, error behavior and actual entitlement are all unverified. See [the adapter notes](internal/decryptlabs/README.md).
- The audible-rs `feat/widevine-helper` branch (tested at commit `ebc18c5`) preserves the complete PSSH box when the manifest supplies one, and refuses manifests with only raw initialization data. It has been tested with this helper only synthetically. The production helper, the real provider, Audible, media decryption and audible-rs's `.wvkey` key cache have not been verified together, so a real end-to-end test is still needed.
- There is no local CDM fallback and no automatic retry.

## Development

The code is laid out as follows:

- `cmd/widevine-license-helper/` holds the executable and its tests.
- `internal/transport/` holds the size-bounded JSON Lines reader and writer.
- `internal/decryptlabs/` holds the provider adapter.

All checks run offline with synthetic data. No credentials, Audible account or network access are needed.

```sh
go test -buildvcs=false -race -count=1 ./...
go vet -buildvcs=false ./...
python3 -m unittest discover -s tests -v   # repository checks
python3 scripts/check_repo.py
```

The command tests run the real entry point in a subprocess with a fake provider that exists only in `_test.go` files. The production binary contains no fake-provider path.

On Linux with libseccomp installed, `python3 -B scripts/socket_deny_exec.py` runs a command with selected socket system calls denied, as an extra guard against accidental network use. It only verifies that opening a new IPv4 socket fails, and it is not a complete sandbox: inherited sockets and io_uring are not covered.

**Never commit or post** real API keys, certificates, PSSHs, challenges, licenses or content keys, including in issues and logs. See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## More

- [Design notes](docs/design.md): session lifecycle, size limits and safety details.
- [Changelog](CHANGELOG.md)

This is an independent project, not affiliated with Audible or Decrypt Labs. Licensed under [MIT](LICENSE).
